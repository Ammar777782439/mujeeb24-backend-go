package services

import (
	"context"
	"testing"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/commands"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

// fakeAIRuntime was removed; tests now use FakeCustomerSalesDecisionPort (defined in
// fake_contract_runtime.go) which returns ports.CapabilityDecision per contract ④ §4.

type fakeDecisionRepository struct {
	record ports.AIDecisionRecord
	err    error
}

func (f *fakeDecisionRepository) CreateProposed(_ context.Context, draft ports.AIDecisionDraft) (ports.AIDecisionRecord, error) {
	if f.err != nil {
		return ports.AIDecisionRecord{}, f.err
	}
	f.record = ports.AIDecisionRecord{
		ID: draft.ID, BusinessID: draft.BusinessID, ConversationID: draft.ConversationID,
		SourceMessageReference: draft.SourceMessageReference, IntentBase: draft.IntentBase,
		DomainContext: draft.DomainContext, Entities: draft.Entities, EvidenceReferences: draft.EvidenceReferences,
		RequestedAction: draft.RequestedAction, RequestedCapability: draft.RequestedCapability, EffectiveCapability: draft.EffectiveCapability, ConfidenceValue: draft.ConfidenceValue, ConfidenceBand: draft.ConfidenceBand,
		RequiresHuman: draft.RequiresHuman, MissingInformation: draft.MissingInformation, ReasonCodes: draft.ReasonCodes,
		PolicyVersion: draft.PolicyVersion, ModelReference: draft.ModelReference, SchemaVersion: draft.SchemaVersion,
		Lifecycle: draft.Lifecycle, PolicyDecision: draft.PolicyDecision, ExecutionReference: draft.ExecutionReference, CorrelationID: draft.CorrelationID,
		CausationID: draft.CausationID, ExpiresAt: draft.ExpiresAt, CreatedAt: draft.CreatedAt, UpdatedAt: draft.UpdatedAt,
		ResourceVersion: 1,
	}
	return f.record, nil
}

func (f *fakeDecisionRepository) List(context.Context, ports.AIDecisionFilter) (ports.AIDecisionPage, error) {
	return ports.AIDecisionPage{}, nil
}
func (f *fakeDecisionRepository) Get(context.Context, string, string) (ports.AIDecisionRecord, error) {
	return ports.AIDecisionRecord{}, nil
}
func (f *fakeDecisionRepository) RequestHumanReview(context.Context, ports.HumanReviewPatch) (ports.AIDecisionRecord, error) {
	return ports.AIDecisionRecord{}, nil
}

func (f *fakeDecisionRepository) MarkExecuted(_ context.Context, patch ports.AIDecisionExecutionPatch) (ports.AIDecisionRecord, error) {
	if f.err != nil {
		return ports.AIDecisionRecord{}, f.err
	}
	f.record.Lifecycle = "executed"
	f.record.ExecutionReference = &patch.ExecutionReference
	f.record.ExecutedAt = &patch.ExecutedAt
	f.record.Outcome = &patch.Outcome
	f.record.ResourceVersion++
	return f.record, nil
}

type fakeReferenceRepository struct {
	record ports.ConversationReferenceRecord
}

func (f fakeReferenceRepository) GetByID(context.Context, string, string) (ports.ConversationReferenceRecord, error) {
	return f.record, nil
}

func (f fakeReferenceRepository) GetCurrentByConversation(context.Context, string, string, string) (ports.ConversationReferenceRecord, error) {
	return f.record, nil
}

type fakeOutboundRepository struct {
	record ports.OutboundMessageRecord
}

func (f *fakeOutboundRepository) CreatePending(_ context.Context, draft ports.OutboundMessageDraft) (ports.OutboundMessageRecord, error) {
	f.record = ports.OutboundMessageRecord{ID: draft.ID, BusinessID: draft.BusinessID, ConversationID: draft.ConversationID, ConversationReferenceID: draft.ConversationReferenceID, ConnectionID: draft.ConnectionID, ProviderRef: draft.ProviderRef, Channel: draft.Channel, Origin: draft.Origin, Direction: "outbound", Transport: draft.Transport, ContentReference: draft.ContentReference, ProviderIdempotencyKey: draft.ProviderIdempotencyKey, Status: "pending", CorrelationID: draft.CorrelationID, CausationID: draft.CausationID}
	return f.record, nil
}
func (f *fakeOutboundRepository) GetByID(context.Context, string, string) (ports.OutboundMessageRecord, error) {
	return f.record, nil
}

type fakeOutboxStore struct {
	record ports.OutboxEntryRecord
	calls  int
}

func (f *fakeOutboxStore) ListClaimable(context.Context, int) ([]ports.OutboxEntryRecord, error) {
	return nil, nil
}

func (f *fakeOutboxStore) Enqueue(_ context.Context, draft ports.OutboxEntryDraft) (ports.OutboxEntryRecord, error) {
	f.calls++
	f.record = ports.OutboxEntryRecord{ID: draft.ID, BusinessID: draft.BusinessID, OutboundMessageID: draft.OutboundMessageID, CommandType: draft.CommandType, DedupeKey: draft.DedupeKey, Status: "pending", AvailableAt: draft.AvailableAt, CreatedAt: draft.CreatedAt, UpdatedAt: draft.UpdatedAt}
	return f.record, nil
}
func (f *fakeOutboxStore) Get(context.Context, string, string) (ports.OutboxEntryRecord, error) {
	return f.record, nil
}
func (f *fakeOutboxStore) List(context.Context, ports.OutboxFilter) (ports.OutboxPage, error) {
	return ports.OutboxPage{}, nil
}
func (f *fakeOutboxStore) Claim(context.Context, string, ports.OutboxLease) (ports.OutboxClaimResult, error) {
	return ports.OutboxClaimResult{}, nil
}
func (f *fakeOutboxStore) MarkCompleted(context.Context, string, ports.OutboxCompletion) (ports.OutboxEntryRecord, error) {
	return f.record, nil
}
func (f *fakeOutboxStore) MarkRetryableFailure(context.Context, string, ports.OutboxFailure) (ports.OutboxEntryRecord, error) {
	return f.record, nil
}
func (f *fakeOutboxStore) MoveToDeadLetter(context.Context, string, ports.OutboxFailure) (ports.OutboxEntryRecord, error) {
	return f.record, nil
}
func (f *fakeOutboxStore) Requeue(context.Context, string, time.Time, time.Time) (ports.OutboxEntryRecord, error) {
	return f.record, nil
}

type fakeTransactionManager struct{}

func (fakeTransactionManager) Within(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeConversationRuntimeRepository struct {
	transitions []ports.ConversationLifecycleTransition
}

func (f *fakeConversationRuntimeRepository) List(context.Context, string, string, string, string, *string, int, string) (ports.ConversationPage, error) {
	return ports.ConversationPage{}, nil
}

func (f *fakeConversationRuntimeRepository) Update(context.Context, ports.ConversationUpdate) (ports.ConversationRecord, error) {
	return ports.ConversationRecord{}, nil
}

func (f *fakeConversationRuntimeRepository) AdvanceVersion(context.Context, string, string, int64) (ports.ConversationRecord, error) {
	return ports.ConversationRecord{}, nil
}

func (f *fakeConversationRuntimeRepository) TransitionLifecycle(_ context.Context, transition ports.ConversationLifecycleTransition) (ports.ConversationRecord, error) {
	f.transitions = append(f.transitions, transition)
	return ports.ConversationRecord{
		BusinessID: transition.BusinessID,
		ID:         transition.ConversationID,
	}, nil
}

// UpdateLastGeminiInteractionID satisfies the contract ③ §4 method added to
// ports.ConversationRuntimeRepository. Tests don't exercise Gemini chaining
// end-to-end; this no-op allows the fake to satisfy the interface.
func (f *fakeConversationRuntimeRepository) UpdateLastGeminiInteractionID(_ context.Context, _, _, _ string) error {
	return nil
}

// TestSafeAutoReplyRuntimeProducesStructuredAnswer was removed: SafeAutoReplyRuntime
// was a stub runtime that violated contract ④ §4 (it produced a non-contract-aligned
// AIDecisionProposal). The contract-aligned path uses ContractClient.DecideContract
// which produces CapabilityDecision with capability+response_text+selected[].

func TestAutoReplyServicePersistsDecisionAndEnqueuesAnswerAtomically(t *testing.T) {
	decisions := &fakeDecisionRepository{}
	outbound := &fakeOutboundRepository{}
	outbox := &fakeOutboxStore{}
	messages := &fakeMessageRepository{}
	convRepo := &fakeConversationRuntimeRepository{}
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	service := NewAutoReplyService(
		NewFakeCustomerSalesDecisionPort("تم استلام رسالتك"),
		decisions,
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		outbound,
		outbox,
		fakeTransactionManager{},
	)
	service.MessageRepository = messages
	service.Conversations = convRepo
	// Per Item 4: wire AIUsage + Subscriptions so recordAIUsage doesn't fail.
	service.AIUsage = &stubAIUsageRepo{}
	service.Subscriptions = &stubSubscriptionsRepo{items: []ports.SubscriptionRecord{{ID: "sub-1", BusinessID: "business-1", Status: "ACTIVE"}}}
	service.AIPricing = &stubPricingRepoAlwaysFail{}
	service.Now = func() time.Time { return now }
	ids := []string{"decision-1", "outbound-1", "msg-1", "outbox-1", "test-id"}
	service.NewID = func() string {
		value := ids[0]
		ids = ids[1:]
		return value
	}

	service.Validation = allowAllValidationPipeline()
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}, CorrelationID: "not-a-uuid"}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "مرحبا", Channel: "facebook", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !result.Enqueued || result.Action != "answer" || result.Decision.ID != "decision-1" || result.OutboundMessageID != "outbound-1" || result.OutboxEntryID != "outbox-1" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.Decision.Lifecycle != "executed" || decisions.record.Lifecycle != "executed" || decisions.record.ExecutedAt == nil ||
		decisions.record.ExecutionReference == nil || *decisions.record.ExecutionReference != "outbound-1" {
		t.Fatalf("executed decision lifecycle was not persisted after enqueue: %+v", decisions.record)
	}
	text, err := DecodeInlineTextContentReference(outbound.record.ContentReference)
	if err != nil || text != "تم استلام رسالتك" {
		t.Fatalf("content reference text=%q err=%v", text, err)
	}
	if outbound.record.Status != "pending" || outbound.record.Origin != "ai" || outbound.record.Transport != "provider" || outbox.record.CommandType != OutboundSendCommandType || outbox.record.DedupeKey != "auto-reply:inbound-1" || outbox.calls != 1 {
		t.Fatalf("unexpected persistence: outbound=%#v outbox=%#v calls=%d", outbound.record, outbox.record, outbox.calls)
	}
	if messages.recorded.ID == "" || messages.recorded.Origin != "ai" || messages.recorded.Direction != "outbound" {
		t.Fatalf("unexpected communication message: %#v", messages.recorded)
	}
	if messages.recorded.OutboundMessageID == nil || *messages.recorded.OutboundMessageID != "outbound-1" {
		t.Fatalf("expected communication message outbound_message_id outbound-1, got %v", messages.recorded.OutboundMessageID)
	}
	if len(convRepo.transitions) != 1 {
		t.Fatalf("expected 1 conversation transition, got %d", len(convRepo.transitions))
	}
	tr := convRepo.transitions[0]
	if tr.BusinessID != "business-1" || tr.ConversationID != "conversation-1" || tr.State == nil || *tr.State != "waiting_customer" || tr.Ownership == nil || *tr.Ownership != "ai" {
		t.Errorf("unexpected conversation transition: %#v", tr)
	}
}

