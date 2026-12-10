package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	appErrors "github.com/Ammar777782439/mujeeb24-backend-go/internal/application/errors"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
	"github.com/google/uuid"
)

const (
	provisioningProviderSocialAPI = "socialapi"
	OAuthSessionTTL               = 15 * time.Minute
)

type ChannelProvisioningService struct {
	Sessions       ports.ChannelProvisioningStore
	Social         ports.SocialChannelProvisioner
	SocialBrands   ports.ProviderBrandProvisioner
	ProviderBrands ports.ProviderBrandStore
	Businesses     ports.BusinessRepository
	Connections    ports.ChannelProvisioningConnectionStore
	Capabilities   ports.ChannelCapabilityInitializer
	RedirectURI    string
	SecretRef      func(sessionID string) string
}

func (s ChannelProvisioningService) Start(ctx context.Context, businessID, provider, channel, displayName, idempotencyKey string) (ports.ChannelProvisioningSession, error) {
	if s.Sessions == nil || s.Social == nil || s.SocialBrands == nil || s.ProviderBrands == nil || s.Businesses == nil {
		return ports.ChannelProvisioningSession{}, errors.New("channel provisioning dependencies are not configured")
	}
	businessID = strings.TrimSpace(businessID)
	provider = strings.ToLower(strings.TrimSpace(provider))
	channel = strings.ToLower(strings.TrimSpace(channel))
	displayName = strings.TrimSpace(displayName)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if businessID == "" || idempotencyKey == "" || displayName == "" {
		return ports.ChannelProvisioningSession{}, errors.New("business, idempotency key, and display name are required")
	}
	if provider != provisioningProviderSocialAPI {
		return ports.ChannelProvisioningSession{}, fmt.Errorf("unsupported provisioning provider: %s", provider)
	}
	if !validProvisioningChannel(channel) {
		return ports.ChannelProvisioningSession{}, fmt.Errorf("unsupported provisioning channel: %s", channel)
	}
	business, err := s.Businesses.GetByID(ctx, businessID)
	if err != nil {
		return ports.ChannelProvisioningSession{}, err
	}
	sessionID := uuid.NewString()
	session, err := s.Sessions.CreateOrGet(ctx, ports.ChannelProvisioningSession{ID: sessionID, BusinessID: businessID, IdempotencyKey: idempotencyKey, ProviderRef: provider, Channel: channel, DisplayName: displayName, Status: ports.ProvisioningPendingAuthorization})
	if err != nil {
		return ports.ChannelProvisioningSession{}, err
	}
	if session.ID != sessionID {
		return session, nil
	}
	providerBrand, err := s.ensureProviderBrand(ctx, businessID, provider, business.Name, business.Slug)
	if err != nil {
		log.Printf("ERROR ensure provider brand failed for business %s: %v", businessID, err)
		if _, markErr := s.Sessions.MarkProvisioning(ctx, businessID, sessionID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningFailed, FailureCode: stringPtr("provider_brand_provisioning_failed")}); markErr != nil {
			log.Printf("[ChannelProvisioning] FAILURE_MARK_FAILED business=%s session=%s err=%v — SESSION STUCK, manual reconciliation needed",
				businessID, sessionID, markErr)
		}
		var storageFailure interface{ ErrorKind() string }
		if errors.As(err, &storageFailure) {
			return ports.ChannelProvisioningSession{}, fmt.Errorf("channel provider brand storage failed: %w", err)
		}
		return ports.ChannelProvisioningSession{}, appErrors.New(appErrors.CodeExternalDependency, "channel provider brand provisioning failed")
	}
	authorization, err := s.Social.BeginAuthorization(ctx, ports.SocialAuthorizationRequest{ProviderRef: provider, Channel: channel, RedirectURI: s.RedirectURI, State: sessionID, BrandID: providerBrand.ProviderBrandRef})
	if err != nil {
		log.Printf("ERROR BeginAuthorization failed for channel %q: %v", channel, err)
		// Per audit B-MED-4: if MarkProvisioning fails here, the session
		// stays in ProvisioningPendingAuthorization forever — a stuck
		// session that blocks idempotent retries. Log the failure-marking
		// error so operators can manually reconcile.
		if _, markErr := s.Sessions.MarkProvisioning(ctx, businessID, sessionID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningFailed, FailureCode: stringPtr("social_authorization_failed")}); markErr != nil {
			log.Printf("[ChannelProvisioning] FAILURE_MARK_FAILED business=%s session=%s err=%v — SESSION STUCK, manual reconciliation needed",
				businessID, sessionID, markErr)
		}
		return ports.ChannelProvisioningSession{}, appErrors.New(appErrors.CodeExternalDependency, "channel provider authorization failed")
	}
	return s.Sessions.MarkProvisioning(ctx, businessID, sessionID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningPendingAuthorization, OAuthState: stringPtr(sessionID), AuthorizationURL: stringPtr(authorization.AuthorizationURL)})
}

