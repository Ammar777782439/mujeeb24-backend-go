// Package services — AutoReplyService refactored to contract-aligned flow.
//
// Implements contracts ③ §1 (Mujeeb = canonical conversation state),
// ADR capability amendment (AI model chooses a bounded tool; internal proposal preserves storage),
// ⑥ §2 (Structural→Reference→Tenant→Ownership→Policy→Authorization→EffectiveDecision),
// ⑨ §2 (AI Run lifecycle),
// ⑧ §5 (operational trace via ai_runs + ai_run_attempts + ai_tool_calls).
//
// Per contract ④ §5, AI model does NOT decide requires_approval; that's
// PolicyEvaluator's job (now part of ValidationPipeline).
//
// Per contract ⑥ §11, Mujeeb does NOT re-interpret customer intent during
// validation; that is AI model's role.
//
// Per contract ⑥ §19, Execution only happens after Authorization succeeds;
// the AI never has a direct execution channel.

package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/commands"
	appErrors "github.com/Ammar777782439/mujeeb24-backend-go/internal/application/errors"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/platform/aierrors"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/platform/catalogdump"
)

const (
	AutoReplyModeRestrictedAuto = "restricted_auto"
	// Per contract ④ §4, the legacy "ask_clarification" value has been replaced
	// by "clarification" to align with the closed action enum. Migration 000056
	// re-maps existing rows.
	AutoReplyActionAnswer        = "answer"
	AutoReplyActionClarification = "clarification"
)

// AutoReplyService drives the contract ⑥ post-AI model flow for one customer turn.
//
// Per contract ⑨ §1, each Handle() call is one AI Run.
// Per contract ⑨ §2, the Run progresses: RECEIVED → CONTEXT_BUILT → RUNNING
// → VALIDATING → AUTHORIZED → EXECUTING → COMPLETED (or FAILED/CANCELLED).
// Per contract ⑥ §2, after AI model produces CapabilityDecision, the ValidationPipeline
// runs Structural→Reference→Tenant→Ownership→Policy→Authorization.
// Per contract ⑥ §19, Execution happens only after Authorization succeeds.
//
// Per contract ④ §5, requires_approval is decided by Mujeeb only; the AI
// proposal's status/action are validated but never overridden by Mujeeb
// (per contract ⑥ §11 we do NOT re-interpret intent).
type AutoReplyService struct {
	Sales                       *CustomerSalesWorkflowService
	DisableInformationalReplies bool
	AIGuard                     ports.BusinessAIExecutionGuard
	// CustomerSalesDecision is the contract ④ §8 customer-sales application port.
	// Its current implementation is Native Gemini/DeepSeekCustomerSalesAdapter.
	// Per contract ④ §8, this is the only port for customer AI decisions.
	CustomerSalesDecision ports.CustomerSalesDecisionPort

	// ContextBuilder per contract ③ §2 builds the CustomerSalesContext.
	CustomerSalesContextBuilder ports.CustomerSalesContextBuilder

	// Validation is the contract ⑥ §2 pipeline. It is mandatory for any
	// executable AI proposal; nil fails closed before persistence/execution.
	Validation *ValidationPipeline

	// RunRepository persists AI Run trace per contract ⑧ §5. If nil, the
	// lifecycle is run in-memory only (useful for tests).
	RunRepository ports.AIRunRepository

	// CatalogBatch *CatalogBatchController drives the contract ② token-aware batching
	// when AI model's first response indicates catalog data is needed.
	// Per contract ② §9, the flow is: AI model → needs_catalog → build
	// projection → token-count → batch → evaluate → aggregate candidates
	// → final evaluate → CapabilityDecision.
	// If nil, evaluate_full_catalog is not offered; unsupported requests cannot expand evidence.
	CatalogBatch *CatalogBatchController

	// SummaryService per ADR-039: maintains the running conversation
	// summary. MaybeSummarize is called after each successful AutoReply
	// to refresh the summary if the turn threshold has been reached.
	// If nil, summarization is skipped.
	SummaryService *ConversationSummaryService

	// EntityContractPayload is the JSON-encoded Catalog Entity Contract per
	// contract ⑤ §7. Built once at bootstrap and reused for every call.
	EntityContractPayload []byte

	// DecisionRepository persists the business ai_decisions row.
	DecisionRepository ports.AIDecisionRepository
	// ReferenceRepository resolves conversation provider references.
	ReferenceRepository ports.ConversationReferenceRepository
	// OutboundRepository creates outbound messages.
	OutboundRepository ports.OutboundMessageRepository
	// CatalogMedia resolves already-validated selected references; no text search.
	CatalogMedia ports.CatalogMediaRepository
	// MediaSelection proposes zero to four approved gallery links after validation.
	MediaSelection ports.CustomerMediaSelectionPort
	// Outbox enqueues the actual send.
	Outbox ports.OutboxStore
	// MessageRepository records the communication message row.
	MessageRepository ports.MessageRepository
	// Transactions wraps multi-step DB writes.
	Transactions ports.TransactionManager
	// StateRepository persists ConversationState per contract ③ §1.
	StateRepository ports.ConversationStateRepository
	// Conversations for state machine transitions (waiting_human, etc.).
	Conversations ports.ConversationRuntimeRepository
	// Realtime publishes dashboard events.
	Realtime ports.RealtimePublisher

	// AIUsageRepository records per-execution telemetry to ai_usage_records.
	// Per AIUsageTokenTelemetry.md §6: every AI model call's tokens + cost
	// must be persisted. If nil, telemetry is logged but not recorded.
	AIUsage ports.AIUsageRepository
	// AIProviderPricingRepository looks up the current pricing version for
	// computing provider_cost_yer. If nil, cost is recorded as 0.
	AIPricing ports.AIProviderPricingRepository

	// Currency conversion for Native Gemini/DeepSeek native USD spend, supplied by deployment.
	GatewayFXRateYER string

	// SubscriptionRepository looks up the business's active subscription ID
	// so usage records can be associated with the correct subscription.
	Subscriptions ports.SubscriptionRepository

	Mode          string
	PolicyVersion string
	Now           func() time.Time
	NewID         func() string
}

// NewAutoReplyService wires the required dependencies for the contract-aligned
// AutoReply flow. Optional dependencies (ContextBuilder, Validation,
// RunRepository, etc.) are set on the returned struct by the caller.
func NewAutoReplyService(customerSalesDecision ports.CustomerSalesDecisionPort, decisions ports.AIDecisionRepository, references ports.ConversationReferenceRepository, outbound ports.OutboundMessageRepository, outbox ports.OutboxStore, transactions ports.TransactionManager) AutoReplyService {
	return AutoReplyService{
		CustomerSalesDecision: customerSalesDecision,
		DecisionRepository:    decisions,
		ReferenceRepository:   references,
		OutboundRepository:    outbound,
		Outbox:                outbox,
		Transactions:          transactions,
		Mode:                  AutoReplyModeRestrictedAuto,
		PolicyVersion:         "auto-reply-v1",
		Now:                   func() time.Time { return time.Now().UTC() },
		NewID:                 uuid.NewString,
	}
}

