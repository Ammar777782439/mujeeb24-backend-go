package ports

import (
	"context"
	"time"
)

type ChannelCapabilityRecord struct {
	ConnectionID   string
	Name           string
	Enabled        bool
	CheckedAt      time.Time
	EvidenceSource *string
}

type ChannelCapabilityRepository interface {
	ListByConnection(ctx context.Context, businessID, connectionID string) ([]ChannelCapabilityRecord, error)
}

// VerifiedOutboundMediaCapabilityRecorder records capability only after the
// provider has accepted an outbound message containing media.
type VerifiedOutboundMediaCapabilityRecorder interface {
	MarkOutboundMediaVerified(ctx context.Context, businessID, connectionID string, checkedAt time.Time, evidenceSource string) error
}