func (s ChannelProvisioningService) ensureProviderBrand(ctx context.Context, businessID, providerRef, businessName, businessSlug string) (ports.ProviderBrandRecord, error) {
	if strings.TrimSpace(businessSlug) == "" {
		return ports.ProviderBrandRecord{}, errors.New("business slug is required for provider brand identity")
	}
	brandName := "Mujeeb24 — " + strings.TrimSpace(businessSlug)

	existing, found, err := s.ProviderBrands.Get(ctx, businessID, providerRef)
	if err != nil {
		return ports.ProviderBrandRecord{}, err
	}
	// Verify even a cached mapping against SocialAPI before invoking OAuth.
	// An orphaned local brand ID must never be sent to /v1/accounts/connect.
	remoteBrands, err := s.SocialBrands.ListBrands(ctx)
	if err != nil {
		return ports.ProviderBrandRecord{}, err
	}
	if found {
		if existing.LifecycleState == "deleting" {
			return ports.ProviderBrandRecord{}, errors.New("provider brand is being deleted; retry authorization after cleanup completes")
		}
		for _, remote := range remoteBrands {
			if strings.TrimSpace(remote.ProviderBrandRef) == strings.TrimSpace(existing.ProviderBrandRef) {
				return existing, nil
			}
		}
		// The saved local brand was deleted or is not visible remotely.
		// Auto-reconcile by provisioning a fresh brand instead of failing closed.
		log.Printf("[ChannelProvisioning] saved provider brand %s for business %s is missing remotely at SocialAPI; auto-reconciling", existing.ProviderBrandRef, businessID)
	}
	var matches []ports.ProviderBrandRecord
	for _, remote := range remoteBrands {
		if strings.TrimSpace(remote.DisplayName) != brandName || strings.TrimSpace(remote.ProviderBrandRef) == "" {
			continue
		}
		remote.DisplayName = strings.TrimSpace(remote.DisplayName)
		matches = append(matches, remote)
	}
	if len(matches) > 1 {
		return ports.ProviderBrandRecord{}, fmt.Errorf("multiple provider brands match deterministic business identity %q", brandName)
	}
	if len(matches) == 1 {
		return s.persistProviderBrand(ctx, businessID, providerRef, businessName, matches[0], false)
	}

	created, err := s.SocialBrands.CreateBrand(ctx, brandName)
	if err != nil {
		return ports.ProviderBrandRecord{}, err
	}
	if strings.TrimSpace(created.ProviderBrandRef) == "" {
		return ports.ProviderBrandRecord{}, errors.New("provider brand creation returned an empty brand id")
	}
	created.DisplayName = brandName
	persisted, err := s.persistProviderBrand(ctx, businessID, providerRef, businessName, created, true)
	if err != nil {
		return ports.ProviderBrandRecord{}, err
	}
	return persisted, nil
}

func (s ChannelProvisioningService) persistProviderBrand(ctx context.Context, businessID, providerRef, displayName string, remote ports.ProviderBrandRecord, newlyCreated bool) (ports.ProviderBrandRecord, error) {
	remote.ProviderRef = providerRef
	remote.ProviderBrandRef = strings.TrimSpace(remote.ProviderBrandRef)
	if remote.ProviderBrandRef == "" {
		return ports.ProviderBrandRecord{}, errors.New("provider brand id is required")
	}
	remote.BusinessID = businessID
	remote.DisplayName = strings.TrimSpace(displayName)
	if remote.DisplayName == "" {
		return ports.ProviderBrandRecord{}, errors.New("business display name is required")
	}
	persisted, err := s.ProviderBrands.Upsert(ctx, remote)
	if err != nil {
		if newlyCreated {
			if cleanupErr := s.SocialBrands.DeleteBrand(ctx, remote.ProviderBrandRef); cleanupErr != nil {
				log.Printf("[ChannelProvisioning] provider brand cleanup failed business=%s brand=%s err=%v", businessID, remote.ProviderBrandRef, cleanupErr)
			}
		}
		return ports.ProviderBrandRecord{}, err
	}
	return persisted, nil
}

