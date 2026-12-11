package drafts

import (
	"context"
	"database/sql"
	"errors"
)

func (r *SQLRepository) PutAttachment(ctx context.Context, scope Scope, item Attachment, key string) error {
	if !validAttachmentScope(scope) || len(item.Ref) != 64 || key == "" {
		return ErrAttachmentUnavailable
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO mail_draft_attachments (owner_subject,account_id,ref,filename,media_type,sha256,size_bytes,blob_key) VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(owner_subject,account_id,ref) DO NOTHING`, scope.OwnerSubject, scope.AccountID, item.Ref, item.Filename, item.MediaType, item.SHA256, item.SizeBytes, key)
	if err != nil {
		return err
	}
	got, gotKey, err := r.GetAttachment(ctx, scope, item.Ref)
	if err != nil || got != item || gotKey != key {
		return ErrAttachmentUnavailable
	}
	return nil
}

func (r *SQLRepository) GetAttachment(ctx context.Context, scope Scope, ref string) (Attachment, string, error) {
	if !validAttachmentScope(scope) || len(ref) != 64 {
		return Attachment{}, "", ErrAttachmentUnavailable
	}
	item := Attachment{Ref: ref}
	var key string
	err := r.db.QueryRowContext(ctx, `SELECT filename,media_type,sha256,size_bytes,blob_key FROM mail_draft_attachments WHERE owner_subject=? AND account_id=? AND ref=?`, scope.OwnerSubject, scope.AccountID, ref).Scan(&item.Filename, &item.MediaType, &item.SHA256, &item.SizeBytes, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return Attachment{}, "", ErrAttachmentUnavailable
	}
	return item, key, err
}
