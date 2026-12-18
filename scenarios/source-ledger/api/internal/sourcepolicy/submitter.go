package sourcepolicy

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"github.com/vrooli/api-core/identity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
)

type Submitter struct {
	PrincipalID, Subject, Kind, Source, Issuer, Realm string
}

func SubmitterFromContext(ctx context.Context, localOwner string) Submitter {
	p, ok := identity.PrincipalFromContext(ctx)
	if ok && p.IsVerified() && p.Source != identity.SourceUIFailOpen && p.Source != identity.SourcePersonalLocal {
		w := Submitter{Subject: p.Subject, Kind: string(p.Kind), Source: string(p.Source), Issuer: p.Issuer, Realm: p.Realm}
		// Include the identity namespace in the stable public identifier.
		// A subject issued by one provider cannot impersonate another's.
		key, _ := json.Marshal([5]string{w.Source, w.Issuer, w.Realm, w.Kind, w.Subject})
		digest := sha256.Sum256(key)
		w.PrincipalID = "principal:sha256:" + hex.EncodeToString(digest[:])
		return w
	}
	if localOwner != "" {
		return Submitter{PrincipalID: localOwner, Subject: localOwner, Kind: string(identity.ActorHuman), Source: string(identity.SourcePersonalLocal)}
	}
	return Submitter{}
}

func (w Submitter) Proto() *sharedv1.Submitter {
	if w.PrincipalID == "" {
		return nil
	}
	return &sharedv1.Submitter{PrincipalId: w.PrincipalID, Subject: w.Subject, ActorKind: w.Kind,
		IdentitySource: w.Source, Issuer: w.Issuer, Realm: w.Realm}
}

func storeSubmitter(ctx context.Context, tx *sql.Tx, id string, w Submitter) error {
	if w.PrincipalID == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO journal_submitters
(entry_id,principal_id,subject,actor_kind,identity_source,issuer,realm) VALUES (?,?,?,?,?,?,?)`,
		id, w.PrincipalID, w.Subject, w.Kind, w.Source, w.Issuer, w.Realm)
	return err
}

const (
	SubmitterFields = `COALESCE(w.principal_id,''),COALESCE(w.subject,''),COALESCE(w.actor_kind,''),COALESCE(w.identity_source,''),COALESCE(w.issuer,''),COALESCE(w.realm,'')`
	SubmitterJoin   = ` LEFT JOIN journal_submitters w ON w.entry_id=e.id `
)

func (w *Submitter) Destinations() []any {
	return []any{&w.PrincipalID, &w.Subject, &w.Kind, &w.Source, &w.Issuer, &w.Realm}
}
