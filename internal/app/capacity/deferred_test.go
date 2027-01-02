//go:build !windows

package capacity

import (
	"bytes"
	"context"
	"errors"
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

// (g) `capacity run` exits with the child's status, and with 75 and the
// verdict's reason when capacity is refused, without running the child.
func TestRunCommandExitStatus(t *testing.T) {
	var admitted []sharedcapacity.Work
	grant := func(ctx context.Context, work sharedcapacity.Work, fn func(context.Context) error) error {
		admitted = append(admitted, work)
		return fn(ctx)
	}
	var out bytes.Buffer
	code, err := Service{}.RunCommand(context.Background(), RunRequest{
		Demand: sharedcapacity.Demand{RAMBytes: 1 << 30}, Argv: []string{"sh", "-c", "echo ran; exit 3"}, Stdout: &out, Admit: grant,
	})
	if err != nil || code != 3 || out.String() != "ran\n" {
		t.Fatalf("code = %d err = %v out = %q, want the child's status 3", code, err, out.String())
	}
	if len(admitted) != 1 || admitted[0].OwnerID != "run:sh" || admitted[0].Demand.RAMBytes != 1<<30 {
		t.Fatalf("admitted = %+v", admitted)
	}

	refuse := func(context.Context, sharedcapacity.Work, func(context.Context) error) error {
		return &sharedcapacity.UnavailableError{Verdict: sharedcapacity.Verdict{Kind: "deny", Reason: "ram: 2 GiB free, 8 GiB asked"}}
	}
	out.Reset()
	code, err = Service{}.RunCommand(context.Background(), RunRequest{
		Demand: sharedcapacity.Demand{RAMBytes: 8 << 30}, Argv: []string{"sh", "-c", "echo should-not-run"}, Stdout: &out, Admit: refuse,
	})
	var refused *ErrRunRefused
	if code != schedule.ExitTryLater || !errors.As(err, &refused) || refused.Reason != "ram: 2 GiB free, 8 GiB asked" {
		t.Fatalf("code = %d err = %v, want 75 and the verdict's reason", code, err)
	}
	if out.Len() != 0 {
		t.Fatalf("the child ran on a refusal: %q", out.String())
	}
}

// (h) The app refuses a deferred job with no demand and no self-admission
// before touching any store.
func TestDeferRefusesUnknownSize(t *testing.T) {
	_, err := Service{}.Defer(context.Background(), DeferRequest{Argv: []string{"true"}, HomeDir: t.TempDir()})
	if err == nil {
		t.Fatal("a job with no demand was accepted")
	}
}