// TestAutoReplyServiceDoesNotEnqueueNonAnswerDecision verifies per contract ⑥ §21
// that unimplemented draft capabilities never enqueue an outbound message.
func TestAutoReplyServiceDoesNotEnqueueNonAnswerDecision(t *testing.T) {
	outbox := &fakeOutboxStore{}
	service := NewAutoReplyService(
		// No B2C draft executor exists; an unimplemented capability must be blocked.
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: "create_lead_draft", ResponseText: "تم تجهيز مسودة العميل المحتمل"}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		&fakeOutboundRepository{},
		outbox,
		fakeTransactionManager{},
	)
	service.Validation = allowAllValidationPipeline()
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "أحتاج مساعدة", Channel: "facebook", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if result.Enqueued || outbox.calls != 0 || result.Action != "no_action" {
		t.Fatalf("unexpected non-answer result=%#v outbox_calls=%d", result, outbox.calls)
	}
}

func TestAutoReplyServiceEnqueuesAllowedClarification(t *testing.T) {
	outbox := &fakeOutboxStore{}
	service := NewAutoReplyService(
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: ports.CustomerSalesCapabilityAsk, ResponseText: "أي باقة تقصد؟"}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		&fakeOutboundRepository{},
		outbox,
		fakeTransactionManager{},
	)
	// Per Item 4: wire AIUsage + Subscriptions so recordAIUsage doesn't fail.
	service.AIUsage = &stubAIUsageRepo{}
	service.Subscriptions = &stubSubscriptionsRepo{items: []ports.SubscriptionRecord{{ID: "sub-1", BusinessID: "business-1", Status: "ACTIVE"}}}
	service.AIPricing = &stubPricingRepoAlwaysFail{}
	service.NewID = func() string { return "test-id" }
	service.Validation = allowAllValidationPipeline()
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "كم سعرها؟", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !result.Enqueued || outbox.calls != 1 || result.Action != "clarification" || result.OutboundMessageID == "" {
		t.Fatalf("allowed clarification must be enqueued, got %#v outbox_calls=%d", result, outbox.calls)
	}
}

