package handlers

import (
	"context"
	"errors"
	"strings"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/adapters/primary/http/contract"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/authorization"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/commands"
	appErrors "github.com/Ammar777782439/mujeeb24-backend-go/internal/application/errors"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/merchantassist"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/queries"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/services"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/domain/ai/contracts"
)

type ScopeProvider interface {
	Resolve(context.Context, commands.BusinessID) (commands.ActorContext, error)
}

type PlatformAccessChecker interface {
	IsActiveSuperAdmin(context.Context, string) (bool, error)
}

type Dependencies struct {
	CatalogMediaService              services.CatalogMediaService
	CatalogImageUpload               services.CatalogImageUploadService
	ConversationAttachmentUpload     services.ConversationAttachmentUploadService
	SalesAdmin                       ports.SalesAdminPort
	Scope                            ScopeProvider
	PlatformAccess                   PlatformAccessChecker
	GetCurrentPrincipal              queries.GetCurrentPrincipalHandler
	ListAccessibleBusinesses         queries.ListAccessibleBusinessesHandler
	GetBusiness                      queries.GetBusinessHandler
	GetBusinessPolicy                queries.GetBusinessPolicyHandler
	GetDashboardOverview             queries.GetDashboardOverviewHandler
	GetDashboardFollowUps            queries.GetDashboardFollowUpsHandler
	GetBusinessSubscription          queries.GetBusinessSubscriptionHandler
	ListConversations                queries.ListConversationsHandler
	GetConversation                  queries.GetConversationHandler
	ClaimConversation                commands.ClaimConversationHandler
	GetConversationSummary           queries.GetConversationSummaryHandler
	GetConversationInboxOverview     queries.GetConversationInboxOverviewHandler
	ListConversationMessages         queries.ListConversationMessagesHandler
	GetConversationAttachmentReadURL queries.GetConversationAttachmentReadURLHandler
	CreateOutboundMessage            commands.CreateOutboundMessageHandler
	ListCustomers                    queries.ListCustomersHandler
	GetCustomer                      queries.GetCustomerHandler
	CreateCustomer                   commands.CreateCustomerHandler
	UpdateCustomer                   commands.UpdateCustomerHandler
	MergeCustomer                    commands.MergeCustomerHandler
	UpdateBusinessProfile            commands.UpdateBusinessProfileHandler
	UpdateBusinessPolicy             commands.UpdateBusinessPolicyHandler
	BeginChannelConnection           commands.BeginChannelConnectionHandler
	ReconnectChannel                 commands.ReconnectChannelHandler
	DisconnectChannel                commands.DisconnectChannelHandler
	RemoveChannel                    commands.RemoveChannelHandler
	PreviewChannelHistory            commands.PreviewChannelHistoryHandler
	PurgeChannelHistory              commands.PurgeChannelHistoryHandler
	UpdateConversation               commands.UpdateConversationHandler
	AssignConversation               commands.AssignConversationHandler
	UpdateConversationLabels         commands.UpdateConversationLabelsHandler
	AddPrivateNote                   commands.AddPrivateNoteHandler
	MarkConversationRead             commands.MarkConversationReadHandler
	CreateCannedReply                commands.CreateCannedReplyHandler
	UpdateCannedReply                commands.UpdateCannedReplyHandler
	SendCannedReply                  commands.SendCannedReplyHandler
	CreateAutomationRule             commands.CreateAutomationRuleHandler
	UpdateAutomationRule             commands.UpdateAutomationRuleHandler
	InviteTeamMember                 commands.InviteTeamMemberHandler
	PlatformInviteTeamMember         commands.InviteTeamMemberHandler
	AcceptTeamInvitation             commands.AcceptTeamInvitationHandler
	AcceptNewTeamInvitation          commands.AcceptNewTeamInvitationHandler
	RevokeTeamInvitation             commands.RevokeTeamInvitationHandler
	ResendTeamInvitation             commands.ResendTeamInvitationHandler
	UpdateTeamMemberRole             commands.UpdateTeamMemberRoleHandler
	UpdateTeamMemberAccess           commands.UpdateTeamMemberAccessHandler
	RevokeTeamMember                 commands.RevokeTeamMemberHandler
	CreateCatalog                    commands.CreateCatalogHandler
	UpdateCatalog                    commands.UpdateCatalogHandler
	CreateAttributeSchemaVersion     commands.CreateAttributeSchemaVersionHandler
	CreateCatalogItem                commands.CreateCatalogItemHandler
	UpdateCatalogItem                commands.UpdateCatalogItemHandler
	CreateOffer                      commands.CreateOfferHandler
	UpdateOffer                      commands.UpdateOfferHandler
	CreateVariant                    commands.CreateVariantHandler
	UpdateVariant                    commands.UpdateVariantHandler
	CreateLead                       commands.CreateLeadHandler
	UpdateLead                       commands.UpdateLeadHandler
	QualifyLead                      commands.QualifyLeadHandler
	MarkLeadLost                     commands.MarkLeadLostHandler
	CreateTransactionDraft           commands.CreateTransactionDraftHandler
	UpdateTransactionDraft           commands.UpdateTransactionDraftHandler
	ConfirmTransaction               commands.ConfirmTransactionHandler
	CancelTransaction                commands.CancelTransactionHandler
	SubmitTransactionReview          commands.SubmitTransactionReviewHandler
	ApproveTransactionReview         commands.ApproveTransactionReviewHandler
	RejectTransactionReview          commands.RejectTransactionReviewHandler
	AuthenticatePrincipal            commands.AuthenticatePrincipalHandler
	RotateRefreshSession             commands.RotateRefreshSessionHandler
	RevokeRefreshSession             commands.RevokeRefreshSessionHandler
	RequestHumanReview               commands.RequestHumanReviewHandler
	GetLiveness                      commands.QueryHandler[commands.GetLivenessQuery, commands.HealthView]
	GetReadiness                     commands.QueryHandler[commands.GetReadinessQuery, commands.HealthView]
	GetMetrics                       commands.QueryHandler[commands.GetMetricsQuery, commands.MetricsView]
	IngestSocialAPIWebhook           commands.IngestSocialAPIWebhookHandler

	ListChannelConnections    queries.ListChannelConnectionsHandler
	GetChannelConnection      queries.GetChannelConnectionHandler
	GetConnectionCapabilities queries.GetConnectionCapabilitiesHandler
	ListCannedReplies         queries.ListCannedRepliesHandler
	ListAutomationRules       queries.ListAutomationRulesHandler
	ListConversationAssignees queries.ListTeamMembersHandler
	ListTeamMembers           queries.ListTeamMembersHandler
	ListTeamInvitations       queries.ListTeamInvitationsHandler
	InspectTeamInvitation     queries.InspectTeamInvitationHandler
	ListCustomerConversations queries.ListCustomerConversationsHandler
	ListCustomerTransactions  queries.ListCustomerTransactionsHandler
	ListCatalogs              queries.ListCatalogsHandler
	GetCatalog                queries.GetCatalogHandler
	GetCatalogEntityContract  queries.GetCatalogEntityContractHandler
	ListCatalogItems          queries.ListCatalogItemsHandler
	GetCatalogItem            queries.GetCatalogItemHandler
	ListOffers                queries.ListOffersHandler
	ListVariants              queries.ListVariantsHandler
	ListAttributeSchemas      queries.ListAttributeSchemasHandler
	GetAttributeSchema        queries.GetAttributeSchemaHandler
	ListLeads                 queries.ListLeadsHandler
	GetLead                   queries.GetLeadHandler
	ListLeadAttributions      queries.ListLeadAttributionsHandler
	ListLeadScores            queries.ListLeadScoresHandler
	ListTransactions          queries.ListTransactionsHandler
	GetTransaction            queries.GetTransactionHandler
	GetTransactionReview      queries.GetTransactionReviewHandler
	ListAIDecisions           queries.ListAIDecisionsHandler
	GetAIDecision             queries.GetAIDecisionHandler
	ListAuditEvents           queries.ListAuditEventsHandler
	GetAuditEvent             queries.GetAuditEventHandler
}