// Handle processes one customer turn end-to-end per contracts ③④⑥⑧⑨.
//
// Flow:
//  1. Validate input command.
//  2. Start AI Run (RECEIVED) per contract ⑨ §1. Idempotent on
//     (business_id, source_message_reference).
//  3. Build context (CONTEXT_BUILT) per contract ③ §2.
//  4. Call AI model via CustomerSalesDecision.Decide (RUNNING) per contract ④ §8.
//  5. Run ValidationPipeline (VALIDATING) per contract ⑥ §2.
//  6. If validation fails → Mark FAILED per contract ⑨ §18; no execution.
//  7. If policy denied → Mark FAILED; no execution.
//  8. If policy requires_approval → Mark AUTHORIZED, persist decision, return
//     (no execution; human approval needed first).
//  9. If policy allowed → Mark AUTHORIZED → EXECUTING.
//
// 10. Execute (outbound message + outbox + message row) per contract ⑥ §19.
// 11. Mark COMPLETED per contract ⑨ §31.
func (s AutoReplyService) Handle(ctx context.Context, command commands.AutoReplyCommand) (commands.AutoReplyResult, error) {
	businessID := string(command.Meta.Actor.BusinessID)
	conversationID := string(command.ConversationID)
	log.Printf("[AutoReply] START business=%s conversation=%s message_chars=%d", businessID, conversationID, len([]rune(command.Text)))

	if err := s.validate(command); err != nil {
		log.Printf("[AutoReply] VALIDATE_FAILED business=%s err=%v", businessID, err)
		return commands.AutoReplyResult{}, err
	}
	if s.CustomerSalesDecision == nil || s.DecisionRepository == nil || s.ReferenceRepository == nil || s.OutboundRepository == nil || s.Outbox == nil || s.Transactions == nil {
		log.Printf("[AutoReply] NOT_WIRED business=%s customer_sales_decision=%v decisions=%v", businessID, s.CustomerSalesDecision != nil, s.DecisionRepository != nil)
		return commands.AutoReplyResult{}, appErrors.NotImplemented()
	}

	// This is a business-level generation gate, distinct from the existing
	// post-model PolicyEvaluator. Run it before creating a run or calling AI.
	if s.AIGuard != nil {
		if guardErr := s.AIGuard.Check(ctx, businessID); guardErr != nil {
			if errors.Is(guardErr, ports.ErrBusinessAIDisabled) {
				log.Printf("[AutoReply] SKIPPED business=%s reason=business_ai_disabled", businessID)
				return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, nil
			}
			return commands.AutoReplyResult{}, guardErr
		}
	}

	sourceMessageRef := command.SourceMessageReference
	policyVersion := s.policyVersionOr()

	// Per contract ⑨ §1, start an AI Run. Per ⑨ §16, the (business_id, key)
	// uniqueness prevents duplicate Runs for the same source event.
	var run ports.AIRunRecord
	if s.RunRepository != nil {
		lc := NewAIRunLifecycle(s.RunRepository)
		started, err := lc.StartRun(ctx, StartRunInput{
			BusinessID:     businessID,
			ConversationID: conversationID,
			MessageID:      sourceMessageRef,
			IdempotencyKey: "auto-reply:" + sourceMessageRef,
			AgentRole:      ports.AIRunAgentRoleCustomerSales,
			NewRunID:       s.NewID,
		})
		if err != nil {
			log.Printf("[AutoReply] START_RUN_FAILED business=%s err=%v", businessID, err)
			return commands.AutoReplyResult{}, err
		}
		run = started
	}

	// Per contract ③ §2, build the CustomerSalesContext.
	var loadedState *ports.ConversationStateRecord
	if s.StateRepository != nil {
		if st, err := s.StateRepository.Get(ctx, businessID, conversationID); err == nil {
			loadedState = &st
		}
	}
	var builtContext *ports.CustomerSalesContext
	if s.CustomerSalesContextBuilder != nil {
		bc, contextErr := s.CustomerSalesContextBuilder.Build(ctx, ports.CustomerSalesContextInput{
			BusinessID:             businessID,
			ConversationID:         conversationID,
			SourceMessageReference: sourceMessageRef,
			Text:                   command.Text,
			Channel:                command.Channel,
			PolicyVersion:          policyVersion,
			ConversationState:      loadedState,
		})
		if contextErr != nil {
			log.Printf("[AutoReply] CONTEXT_BUILD_FAILED business=%s err=%v", businessID, contextErr)
			s.markFailedSafe(ctx, run, ports.AIRunFailureStageContextBuild, string(ports.AIRunFailureCategoryInfrastructure), contextErr.Error())
			return commands.AutoReplyResult{}, contextErr
		}
		log.Printf("[AutoReply] CONTEXT_BUILT business=%s ownership=%s state=%s", businessID, bc.Conversation.Ownership, bc.Conversation.State)
		log.Printf("[AutoReply] CONTEXT_DEBUG catalog_manifest_items=%d catalog_evidence_count=%d", catalogManifestItemCount(bc.CatalogManifest), len(bc.CatalogEvidence))
		// Per contract ③ §1, if conversation is owned by human or waiting for human,
		// AI does not respond.
		if strings.EqualFold(bc.Conversation.Ownership, "human") || strings.EqualFold(bc.Conversation.State, "waiting_human") {
			log.Printf("[AutoReply] SKIPPED business=%s reason=human_owned_or_waiting_human ownership=%s state=%s", businessID, bc.Conversation.Ownership, bc.Conversation.State)
			if s.RunRepository != nil && run.ID != "" {
				if _, err := NewAIRunLifecycle(s.RunRepository).CancelBeforeModel(ctx, run.BusinessID, run.ID); err != nil {
					return commands.AutoReplyResult{}, err
				}
			}
			return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, nil
		}
		builtContext = &bc
	}

	// A merchant may disable AI after webhook acceptance / context building.
	// Cancel before any provider request, preserving the run lifecycle.
	if s.AIGuard != nil {
		if guardErr := s.AIGuard.Check(ctx, businessID); guardErr != nil {
			if s.RunRepository != nil && run.ID != "" {
				if _, cancelErr := NewAIRunLifecycle(s.RunRepository).CancelBeforeModel(ctx, run.BusinessID, run.ID); cancelErr != nil {
					return commands.AutoReplyResult{}, cancelErr
				}
			}
			if errors.Is(guardErr, ports.ErrBusinessAIDisabled) {
				log.Printf("[AutoReply] SKIPPED business=%s reason=business_ai_disabled_before_model", businessID)
				return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, nil
			}
			return commands.AutoReplyResult{}, guardErr
		}
	}

	// Per contract ⑨ §3, mark CONTEXT_BUILT → RUNNING.
	s.markContextBuiltSafe(ctx, run)
	s.markRunningSafe(ctx, run)
	log.Printf("[AutoReply] STATE→RUNNING run=%s", run.ID)

	// Per contract ④ §8, call the AI gateway via the CustomerSalesDecisionPort.
	log.Printf("[AutoReply] AI_GATEWAY_CALL business=%s conversation=%s run=%s", businessID, conversationID, run.ID)
	fullCatalogAvailable := s.fullCatalogReady(run)
	if builtContext != nil && builtContext.CatalogManifest != nil &&
		catalogManifestItemCount(builtContext.CatalogManifest) == len(builtContext.CatalogEvidence) {
		// The context builder sets catalog evidence only after a complete page
		// and manifest-count match. An empty, verified catalog is complete too.
		// Do not invoke the legacy batch path when there is no additional catalog
		// data to retrieve.
		fullCatalogAvailable = false
	}
	capabilities := ports.CustomerSalesCapabilities(fullCatalogAvailable, s.Sales != nil && builtContext != nil && builtContext.Sales != nil && builtContext.Sales.Enabled && builtContext.Sales.AllowInteractions)
	out, err := s.CustomerSalesDecision.Decide(ctx, ports.CustomerSalesDecisionInput{
		Request: ports.CustomerSalesDecisionRequest{
			BusinessID:             businessID,
			ConversationID:         conversationID,
			SourceMessageReference: sourceMessageRef,
			Text:                   command.Text,
			Channel:                command.Channel,
			PolicyVersion:          policyVersion,
			Context:                builtContext,
		},
		// Per contract ⑤ §7, pass the Catalog Entity Contract payload (may be nil).
		EntityContractPayload: s.EntityContractPayload,
		// Per fix #4: pass the AI Run ID so tool call records are
		// persisted with the correct run reference during the Tool Loop.
		AIRunID:      run.ID,
		Capabilities: capabilities,
	})
	if err != nil {
		log.Printf("[AutoReply] AI_GATEWAY_FAILED business=%s err=%v", businessID, err)
		s.markFailedSafe(ctx, run, classifyAIErrorStage(err), classifyAIProviderError(err), err.Error())
		if fallbackResult, fbErr := s.enqueueFallbackHandoff(ctx, command, run, err.Error()); fbErr == nil && fallbackResult.Enqueued {
			return fallbackResult, nil
		}
		return commands.AutoReplyResult{}, err
	}
	proposal := out.Decision
	log.Printf("[AutoReply] AI_GATEWAY_OK business=%s capability=%s tokens_in=%d tokens_out=%d latency=%dms",
		businessID, proposal.Capability, out.Usage.InputTokens, out.Usage.OutputTokens, out.LatencyMs)

	// Exact relational evidence exposed in the normal customer-sales context.
	// Batch evaluation evidence is merged only after complete batch coverage.
	catalogEvidence := EvidenceFromCustomerSalesContext(builtContext)
	// Only AI model's explicit capability request starts full catalog evaluation.
	// Invalid references are rejected by validation; they never expand evidence.
	fullCatalogRequired := out.Decision.Capability == ports.CustomerSalesCapabilityFullCatalog
	if fullCatalogRequired && !s.fullCatalogReady(run) {
		err := aierrors.Wrap(aierrors.Application, errors.New("AI model requested full catalog evaluation but CatalogBatchController is not configured"))
		s.markFailedSafe(ctx, run, classifyAIErrorStage(err), classifyAIProviderError(err), err.Error())
		return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, err
	}
	if fullCatalogRequired {
		if builtContext != nil && builtContext.CatalogManifest != nil &&
			catalogManifestItemCount(builtContext.CatalogManifest) == len(builtContext.CatalogEvidence) {
			log.Printf("[AutoReply] CATALOG_EVAL_BYPASS run=%s reason=catalog_already_in_context items=%d", run.ID, len(builtContext.CatalogEvidence))
			if proposal.Capability == ports.CustomerSalesCapabilityFullCatalog {
				proposal.Capability = ports.CustomerSalesCapabilityRespondWithoutAction
				if strings.TrimSpace(proposal.ResponseText) == "" {
					proposal.ResponseText = "أهلاً بك! تفضل بالاطلاع على المنتجات المتوفرة لدينا."
				}
			}
		} else {
			log.Printf("[AutoReply] CATALOG_EVAL_TRIGGER run=%s capability=%s", run.ID, out.Decision.Capability)
			// Per contract ② §9, run the full catalog evaluation pipeline.
			entityContract := CatalogEntityContractPayload{}
			if len(s.EntityContractPayload) == 0 {
				err := errors.New("catalog entity contract payload is required for full catalog evaluation")
				s.markFailedSafe(ctx, run, ports.AIRunFailureStageContextBuild, string(ports.AIRunFailureCategoryInfrastructure), err.Error())
				if fallbackResult, fbErr := s.enqueueFallbackHandoff(ctx, command, run, err.Error()); fbErr == nil && fallbackResult.Enqueued {
					return fallbackResult, nil
				}
				return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, err
			}
			if err := json.Unmarshal(s.EntityContractPayload, &entityContract); err != nil {
				s.markFailedSafe(ctx, run, ports.AIRunFailureStageContextBuild, string(ports.AIRunFailureCategoryInfrastructure), "decode catalog entity contract: "+err.Error())
				if fallbackResult, fbErr := s.enqueueFallbackHandoff(ctx, command, run, err.Error()); fbErr == nil && fallbackResult.Enqueued {
					return fallbackResult, nil
				}
				return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, fmt.Errorf("decode catalog entity contract: %w", err)
			}
			catalogResult, err := s.CatalogBatch.RunCatalogEvaluation(ctx, CatalogEvaluationInput{
				AIRunID:                run.ID,
				AttemptID:              "", // no separate attempt tracking in this path
				BusinessID:             businessID,
				ConversationID:         conversationID,
				SourceMessageReference: sourceMessageRef,
				CatalogScope:           "", // evaluate all active catalogs for the business
				CustomerMessage:        command.Text,
				ConversationContext:    derefCustomerSalesContext(builtContext),
				EntityContract:         entityContract,
			})
			if err != nil {
				catalogdump.Record(catalogdump.WithRun(ctx, run.ID), "catalog_evaluation_failed", err.Error())
				log.Printf("[AutoReply] CATALOG_EVAL_FAILED run=%s err=%v", run.ID, err)
				s.markFailedSafe(ctx, run, classifyAIErrorStage(err), classifyAIProviderError(err), "catalog evaluation: "+err.Error())
				return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, fmt.Errorf("catalog evaluation failed: %w", err)
			} else {
				log.Printf("[AutoReply] CATALOG_EVAL_OK run=%s capability=%s", run.ID, catalogResult.Decision.Capability)
				proposal = catalogResult.Decision
				catalogEvidence.Merge(catalogResult.Evidence)
			}
		}
	}

	// The final capability may differ from the initial catalog-retrieval call.
	// Never infer that a handoff occurred from response_text or the customer's
	// wording; only an authorized handoff capability changes lifecycle state.
	decisionSource := "initial"
	if fullCatalogRequired {
		decisionSource = "full_catalog_final"
	}
	log.Printf("[AutoReply] CAPABILITY_SELECTED business=%s conversation=%s run=%s source=%s capability=%s selected_refs=%d response_chars=%d",
		businessID, conversationID, run.ID, decisionSource, proposal.Capability, len(proposal.Selected), len([]rune(proposal.ResponseText)))

	catalogdump.Record(catalogdump.WithRun(ctx, run.ID), "final_selection_and_validation_evidence", map[string]any{"decision": proposal, "evidence": catalogEvidence})
	// Per contract ⑨ §3, mark VALIDATING.
	if err := s.transitionRun(ctx, run, ports.AIRunStatusValidating); err != nil {
		return commands.AutoReplyResult{}, err
	}
	log.Printf("[AutoReply] STATE→VALIDATING run=%s", run.ID)

	// Per contract ⑥ §2, run the validation pipeline.
	// Per contract ⑥ §10, evidence IDs = what was actually sent to AI model.
	// When the CatalogBatchController ran, it sent the FULL catalog projection
	// (items + variants + offers) to AI model. The evidence set must include
	// ALL of those — not only the initial context evidence.
	var effective ports.EffectiveDecision
	if s.Validation != nil {
		// Universal Catalog AI v3: evidence contains only entities that Mujeeb
		// actually serialized into the normal context or completed catalog batches.
		// AI output never expands this trust boundary.

		ed, failure := s.Validation.Validate(ctx, ValidationInput{
			DecisionID: "", SourceMessageReference: sourceMessageRef, // linked later when ai_decisions is created
			BusinessID:     businessID,
			ConversationID: conversationID,
			Decision:       proposal,
			Context:        builtContext,
			Evidence:       catalogEvidence,
		})
		if failure != nil {
			catalogdump.Record(catalogdump.WithRun(ctx, run.ID), "validation_rejection", failure)
			log.Printf("[AutoReply] VALIDATION_FAILED business=%s conversation=%s run=%s capability=%s stage=%s category=%s reason=%s",
				businessID, conversationID, run.ID, proposal.Capability, failure.Stage, failure.Category, failure.Reason)
			s.markFailedSafe(ctx, run, failure.Stage, string(failure.Category), failure.Reason)
			// Per contract ⑥ §21, no Execution when validation fails.
			// Persist a "blocked" decision for audit trail.
			now := s.now()
			blockedDraft := ports.AIDecisionDraft{
				ID:                     s.id(),
				BusinessID:             businessID,
				ConversationID:         &conversationID,
				SourceMessageReference: &sourceMessageRef,
				IntentBase:             "",
				Entities:               []byte(`{}`),
				EvidenceReferences:     []byte(`[]`),
				RequestedAction:        legacyCustomerSalesAction(proposal.Capability),
				RequestedCapability:    stringPtr(string(proposal.Capability)),
				ConfidenceBand:         "unknown",
				RequiresHuman:          true,
				MissingInformation:     encodeReasonCodes([]string{failure.Reason}),
				ReasonCodes:            []byte(`["validation_failed"]`),
				PolicyVersion:          policyVersion,
				SchemaVersion:          1,
				Lifecycle:              "expired",
				PolicyDecision:         stringPtr("denied"),
				ModelReference:         stringPtr(out.Usage.Model),
				CreatedAt:              now,
				UpdatedAt:              now,
			}
			if run.ID != "" {
				blockedDraft.AIRunID = &run.ID
			}
			// Per audit B-LOW-2: previously `_ = s.persistDecision(...)`.
			// If the persist fails, the validation failure has no audit
			// trail. Log so operators can investigate.
			if persistErr := s.persistDecision(ctx, blockedDraft); persistErr != nil {
				log.Printf("[AutoReply] BLOCKED_DECISION_PERSIST_FAILED business=%s conversation=%s run=%s err=%v — validation-failure audit trail lost",
					run.BusinessID, run.ConversationID, run.ID, persistErr)
			}
			return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, nil
		}
		effective = ed
	} else {
		err := errors.New("validation pipeline is required for AutoReply")
		s.markFailedSafe(ctx, run, ports.AIRunFailureStageValidation, string(ports.AIRunFailureCategoryInvalidAIOutput), err.Error())
		return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, err
	}

	if s.DisableInformationalReplies && (effective.Capability == ports.CustomerSalesCapabilityRespondWithoutAction || (effective.Capability == ports.CustomerSalesCapabilityAsk && (builtContext == nil || builtContext.Sales == nil || len(builtContext.Sales.Active) == 0))) {
		return commands.AutoReplyResult{Action: "no_action"}, nil
	}
	definition, ok := ports.CustomerSalesCapabilityDefinitionFor(effective.Capability)
	if !ok || !definition.Terminal || effective.Capability != proposal.Capability {
		return commands.AutoReplyResult{}, errors.New("effective capability is not the validated terminal decision")
	}
	log.Printf("[AutoReply] CAPABILITY_AUTHORIZED business=%s conversation=%s run=%s proposed=%s effective=%s policy=%s requires_human=%t",
		businessID, conversationID, run.ID, proposal.Capability, effective.Capability, effective.PolicyDecision, definition.RequiresHuman)
	// Media selection is a separate bounded post-validation tool call.
	// No media tool may trigger business execution or expand product evidence.
	var candidateMedia []ports.CatalogMediaLink
	if effective.PolicyDecision == "allowed" {
		var mediaUsage ports.CustomerSalesUsageTelemetry
		var mediaReply string
		candidateMedia, mediaReply, mediaUsage = s.selectReplyMedia(ctx, businessID, conversationID, run.ID, command.Text, proposal)
		log.Printf("[CatalogMedia] stage=resolution_complete business=%s run=%s capability=%s policy=%s candidate_images=%d selection_model_requests=%d",
			businessID, run.ID, proposal.Capability, effective.PolicyDecision, len(candidateMedia), mediaUsage.ModelRequests)
		if len(candidateMedia) > 0 && strings.TrimSpace(mediaReply) != "" {
			// Final wording is generated after the selected photos are known.
			// This text is a preparation message, never proof of delivery.
			proposal.ResponseText = mediaReply
		}
		out.Usage.InputTokens += mediaUsage.InputTokens
		out.Usage.CachedTokens += mediaUsage.CachedTokens
		out.Usage.OutputTokens += mediaUsage.OutputTokens
		out.Usage.ModelRequests += mediaUsage.ModelRequests
		out.LatencyMs += mediaUsage.LatencyMs
	} else if proposal.Capability == ports.CustomerSalesCapabilityRespondWithoutAction {
		log.Printf("[CatalogMedia] stage=resolution_skipped business=%s run=%s capability=%s policy=%s reason=policy_not_allowed",
			businessID, run.ID, proposal.Capability, effective.PolicyDecision)
	}
	now := s.now()
	decisionID := s.id()

	// Per contract ⑥ §17, persist the Effective Decision (or proposal if no
	// validation ran).
	decisionDraft := ports.AIDecisionDraft{
		ID:                      decisionID,
		BusinessID:              businessID,
		ConversationID:          &conversationID,
		SourceMessageReference:  &sourceMessageRef,
		IntentBase:              "",
		Entities:                encodeSalesDecisionArguments(proposal),
		EvidenceReferences:      encodeProposalSelectedAsJSON(proposal.Selected),
		RequestedAction:         legacyCustomerSalesAction(proposal.Capability),
		RequestedCapability:     stringPtr(string(proposal.Capability)),
		EffectiveCapability:     stringPtr(string(effective.Capability)),
		ConfidenceBand:          "medium",
		RequiresHuman:           definition.RequiresHuman || effective.PolicyDecision == "requires_approval",
		MissingInformation:      []byte(`[]`),
		ReasonCodes:             encodeReasonCodes(nil),
		PolicyVersion:           policyVersion,
		ModelReference:          stringPtr(out.Usage.Model),
		SchemaVersion:           1,
		Lifecycle:               "proposed",
		PolicyDecision:          stringPtr(effective.PolicyDecision),
		EffectiveAction:         stringPtr(legacyCustomerSalesAction(effective.Capability)),
		EffectiveDecisionReason: stringPtr(effective.Reason),
		AuthorizedAt:            effective.AuthorizedAt,
		CorrelationID:           uuidStringPointer(command.Meta.CorrelationID),
		CausationID:             uuidStringPointer(sourceMessageRef),
		ExpiresAt:               pointerTo(now.Add(5 * time.Minute)),
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if run.ID != "" {
		decisionDraft.AIRunID = &run.ID
	}

	result := commands.AutoReplyResult{Action: legacyCustomerSalesAction(proposal.Capability), Capability: string(proposal.Capability)}
	err = s.Transactions.Within(ctx, func(txCtx context.Context) error {
		// Recheck just before any AI-generated sales/outbound side effects.
		// The existing policy evaluator is still the authority per capability.
		if s.AIGuard != nil {
			if guardErr := s.AIGuard.Check(txCtx, businessID); guardErr != nil {
				return guardErr
			}
		}
		decision, createErr := s.DecisionRepository.CreateProposed(txCtx, decisionDraft)
		if createErr != nil {
			return mapAIRepositoryError(createErr)
		}
		result.Decision = aiDecisionView(decision)

		if definition.Executor == "sales" && effective.PolicyDecision != "denied" {
			if s.Sales == nil || proposal.Sales == nil || builtContext == nil {
				return errors.New("sales executor unavailable")
			}
			if effective.PolicyDecision == "allowed" {
				if err := s.transitionRun(txCtx, run, ports.AIRunStatusAuthorized); err != nil {
					return err
				}
				if err := s.transitionRun(txCtx, run, ports.AIRunStatusExecuting); err != nil {
					return err
				}
			}
			salesResult, err := s.Sales.Execute(txCtx, ports.SalesWorkflowInput{BusinessID: businessID, CustomerID: builtContext.Customer.Reference, ConversationID: conversationID, SourceMessageID: sourceMessageRef, IdempotencyKey: "sales:" + sourceMessageRef, DecisionID: decision.ID, Capability: proposal.Capability, Proposal: *proposal.Sales, RequiresApproval: effective.PolicyDecision == "requires_approval", Now: now})
			if err != nil {
				return err
			}
			result.SalesWorkflow = &commands.SalesWorkflowOutcome{WorkflowID: commands.ID(salesResult.Workflow.ID), TransactionID: salesResult.Workflow.TransactionID, State: salesResult.Workflow.State, ResourceVersion: salesResult.Workflow.ResourceVersion}
			return nil
		}
		// Per contract ⑥ §17, if Effective Decision is "denied", no execution.
		if effective.PolicyDecision == "denied" {
			log.Printf("[AutoReply] POLICY_DENIED run=%s decision_id=%s", run.ID, decision.ID)
			return nil
		}
		// Per contract ⑥ §17, if Effective Decision is "requires_approval",
		// persist and wait for human approval — no execution.
		if effective.PolicyDecision == "requires_approval" {
			log.Printf("[AutoReply] POLICY_REQUIRES_APPROVAL run=%s decision_id=%s", run.ID, decision.ID)
			// Transition conversation to waiting_human.
			if s.Conversations != nil {
				st := "waiting_human"
				if _, convErr := s.Conversations.TransitionLifecycle(txCtx, ports.ConversationLifecycleTransition{
					BusinessID:     businessID,
					ConversationID: conversationID,
					State:          &st,
					LastActivityAt: &now,
				}); convErr != nil {
					return mapAIRepositoryError(convErr)
				}
			}
			return nil
		}

		// Per contract ⑥ §19, Execution only after Authorization.
		// Mark EXECUTING per contract ⑨ §3.
		if err := s.transitionRun(txCtx, run, ports.AIRunStatusAuthorized); err != nil {
			return err
		}
		if err := s.transitionRun(txCtx, run, ports.AIRunStatusExecuting); err != nil {
			return err
		}
		log.Printf("[AutoReply] STATE→EXECUTING run=%s", run.ID)

		// Per contract ③ §1, Mujeeb owns the conversation state. A human
		// handoff must persist waiting_human before its reply is enqueued;
		// otherwise a promise would exist without an actionable state.
		if definition.RequiresHuman && s.Conversations == nil {
			return errors.New("human handoff cannot proceed without conversation lifecycle repository")
		}
		// Answers and clarifications transition to waiting_customer.
		if s.Conversations != nil {
			var targetState *string
			var targetOwnership *string
			if definition.ConversationState != "" {
				st := definition.ConversationState
				targetState = &st
			}
			if definition.ConversationOwnership != "" {
				own := definition.ConversationOwnership
				targetOwnership = &own
			}
			if targetState != nil {
				if _, convErr := s.Conversations.TransitionLifecycle(txCtx, ports.ConversationLifecycleTransition{
					BusinessID:     businessID,
					ConversationID: conversationID,
					State:          targetState,
					Ownership:      targetOwnership,
					LastActivityAt: &now,
				}); convErr != nil {
					return mapAIRepositoryError(convErr)
				}
			}
		}

		// Replies, clarification and handoff all carry the model-written customer text.
		sendable := definition.SendsCustomerMessage
		if !sendable {
			return nil
		}

		if strings.TrimSpace(proposal.ResponseText) == "" {
			return fmt.Errorf("%w: reply action requires response text", appErrors.New(appErrors.CodeValidation, "auto reply"))
		}

		reference, referenceErr := s.ReferenceRepository.GetCurrentByConversation(txCtx, businessID, conversationID, "provider")
		if referenceErr != nil {
			return mapAIRepositoryError(referenceErr)
		}
		if reference.ProviderRef != command.ProviderRef {
			return appErrors.New(appErrors.CodeInvalidState, "conversation provider reference does not match requested provider")
		}
		if reference.ConnectionID == nil || strings.TrimSpace(*reference.ConnectionID) == "" || strings.TrimSpace(reference.ResourceID) == "" {
			return appErrors.New(appErrors.CodeInvalidState, "conversation provider reference is incomplete")
		}

		replyText := proposal.ResponseText
		dedupeKey := "auto-reply:" + sourceMessageRef
		outboundID := s.id()
		contentReference := EncodeInlineTextContentReference(replyText)
		contentType := "text"

		// Revalidate each selected image inside the same transaction that
		// creates outbound obligations. The worker revalidates at dispatch.
		approvedMedia := make([]ports.CatalogMediaLink, 0, len(candidateMedia))
		mediaRevalidationRejected := 0
		if s.CatalogMedia != nil {
			for _, option := range candidateMedia {
				fresh, mediaErr := s.CatalogMedia.FindApprovedMediaLink(txCtx, businessID, option.ID)
				if mediaErr != nil {
					mediaRevalidationRejected++
					log.Printf("[CatalogMedia] stage=outbound_revalidation_rejected business=%s run=%s item_id=%s reason=repository_error error_type=%T",
						businessID, run.ID, option.CatalogItemID, mediaErr)
					continue
				}
				if fresh == nil {
					mediaRevalidationRejected++
					log.Printf("[CatalogMedia] stage=outbound_revalidation_rejected business=%s run=%s item_id=%s reason=link_missing",
						businessID, run.ID, option.CatalogItemID)
					continue
				}
				if fresh.MediaID != option.MediaID || fresh.CatalogItemID != option.CatalogItemID ||
					!mediaVariantMatches(fresh.VariantID, option.VariantID) {
					mediaRevalidationRejected++
					log.Printf("[CatalogMedia] stage=outbound_revalidation_rejected business=%s run=%s item_id=%s reason=link_identity_changed",
						businessID, run.ID, option.CatalogItemID)
					continue
				}
				approvedMedia = append(approvedMedia, *fresh)
			}
		} else if len(candidateMedia) > 0 {
			mediaRevalidationRejected = len(candidateMedia)
		}
		log.Printf("[CatalogMedia] stage=outbound_revalidation_complete business=%s run=%s candidates=%d approved=%d rejected=%d repository_ready=%t",
			businessID, run.ID, len(candidateMedia), len(approvedMedia), mediaRevalidationRejected, s.CatalogMedia != nil)
		if len(approvedMedia) > 0 {
			first := approvedMedia[0]
			if encoded, encodeErr := EncodeInteractiveContentReference(ports.InteractiveMessage{
				Text: replyText, MediaID: first.MediaID, MediaLinkID: first.ID,
			}); encodeErr == nil {
				contentReference = encoded
				contentType = "mixed"
			} else {
				log.Printf("[CatalogMedia] stage=outbound_envelope_failed business=%s run=%s reason=encode_error error_type=%T",
					businessID, run.ID, encodeErr)
				return encodeErr
			}
		}
		log.Printf("[CatalogMedia] stage=outbound_envelope_ready business=%s run=%s content_type=%s media_attached=%t approved_images=%d",
			businessID, run.ID, contentType, contentType == "mixed", len(approvedMedia))
		outbound, outboundErr := s.OutboundRepository.CreatePending(txCtx, ports.OutboundMessageDraft{
			ID:                      outboundID,
			BusinessID:              businessID,
			ConversationID:          conversationID,
			ConversationReferenceID: reference.ID,
			ConnectionID:            *reference.ConnectionID,
			ProviderRef:             command.ProviderRef,
			Channel:                 command.Channel,
			Origin:                  "ai",
			Transport:               "provider",
			ContentReference:        contentReference,
			ProviderIdempotencyKey:  dedupeKey,
			CorrelationID:           uuidStringPointer(command.Meta.CorrelationID),
			CausationID:             uuidStringPointer(decision.ID),
		})
		if outboundErr != nil {
			return mapAIRepositoryError(outboundErr)
		}
		if s.MessageRepository != nil {
			msgDraft := ports.CommunicationMessageDraft{
				ID:                      s.id(),
				BusinessID:              businessID,
				ConversationReferenceID: reference.ID,
				OutboundMessageID:       &outbound.ID,
				Direction:               "outbound",
				Origin:                  "ai",
				Transport:               "provider",
				ContentType:             contentType,
				TextContent:             &replyText,
				ContentReference:        contentReference,
				Visibility:              "public",
				OccurredAt:              s.now(),
				CreatedAt:               s.now(),
			}
			if _, msgErr := s.MessageRepository.Record(txCtx, msgDraft); msgErr != nil {
				return mapAIRepositoryError(msgErr)
			}
		}
		outboxEntry, outboxErr := s.Outbox.Enqueue(txCtx, ports.OutboxEntryDraft{
			ID:                s.id(),
			BusinessID:        businessID,
			OutboundMessageID: outbound.ID,
			CommandType:       OutboundSendCommandType,
			DedupeKey:         dedupeKey,
			AvailableAt:       now,
			CreatedAt:         now,
			UpdatedAt:         now,
		})
		if outboxErr != nil {
			return mapAIRepositoryError(outboxErr)
		}
		result.OutboundMessageID = commands.MessageID(outbound.ID)
		result.OutboxEntryID = commands.ID(outboxEntry.ID)
		result.Enqueued = true

		// SocialAPI accepts at most one image per provider request.
		// Queue each remaining gallery image as an independent durable
		// outbound+outbox obligation with its own idempotency key and status.
		// One customer turn still consumes just one commercial AI reply.
		for i := 1; i < len(approvedMedia); i++ {
			photo := approvedMedia[i]
			caption := fmt.Sprintf("📷 صورة %d من %d", i+1, len(approvedMedia))
			encoded, encodeErr := EncodeInteractiveContentReference(ports.InteractiveMessage{
				Text: caption, MediaID: photo.MediaID, MediaLinkID: photo.ID,
				MediaRequired: true,
			})
			if encodeErr != nil {
				return encodeErr
			}
			photoOutboundID := s.id()
			photoDedupe := fmt.Sprintf("%s:photo:%d:%s", dedupeKey, i, photo.ID)
			photoOutbound, createErr := s.OutboundRepository.CreatePending(txCtx, ports.OutboundMessageDraft{
				ID: photoOutboundID, BusinessID: businessID, ConversationID: conversationID,
				ConversationReferenceID: reference.ID, ConnectionID: *reference.ConnectionID,
				ProviderRef: command.ProviderRef, Channel: command.Channel, Origin: "ai",
				Transport: "provider", ContentReference: encoded,
				ProviderIdempotencyKey: photoDedupe,
				CorrelationID:          uuidStringPointer(command.Meta.CorrelationID),
				CausationID:            uuidStringPointer(decision.ID),
			})
			if createErr != nil {
				return mapAIRepositoryError(createErr)
			}
			if s.MessageRepository != nil {
				_, msgErr := s.MessageRepository.Record(txCtx, ports.CommunicationMessageDraft{
					ID: s.id(), BusinessID: businessID, ConversationReferenceID: reference.ID,
					OutboundMessageID: &photoOutbound.ID, Direction: "outbound", Origin: "ai",
					Transport: "provider", ContentType: "mixed", TextContent: &caption,
					ContentReference: encoded, Visibility: "public",
					OccurredAt: s.now(), CreatedAt: s.now(),
				})
				if msgErr != nil {
					return mapAIRepositoryError(msgErr)
				}
			}
			if _, enqueueErr := s.Outbox.Enqueue(txCtx, ports.OutboxEntryDraft{
				ID: s.id(), BusinessID: businessID, OutboundMessageID: photoOutbound.ID,
				CommandType: OutboundSendCommandType, DedupeKey: photoDedupe,
				AvailableAt: now.Add(time.Duration(i) * 3 * time.Second),
				CreatedAt:   now, UpdatedAt: now,
			}); enqueueErr != nil {
				return mapAIRepositoryError(enqueueErr)
			}
			log.Printf("[CatalogMedia] stage=photo_queued business=%s run=%s outbound=%s image=%d/%d", businessID, run.ID, photoOutbound.ID, i+1, len(approvedMedia))
		}
		// Preserve main's execution audit lifecycle, within the same transaction
		// as durable outbound enqueue. Delivery confirmation remains separate.
		executedRecord, execErr := s.DecisionRepository.MarkExecuted(txCtx, ports.AIDecisionExecutionPatch{
			BusinessID:         businessID,
			DecisionID:         decision.ID,
			ExecutionReference: outbound.ID,
			Outcome:            "enqueued",
			ExecutedAt:         now,
		})
		if execErr != nil {
			return mapAIRepositoryError(execErr)
		}
		result.Decision = aiDecisionView(executedRecord)
		return nil
	})

	if err != nil {
		if errors.Is(err, ports.ErrBusinessAIDisabled) {
			log.Printf("[AutoReply] SKIPPED business=%s reason=business_ai_disabled_before_execution", businessID)
			s.markFailedSafe(ctx, run, ports.AIRunFailureStagePolicy, string(ports.AIRunFailureCategoryPolicyDenial), "business AI disabled during run")
			return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, nil
		}
		log.Printf("[AutoReply] EXECUTE_FAILED business=%s err=%v", businessID, err)
		s.markFailedSafe(ctx, run, ports.AIRunFailureStageExecution, string(ports.AIRunFailureCategoryExecutionFailure), err.Error())
		return commands.AutoReplyResult{}, err
	}

	if definition.RequiresHuman && effective.PolicyDecision == "allowed" {
		// This confirms the waiting_human lifecycle change and the outbox
		// entry committed together. It does NOT claim employee assignment
		// or delivery by the external channel provider.
		log.Printf("[AutoReply] HUMAN_HANDOFF_COMMITTED business=%s conversation=%s run=%s decision=%s state=waiting_human ownership=unchanged enqueued=%t outbound=%s",
			businessID, conversationID, run.ID, decisionID, result.Enqueued, result.OutboundMessageID)
	}

	// Persist bounded historical conversation references from the validated
	// proposal and retire legacy focus/comparison selectors. References are
	// context only; they never constrain current-turn catalog retrieval.
	if s.StateRepository != nil {
		if stateErr := s.persistValidatedProposalState(ctx, loadedState, businessID, conversationID, proposal, builtContext); stateErr != nil {
			log.Printf("[AutoReply] CONVERSATION_STATE_PERSIST_FAILED business=%s conversation=%s err=%v", businessID, conversationID, stateErr)
		}
	}

	// Per contract ⑨ §31, Mark COMPLETED.
	s.markCompletedSafe(ctx, run)
	log.Printf("[AutoReply] COMPLETED business=%s conversation=%s run=%s capability=%s policy=%s action=%s enqueued=%v outbound=%s outbox=%s",
		businessID, conversationID, run.ID, proposal.Capability, effective.PolicyDecision,
		result.Action, result.Enqueued, result.OutboundMessageID, result.OutboxEntryID)

	// Per Item 4: recordAIUsage now returns an error when AppendRecord
	// fails. The reply is already enqueued (customer received it), but
	// we MUST NOT silently swallow the telemetry failure — the
	// entitlement would drift (ai_replies_used not incremented even
	// though the reply was sent). The error is logged + returned to
	// the caller (worker pool / webhook) so the failure is visible
	// + the platform admin can investigate entitlement drift.
	if usageErr := s.recordAIUsage(ctx, businessID, out, run, result.Enqueued); usageErr != nil {
		log.Printf("[AutoReply] AI_USAGE_PERSISTENCE_ERROR business=%s conversation=%s err=%v (reply was enqueued but entitlement may have drifted — propagating per Item 4)", businessID, conversationID, usageErr)
		// The reply is already sent — we don't fail the Handle
		// (the customer received the response). But we return
		// the error so the caller can log + alert on the drift.
		// The run is already marked COMPLETED — the reply
		// succeeded, not the telemetry.
		return result, usageErr
	}

	// Per ADR-039: refresh the conversation summary if the turn
	// threshold has been reached. This runs in a separate goroutine with
	// a fresh context so it doesn't block the response to the customer.
	// Errors are logged but never fail the AutoReply — summary is a
	// background optimization, not a critical path.
	if s.SummaryService != nil {
		go func(bizID, convID string) {
			// Per audit B-CRIT-1: detached summarization goroutine —
			// panics here would crash the API worker process.
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[SummaryService] PANIC business=%s conversation=%s recovered=%v", bizID, convID, r)
				}
			}()
			sumCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			summaryResult, sumErr := s.SummaryService.MaybeSummarize(sumCtx, bizID, convID)
			if sumErr != nil {
				log.Printf("[SummaryService] ERROR business=%s conversation=%s err=%v", bizID, convID, sumErr)
				return
			}
			if summaryResult.Summarized {
				log.Printf("[SummaryService] REFRESHED business=%s conversation=%s old_turns=%d new_turns=%d",
					bizID, convID, summaryResult.PreviousTurnCount, summaryResult.NewTurnCount)
			}
		}(businessID, conversationID)
	}

	// Per contract ⑧ §5, publish realtime events for the dashboard.
	if s.Realtime != nil && result.Enqueued {
		data, _ := json.Marshal(map[string]any{
			"decision_id":         result.Decision.ID,
			"outbound_message_id": result.OutboundMessageID,
			"conversation_id":     conversationID,
			"text":                proposal.ResponseText,
			"action":              result.Action,
			"capability":          result.Capability,
			"ai_run_id":           run.ID,
		})
		var correlationID *string
		if command.Meta.CorrelationID != "" {
			correlationID = &command.Meta.CorrelationID
		}
		_ = s.Realtime.Publish(ctx, ports.RealtimeEvent{
			EventID:       uuid.NewString(),
			EventType:     "conversation.ai_replied",
			BusinessID:    businessID,
			ResourceType:  "conversation",
			ResourceID:    conversationID,
			OccurredAt:    s.now(),
			CorrelationID: correlationID,
			Data:          data,
		})
	}

	return result, nil
}