// TestAutoReplyServiceRejectsEmptyClarificationText verifies per contract ④ §4
// that the structured output must include a non-empty response_text for the
// clarification action. The Gemini Structured Output schema enforces this at
// the API level; Mujeeb additionally validates via ValidationPipeline per
// contract ⑥ §3.
func TestAutoReplyServiceRejectsEmptyClarificationText(t *testing.T) {
	service := NewAutoReplyService(
		// Per contract ④ §4, clarification action requires non-empty response_text.
		// We set ResponseText empty to simulate a malformed Gemini output (which
		// the API schema would normally reject; we test the secondary Mujeeb gate).
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: ports.CustomerSalesCapabilityAsk, ResponseText: ""}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		&fakeOutboundRepository{},
		&fakeOutboxStore{},
		fakeTransactionManager{},
	)
	_, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "كم سعرها؟", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err == nil {
		t.Fatal("empty clarification text must fail validation")
	}
}

type stubCustomerSalesContextBuilder struct {
	context ports.CustomerSalesContext
}

func (s stubCustomerSalesContextBuilder) Build(context.Context, ports.CustomerSalesContextInput) (ports.CustomerSalesContext, error) {
	return s.context, nil
}

type allowAllReferenceValidator struct{}

func (allowAllReferenceValidator) ValidateItemReference(context.Context, string, string, []string) error {
	return nil
}
func (allowAllReferenceValidator) ValidateVariantReference(context.Context, string, string, []string) error {
	return nil
}
func (allowAllReferenceValidator) ValidateOfferReference(context.Context, string, string, []string) error {
	return nil
}

