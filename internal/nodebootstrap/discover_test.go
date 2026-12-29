package nodebootstrap

import (
	"bytes"
	"strings"
	"testing"
)

func TestAFirstJoinWithoutAnAddressTakesTheOneFoundOnTheNetwork(t *testing.T) {
	env := ParseEnv{Home: t.TempDir(), GOOS: "linux", Discover: func() string { return "http://192.0.2.10:18767" }}
	opts, err := ParseOptions(nil, env)
	if err != nil {
		t.Fatal(err)
	}
	if opts.ControlPlaneURL != "http://192.0.2.10:18767" {
		t.Fatalf("control plane = %q", opts.ControlPlaneURL)
	}

	given, err := ParseOptions([]string{"--control-plane-url", "http://cp.example:18767"}, env)
	if err != nil || given.ControlPlaneURL != "http://cp.example:18767" {
		t.Fatalf("a given address wins: %q %v", given.ControlPlaneURL, err)
	}

	env.Discover = func() string { return "" }
	if _, err := ParseOptions(nil, env); err == nil || !strings.Contains(err.Error(), "--control-plane-url") {
		t.Fatalf("nothing found must ask for the address: %v", err)
	}
}

func TestAFoundBridgeIsJoinedOnlyOnAPersonsYes(t *testing.T) {
	ask := func(answer string, interactive bool) (string, error) {
		var out bytes.Buffer
		rt := Runtime{Stderr: &out, Stdin: strings.NewReader(answer), Interactive: interactive}
		err := confirmFound(rt, "http://192.0.2.10:18767", "studio", LevelInWords("full-control"), []string{"--node-name", "my box"})
		return out.String(), err
	}
	for _, yes := range []string{"y\n", "YES\n"} {
		if _, err := ask(yes, true); err != nil {
			t.Fatalf("%q did not join: %v", yes, err)
		}
	}
	for _, no := range []string{"\n", "", "n\n", "sure\n"} {
		shown, err := ask(no, true)
		if err == nil {
			t.Fatalf("%q joined", no)
		}
		if !strings.Contains(shown, `Join "studio" at http://192.0.2.10:18767?`) || !strings.Contains(shown, "full control of this computer") {
			t.Fatalf("asked without saying what: %q", shown)
		}
	}
	// With nobody there, a yes on the pipe is not a person's.
	_, err := ask("y\n", false)
	if err == nil || !strings.Contains(err.Error(), "--control-plane-url") || !strings.Contains(err.Error(), "http://192.0.2.10:18767") || !strings.Contains(err.Error(), "my box") {
		t.Fatalf("no command to run: %v", err)
	}
}
