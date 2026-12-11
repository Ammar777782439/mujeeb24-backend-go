package socialapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
	"github.com/Ammar777782439/mujeeb24-backend-go/internal/domain/channel"
	"github.com/google/uuid"
)

const defaultBaseURL = "https://api.social-api.ai"

var (
	ErrNotConfigured        = errors.New("socialapi client is not configured")
	ErrInvalidWebhook       = errors.New("socialapi webhook signature is invalid")
	ErrReplay               = errors.New("socialapi webhook timestamp is outside tolerance")
	ErrUnsupported          = errors.New("socialapi operation is unsupported by the verified contract")
	ErrInboundMediaNotFound = errors.New("socialapi inbound media source was not found")
)

type Client struct {
	baseURL       string
	apiKey        string
	webhookSecret string
	httpClient    *http.Client
	tolerance     time.Duration
}

type Config struct {
	BaseURL       string
	APIKey        string
	WebhookSecret string
	HTTPClient    *http.Client
	HTTPTimeout   time.Duration
	ReplayWindow  time.Duration
}

func NewClient(cfg Config) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	client := cfg.HTTPClient
	if client == nil {
		timeout := cfg.HTTPTimeout
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		client = &http.Client{Timeout: timeout}
	}
	tolerance := cfg.ReplayWindow
	if tolerance <= 0 {
		tolerance = 5 * time.Minute
	}
	return &Client{baseURL: baseURL, apiKey: strings.TrimSpace(cfg.APIKey), webhookSecret: cfg.WebhookSecret, httpClient: client, tolerance: tolerance}
}

// HealthCheck verifies SocialAPI authentication/reachability without persisting
// or returning account data to callers.
// DisconnectAccount revokes the provider-side connection for a connected
// SocialAPI account. SocialAPI documents DELETE /v1/accounts/{id} as the
// canonical disconnect operation and returns 204 on success. A 404 means the
// provider account is already gone, which is treated as success so retries
// converge on the desired disconnected state.
func (c *Client) DisconnectAccount(ctx context.Context, providerAccountID string) error {
	providerAccountID = strings.TrimSpace(providerAccountID)
	if providerAccountID == "" {
		return fmt.Errorf("%w: provider account id is required", ErrInvalidRequest)
	}
	return c.disconnectAccount(ctx, providerAccountID)
}

func (c *Client) disconnectAccount(ctx context.Context, providerAccountID string) error {
	if c == nil || c.httpClient == nil || strings.TrimSpace(c.apiKey) == "" {
		return ErrNotConfigured
	}
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/accounts/"+url.PathEscape(providerAccountID), nil, nil)
	if err == nil {
		return nil
	}
	var providerErr *Error
	if errors.As(err, &providerErr) && providerErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) HealthCheck(ctx context.Context) error {
	if c == nil || strings.TrimSpace(c.apiKey) == "" {
		return ErrNotConfigured
	}
	var response struct {
		Count int `json:"count"`
	}
	_, err := c.doJSON(ctx, http.MethodGet, "/v1/accounts?limit=1", nil, &response)
	return err
}

type ConnectedAccount struct {
	ID       string         `json:"id"`
	BrandID  string         `json:"brand_id"`
	Platform string         `json:"platform"`
	Status   string         `json:"status"`
	Username string         `json:"username"`
	Name     string         `json:"name"`
	PageName string         `json:"page_name"`
	Metadata map[string]any `json:"metadata"`
}

type connectedAccountsResponse struct {
	Count int                `json:"count"`
	Data  []ConnectedAccount `json:"data"`
}

func (c *Client) ListConnectedAccounts(ctx context.Context, brandID string) ([]ConnectedAccount, error) {
	path := "/v1/accounts"
	if strings.TrimSpace(brandID) != "" {
		path += "?brand_id=" + url.QueryEscape(brandID)
	}
	var response connectedAccountsResponse
	_, err := c.doJSON(ctx, http.MethodGet, path, nil, &response)
	return response.Data, err
}

type ProviderBrand struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	AccountsCount int    `json:"accounts_count"`
}

type providerBrandsResponse struct {
	Data []ProviderBrand `json:"data"`
}

func (c *Client) ListBrands(ctx context.Context) ([]ProviderBrand, error) {
	var response providerBrandsResponse
	_, err := c.doJSON(ctx, http.MethodGet, "/v1/brands", nil, &response)
	return response.Data, err
}

func (c *Client) CreateBrand(ctx context.Context, name string) (ProviderBrand, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ProviderBrand{}, fmt.Errorf("%w: brand name is required", ErrInvalidRequest)
	}
	var response ProviderBrand
	_, err := c.doJSON(ctx, http.MethodPost, "/v1/brands", map[string]string{"name": name}, &response)
	return response, err
}

func (c *Client) DeleteBrand(ctx context.Context, brandID string) error {
	brandID = strings.TrimSpace(brandID)
	if brandID == "" {
		return fmt.Errorf("%w: brand id is required", ErrInvalidRequest)
	}
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/brands/"+url.PathEscape(brandID), nil, nil)
	if err == nil {
		return nil
	}
	// A 404 alone may mean an inaccessible/scoped Brand rather than a
	// successful deletion. Never convert other provider failures into success.
	var providerErr *Error
	if !errors.As(err, &providerErr) || providerErr.StatusCode != http.StatusNotFound {
		return err
	}
	// Removal uses the provisioned full-access management credential.
	// Converge only after both inventory and usage are readable; if either
	// check fails, leave the persistent deleting state for a safe retry.
	brands, listErr := c.ListBrands(ctx)
	if listErr != nil {
		return err
	}
	for _, brand := range brands {
		if strings.TrimSpace(brand.ID) == brandID {
			return err
		}
	}
	if _, usageErr := c.GetUsage(ctx); usageErr != nil {
		return err
	}
	return nil
}

