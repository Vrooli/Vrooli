package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Recipient and the following records are projections of the verified
// authenticator subject. They deliberately contain no local credential or
// profile fields.
type Recipient struct {
	ID, Subject, TrustPosture, CreatedAt, UpdatedAt string
}

type ChannelAddress struct {
	ID, DeviceID, Channel, Address string
	ApprovedLabels                 []string
}

var ErrChannelAddressConflict = errors.New("channel address already exists with a different identity or value")

type EscalationStep struct {
	Ordinal int
	Channel string
}

type EscalationChain struct {
	RecipientID string
	Steps       []EscalationStep
}

type channelTarget struct {
	Channel, Address, MachineID string
	ApprovedLabels              []string
	// App is set when the target is a scenario's own installed app (app
	// delivery); Fallback holds the Chimesail targets on the same device that
	// it replaced, used if the app does not accept the notification.
	App       string
	Fallback  []channelTarget
	PushGroup string
}

func (s *Service) channelTargets(ctx context.Context, recipient string) ([]channelTarget, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.channel, CASE WHEN a.channel='web_push' THEN p.endpoint ELSE a.address END, d.machine_id, a.approved_labels FROM channel_addresses a JOIN devices d ON d.id=a.device_id JOIN recipients r ON r.id=d.recipient_id LEFT JOIN push_subscriptions p ON p.device_id=d.id AND p.recipient_id=r.id AND p.app_scenario='' AND a.channel='web_push' WHERE r.subject=? AND (a.channel<>'web_push' OR p.id IS NOT NULL) ORDER BY a.created_at, p.updated_at DESC, p.id`, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelTarget
	for rows.Next() {
		var item channelTarget
		var labels string
		if err := rows.Scan(&item.Channel, &item.Address, &item.MachineID, &labels); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(labels), &item.ApprovedLabels)
		out = append(out, item)
	}
	return out, rows.Err()
}

func approvedLabel(labels []string, wanted string) bool {
	for _, label := range labels {
		if strings.EqualFold(strings.TrimSpace(label), wanted) {
			return true
		}
	}
	return false
}

func (s *Service) EnsureRecipient(ctx context.Context, subject string) error {
	return s.ensureRecipientUsing(ctx, s.db, subject)
}

func (s *Service) ensureRecipientUsing(ctx context.Context, q dbTx, subject string) error {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return fmt.Errorf("recipient subject is required")
	}
	now := s.clock.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
	_, err := q.ExecContext(ctx, `INSERT INTO recipients (id, subject, trust_posture, created_at, updated_at) VALUES (?, ?, 'personal', ?, ?) ON CONFLICT(subject) DO UPDATE SET updated_at=excluded.updated_at`, uuid.NewString(), subject, now, now)
	return err
}

func (s *Service) GetRecipient(ctx context.Context, subject string) (Recipient, error) {
	if err := s.EnsureRecipient(ctx, subject); err != nil {
		return Recipient{}, err
	}
	return s.getRecipient(ctx, subject)
}

// GetRecipientReadOnly returns configured recipient metadata without creating
// the recipient row. Public read handlers use this so a GET never mutates state.
func (s *Service) GetRecipientReadOnly(ctx context.Context, subject string) (Recipient, error) {
	return s.getRecipient(ctx, strings.TrimSpace(subject))
}

func (s *Service) getRecipient(ctx context.Context, subject string) (Recipient, error) {
	var out Recipient
	err := s.db.QueryRowContext(ctx, `SELECT id, subject, trust_posture, created_at, updated_at FROM recipients WHERE subject=?`, subject).Scan(&out.ID, &out.Subject, &out.TrustPosture, &out.CreatedAt, &out.UpdatedAt)
	return out, err
}

func (s *Service) UpsertDevice(ctx context.Context, recipient string, device Device) (Device, error) {
	if err := s.EnsureRecipient(ctx, recipient); err != nil {
		return Device{}, err
	}
	device.Name = strings.TrimSpace(device.Name)
	if device.Name == "" {
		return Device{}, fmt.Errorf("device name is required")
	}
	now := s.clock.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")

	// A device is identified by its natural key (recipient, name), not its
	// client id: re-enabling notifications — re-adding the PWA to the home
	// screen, a new browser profile, a fresh service worker — mints a new id
	// for the same device. Reuse the existing row so the enable flow is
	// idempotent. Keying the upsert only on the primary id made every enable
	// after the first trip UNIQUE(recipient_id, name) and abort before the push
	// subscription was stored, silently stranding the new subscription.
	var existingID string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM devices WHERE recipient_id=(SELECT id FROM recipients WHERE subject=?) AND name=?`,
		recipient, device.Name).Scan(&existingID)
	switch {
	case err == nil:
		device.ID = existingID
		if _, err := s.db.ExecContext(ctx, `UPDATE devices SET machine_id=? WHERE id=?`, device.MachineID, device.ID); err != nil {
			return Device{}, err
		}
	case errors.Is(err, sql.ErrNoRows):
		if device.ID == "" {
			device.ID = uuid.NewString()
		}
		if _, err := s.db.ExecContext(ctx, `INSERT INTO devices (id, recipient_id, name, machine_id, created_at) VALUES (?, (SELECT id FROM recipients WHERE subject=?), ?, ?, ?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, machine_id=excluded.machine_id`, device.ID, recipient, device.Name, device.MachineID, now); err != nil {
			return Device{}, err
		}
	default:
		return Device{}, err
	}
	return s.deviceByID(ctx, device.ID)
}

