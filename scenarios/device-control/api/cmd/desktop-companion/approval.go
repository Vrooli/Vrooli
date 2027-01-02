package main

import (
	"context"
	"errors"
	"log"
)

// approvalChoice is the user's explicit consent decision. Deny is the zero
// value so an unknown, closed or failed dialog can never grant sharing.
type approvalChoice uint8

const (
	approvalDeny approvalChoice = iota
	approvalSession
	approvalRemember
)

var errApprovalDenied = errors.New("desktop sharing was not approved")

type approvalPrompt struct {
	Title       string
	Message     string
	Default     approvalChoice
	SessionText string
	Remember    string
	DenyText    string
}

// approvalPromptFor separates session-only sharing from remembered consent.
// Session-only is always the first affirmative; remembering is offered only
// when the pairing can be saved for future connections.
func approvalPromptFor(rememberable bool) approvalPrompt {
	prompt := approvalPrompt{
		Title:       "Vrooli Device Control",
		Default:     approvalDeny,
		SessionText: "Allow this session only",
		DenyText:    "Don't allow",
	}
	prompt.Message = "Allow your paired computer to see and control your main screen?\n\n" +
		"Anything visible on this screen, including private information, will be shared. Close the companion window to end this session."
	if rememberable {
		prompt.Remember = "Always allow for this pairing"
		prompt.Message += "\n\nIf you always allow access, this computer can reconnect while your desktop is unlocked. Choose Stop sharing in Vrooli to forget that permission."
	}
	return prompt
}

// choices returns the dialog order. The first affirmative is session-only,
// explicit remembered consent follows only when available, and deny is last
// and is also the default. The platform dialog must present these labels.
func (p approvalPrompt) choices() []approvalChoice {
	if p.Remember != "" {
		return []approvalChoice{approvalSession, approvalRemember, approvalDeny}
	}
	return []approvalChoice{approvalSession, approvalDeny}
}

func (p approvalPrompt) label(choice approvalChoice) string {
	switch choice {
	case approvalSession:
		return p.SessionText
	case approvalRemember:
		return p.Remember
	default:
		return p.DenyText
	}
}

type approvalRequest struct {
	Managed        bool
	AlreadyAllowed bool
	Rememberable   bool
	Ask            func(context.Context, approvalPrompt) (approvalChoice, error)
	Remember       func() error
}

// approveDecision owns consent and persistence ordering for every platform:
// no prompt or state change when already allowed; no state change before an
// explicit remembered choice; cancellation and denial never save approval.
func approveDecision(ctx context.Context, req approvalRequest) error {
	if req.Managed && req.AlreadyAllowed {
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	prompt := approvalPromptFor(req.Rememberable)
	choice, err := req.Ask(ctx, prompt)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return errApprovalDenied
	}
	switch choice {
	case approvalSession:
		return nil
	case approvalRemember:
		if !req.Rememberable {
			return errApprovalDenied
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if req.Remember != nil {
			if err := req.Remember(); err != nil {
				log.Print("Could not save approval. Sharing only for this session.")
			}
		}
		return ctx.Err()
	default:
		return errApprovalDenied
	}
}
