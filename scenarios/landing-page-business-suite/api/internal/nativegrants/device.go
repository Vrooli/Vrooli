package nativegrants

// Device sign-in (RFC 8628): a computer asks for a short code, its person
// approves that code on the website from any device, and the computer collects
// its own customer session. Only hashes of both codes are stored.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"math/big"
	"strings"
	"time"
	"unicode"
)

const (
	// DeviceLifetime is how long a code can be approved and collected.
	DeviceLifetime = 10 * time.Minute
	// DeviceInterval is the least time between two asks; each early ask adds it
	// again.
	DeviceInterval = 5 * time.Second

	// userCodeLetters has no vowels, so no words form, and no look-alikes.
	userCodeLetters = "BCDFGHJKLMNPQRSTVWXZ"
	userCodeLength  = 8
	computerNameMax = 64
)

// ErrPending means nobody has answered yet, ErrDenied that they said no.
// A used, expired or unknown code is ErrRejected.
var (
	ErrPending = errors.New("device sign-in waiting for approval")
	ErrDenied  = errors.New("device sign-in declined")
)

// DeviceStart is what the asking computer receives. Code is shown to the
// person; Secret stays on the computer.
type DeviceStart struct {
	Secret    string
	Code      string
	ExpiresAt time.Time
}

// DeviceRequest is what the approval page shows: who asks, and from where.
type DeviceRequest struct {
	Computer, Address, Country string
	ExpiresAt                  time.Time
}

// ComputerName keeps a name short and printable. It is the computer's own
// claim, so the page says so.
func ComputerName(raw string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, raw))
	if runes := []rune(name); len(runes) > computerNameMax {
		name = strings.TrimSpace(string(runes[:computerNameMax]))
	}
	if name == "" {
		return "A computer"
	}
	return name
}

// userCode reads a typed code however it was spaced or cased.
func userCode(typed string) (string, bool) {
	code := strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, typed)
	return code, len(code) == userCodeLength && strings.Trim(code, userCodeLetters) == ""
}

func newUserCode() (string, error) {
	code := make([]byte, userCodeLength)
	for i := range code {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(userCodeLetters))))
		if err != nil {
			return "", err
		}
		code[i] = userCodeLetters[n.Int64()]
	}
	return string(code), nil
}

func (r *Repository) BeginDevice(ctx context.Context, computer, address, country string) (DeviceStart, error) {
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return DeviceStart{}, err
	}
	code, err := newUserCode()
	if err != nil {
		return DeviceStart{}, err
	}
	start := DeviceStart{Secret: base64.RawURLEncoding.EncodeToString(nonce[:]), Code: code[:4] + "-" + code[4:]}
	err = r.db.QueryRowContext(ctx, `INSERT INTO device_sign_ins
 (device_hash,user_hash,computer,address,country,expires_at,poll_after,interval_seconds,status)
 VALUES ($1,$2,$3,$4,$5,clock_timestamp()+make_interval(secs=>$6),clock_timestamp(),$7,'pending')
 RETURNING expires_at`, hashCode(start.Secret), hashCode(code), ComputerName(computer), address, country,
		DeviceLifetime.Seconds(), int(DeviceInterval.Seconds())).Scan(&start.ExpiresAt)
	if err != nil {
		return DeviceStart{}, err
	}
	return start, nil
}

// ReviewDevice is for the signed-in approval page only.
func (r *Repository) ReviewDevice(ctx context.Context, typed string) (DeviceRequest, error) {
	code, ok := userCode(typed)
	if !ok {
		return DeviceRequest{}, ErrRejected
	}
	var req DeviceRequest
	err := r.db.QueryRowContext(ctx, `SELECT computer,address,country,expires_at FROM device_sign_ins
 WHERE user_hash=$1 AND status='pending' AND expires_at>clock_timestamp()`, hashCode(code)).Scan(&req.Computer, &req.Address, &req.Country, &req.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceRequest{}, ErrRejected
	}
	return req, err
}

// DecideDevice requires a live interactive website session. The first answer
// stands.
func (r *Repository) DecideDevice(ctx context.Context, typed, subject, sessionID string, approve bool) error {
	code, ok := userCode(typed)
	if !ok || subject == "" || sessionID == "" {
		return ErrRejected
	}
	var status string
	err := r.db.QueryRowContext(ctx, `UPDATE device_sign_ins SET
 status=CASE WHEN $2 THEN 'approved' ELSE 'denied' END,
 consent_session_id=CASE WHEN $2 THEN $4::uuid ELSE NULL END
 WHERE user_hash=$1 AND status='pending' AND expires_at>clock_timestamp()
 AND EXISTS (SELECT 1 FROM user_sessions WHERE id=$4 AND user_id=$3 AND `+liveConsent+`)
 RETURNING status`, hashCode(code), approve, subject, sessionID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRejected
	}
	return err
}

// PollDevice gives the approved computer its session, once.
func (r *Repository) PollDevice(ctx context.Context, secret string) (HostedSession, error) {
	db, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok || len(secret) != 43 {
		return HostedSession{}, ErrRejected
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return HostedSession{}, err
	}
	defer tx.Rollback()
	hash := hashCode(secret)
	var computer, status, consent string
	var early bool
	err = tx.QueryRowContext(ctx, `SELECT computer,status,COALESCE(consent_session_id::text,''),poll_after>clock_timestamp()
 FROM device_sign_ins WHERE device_hash=$1 AND expires_at>clock_timestamp() AND status<>'consumed' FOR UPDATE`, hash).Scan(&computer, &status, &consent, &early)
	if errors.Is(err, sql.ErrNoRows) {
		return HostedSession{}, ErrRejected
	}
	if err != nil {
		return HostedSession{}, err
	}
	wait := 0
	if early {
		wait = int(DeviceInterval.Seconds())
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_sign_ins SET interval_seconds=interval_seconds+$2,
 poll_after=clock_timestamp()+make_interval(secs=>interval_seconds+$2) WHERE device_hash=$1`, hash, wait); err != nil {
		return HostedSession{}, err
	}
	var session HostedSession
	var answer error
	switch {
	case early:
		answer = ErrPollTooSoon
	case status == "pending":
		answer = ErrPending
	case status == "denied":
		answer = ErrDenied
	default:
		var subject string
		err = tx.QueryRowContext(ctx, "SELECT user_id FROM user_sessions WHERE id=$1 AND "+liveConsent+" FOR SHARE", consent).Scan(&subject)
		if errors.Is(err, sql.ErrNoRows) {
			return HostedSession{}, ErrRejected
		}
		if err != nil {
			return HostedSession{}, err
		}
		if err := r.connectSession(ctx, tx, computer, subject, consent, &session); err != nil {
			return HostedSession{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE device_sign_ins SET status='consumed' WHERE device_hash=$1`, hash); err != nil {
			return HostedSession{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return HostedSession{}, err
	}
	return session, answer
}

func (r *Repository) PurgeExpiredDevices(ctx context.Context) (int64, error) {
	result, err := r.db.ExecContext(ctx, "DELETE FROM device_sign_ins WHERE expires_at<=NOW()")
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
