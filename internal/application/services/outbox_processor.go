package services

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
	"github.com/google/uuid"
)

const OutboundSendCommandType = "channel.send_message"

type OutboxProcessor struct {
	Outbox             ports.OutboxStore
	Resolver           ports.OutboundDeliveryResolver
	Provider           ports.ChannelProvider
	Messages           ports.ProviderAcceptanceRecorder
	CapabilityRecorder ports.VerifiedOutboundMediaCapabilityRecorder
	Owner              string
	LeaseFor           time.Duration
	Now                func() time.Time
}

func (p OutboxProcessor) Process(ctx context.Context, entryID string) error {
	if p.Outbox == nil || p.Resolver == nil || p.Provider == nil {
		log.Printf("[Worker] NOT_CONFIGURED outbox=%s", entryID)
		return errors.New("outbox processor dependencies are not configured")
	}
	if strings.TrimSpace(entryID) == "" {
		return errors.New("outbox entry id is required")
	}
	if p.Owner == "" {
		p.Owner = "worker"
	}
	if p.LeaseFor <= 0 {
		p.LeaseFor = 2 * time.Minute
	}
	if p.Now == nil {
		p.Now = time.Now
	}
	now := p.Now().UTC()
	claim, err := p.Outbox.Claim(ctx, entryID, ports.OutboxLease{Owner: p.Owner, Token: uuid.NewString(), ExpiresAt: now.Add(p.LeaseFor)})
	if err != nil {
		log.Printf("[Worker] CLAIM_ERROR outbox=%s err=%v", entryID, err)
		return err
	}
	if !claim.Claimed {
		return nil
	}
	record := claim.Record
	log.Printf("[Worker] CLAIMED outbox=%s business=%s type=%s", record.ID, record.BusinessID, record.CommandType)
	if record.CommandType != OutboundSendCommandType {
		log.Printf("[Worker] DEAD_LETTER outbox=%s code=unsupported_outbox_command", record.ID)
		return p.deadLetter(ctx, record, "unsupported_outbox_command")
	}
	delivery, err := p.Resolver.Resolve(ctx, record.BusinessID, record.OutboundMessageID)
	if err != nil {
		reason := "outbound_mapping_missing"
		if errors.Is(err, ErrRequiredCatalogMediaUnavailable) {
			reason = "required_catalog_media_unavailable"
		} else if errors.Is(err, ErrRequiredConversationMediaUnavailable) {
			reason = "required_conversation_media_unavailable"
		}
		log.Printf("[Worker] DEAD_LETTER outbox=%s outbound=%s code=%s", record.ID, record.OutboundMessageID, reason)
		return p.deadLetter(ctx, record, reason)
	}
	log.Printf("[Worker] PROVIDER_SEND_STARTED outbox=%s outbound=%s channel=%s attachments=%d", record.ID, record.OutboundMessageID, delivery.Channel, len(delivery.Attachments))
	result, err := p.Provider.SendMessage(ctx, ports.SendMessageCommand{ConnectionID: delivery.ConnectionID, ProviderAccountID: delivery.ProviderAccountID, ProviderConversationID: delivery.ProviderConversationID, Text: delivery.Text, Buttons: delivery.Buttons, Attachments: delivery.Attachments, Channel: delivery.Channel, IdempotencyKey: delivery.IdempotencyKey})
	if err != nil {
		log.Printf("[Worker] DEAD_LETTER outbox=%s code=provider_send_outcome_unknown err=%v", record.ID, err)
		return p.deadLetter(ctx, record, "provider_send_outcome_unknown")
	}
	resultCode := "provider_accepted"
	if p.Messages != nil {
		if result.ProviderMessageID == "" {
			log.Printf("[Worker] DEAD_LETTER outbox=%s code=provider_acceptance_missing_message_id", record.ID)
			return p.deadLetter(ctx, record, "provider_acceptance_missing_message_id")
		}
		if _, err := p.Messages.MarkProviderAccepted(ctx, record.BusinessID, record.OutboundMessageID, result.ProviderMessageID); err != nil {
			log.Printf("[Worker] DEAD_LETTER outbox=%s code=provider_acceptance_persistence_failed err=%v", record.ID, err)
			return p.deadLetter(ctx, record, "provider_acceptance_persistence_failed")
		}
	}
	if result.ProviderMessageID != "" {
		resultCode += ":" + result.ProviderMessageID
	}
	// A successful provider acceptance is the only runtime evidence used to
	// mark outbound media as verified for this exact channel connection.
	// Capability persistence is best-effort: it must never turn an already
	// accepted customer message into a failed delivery.
	if len(delivery.Attachments) > 0 && result.ProviderMessageID != "" && p.CapabilityRecorder != nil {
		if err := p.CapabilityRecorder.MarkOutboundMediaVerified(
			ctx,
			record.BusinessID,
			delivery.ConnectionID,
			p.Now().UTC(),
			"provider_send_accepted_with_media",
		); err != nil {
			log.Printf("[ChannelCapability] stage=outbound_media_verification_persist_failed business=%s connection=%s err=%v", record.BusinessID, delivery.ConnectionID, err)
		} else {
			log.Printf("[ChannelCapability] stage=outbound_media_verified business=%s connection=%s channel=%s", record.BusinessID, delivery.ConnectionID, delivery.Channel)
		}
	}
	_, err = p.Outbox.MarkCompleted(ctx, record.ID, ports.OutboxCompletion{Owner: owner(record, p.Owner), Token: token(record), ResultCode: resultCode, CompletedAt: p.Now().UTC(), UpdatedAt: p.Now().UTC()})
	if err != nil {
		log.Printf("[Worker] COMPLETE_ERROR outbox=%s err=%v", record.ID, err)
		return err
	}
	log.Printf("[Worker] PROVIDER_ACCEPTED outbox=%s outbound=%s provider_msg_id=%s attachments=%d delivery_confirmed=false", record.ID, record.OutboundMessageID, result.ProviderMessageID, len(delivery.Attachments))
	return nil
}

func (p OutboxProcessor) deadLetter(ctx context.Context, record ports.OutboxEntryRecord, code string) error {
	_, err := p.Outbox.MoveToDeadLetter(ctx, record.ID, ports.OutboxFailure{Owner: owner(record, p.Owner), Token: token(record), ErrorCode: code, UpdatedAt: p.Now().UTC()})
	return err
}

func owner(record ports.OutboxEntryRecord, fallback string) string {
	if record.LeaseOwner != nil && *record.LeaseOwner != "" {
		return *record.LeaseOwner
	}
	return fallback
}

func token(record ports.OutboxEntryRecord) string {
	if record.LeaseToken != nil {
		return *record.LeaseToken
	}
	return ""
}
