package control

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
)

const routedGuestMetadataTimeout = 5 * time.Second

// storedRoutedGuest is the durable control-plane metadata for one synthetic
// routed Android guest. The Bridge reach token is never stored here; it lives
// in the credential authority under a digest identity derived from ReachID.
type storedRoutedGuest struct {
	ReachID   string
	NodeID    string
	Actor     string
	Serial    string
	Name      string
	Model     string
	Owner     string
	PoolKey   string
	Studio    bool
	ExpiresAt time.Time
	Binding   *DeviceTargetRunBinding
	Plan      substrate.LaunchPlan
	CreatedAt time.Time
	Invalid   bool
}

func (s *Service) markRemoteGuestActive(reachID string) {
	if s == nil || strings.TrimSpace(reachID) == "" {
		return
	}
	s.remoteGuestMu.Lock()
	if s.remoteGuests == nil {
		s.remoteGuests = map[string]struct{}{}
	}
	s.remoteGuests[reachID] = struct{}{}
	s.remoteGuestMu.Unlock()
}

func (s *Service) clearRemoteGuestActive(reachID string) {
	if s == nil {
		return
	}
	s.remoteGuestMu.Lock()
	delete(s.remoteGuests, reachID)
	s.remoteGuestMu.Unlock()
}

func (s *Service) remoteGuestActive(reachID string) bool {
	if s == nil {
		return false
	}
	s.remoteGuestMu.Lock()
	defer s.remoteGuestMu.Unlock()
	_, active := s.remoteGuests[reachID]
	return active
}

func (s *Service) persistRemoteGuest(ctx context.Context, row storedRoutedGuest, token string) error {
	if s == nil || s.db == nil || s.auth == nil {
		return nil
	}
	if strings.TrimSpace(row.ReachID) == "" || strings.TrimSpace(token) == "" {
		return fmt.Errorf("routed guest persistence requires a reach id and token")
	}
	if err := s.auth.SaveRoutedGuestReachToken(ctx, row.ReachID, token); err != nil {
		return fmt.Errorf("store routed guest reach token: %w", err)
	}
	planJSON, err := json.Marshal(row.Plan)
	if err != nil {
		_ = s.auth.DeleteRoutedGuestReachToken(context.Background(), row.ReachID)
		return fmt.Errorf("encode routed guest plan: %w", err)
	}
	bindingJSON := ""
	if row.Binding != nil {
		raw, marshalErr := json.Marshal(row.Binding)
		if marshalErr != nil {
			_ = s.auth.DeleteRoutedGuestReachToken(context.Background(), row.ReachID)
			return fmt.Errorf("encode routed guest binding: %w", marshalErr)
		}
		bindingJSON = string(raw)
	}
	studio := 0
	if row.Studio {
		studio = 1
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO device_control_routed_guests
 (reach_id,node_id,actor,device_serial,device_name,device_model,owner,pool_key,studio,expires_at,binding_json,plan_json,created_at)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT(reach_id) DO UPDATE SET
 node_id=excluded.node_id,actor=excluded.actor,device_serial=excluded.device_serial,
 device_name=excluded.device_name,device_model=excluded.device_model,owner=excluded.owner,
 pool_key=excluded.pool_key,studio=excluded.studio,expires_at=excluded.expires_at,
 binding_json=excluded.binding_json,plan_json=excluded.plan_json,created_at=excluded.created_at`,
		row.ReachID, row.NodeID, row.Actor, row.Serial, row.Name, row.Model, row.Owner,
		row.PoolKey, studio, row.ExpiresAt.UTC().Format(time.RFC3339Nano), bindingJSON, string(planJSON),
		row.CreatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		_ = s.auth.DeleteRoutedGuestReachToken(context.Background(), row.ReachID)
		return fmt.Errorf("store routed guest metadata: %w", err)
	}
	return nil
}

func (s *Service) persistRemoteGuestBinding(ctx context.Context, reachID string, binding DeviceTargetRunBinding) error {
	if s == nil || s.db == nil {
		return nil
	}
	reachID = strings.TrimSpace(reachID)
	if reachID == "" {
		return nil
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return fmt.Errorf("encode routed guest binding: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE device_control_routed_guests SET binding_json=? WHERE reach_id=?`, string(raw), reachID)
	if err != nil {
		return fmt.Errorf("store routed guest binding: %w", err)
	}
	return nil
}

func (s *Service) deleteStoredRemoteGuest(ctx context.Context, reachID string) {
	if s == nil {
		return
	}
	reachID = strings.TrimSpace(reachID)
	if reachID == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), routedGuestMetadataTimeout)
	defer cancel()
	if s.db != nil {
		if _, err := s.db.ExecContext(cleanupCtx, `DELETE FROM device_control_routed_guests WHERE reach_id=?`, reachID); err != nil {
			log.Printf("delete routed guest metadata %s: %v", reachID, err)
		}
	}
	if s.auth != nil {
		if err := s.auth.DeleteRoutedGuestReachToken(cleanupCtx, reachID); err != nil {
			log.Printf("delete routed guest reach token %s: %v", reachID, err)
		}
	}
}