func (s AutoReplyService) validate(command commands.AutoReplyCommand) error {
	if s.Mode != AutoReplyModeRestrictedAuto {
		return appErrors.New(appErrors.CodeInvalidState, "auto reply is not enabled in restricted_auto mode")
	}
	if command.Meta.Actor.BusinessID == "" || command.ConversationID == "" || strings.TrimSpace(command.SourceMessageReference) == "" || strings.TrimSpace(command.Text) == "" || strings.TrimSpace(command.Channel) == "" || strings.TrimSpace(command.ProviderRef) == "" {
		return appErrors.New(appErrors.CodeValidation, "business, conversation, source message, text, channel, and provider are required")
	}
	if command.Channel != "facebook" && command.Channel != "instagram" && command.Channel != "whatsapp" {
		return appErrors.New(appErrors.CodeValidation, "unsupported auto reply channel")
	}
	return nil
}

// EncodeInlineTextContentReference encodes text as an inline content reference.
func EncodeInlineTextContentReference(text string) string {
	return "content://inline-text/v1/" + base64.RawURLEncoding.EncodeToString([]byte(text))
}

// DecodeInlineTextContentReference decodes an inline content reference.
func DecodeInlineTextContentReference(reference string) (string, error) {
	const prefix = "content://inline-text/v1/"
	if !strings.HasPrefix(reference, prefix) {
		return "", errors.New("unsupported content reference")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(reference, prefix))
	if err != nil {
		return "", fmt.Errorf("decode inline text content: %w", err)
	}
	return string(decoded), nil
}

