package services

import (
	"context"
	"testing"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

type contextBusinessRepository struct{ record ports.BusinessRecord }

func (r contextBusinessRepository) GetByID(context.Context, string) (ports.BusinessRecord, error) {
	return r.record, nil
}

type contextConversationRepository struct{ record ports.ConversationRecord }

func (r contextConversationRepository) GetByID(context.Context, string, string) (ports.ConversationRecord, error) {
	return r.record, nil
}

type contextCustomerRepository struct{ record ports.CustomerRecord }

func (r contextCustomerRepository) GetByID(context.Context, string, string) (ports.CustomerRecord, error) {
	return r.record, nil
}

type contextMessageRepository struct{ page ports.MessagePage }

func (r contextMessageRepository) Record(context.Context, ports.CommunicationMessageDraft) (ports.CommunicationMessageRecord, error) {
	return ports.CommunicationMessageRecord{}, nil
}
func (r contextMessageRepository) ListByConversation(context.Context, string, string, int, string) (ports.MessagePage, error) {
	return r.page, nil
}

type contextCatalogRepository struct {
	catalogs ports.CatalogPage
	items    map[string]ports.CatalogItemPage
	offers   map[string]ports.OfferPage
	variants map[string]ports.VariantPage
}

func (r contextCatalogRepository) ListCatalogs(context.Context, string, string, int, string) (ports.CatalogPage, error) {
	return r.catalogs, nil
}
func (r contextCatalogRepository) GetCatalog(_ context.Context, businessID, catalogID string) (ports.CatalogRecord, error) {
	for _, catalog := range r.catalogs.Items {
		if catalog.ID == catalogID && catalog.BusinessID == businessID {
			return catalog, nil
		}
	}
	return ports.CatalogRecord{}, errNotFoundStub{}
}
func (r contextCatalogRepository) CreateCatalog(context.Context, ports.CatalogDraft) (ports.CatalogRecord, error) {
	return ports.CatalogRecord{}, nil
}
func (r contextCatalogRepository) UpdateCatalog(context.Context, ports.CatalogPatch) (ports.CatalogRecord, error) {
	return ports.CatalogRecord{}, nil
}
func (r contextCatalogRepository) ListCatalogItems(_ context.Context, _ string, catalogID, _ string, _ string, _ int, _ string) (ports.CatalogItemPage, error) {
	return r.items[catalogID], nil
}
func (r contextCatalogRepository) GetCatalogItem(_ context.Context, businessID, catalogID, itemID string) (ports.CatalogItemRecord, error) {
	for _, item := range r.items[catalogID].Items {
		if item.ID == itemID && item.CatalogID == catalogID && item.BusinessID == businessID {
			return item, nil
		}
	}
	return ports.CatalogItemRecord{}, errNotFoundStub{}
}
func (r contextCatalogRepository) GetCatalogItemByID(_ context.Context, businessID, itemID string) (ports.CatalogItemRecord, error) {
	for _, page := range r.items {
		for _, item := range page.Items {
			if item.ID == itemID && (businessID == "" || item.BusinessID == businessID) {
				return item, nil
			}
		}
	}
	return ports.CatalogItemRecord{}, errNotFoundStub{}
}
func (r contextCatalogRepository) CreateCatalogItem(context.Context, ports.CatalogItemDraft) (ports.CatalogItemRecord, error) {
	return ports.CatalogItemRecord{}, nil
}
func (r contextCatalogRepository) UpdateCatalogItem(context.Context, ports.CatalogItemPatch) (ports.CatalogItemRecord, error) {
	return ports.CatalogItemRecord{}, nil
}
func (r contextCatalogRepository) ListOffers(_ context.Context, _ string, itemID, _ string, _ int, _ string) (ports.OfferPage, error) {
	return r.offers[itemID], nil
}
func (r contextCatalogRepository) GetOffer(_ context.Context, _ string, offerID string) (ports.OfferRecord, error) {
	for _, page := range r.offers {
		for _, offer := range page.Items {
			if offer.ID == offerID {
				return offer, nil
			}
		}
	}
	return ports.OfferRecord{}, errNotFoundStub{}
}
func (r contextCatalogRepository) CreateOffer(context.Context, ports.OfferDraft) (ports.OfferRecord, error) {
	return ports.OfferRecord{}, nil
}
func (r contextCatalogRepository) UpdateOffer(context.Context, ports.OfferPatch) (ports.OfferRecord, error) {
	return ports.OfferRecord{}, nil
}
func (r contextCatalogRepository) ListVariants(_ context.Context, _ string, itemID, _ string, _ int, _ string) (ports.VariantPage, error) {
	return r.variants[itemID], nil
}
func (r contextCatalogRepository) GetVariant(_ context.Context, businessID, variantID string) (ports.VariantRecord, error) {
	for _, page := range r.variants {
		for _, variant := range page.Items {
			if variant.ID == variantID && (businessID == "" || variant.BusinessID == businessID) {
				return variant, nil
			}
		}
	}
	return ports.VariantRecord{}, errNotFoundStub{}
}
func (r contextCatalogRepository) CreateVariant(context.Context, ports.VariantDraft) (ports.VariantRecord, error) {
	return ports.VariantRecord{}, nil
}
func (r contextCatalogRepository) UpdateVariant(context.Context, ports.VariantPatch) (ports.VariantRecord, error) {
	return ports.VariantRecord{}, nil
}
func (r contextCatalogRepository) ListAttributeSchemas(context.Context, string, string, *int, int, string) (ports.AttributeSchemaPage, error) {
	return ports.AttributeSchemaPage{}, nil
}
func (r contextCatalogRepository) GetAttributeSchema(context.Context, string, string) (ports.AttributeSchemaRecord, error) {
	return ports.AttributeSchemaRecord{}, nil
}
func (r contextCatalogRepository) NextAttributeSchemaVersion(context.Context, string, string) (int, error) {
	return 1, nil
}
func (r contextCatalogRepository) CreateAttributeSchemaVersion(context.Context, ports.AttributeSchemaDraft) (ports.AttributeSchemaRecord, error) {
	return ports.AttributeSchemaRecord{}, nil
}

func TestAutoReplyContextBuilderBuildsBoundedGroundedContext(t *testing.T) {
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1", Name: "متجر صنعاء", VerticalType: "retail", Locale: "ar-YE", DefaultCurrency: "YER"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1", State: "open", Ownership: "team", Priority: "normal"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1", Status: "active", Profile: []byte(`{"name":"عميل"}`), ContactPoints: []byte(`{"phone":"redacted-in-test"}`)}},
		contextCatalogRepository{
			catalogs: ports.CatalogPage{Items: []ports.CatalogRecord{{ID: "catalog-1", BusinessID: "business-1", Name: "إلكترونيات", Status: "active"}}},
			items: map[string]ports.CatalogItemPage{"catalog-1": {Items: []ports.CatalogItemRecord{
				{ID: "item-irrelevant", BusinessID: "business-1", CatalogID: "catalog-1", Name: "سماعة", Status: "active", Attributes: []byte(`{}`)},
				{ID: "item-iphone", BusinessID: "business-1", CatalogID: "catalog-1", ItemType: "device", Name: "iPhone 15", Status: "active", Attributes: []byte(`{"color":"black","storage":"256GB"}`)},
			}}},
			offers:   map[string]ports.OfferPage{"item-iphone": {Items: []ports.OfferRecord{{ID: "offer-iphone", BusinessID: "business-1", CatalogItemID: "item-iphone", Name: "iPhone 15 Black 256GB", PricingMode: "fixed", Amount: contextStringPtr("250000"), Currency: contextStringPtr("YER"), AvailabilityStatus: "available", Status: "active"}}}},
			variants: map[string]ports.VariantPage{"item-iphone": {Items: []ports.VariantRecord{{ID: "variant-black", BusinessID: "business-1", CatalogItemID: "item-iphone", Name: "Black 256GB", Status: "active", Attributes: []byte(`{"color":"black","storage":"256GB"}`)}}}},
		},
		contextMessageRepository{page: ports.MessagePage{Items: []ports.CommunicationMessageRecord{
			{ID: "message-current", ProviderMessageID: contextStringPtr("source-message"), Direction: "inbound", Origin: "customer", TextContent: contextStringPtr("هل الآيفون 15 الأسود 256 متوفر؟"), OccurredAt: now},
			{ID: "message-newer", Direction: "outbound", Origin: "agent", TextContent: contextStringPtr("أهلًا"), OccurredAt: now.Add(-time.Minute)},
			{ID: "message-older", Direction: "inbound", Origin: "customer", TextContent: contextStringPtr("أريد هاتفًا"), OccurredAt: now.Add(-2 * time.Minute)},
		}}},
	)
	builder.Now = func() time.Time { return now }
	builder.MaxItems = 1
	builder.MaxMessages = 2
	contextValue, err := builder.Build(context.Background(), ports.CustomerSalesContextInput{BusinessID: "business-1", ConversationID: "conversation-1", SourceMessageReference: "source-message", Text: "هل الآيفون 15 الأسود 256 متوفر؟", PolicyVersion: "auto-reply-v1"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if contextValue.SchemaVersion != CustomerSalesContextSchemaVersion || contextValue.Business.Reference != "business-1" || contextValue.Conversation.CustomerReference != "customer-1" || contextValue.Customer.Reference != "customer-1" {
		t.Fatalf("unexpected base context: %#v", contextValue)
	}
	if len(contextValue.CatalogEvidence) != 0 || len(contextValue.OfferEvidence) != 0 || len(contextValue.VariantEvidence) != 0 {
		t.Fatal("unfocused context must not select products from customer text")
	}
	if len(contextValue.RecentMessages) != 2 || contextValue.RecentMessages[0].Reference != "message-older" || contextValue.RecentMessages[1].Reference != "message-newer" {
		t.Fatalf("unexpected ordered history: %#v", contextValue.RecentMessages)
	}
	if contextValue.KnowledgeState != CustomerSalesContextMissing || contextValue.Freshness != CustomerSalesContextPartial || !contextValue.ExpiresAt.After(now) || contextValue.PolicyEvidence.State != "application_policy_only" {
		t.Fatalf("unexpected freshness/policy state: %#v", contextValue)
	}
	if string(contextValue.Customer.Profile) != `{"name":"عميل"}` || string(contextValue.Customer.ContactPoints) != `{"phone":"redacted-in-test"}` {
		t.Fatalf("customer context was not preserved: %#v", contextValue.Customer)
	}
}

func TestAutoReplyContextBuilderRejectsTenantMismatch(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "other-business"}},
		contextConversationRepository{}, contextCustomerRepository{}, contextCatalogRepository{}, contextMessageRepository{},
	)
	_, err := builder.Build(context.Background(), ports.CustomerSalesContextInput{BusinessID: "business-1", ConversationID: "conversation-1", Text: "hello"})
	if err == nil {
		t.Fatal("Build accepted business tenant mismatch")
	}
}

