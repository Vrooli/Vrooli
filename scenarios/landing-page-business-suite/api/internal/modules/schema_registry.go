// Package modules collects the schemas owned by LPBS domains for startup.
package modules

import (
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/analytics"
	"landing-page-business-suite-api/internal/bridgeadmin"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/content"
	"landing-page-business-suite-api/internal/delivery"
	"landing-page-business-suite-api/internal/desktoplink"
	runtimeschema "landing-page-business-suite-api/internal/schema"
)

// SchemaDeclaration keeps a schema's owner visible while composing startup
// setup and release identity from the same declarations.
type SchemaDeclaration struct {
	Name string
	SQL  string
}

// AllSchemas returns domain schemas in startup application order.
func AllSchemas() []SchemaDeclaration {
	return []SchemaDeclaration{
		{Name: "system", SQL: runtimeschema.System()},
		{Name: "administration", SQL: administration.Schema()},
		{Name: "analytics", SQL: analytics.Schema()},
		{Name: "businessaccount", SQL: businessaccount.Schema()},
		{Name: "commerce.financial", SQL: commerce.FinancialSchema()},
		{Name: "desktoplink", SQL: desktoplink.Schema()},
		{Name: "delivery", SQL: delivery.Schema()},
		{Name: "content", SQL: content.Schema()},
		{Name: "commerce.operations", SQL: commerce.OperationsSchema()},
		{Name: "bridgeadmin", SQL: bridgeadmin.Schema()},
		{Name: "aidoor", SQL: aidoor.Schema()},
		{Name: "aidoor.batch", SQL: aidoor.BatchSchema()},
	}
}

// AllIndexes returns separately applied index declarations in startup order.
func AllIndexes() []SchemaDeclaration {
	return []SchemaDeclaration{
		{Name: "analytics.indexes", SQL: analytics.IndexesSchema()},
		{Name: "commerce.financial-indexes", SQL: commerce.FinancialIndexesSchema()},
	}
}
