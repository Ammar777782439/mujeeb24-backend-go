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
