package invoice

import "compute-manager/internal/module"

var Endpoints = []module.EndpointDescriptor{
	{ID: "provider_invoice_ingest", Path: "/api/v1/provider-invoices", Method: "POST", Summary: "Record a provider invoice line and request human approval", Category: "reconcile"},
	{ID: "provider_invoice_status", Path: "/api/v1/provider-invoices/{id}", Method: "GET", Summary: "Read one provider invoice reconciliation receipt", Category: "reconcile"},
	{ID: "provider_invoice_post", Path: "/api/v1/provider-invoices/{id}/post", Method: "POST", Summary: "Post an approved provider invoice to Money Ledger", Category: "reconcile"},
}
