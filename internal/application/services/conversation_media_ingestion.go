package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

const (
	maxConversationIngestionAttempts = 8
)

// ConversationMediaIngestionProcessor downloads and verifies inbound WhatsApp
// attachments of every supported media kind, stores them privately, then
// commits verified metadata in short local SQL operations.
type ConversationMediaIngestionProcessor struct {
	Attachments ports.MessageAttachmentRepository
	Assets      ports.ConversationMediaIngestionRepository
	Resolver    ports.InboundMediaSourceResolver
	Downloader  ports.InboundMediaDownloader
	Objects     ports.MediaObjectStorage
	Now         func() time.Time
}

func (p *ConversationMediaIngestionProcessor) now() time.Time {
	if p != nil && p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

func (p *ConversationMediaIngestionProcessor) configured() error {
	if p == nil || p.Attachments == nil || p.Assets == nil ||
		p.Resolver == nil || p.Downloader == nil || p.Objects == nil {
		return errors.New("conversation media ingestion dependencies are incomplete")
	}
	if _, ok := p.Objects.(ports.MediaObjectProviderWriter); !ok {
		return errors.New("conversation media storage must support provider-pinned writes")
	}
	return nil
}

// Process claims WhatsApp attachments. Other channels remain pending until
// their provider-specific retrieval and delivery contracts are implemented.
func (p *ConversationMediaIngestionProcessor) Process(ctx context.Context, limit int) (int, error) {
	if err := p.configured(); err != nil {
		return 0, err
	}
	if limit < 1 || limit > 100 {
		return 0, errors.New("conversation media batch limit must be between 1 and 100")
	}
	claimed, err := p.Attachments.ClaimPendingIngestions(ctx, limit, 2*time.Minute)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range claimed {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		if err := p.processOne(ctx, item); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func (p *ConversationMediaIngestionProcessor) processOne(ctx context.Context, item ports.ClaimedMessageAttachmentIngestion) error {
	if item.Channel != "whatsapp" || !validConversationAttachmentKind(item.Kind) {
		return fmt.Errorf("claimed conversation media is outside the supported ingestion slice")
	}
	asset, err := p.Assets.GetAsset(ctx, item.BusinessID, item.MediaAssetID)
	if err != nil {
		return err
	}
	// A crash after marking the asset ready but before marking the relation ready
	// is recovered without downloading or uploading the same bytes again.
	if asset.Status == "ready" {
		_, err := p.Attachments.MarkReady(ctx, item.BusinessID, item.AttachmentID)
		return err
	}
	if asset.Status != "pending_ingestion" {
		_, err := p.Attachments.MarkFailed(ctx, item.BusinessID, item.AttachmentID)
		return err
	}

	source, err := p.Resolver.ResolveInboundMediaSource(ctx, item.ProviderConversationID, item.ProviderMediaReference, item.Kind)
	if err != nil {
		return p.handleProviderFailure(ctx, item, asset.ID, err)
	}
	// The current worker slice supports SocialAPI's authenticated media proxy.
	// Never fetch an arbitrary webhook/history URL: that would introduce an
	// SSRF primitive and bypass platform-specific URL trust rules.
	if source.ProviderMediaID == "" || source.URL != "" || source.Kind != item.Kind {
		return p.reject(ctx, item, asset.ID)
	}
	body, _, err := p.Downloader.DownloadInboundMedia(ctx, source.ProviderMediaID, maxConversationMediaBytes)
	if err != nil {
		return p.handleProviderFailure(ctx, item, asset.ID, err)
	}
	verified, detectedKind, err := verifyConversationMedia(body, item.Kind, "")
	if err != nil || detectedKind != item.Kind {
		return p.reject(ctx, item, asset.ID)
	}
	writer := p.Objects.(ports.MediaObjectProviderWriter)
	if err := writer.PutToProvider(ctx, asset.StorageProvider, asset.StorageKey, verified.MimeType, body); err != nil {
		if item.AttemptCount >= maxConversationIngestionAttempts {
			return p.reject(ctx, item, asset.ID)
		}
		return p.scheduleRetry(ctx, item, "storage_write_failed", 0)
	}
	if _, err := p.Assets.MarkMediaReady(ctx, item.BusinessID, asset.ID, verified); err != nil {
		// The deterministic object key makes a retry idempotent. Keep the
		// placeholder and let the lease expire rather than deleting bytes that
		// may already be referenced by a concurrent recovery attempt.
		return err
	}
	_, err = p.Attachments.MarkReady(ctx, item.BusinessID, item.AttachmentID)
	return err
}

func (p *ConversationMediaIngestionProcessor) handleProviderFailure(ctx context.Context, item ports.ClaimedMessageAttachmentIngestion, assetID string, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var retryable interface{ IsRetryable() bool }
	if errors.Is(cause, ports.ErrTransientMediaProvider) ||
		(errors.As(cause, &retryable) && retryable.IsRetryable()) {
		var after interface{ RetryAfterDuration() time.Duration }
		delay := time.Duration(0)
		if errors.As(cause, &after) {
			delay = after.RetryAfterDuration()
		}
		if item.AttemptCount < maxConversationIngestionAttempts {
			return p.scheduleRetry(ctx, item, "provider_transient", delay)
		}
	}
	return p.reject(ctx, item, assetID)
}

func (p *ConversationMediaIngestionProcessor) scheduleRetry(ctx context.Context, item ports.ClaimedMessageAttachmentIngestion, code string, requested time.Duration) error {
	delay := requested
	if delay < time.Second {
		shift := item.AttemptCount - 1
		if shift < 0 {
			shift = 0
		}
		if shift > 8 {
			shift = 8
		}
		delay = 5 * time.Second * time.Duration(1<<shift)
	}
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
	}
	return p.Attachments.ReleaseForRetry(ctx, item.BusinessID, item.AttachmentID, p.now().Add(delay), code)
}

func (p *ConversationMediaIngestionProcessor) reject(ctx context.Context, item ports.ClaimedMessageAttachmentIngestion, _ string) error {
	// MarkFailed atomically transitions both the attachment relation and its
	// pending MediaAsset. Splitting these writes could strand a rejected asset
	// behind a still-pending attachment if the second SQL operation failed.
	_, err := p.Attachments.MarkFailed(ctx, item.BusinessID, item.AttachmentID)
	return err
}

