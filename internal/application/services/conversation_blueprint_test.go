package services

import (
	"context"
	"testing"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/commands"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

// Handoff preserves the validated model response and updates the operational lifecycle.
func TestAutoReplyHandoffPreservesModelResponse(t *testing.T) {
	outbound := &fakeOutboundRepository{}
	outbox := &fakeOutboxStore{}
	service := NewAutoReplyService(
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: ports.CustomerSalesCapabilityHandoff, ResponseText: "model suggests subscribe"}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		outbound,
		outbox,
		fakeTransactionManager{},
	)
	// Per Item 4: wire AIUsage + Subscriptions so recordAIUsage doesn't fail.
	service.AIUsage = &stubAIUsageRepo{}
	service.Subscriptions = &stubSubscriptionsRepo{items: []ports.SubscriptionRecord{{ID: "sub-1", BusinessID: "business-1", Status: "ACTIVE"}}}
	service.AIPricing = &stubPricingRepoAlwaysFail{}
	service.NewID = func() string { return "test-id" }
	service.Validation = allowAllValidationPipeline()
	conversations := &fakeConversationRuntimeRepository{}
	service.Conversations = conversations
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "أريد الاشتراك", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !result.Enqueued || outbox.calls != 1 || result.Action != "human_request" {
		t.Fatalf("handoff must preserve its action and enqueue response, got %#v calls=%d", result, outbox.calls)
	}
	if !result.Decision.RequiresHuman {
		t.Fatal("handoff must require human follow-up")
	}
	if len(conversations.transitions) != 1 || conversations.transitions[0].State == nil ||
		*conversations.transitions[0].State != "waiting_human" {
		t.Fatalf("handoff response cannot be enqueued without waiting_human: %+v", conversations.transitions)
	}
	text, err := DecodeInlineTextContentReference(outbound.record.ContentReference)
	if err != nil || text != "model suggests subscribe" {
		t.Fatalf("outbound must preserve Gemini text, got %q err=%v", text, err)
	}

}

func TestAutoReplyHandoffBlockedWhenApprovalRequired(t *testing.T) {
	outbox := &fakeOutboxStore{}
	service := NewAutoReplyService(
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: ports.CustomerSalesCapabilityHandoff, ResponseText: "model text"}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		&fakeOutboundRepository{},
		outbox,
		fakeTransactionManager{},
	)
	service.Validation = allowAllValidationPipeline()
	service.Validation.CustomerSalesPolicy = stubCustomerSalesPolicy{decision: ports.CustomerSalesPolicyDecision{Decision: "requires_approval"}}
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "أريد الاشتراك", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if result.Enqueued || outbox.calls != 0 {
		t.Fatalf("approval-gated handoff must not send, got %#v calls=%d", result, outbox.calls)
	}
}
