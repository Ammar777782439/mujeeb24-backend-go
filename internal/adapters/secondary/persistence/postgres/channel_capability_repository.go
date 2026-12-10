package postgres

import (
	"context"
	"strings"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

type ChannelCapabilityRepository struct {
	adapter *Adapter
}

func NewChannelCapabilityRepository(adapter *Adapter) *ChannelCapabilityRepository {
	return &ChannelCapabilityRepository{adapter: adapter}
}

func (r *ChannelCapabilityRepository) ListByConnection(ctx context.Context, businessID, connectionID string) ([]ports.ChannelCapabilityRecord, error) {
	if r == nil || r.adapter == nil {
		return nil, ErrPoolClosed
	}
	if businessID == "" || connectionID == "" {
		return nil, invalidRepositoryInput("channel_capability.list_by_connection", "business and connection ids are required")
	}
	executor, err := r.adapter.Executor(ctx)
	if err != nil {
		return nil, err
	}
	var connectionExists bool
	if err := executor.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM channel_connections WHERE business_id = $1::uuid AND id = $2::uuid)`, businessID, connectionID).Scan(&connectionExists); err != nil {
		return nil, classifyRepositoryGetError("channel_capability.list_by_connection", err)
	}
	if !connectionExists {
		return nil, &RepositoryError{Operation: "channel_capability.list_by_connection", Kind: RepositoryNotFound}
	}
	rows, err := executor.Query(ctx, `SELECT c.connection_id::text, c.capability, c.enabled, c.checked_at, c.evidence_source FROM channel_connection_capabilities AS c WHERE c.connection_id = $1::uuid ORDER BY c.capability ASC`, connectionID)
	if err != nil {
		return nil, &RepositoryError{Operation: "channel_capability.list_by_connection", Kind: RepositoryInvalid, Err: err}
	}
	defer rows.Close()
	items := make([]ports.ChannelCapabilityRecord, 0)
	for rows.Next() {
		var item ports.ChannelCapabilityRecord
		if err := rows.Scan(&item.ConnectionID, &item.Name, &item.Enabled, &item.CheckedAt, &item.EvidenceSource); err != nil {
			return nil, &RepositoryError{Operation: "channel_capability.list_by_connection", Kind: RepositoryInvalid, Err: err}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, &RepositoryError{Operation: "channel_capability.list_by_connection", Kind: RepositoryInvalid, Err: err}
	}
	return items, nil
}

// MarkOutboundMediaVerified is called only after the provider has accepted a
// message with at least one media attachment. It is tenant-scoped and refuses
// to write against a missing, inactive, or cross-business connection.
func (r *ChannelCapabilityRepository) MarkOutboundMediaVerified(ctx context.Context, businessID, connectionID string, checkedAt time.Time, evidenceSource string) error {
	if r == nil || r.adapter == nil {
		return ErrPoolClosed
	}
	if strings.TrimSpace(businessID) == "" || strings.TrimSpace(connectionID) == "" {
		return invalidRepositoryInput("channel_capability.mark_outbound_media_verified", "business and connection ids are required")
	}
	evidenceSource = strings.TrimSpace(evidenceSource)
	if evidenceSource == "" {
		return invalidRepositoryInput("channel_capability.mark_outbound_media_verified", "evidence source is required")
	}
	if checkedAt.IsZero() {
		return invalidRepositoryInput("channel_capability.mark_outbound_media_verified", "checked_at is required")
	}
	executor, err := r.adapter.Executor(ctx)
	if err != nil {
		return err
	}
	var recordedConnectionID string
	err = executor.QueryRow(ctx, `
		INSERT INTO channel_connection_capabilities
			(connection_id, capability, enabled, checked_at, evidence_source)
		SELECT cc.id, 'media_outbound', TRUE, $3, $4
		FROM channel_connections AS cc
		WHERE cc.business_id = $1::uuid
		  AND cc.id = $2::uuid
		  AND cc.status = 'active'
		ON CONFLICT (connection_id, capability)
		DO UPDATE SET
			enabled = EXCLUDED.enabled,
			checked_at = EXCLUDED.checked_at,
			evidence_source = EXCLUDED.evidence_source
		RETURNING connection_id::text
	`, businessID, connectionID, checkedAt.UTC(), evidenceSource).Scan(&recordedConnectionID)
	if err != nil {
		return classifyRepositoryGetError("channel_capability.mark_outbound_media_verified", err)
	}
	return nil
}

// InitializeForConnectedChannel records capabilities declared by the
// SocialAPI unified inbox contract as soon as the matching connection is
// active. The contract documents attachments on the shared send-message
// endpoint; actual provider acceptance is recorded later by the outbox worker.
func (r *ChannelCapabilityRepository) InitializeForConnectedChannel(ctx context.Context, businessID, connectionID, providerRef, channel string, checkedAt time.Time) error {
	if r == nil || r.adapter == nil {
		return ErrPoolClosed
	}
	if strings.TrimSpace(businessID) == "" || strings.TrimSpace(connectionID) == "" {
		return invalidRepositoryInput("channel_capability.initialize_connected", "business and connection ids are required")
	}
	providerRef = strings.ToLower(strings.TrimSpace(providerRef))
	channel = strings.ToLower(strings.TrimSpace(channel))
	if providerRef != "socialapi" {
		return invalidRepositoryInput("channel_capability.initialize_connected", "unsupported capability provider")
	}
	switch channel {
	case "facebook", "instagram", "whatsapp":
	default:
		return invalidRepositoryInput("channel_capability.initialize_connected", "unsupported social channel")
	}
	if checkedAt.IsZero() {
		return invalidRepositoryInput("channel_capability.initialize_connected", "checked_at is required")
	}
	executor, err := r.adapter.Executor(ctx)
	if err != nil {
		return err
	}
	const evidence = "provider_contract:socialapi.inbox.send_message.attachments"
	var recordedConnectionID string
	err = executor.QueryRow(ctx, `
		INSERT INTO channel_connection_capabilities
			(connection_id, capability, enabled, checked_at, evidence_source)
		SELECT cc.id, 'media_outbound', TRUE, $5, $6
		FROM channel_connections AS cc
		WHERE cc.business_id = $1::uuid
		  AND cc.id = $2::uuid
		  AND cc.provider_ref = $3
		  AND cc.channel = $4
		  AND cc.status = 'active'
		ON CONFLICT (connection_id, capability)
		DO UPDATE SET
			enabled = CASE
				WHEN channel_connection_capabilities.evidence_source IN ('manual_operator_test', 'provider_send_accepted_with_media')
				THEN channel_connection_capabilities.enabled
				ELSE EXCLUDED.enabled
			END,
			checked_at = CASE
				WHEN channel_connection_capabilities.evidence_source IN ('manual_operator_test', 'provider_send_accepted_with_media')
				THEN channel_connection_capabilities.checked_at
				ELSE EXCLUDED.checked_at
			END,
			evidence_source = CASE
				WHEN channel_connection_capabilities.evidence_source IN ('manual_operator_test', 'provider_send_accepted_with_media')
				THEN channel_connection_capabilities.evidence_source
				ELSE EXCLUDED.evidence_source
			END
		RETURNING connection_id::text
	`, businessID, connectionID, providerRef, channel, checkedAt.UTC(), evidence).Scan(&recordedConnectionID)
	if err != nil {
		return classifyRepositoryGetError("channel_capability.initialize_connected", err)
	}
	return nil
}

var _ ports.ChannelCapabilityRepository = (*ChannelCapabilityRepository)(nil)
var _ ports.VerifiedOutboundMediaCapabilityRecorder = (*ChannelCapabilityRepository)(nil)
var _ ports.ChannelCapabilityInitializer = (*ChannelCapabilityRepository)(nil)
var _ ports.VerifiedOutboundMediaCapabilityRecorder = (*ChannelCapabilityRepository)(nil)