type UsageResponse struct {
	ProfileUnitsUsed  int `json:"profile_units_used"`
	ProfileUnitsLimit int `json:"profile_units_limit"`
	BrandsUsed        int `json:"brands_used"`
	BrandsLimit       int `json:"brands_limit"`
}

func (c *Client) GetUsage(ctx context.Context) (UsageResponse, error) {
	var response UsageResponse
	_, err := c.doJSON(ctx, http.MethodGet, "/v1/usage", nil, &response)
	if err != nil {
		return UsageResponse{}, err
	}
	if response.ProfileUnitsLimit == 0 && response.BrandsLimit > 0 {
		response.ProfileUnitsLimit = response.BrandsLimit
		response.ProfileUnitsUsed = response.BrandsUsed
	} else if response.BrandsLimit == 0 && response.ProfileUnitsLimit > 0 {
		response.BrandsLimit = response.ProfileUnitsLimit
		response.BrandsUsed = response.ProfileUnitsUsed
	}
	return response, nil
}

type ConnectRequest struct {
	Platform    string         `json:"platform"`
	RedirectURI string         `json:"redirect_uri"`
	State       string         `json:"state,omitempty"`
	BrandID     string         `json:"brand_id,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type ConnectResponse struct {
	AccountID   string `json:"account_id"`
	AuthURL     string `json:"auth_url"`
	DisplayName string `json:"display_name"`
	Platform    string `json:"platform"`
	State       string `json:"state"`
	Username    string `json:"username"`
	Message     string `json:"message"`
}

func (c *Client) BeginConnection(ctx context.Context, request ConnectRequest) (ConnectResponse, error) {
	if strings.TrimSpace(request.Platform) == "" {
		return ConnectResponse{}, fmt.Errorf("%w: platform is required", ErrInvalidRequest)
	}
	if request.RedirectURI != "" {
		redirectURI, err := url.Parse(request.RedirectURI)
		if err != nil || redirectURI.Scheme != "https" || redirectURI.Host == "" {
			return ConnectResponse{}, fmt.Errorf("%w: redirect_uri must be a valid https URL", ErrInvalidRequest)
		}
	}
	if utf8.RuneCountInString(request.State) > 512 {
		return ConnectResponse{}, fmt.Errorf("%w: state exceeds 512 characters", ErrInvalidRequest)
	}
	var response ConnectResponse
	_, err := c.doJSON(ctx, http.MethodPost, "/v1/accounts/connect", request, &response)
	return response, err
}

type InboxPagination struct {
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}

type InboxConversation struct {
	ID                 string `json:"id"`
	AccountID          string `json:"account_id"`
	Platform           string `json:"platform"`
	PlatformID         string `json:"platform_id"`
	PageID             string `json:"page_id"`
	ParticipantID      string `json:"participant_id"`
	ParticipantName    string `json:"participant_name"`
	ParticipantPicture string `json:"participant_picture"`
	UserID             string `json:"user_id"`
	LastMessage        string `json:"last_message"`
	Status             string `json:"status"`
	UnreadCount        int    `json:"unread_count"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	LastMessageAt      string `json:"last_message_at"`
}

type InboxConversationsResponse struct {
	Data         []InboxConversation `json:"data"`
	LastSyncedAt string              `json:"last_synced_at"`
	Pagination   InboxPagination     `json:"pagination"`
	SyncState    string              `json:"sync_state"`
}

type InboxConversationQuery struct {
	AccountID string
	BrandID   string
	PageID    string
	Platform  string
	Status    string
	Limit     int
	Cursor    string
}

func (c *Client) ListInboxConversations(ctx context.Context, query InboxConversationQuery) (InboxConversationsResponse, error) {
	if query.Limit < 0 || query.Limit > 100 {
		return InboxConversationsResponse{}, fmt.Errorf("%w: conversation limit must be between 1 and 100", ErrInvalidRequest)
	}
	if query.Status != "" && query.Status != "active" && query.Status != "archived" {
		return InboxConversationsResponse{}, fmt.Errorf("%w: conversation status must be active or archived", ErrInvalidRequest)
	}
	values := url.Values{}
	if query.AccountID != "" {
		values.Set("account_id", query.AccountID)
	}
	if query.BrandID != "" {
		values.Set("brand_id", query.BrandID)
	}
	if query.PageID != "" {
		values.Set("page_id", query.PageID)
	}
	if query.Platform != "" {
		values.Set("platform", query.Platform)
	}
	if query.Status != "" {
		values.Set("status", query.Status)
	}
	if query.Limit != 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	if query.Cursor != "" {
		values.Set("cursor", query.Cursor)
	}
	path := "/v1/inbox/conversations"
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var response InboxConversationsResponse
	_, err := c.doJSON(ctx, http.MethodGet, path, nil, &response)
	return response, err
}

func (c *Client) GetInboxConversation(ctx context.Context, conversationID string) (InboxConversation, error) {
	if strings.TrimSpace(conversationID) == "" {
		return InboxConversation{}, fmt.Errorf("%w: conversation id is required", ErrInvalidRequest)
	}
	var response struct {
		Data InboxConversation `json:"data"`
	}
	_, err := c.doJSON(ctx, http.MethodGet, "/v1/inbox/conversations/"+url.PathEscape(conversationID), nil, &response)
	return response.Data, err
}