func (s *Service) deviceByID(ctx context.Context, id string) (Device, error) {
	var out Device
	err := s.db.QueryRowContext(ctx, `SELECT id, name, machine_id FROM devices WHERE id=?`, id).Scan(&out.ID, &out.Name, &out.MachineID)
	if err != nil {
		return Device{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT channel FROM channel_addresses WHERE device_id=? ORDER BY channel`, id)
	if err != nil {
		return Device{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var channel string
		if err := rows.Scan(&channel); err != nil {
			return Device{}, err
		}
		out.Channels = append(out.Channels, channel)
	}
	return out, rows.Err()
}

// RemoveDevice deletes one of the recipient's devices with everything that hangs
// off it. The dependents are deleted explicitly, in one transaction, so the
// result never depends on the connection enforcing foreign keys.
func (s *Service) RemoveDevice(ctx context.Context, recipient, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	owned := `SELECT id FROM devices WHERE id=? AND recipient_id=(SELECT id FROM recipients WHERE subject=?)`
	for _, table := range []string{"push_subscriptions", "channel_addresses"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE device_id IN (`+owned+`)`, id, recipient); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id=? AND recipient_id=(SELECT id FROM recipients WHERE subject=?)`, id, recipient)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (s *Service) UpsertChannelAddress(ctx context.Context, recipient string, address ChannelAddress) (ChannelAddress, error) {
	if address.DeviceID == "" || strings.TrimSpace(address.Channel) == "" || strings.TrimSpace(address.Address) == "" {
		return ChannelAddress{}, fmt.Errorf("device_id, channel, and address are required")
	}
	if len(address.ApprovedLabels) == 0 {
		address.ApprovedLabels = []string{"public"}
	}
	labels, err := json.Marshal(uniqueStrings(address.ApprovedLabels))
	if err != nil {
		return ChannelAddress{}, err
	}
	if address.ID == "" {
		address.ID = uuid.NewString()
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO channel_addresses (id, device_id, channel, address, approved_labels, created_at) SELECT ?, d.id, ?, ?, ?, ? FROM devices d JOIN recipients r ON r.id=d.recipient_id WHERE d.id=? AND r.subject=? ON CONFLICT(device_id, channel) DO UPDATE SET address=excluded.address, approved_labels=excluded.approved_labels`, address.ID, address.Channel, address.Address, string(labels), s.clock.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), address.DeviceID, recipient)
	if err != nil {
		return ChannelAddress{}, err
	}
	return s.channelAddressByID(ctx, recipient, address.ID)
}