func (s ChannelProvisioningService) CompleteOAuthCallback(ctx context.Context, callback ports.SocialAuthorizationCallback) (ports.ChannelProvisioningSession, error) {
	if s.Sessions == nil {
		return ports.ChannelProvisioningSession{}, errors.New("channel provisioning session store is not configured")
	}
	callback.State = strings.TrimSpace(callback.State)
	if callback.State == "" {
		return ports.ChannelProvisioningSession{}, errors.New("oauth callback state is required")
	}
	log.Printf("DEBUG CompleteOAuthCallback received state: %q", callback.State)
	session, err := s.Sessions.GetByOAuthState(ctx, callback.State)
	if err != nil {
		return ports.ChannelProvisioningSession{}, err
	}
	return s.Complete(ctx, session.BusinessID, session.ID, callback)
}

func (s ChannelProvisioningService) Complete(ctx context.Context, businessID, sessionID string, callback ports.SocialAuthorizationCallback) (ports.ChannelProvisioningSession, error) {
	if s.Sessions == nil || s.Social == nil || s.Connections == nil {
		return ports.ChannelProvisioningSession{}, errors.New("channel provisioning dependencies are not configured")
	}
	businessID = strings.TrimSpace(businessID)
	sessionID = strings.TrimSpace(sessionID)
	callback.State = strings.TrimSpace(callback.State)
	callback.Status = strings.ToLower(strings.TrimSpace(callback.Status))
	callback.Platform = strings.ToLower(strings.TrimSpace(callback.Platform))
	session, err := s.Sessions.GetByID(ctx, businessID, sessionID)
	if err != nil {
		return ports.ChannelProvisioningSession{}, err
	}
	if session.Status != ports.ProvisioningPendingAuthorization && session.Status != ports.ProvisioningReconnectRequired {
		return session, fmt.Errorf("channel provisioning session is not awaiting authorization: %s", session.Status)
	}
	if !session.CreatedAt.IsZero() && time.Since(session.CreatedAt) > OAuthSessionTTL {
		return s.fail(ctx, session, ports.FailureCodeExpired, errors.New("channel provisioning oauth session expired"))
	}
	if callback.State == "" || callback.State != session.OAuthState {
		return session, errors.New("channel provisioning oauth state mismatch")
	}
	if callback.Status == "error" {
		return s.fail(ctx, session, "social_authorization_denied", errors.New("social authorization was not completed"))
	}
	if callback.Platform != "" && callback.Platform != session.Channel && !(session.Channel == "facebook" && callback.Platform == "facebook") {
		return session, errors.New("channel provisioning oauth platform mismatch")
	}
	if _, err := s.Sessions.MarkProvisioning(ctx, businessID, sessionID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningInProgress}); err != nil {
		return ports.ChannelProvisioningSession{}, err
	}
	authorization, err := s.Social.ResolveAuthorization(ctx, callback)
	if err != nil {
		log.Printf("ERROR ResolveAuthorization failed for session %s: %v", session.ID, err)
		updated, updateErr := s.Sessions.MarkProvisioning(ctx, session.BusinessID, session.ID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningFailed, FailureCode: stringPtr("social_authorization_resolution_failed")})
		if updateErr == nil {
			session = updated
		}
		return session, appErrors.New(appErrors.CodeExternalDependency, "channel provider authorization failed")
	}
	if strings.TrimSpace(authorization.ProviderAccountRef) == "" || strings.TrimSpace(authorization.ProviderConnectionRef) == "" {
		return s.fail(ctx, session, "social_authorization_missing_reference", errors.New("social authorization did not return provider references"))
	}
	secretReference := "channel-provisioning/" + session.ID
	if s.SecretRef != nil {
		secretReference = s.SecretRef(session.ID)
	}
	// OAuth providers can return the same connection reference when a user
	// repeats an authorization flow or returns to an older callback URL. The
	// database deliberately makes that reference globally unique. Resolve it
	// first so a repeat callback becomes an idempotent completion rather than a
	// PostgreSQL unique-constraint error exposed to the user.
	if existing, lookupErr := s.Connections.GetByProviderReferences(ctx, session.ProviderRef, "", authorization.ProviderConnectionRef); lookupErr == nil {
		return s.completeWithExistingConnection(ctx, session, authorization, existing)
	}

	connection, err := s.Connections.CreatePending(ctx, businessID, session.ProviderRef, session.Channel, authorization.ProviderConnectionRef, secretReference)
	if err != nil {
		// A concurrent callback can create the record between the lookup above
		// and this INSERT. Resolve once; this is reconciliation of a known
		// unique key outcome, not a blind retry.
		if existing, lookupErr := s.Connections.GetByProviderReferences(ctx, session.ProviderRef, "", authorization.ProviderConnectionRef); lookupErr == nil {
			return s.completeWithExistingConnection(ctx, session, authorization, existing)
		}
		return s.fail(ctx, session, "channel_connection_create_failed", err)
	}
	if _, err := s.Connections.Activate(ctx, businessID, connection.ID, authorization.ProviderAccountRef, authorization.ProviderConnectionRef); err != nil {
		return s.failWithConnection(ctx, session, connection, "channel_connection_activation_failed", err)
	}
	return s.markConnected(ctx, session, authorization, connection.ID)
}