func (s *Service) loadStoredRoutedGuests(ctx context.Context) ([]storedRoutedGuest, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT reach_id,node_id,actor,device_serial,device_name,device_model,
 owner,pool_key,studio,expires_at,binding_json,plan_json,created_at FROM device_control_routed_guests`)
	if err != nil {
		return nil, fmt.Errorf("load routed guest metadata: %w", err)
	}
	defer rows.Close()
	var out []storedRoutedGuest
	for rows.Next() {
		var row storedRoutedGuest
		var studio int
		var expires, bindingJSON, planJSON, created string
		if err := rows.Scan(&row.ReachID, &row.NodeID, &row.Actor, &row.Serial, &row.Name, &row.Model,
			&row.Owner, &row.PoolKey, &studio, &expires, &bindingJSON, &planJSON, &created); err != nil {
			return nil, err
		}
		row.Studio = studio != 0
		row.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			row.Invalid = true
		}
		row.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		if strings.TrimSpace(bindingJSON) != "" {
			var binding DeviceTargetRunBinding
			if err := json.Unmarshal([]byte(bindingJSON), &binding); err != nil {
				row.Invalid = true
			} else {
				row.Binding = &binding
			}
		}
		if strings.TrimSpace(planJSON) != "" {
			var plan substrate.LaunchPlan
			if err := json.Unmarshal([]byte(planJSON), &plan); err != nil {
				row.Invalid = true
			} else {
				row.Plan = plan
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// RestoreRemoteGuests rehydrates synthetic routed guests from durable metadata
// after a control-plane restart (D-078). Every restored guest is re-checked by
// the existing node liveness probe; rows whose token is missing or whose
// lifetime has ended are dropped. Node-side guest processes still end with
// their node API session, so a dead node guest is closed promptly by the probe.
func (s *Service) RestoreRemoteGuests(ctx context.Context) ([]RestoredRoutedGuest, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	if s.dispatch == nil || s.leases == nil {
		return nil, fmt.Errorf("restore routed guests requires Bridge dispatch and lease clients")
	}
	rows, err := s.loadStoredRoutedGuests(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var restored []RestoredRoutedGuest
	for _, row := range rows {
		row.ReachID = strings.TrimSpace(row.ReachID)
		if row.ReachID == "" || s.remoteGuestActive(row.ReachID) {
			continue
		}
		if row.Invalid || strings.TrimSpace(row.NodeID) == "" || strings.TrimSpace(row.Serial) == "" ||
			strings.TrimSpace(row.Owner) == "" || row.ExpiresAt.IsZero() || !row.ExpiresAt.After(now) {
			s.deleteStoredRemoteGuest(ctx, row.ReachID)
			continue
		}
		if s.auth == nil {
			s.deleteStoredRemoteGuest(ctx, row.ReachID)
			continue
		}
		token, err := s.auth.LoadRoutedGuestReachToken(ctx, row.ReachID)
		if err != nil || strings.TrimSpace(token) == "" {
			log.Printf("restore routed guest %s: reach token unavailable: %v", row.ReachID, err)
			if err != nil && authdomain.CredentialProviderUnavailable(err) {
				continue
			}
			s.deleteStoredRemoteGuest(ctx, row.ReachID)
			continue
		}
		if row.Binding != nil && (!row.Binding.valid() || !row.Binding.ExpiresAt.After(now)) {
			s.deleteStoredRemoteGuest(ctx, row.ReachID)
			continue
		}
		runtime, err := s.newRemoteGuestRuntime(ctx, remoteGuestOpenData{
			NodeID: row.NodeID, ReachID: row.ReachID, Actor: row.Actor, Token: token,
			Owner: row.Owner, PoolKey: row.PoolKey, Studio: row.Studio,
			Serial: row.Serial, Name: row.Name, Model: row.Model, Plan: row.Plan, ExpiresAt: row.ExpiresAt,
		}, true)
		if err != nil {
			log.Printf("restore routed guest %s: %v", row.ReachID, err)
			s.deleteStoredRemoteGuest(ctx, row.ReachID)
			continue
		}
		var restoredBinding *DeviceTargetRunBinding
		if row.Binding != nil {
			binding := *row.Binding
			target, shareErr := runtime.guest.Service.ShareDeviceTarget(ctx, binding, "", runtime.guest.Target.ControlID)
			if shareErr != nil {
				log.Printf("restore routed guest %s: restore agent binding: %v", row.ReachID, shareErr)
				_ = runtime.guest.Close()
				continue
			}
			runtime.guest.Target = target
			restoredBinding = &binding
		}
		runtime.startWatch()
		restored = append(restored, RestoredRoutedGuest{
			Guest: runtime.guest, ReachID: row.ReachID, NodeID: row.NodeID, Owner: row.Owner,
			PoolKey: row.PoolKey, Studio: row.Studio, ExpiresAt: row.ExpiresAt, Binding: restoredBinding,
		})
	}
	return restored, nil
}
