package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

// toOfferEvidence projects a repository offer into AI evidence with a
// single field mapping, so scoped, item-based, and comparison paths cannot
// drift apart.
func toOfferEvidence(offer ports.OfferRecord, now time.Time) ports.CustomerSalesOfferEvidence {
	return ports.CustomerSalesOfferEvidence{
		Reference:               offer.ID,
		CatalogItemReference:    offer.CatalogItemID,
		VariantReference:        stringValue(offer.VariantID),
		Name:                    offer.Name,
		PricingMode:             offer.PricingMode,
		Amount:                  stringValue(offer.Amount),
		Currency:                stringValue(offer.Currency),
		PricingUnit:             stringValue(offer.PricingUnit),
		PriceSource:             stringValue(offer.PriceSource),
		PriceVerificationStatus: offer.PriceVerificationStatus,
		PriceCheckedAt:          offer.PriceCheckedAt,
		AvailabilityMode:        offer.AvailabilityMode,
		AvailabilityStatus:      offer.AvailabilityStatus,
		AvailabilitySource:      stringValue(offer.AvailabilitySource),
		AvailabilityCheckedAt:   offer.AvailabilityCheckedAt,
		AvailabilityValidUntil:  offer.AvailabilityValidUntil,
		AvailabilityEvidenceRef: stringValue(offer.AvailabilityEvidenceRef),
		FulfillmentMode:         offer.FulfillmentMode,
		ValidityFrom:            offer.ValidityFrom,
		ValidityUntil:           offer.ValidityUntil,
		Status:                  offer.Status,
		EvidenceState:           offerEvidenceStateForRecord(offer, now),
		RetrievedAt:             now,
		SchemaVersion:           AIEvidenceSchemaVersion,
	}
}

func offerEvidenceStateForRecord(offer ports.OfferRecord, now time.Time) string {
	status := strings.ToLower(strings.TrimSpace(offer.AvailabilityStatus))
	verification := strings.ToLower(strings.TrimSpace(offer.PriceVerificationStatus))
	if status == "unknown" || status == "stale" || status == "requires_check" ||
		verification == "stale" || verification == "unverified" || verification == "rejected" {
		return CustomerSalesContextStale
	}
	if offer.AvailabilityValidUntil != nil && now.After(*offer.AvailabilityValidUntil) {
		return CustomerSalesContextStale
	}
	if offer.ValidityFrom != nil && now.Before(*offer.ValidityFrom) {
		return CustomerSalesContextStale
	}
	if offer.ValidityUntil != nil && now.After(*offer.ValidityUntil) {
		return CustomerSalesContextStale
	}
	return CustomerSalesContextFresh
}

