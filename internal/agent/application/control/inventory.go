package control

import (
	"context"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// InventoryPublisher implements discovery.Publisher on top of the platform client.
type InventoryPublisher struct {
	client   PlatformClient
	identity *Identity
	maxBatch int
}

// NewInventoryPublisher creates the publisher.
func NewInventoryPublisher(client PlatformClient, identity *Identity) *InventoryPublisher {
	return &InventoryPublisher{client: client, identity: identity, maxBatch: 2000}
}

// PublishInventory sends inventory changes. A full snapshot is sent in one
// report (the platform needs every ID to compute removals); deltas are
// chunked to bound request size.
func (p *InventoryPublisher) PublishInventory(ctx context.Context, full bool, changed []resource.Resource, removed []string) error {
	creds, ok := p.identity.Current()
	if !ok {
		return ErrNotEnrolled
	}
	wire := make([]contract.Resource, 0, len(changed))
	for _, r := range changed {
		wire = append(wire, ToContract(r))
	}
	now := time.Now().UTC()
	if full {
		_, err := p.client.PublishInventory(ctx, creds, contract.InventoryReport{Full: true, Resources: wire, Removed: removed, ReportedAt: now})
		return err
	}
	for start := 0; start < len(wire); start += p.maxBatch {
		end := min(start+p.maxBatch, len(wire))
		if _, err := p.client.PublishInventory(ctx, creds, contract.InventoryReport{Resources: wire[start:end], ReportedAt: now}); err != nil {
			return err
		}
	}
	if len(removed) > 0 {
		if _, err := p.client.PublishInventory(ctx, creds, contract.InventoryReport{Removed: removed, ReportedAt: now}); err != nil {
			return err
		}
	}
	return nil
}

// ToContract maps a domain resource to the wire DTO.
func ToContract(r resource.Resource) contract.Resource {
	return contract.Resource{
		ID: r.ID, Type: string(r.Type), NativeID: r.NativeID, Name: r.Name, HostID: r.HostID, ParentID: r.ParentID,
		State: string(r.State), Attributes: r.Attributes, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen,
	}
}
