package ports

import (
	"context"
	"time"
)

// ConversationReference is a historical entity reference used to resolve
// follow-up language. It is not a current product selection or retrieval key.
type ConversationReference struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	CatalogID *string `json:"catalog_id,omitempty"`
	ItemID    *string `json:"item_id,omitempty"`
	Name      *string `json:"name,omitempty"`
}

// ConversationFocus is retained only to decode legacy focus JSON from older
// conversation_state rows. New code must use ConversationReference.
type ConversationFocus = ConversationReference

type ConversationStateRecord struct {
	BusinessID     string
	ConversationID string
	Focus          *ConversationReference  `json:"-"`
	Previous       []ConversationReference `json:"previous,omitempty"`
	Comparison     *ConversationComparison  `json:"-"`
	Preferences    []StatePreference
	Constraints    []StateConstraint
	Pending        []StatePending
	// Per ADR-039: Summary + Sliding Window hybrid context strategy.
	// Summary holds the LLM-generated running summary of older conversation
	// turns (anything older than the sliding window of recent messages).
	// SummaryTurnCount is the turn count at the time the summary was last
	// generated. The SummaryService regenerates the summary every N turns
	// (default N=4) and increments SummaryTurnCount accordingly.
	Summary          string
	SummaryTurnCount int
	// SummaryLastMessageID is the database message ID at the end of the
	// committed summary. Empty means an old, uncheckpointed summary.
	SummaryLastMessageID string
	Version              int64
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type ConversationComparison struct {
	Type string   `json:"type"`
	IDs  []string `json:"ids"`
}

type StatePreference struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Kind  string `json:"kind"`
}

type StateConstraint struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Kind  string `json:"kind"`
}

type StatePending struct {
	Field string `json:"field"`
	Kind  string `json:"kind"`
}

// ConversationSummaryCheckpointRepository atomically commits a summary only if
// the conversation state has not changed in the meantime. It avoids stale
// background summarizers overwriting newer conversational memory.
type ConversationSummaryCheckpointRepository interface {
	// EnsureSummaryState is an idempotent insert-only creation for conversations
	// that do not yet have a persisted memory row; it cannot overwrite another writer.
	EnsureSummaryState(ctx context.Context, businessID, conversationID string) (ConversationStateRecord, error)
	SaveSummaryIfVersion(ctx context.Context, businessID, conversationID string, expectedVersion int64, summary, lastMessageID string, coveredInbound int) (bool, error)
}

type ConversationStateRepository interface {
	Get(ctx context.Context, businessID, conversationID string) (ConversationStateRecord, error)
	UpsertValidated(ctx context.Context, record ConversationStateRecord) (ConversationStateRecord, error)
}
