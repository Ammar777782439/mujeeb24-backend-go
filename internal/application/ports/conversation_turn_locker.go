package ports

import "context"

// ConversationTurnLocker serializes customer-sales execution for one
// (business, conversation) pair across all API instances. Implementations must
// release the lease/lock when the returned function is called.
type ConversationTurnLocker interface {
	Acquire(ctx context.Context, businessID, conversationID string) (release func() error, err error)
}
