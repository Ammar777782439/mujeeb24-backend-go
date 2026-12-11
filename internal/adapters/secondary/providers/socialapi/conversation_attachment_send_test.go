package socialapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

func TestSendMessageSupportsMessengerGenericAttachments(t *testing.T) {
	cases := []struct {
		name string
		kind string
		url  string
	}{
		{name: "video", kind: "video", url: "https://cdn.example.test/clip.mp4?signature=x"},
		{name: "audio", kind: "audio", url: "https://cdn.example.test/voice.mp3?signature=x"},
		{name: "document", kind: "document", url: "https://cdn.example.test/invoice.pdf?signature=x"},
		{name: "generic file", kind: "file", url: "https://cdn.example.test/archive.zip?signature=x"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("method = %s, want POST", r.Method)
				}
				var request struct {
					AccountID     string `json:"account_id"`
					AttachmentURL string `json:"attachment_url"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				if request.AccountID != "account-1" || request.AttachmentURL != tc.url {
					t.Errorf("unexpected provider request: %#v", request)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"success":true,"message_ids":["provider-message-1"]}`)
			}))
			defer server.Close()

			client := NewClient(Config{BaseURL: server.URL, APIKey: "test-key", HTTPClient: server.Client()})
			result, err := client.SendMessage(context.Background(), ports.SendMessageCommand{
				ProviderAccountID: "account-1", ProviderConversationID: "conversation-1",
				Channel: "facebook", Text: "Here is your attachment",
				IdempotencyKey: "attachment-" + tc.name,
				Attachments:    []ports.OutboundAttachment{{Type: tc.kind, URL: tc.url}},
			})
			if err != nil {
				t.Fatalf("SendMessage returned error: %v", err)
			}
			if result.ProviderMessageID != "provider-message-1" {
				t.Fatalf("provider message id = %q", result.ProviderMessageID)
			}
		})
	}
}

func TestSendMessageKeepsInstagramImageOnly(t *testing.T) {
	client := NewClient(Config{APIKey: "test-key"})
	_, err := client.SendMessage(context.Background(), ports.SendMessageCommand{
		ProviderAccountID: "account-1", ProviderConversationID: "conversation-1",
		Channel: "instagram", IdempotencyKey: "unsupported-instagram",
		Attachments: []ports.OutboundAttachment{{Type: "document", URL: "https://cdn.example.test/invoice.pdf"}},
	})
	if err == nil {
		t.Fatal("expected Instagram non-image attachment to be rejected")
	}
}

func TestSendMessageSupportsWhatsAppGenericAttachments(t *testing.T) {
	cases := []struct {
		name string
		kind string
		url  string
	}{
		{name: "video", kind: "video", url: "https://cdn.example.test/clip.mp4"},
		{name: "audio", kind: "audio", url: "https://cdn.example.test/voice.mp3"},
		{name: "document", kind: "document", url: "https://cdn.example.test/invoice.pdf"},
		{name: "generic file", kind: "file", url: "https://cdn.example.test/archive.zip"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					AccountID     string `json:"account_id"`
					AttachmentURL string `json:"attachment_url"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				if request.AccountID != "account-1" || request.AttachmentURL != tc.url {
					t.Errorf("unexpected provider request: %#v", request)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"success":true,"message_ids":["provider-message-1"]}`)
			}))
			defer server.Close()
			client := NewClient(Config{BaseURL: server.URL, APIKey: "test-key", HTTPClient: server.Client()})
			_, err := client.SendMessage(context.Background(), ports.SendMessageCommand{
				ProviderAccountID: "account-1", ProviderConversationID: "conversation-1",
				Channel: "whatsapp", IdempotencyKey: "whatsapp-" + tc.name,
				Attachments: []ports.OutboundAttachment{{Type: tc.kind, URL: tc.url}},
			})
			if err != nil {
				t.Fatalf("SendMessage returned error: %v", err)
			}
		})
	}
}

func TestSendMessageRejectsMessengerAttachmentWithoutExtension(t *testing.T) {
	client := NewClient(Config{APIKey: "test-key"})
	_, err := client.SendMessage(context.Background(), ports.SendMessageCommand{
		ProviderAccountID: "account-1", ProviderConversationID: "conversation-1",
		Channel: "facebook", IdempotencyKey: "missing-extension",
		Attachments: []ports.OutboundAttachment{{Type: "document", URL: "https://cdn.example.test/download?id=123"}},
	})
	if err == nil {
		t.Fatal("expected URL without an extension to be rejected")
	}
}