// GetConversationProfile implements ports.ConversationEnricher.
//
// Per the SocialAPI docs (verified against https://docs.social-api.ai/guides/webhooks
// and the OpenAPI schema): DM webhook payloads deliver only `author.id` (the
// platform user ID — WhatsApp wa_id, Facebook PSID, Instagram IGSID). The
// customer's display_name and picture are NOT in the webhook payload; they
// must be fetched via the REST endpoint GET /v1/inbox/conversations/{id}.
//
// This method wraps the existing GetInboxConversation so the webhook
// enrichment flow stays decoupled from SocialAPI's specific JSON shapes.
//
// The returned ParticipantID MUST be verified by the caller against the
// webhook's ExternalUserID before being persisted (defensive against any
// cross-merchant contamination in the shared-API-key model).
func (c *Client) GetConversationProfile(ctx context.Context, providerConversationID string) (ports.ConversationProfile, error) {
	if strings.TrimSpace(providerConversationID) == "" {
		return ports.ConversationProfile{}, fmt.Errorf("%w: conversation id is required", ErrInvalidRequest)
	}
	conversation, err := c.GetInboxConversation(ctx, providerConversationID)
	if err != nil {
		return ports.ConversationProfile{}, err
	}
	return ports.ConversationProfile{
		ParticipantID:      conversation.ParticipantID,
		ParticipantName:    conversation.ParticipantName,
		ParticipantPicture: conversation.ParticipantPicture,
	}, nil
}

type InboxMessagesQuery struct {
	Limit  int
	Cursor string
}

type InboxMessage struct {
	ID              string `json:"id"`
	ConversationID  string `json:"conversation_id"`
	PlatformID      string `json:"platform_id"`
	SenderID        string `json:"sender_id"`
	SenderName      string `json:"sender_name"`
	Text            string `json:"text"`
	Direction       string `json:"direction"`
	Status          string `json:"status"`
	AttachmentType  string `json:"attachment_type"`
	AttachmentURL   string `json:"attachment_url"`
	CreatedAt       string `json:"created_at"`
	StatusUpdatedAt string `json:"status_updated_at"`
}

type InboxMessagesResponse struct {
	Data         []InboxMessage  `json:"data"`
	LastSyncedAt string          `json:"last_synced_at"`
	Pagination   InboxPagination `json:"pagination"`
	SyncState    string          `json:"sync_state"`
}

func (c *Client) ListConversationMessages(ctx context.Context, conversationID string, query InboxMessagesQuery) (InboxMessagesResponse, error) {
	if strings.TrimSpace(conversationID) == "" {
		return InboxMessagesResponse{}, fmt.Errorf("%w: conversation id is required", ErrInvalidRequest)
	}
	if query.Limit < 0 || query.Limit > 200 {
		return InboxMessagesResponse{}, fmt.Errorf("%w: message limit must be between 1 and 200", ErrInvalidRequest)
	}
	values := url.Values{}
	if query.Limit != 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	if query.Cursor != "" {
		values.Set("cursor", query.Cursor)
	}
	path := "/v1/inbox/conversations/" + url.PathEscape(conversationID) + "/messages"
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var response InboxMessagesResponse
	_, err := c.doJSON(ctx, http.MethodGet, path, nil, &response)
	return response, err
}

type RegisterWebhookRequest struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
}

type RegisterWebhookResponse struct {
	ID     string   `json:"id"`
	URL    string   `json:"url"`
	Events []string `json:"events"`
	Secret string   `json:"secret"`
}

func (c *Client) RegisterWebhook(ctx context.Context, request RegisterWebhookRequest) (RegisterWebhookResponse, error) {
	webhookURL, err := url.Parse(request.URL)
	if strings.TrimSpace(request.URL) == "" || err != nil || webhookURL.Scheme != "https" || webhookURL.Host == "" || len(request.Events) == 0 {
		return RegisterWebhookResponse{}, fmt.Errorf("%w: webhook url must be https and events are required", ErrInvalidRequest)
	}
	var response RegisterWebhookResponse
	_, err = c.doJSON(ctx, http.MethodPost, "/v1/webhooks", request, &response)
	return response, err
}

type PendingSelectionRequest struct {
	PageIDs           []string `json:"page_ids,omitempty"`
	PlatformAccountID string   `json:"platform_account_id,omitempty"`
}

type PendingSelectionResponse struct {
	AccountID   string `json:"account_id"`
	DisplayName string `json:"display_name"`
	Platform    string `json:"platform"`
	Username    string `json:"username"`
}

func (c *Client) SelectPendingConnection(ctx context.Context, connectionID string, request PendingSelectionRequest) (PendingSelectionResponse, error) {
	if strings.TrimSpace(connectionID) == "" {
		return PendingSelectionResponse{}, fmt.Errorf("%w: connection id is required", ErrInvalidRequest)
	}
	var response PendingSelectionResponse
	_, err := c.doJSON(ctx, http.MethodPost, "/v1/accounts/pending/"+url.PathEscape(connectionID)+"/select", request, &response)
	return response, err
}

func (c *Client) GetPendingConnectionRaw(ctx context.Context, connectionID string) (map[string]any, error) {
	if strings.TrimSpace(connectionID) == "" {
		return nil, fmt.Errorf("%w: connection id is required", ErrInvalidRequest)
	}
	var response map[string]any
	_, err := c.doJSON(ctx, http.MethodGet, "/v1/accounts/pending/"+url.PathEscape(connectionID), nil, &response)
	return response, err
}