// ListChannelAddresses returns only addresses belonging to devices owned by recipient.
func (s *Service) ListChannelAddresses(ctx context.Context, recipient string) ([]ChannelAddress, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, a.device_id, a.channel, a.address, a.approved_labels FROM channel_addresses a JOIN devices d ON d.id=a.device_id JOIN recipients r ON r.id=d.recipient_id WHERE r.subject=? ORDER BY a.created_at, a.id`, strings.TrimSpace(recipient))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChannelAddress
	for rows.Next() {
		var address ChannelAddress
		var labels string
		if err := rows.Scan(&address.ID, &address.DeviceID, &address.Channel, &address.Address, &labels); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(labels), &address.ApprovedLabels)
		out = append(out, address)
	}
	return out, rows.Err()
}

// CreateChannelAddress is insert-only. The caller supplies a stable ID so a
// retry after a lost response can read back its own successful create. A
// natural-key conflict never changes the existing row.
func (s *Service) CreateChannelAddress(ctx context.Context, recipient string, address ChannelAddress) (ChannelAddress, error) {
	address.ID = strings.TrimSpace(address.ID)
	address.DeviceID = strings.TrimSpace(address.DeviceID)
	address.Channel = strings.TrimSpace(address.Channel)
	address.Address = strings.TrimSpace(address.Address)
	if address.ID == "" || address.DeviceID == "" || address.Channel == "" || address.Address == "" {
		return ChannelAddress{}, fmt.Errorf("id, device_id, channel, and address are required")
	}
	if len(address.ApprovedLabels) == 0 {
		address.ApprovedLabels = []string{"public"}
	}
	labels, err := json.Marshal(uniqueStrings(address.ApprovedLabels))
	if err != nil {
		return ChannelAddress{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO channel_addresses (id, device_id, channel, address, approved_labels, created_at) SELECT ?, d.id, ?, ?, ?, ? FROM devices d JOIN recipients r ON r.id=d.recipient_id WHERE d.id=? AND r.subject=? ON CONFLICT(id) DO NOTHING`, address.ID, address.Channel, address.Address, string(labels), s.clock.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), address.DeviceID, strings.TrimSpace(recipient))
	if err != nil {
		// The unique(device_id, channel) constraint is the atomic race guard.
		// A matching stable-ID retry is handled below; otherwise return a
		// conflict without modifying the row that won the race.
		if _, readErr := s.channelAddressByDeviceChannel(ctx, recipient, address.DeviceID, address.Channel); readErr == nil {
			return ChannelAddress{}, ErrChannelAddressConflict
		}
		return ChannelAddress{}, err
	}
	existing, err := s.channelAddressByID(ctx, recipient, address.ID)
	if err != nil {
		return ChannelAddress{}, sql.ErrNoRows
	}
	if existing.DeviceID != address.DeviceID || existing.Channel != address.Channel || existing.Address != address.Address || !equalStrings(uniqueStrings(existing.ApprovedLabels), uniqueStrings(address.ApprovedLabels)) {
		return ChannelAddress{}, ErrChannelAddressConflict
	}
	return existing, nil
}