func (s AutoReplyService) now() time.Time {
	if s.Now == nil {
		return time.Now().UTC()
	}
	return s.Now().UTC()
}

func (s AutoReplyService) id() string {
	if s.NewID == nil {
		return uuid.NewString()
	}
	return s.NewID()
}

func (s AutoReplyService) policyVersionOr() string {
	if strings.TrimSpace(s.PolicyVersion) == "" {
		return "auto-reply-v1"
	}
	return s.PolicyVersion
}

// markContextBuiltSafe, markRunningSafe, etc. are no-ops when RunRepository
// is nil (e.g., unit tests that don't need the trace). They're safe to call
// on a zero-value AIRunRecord.
//
// Per audit B-HIGH-2: previously every call silently dropped the transition
// error with `_, _ = lc.MarkX(...)`. Now logged so a failed lifecycle
// transition (DB outage, race condition) is visible in production logs.
func (s AutoReplyService) markContextBuiltSafe(ctx context.Context, run ports.AIRunRecord) {
	if s.RunRepository == nil || run.ID == "" {
		return
	}
	lc := NewAIRunLifecycle(s.RunRepository)
	if _, err := lc.MarkContextBuilt(ctx, run.BusinessID, run.ID); err != nil {
		log.Printf("[AutoReply] LIFECYCLE_TRANSITION_FAILED business=%s run=%s transition=context_built err=%v",
			run.BusinessID, run.ID, err)
	}
}

