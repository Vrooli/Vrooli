package main

import "testing"

func TestWorkIntentAuthenticationConfigIsOptInAndFailsClosedOnInvalidConfiguration(t *testing.T) {
	values := map[string]string{}
	getenv := func(key string) string { return values[key] }

	if config := workIntentAuthenticationConfig(getenv); config.Enabled() {
		t.Fatal("missing auth provider configuration must leave the work-intent routes unavailable")
	}

	values["VROOLI_AUTH_PROVIDERS"] = "scenario_authenticator"
	if config := workIntentAuthenticationConfig(getenv); !config.Enabled() {
		t.Fatal("explicit scenario-authenticator configuration should enable verified credentials")
	}

	values["VROOLI_AUTH_PROVIDERS"] = "unsupported-provider"
	if config := workIntentAuthenticationConfig(getenv); config.Enabled() {
		t.Fatal("invalid auth configuration must not enable the work-intent routes")
	}
}