func contextStringPtr(value string) *string { return &value }

func TestUnknownOfferAvailabilityIsStale(t *testing.T) {
	if offerEvidenceStateForRecord(ports.OfferRecord{AvailabilityStatus: "unknown"}, time.Now()) != CustomerSalesContextStale {
		t.Fatal("unknown availability must remain stale")
	}
}

type contextKnowledgeRepository struct {
	records []ports.KnowledgeDocumentRecord
}

func (r contextKnowledgeRepository) ListPublished(context.Context, string, string, time.Time, int) ([]ports.KnowledgeDocumentRecord, error) {
	return r.records, nil
}

type contextPolicyRepository struct{ records []ports.BusinessPolicyRecord }

func (r contextPolicyRepository) ListPublished(context.Context, string, string, time.Time, int) ([]ports.BusinessPolicyRecord, error) {
	return r.records, nil
}

func TestAutoReplyContextBuilderAddsKnowledgeAndMerchantPolicyEvidence(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1"}},
		contextCatalogRepository{},
		contextMessageRepository{},
	)
	builder.Knowledge = contextKnowledgeRepository{records: []ports.KnowledgeDocumentRecord{{ID: "knowledge-1", BusinessID: "business-1", KnowledgeKey: "opening-hours", Title: "دوام المتجر", Content: "نفتح يوم الجمعة من التاسعة", ContentType: "hours", SourceReference: "merchant-doc-1", Authority: "merchant", Status: "published", Version: 2}}}
	builder.Policies = contextPolicyRepository{records: []ports.BusinessPolicyRecord{{ID: "policy-1", BusinessID: "business-1", PolicyKey: "opening-hours", Category: "hours", Title: "سياسة الدوام", Summary: "الدوام المنشور هو المصدر المعتمد", Rules: []byte(`{"friday":"09:00-17:00"}`), Authority: "merchant", Status: "published", Version: 3}}}
	contextValue, err := builder.Build(context.Background(), ports.CustomerSalesContextInput{BusinessID: "business-1", ConversationID: "conversation-1", Text: "ما هو دوام الجمعة؟"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(contextValue.KnowledgeEvidence) != 1 || contextValue.KnowledgeEvidence[0].Reference != "knowledge-1" || contextValue.KnowledgeEvidence[0].Authority != "merchant" {
		t.Fatalf("knowledge evidence mismatch: %#v", contextValue.KnowledgeEvidence)
	}
	if len(contextValue.BusinessPolicyEvidence) != 1 || contextValue.BusinessPolicyEvidence[0].Reference != "policy-1" || contextValue.BusinessPolicyEvidence[0].Category != "hours" || contextValue.PolicyEvidence.State != "published" {
		t.Fatalf("policy evidence mismatch: %#v", contextValue.BusinessPolicyEvidence)
	}
	if contextValue.KnowledgeState != CustomerSalesContextGrounded {
		t.Fatalf("knowledge state was not grounded: %#v", contextValue)
	}
}

type contextCatalogAIRepository struct {
	manifest ports.CatalogAIManifest
	page     ports.CatalogAIProjectionPage
	err      error
}

func (r contextCatalogAIRepository) GetManifest(context.Context, string) (ports.CatalogAIManifest, error) {
	return r.manifest, r.err
}
func (r contextCatalogAIRepository) GetRevision(context.Context, string) (string, error) {
	return "revision-1", r.err
}
func (r contextCatalogAIRepository) ListProjectionPage(context.Context, ports.CatalogAIProjectionRequest) (ports.CatalogAIProjectionPage, error) {
	return r.page, r.err
}

func TestAutoReplyContextBuilderDoesNotUseConversationFocusAsCatalogRetrievalLock(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1"}},
		contextCatalogRepository{},
		contextMessageRepository{},
	)
	builder.CatalogAI = contextCatalogAIRepository{
		manifest: ports.CatalogAIManifest{TotalActiveItems: 1},
		page: ports.CatalogAIProjectionPage{Items: []ports.CatalogAIProjectionBundle{{
			Item: ports.CatalogItemRecord{
				ID: "item-current-message", BusinessID: "business-1", CatalogID: "catalog-1",
				Name: "الباقة المطلوبة حاليًا", Status: "active", Attributes: []byte(`{}`),
			},
		}}},
	}
	state := &ports.ConversationStateRecord{
		Focus: &ports.ConversationFocus{Type: "item", ID: "item-from-previous-topic"},
	}
	built, err := builder.Build(context.Background(), ports.CustomerSalesContextInput{
		BusinessID: "business-1", ConversationID: "conversation-1",
		SourceMessageReference: "current-message", Text: "أريد تفاصيل الباقة الأخرى",
		ConversationState: state,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(built.CatalogEvidence) != 1 || built.CatalogEvidence[0].Reference != "item-current-message" {
		t.Fatalf("previous focus incorrectly restricted current catalog evidence: %#v", built.CatalogEvidence)
	}
}

func TestAutoReplyContextBuilderNeverTreatsTruncatedCatalogPageAsCompleteEvidence(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1"}},
		contextCatalogRepository{},
		contextMessageRepository{},
	)
	builder.CatalogAI = contextCatalogAIRepository{
		manifest: ports.CatalogAIManifest{TotalActiveItems: 101},
		page: ports.CatalogAIProjectionPage{
			Items: []ports.CatalogAIProjectionBundle{{
				Item: ports.CatalogItemRecord{ID: "prefix-item", BusinessID: "business-1", CatalogID: "catalog-1", Name: "Prefix", Status: "active", Attributes: []byte(`{}`)},
			}},
			HasMore:    true,
			NextCursor: "next-page",
		},
	}
	built, err := builder.Build(context.Background(), ports.CustomerSalesContextInput{
		BusinessID: "business-1", ConversationID: "conversation-1", Text: "ما المنتجات المتوفرة؟",
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(built.CatalogEvidence) != 0 {
		t.Fatalf("truncated catalog prefix was exposed as complete evidence: %#v", built.CatalogEvidence)
	}
}

func TestAutoReplyContextBuilderRejectsManifestProjectionCountMismatch(t *testing.T) {
	builder := NewAutoReplyContextBuilder(
		contextBusinessRepository{record: ports.BusinessRecord{ID: "business-1"}},
		contextConversationRepository{record: ports.ConversationRecord{ID: "conversation-1", BusinessID: "business-1", CustomerID: "customer-1"}},
		contextCustomerRepository{record: ports.CustomerRecord{ID: "customer-1", BusinessID: "business-1"}},
		contextCatalogRepository{},
		contextMessageRepository{},
	)
	builder.CatalogAI = contextCatalogAIRepository{
		manifest: ports.CatalogAIManifest{TotalActiveItems: 2},
		page: ports.CatalogAIProjectionPage{Items: []ports.CatalogAIProjectionBundle{{
			Item: ports.CatalogItemRecord{ID: "only-one", BusinessID: "business-1", CatalogID: "catalog-1", Name: "Item", Status: "active", Attributes: []byte(`{}`)},
		}}},
	}
	_, err := builder.Build(context.Background(), ports.CustomerSalesContextInput{
		BusinessID: "business-1", ConversationID: "conversation-1", Text: "اعرض المنتجات",
	})
	if err == nil {
		t.Fatal("Build exposed a catalog projection whose item count disagreed with the active manifest")
	}
}