func (s AutoReplyService) markRunningSafe(ctx context.Context, run ports.AIRunRecord) {
	if s.RunRepository == nil || run.ID == "" {
		return
	}
	lc := NewAIRunLifecycle(s.RunRepository)
	if _, err := lc.MarkRunning(ctx, run.BusinessID, run.ID); err != nil {
		log.Printf("[AutoReply] LIFECYCLE_TRANSITION_FAILED business=%s run=%s transition=running err=%v",
			run.BusinessID, run.ID, err)
	}
}

func (s AutoReplyService) markCompletedSafe(ctx context.Context, run ports.AIRunRecord) {
	if s.RunRepository == nil || run.ID == "" {
		return
	}
	lc := NewAIRunLifecycle(s.RunRepository)
	if _, err := lc.MarkCompleted(ctx, run.BusinessID, run.ID); err != nil {
		log.Printf("[AutoReply] LIFECYCLE_TRANSITION_FAILED business=%s run=%s transition=completed err=%v",
			run.BusinessID, run.ID, err)
	}
}

func (s AutoReplyService) markFailedSafe(ctx context.Context, run ports.AIRunRecord, stage, category, reason string) {
	if s.RunRepository == nil || run.ID == "" {
		return
	}
	// Even if the caller was canceled by the model transport, the failure
	// state must be persisted. This short deadline only bounds database
	// finalization; it does not shorten Native Gemini/DeepSeek's request timeout.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	lc := NewAIRunLifecycle(s.RunRepository)
	if _, err := lc.MarkFailed(persistCtx, run.BusinessID, run.ID, stage, category, reason); err != nil {
		// CRITICAL: if MarkFailed itself fails, the run stays in its prior
		// state forever — the contract ⑧ §13-14 promise that every run has
		// a terminal status is broken. Log loudly so operators can manually
		// reconcile the run table.
		log.Printf("[AutoReply] LIFECYCLE_MARK_FAILED_FAILED business=%s run=%s stage=%s category=%s reason=%q err=%v — RUN STUCK, manual reconciliation needed",
			run.BusinessID, run.ID, stage, category, reason, err)
	}
}