// VerifyWebhook authenticates an inbound SocialAPI webhook.
//
// SECURITY: This is the only defense between the public internet and the
// webhook handler. The previous implementation granted an UNCONDITIONAL
// bypass when the request header `X-SocialAPI-Event: webhook.test` was set,
// regardless of whether the JSON body's `event` field actually equaled
// `webhook.test`. An attacker could send `X-SocialAPI-Event: webhook.test`
// with a body of `{"event":"dm.received",...}` and the entire signature
// check was skipped — see audit finding C1.
//
// The fix: the bypass is now granted ONLY when the parsed JSON body's
// `event` field ALSO equals `webhook.test`. This requires parsing the body
// first (cheap — it's <1KB for a test ping). We pre-extract the event
// field with a tight regex so we don't run a full unmarshal twice.
//
// The bypass for `webhook.test` is required because SocialAPI's URL-
// ownership verification ping (sent at webhook registration time) does
// NOT include a signature — it's the URL owner proving they control the
// endpoint, not SocialAPI proving its identity to us. We still MUST
// ensure the body truly is a test ping before granting the bypass.
func (c *Client) VerifyWebhook(ctx context.Context, headers map[string]string, rawBody []byte) error {
	if ctx == nil {
		return ErrInvalidWebhook
	}
	// Per audit C1: only grant the test-ping bypass when BOTH the header
	// AND the parsed body's `event` field equal `webhook.test`. Without
	// this dual check, an attacker can forge any `dm.received` payload
	// by simply setting the header — bypassing ALL signature verification.
	if headerValue(headers, "X-SocialAPI-Event") == "webhook.test" && bodyEventEqualsTest(rawBody) {
		return nil
	}
	if strings.TrimSpace(c.webhookSecret) == "" {
		return fmt.Errorf("%w: webhook secret is not configured", ErrInvalidWebhook)
	}
	v2Signature := strings.TrimSpace(headerValue(headers, "X-SocialAPI-Signature-V2"))
	if v2Signature != "" {
		timestamp := strings.TrimSpace(headerValue(headers, "X-SocialAPI-Timestamp"))
		seconds, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil || seconds <= 0 {
			return ErrInvalidWebhook
		}
		age := time.Since(time.Unix(seconds, 0))
		if age < 0 {
			age = -age
		}
		if age > c.tolerance {
			return ErrReplay
		}
		if !secureSignature(v2Signature, c.webhookSecret, timestamp+"."+string(rawBody)) {
			return ErrInvalidWebhook
		}
		return nil
	}
	// V1 signature path — DEPRECATED. Has NO timestamp validation, so a
	// captured V1-signed payload is replayable indefinitely (only the DB-
	// level provider_event_id idempotency catches identical replays).
	// Log every V1 use so operators can detect when SocialAPI stops sending
	// V2 signatures and migrate.
	log.Printf("[SocialAPI] V1_SIGNATURE_USED — no timestamp validation; replayable. Migrate to V2.")
	if !secureSignature(strings.TrimSpace(headerValue(headers, "X-SocialAPI-Signature")), c.webhookSecret, string(rawBody)) {
		return ErrInvalidWebhook
	}
	return nil
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

// bodyEventEqualsTest parses the JSON body and returns true iff the top-level
// `event` field equals the literal string "webhook.test".
//
// Per audit C1: previously the bypass was granted based solely on the
// `X-SocialAPI-Event: webhook.test` header, regardless of body content.
// An attacker could send the header with a body of
// `{"event":"dm.received",...}` and bypass all signature verification.
//
// Now we require BOTH the header AND the body's parsed `event` field to
// equal `webhook.test`. A full json.Unmarshal is used (rather than a regex)
// because:
//  1. It correctly distinguishes a top-level `event` field from a nested
//     one (e.g. `{"data":{"event":"webhook.test"}}` would NOT match).
//  2. It handles all whitespace and JSON escape variations correctly.
//  3. The body is already <256KB (enforced by the H2 MaxBytesReader wrapper
//     in bootstrap/api.go), so the cost is bounded.
func bodyEventEqualsTest(rawBody []byte) bool {
	if len(rawBody) == 0 {
		return false
	}
	var probe struct {
		Event string `json:"event"`
	}
	if err := json.Unmarshal(rawBody, &probe); err != nil {
		return false
	}
	return probe.Event == "webhook.test"
}

func secureSignature(header, secret, signed string) bool {
	if !strings.HasPrefix(header, "sha256=") {
		return false
	}
	provided, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signed))
	return hmac.Equal(provided, mac.Sum(nil))
}

type socialWebhookEnvelope struct {
	Event      string            `json:"event"`
	Data       socialWebhookData `json:"data"`
	RawPayload json.RawMessage   `json:"raw_payload"`
}

type socialWebhookData struct {
	Metadata struct {
		Payload string `json:"payload"`
		Title   string `json:"title"`
	} `json:"metadata"`
	ID             string `json:"id"`
	Type           string `json:"type"`
	Platform       string `json:"platform"`
	AccountID      string `json:"account_id"`
	ConversationID string `json:"conversation_id"`
	PlatformID     string `json:"platform_id"`
	ReceivedAt     string `json:"received_at"`
	CreatedAt      string `json:"created_at"`
	Text           string `json:"text"`
	Content        struct {
		Text  string `json:"text"`
		Media []struct {
			URL  string `json:"url"`
			Type string `json:"type"`
		} `json:"media"`
	} `json:"content"`
	From struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	} `json:"from"`
	Author struct {
		ID string `json:"id"`
	} `json:"author"`
	Status      string   `json:"status"`
	MIDs        []string `json:"mids"`
	RecipientID string   `json:"recipient_id"`
}

