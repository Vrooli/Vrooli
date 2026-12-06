// Package drafts owns recoverable local compose buffers, not provider drafts.
package drafts

import (
	"context"
	"errors"
)

var ErrConflict = errors.New("draft missing, stale, inaccessible or incompatible")
var ErrInvalid = errors.New("invalid draft")

type Scope struct{ OwnerSubject, AccountID string }
type Content struct {
	Sender   string   `json:"sender"`
	To       []string `json:"to"`
	Cc       []string `json:"cc"`
	Bcc      []string `json:"bcc"`
	Subject  string   `json:"subject"`
	TextBody string   `json:"text_body"`
	HTMLBody string   `json:"html_body"`
	// References are account-scoped attachment identities, never file paths.
	AttachmentRefs       []string `json:"attachment_refs"`
	AttachmentContentIDs []string `json:"attachment_content_ids,omitempty"`
	ThreadID             string   `json:"thread_id,omitempty"`
	InReplyTo            string   `json:"in_reply_to,omitempty"`
	References           []string `json:"references,omitempty"`
}
type Draft struct {
	ID            string
	Scope         Scope
	Revision      int64
	Content       Content
	Discarded     bool
	UpdatedUnixMS int64
}

// Cursor orders by last update and ID, both descending. Concurrent edits may
// move rows between pages, so clients can refresh after a pagination session.
type Cursor struct {
	UpdatedUnixMS int64
	ID            string
}
type Page struct {
	Drafts []Draft
	Next   *Cursor
}

// Repository methods require scope already derived and authorized by the
// service boundary. Changing accounts is a separate action; Save cannot do so.
type Repository interface {
	Create(context.Context, Scope, string, Content) (Draft, error)
	Get(context.Context, Scope, string) (Draft, error)
	List(context.Context, Scope, bool, int, *Cursor) (Page, error)
	Save(context.Context, Scope, string, int64, Content) (Draft, error)
	Assign(context.Context, string, string, int64, string) (Draft, error)
	SetDiscarded(context.Context, Scope, string, int64, bool) (Draft, error)
}
