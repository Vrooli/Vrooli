package drafts

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (r *SQLRepository) List(ctx context.Context, scope Scope, includeDiscarded bool, limit int, cursor *Cursor) (Page, error) {
	if strings.TrimSpace(scope.OwnerSubject) == "" || limit < 1 || limit > 50 || (cursor != nil && (cursor.UpdatedUnixMS <= 0 || strings.TrimSpace(cursor.ID) == "")) {
		return Page{}, ErrInvalid
	}
	include := 0
	if includeDiscarded {
		include = 1
	}
	before := int64(0)
	id := ""
	if cursor != nil {
		before = cursor.UpdatedUnixMS
		id = cursor.ID
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,revision,content,discarded,updated_unix_ms FROM mail_drafts WHERE owner_subject=? AND account_id=? AND (discarded=0 OR ?=1) AND (?=0 OR updated_unix_ms<? OR (updated_unix_ms=? AND id<?)) ORDER BY updated_unix_ms DESC,id DESC LIMIT ?`, scope.OwnerSubject, scope.AccountID, include, before, before, before, id, limit+1)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{Drafts: make([]Draft, 0, limit)}
	for rows.Next() {
		var d Draft
		var data []byte
		var discarded int
		d.Scope = scope
		if err = rows.Scan(&d.ID, &d.Revision, &data, &discarded, &d.UpdatedUnixMS); err != nil {
			return Page{}, err
		}
		if len(page.Drafts) == limit {
			last := page.Drafts[len(page.Drafts)-1]
			page.Next = &Cursor{UpdatedUnixMS: last.UpdatedUnixMS, ID: last.ID}
			break
		}
		if err = json.Unmarshal(data, &d.Content); err != nil {
			return Page{}, err
		}
		d.Discarded = discarded == 1
		page.Drafts = append(page.Drafts, d)
	}
	if err = rows.Err(); err != nil {
		return Page{}, err
	}
	return page, nil
}

type SQLRepository struct {
	db  DB
	now func() time.Time
}

func NewSQLRepository(db DB) *SQLRepository { return &SQLRepository{db: db, now: time.Now} }
func encode(content Content) ([]byte, error) {
	if len(content.AttachmentContentIDs) != 0 && len(content.AttachmentContentIDs) != len(content.AttachmentRefs) {
		return nil, ErrInvalid
	}
	for _, id := range content.AttachmentContentIDs {
		if !utf8.ValidString(id) || len(id) > 254 || strings.ContainsAny(id, "\r\n\x00") {
			return nil, ErrInvalid
		}
	}
	for _, v := range append(append(append(append(append([]string{content.Sender, content.Subject, content.TextBody, content.HTMLBody, content.ThreadID, content.InReplyTo}, content.To...), content.Cc...), content.Bcc...), content.AttachmentRefs...), content.References...) {
		if !utf8.ValidString(v) {
			return nil, ErrInvalid
		}
	}
	data, err := json.Marshal(content)
	if err != nil || len(data) > 1<<20 {
		return nil, ErrInvalid
	}
	return data, nil
}
func valid(scope Scope, id string) bool {
	return strings.TrimSpace(scope.OwnerSubject) != "" && strings.TrimSpace(id) != ""
}
func (r *SQLRepository) Create(ctx context.Context, scope Scope, id string, content Content) (Draft, error) {
	if !valid(scope, id) {
		return Draft{}, ErrInvalid
	}
	data, err := encode(content)
	if err != nil {
		return Draft{}, err
	}
	if scope.AccountID == "" && len(content.AttachmentRefs) > 0 {
		return Draft{}, ErrInvalid
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO mail_drafts (id,owner_subject,account_id,revision,content,updated_unix_ms) VALUES (?,?,?,1,?,?) ON CONFLICT(id) DO NOTHING`, id, scope.OwnerSubject, scope.AccountID, data, r.now().UnixMilli())
	if err != nil {
		return Draft{}, err
	}
	// A lost receipt may be retried with the same ID and original terms. Never
	// return a different owner's draft, changed content, or a later revision as
	// the receipt for this create. Concurrent inserts converge on one row.
	draft, err := r.Get(ctx, scope, id)
	if err != nil {
		return Draft{}, err
	}
	stored, err := encode(draft.Content)
	if err != nil || draft.Revision != 1 || draft.Discarded || !bytes.Equal(stored, data) {
		return Draft{}, ErrConflict
	}
	return draft, nil
}
func (r *SQLRepository) Get(ctx context.Context, scope Scope, id string) (Draft, error) {
	if !valid(scope, id) {
		return Draft{}, ErrInvalid
	}
	d := Draft{ID: id, Scope: scope}
	var data []byte
	var discarded int
	err := r.db.QueryRowContext(ctx, `SELECT revision,content,discarded,updated_unix_ms FROM mail_drafts WHERE id=? AND owner_subject=? AND account_id=?`, id, scope.OwnerSubject, scope.AccountID).Scan(&d.Revision, &data, &discarded, &d.UpdatedUnixMS)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrConflict
	}
	if err != nil {
		return Draft{}, err
	}
	if err = json.Unmarshal(data, &d.Content); err != nil {
		return Draft{}, err
	}
	d.Discarded = discarded == 1
	return d, nil
}
func (r *SQLRepository) Save(ctx context.Context, scope Scope, id string, revision int64, content Content) (Draft, error) {
	if !valid(scope, id) || revision < 1 || (scope.AccountID == "" && len(content.AttachmentRefs) > 0) {
		return Draft{}, ErrInvalid
	}
	data, err := encode(content)
	if err != nil {
		return Draft{}, err
	}
	updated := r.now().UnixMilli()
	result, err := r.db.ExecContext(ctx, `UPDATE mail_drafts SET content=?,revision=revision+1,updated_unix_ms=? WHERE id=? AND owner_subject=? AND account_id=? AND revision=? AND discarded=0`, data, updated, id, scope.OwnerSubject, scope.AccountID, revision)
	if err = changed(result, err); err != nil {
		return Draft{}, err
	}
	// A later editor may write immediately after the update. Return the terms
	// this statement committed, not a second read of a potentially newer row.
	return Draft{ID: id, Scope: scope, Revision: revision + 1, Content: content, UpdatedUnixMS: updated}, nil
}