type MerchantCatalogAIV2Deps struct {
	Handler *MerchantCatalogAIV2Handler
}

type Server struct {
	deps                Dependencies
	merchantCatalogAIV2 MerchantCatalogAIV2Deps
	merchantAssist      *merchantassist.Assistant
	platformDeps        PlatformDeps
	idempotency         *IdempotencyStore
}

type operationIDContextKey struct{}

func NewServer(deps Dependencies) *Server {
	return &Server{deps: deps, idempotency: NewIdempotencyStore()}
}

func (s *Server) WithMerchantAssist(assistant *merchantassist.Assistant) *Server {
	s.merchantAssist = assistant
	return s
}

func (s *Server) WithMerchantCatalogAIV2(deps MerchantCatalogAIV2Deps) *Server {
	s.merchantCatalogAIV2 = deps
	return s
}

func (s *Server) requireScope(ctx context.Context, businessID contract.UUID) (commands.ActorContext, error) {
	if s.deps.Scope == nil {
		return commands.ActorContext{}, appErrors.NotImplemented()
	}
	if businessID == "" {
		return commands.ActorContext{}, appErrors.New(appErrors.CodeValidation, "business_id is required")
	}
	actor, err := s.deps.Scope.Resolve(ctx, commands.BusinessID(businessID))
	if err != nil {
		return commands.ActorContext{}, err
	}
	if actor.BusinessID != commands.BusinessID(businessID) {
		return commands.ActorContext{}, appErrors.New(appErrors.CodeForbidden, "business scope mismatch")
	}
	if operationID, ok := ctx.Value(operationIDContextKey{}).(string); ok && operationID != "" {
		permission, classified := authorization.RequiredForOperation(operationID)
		if !classified {
			return commands.ActorContext{}, appErrors.New(appErrors.CodeForbidden, "operation is not classified in the permission registry")
		}
		if !authorization.Has(actor, permission) {
			return commands.ActorContext{}, appErrors.New(appErrors.CodeForbidden, "required permission is missing: "+permission)
		}
	}
	return actor, nil
}

