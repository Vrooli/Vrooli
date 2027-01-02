package main

import (
	"context"
	"errors"
	"testing"
)

func TestApprovalPromptSeparatesSessionAndRememberedConsent(t *testing.T) {
	for _, rememberable := range []bool{false, true} {
		prompt := approvalPromptFor(rememberable)
		choices := prompt.choices()
		if prompt.Default != approvalDeny {
			t.Fatalf("rememberable=%v default=%v, want deny", rememberable, prompt.Default)
		}
		if choices[0] != approvalSession {
			t.Fatalf("rememberable=%v first affirmative=%v, want session", rememberable, choices[0])
		}
		if choices[len(choices)-1] != approvalDeny {
			t.Fatalf("rememberable=%v last choice=%v, want deny", rememberable, choices[len(choices)-1])
		}
		if prompt.label(approvalSession) == "" || prompt.label(approvalDeny) == "" {
			t.Fatalf("rememberable=%v missing unambiguous labels", rememberable)
		}
		if rememberable {
			if choices[1] != approvalRemember || prompt.label(approvalRemember) == "" {
				t.Fatalf("remembered choice missing from %v", choices)
			}
		} else if prompt.Remember != "" || len(choices) != 2 {
			t.Fatalf("unrememberable prompt offered remember: %v", choices)
		}
	}
}

func TestApprovalNeverSavesBeforeExplicitRememberedChoice(t *testing.T) {
	for _, tc := range []struct {
		name     string
		choice   approvalChoice
		askErr   error
		ctx      context.Context
		wantErr  error
		remember int
	}{
		{name: "session", choice: approvalSession, ctx: context.Background()},
		{name: "deny", choice: approvalDeny, ctx: context.Background(), wantErr: errApprovalDenied},
		{name: "close", choice: approvalDeny, askErr: errors.New("closed"), ctx: context.Background(), wantErr: errApprovalDenied},
		{name: "dialog error", choice: approvalRemember, askErr: errors.New("dialog failed"), ctx: context.Background(), wantErr: errApprovalDenied},
		{name: "already canceled", choice: approvalRemember, ctx: canceledContext(), wantErr: context.Canceled},
		{name: "remember", choice: approvalRemember, ctx: context.Background(), remember: 1},
		{name: "remember save failure", choice: approvalRemember, ctx: context.Background(), remember: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remembered := 0
			err := approveDecision(tc.ctx, approvalRequest{
				Rememberable: true,
				Ask: func(context.Context, approvalPrompt) (approvalChoice, error) {
					return tc.choice, tc.askErr
				},
				Remember: func() error {
					remembered++
					if tc.name == "remember save failure" {
						return errors.New("registry unavailable")
					}
					return nil
				},
			})
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("error=%v, want %v", err, tc.wantErr)
			}
			if remembered != tc.remember {
				t.Fatalf("remember calls=%d, want %d", remembered, tc.remember)
			}
		})
	}
}

func TestApprovalRejectsRememberedChoiceWithoutPairing(t *testing.T) {
	remembered := 0
	err := approveDecision(context.Background(), approvalRequest{
		Ask: func(context.Context, approvalPrompt) (approvalChoice, error) {
			return approvalRemember, nil
		},
		Remember: func() error {
			remembered++
			return nil
		},
	})
	if !errors.Is(err, errApprovalDenied) || remembered != 0 {
		t.Fatalf("error=%v remember calls=%d", err, remembered)
	}
}

func TestApprovalCancellationDuringPromptNeverSaves(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	remembered := 0
	err := approveDecision(ctx, approvalRequest{
		Rememberable: true,
		Ask: func(context.Context, approvalPrompt) (approvalChoice, error) {
			cancel()
			return approvalRemember, nil
		},
		Remember: func() error {
			remembered++
			return nil
		},
	})
	if !errors.Is(err, context.Canceled) || remembered != 0 {
		t.Fatalf("error=%v remember calls=%d", err, remembered)
	}
}

func TestApprovalAlreadyAllowedSkipsPromptAndStateChange(t *testing.T) {
	asked, remembered := 0, 0
	err := approveDecision(context.Background(), approvalRequest{
		Managed:        true,
		AlreadyAllowed: true,
		Rememberable:   true,
		Ask: func(context.Context, approvalPrompt) (approvalChoice, error) {
			asked++
			return approvalRemember, nil
		},
		Remember: func() error {
			remembered++
			return nil
		},
	})
	if err != nil || asked != 0 || remembered != 0 {
		t.Fatalf("error=%v asked=%d remembered=%d", err, asked, remembered)
	}
}

func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