type allowAllTenantValidator struct{}

func (allowAllTenantValidator) ValidateItemOwnership(context.Context, string, string) error {
	return nil
}
func (allowAllTenantValidator) ValidateVariantOwnership(context.Context, string, string) error {
	return nil
}
func (allowAllTenantValidator) ValidateOfferOwnership(context.Context, string, string) error {
	return nil
}

type allowAllCustomerSalesPolicy struct{}

func (allowAllCustomerSalesPolicy) Evaluate(context.Context, ports.CapabilityDecision, *ports.CustomerSalesContext) ports.CustomerSalesPolicyDecision {
	return ports.CustomerSalesPolicyDecision{Decision: "allowed", Reason: "test policy"}
}

func allowAllValidationPipeline() *ValidationPipeline {
	return NewValidationPipeline(
		allowAllReferenceValidator{},
		allowAllTenantValidator{},
		allowAllCustomerSalesPolicy{},
		nil,
	)
}

type stubStateRepository struct {
	record ports.ConversationStateRecord
	saved  *ports.ConversationStateRecord
}

func (s *stubStateRepository) Get(context.Context, string, string) (ports.ConversationStateRecord, error) {
	return s.record, nil
}

func (s *stubStateRepository) UpsertValidated(_ context.Context, record ports.ConversationStateRecord) (ports.ConversationStateRecord, error) {
	s.saved = &record
	return record, nil
}

