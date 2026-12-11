package services

import (
	"context"
	"log"
	"strings"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

// selectReplyMedia is post-validation only. The model chooses from exact
// business-scoped approved gallery links; Go never infers intent from keywords.
// selectReplyMedia is post-validation only. The model chooses from exact
// business-scoped approved gallery links; Go never infers intent from keywords.
func (s AutoReplyService) selectReplyMedia(
	ctx context.Context, businessID, conversationID, runID, customerText string,
	decision ports.CapabilityDecision,
) ([]ports.CatalogMediaLink, string, ports.CustomerSalesUsageTelemetry) {
	log.Printf("[CatalogMedia] stage=selection_start business=%s conversation=%s run=%s capability=%s selected_count=%d catalog_repository_ready=%t selector_ready=%t",
		businessID, conversationID, runID, decision.Capability, len(decision.Selected),
		s.CatalogMedia != nil, s.MediaSelection != nil)

	if s.CatalogMedia == nil {
		log.Printf("[CatalogMedia] stage=selection_skipped business=%s run=%s reason=catalog_repository_not_wired", businessID, runID)
		return nil, "", ports.CustomerSalesUsageTelemetry{}
	}
	if s.MediaSelection == nil {
		log.Printf("[CatalogMedia] stage=selection_skipped business=%s run=%s reason=media_selector_not_wired", businessID, runID)
		return nil, "", ports.CustomerSalesUsageTelemetry{}
	}
	if decision.Capability != ports.CustomerSalesCapabilityRespondWithoutAction {
		log.Printf("[CatalogMedia] stage=selection_skipped business=%s run=%s reason=unsupported_capability capability=%s", businessID, runID, decision.Capability)
		return nil, "", ports.CustomerSalesUsageTelemetry{}
	}
	if len(decision.Selected) == 0 || len(decision.Selected) > 3 {
		log.Printf("[CatalogMedia] stage=selection_skipped business=%s run=%s reason=selected_count_out_of_range selected_count=%d", businessID, runID, len(decision.Selected))
		return nil, "", ports.CustomerSalesUsageTelemetry{}
	}

	options := make([]ports.CustomerMediaOption, 0, 12)
	links := make(map[string]ports.CatalogMediaLink)
	var queriedScopes, galleryRows, inactiveLinks, unapprovedLinks int
	var approvedLookupErrors, approvedLookupMissing, associationMismatches, duplicateLinks int

	for selectedIndex, selected := range decision.Selected {
		variantForLog := mediaVariantForLog(selected.VariantID)
		log.Printf("[CatalogMedia] stage=selected_item business=%s run=%s index=%d item_id=%s variant_id=%s",
			businessID, runID, selectedIndex, selected.ItemID, variantForLog)
		if strings.TrimSpace(selected.ItemID) == "" {
			log.Printf("[CatalogMedia] stage=item_skipped business=%s run=%s index=%d reason=empty_item_id", businessID, runID, selectedIndex)
			continue
		}

		// Catalog-item images (variant_id IS NULL) are the product's
		// general/main gallery. They remain eligible even when the item has
		// variants. Add only the explicitly selected variant gallery as well;
		// never expose images belonging to another variant.
		galleryScopes := []struct {
			name      string
			variantID *string
		}{
			{name: "catalog_item", variantID: nil},
		}
		if selected.VariantID != nil && strings.TrimSpace(*selected.VariantID) != "" {
			galleryScopes = append(galleryScopes, struct {
				name      string
				variantID *string
			}{name: "selected_variant", variantID: selected.VariantID})
		}

		itemCandidatesBefore := len(options)
		for _, scope := range galleryScopes {
			if len(options) >= 12 {
				log.Printf("[CatalogMedia] stage=gallery_scope_skipped business=%s run=%s item_id=%s scope=%s reason=candidate_limit_reached",
					businessID, runID, selected.ItemID, scope.name)
				break
			}
			queriedScopes++
			gallery, err := s.CatalogMedia.ListGallery(ctx, businessID, selected.ItemID, scope.variantID)
			if err != nil {
				log.Printf("[CatalogMedia] stage=gallery_query_failed business=%s run=%s item_id=%s variant_id=%s scope=%s error_type=%T",
					businessID, runID, selected.ItemID, mediaVariantForLog(scope.variantID), scope.name, err)
				continue
			}
			galleryRows += len(gallery)
			log.Printf("[CatalogMedia] stage=gallery_loaded business=%s run=%s item_id=%s variant_id=%s scope=%s rows=%d",
				businessID, runID, selected.ItemID, mediaVariantForLog(scope.variantID), scope.name, len(gallery))

			for _, link := range gallery {
				if len(options) >= 12 {
					break
				}
				if link.BusinessID != businessID || link.CatalogItemID != selected.ItemID ||
					!mediaVariantMatches(link.VariantID, scope.variantID) {
					associationMismatches++
					continue
				}
				if link.Status != "active" {
					inactiveLinks++
					continue
				}
				if link.ApprovedAt == nil {
					unapprovedLinks++
					continue
				}

				// Recheck the exact tenant/item/variant association and the asset
				// lifecycle before offering the link to the media selector.
				current, err := s.CatalogMedia.FindApprovedMediaLink(ctx, businessID, link.ID)
				if err != nil {
					approvedLookupErrors++
					log.Printf("[CatalogMedia] stage=approved_link_lookup_failed business=%s run=%s item_id=%s variant_id=%s error_type=%T",
						businessID, runID, selected.ItemID, mediaVariantForLog(scope.variantID), err)
					continue
				}
				if current == nil {
					approvedLookupMissing++
					continue
				}
				if current.ID != link.ID || current.BusinessID != businessID ||
					current.CatalogItemID != selected.ItemID ||
					!mediaVariantMatches(current.VariantID, scope.variantID) ||
					current.MediaID != link.MediaID {
					associationMismatches++
					continue
				}
				if _, duplicate := links[link.ID]; duplicate {
					duplicateLinks++
					continue
				}
				options = append(options, ports.CustomerMediaOption{
					MediaLinkID: link.ID, ItemID: link.CatalogItemID,
					VariantID: link.VariantID, AltText: link.AltText,
					IsPrimary: link.IsPrimary, SortOrder: link.SortOrder,
				})
				links[link.ID] = link
			}
		}
		log.Printf("[CatalogMedia] stage=item_candidates_ready business=%s run=%s item_id=%s variant_id=%s candidates=%d",
			businessID, runID, selected.ItemID, variantForLog, len(options)-itemCandidatesBefore)
	}

	log.Printf("[CatalogMedia] stage=candidates_ready business=%s run=%s queried_scopes=%d gallery_rows=%d candidates=%d inactive=%d unapproved=%d lookup_errors=%d lookup_missing=%d association_mismatches=%d duplicates=%d",
		businessID, runID, queriedScopes, galleryRows, len(options), inactiveLinks, unapprovedLinks,
		approvedLookupErrors, approvedLookupMissing, associationMismatches, duplicateLinks)
	if len(options) == 0 {
		log.Printf("[CatalogMedia] stage=selection_skipped business=%s run=%s reason=no_approved_gallery_candidates", businessID, runID)
		return nil, "", ports.CustomerSalesUsageTelemetry{}
	}

	log.Printf("[CatalogMedia] stage=selector_request business=%s run=%s candidates=%d", businessID, runID, len(options))
	out, err := s.MediaSelection.SelectMedia(ctx, ports.CustomerMediaSelectionInput{
		BusinessID: businessID, ConversationID: conversationID, RunID: runID,
		CustomerMessage: customerText, ResponseText: decision.ResponseText, Options: options,
	})
	if err != nil {
		log.Printf("[CatalogMedia] stage=selector_failed business=%s run=%s candidates=%d error_type=%T", businessID, runID, len(options), err)
		return nil, "", ports.CustomerSalesUsageTelemetry{}
	}

	// Independently validate model output even when another port implementation
	// is injected. Repeated or unapproved IDs can never be sent.
	if len(out.MediaLinkIDs) > 4 {
		log.Printf("[CatalogMedia] stage=selector_result_rejected business=%s run=%s candidates=%d selected_count=%d reason=selection_limit_exceeded",
			businessID, runID, len(options), len(out.MediaLinkIDs))
		return nil, "", out.Usage
	}
	if len(out.MediaLinkIDs) == 0 {
		log.Printf("[CatalogMedia] stage=selector_result_empty business=%s run=%s candidates=%d reply_text_present=%t",
			businessID, runID, len(options), strings.TrimSpace(out.ReplyText) != "")
		return nil, out.ReplyText, out.Usage
	}

	seen := make(map[string]bool)
	selected := make([]ports.CatalogMediaLink, 0, len(out.MediaLinkIDs))
	for _, id := range out.MediaLinkIDs {
		link, ok := links[id]
		if !ok || seen[id] {
			log.Printf("[CatalogMedia] stage=selector_result_rejected business=%s run=%s candidates=%d selected_count=%d reason=unknown_or_duplicate_link",
				businessID, runID, len(options), len(out.MediaLinkIDs))
			return nil, "", out.Usage
		}
		seen[id] = true
		selected = append(selected, link)
	}
	log.Printf("[CatalogMedia] stage=selection_result business=%s run=%s candidates=%d selected_images=%d model_requests=%d",
		businessID, runID, len(options), len(selected), out.Usage.ModelRequests)
	return selected, out.ReplyText, out.Usage
}

func mediaVariantForLog(variantID *string) string {
	if variantID == nil || strings.TrimSpace(*variantID) == "" {
		return "none"
	}
	return *variantID
}

func mediaVariantMatches(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
