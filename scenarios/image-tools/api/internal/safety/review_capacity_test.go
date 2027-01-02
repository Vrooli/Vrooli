package safety

import (
	"context"
	"errors"
	"strings"
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

type reviewProbe struct{ starts, stops int }

func (p *reviewProbe) Heartbeat(context.Context) error { return nil }
func (p *reviewProbe) Release(context.Context) error   { p.stops++; return nil }
func (p *reviewProbe) Review(ctx context.Context, _ [][]byte) (MinorVerdict, error) {
	if ctx.Err() != nil || p.stops != p.starts {
		return MinorVerdict{}, errors.New("no active review lease")
	}
	p.starts++
	return MinorVerdict{Action: ActionAllow}, nil
}

func TestForegroundChecksRequireTheirOwnCapacityAndReleaseIt(t *testing.T) {
	for _, op := range []string{"overlay", "text_to_image"} {
		t.Run(op, func(t *testing.T) {
			p := &reviewProbe{}
			d := &Decisions{Gate: NewGate(TierLocal)}
			d.Gate.SetMinorReviewer(p)
			denied := errors.New("memory pressure")
			deny := true
			d.AcquireReview = func(ctx context.Context, work sharedcapacity.Work) (*sharedcapacity.Scope, error) {
				if !work.NoReclaim || work.Demand.CPUMilli != 4000 || work.Demand.RAMBytes < 2<<30 || work.OwnerID == "" {
					t.Fatalf("incorrect review budget %+v", work)
				}
				if deny {
					return nil, denied
				}
				return sharedcapacity.Maintain(ctx, p), nil
			}
			run := func() error {
				if op == "overlay" {
					ctx, err := BeginEdit(WithDecisions(t.Context(), d), op)
					if err != nil {
						return err
					}
					_, _, err = FinishEdit(ctx, []byte("pixels"))
					return err
				}
				ctx, err := d.BeginJob(t.Context(), "batch", op, nil)
				if err != nil {
					return err
				}
				_, _, err = d.Review(ctx, [][]byte{[]byte("pixels")})
				return err
			}
			if err := run(); !errors.Is(err, denied) || p.starts != 0 {
				t.Fatalf("unadmitted checker ran: %v %+v", err, p)
			}
			deny = false
			if err := run(); err != nil || p.starts != 1 || p.stops != 1 {
				t.Fatalf("checker did not release: %v %+v", err, p)
			}
		})
	}
}

func TestQueuedReviewWaitsOnTemporaryPressureOnlyAndCanCancel(t *testing.T) {
	for _, mode := range []string{"granted", "cancel", "unsized"} {
		t.Run(mode, func(t *testing.T) {
			d := &Decisions{Gate: NewGate(TierLocal)}
			probe := &reviewProbe{}
			d.Gate.SetMinorReviewer(probe)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			run, err := d.BeginJob(ctx, "job", "text_to_image", nil)
			if err != nil {
				t.Fatal(err)
			}
			var attempts, waits, resumed int
			run = WithReviewJob(run, "batch", func(msg string) {
				if strings.HasPrefix(msg, "Waiting") {
					waits++
				} else if waits == 1 && strings.HasPrefix(msg, "Checking") {
					resumed++
				}
				if mode == "cancel" {
					cancel()
				}
			})
			d.AcquireReview = func(ctx context.Context, work sharedcapacity.Work) (*sharedcapacity.Scope, error) {
				attempts++
				if work.Tier != "batch" {
					t.Fatal("raised batch priority")
				}
				if mode == "unsized" {
					return nil, &sharedcapacity.UnavailableError{Verdict: sharedcapacity.Verdict{Refusal: "unsized"}}
				}
				if attempts == 1 {
					return nil, &sharedcapacity.UnavailableError{Verdict: sharedcapacity.Verdict{Refusal: "insufficient", Reason: "busy CPU"}}
				}
				return sharedcapacity.Maintain(ctx, probe), nil
			}
			_, _, err = d.Review(run, [][]byte{[]byte("pixels")})
			switch mode {
			case "granted":
				if err != nil || waits != 1 || resumed != 1 || attempts != 2 || probe.starts != 1 || probe.stops != 1 {
					t.Fatalf("wait %d resume %d attempts %d err %v checker %+v", waits, resumed, attempts, err, probe)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) || probe.starts != 0 || attempts != 1 {
					t.Fatalf("cancel %v checker %+v", err, probe)
				}
			case "unsized":
				if err == nil || waits != 0 || attempts != 1 || probe.starts != 0 {
					t.Fatalf("permanent refusal %v checker %+v", err, probe)
				}
			}
		})
	}
}

func TestAlreadyAdmittedLibraryAndVideoDoNotReserveReviewCapacityTwice(t *testing.T) {
	for _, kind := range []string{"library", "video"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			if kind == "video" {
				ctx = context.WithValue(ctx, runKey{}, &execution{video: true})
			}
			d := &Decisions{Gate: NewGate(TierLocal)}
			probe := &reviewProbe{}
			d.Gate.SetMinorReviewer(probe)
			d.AcquireReview = func(context.Context, sharedcapacity.Work) (*sharedcapacity.Scope, error) {
				t.Fatal("unexpected nested capacity acquisition")
				return nil, nil
			}
			if _, err := d.reviewImages(ctx, [][]byte{[]byte("pixels")}); err != nil || probe.starts != 1 {
				t.Fatalf("missing review %v checker %+v", err, probe)
			}
		})
	}
}