// UpdateChannelAddress can alter only destination and approval labels on the
// exact owner-scoped address row identified by ID.
func (s *Service) UpdateChannelAddress(ctx context.Context, recipient string, address ChannelAddress) (ChannelAddress, error) {
	address.ID = strings.TrimSpace(address.ID)
	address.Address = strings.TrimSpace(address.Address)
	if address.ID == "" || address.Address == "" {
		return ChannelAddress{}, fmt.Errorf("id and address are required")
	}
	if len(address.ApprovedLabels) == 0 {
		address.ApprovedLabels = []string{"public"}
	}
	labels, err := json.Marshal(uniqueStrings(address.ApprovedLabels))
	if err != nil {
		return ChannelAddress{}, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE channel_addresses SET address=?, approved_labels=? WHERE id=? AND device_id IN (SELECT d.id FROM devices d JOIN recipients r ON r.id=d.recipient_id WHERE r.subject=?)`, address.Address, string(labels), address.ID, strings.TrimSpace(recipient))
	if err != nil {
		return ChannelAddress{}, err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ChannelAddress{}, sql.ErrNoRows
	}
	return s.channelAddressByID(ctx, recipient, address.ID)
}

func (s *Service) channelAddressByDeviceChannel(ctx context.Context, recipient, deviceID, channel string) (ChannelAddress, error) {
	var address ChannelAddress
	var labels string
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.device_id, a.channel, a.address, a.approved_labels FROM channel_addresses a JOIN devices d ON d.id=a.device_id JOIN recipients r ON r.id=d.recipient_id WHERE r.subject=? AND a.device_id=? AND a.channel=?`, strings.TrimSpace(recipient), deviceID, channel).Scan(&address.ID, &address.DeviceID, &address.Channel, &address.Address, &labels)
	if err != nil {
		return ChannelAddress{}, err
	}
	_ = json.Unmarshal([]byte(labels), &address.ApprovedLabels)
	return address, nil
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func (s *Service) channelAddressByID(ctx context.Context, recipient, id string) (ChannelAddress, error) {
	var out ChannelAddress
	var labels string
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.device_id, a.channel, a.address, a.approved_labels FROM channel_addresses a JOIN devices d ON d.id=a.device_id JOIN recipients r ON r.id=d.recipient_id WHERE a.id=? AND r.subject=?`, id, recipient).Scan(&out.ID, &out.DeviceID, &out.Channel, &out.Address, &labels)
	if err != nil {
		return ChannelAddress{}, err
	}
	_ = json.Unmarshal([]byte(labels), &out.ApprovedLabels)
	return out, nil
}

func (s *Service) RemoveChannelAddress(ctx context.Context, recipient, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM channel_addresses WHERE id IN (SELECT a.id FROM channel_addresses a JOIN devices d ON d.id=a.device_id JOIN recipients r ON r.id=d.recipient_id WHERE a.id=? AND r.subject=?)`, id, recipient)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Service) ListQuietWindows(ctx context.Context, recipient string) ([]QuietWindow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.id, q.weekday, q.start_time, q.end_time, q.timezone, q.critical_override FROM quiet_windows q JOIN recipients r ON r.id=q.recipient_id WHERE r.subject=? ORDER BY q.weekday, q.start_time`, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QuietWindow
	for rows.Next() {
		var window QuietWindow
		var critical int
		if err := rows.Scan(&window.ID, &window.Weekday, &window.Start, &window.End, &window.Timezone, &critical); err != nil {
			return nil, err
		}
		window.CriticalOverride = critical != 0
		out = append(out, window)
	}
	return out, rows.Err()
}

func (s *Service) DeleteQuietWindow(ctx context.Context, recipient, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM quiet_windows WHERE id IN (SELECT q.id FROM quiet_windows q JOIN recipients r ON r.id=q.recipient_id WHERE q.id=? AND r.subject=?)`, id, recipient)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Service) SetEscalationChain(ctx context.Context, recipient string, channels []string) (EscalationChain, error) {
	if err := s.EnsureRecipient(ctx, recipient); err != nil {
		return EscalationChain{}, err
	}
	// Replace the complete order atomically. A failed insert must leave the
	// previous owner configuration intact, and unknown keys remain valid so a
	// newer channel can be reviewed by an older client without being erased.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return EscalationChain{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM escalation_chains WHERE recipient_id=(SELECT id FROM recipients WHERE subject=?)`, recipient); err != nil {
		return EscalationChain{}, err
	}
	ordinal := 0
	for _, channel := range uniqueStrings(channels) {
		channel = strings.TrimSpace(channel)
		if channel == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO escalation_chains (id, recipient_id, ordinal, channel) VALUES (?, (SELECT id FROM recipients WHERE subject=?), ?, ?)`, uuid.NewString(), recipient, ordinal, channel); err != nil {
			return EscalationChain{}, err
		}
		ordinal++
	}
	if err := tx.Commit(); err != nil {
		return EscalationChain{}, err
	}
	return s.GetEscalationChain(ctx, recipient)
}

// GetEscalationChainReadOnly reads the configured recipient's chain without
// creating a recipient as a side effect when none is registered.
func (s *Service) GetEscalationChainReadOnly(ctx context.Context, recipient string) (EscalationChain, error) {
	var chain EscalationChain
	err := s.db.QueryRowContext(ctx, `SELECT id FROM recipients WHERE subject=?`, strings.TrimSpace(recipient)).Scan(&chain.RecipientID)
	if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(recipient) == "" {
		return chain, nil
	}
	if err != nil {
		return EscalationChain{}, err
	}
	return s.readEscalationSteps(ctx, chain)
}

func (s *Service) GetEscalationChain(ctx context.Context, recipient string) (EscalationChain, error) {
	chain := EscalationChain{}
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM recipients WHERE subject=?`, recipient).Scan(&chain.RecipientID); err != nil {
		if err == sql.ErrNoRows {
			if err := s.EnsureRecipient(ctx, recipient); err != nil {
				return EscalationChain{}, err
			}
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM recipients WHERE subject=?`, recipient).Scan(&chain.RecipientID); err != nil {
				return EscalationChain{}, err
			}
		} else {
			return EscalationChain{}, err
		}
	}
	return s.readEscalationSteps(ctx, chain)
}

func (s *Service) readEscalationSteps(ctx context.Context, chain EscalationChain) (EscalationChain, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT ordinal, channel FROM escalation_chains WHERE recipient_id=? ORDER BY ordinal`, chain.RecipientID)
	if err != nil {
		return EscalationChain{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var step EscalationStep
		if err := rows.Scan(&step.Ordinal, &step.Channel); err != nil {
			return EscalationChain{}, err
		}
		chain.Steps = append(chain.Steps, step)
	}
	return chain, rows.Err()
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