func commandMeta(ctx context.Context, actor commands.ActorContext, h contract.CommandHeaders) commands.CommandMeta {
	meta := commands.CommandMeta{Actor: actor, RequestID: h.XRequestID, CorrelationID: h.XCorrelationID, IdempotencyKey: h.IdempotencyKey}
	if version := strings.Trim(h.IfMatch, "\""); version != "" {
		v := commands.ResourceVersion(version)
		meta.ExpectedVersion = &v
	}
	return meta
}
func queryMeta(actor commands.ActorContext, requestID, correlationID string) queries.QueryMeta {
	return queries.QueryMeta{Actor: actor, RequestID: requestID, CorrelationID: correlationID}
}

func (s *Server) ListConversations(ctx context.Context, in *contract.ConversationListInput) (*contract.List[contract.Conversation], error) {
	if s.deps.ListConversations == nil {
		return nil, mapApplicationError(appErrors.NotImplemented())
	}
	actor, err := s.requireScope(ctx, in.BusinessID)
	if err != nil {
		return nil, mapApplicationError(err)
	}
	result, err := s.deps.ListConversations.Handle(ctx, queries.ListConversationsQuery{Meta: queryMeta(actor, "", ""), Limit: in.Limit, Cursor: in.Cursor, Scope: in.Scope, Search: in.Search, State: in.State, Ownership: in.Ownership, Channel: in.Channel, CustomerID: optionalCustomerID(in.CustomerID)})
	if err != nil {
		return nil, mapApplicationError(err)
	}
	out := &contract.List[contract.Conversation]{}
	out.Body.RequestID = ""
	out.Body.Data = make([]contract.Conversation, 0, len(result.Items))
	for _, item := range result.Items {
		out.Body.Data = append(out.Body.Data, conversationProjection(item))
	}
	out.Body.Pagination = contract.Page{NextCursor: optionalString(result.NextCursor), HasMore: result.HasMore}
	return out, nil
}

func (s *Server) GetConversation(ctx context.Context, in *contract.ConversationInput) (*contract.Single[contract.Conversation], error) {
	if s.deps.GetConversation == nil {
		return nil, mapApplicationError(appErrors.NotImplemented())
	}
	actor, err := s.requireScope(ctx, in.BusinessID)
	if err != nil {
		return nil, mapApplicationError(err)
	}
	item, err := s.deps.GetConversation.Handle(ctx, queries.GetConversationQuery{Meta: queryMeta(actor, "", ""), ConversationID: commands.ConversationID(in.ConversationID)})
	if err != nil {
		return nil, mapApplicationError(err)
	}
	return singleConversation(item), nil
}