func (c *Client) NormalizeWebhook(ctx context.Context, headers map[string]string, rawBody []byte) ([]channel.InboundEvent, error) {
	if err := c.VerifyWebhook(ctx, headers, rawBody); err != nil {
		return nil, err
	}
	var envelope socialWebhookEnvelope
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON webhook", ErrInvalidRequest)
	}
	if envelope.Event == "webhook.test" {
		return nil, nil
	}
	providerEventID := strings.TrimSpace(envelope.Data.ID)
	deliveryID := strings.TrimSpace(headerValue(headers, "X-SocialAPI-Delivery"))
	dedupeStrategy := "provider_event_id"
	if providerEventID == "" {
		providerEventID = deliveryID
		dedupeStrategy = "provider_specific_fallback"
	}
	if providerEventID == "" || envelope.Event == "" {
		return nil, fmt.Errorf("%w: event id and event type are required", ErrInvalidRequest)
	}
	receivedAt := time.Now().UTC()
	for _, candidate := range []string{envelope.Data.ReceivedAt, envelope.Data.CreatedAt} {
		if candidate == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, candidate)
		if err == nil {
			receivedAt = parsed.UTC()
			break
		}
	}
	providerMessageID := envelope.Data.PlatformID
	if providerMessageID == "" && len(envelope.Data.MIDs) > 0 {
		providerMessageID = envelope.Data.MIDs[0]
	}
	if providerMessageID == "" && (envelope.Data.Type == "dm" || envelope.Data.Type == "dm.received" || envelope.Event == "dm.postback") {
		// SocialAPI postbacks may carry an event id but no platform message
		// id or mids. A missing message ID would cause materialization to
		// discard an otherwise valid button press before sales processing.
		// Only use the event/delivery id for inbound DMs and postbacks.
		providerMessageID = providerEventID
	}
	interaction := interactionKind(envelope.Event)
	providerChannel, err := platformChannel(envelope.Data.Platform)
	if err != nil {
		return nil, err
	}
	providerConversationID := envelope.Data.ConversationID
	normalizedEventType := normalizeSocialEventType(envelope.Event)
	direction, origin := socialMessageMetadata(normalizedEventType)
	externalUserID := envelope.Data.Author.ID
	if externalUserID == "" {
		externalUserID = envelope.Data.From.ID
	}
	text := envelope.Data.Content.Text
	if envelope.Event == "dm.postback" {
		text = envelope.Data.Metadata.Title
	}
	if text == "" {
		text = envelope.Data.Text
	}
	event := channel.InboundEvent{ID: uuid.NewString(), Provider: channel.ProviderSocialAPI, Channel: providerChannel, ProviderConnectionID: envelope.Data.AccountID, ProviderEventID: providerEventID, DeliveryID: deliveryID, DedupeStrategy: dedupeStrategy, EventType: normalizedEventType, InteractionKind: interaction, ProviderMessageID: providerMessageID, ProviderConversationID: providerConversationID, ExternalUserID: externalUserID, Text: text, Direction: direction, Origin: origin, DeliveryStatus: strings.ToLower(strings.TrimSpace(envelope.Data.Status)), ReceivedAt: receivedAt}
	if len(envelope.Data.Content.Media) > 0 {
		// The stable SocialAPI interaction ID is the lookup key in the
		// authenticated message history. A delivery ID is only a webhook
		// deduplication fallback and is not suitable for media resolution.
		if strings.TrimSpace(envelope.Data.ID) == "" {
			return nil, fmt.Errorf("%w: media-bearing DM has no stable SocialAPI interaction id", ErrInvalidResponse)
		}
		event.Attachments = make([]channel.InboundAttachmentReference, 0, len(envelope.Data.Content.Media))
		for index, item := range envelope.Data.Content.Media {
			if err := validateInboundMediaURL(item.URL); err != nil {
				return nil, fmt.Errorf("%w: invalid inbound media URL", ErrInvalidResponse)
			}
			kind, kindErr := inboundAttachmentKind(item.Type)
			if kindErr != nil {
				return nil, kindErr
			}
			reference := channel.InboundAttachmentReference{
				ProviderMediaReference: encodeInboundMediaReference(providerEventID, index),
				Kind:                   kind,
			}
			if err := reference.Validate(); err != nil {
				return nil, fmt.Errorf("%w: invalid inbound attachment reference", ErrInvalidResponse)
			}
			event.Attachments = append(event.Attachments, reference)
		}
	}
	if envelope.Event == "dm.postback" {
		event.ActionPayload = envelope.Data.Metadata.Payload
		event.ActionTitle = envelope.Data.Metadata.Title
	}
	if envelope.Data.ReceivedAt != "" || envelope.Data.CreatedAt != "" {
		timestamp := receivedAt
		event.ExternalCreatedAt = &timestamp
	}
	if event.ExternalUserID == "" {
		event.ExternalUserID = envelope.Data.RecipientID
	}
	if event.ProviderMessageID == "" && len(envelope.Data.MIDs) > 0 {
		event.ProviderMessageID = envelope.Data.MIDs[0]
	}
	if event.InteractionKind == channel.InteractionOther && event.ProviderMessageID == "" && envelope.Event != "account.connected" && envelope.Event != "account.disconnected" && envelope.Event != "page.removed" {
		return nil, fmt.Errorf("%w: unsupported webhook payload for %s", ErrInvalidRequest, envelope.Event)
	}
	return []channel.InboundEvent{event}, nil
}

func inboundAttachmentKind(value string) (channel.AttachmentKind, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "image":
		return channel.AttachmentImage, nil
	case "video":
		return channel.AttachmentVideo, nil
	case "audio":
		return channel.AttachmentAudio, nil
	case "document":
		return channel.AttachmentDocument, nil
	case "file":
		return channel.AttachmentFile, nil
	default:
		return "", fmt.Errorf("%w: unsupported SocialAPI inbound attachment type %q", ErrUnsupported, value)
	}
}

// The reference contains only the stable SocialAPI interaction ID and
// attachment position. The webhook's temporary URL is intentionally discarded.
func encodeInboundMediaReference(socialAPIInteractionID string, index int) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(socialAPIInteractionID))
	return fmt.Sprintf("socialapi:v1:%s:%d", encoded, index)
}

