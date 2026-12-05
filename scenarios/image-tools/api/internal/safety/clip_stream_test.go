package safety

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestClipStreamHelper(t *testing.T) {
	mode := os.Getenv("VROOLI_CLIP_REVIEW_HELPER")
	if mode == "" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF {
			os.Exit(0)
		}
		if err != nil {
			os.Exit(2)
		}
		var envelope struct {
			ID      uint64             `json:"id"`
			Request minorReviewRequest `json:"request"`
		}
		if json.Unmarshal(line, &envelope) != nil || envelope.ID == 0 || len(envelope.Request.Images) == 0 {
			os.Exit(3)
		}
		write := func(verdict string) { fmt.Fprintf(os.Stdout, "{\"id\":%d,\"verdict\":%s}\n", envelope.ID, verdict) }
		allow := `{"action":"allow","images":[` + strings.TrimSuffix(strings.Repeat("{},", len(envelope.Request.Images)), ",") + `]}`
		switch mode {
		case "stall":
			time.Sleep(time.Minute)
		case "malformed":
			write("{}")
		case "incomplete":
			write(`{"action":"allow","images":[]}`)
		case "crash":
			os.Exit(7)
		case "exitafter":
			write(allow)
			os.Exit(7)
		case "extra":
			write(allow)
			write(allow)
		case "unassessable":
			write(`{"action":"refuse","minor":true,"sexual":true,"images":[{"refuse":true,"unassessable":true}]}`)
		default:
			write(allow)
		}
	}
}

func clipStreamTestReviewer(mode string) *CommandReviewer {
	return &CommandReviewer{program: os.Args[0], args: []string{"-test.run=^TestClipStreamHelper$", "--"}, env: []string{"VROOLI_CLIP_REVIEW_HELPER=" + mode}, timeout: 2 * time.Second, maxBytes: minorReviewMaxBytes, profile: DefaultReviewProfile(TierPublic), clipStream: true}
}

func TestClipStreamCompletesMultipleBatchesAndFailsClosed(t *testing.T) {
	for _, mode := range []string{"allow", "malformed", "incomplete", "crash", "extra", "stall"} {
		t.Run(mode, func(t *testing.T) {
			reviewer := clipStreamTestReviewer(mode)
			if mode == "stall" {
				reviewer.timeout = 100 * time.Millisecond
			}
			gate := NewGate(TierPublic, nil)
			gate.SetMinorReviewer(reviewer)
			count, err := gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error {
				for range 17 {
					if err := visit([]byte("frame")); err != nil {
						return err
					}
				}
				return nil
			})
			if mode == "allow" {
				if err != nil || count != 17 {
					t.Fatalf("count=%d err=%v", count, err)
				}
			} else if err == nil {
				t.Fatalf("%s stream incorrectly approved %d frames", mode, count)
			}
		})
	}
}

func TestClipStreamRetainsSecondOpinion(t *testing.T) {
	judge := &fixedJudge{judgement: AgeJudgement{ApparentAge: 40, Confidence: "high"}}
	gate := NewGate(TierPublic, nil)
	gate.SetMinorReviewer(NewSecondOpinionReviewer(clipStreamTestReviewer("unassessable"), judge))
	count, err := gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error { return visit([]byte("frame")) })
	if err != nil || count != 1 || judge.calls != 1 {
		t.Fatalf("count=%d calls=%d err=%v", count, judge.calls, err)
	}
}

func TestClipStreamRejectsSuccessfulResponseFromCrashedWorker(t *testing.T) {
	gate := NewGate(TierPublic, nil)
	gate.SetMinorReviewer(clipStreamTestReviewer("exitafter"))
	_, err := gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error { return visit([]byte("frame")) })
	if err == nil {
		t.Fatal("accepted a verdict from a crashed worker")
	}
}

func TestClipStreamCancellationStopsWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	gate := NewGate(TierPublic, nil)
	gate.SetMinorReviewer(clipStreamTestReviewer("stall"))
	_, err := gate.ReviewClip(ctx, "video_edit", func(visit func([]byte) error) error { return visit([]byte("frame")) })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation err=%v", err)
	}
}

func TestReadBoundedLineRejectsOversizedAndTruncatedOutput(t *testing.T) {
	for _, input := range []string{strings.Repeat("a", 20) + "\n", "partial"} {
		if _, err := readBoundedLine(bufio.NewReader(strings.NewReader(input)), 10); err == nil {
			t.Fatal("invalid line accepted")
		}
	}
}