// persistDecision is a non-transactional best-effort persist for the blocked
// decision path. Used when validation fails and we still want an audit row.
func (s AutoReplyService) persistDecision(ctx context.Context, draft ports.AIDecisionDraft) error {
	if s.DecisionRepository == nil {
		return nil
	}
	_, err := s.DecisionRepository.CreateProposed(ctx, draft)
	return err
}

// encodeReasonCodes serializes a list of reason codes as JSON for persistence.
func encodeReasonCodes(codes []string) []byte {
	if len(codes) == 0 {
		return []byte(`[]`)
	}
	var sb strings.Builder
	sb.WriteByte('[')
	for i, c := range codes {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('"')
		sb.WriteString(c)
		sb.WriteByte('"')
	}
	sb.WriteByte(']')
	return []byte(sb.String())
}

// encodeProposalSelectedAsJSON serializes the contract ④ §4 selected[] as
// the legacy ai_decisions.evidence_references JSON shape for persistence.
func encodeProposalSelectedAsJSON(selected []ports.SelectedReference) []byte {
	if len(selected) == 0 {
		return []byte(`[]`)
	}
	var sb strings.Builder
	sb.WriteByte('[')
	for i, ref := range selected {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"item_id":"`)
		sb.WriteString(ref.ItemID)
		sb.WriteByte('"')
		if ref.VariantID != nil && *ref.VariantID != "" {
			sb.WriteString(`,"variant_id":"`)
			sb.WriteString(*ref.VariantID)
			sb.WriteByte('"')
		}
		if ref.OfferID != nil && *ref.OfferID != "" {
			sb.WriteString(`,"offer_id":"`)
			sb.WriteString(*ref.OfferID)
			sb.WriteByte('"')
		}
		sb.WriteByte('}')
	}
	sb.WriteByte(']')
	return []byte(sb.String())
}

// derefCustomerSalesContext safely dereferences a *ports.CustomerSalesContext, returning a zero
// value if nil. Used when passing the context to CatalogBatchController
// which expects a value (not a pointer).
func derefCustomerSalesContext(ctx *ports.CustomerSalesContext) ports.CustomerSalesContext {
	if ctx == nil {
		return ports.CustomerSalesContext{}
	}
	return *ctx
}

func uuidStringPointer(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if _, err := uuid.Parse(value); err != nil {
		return nil
	}
	return &value
}

func pointerTo(value time.Time) *time.Time { return &value }

func (s *AutoReplyService) persistValidatedProposalState(
	ctx context.Context,
	current *ports.ConversationStateRecord,
	businessID string,
	conversationID string,
	proposal ports.CapabilityDecision,
	context *ports.CustomerSalesContext,
) error {
	if s.StateRepository == nil {
		return nil
	}

	next := ports.ConversationStateRecord{
		BusinessID:     businessID,
		ConversationID: conversationID,
	}
	if current != nil {
		next = *current
		next.BusinessID = businessID
		next.ConversationID = conversationID
	}

	hadLegacySelector := current != nil && (current.Focus != nil || current.Comparison != nil)
	if len(proposal.Selected) == 0 && !hadLegacySelector {
		return nil
	}

	appendHistoricalReference := func(reference ports.ConversationReference) {
		if strings.TrimSpace(reference.ID) == "" {
			return
		}
		for _, previous := range next.Previous {
			if previous.Type == reference.Type && previous.ID == reference.ID {
				return
			}
		}
		next.Previous = append(next.Previous, reference)
	}

	// Migrate a legacy focused entity into history before clearing the old
	// selector. It remains context only and cannot narrow future retrieval.
	if current != nil && current.Focus != nil {
		appendHistoricalReference(*current.Focus)
	}
	if current != nil && current.Comparison != nil {
		// Comparison member IDs may identify either items or offers in legacy
		// rows. Preserve them as opaque historical references; do not guess
		// their entity type or reuse them as a current comparison target.
		for _, id := range current.Comparison.IDs {
			appendHistoricalReference(ports.ConversationReference{
				Type: "comparison_member",
				ID:   strings.TrimSpace(id),
			})
		}
	}

	itemName := func(itemID string) *string {
		if context == nil {
			return nil
		}
		for _, item := range context.CatalogEvidence {
			if item.Reference == itemID && strings.TrimSpace(item.Name) != "" {
				name := item.Name
				return &name
			}
		}
		return nil
	}

	// Store validated selections as bounded historical references. They are
	// conversational context only; the current request and catalog evidence
	// determine what the model should answer on the next turn.
	for _, ref := range proposal.Selected {
		itemID := strings.TrimSpace(ref.ItemID)
		if itemID == "" {
			continue
		}
		reference := ports.ConversationReference{
			Type: "item",
			ID:   itemID,
			Name: itemName(itemID),
		}
		if ref.VariantID != nil && strings.TrimSpace(*ref.VariantID) != "" {
			variantID := strings.TrimSpace(*ref.VariantID)
			reference.Type = "variant"
			reference.ID = variantID
			reference.ItemID = &itemID
		}
		if ref.OfferID != nil && strings.TrimSpace(*ref.OfferID) != "" {
			offerID := strings.TrimSpace(*ref.OfferID)
			reference.Type = "offer"
			reference.ID = offerID
			reference.ItemID = &itemID
		}
		appendHistoricalReference(reference)
	}
	if len(next.Previous) > 8 {
		next.Previous = append([]ports.ConversationReference(nil), next.Previous[len(next.Previous)-8:]...)
	}

	// Retire legacy selectors on every completed turn, even when the model
	// selected no catalog entity. Preserve the original message history.
	next.Focus = nil
	next.Comparison = nil

	_, err := s.StateRepository.UpsertValidated(ctx, next)
	return err
}