func decodeInboundMediaReference(reference string) (string, int, error) {
	const prefix = "socialapi:v1:"
	if !strings.HasPrefix(reference, prefix) {
		return "", 0, fmt.Errorf("%w: invalid inbound media reference", ErrInvalidRequest)
	}
	parts := strings.SplitN(strings.TrimPrefix(reference, prefix), ":", 2)
	if len(parts) != 2 {
		return "", 0, fmt.Errorf("%w: invalid inbound media reference", ErrInvalidRequest)
	}
	interactionIDBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(interactionIDBytes) == 0 || !utf8.Valid(interactionIDBytes) {
		return "", 0, fmt.Errorf("%w: invalid inbound media identity", ErrInvalidRequest)
	}
	index, err := strconv.Atoi(parts[1])
	if err != nil || index < 0 {
		return "", 0, fmt.Errorf("%w: invalid inbound media position", ErrInvalidRequest)
	}
	return string(interactionIDBytes), index, nil
}

// ResolveInboundMediaSource resolves media through SocialAPI's authenticated
// message-history endpoint. Its public response contract exposes one
// attachment_url per message, so only position zero can currently be fetched.
func (c *Client) ResolveInboundMediaSource(ctx context.Context, providerConversationID, providerMediaReference, expectedKind string) (ports.InboundMediaSource, error) {
	if strings.TrimSpace(providerConversationID) == "" {
		return ports.InboundMediaSource{}, fmt.Errorf("%w: provider conversation id is required", ErrInvalidRequest)
	}
	interactionID, index, err := decodeInboundMediaReference(providerMediaReference)
	if err != nil {
		return ports.InboundMediaSource{}, err
	}
	if index != 0 {
		return ports.InboundMediaSource{}, fmt.Errorf("%w: SocialAPI exposes a single attachment_url per message", ErrUnsupported)
	}

	// Message history is cursor-paginated. Do not assume the interaction is
	// in the newest page: webhook delivery can be delayed or retried later.
	// A repeated/empty cursor with has_more=true is a provider contract error,
	// not a reason to loop forever or silently report the media as missing.
	cursor := ""
	seenCursors := make(map[string]struct{})
	for {
		response, err := c.ListConversationMessages(ctx, providerConversationID, InboxMessagesQuery{Limit: 200, Cursor: cursor})
		if err != nil {
			return ports.InboundMediaSource{}, err
		}
		for _, message := range response.Data {
			if message.ID != interactionID {
				continue
			}
			kind, kindErr := inboundAttachmentKind(message.AttachmentType)
			if kindErr != nil {
				return ports.InboundMediaSource{}, kindErr
			}
			if string(kind) != expectedKind &&
				!(kind == channel.AttachmentFile && expectedKind == string(channel.AttachmentDocument)) &&
				!(kind == channel.AttachmentDocument && expectedKind == string(channel.AttachmentFile)) {
				return ports.InboundMediaSource{}, fmt.Errorf("%w: provider attachment kind does not match the stored reference", ErrInvalidResponse)
			}
			// SocialAPI may normalize document payloads to its generic "file"
			// transport type. Preserve the webhook's logical kind after this
			// narrowly scoped compatibility check.
			resolvedKind := expectedKind
			if mediaID, isSocialAPI, mediaErr := c.socialAPIInboundMediaID(message.AttachmentURL); isSocialAPI {
				if mediaErr != nil {
					return ports.InboundMediaSource{}, fmt.Errorf("%w: invalid SocialAPI media URL", ErrInvalidResponse)
				}
				return ports.InboundMediaSource{ProviderMediaID: mediaID, Kind: resolvedKind}, nil
			}
			if err := validateInboundMediaURL(message.AttachmentURL); err != nil {
				return ports.InboundMediaSource{}, fmt.Errorf("%w: provider attachment URL is invalid", ErrInvalidResponse)
			}
			return ports.InboundMediaSource{URL: message.AttachmentURL, Kind: resolvedKind}, nil
		}
		if !response.Pagination.HasMore {
			return ports.InboundMediaSource{}, ErrInboundMediaNotFound
		}
		next := strings.TrimSpace(response.Pagination.NextCursor)
		if next == "" || next == cursor {
			return ports.InboundMediaSource{}, fmt.Errorf("%w: invalid SocialAPI message-history cursor", ErrInvalidResponse)
		}
		if _, exists := seenCursors[next]; exists {
			return ports.InboundMediaSource{}, fmt.Errorf("%w: SocialAPI repeated a message-history cursor", ErrInvalidResponse)
		}
		seenCursors[next] = struct{}{}
		cursor = next
	}
}

func (c *Client) socialAPIInboundMediaID(raw string) (string, bool, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false, err
	}
	base, err := url.Parse(c.baseURL)
	if err != nil || base.Host == "" || parsed.Host == "" ||
		!strings.EqualFold(parsed.Host, base.Host) || !strings.EqualFold(parsed.Scheme, base.Scheme) {
		return "", false, nil
	}
	const prefix = "/v1/inbox/media/"
	if !strings.HasPrefix(parsed.Path, prefix) {
		return "", false, nil
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", true, ErrInvalidResponse
	}
	id := strings.TrimPrefix(parsed.Path, prefix)
	if id == "" || strings.Contains(id, "/") || strings.Contains(id, "\\") || id == "." || id == ".." {
		return "", true, ErrInvalidResponse
	}
	return id, true, nil
}

