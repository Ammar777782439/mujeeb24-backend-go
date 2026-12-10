package bootstrap

import (
	"context"
	"errors"
	"log"
	"os"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/adapters/secondary/persistence/postgres"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/services"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/platform/config"
)

type WorkerRuntime struct {
	SalesActions             *services.SalesActionProcessor
	Database                 *postgres.Adapter
	EventStore               ports.EventStore
	Outbox                   ports.OutboxStore
	SocialAPI                ports.ChannelProvider
	ConversationMediaObjects ports.MediaObjectStorage
	MediaIngestion           *services.ConversationMediaIngestionProcessor
	Processor                *services.OutboxProcessor
	Expiry                   ports.SubscriptionExpiryRepository
	PollInterval             time.Duration
	CycleTimeout             time.Duration
	BatchSize                int
	WorkerOwner              string
}

func BuildWorker(ctx context.Context, cfg config.ProcessConfig) (*WorkerRuntime, error) {
	database, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.PoolConfig{MaxConns: cfg.DBMaxConns, MinConns: cfg.DBMinConns, MaxConnLifetime: cfg.DBMaxConnLifetime, MaxConnIdleTime: cfg.DBMaxConnIdleTime, HealthCheckPeriod: cfg.DBHealthCheckPeriod, ConnectTimeout: cfg.DBConnectTimeout})
	if err != nil {
		return nil, err
	}
	external := BuildExternalAdapters(cfg)
	outbox := postgres.NewPostgresOutboxStore(database)
	runtime := &WorkerRuntime{Database: database, EventStore: postgres.NewInboundEventStore(database), Outbox: outbox, SocialAPI: external.SocialAPI, Expiry: postgres.NewSubscriptionRepository(database), PollInterval: cfg.WorkerPollInterval, CycleTimeout: cfg.ShutdownTimeout, BatchSize: cfg.WorkerBatchSize, WorkerOwner: cfg.WorkerOwner}
	objects, _, storageErr := buildCatalogMediaStorageFromEnv()
	if storageErr != nil {
		log.Printf("[CatalogMedia] stage=worker_storage_configuration_failed error=%v", storageErr)
	}
	conversationMediaEnabled := os.Getenv("CONVERSATION_MEDIA_ENABLED") == "true"
	conversationObjects, _, conversationStorageErr := buildConversationMediaStorageFromEnv()
	if conversationStorageErr != nil {
		if conversationMediaEnabled {
			database.Close()
			return nil, errors.New("conversation media storage is enabled but not configured")
		}
		log.Printf("[ConversationMedia] stage=worker_storage_configuration_failed error=%v", conversationStorageErr)
	}
	runtime.ConversationMediaObjects = conversationObjects
	var conversationMediaReader ports.MediaObjectProviderReader
	if reader, ok := conversationObjects.(ports.MediaObjectProviderReader); ok {
		conversationMediaReader = reader
	}
	if conversationMediaEnabled {
		if cfg.SocialAPIAPIKey == "" || external.SocialAPI == nil {
			database.Close()
			return nil, errors.New("CONVERSATION_MEDIA_ENABLED requires a configured SocialAPI API key")
		}
		resolver, resolverOK := external.SocialAPI.(ports.InboundMediaSourceResolver)
		downloader, downloaderOK := external.SocialAPI.(ports.InboundMediaDownloader)
		if !resolverOK || !downloaderOK || conversationObjects == nil {
			database.Close()
			return nil, errors.New("conversation media worker dependencies are incomplete")
		}
		runtime.MediaIngestion = &services.ConversationMediaIngestionProcessor{
			Attachments: postgres.NewMessageAttachmentRepository(database),
			Assets:      postgres.NewConversationMediaIngestionRepository(database),
			Resolver:    resolver,
			Downloader:  downloader,
			Objects:     conversationObjects,
		}
	}
	capabilityRepository := postgres.NewChannelCapabilityRepository(database)
	if external.SocialAPI != nil {
		runtime.Processor = &services.OutboxProcessor{
			Outbox:             outbox,
			Resolver:           services.MujeebOutboundDeliveryResolver{
				OutboundRepository:       postgres.NewOutboundMessageRepository(database),
				ReferenceRepository:      postgres.NewConversationReferenceRepository(database),
				ConnectionRepository:     postgres.NewChannelConnectionRepository(database),
				CatalogMedia:             postgres.NewCatalogMediaRepository(database),
				MediaObjects:             objects,
				ConversationAttachments:  postgres.NewMessageAttachmentRepository(database),
				ConversationMediaObjects: conversationMediaReader,
				Capabilities:             capabilityRepository,
			},
			Provider:           external.SocialAPI,
			Messages:           postgres.NewOutboundMessageRepository(database),
			CapabilityRecorder: capabilityRepository,
			Owner:              runtime.WorkerOwner,
		}
	}
	if cfg.CustomerSalesEnabled {
		sales := buildSalesWorkflowService(database, outbox)
		runtime.SalesActions = &services.SalesActionProcessor{Jobs: postgres.NewSalesActionJobs(database), Sales: sales}
	}
	return runtime, nil
}

func (r *WorkerRuntime) Run(ctx context.Context) error {
	if r == nil || r.Database == nil || r.EventStore == nil || r.Outbox == nil {
		return errors.New("worker runtime is not configured")
	}
	interval := r.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			cycleContext, cancel := context.WithTimeout(context.Background(), r.cycleTimeout())
			_, err := r.RunOnce(cycleContext)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

func (r *WorkerRuntime) cycleTimeout() time.Duration {
	if r != nil && r.CycleTimeout > 0 {
		return r.CycleTimeout
	}
	return 10 * time.Second
}

func (r *WorkerRuntime) RunOnce(ctx context.Context) (int, error) {
	if r == nil || r.Outbox == nil {
		return 0, errors.New("worker runtime is not configured")
	}
	limit := r.BatchSize
	if limit <= 0 {
		limit = 20
	}
	processed := 0
	if r.Expiry != nil {
		count, err := r.Expiry.ExpireDue(ctx, time.Now().UTC(), limit)
		if err != nil {
			return processed, err
		}
		processed += count
	}
	if r.MediaIngestion != nil {
		count, err := r.MediaIngestion.Process(ctx, limit)
		if err != nil {
			log.Printf("[ConversationMedia] stage=worker_batch_failed err=%v", err)
			return processed, err
		}
		processed += count
	}
	if r.SalesActions != nil {
		count, err := r.SalesActions.Process(ctx, limit)
		if err != nil {
			return count, err
		}
		processed += count
	}
	if r.Processor != nil {
		entries, err := r.Outbox.ListClaimable(ctx, limit)
		if err != nil {
			log.Printf("[Worker] LIST_ERROR err=%v", err)
			return processed, err
		}
		if len(entries) > 0 {
			log.Printf("[Worker] POLL found=%d entries", len(entries))
		}
		for _, entry := range entries {
			if err := r.Processor.Process(ctx, entry.ID); err != nil {
				log.Printf("[Worker] PROCESS_ERROR outbox=%s err=%v", entry.ID, err)
				return processed, err
			}
			processed++
		}
	}
	return processed, nil
}

func (r *WorkerRuntime) Shutdown() {
	if r != nil && r.Database != nil {
		r.Database.Close()
	}
}
