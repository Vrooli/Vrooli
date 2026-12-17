package expiry

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/ownership"
	"compute-manager/internal/provision"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hub "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
)

const reminderWindow = 30 * time.Minute

// Reminders runs independently of cleanup. Hub owns durable idempotency,
// expiry and delivery preferences. The local cache only suppresses repeat RPCs.
type Reminders struct {
	db       *sql.DB
	owner    string
	auth     func(context.Context) (string, error)
	resolve  func(context.Context) (string, error)
	client   *http.Client
	now      func() time.Time
	accepted map[string]time.Time
}

func NewReminders(db *sql.DB, owner string, auth func(context.Context) (string, error)) *Reminders {
	return &Reminders{db: db, owner: owner, auth: auth, now: time.Now, accepted: map[string]time.Time{},
		resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
		},
		client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (r *Reminders) Run(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for ctx.Err() == nil {
		if err := r.check(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("cleanup reminder unavailable; will retry while eligible")
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

const eligibleRentals = `FROM instances i
 JOIN instance_intents t ON t.idempotency_key=i.spend_idempotency_key AND t.instance_id=i.id
 AND t.requested_by=i.tenant AND t.provider=i.provider AND t.state='fulfilled'
 WHERE i.tenant=? AND i.state='INSTANCE_STATE_RUNNING' AND i.expires_at<>''`

type reminder struct {
	key, instance, expiry string
	deadline              time.Time
}

func (r *Reminders) check(ctx context.Context) error {
	if r.owner == "" || r.owner != strings.TrimSpace(r.owner) || r.owner == ownership.DeploymentManager {
		return errors.New("invalid cleanup reminder owner")
	}
	now := r.now()
	for key, due := range r.accepted {
		if !due.After(now) {
			delete(r.accepted, key)
		}
	}
	// A rental may need cleanup even when Bridge enrollment never completed.
	rows, err := r.db.QueryContext(ctx, `SELECT i.id,i.provider,i.expires_at `+eligibleRentals, r.owner)
	if err != nil {
		return err
	}
	defer rows.Close()
	var pending []reminder
	for rows.Next() {
		var id, provider, expiry string
		if err := rows.Scan(&id, &provider, &expiry); err != nil {
			return err
		}
		due, err := time.Parse(time.RFC3339Nano, expiry)
		if err != nil || !provision.DirectCloud(provider) || !due.After(now) || due.Sub(now) > reminderWindow {
			continue
		}
		key := fmt.Sprintf("cleanup-%x", sha256.Sum256([]byte(r.owner+"\x00"+id+"\x00"+due.UTC().Format(time.RFC3339Nano))))
		if _, ok := r.accepted[key]; !ok {
			pending = append(pending, reminder{key, id, expiry, due.UTC()})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(provenance.WithoutCallerIdentity(ctx), 15*time.Second)
	defer cancel()
	auth, err := r.auth(ctx)
	if err != nil || auth == "" {
		return errors.New("sender unavailable")
	}
	base, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	client := hub.NewNotificationsServiceClient(r.client, strings.TrimRight(base, "/"))
	var failures []error
	for _, item := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := r.send(ctx, client, auth, item); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (r *Reminders) send(ctx context.Context, client hub.NotificationsServiceClient, auth string, item reminder) error {
	// Recheck after credential resolution and any earlier deliveries.
	var current bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 `+eligibleRentals+` AND i.id=? AND i.expires_at=?)`, r.owner, item.instance, item.expiry).Scan(&current); err != nil {
		return err
	}
	if !current || !item.deadline.After(r.now()) {
		return nil
	}
	req := connect.NewRequest(&v1.SendScopedRequest{
		ExpectedRecipient: r.owner, Category: "rental-cleanup", ExpiresAt: item.deadline.Format(time.RFC3339Nano),
		Notice: &v1.SendRequest{
			Title:            "Rental cleanup approaching",
			Body:             "Cleanup scheduled for " + item.deadline.Format("02 Jan 2006 15:04:05 UTC") + ". Save results and check the latest deadline in Compute Manager. Confirm provider release before assuming billing has stopped.",
			SensitivityLabel: "private", IdempotencyKey: item.key,
		},
	})
	req.Header().Set("Authorization", auth)
	response, err := client.SendScoped(ctx, req)
	if err != nil {
		return err
	}
	n := response.Msg.GetNotification()
	if n.GetRequestedBy() != r.owner || n.GetId() == "" || n.GetIdempotencyKey() != "compute-manager/scoped/"+item.key {
		return errors.New("invalid reminder receipt")
	}
	r.accepted[item.key] = item.deadline
	return nil
}