func (s *Server) CreateOutboundMessage(ctx context.Context, in *contract.ConversationMessageInput) (*contract.Single[contract.Message], error) {
	if s.deps.CreateOutboundMessage == nil {
		return nil, mapApplicationError(appErrors.NotImplemented())
	}
	actor, err := s.requireScope(ctx, in.BusinessID)
	if err != nil {
		return nil, mapApplicationError(err)
	}
	mediaIDs := make([]string, 0, len(in.Body.AttachmentMediaIDs))
	for _, mediaID := range in.Body.AttachmentMediaIDs {
		mediaIDs = append(mediaIDs, string(mediaID))
	}
	result, err := s.deps.CreateOutboundMessage.Handle(ctx, commands.CreateOutboundMessageCommand{
		Meta: commandMeta(ctx, actor, in.CommandHeaders), ConversationID: commands.ConversationID(in.ConversationID),
		Text: in.Body.Text, AttachmentMediaIDs: mediaIDs,
	})
	if err != nil {
		return nil, mapApplicationError(err)
	}
	return singleMessage(result.Message), nil
}

func (s *Server) ListCustomers(ctx context.Context, in *contract.CustomerListInput) (*contract.List[contract.Customer], error) {
	if s.deps.ListCustomers == nil {
		return nil, mapApplicationError(appErrors.NotImplemented())
	}
	actor, err := s.requireScope(ctx, in.BusinessID)
	if err != nil {
		return nil, mapApplicationError(err)
	}
	result, err := s.deps.ListCustomers.Handle(ctx, queries.ListCustomersQuery{Meta: queryMeta(actor, "", ""), Limit: in.Limit, Cursor: in.Cursor, Search: in.Search, Status: in.Status})
	if err != nil {
		return nil, mapApplicationError(err)
	}
	out := &contract.List[contract.Customer]{}
	out.Body.Data = make([]contract.Customer, 0, len(result.Items))
	for _, item := range result.Items {
		out.Body.Data = append(out.Body.Data, customerProjection(item))
	}
	out.Body.Pagination = contract.Page{NextCursor: optionalString(result.NextCursor), HasMore: result.HasMore}
	return out, nil
}

type dashboardHTTPError struct {
	contract.ErrorEnvelope
	status int
}

func (e *dashboardHTTPError) Error() string                         { return e.ErrorEnvelope.Error.Message }
func (e *dashboardHTTPError) GetStatus() int                        { return e.status }
func (e *dashboardHTTPError) ContentType(contentType string) string { return contentType }

func mapApplicationError(err error) error {
	if err == nil {
		return nil
	}
	var typed *appErrors.Error
	if !errors.As(err, &typed) {
		return &dashboardHTTPError{ErrorEnvelope: contract.ErrorEnvelope{Error: contract.ErrorBody{Code: "internal_error", Message: "internal error"}}, status: 500}
	}
	status := 500
	switch typed.Code {
	case appErrors.CodeValidation, appErrors.CodeInvalidState:
		status = 422
	case appErrors.CodeNotFound:
		status = 404
	case appErrors.CodeForbidden:
		status = 403
	case appErrors.CodeUnauthenticated:
		status = 401

	case appErrors.CodeConflict, appErrors.CodeIdempotencyConflict, appErrors.CodeStaleResource:
		status = 409
	case appErrors.CodeExternalDependency:
		status = 503
	case appErrors.CodeNotImplemented:
		status = 501
	}
	message := typed.Message
	if message == "" {
		message = string(typed.Code)
	}
	fields := map[string]string(nil)
	if typed.Field != "" {
		fields = map[string]string{"field": typed.Field}
	}
	return &dashboardHTTPError{ErrorEnvelope: contract.ErrorEnvelope{Error: contract.ErrorBody{Code: string(typed.Code), Message: message, Fields: fields, Retryable: typed.Retryable}}, status: status}
}

