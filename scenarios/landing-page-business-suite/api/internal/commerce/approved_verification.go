package commerce

import (
	"errors"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

func orderMode(production bool) string {
	if production {
		return serviceOrderProductionMode
	}
	return serviceOrderSandboxMode
}

func (s *ServiceOrders) Mode() string { return orderMode(s.production) }

func (s *ServiceOrders) ApprovedResource() string {
	if c, ok := s.challenges.(*TreasuryX402HTTPClient); ok && s.production {
		return c.resource
	}
	return ""
}

// NewApprovedVerificationOrders has no configurable provider, ledger writer
// or arbitrary job binding. A single Treasury owns the challenge, payment and
// accepted posting. Worker TLS and the public resource are fixed per launch.
func NewApprovedVerificationOrders(db ServiceOrderDB, worker *WebsiteVerification, client *TreasuryX402HTTPClient, receipts *TreasuryX402ReceiptReader, resource string) (*ServiceOrders, error) {
	if worker == nil || !worker.dedicated || worker.http == nil || !validServiceOrderSHA256(worker.workerPin) || worker.tokens == nil ||
		client == nil || client.tokens == nil || receipts == nil || receipts.tokens == nil || client.baseURL != receipts.baseURL ||
		!x402order.HostedResource(resource) {
		return nil, errors.New("approved verification requires a dedicated worker, a single Treasury and a public HTTPS order resource")
	}
	dedicated, treasury := *worker, *client
	dedicated.production = true
	treasury.resource = resource
	return newServiceOrders(ServiceOrderSandboxOptions{
		DB: db, Bindings: []ServiceOrderBinding{dedicated.Binding()},
		Provider:   &TreasuryX402ServiceOrderProvider{client: &treasury, production: true},
		Challenges: &treasury, TreasuryReceipts: receipts,
	}, true)
}