func customerSalesSchemaEvidence(schema ports.AttributeSchemaRecord) ports.CustomerSalesCatalogSchemaEvidence {
	out := ports.CustomerSalesCatalogSchemaEvidence{
		ID:          schema.ID,
		Name:        schema.Name,
		Version:     schema.Version,
		Definitions: make([]ports.CustomerSalesAttributeDefinitionEvidence, 0, len(schema.Definitions)),
	}
	for _, def := range schema.Definitions {
		out.Definitions = append(out.Definitions, ports.CustomerSalesAttributeDefinitionEvidence{
			ID:              def.ID,
			SchemaID:        schema.ID,
			AttributeKey:    def.Key,
			Label:           def.Label,
			DataType:        def.DataType,
			IsRequired:      def.Required,
			ValidationRules: parseJSONAttributes(def.ValidationRules),
			DisplayOrder:    def.DisplayOrder,
		})
	}
	return out
}
func (b AutoReplyContextBuilder) finalizeContext(ctx context.Context, base ports.CustomerSalesContext, input ports.CustomerSalesContextInput, now time.Time) (ports.CustomerSalesContext, error) {
	if b.Sales != nil {
		sales, err := b.Sales.GetContext(ctx, input.BusinessID, input.ConversationID, base.Customer.Reference)
		if err != nil {
			return ports.CustomerSalesContext{}, err
		}
		base.Sales = &sales
	}
	// The manifest describes catalog shape only. Item-level evaluation is
	// delegated to the complete catalog paging/batching path when required.
	if b.CatalogAI != nil && base.CatalogManifest == nil {
		manifest, manifestErr := b.CatalogAI.GetManifest(ctx, input.BusinessID)
		if manifestErr != nil {
			return ports.CustomerSalesContext{}, manifestErr
		}
		base.CatalogManifest = &manifest
	}

	if len(base.CatalogEvidence) > 0 && len(base.CatalogSchemaEvidence) == 0 {
		seenSchemas := make(map[string]struct{})
		for _, item := range base.CatalogEvidence {
			if item.AttributeSchemaReference == nil || strings.TrimSpace(*item.AttributeSchemaReference) == "" {
				continue
			}
			schemaID := strings.TrimSpace(*item.AttributeSchemaReference)
			if _, ok := seenSchemas[schemaID]; ok {
				continue
			}
			schema, schemaErr := b.Catalogs.GetAttributeSchema(ctx, input.BusinessID, schemaID)
			if schemaErr != nil {
				return ports.CustomerSalesContext{}, schemaErr
			}
			base.CatalogSchemaEvidence = append(base.CatalogSchemaEvidence, customerSalesSchemaEvidence(schema))
			seenSchemas[schemaID] = struct{}{}
		}
	}

	if b.Knowledge != nil {
		knowledgeRecords, listErr := b.Knowledge.ListPublished(ctx, input.BusinessID, "", now, b.maxKnowledge()*3)
		if listErr != nil {
			return ports.CustomerSalesContext{}, listErr
		}
		for _, record := range rankKnowledgeRecords(knowledgeRecords, input.Text) {
			if record.BusinessID != input.BusinessID {
				return ports.CustomerSalesContext{}, errors.New("AI context knowledge scope mismatch")
			}
			base.KnowledgeEvidence = append(base.KnowledgeEvidence, ports.CustomerSalesKnowledgeEvidence{
				Reference: record.ID, KnowledgeKey: record.KnowledgeKey, Title: record.Title, Content: record.Content,
				ContentType: record.ContentType, SourceReference: record.SourceReference, Authority: record.Authority,
				EvidenceState: evidenceStateForValidity(now, record.ValidFrom, record.ValidUntil), Version: record.Version, ValidFrom: record.ValidFrom, ValidUntil: record.ValidUntil,
				RetrievedAt: now, SchemaVersion: AIEvidenceSchemaVersion,
			})
			if len(base.KnowledgeEvidence) >= b.maxKnowledge() {
				break
			}
		}
	}
	if b.Policies != nil {
		policyRecords, listErr := b.Policies.ListPublished(ctx, input.BusinessID, "", now, b.maxPolicies()*3)
		if listErr != nil {
			return ports.CustomerSalesContext{}, listErr
		}
		for _, record := range rankPolicyRecords(policyRecords, input.Text) {
			if record.BusinessID != input.BusinessID {
				return ports.CustomerSalesContext{}, errors.New("AI context policy scope mismatch")
			}
			base.BusinessPolicyEvidence = append(base.BusinessPolicyEvidence, ports.CustomerSalesBusinessPolicyEvidence{
				Reference: record.ID, PolicyKey: record.PolicyKey, Category: record.Category, Title: record.Title,
				Summary: record.Summary, Rules: safeJSONObject(record.Rules), Authority: record.Authority,
				EvidenceState: evidenceStateForValidity(now, record.ValidFrom, record.ValidUntil), Version: record.Version, ValidFrom: record.ValidFrom, ValidUntil: record.ValidUntil,
				RetrievedAt: now, SchemaVersion: AIEvidenceSchemaVersion,
			})
			if len(base.BusinessPolicyEvidence) >= b.maxPolicies() {
				break
			}
		}
		if len(base.BusinessPolicyEvidence) > 0 {
			first := base.BusinessPolicyEvidence[0]
			base.PolicyEvidence = ports.CustomerSalesPolicyEvidence{Reference: first.Reference, Version: "policy-v" + formatInt(first.Version), State: "published", RetrievedAt: now, SchemaVersion: AIEvidenceSchemaVersion}
		}
	}
	if len(base.CatalogEvidence) > 0 || len(base.OfferEvidence) > 0 || len(base.VariantEvidence) > 0 {
		base.KnowledgeState = CustomerSalesContextGrounded
	}
	if len(base.KnowledgeEvidence) > 0 || len(base.BusinessPolicyEvidence) > 0 {
		base.KnowledgeState = CustomerSalesContextGrounded
	}
	if len(base.CatalogEvidence) == 0 {
		base.Freshness = CustomerSalesContextPartial
	}
	for _, offer := range base.OfferEvidence {
		if offer.EvidenceState == CustomerSalesContextStale {
			base.Freshness = CustomerSalesContextStale
			base.KnowledgeState = CustomerSalesContextPartial
			break
		}
	}
	for _, evidence := range base.KnowledgeEvidence {
		if evidence.EvidenceState == CustomerSalesContextStale {
			base.Freshness = CustomerSalesContextStale
			base.KnowledgeState = CustomerSalesContextPartial
			break
		}
	}
	for _, evidence := range base.BusinessPolicyEvidence {
		if evidence.EvidenceState == CustomerSalesContextStale {
			base.Freshness = CustomerSalesContextStale
			base.KnowledgeState = CustomerSalesContextPartial
			break
		}
	}
	return base, nil
}