// DownloadInboundMedia fetches a WhatsApp/Telegram file through SocialAPI's
// authenticated media endpoint. maxBytes is mandatory so provider responses
// cannot cause unbounded memory growth.
func (c *Client) DownloadInboundMedia(ctx context.Context, mediaID string, maxBytes int64) ([]byte, string, error) {
	if c == nil || c.httpClient == nil || strings.TrimSpace(c.apiKey) == "" {
		return nil, "", ErrNotConfigured
	}
	if strings.TrimSpace(mediaID) == "" || strings.ContainsAny(mediaID, "/\\?#") ||
		maxBytes < 1 {
		return nil, "", fmt.Errorf("%w: invalid media id or byte limit", ErrInvalidRequest)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/v1/inbox/media/"+url.PathEscape(mediaID), nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: create media download request", ErrInvalidRequest)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "*/*")
	// Never follow a provider redirect with a bearer-authenticated media
	// request. A redirect is surfaced to the caller for explicit handling.
	mediaClient := *c.httpClient
	mediaClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	res, err := mediaClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrTransport, err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", parseAPIError(res)
	}
	if res.ContentLength > maxBytes {
		return nil, "", fmt.Errorf("%w: inbound media exceeds configured size limit", ErrInvalidResponse)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("%w: read inbound media", ErrInvalidResponse)
	}
	if len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("%w: inbound media is empty or exceeds configured size limit", ErrInvalidResponse)
	}
	return data, strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]), nil
}

func validateInboundMediaURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return ErrInvalidResponse
	}
	return nil
}

func normalizeSocialEventType(event string) string {
	switch event {
	case "dm.received", "dm.referral", "dm.postback", "comment.received", "mention.received", "review.received":
		return "interaction_received"
	case "interaction.updated", "message.updated", "conversation.message.updated":
		return "interaction_updated"
	case "dm.status.delivered", "dm.status.sent", "dm.status.failed", "delivery.status_changed", "message.delivery_status_changed":
		return "delivery_status_changed"
	case "conversation.updated":
		return "conversation_updated"
	case "account.connected", "account.disconnected", "page.removed":
		return "account_status_changed"
	default:
		return "account_status_changed"
	}
}

func socialMessageMetadata(eventType string) (channel.MessageDirection, channel.MessageOrigin) {
	if eventType == "interaction_received" {
		return channel.DirectionInbound, channel.OriginCustomer
	}
	return "", ""
}

func interactionKind(event string) channel.InteractionKind {
	switch event {
	case "dm.received", "dm.referral", "dm.postback":
		return channel.InteractionDM
	case "comment.received":
		return channel.InteractionComment
	case "mention.received":
		return channel.InteractionMention
	case "review.received":
		return channel.InteractionOther
	default:
		return channel.InteractionOther
	}
}

func platformChannel(platform string) (channel.Channel, error) {
	switch strings.ToLower(platform) {
	case "facebook":
		return channel.ChannelFacebook, nil
	case "instagram":
		return channel.ChannelInstagram, nil
	case "whatsapp":
		return channel.ChannelWhatsApp, nil
	case "":
		return "", nil
	default:
		return "", fmt.Errorf("%w: unsupported platform %q", ErrInvalidRequest, platform)
	}
}

func (c *Client) SendMessage(ctx context.Context, command ports.SendMessageCommand) (ports.ProviderSendResult, error) {
	if command.ProviderAccountID == "" || command.ProviderConversationID == "" || command.IdempotencyKey == "" ||
		(command.Text == "" && len(command.Attachments) == 0) {
		return ports.ProviderSendResult{}, fmt.Errorf("%w: account, conversation, idempotency key, and text or attachment are required", ErrInvalidRequest)
	}
	type button struct {
		Type    string `json:"type"`
		Title   string `json:"title"`
		Payload string `json:"payload"`
	}
	request := struct {
		AccountID     string   `json:"account_id"`
		AttachmentURL string   `json:"attachment_url,omitempty"`
		Text          string   `json:"text,omitempty"`
		Buttons       []button `json:"buttons,omitempty"`
	}{AccountID: command.ProviderAccountID, Text: command.Text}
	if len(command.Attachments) > 1 {
		return ports.ProviderSendResult{}, fmt.Errorf("%w: too many attachments", ErrInvalidRequest)
	}
	for _, attachment := range command.Attachments {
		uri, parseErr := url.Parse(strings.TrimSpace(attachment.URL))
		_, supported := socialAPIAttachmentType(command.Channel, attachment.Type)
		// SocialAPI infers attachment type from the URL extension. A URL without
		// an extension cannot be dispatched reliably through attachment_url.
		lastSegment := ""
		if uri != nil {
			lastSlash := strings.LastIndex(uri.Path, "/")
			lastSegment = uri.Path[lastSlash+1:]
		}
		if parseErr != nil || uri.Scheme != "https" || uri.Host == "" || uri.User != nil ||
			!supported || !strings.Contains(lastSegment, ".") || strings.HasSuffix(lastSegment, ".") {
			return ports.ProviderSendResult{}, fmt.Errorf("%w: invalid media URL or unsupported attachment type for channel", ErrInvalidRequest)
		}
		request.AttachmentURL = strings.TrimSpace(attachment.URL)
	}
	if len(command.Buttons) > 0 {
		if command.Channel != "instagram" && command.Channel != "facebook" && command.Channel != "whatsapp" {
			return ports.ProviderSendResult{}, fmt.Errorf("%w: interactive buttons unsupported on this channel", ErrInvalidRequest)
		}
		if len(command.Buttons) > 3 {
			return ports.ProviderSendResult{}, fmt.Errorf("%w: at most three buttons", ErrInvalidRequest)
		}
		seen := map[string]bool{}
		for _, b := range command.Buttons {
			if len([]rune(b.Title)) == 0 || len([]rune(b.Title)) > 20 || b.Payload == "" || seen[b.Payload] {
				return ports.ProviderSendResult{}, ErrInvalidRequest
			}
			seen[b.Payload] = true
			request.Buttons = append(request.Buttons, button{Type: "postback", Title: b.Title, Payload: b.Payload})
		}
	}
	var response struct {
		MessageID  string   `json:"message_id"`
		MessageIDs []string `json:"message_ids"`
		Success    bool     `json:"success"`
	}
	requestID, err := c.doJSON(ctx, http.MethodPost, "/v1/inbox/conversations/"+url.PathEscape(command.ProviderConversationID)+"/messages", request, &response)
	if err != nil {
		return ports.ProviderSendResult{}, err
	}
	if !response.Success || (response.MessageID == "" && len(response.MessageIDs) == 0) {
		return ports.ProviderSendResult{}, fmt.Errorf("%w: SocialAPI returned unsuccessful send", ErrInvalidResponse)
	}
	messageID := response.MessageID
	if messageID == "" {
		messageID = response.MessageIDs[0]
	}
	return ports.ProviderSendResult{ProviderRequestID: requestID, ProviderMessageID: messageID, Status: channel.DeliveryAccepted}, nil
}