func optionalString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
func optionalCustomerID(v contract.UUID) *commands.CustomerID {
	if v == "" {
		return nil
	}
	id := commands.CustomerID(v)
	return &id
}
func conversationProjection(v commands.ConversationView) contract.Conversation {
	var assignment map[string]string
	if v.AssignmentReference != nil && *v.AssignmentReference != "" {
		assignment = map[string]string{"principal_id": *v.AssignmentReference}
		if v.AssigneeDisplayName != nil {
			assignment["display_name"] = *v.AssigneeDisplayName
		}
	}
	return contract.Conversation{
		ID:                     contract.UUID(v.ID),
		BusinessID:             contract.UUID(v.BusinessID),
		Customer:               contract.CustomerSummary{ID: contract.UUID(v.CustomerID), DisplayName: v.CustomerDisplayName},
		State:                  v.State,
		Ownership:              v.Ownership,
		AIMode:                 v.AIMode,
		Priority:               v.Priority,
		Assignment:             assignment,
		LastMessageContentType: v.LastMessageContentType, Channel: v.Channel, LastMessageText: v.LastMessageText, LastMessageDirection: v.LastMessageDirection, LastMessageOrigin: v.LastMessageOrigin, LastMessageAuthorName: v.LastMessageAuthorName, UnreadCount: v.UnreadCount, CanReply: v.CanReply, CanClaim: v.CanClaim, CanAssign: v.CanAssign, CanAddNote: v.CanAddNote,
		Labels:          v.Labels,
		LastActivityAt:  v.LastActivityAt,
		ResourceVersion: string(v.ResourceVersion),
	}
}
func customerProjection(v commands.CustomerView) contract.Customer {
	return contract.Customer{ID: contract.UUID(v.ID), BusinessID: contract.UUID(v.BusinessID), DisplayName: optionalString(v.DisplayName), Status: v.Status, ResourceVersion: string(v.ResourceVersion)}
}
func singleConversation(v commands.ConversationView) *contract.Single[contract.Conversation] {
	out := &contract.Single[contract.Conversation]{}
	out.Body.Data = conversationProjection(v)
	return out
}
func singleMessage(v commands.MessageView) *contract.Single[contract.Message] {
	out := &contract.Single[contract.Message]{}
	out.Body.Data = contract.Message{ID: contract.UUID(v.ID), ConversationID: contract.UUID(v.ConversationID), Direction: v.Direction, Origin: v.Origin, Status: v.Status, Text: v.Text, CreatedAt: v.CreatedAt, OccurredAt: v.OccurredAt, Private: v.Private, ContentType: v.ContentType, AuthorPrincipalID: v.AuthorPrincipalID, AuthorDisplayName: v.AuthorDisplayName, RelatedMessageID: v.RelatedMessageID, RelatedMessageText: v.RelatedMessageText}
	for _, attachment := range v.Attachments {
		var attachmentID *contract.UUID
		if attachment.AttachmentID != "" {
			id := contract.UUID(attachment.AttachmentID)
			attachmentID = &id
		}
		out.Body.Data.Attachments = append(out.Body.Data.Attachments, contract.MessageAttachment{
			AttachmentID: attachmentID, Type: attachment.Type, MediaID: contract.UUID(attachment.MediaID),
			Caption: attachment.Caption, Status: attachment.Status,
			MimeType: attachment.MimeType, SizeBytes: attachment.SizeBytes, PreviewPath: attachment.PreviewPath,
		})
	}
	return out
}

