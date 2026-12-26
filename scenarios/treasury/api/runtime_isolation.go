package main

import (
	"errors"
	"net"
	"net/url"
	"strings"

	"treasury/internal/envx"
)

var syntheticAuthorityBuild bool

// Validate every authority declaration independently. A development override
// cannot make a deployed process eligible for synthetic custody.
func validateTreasuryIsolation(env envx.Reader, synthetic bool) error {
	value := func(name string) string { v, _ := env.LookupEnv(name); return strings.TrimSpace(v) }
	mode := value("X402_RUNTIME_MODE")
	if mode != "" && mode != "production" && mode != "local-fork" {
		return errors.New("unsupported X402_RUNTIME_MODE")
	}
	native := value("TREASURY_BASE_USDC_MODE") == "local-fork"
	if synthetic && (mode != "local-fork" || !native) {
		return errors.New("synthetic Treasury requires explicit local-fork modes")
	}
	if mode != "local-fork" && !native {
		return nil
	}
	for _, key := range []string{"VROOLI_ENVIRONMENT", "TREASURY_ENVIRONMENT"} {
		switch strings.ToLower(value(key)) {
		case "", "local", "dev", "development", "test", "testing":
		default:
			return errors.New("Treasury fork requires a local development or test environment")
		}
	}
	if value("VROOLI_RUNTIME_RELEASE_ID") != "" {
		return errors.New("Treasury fork cannot run as a deployed release")
	}
	loopback := func(endpoint string) bool {
		u, err := url.Parse(endpoint)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Port() != "" && net.ParseIP(u.Hostname()).IsLoopback() && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
	}
	if native && !loopback(value("TREASURY_BASE_RPC_URL")) {
		return errors.New("Treasury fork requires an explicit loopback Base RPC")
	}
	if mode == "local-fork" && !loopback(value("X402_FACILITATOR_URL")) {
		return errors.New("Treasury fork requires an explicit loopback x402 facilitator")
	}
	return nil
}