func catalogManifestItemCount(manifest *ports.CatalogAIManifest) int {
	if manifest == nil {
		return 0
	}
	return manifest.TotalActiveItems
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

var _ commands.AutoReplyHandler = AutoReplyService{}

// recordAIUsage persists per-execution telemetry to ai_usage_records.
//
// This is the END-TO-END wiring that connects:
//
//	AI model API response (usageMetadata)
//	→ token extraction (CustomerSalesUsageTelemetry)
//	→ pricing lookup (AIProviderPricingRepository)
//	→ provider_cost computation
//	→ ai_usage_records INSERT (AppendRecord)
//	→ subscription_ai_usage aggregate refresh
//	→ Platform Admin AI Usage API
//
// Per AIUsageTokenTelemetry.md:
//
//	§3  — final_ai_replies counts ONLY when a Final AI Response is produced.
//	       If the reply was enqueued (sent to the customer), it counts as 1.
//	§6  — every AI execution records: tokens, model_requests, tool_calls,
//	       final_ai_replies, provider_cost, pricing_version.
//	§10 — provider_cost = input_tokens * input_rate + cached * cached_rate
//	       + output_tokens * output_rate (per the pricing version).
//	§31 — cost is computed from actual token consumption + pricing version,
//	       NOT from (AI Replies × fixed cost).
//
// Per Item 4: returns an error when AppendRecord fails — the caller
// (Handle) MUST propagate this so entitlement drift is NOT silent.
//
// Per Item 4 (revised): ALL silent-success paths are closed:
//   - AIUsage == nil + replyEnqueued → ERROR (cannot account without repo)
//   - Subscriptions == nil + replyEnqueued → ERROR (cannot resolve subscription)
//   - Subscriptions.List() error + replyEnqueued → ERROR (subscription lookup failure)
//   - subscriptionID == "" + replyEnqueued → ERROR (no active subscription)
//   - AppendRecord() error → ERROR (persistence failure)
//
// When replyEnqueued is false, telemetry is best-effort (the reply
// wasn't sent, so no entitlement was consumed — nil return is OK).
func (s AutoReplyService) recordAIUsage(ctx context.Context, businessID string, out ports.CustomerSalesDecisionOutput, run ports.AIRunRecord, replyEnqueued bool) error {
	if s.AIUsage == nil {
		if replyEnqueued {
			log.Printf("[AutoReply] AI_USAGE_ENTITLEMENT_DRIFT business=%s reason=AIUsage_repository_not_wired replyEnqueued=true (entitlement cannot be accounted — propagating error per Item 4)", businessID)
			return fmt.Errorf("ai usage repository not wired but reply was enqueued (entitlement drift — per Item 4)")
		}
		log.Printf("[AutoReply] AI_USAGE_SKIP business=%s reason=AIUsage_repository_not_wired replyEnqueued=false", businessID)
		return nil
	}
	now := s.now()
	// Find the business's active subscription ID for association.
	var subscriptionID string
	if s.Subscriptions == nil {
		if replyEnqueued {
			log.Printf("[AutoReply] AI_USAGE_ENTITLEMENT_DRIFT business=%s reason=Subscriptions_repository_not_wired replyEnqueued=true (cannot resolve subscription — propagating error per Item 4)", businessID)
			return fmt.Errorf("subscription repository not wired but reply was enqueued (entitlement drift — per Item 4)")
		}
		log.Printf("[AutoReply] AI_USAGE_SKIP business=%s reason=Subscriptions_repository_not_wired replyEnqueued=false", businessID)
		return nil
	}
	page, subErr := s.Subscriptions.List(ctx, ports.SubscriptionListFilter{
		BusinessID: businessID,
		Status:     "ACTIVE",
		Limit:      1,
	})
	if subErr != nil {
		if replyEnqueued {
			log.Printf("[AutoReply] AI_USAGE_ENTITLEMENT_DRIFT business=%s reason=subscription_list_failed replyEnqueued=true err=%v (propagating error per Item 4)", businessID, subErr)
			return fmt.Errorf("subscription lookup failed but reply was enqueued (entitlement drift — per Item 4): %w", subErr)
		}
		log.Printf("[AutoReply] AI_USAGE_SKIP business=%s reason=subscription_list_failed replyEnqueued=false err=%v", businessID, subErr)
		return nil
	}
	if len(page.Items) == 0 {
		if replyEnqueued {
			log.Printf("[AutoReply] AI_USAGE_ENTITLEMENT_DRIFT business=%s reason=no_active_subscription replyEnqueued=true (reply was sent but subscription is missing — propagating error per Item 4)", businessID)
			return fmt.Errorf("no active subscription found but reply was enqueued (entitlement drift — per Item 4)")
		}
		log.Printf("[AutoReply] AI_USAGE_SKIP business=%s reason=no_active_subscription replyEnqueued=false", businessID)
		return nil
	}
	subscriptionID = page.Items[0].ID
	// Compute provider_cost from the pricing table.
	// Per AIUsageTokenTelemetry.md §10 + §31: cost is computed from actual
	// token consumption + pricing version, NOT from (AI Replies × fixed cost).
	//
	// AI model's UsageMetadata fields:
	//   promptTokenCount        = TOTAL input tokens (INCLUDING cached)
	//   cachedContentTokenCount = the subset served from cache
	//   candidatesTokenCount    = output tokens
	//
	// Billing: the non-cached input is billed at InputPerMillionYER, the
	// cached portion at CachedInputPerMillionYER (which is lower). We must
	// NOT bill cached tokens at both rates — that would double-count.
	// Therefore: non_cached_input = promptTokenCount - cachedContentTokenCount.
	//
	// P1-6 fix: when pricing lookup fails, we MUST NOT record the usage as
	// status="success" with cost=0 + pricing_version="unknown". That would
	// (a) hide the pricing failure from operators, (b) understate the
	// actual provider cost in the aggregate, (c) count the call as a
	// successful AI Reply in the entitlement counter.
	//
	// Instead, the record is persisted with status="pricing_failed" so:
	// - operators see the failure in the audit + usage logs
	// - the aggregate's final_ai_replies counter does NOT increment
	//   (only status="success" counts toward the commercial AI Reply
	//   entitlement per Contract §33)
	// - provider_cost_yer stays at 0 (honest — we couldn't compute it)
	// - pricing_version stays at "unknown" (honest — we couldn't resolve it)
	//
	// The frontend Platform Admin AI Usage view shows the failed pricing
	// records separately so operators can investigate pricing gaps.
	providerCostYER := 0
	pricingVersion, gatewayCostUSD, gatewayFXRate, pricingFailed := nativeProviderSpend(out.Usage, s.GatewayFXRateYER)
	if pricingFailed {
		if calculatedYER, version, unpriced := nativeTokenPricedSpend(ctx, s.AIPricing, out.Usage); !unpriced {
			providerCostYER = calculatedYER
			pricingVersion = version
			pricingFailed = false
		}
	}
	totalInput := out.Usage.InputTokens
	cachedInput := out.Usage.CachedTokens
	nonCachedInput := totalInput - cachedInput
	if nonCachedInput < 0 {
		nonCachedInput = 0
	}
	// Per §3 + Item 3: final_ai_replies = 1 when a Final AI Response was
	// produced and enqueued (sent to the customer). This is the
	// COMMERCIAL metric — it counts toward the merchant's AI Reply
	// entitlement. Pricing failure is a COST-CALCULATION failure, NOT
	// a reply-failure: the customer received the response, so the
	// entitlement MUST be consumed.
	//
	// The previous logic conflated the two: when pricing failed, it set
	// final_ai_replies=0 — which silently erased the reply from the
	// entitlement counter. That let merchants send unlimited replies
	// when pricing was broken.
	//
	// Now: final_ai_replies=1 IF replyEnqueued (regardless of pricing
	// success). The record's `status` field carries the pricing
	// failure flag separately so operators can see "this reply's cost
	// is uncomputed" without erasing the entitlement consumption.
	//
	// The aggregate's `provider_cost_yer` will understate the real cost
	// (pricing_failed records contribute 0). That's honest — we don't
	// invent a cost. Operators see the gap via the status field.
	finalAIReplies := 0
	if replyEnqueued {
		finalAIReplies = 1
	}
	// recordStatus tracks COST calculation status, NOT reply delivery.
	// "success" = cost computed; "pricing_failed" = cost uncomputed
	// (provider_cost_yer=0 is honest — we don't know the real cost).
	// final_ai_replies is independent — it tracks reply delivery.
	recordStatus := "success"
	if pricingFailed {
		recordStatus = "pricing_failed"
	}
	// Per §6: record the per-execution row.
	recordID := s.NewID()
	correlationID := run.ID
	// The bounded capability path makes one selection directly, or a catalog
	// request followed by one final selection. Preserve historical trace counting
	// for callers returning the internal legacy proposal shape.
	toolCallCount := 0
	if out.Decision.Capability != "" {
		toolCallCount = 1
		if out.Decision.Capability == ports.CustomerSalesCapabilityFullCatalog {
			toolCallCount = 2
		}
	} else if s.RunRepository != nil && run.ID != "" {
		if toolCalls, tcErr := s.RunRepository.ListToolCalls(ctx, run.ID); tcErr == nil {
			toolCallCount = len(toolCalls)
		}
	}
	usageRecord := ports.AIUsageAppend{
		ID:                recordID,
		BusinessID:        businessID,
		SubscriptionID:    subscriptionID,
		Provider:          usageProvider(out.Usage.Provider),
		Model:             out.Usage.Model,
		InputTokens:       int64(nonCachedInput),
		CachedInputTokens: int64(cachedInput),
		OutputTokens:      int64(out.Usage.OutputTokens),
		ModelRequests:     out.Usage.ModelRequests,
		ToolCalls:         toolCallCount,
		FinalAIReplies:    finalAIReplies,
		ProviderCostYER:   providerCostYER,

		PricingVersion: pricingVersion,
		Status:         recordStatus,
		CorrelationID:  &correlationID,
		StartedAt:      now.Add(-time.Duration(out.LatencyMs) * time.Millisecond),
		CompletedAt:    now,
		Now:            now,
	}
	usageRecord.GatewayCostUSD, usageRecord.GatewayFXRateYER = gatewayCostUSD, gatewayFXRate
	usageRecord.GatewayCallID, usageRecord.GatewayDeploymentID = out.Usage.GatewayCallID, out.Usage.GatewayDeploymentID
	_, err := s.AIUsage.AppendRecord(ctx, usageRecord)
	if err != nil {
		// Per Item 4: do NOT silently swallow this error. Return it
		// so the caller (Handle) propagates it — the reply was
		// already enqueued (customer received it), but the
		// entitlement MUST NOT drift silently. The error surfaces
		// to the worker pool / webhook caller as a signal that
		// entitlement accounting may be inconsistent.
		log.Printf("[AutoReply] AI_USAGE_RECORD_FAILED business=%s subscription=%s err=%v (entitlement may drift — propagating per Item 4)", businessID, subscriptionID, err)
		return fmt.Errorf("ai usage record failed (entitlement may drift): %w", err)
	}
	log.Printf("[AutoReply] AI_USAGE_RECORDED business=%s subscription=%s tokens_in=%d tokens_cached=%d tokens_out=%d cost_yer=%d final_replies=%d pricing=%s status=%s",
		businessID, subscriptionID, out.Usage.InputTokens, out.Usage.CachedTokens, out.Usage.OutputTokens, providerCostYER, finalAIReplies, pricingVersion, recordStatus)
	return nil
}

func (s AutoReplyService) enqueueFallbackHandoff(ctx context.Context, command commands.AutoReplyCommand, run ports.AIRunRecord, failureReason string) (commands.AutoReplyResult, error) {
	businessID := string(command.Meta.Actor.BusinessID)
	conversationID := string(command.ConversationID)
	sourceMessageRef := command.SourceMessageReference
	policyVersion := s.policyVersionOr()
	now := s.now()

	log.Printf("[AutoReply] FAIL_SAFE_HANDOFF_TRIGGER business=%s conversation=%s run=%s reason=%s",
		businessID, conversationID, run.ID, failureReason)

	if s.Transactions == nil || s.ReferenceRepository == nil || s.OutboundRepository == nil || s.Outbox == nil {
		return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, fmt.Errorf("fail-safe handoff dependencies unavailable: %s", failureReason)
	}

	fallbackText := "عذراً منك، نواجه ضغطاً في الرد حالياً. تم تحويل محادثتك إلى أحد موظفينا وسيقوم بالرد عليك في أقرب وقت."
	result := commands.AutoReplyResult{Action: "human_request", Capability: string(ports.CustomerSalesCapabilityHandoff)}

	txErr := s.Transactions.Within(ctx, func(txCtx context.Context) error {
		reference, refErr := s.ReferenceRepository.GetCurrentByConversation(txCtx, businessID, conversationID, "provider")
		if refErr != nil {
			return mapAIRepositoryError(refErr)
		}
		if reference.ConnectionID == nil || strings.TrimSpace(*reference.ConnectionID) == "" || strings.TrimSpace(reference.ResourceID) == "" {
			return appErrors.New(appErrors.CodeInvalidState, "conversation provider reference is incomplete")
		}

		if s.Conversations != nil {
			st := "waiting_human"
			own := "human"
			if _, convErr := s.Conversations.TransitionLifecycle(txCtx, ports.ConversationLifecycleTransition{
				BusinessID:     businessID,
				ConversationID: conversationID,
				State:          &st,
				Ownership:      &own,
				LastActivityAt: &now,
			}); convErr != nil {
				return mapAIRepositoryError(convErr)
			}
		}

		decisionID := s.id()
		decisionDraft := ports.AIDecisionDraft{
			ID:                     decisionID,
			BusinessID:             businessID,
			ConversationID:         &conversationID,
			SourceMessageReference: &sourceMessageRef,
			RequestedAction:        "human_request",
			RequestedCapability:    stringPtr(string(ports.CustomerSalesCapabilityHandoff)),
			EffectiveCapability:    stringPtr(string(ports.CustomerSalesCapabilityHandoff)),
			ConfidenceBand:         "unknown",
			RequiresHuman:          true,
			MissingInformation:     encodeReasonCodes([]string{failureReason}),
			ReasonCodes:            encodeReasonCodes([]string{"fail_safe_handoff"}),
			PolicyVersion:          policyVersion,
			SchemaVersion:          1,
			Lifecycle:              "proposed",
			PolicyDecision:         stringPtr("allowed"),
			EffectiveAction:        stringPtr("human_request"),
			CreatedAt:              now,
			UpdatedAt:              now,
		}
		if run.ID != "" {
			decisionDraft.AIRunID = &run.ID
		}
		if s.DecisionRepository != nil {
			decision, createErr := s.DecisionRepository.CreateProposed(txCtx, decisionDraft)
			if createErr != nil {
				return mapAIRepositoryError(createErr)
			}
			result.Decision = aiDecisionView(decision)
		}

		dedupeKey := "auto-reply-fallback:" + sourceMessageRef
		outboundID := s.id()
		contentReference := EncodeInlineTextContentReference(fallbackText)

		outbound, outboundErr := s.OutboundRepository.CreatePending(txCtx, ports.OutboundMessageDraft{
			ID:                      outboundID,
			BusinessID:              businessID,
			ConversationID:          conversationID,
			ConversationReferenceID: reference.ID,
			ConnectionID:            *reference.ConnectionID,
			ProviderRef:             command.ProviderRef,
			Channel:                 command.Channel,
			Origin:                  "ai",
			Transport:               "provider",
			ContentReference:        contentReference,
			ProviderIdempotencyKey:  dedupeKey,
			CorrelationID:           uuidStringPointer(command.Meta.CorrelationID),
			CausationID:             uuidStringPointer(decisionID),
		})
		if outboundErr != nil {
			return mapAIRepositoryError(outboundErr)
		}

		if s.MessageRepository != nil {
			msgDraft := ports.CommunicationMessageDraft{
				ID:                      s.id(),
				BusinessID:              businessID,
				ConversationReferenceID: reference.ID,
				OutboundMessageID:       &outbound.ID,
				Direction:               "outbound",
				Origin:                  "ai",
				Transport:               "provider",
				ContentType:             "text",
				TextContent:             &fallbackText,
				ContentReference:        contentReference,
				Visibility:              "public",
				OccurredAt:              now,
				CreatedAt:               now,
			}
			if _, msgErr := s.MessageRepository.Record(txCtx, msgDraft); msgErr != nil {
				return mapAIRepositoryError(msgErr)
			}
		}

		outboxEntry, outboxErr := s.Outbox.Enqueue(txCtx, ports.OutboxEntryDraft{
			ID:                s.id(),
			BusinessID:        businessID,
			OutboundMessageID: outbound.ID,
			CommandType:       OutboundSendCommandType,
			DedupeKey:         dedupeKey,
			AvailableAt:       now,
			CreatedAt:         now,
			UpdatedAt:         now,
		})
		if outboxErr != nil {
			return mapAIRepositoryError(outboxErr)
		}

		result.OutboundMessageID = commands.MessageID(outbound.ID)
		result.OutboxEntryID = commands.ID(outboxEntry.ID)
		result.Enqueued = true
		return nil
	})

	if txErr != nil {
		log.Printf("[AutoReply] FAIL_SAFE_HANDOFF_TX_ERROR business=%s conversation=%s err=%v", businessID, conversationID, txErr)
		return commands.AutoReplyResult{Action: "no_action", Enqueued: false}, txErr
	}

	log.Printf("[AutoReply] FAIL_SAFE_HANDOFF_ENQUEUED business=%s conversation=%s outbound=%s outbox=%s",
		businessID, conversationID, result.OutboundMessageID, result.OutboxEntryID)
	return result, nil
}
