package modules

import (
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/investigations"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/reports"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// AllSchemas is the explicit boot registry for per-domain schemas.
func AllSchemas() []database.SchemaProvider {
	return []database.SchemaProvider{
		database.SchemaProviderFunc(investigations.Schema),
		database.SchemaProviderFunc(reports.Schema),
		database.SchemaProviderFunc(tasks.Schema),
	}
}