// End-to-end regression for the blocked greeting: legacy focus on Basic must
// not block a general answer citing both offers; validated selections become
// historical references and the old focus/comparison selectors are cleared.
func TestAutoReplyServiceEnqueuesGeneralAnswerAfterFocus(t *testing.T) {
	states := &stubStateRepository{record: ports.ConversationStateRecord{
		BusinessID: "business-1", ConversationID: "conversation-1",
		Focus: &ports.ConversationFocus{Type: "offer", ID: "offer-basic", ItemID: stringPtr("item-basic")},
	}}
	outbox := &fakeOutboxStore{}
	service := NewAutoReplyService(
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: ports.CustomerSalesCapabilityRespondWithoutAction, ResponseText: "الباقات: الأساسية والاحترافية", Selected: []ports.SelectedReference{{ItemID: "item-basic", OfferID: stringPtr("offer-basic")}, {ItemID: "item-pro", OfferID: stringPtr("offer-pro")}}}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{record: ports.ConversationReferenceRecord{ID: "reference-1", BusinessID: "business-1", ConversationID: "conversation-1", System: "socialapi", ProviderRef: "socialapi", ResourceID: "provider-conversation-1", ConnectionID: stringPtr("connection-1"), IsCurrent: true, MappingStatus: "active"}},
		&fakeOutboundRepository{},
		outbox,
		fakeTransactionManager{},
	)
	service.CustomerSalesContextBuilder = stubCustomerSalesContextBuilder{context: ports.CustomerSalesContext{
		CatalogEvidence: []ports.CustomerSalesCatalogEvidence{
			{Reference: "item-basic", CatalogReference: "cat-1"},
			{Reference: "item-pro", CatalogReference: "cat-1"},
		},
		OfferEvidence: []ports.CustomerSalesOfferEvidence{
			{Reference: "offer-basic", CatalogItemReference: "item-basic"},
			{Reference: "offer-pro", CatalogItemReference: "item-pro"},
		},
		ConversationState: &states.record,
	}}
	service.StateRepository = states
	// Per Item 4: wire AIUsage + Subscriptions so recordAIUsage doesn't fail.
	service.AIUsage = &stubAIUsageRepo{}
	service.Subscriptions = &stubSubscriptionsRepo{items: []ports.SubscriptionRecord{{ID: "sub-1", BusinessID: "business-1", Status: "ACTIVE"}}}
	service.AIPricing = &stubPricingRepoAlwaysFail{}
	service.NewID = func() string { return "test-id" }
	service.Validation = allowAllValidationPipeline()
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "السلام عليكم، ايش الباقات الي عندكم؟", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !result.Enqueued || outbox.calls != 1 || result.Action != "answer" {
		t.Fatalf("general answer must be enqueued, got %#v outbox_calls=%d", result, outbox.calls)
	}
	if states.saved == nil || states.saved.Focus != nil || states.saved.Comparison != nil {
		t.Fatalf("legacy focus/comparison selectors were not cleared after validated selection: %#v", states.saved)
	}
	if len(states.saved.Previous) != 2 {
		t.Fatalf("expected both selected items to be retained as history references, got %#v", states.saved.Previous)
	}
}

func TestAutoReplyServiceHandlesHumanOwnership(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1", Ownership: "human"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1"}},
		contextCatalogRepository{},
		contextMessageRepository{},
	)

	service := NewAutoReplyService(
		NewFakeCustomerSalesDecisionPort("Hello"),
		&fakeDecisionRepository{},
		fakeReferenceRepository{},
		&fakeOutboundRepository{},
		&fakeOutboxStore{},
		fakeTransactionManager{},
	)
	service.CustomerSalesContextBuilder = builder

	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{
		Meta:                   commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}},
		ConversationID:         "conversation-1",
		SourceMessageReference: "msg-1",
		Text:                   "hello",
		Channel:                "whatsapp",
		ProviderRef:            "provider-1",
	})
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if result.Action != "no_action" || result.Enqueued {
		t.Fatalf("expected no_action for human owned conversation, got %s (enqueued=%v)", result.Action, result.Enqueued)
	}
}

