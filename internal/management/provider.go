// Package management identifies independent device-management mechanisms. A device
// can have more than one provider without acquiring a second inventory identity.
package management

import "context"

type ProviderID string

const (
	Agent         ProviderID = "patchd_agent"
	AppleBusiness ProviderID = "apple_business"
)

// Provider exposes capabilities, rather than assuming every management service
// accepts jobs or arbitrary MDM commands. Updates through Apple use policy links.
type Provider interface {
	ID() ProviderID
	Capabilities() Capabilities
	Refresh(context.Context) error
}

type Capabilities struct {
	Inventory, PolicyAssociation, UpdateEvidence, Scripts, ThirdPartyApps bool
}
