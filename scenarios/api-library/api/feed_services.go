package main

import (
	"time"

	integrations "github.com/vrooli/scenarios/api-library/api/internal/discovery"
	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
	"github.com/vrooli/scenarios/api-library/api/internal/modelrates"
)

func directoryChecks(now func() time.Time, disabled bool) integrations.Checks {
	return integrations.Checks{Base: feeds.Service{DB: db, Now: now, Disabled: disabled}}
}

func modelRates(now func() time.Time, disabled bool) modelrates.Service {
	return modelrates.New(feeds.Service{DB: db, Now: now, Disabled: disabled})
}

func sourceChecksDisabled(sourceSetting, ratesSetting string) bool {
	return sourceSetting == "off" || sourceSetting == "" && ratesSetting == "off"
}