func TestAutoReplyServiceHandlesWaitingHuman(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1", State: "waiting_human"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1"}},
		contextCatalogRepository{},
		contextMessageRepository{},
	)

	service := NewAutoReplyService(
		NewFakeCustomerSalesDecisionPort("Hello"),
		&fakeDecisionRepository{},
		fakeReferenceRepository{},
		&fakeOutboundRepository{},
		&fakeOutboxStore{},
		fakeTransactionManager{},
	)
	service.CustomerSalesContextBuilder = builder

	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{
		Meta:                   commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}},
		ConversationID:         "conversation-1",
		SourceMessageReference: "msg-1",
		Text:                   "hello",
		Channel:                "whatsapp",
		ProviderRef:            "provider-1",
	})
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if result.Action != "no_action" || result.Enqueued {
		t.Fatalf("expected no_action for waiting_human conversation, got %s (enqueued=%v)", result.Action, result.Enqueued)
	}
}

func TestAutoReplyServiceRejectsUnimplementedOrderDraft(t *testing.T) {
	outbox := &fakeOutboxStore{}
	convRepo := &fakeConversationRuntimeRepository{}
	service := NewAutoReplyService(
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: "create_order_draft", ResponseText: "تم تجهيز مسودة الطلب"}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{},
		&fakeOutboundRepository{},
		outbox,
		fakeTransactionManager{},
	)
	service.Conversations = convRepo
	// Per Item 4: wire AIUsage + Subscriptions so recordAIUsage doesn't fail.
	service.AIUsage = &stubAIUsageRepo{}
	service.Subscriptions = &stubSubscriptionsRepo{items: []ports.SubscriptionRecord{{ID: "sub-1", BusinessID: "business-1", Status: "ACTIVE"}}}
	service.AIPricing = &stubPricingRepoAlwaysFail{}
	service.NewID = func() string { return "test-id" }
	service.Validation = allowAllValidationPipeline()
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "أريد شراء هذا", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if result.Enqueued || outbox.calls != 0 || result.Action != "no_action" {
		t.Fatalf("unexpected result for order_draft=%#v outbox_calls=%d", result, outbox.calls)
	}
	if len(convRepo.transitions) != 0 {
		t.Fatal("unimplemented draft must not change conversation state")
	}
}