func (s ChannelProvisioningService) completeWithExistingConnection(ctx context.Context, session ports.ChannelProvisioningSession, authorization ports.SocialAuthorization, connection ports.ChannelConnectionRecord) (ports.ChannelProvisioningSession, error) {
	if connection.BusinessID != session.BusinessID {
		return s.fail(ctx, session, "channel_connection_already_linked", errors.New("provider channel is already linked to another business"))
	}
	if connection.ProviderReference != session.ProviderRef || connection.Channel != session.Channel {
		return s.fail(ctx, session, "channel_connection_conflict", errors.New("provider connection does not match the requested channel"))
	}
	if connection.Status != "active" {
		if _, err := s.Connections.Activate(ctx, session.BusinessID, connection.ID, authorization.ProviderAccountRef, authorization.ProviderConnectionRef); err != nil {
			return s.failWithConnection(ctx, session, connection, "channel_connection_activation_failed", err)
		}
	}
	return s.markConnected(ctx, session, authorization, connection.ID)
}

func (s ChannelProvisioningService) markConnected(ctx context.Context, session ports.ChannelProvisioningSession, authorization ports.SocialAuthorization, connectionID string) (ports.ChannelProvisioningSession, error) {
	// Initialize the provider-declared outbound media capability only after
	// the connection is active. The repository validates tenant, provider,
	// channel and active state; the outbox worker later upgrades the evidence
	// to an actual provider-accepted media send.
	if s.Capabilities != nil {
		if err := s.Capabilities.InitializeForConnectedChannel(ctx, session.BusinessID, connectionID, session.ProviderRef, session.Channel, time.Now().UTC()); err != nil {
			log.Printf("[ChannelCapability] stage=connection_initialization_failed business=%s connection=%s provider=%s channel=%s err=%v",
				session.BusinessID, connectionID, session.ProviderRef, session.Channel, err)
		}
	}
	return s.Sessions.MarkProvisioning(ctx, session.BusinessID, session.ID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningConnected, ProviderAccountRef: stringPtr(authorization.ProviderAccountRef), ProviderConnectionRef: stringPtr(authorization.ProviderConnectionRef), ChannelConnectionID: stringPtr(connectionID)})
}

func (s ChannelProvisioningService) fail(ctx context.Context, session ports.ChannelProvisioningSession, code string, cause error) (ports.ChannelProvisioningSession, error) {
	updated, updateErr := s.Sessions.MarkProvisioning(ctx, session.BusinessID, session.ID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningFailed, FailureCode: stringPtr(code)})
	if updateErr == nil {
		session = updated
	}
	return session, fmt.Errorf("%s: %w", code, cause)
}

func (s ChannelProvisioningService) failWithConnection(ctx context.Context, session ports.ChannelProvisioningSession, connection ports.ChannelConnectionRecord, code string, cause error) (ports.ChannelProvisioningSession, error) {
	// OAuth has completed at this point. Leaving the newly created local
	// connection as pending would make the merchant UI say "verifying" forever
	// even though the real failure is local activation (most often channel
	// entitlement). Record an actionable lifecycle state in a separate DB call;
	// activation itself has already rolled back, and no network call happens
	// here. A conditional update prevents a racing successful activation from
	// ever being downgraded.
	if _, markErr := s.Connections.MarkActivationFailed(ctx, session.BusinessID, connection.ID, connection.ResourceVersion, code); markErr != nil {
		log.Printf("[ChannelProvisioning] activation failure state mark failed business=%s connection=%s err=%v", session.BusinessID, connection.ID, markErr)
	}
	updated, updateErr := s.Sessions.MarkProvisioning(ctx, session.BusinessID, session.ID, ports.ChannelProvisioningPatch{Status: ports.ProvisioningFailed, ChannelConnectionID: stringPtr(connection.ID), FailureCode: stringPtr(code)})
	if updateErr == nil {
		session = updated
	}
	return session, fmt.Errorf("%s: %w", code, cause)
}

func validProvisioningChannel(channel string) bool {
	return channel == "facebook" || channel == "instagram" || channel == "whatsapp"
}