// Dispatch is the single runtime callback used by all registered Huma operations.
// The operation ID selects a typed façade method; operations without an
// Application dependency yet still fail through the Application error boundary,
// never through a contract-local generic handler.
func (s *Server) Dispatch(ctx context.Context, operationID string, input any) (any, error) {
	ctx = context.WithValue(ctx, operationIDContextKey{}, operationID)
	if result, handled := s.dispatchDashboardFollowUps(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	if result, handled := s.dispatchCatalogMedia(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	if result, handled := s.dispatchConversationMediaUpload(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	// Platform operations (operationID starts with "platform") are dispatched
	// FIRST so they bypass merchant requireScope (which would 403 a platform
	// super admin because they have no business_memberships row).
	if result, handled := s.dispatchPlatformCommand(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	if result, handled := s.dispatchInboxQuery(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	if result, handled := s.dispatchQuery(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	if result, handled := s.dispatchCommand(ctx, operationID, input); handled {
		return dispatchResult(result)
	}
	switch operationID {
	case "listConversations":
		return s.ListConversations(ctx, input.(*contract.ConversationListInput))
	case "getConversation":
		return s.GetConversation(ctx, input.(*contract.ConversationInput))
	case "createOutboundMessage":
		return s.CreateOutboundMessage(ctx, input.(*contract.ConversationMessageInput))
	case "listCustomers":
		return s.ListCustomers(ctx, input.(*contract.CustomerListInput))
	case "merchantAIAssist":
		in := input.(*contract.MerchantAssistInput)
		actor, err := s.requireScope(ctx, in.BusinessID)
		if err != nil {
			return nil, mapApplicationError(err)
		}
		if s.merchantAssist == nil {
			return nil, mapApplicationError(appErrors.NotImplemented())
		}
		result, err := s.merchantAssist.Assist(ctx, merchantassist.AssistRequest{
			Actor: actor, Business: string(actor.BusinessID),
			Question: in.Body.Question, Task: contracts.AssistTask(in.Body.Task),
			ProjectionID: in.Body.ProjectionID, RecordID: in.Body.RecordID, Search: in.Body.Search,
		})
		if err != nil {
			return nil, mapApplicationError(merchantAssistPublicError(err))
		}
		out := &contract.Single[contract.MerchantAssistResponse]{}
		out.Body.Data = contract.MerchantAssistResponse{
			Answer: result.Answer, ProjectionID: result.ProjectionID, Evidence: result.Evidence, ReviewRequired: true,
		}
		return out, nil
	case "merchantAIExecute":
		in := input.(*contract.MerchantAIExecuteInput)
		actor, err := s.requireScope(ctx, in.BusinessID)
		if err != nil {
			return nil, mapApplicationError(err)
		}
		if s.merchantCatalogAIV2.Handler == nil {
			return nil, mapApplicationError(appErrors.NotImplemented())
		}
		return s.merchantCatalogAIV2.Handler.HandleExecute(ctx, in, actor)
	case "merchantAIChat":
		in := input.(*contract.MerchantCatalogAIV2Input)
		actor, err := s.requireScope(ctx, in.BusinessID)
		if err != nil {
			return nil, mapApplicationError(err)
		}
		if s.merchantCatalogAIV2.Handler == nil {
			return nil, mapApplicationError(appErrors.New(appErrors.CodeNotImplemented, "merchant catalog AI v2 handler is not wired"))
		}
		return s.merchantCatalogAIV2.Handler.HandleTurn(ctx, in, actor)
	default:
		return nil, mapApplicationError(appErrors.New(appErrors.CodeNotImplemented, "application handler is not wired: "+operationID))
	}
}

func dispatchResult(value any) (any, error) {
	if err, ok := value.(error); ok {
		return nil, err
	}
	return value, nil
}

var _ contract.DashboardOperationHandler = (*Server)(nil)

func (s *Server) dispatchQuery(ctx context.Context, operationID string, input any) (any, bool) {
	if result, handled := s.dispatchSalesWorkflow(ctx, operationID, input); handled {
		return result, true
	}
	if result, handled := s.dispatchSystemQuery(ctx, operationID, input); handled {
		return result, true
	}
	if result, handled := s.dispatchAdditionalQuery(ctx, operationID, input); handled {
		return result, true
	}
	switch operationID {
	case "getBusiness":
		in := input.(*contract.BusinessPath)
		if s.deps.GetBusiness == nil {
			return mapApplicationError(appErrors.NotImplemented()), true
		}
		actor, err := s.requireScope(ctx, in.BusinessID)
		if err != nil {
			return mapApplicationError(err), true
		}
		view, err := s.deps.GetBusiness.Handle(ctx, queries.GetBusinessQuery{Meta: queryMeta(actor, "", "")})
		if err != nil {
			return mapApplicationError(err), true
		}
		out := &contract.Single[contract.Business]{}
		out.Body.Data = businessProjection(view)
		return out, true
	default:
		return nil, false
	}
}

func businessProjection(v commands.BusinessView) contract.Business {
	return contract.Business{
		ID:              contract.UUID(v.ID),
		Name:            v.Name,
		Slug:            v.Slug,
		Status:          v.Status,
		VerticalType:    v.VerticalType,
		Timezone:        v.Timezone,
		DefaultCurrency: v.DefaultCurrency,
		Locale:          v.Locale,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
		ResourceVersion: string(v.ResourceVersion),
	}
}