func TestAutoReplyServiceRejectsUnimplementedLeadDraft(t *testing.T) {
	outbox := &fakeOutboxStore{}
	convRepo := &fakeConversationRuntimeRepository{}
	service := NewAutoReplyService(
		&FakeCustomerSalesDecisionPort{Decision: ports.CapabilityDecision{Capability: "create_lead_draft", ResponseText: "تم تجهيز مسودة العميل المحتمل"}},
		&fakeDecisionRepository{},
		fakeReferenceRepository{},
		&fakeOutboundRepository{},
		outbox,
		fakeTransactionManager{},
	)
	service.Conversations = convRepo
	// Per Item 4: wire AIUsage + Subscriptions so recordAIUsage doesn't fail.
	service.AIUsage = &stubAIUsageRepo{}
	service.Subscriptions = &stubSubscriptionsRepo{items: []ports.SubscriptionRecord{{ID: "sub-1", BusinessID: "business-1", Status: "ACTIVE"}}}
	service.AIPricing = &stubPricingRepoAlwaysFail{}
	service.NewID = func() string { return "test-id" }
	service.Validation = allowAllValidationPipeline()
	result, err := service.Handle(context.Background(), commands.AutoReplyCommand{Meta: commands.CommandMeta{Actor: commands.ActorContext{BusinessID: "business-1"}}, ConversationID: "conversation-1", SourceMessageReference: "inbound-1", Text: "مهتم بالخدمة", Channel: "whatsapp", ProviderRef: "socialapi"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if result.Enqueued || outbox.calls != 0 || result.Action != "no_action" {
		t.Fatalf("unexpected result for lead_draft=%#v outbox_calls=%d", result, outbox.calls)
	}
	if len(convRepo.transitions) != 0 {
		t.Fatal("unimplemented draft must not change conversation state")
	}
}

func TestPersistValidatedProposalStateStoresReferencesWithoutCurrentFocus(t *testing.T) {
	states := &stubStateRepository{record: ports.ConversationStateRecord{
		BusinessID:     "business-1",
		ConversationID: "conversation-1",
		Focus:          &ports.ConversationFocus{Type: "item", ID: "old-item"},
		Previous:       []ports.ConversationFocus{{Type: "item", ID: "older-item"}},
		Comparison:     &ports.ConversationComparison{Type: "selected_set", IDs: []string{"old-item", "older-item"}},
	}}
	service := &AutoReplyService{StateRepository: states}
	variantID := "variant-current"
	offerID := "offer-current"
	ctx := &ports.CustomerSalesContext{CatalogEvidence: []ports.CustomerSalesCatalogEvidence{{
		Reference: "item-current", Name: "الباقة الحالية",
	}}}
	proposal := ports.CapabilityDecision{Selected: []ports.SelectedReference{{
		ItemID: "item-current", VariantID: &variantID, OfferID: &offerID,
	}}}
	if err := service.persistValidatedProposalState(context.Background(), &states.record, "business-1", "conversation-1", proposal, ctx); err != nil {
		t.Fatalf("persistValidatedProposalState: %v", err)
	}
	if states.saved == nil {
		t.Fatal("expected state to be persisted")
	}
	if states.saved.Focus != nil || states.saved.Comparison != nil {
		t.Fatalf("legacy focus/comparison selectors were not cleared: %#v", states.saved)
	}
	if len(states.saved.Previous) != 5 {
		t.Fatalf("expected prior focus, comparison members, existing reference and new selection to be retained, got %#v", states.saved.Previous)
	}
	comparisonMembers := 0
	for _, reference := range states.saved.Previous {
		if reference.Type == "comparison_member" {
			comparisonMembers++
		}
	}
	if comparisonMembers != 2 {
		t.Fatalf("legacy comparison members were not preserved as opaque historical references: %#v", states.saved.Previous)
	}
	last := states.saved.Previous[len(states.saved.Previous)-1]
	if last.Type != "offer" || last.ID != offerID || last.ItemID == nil || *last.ItemID != "item-current" {
		t.Fatalf("selected offer was not preserved as a historical reference: %#v", last)
	}
}

func TestPersistValidatedProposalStateClearsLegacyFocusWithoutNewSelection(t *testing.T) {
	states := &stubStateRepository{record: ports.ConversationStateRecord{
		BusinessID:     "business-1",
		ConversationID: "conversation-1",
		Focus:          &ports.ConversationFocus{Type: "item", ID: "legacy-item", Name: stringPtr("منتج سابق")},
		Comparison:     &ports.ConversationComparison{Type: "selected_set", IDs: []string{"legacy-item", "another-item"}},
	}}
	service := &AutoReplyService{StateRepository: states}
	if err := service.persistValidatedProposalState(
		context.Background(),
		&states.record,
		"business-1",
		"conversation-1",
		ports.CapabilityDecision{},
		nil,
	); err != nil {
		t.Fatalf("persistValidatedProposalState: %v", err)
	}
	if states.saved == nil {
		t.Fatal("expected legacy state to be migrated")
	}
	if states.saved.Focus != nil || states.saved.Comparison != nil {
		t.Fatalf("legacy selectors remained after a turn without selection: %#v", states.saved)
	}
	if len(states.saved.Previous) != 3 {
		t.Fatalf("legacy focus and comparison references were not retained as history: %#v", states.saved.Previous)
	}
	if states.saved.Previous[0].Type != "item" || states.saved.Previous[0].ID != "legacy-item" ||
		states.saved.Previous[1].Type != "comparison_member" || states.saved.Previous[1].ID != "legacy-item" ||
		states.saved.Previous[2].Type != "comparison_member" || states.saved.Previous[2].ID != "another-item" {
		t.Fatalf("legacy state migration produced unexpected historical references: %#v", states.saved.Previous)
	}
}
