package services

import (
	"context"
	"testing"
	"time"

	"github.com/Ammar777782439/mujeeb24-backend-go/internal/application/ports"
)

type provisioningCapabilityInitializer struct {
	calls        int
	businessID   string
	connectionID string
	providerRef  string
	channel      string
	checkedAt    time.Time
}

func (p *provisioningCapabilityInitializer) InitializeForConnectedChannel(_ context.Context, businessID, connectionID, providerRef, channel string, checkedAt time.Time) error {
	p.calls++
	p.businessID = businessID
	p.connectionID = connectionID
	p.providerRef = providerRef
	p.channel = channel
	p.checkedAt = checkedAt
	return nil
}

func TestChannelProvisioningInitializesOutboundMediaForEverySupportedSocialChannel(t *testing.T) {
	for _, channel := range []string{"instagram", "facebook", "whatsapp"} {
		t.Run(channel, func(t *testing.T) {
			capabilities := &provisioningCapabilityInitializer{}
			brands := &provisioningBrands{}
			service := ChannelProvisioningService{
				Sessions:       &provisioningSessionStore{},
				Social:         &provisioningSocial{},
				SocialBrands:   brands,
				ProviderBrands: brands,
				Businesses:     &provisioningBusinesses{},
				Connections:    &provisioningConnections{},
				Capabilities:   capabilities,
				RedirectURI:    "https://app.example/oauth/callback",
			}

			started, err := service.Start(context.Background(), "business-1", "socialapi", channel, "Acme", "idem-"+channel)
			if err != nil {
				t.Fatalf("start channel provisioning: %v", err)
			}
			completed, err := service.Complete(context.Background(), "business-1", started.ID, ports.SocialAuthorizationCallback{
				State: started.OAuthState, Status: "success", Platform: channel, AccountID: "account-1",
			})
			if err != nil {
				t.Fatalf("complete channel provisioning: %v", err)
			}
			if completed.Status != ports.ProvisioningConnected {
				t.Fatalf("provisioning status=%q, want connected", completed.Status)
			}
			if capabilities.calls != 1 || capabilities.businessID != "business-1" ||
				capabilities.connectionID != "connection-1" || capabilities.providerRef != "socialapi" ||
				capabilities.channel != channel || capabilities.checkedAt.IsZero() {
				t.Fatalf("capability initialization mismatch: %#v", capabilities)
			}
		})
	}
}

func TestChannelProvisioningReactivatesDisconnectedConnectionAndInitializesCapabilities(t *testing.T) {
	for _, channel := range []string{"instagram", "facebook", "whatsapp"} {
		t.Run(channel, func(t *testing.T) {
			store := &provisioningSessionStore{}
			social := &provisioningSocial{}
			brands := &provisioningBrands{}
			connections := &provisioningConnections{
				records: map[string]ports.ChannelConnectionRecord{
					"socialapi/connection-1": {
						ID: "connection-1", BusinessID: "business-1",
						ProviderReference: "socialapi", Channel: channel,
						ProviderConnectionRef: "connection-1", Status: "disconnected",
					},
				},
			}
			capabilities := &provisioningCapabilityInitializer{}
			service := ChannelProvisioningService{
				Sessions:       store,
				Social:         social,
				SocialBrands:   brands,
				ProviderBrands: brands,
				Businesses:     &provisioningBusinesses{},
				Connections:    connections,
				Capabilities:   capabilities,
				RedirectURI:    "https://app.example/oauth/callback",
			}

			started, err := service.Start(context.Background(), "business-1", "socialapi", channel, "Acme", "reconnect-"+channel)
			if err != nil {
				t.Fatalf("start reconnect authorization: %v", err)
			}
			completed, err := service.Complete(context.Background(), "business-1", started.ID, ports.SocialAuthorizationCallback{
				State: started.OAuthState, Status: "success", Platform: channel,
				AccountID: "account-1", ConnectionID: "connection-1",
			})
			if err != nil {
				t.Fatalf("complete reconnect authorization: %v", err)
			}

			record, lookupErr := connections.GetByID(context.Background(), "business-1", "connection-1")
			if lookupErr != nil {
				t.Fatalf("load reactivated connection: %v", lookupErr)
			}
			if completed.Status != ports.ProvisioningConnected || record.Status != "active" {
				t.Fatalf("reconnect did not restore active state: session=%q connection=%q", completed.Status, record.Status)
			}
			if connections.pending != 0 || connections.activationAttempts != 1 || connections.active != 1 {
				t.Fatalf("reconnect should reactivate the existing connection without creating another: %#v", connections)
			}
			if capabilities.calls != 1 || capabilities.businessID != "business-1" ||
				capabilities.connectionID != "connection-1" || capabilities.providerRef != "socialapi" ||
				capabilities.channel != channel || capabilities.checkedAt.IsZero() {
				t.Fatalf("capabilities were not initialized after reconnect: %#v", capabilities)
			}
		})
	}
}