// Assign moves only an unassigned buffer to an explicitly authorized account.
// Account-to-account changes require a separate re-scoping workflow that
// revalidates attachments and permissions; none is implied here.
func (r *SQLRepository) Assign(ctx context.Context, owner, id string, revision int64, accountID string) (Draft, error) {
	if !valid(Scope{OwnerSubject: owner}, id) || strings.TrimSpace(accountID) == "" || revision < 1 {
		return Draft{}, ErrInvalid
	}
	result, err := r.db.ExecContext(ctx, `UPDATE mail_drafts SET account_id=?, revision=revision+1,updated_unix_ms=? WHERE id=? AND owner_subject=? AND account_id='' AND revision=? AND discarded=0`, accountID, r.now().UnixMilli(), id, owner, revision)
	if err = changed(result, err); err != nil {
		return Draft{}, err
	}
	return r.Get(ctx, Scope{OwnerSubject: owner, AccountID: accountID}, id)
}
func (r *SQLRepository) SetDiscarded(ctx context.Context, scope Scope, id string, revision int64, discarded bool) (Draft, error) {
	if !valid(scope, id) || revision < 1 {
		return Draft{}, ErrInvalid
	}
	flag := 0
	if discarded {
		flag = 1
	}
	result, err := r.db.ExecContext(ctx, `UPDATE mail_drafts SET discarded=?,revision=revision+1,updated_unix_ms=? WHERE id=? AND owner_subject=? AND account_id=? AND revision=? AND discarded<>?`, flag, r.now().UnixMilli(), id, scope.OwnerSubject, scope.AccountID, revision, flag)
	if err = changed(result, err); err != nil {
		return Draft{}, err
	}
	return r.Get(ctx, scope, id)
}
func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}