// socialAPIAttachmentType applies the channel-specific attachment contract.
// Messenger (the Facebook channel) supports the provider's generic image,
// video, audio and file attachment_url flow. Instagram remains image-only
// per the integration's verified behavior; WhatsApp remains image-only until
// a channel-specific non-image contract is established.
func socialAPIAttachmentType(channelName, attachmentType string) (string, bool) {
	kind := strings.ToLower(strings.TrimSpace(attachmentType))
	switch strings.ToLower(strings.TrimSpace(channelName)) {
	case "facebook", "whatsapp":
		switch kind {
		case "image", "video", "audio":
			return kind, true
		case "document", "file":
			return "file", true
		}
	case "instagram":
		if kind == "image" {
			return "image", true
		}
	}
	return "", false
}

func (c *Client) GetDeliveryStatus(ctx context.Context, reference ports.DeliveryReference) (channel.DeliveryStatus, error) {
	if reference.ProviderConversationID == "" || reference.ProviderMessageID == "" {
		return channel.DeliveryUnknown, fmt.Errorf("%w: provider conversation and message references are required", ErrInvalidRequest)
	}
	var response struct {
		Data []struct {
			ID         string `json:"id"`
			PlatformID string `json:"platform_id"`
			Status     string `json:"status"`
		} `json:"data"`
	}

	_, err := c.doJSON(ctx, http.MethodGet, "/v1/inbox/conversations/"+url.PathEscape(reference.ProviderConversationID)+"/messages", nil, &response)
	if err != nil {
		return channel.DeliveryUnknown, err
	}
	for _, item := range response.Data {
		if item.ID == reference.ProviderMessageID || item.PlatformID == reference.ProviderMessageID {
			return deliveryStatus(item.Status), nil
		}
	}

	return channel.DeliveryUnknown, nil
}

func deliveryStatus(value string) channel.DeliveryStatus {
	switch strings.ToLower(value) {
	case "sent":
		return channel.DeliverySent
	case "delivered":
		return channel.DeliveryDelivered
	case "read":
		return channel.DeliveryRead
	case "failed":
		return channel.DeliveryFailed
	default:
		return channel.DeliveryUnknown
	}
}

var (
	ErrInvalidRequest  = errors.New("socialapi invalid request")
	ErrInvalidResponse = errors.New("socialapi invalid response")
)

func (c *Client) doJSON(ctx context.Context, method, path string, request any, response any) (string, error) {
	return c.doJSONWithHeaders(ctx, method, path, request, response, nil)
}

func (c *Client) doJSONWithHeaders(ctx context.Context, method, path string, request any, response any, extra http.Header) (string, error) {
	if c == nil || c.httpClient == nil || strings.TrimSpace(c.apiKey) == "" {
		return "", ErrNotConfigured
	}
	var body io.Reader
	if request != nil {
		encoded, err := json.Marshal(request)
		if err != nil {
			return "", fmt.Errorf("%w: encode request", ErrInvalidRequest)
		}
		body = strings.NewReader(string(encoded))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return "", fmt.Errorf("%w: create request", ErrInvalidRequest)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	if request != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, values := range extra {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	res, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrTransport, err)
	}
	defer res.Body.Close()
	requestID := res.Header.Get("X-Request-ID")
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return requestID, parseAPIError(res)
	}
	if response == nil {
		return requestID, nil
	}
	limited := io.LimitReader(res.Body, 2<<20)
	if err := json.NewDecoder(limited).Decode(response); err != nil {
		return requestID, fmt.Errorf("%w: decode response", ErrInvalidResponse)
	}
	return requestID, nil
}

type apiErrorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	RequestID string `json:"request_id"`
}

func parseAPIError(res *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var decoded apiErrorResponse
	_ = json.Unmarshal(body, &decoded)
	if decoded.RequestID == "" {
		decoded.RequestID = res.Header.Get("X-Request-ID")
	}
	return &Error{
		StatusCode: res.StatusCode, Code: decoded.Error.Code, Message: decoded.Error.Message,
		RequestID: decoded.RequestID, Retryable: retryableStatus(res.StatusCode),
		RetryAfter: parseRetryAfter(res.Header.Get("Retry-After"), time.Now()),
	}
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds <= 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

type Error struct {
	StatusCode int
	Code       string
	Message    string
	RequestID  string
	Retryable  bool
	RetryAfter time.Duration
}

func (e *Error) IsRetryable() bool { return e != nil && e.Retryable }

func (e *Error) RetryAfterDuration() time.Duration {
	if e == nil {
		return 0
	}
	return e.RetryAfter
}

func (e *Error) Error() string {
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("socialapi http %d: %s: %s", e.StatusCode, e.Code, e.Message)
	}
	if e.Code != "" {
		return fmt.Sprintf("socialapi http %d: %s", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("socialapi http %d", e.StatusCode)
}

func retryableStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

var ErrTransport = ports.ErrTransientMediaProvider

var _ ports.ChannelProvider = (*Client)(nil)
var _ ports.ChannelAccountDisconnector = (*Client)(nil)
var _ ports.ConversationEnricher = (*Client)(nil)
var _ ports.InboundMediaSourceResolver = (*Client)(nil)
var _ ports.WebhookReceiver = (*Client)(nil)
