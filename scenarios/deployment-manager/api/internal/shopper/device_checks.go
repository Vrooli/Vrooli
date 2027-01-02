package shopper

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"slices"
	"strings"
	"time"
	"unicode"

	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
)

var (
	ErrDevicePackage  = errors.New("Use the latest local package for this version and its exact SHA-256 digest.")
	ErrDeviceInput    = errors.New("Check the device test details.")
	ErrDeviceMissing  = errors.New("No matching profile or device test was found.")
	ErrDeviceCreator  = errors.New("Use an eligible tester account. A repair check requires the original tester.")
	ErrDeviceReported = errors.New("This check already has a report.")
)

type DeviceScope struct {
	App     string `json:"app"`
	Profile string `json:"profile"`
	Shop    string `json:"shop"`
}

type DeviceRequest struct {
	DeviceScope
	Version   string `json:"version"`
	Digest    string `json:"digest"`
	Channel   string `json:"channel"`
	RecheckOf string `json:"recheck_of,omitempty"`
}

type DesktopObservations struct {
	CleanStart string `json:"clean_start"`
	Identity   string `json:"identity"`
	Integrity  string `json:"integrity"`
	NoWarning  string `json:"no_warning"`
	Unattended string `json:"unattended"`
}

type DeviceObservations struct {
	*DesktopObservations
	Name            string `json:"name"`
	System          string `json:"system"`
	Install         string `json:"install"`
	Launch          string `json:"launch"`
	Access          string `json:"access"`
	Update          string `json:"update"`
	Retained        string `json:"retained"`
	PreviousVersion string `json:"previous_version,omitempty"`
}

type DeviceSubmission struct {
	DeviceScope
	ID string `json:"id"`
	DeviceObservations
}

type DeviceReport struct {
	DeviceObservations
	ReportedAt time.Time `json:"reported_at"`
}

type DeviceCheck struct {
	DeviceRequest
	ID        string        `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	CanReport bool          `json:"can_report"`
	Report    *DeviceReport `json:"report,omitempty"`
}

func label(s string) bool {
	return s != "" && len(s) <= 160 && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (d DeviceScope) desktopChannel() string {
	switch d.Shop {
	case "win":
		return "microsoft_store"
	case "mas":
		return "mac_app_store"
	case "mac":
		return "developer_id"
	case "linux":
		return "linux_download"
	}
	return ""
}

func (d DeviceScope) valid() bool {
	return label(d.App) && label(d.Profile) && (d.Shop == "ios" || d.Shop == "play" || d.desktopChannel() != "")
}

func (d DeviceRequest) validBuild() bool {
	return d.DeviceScope.valid() && label(d.Version) && len(d.Digest) == 64 && digestOK(d.Digest)
}

func (d DeviceScope) releaseChannel() string {
	switch d.Shop {
	case "ios":
		return "app_store"
	case "play":
		return "google_play"
	default:
		return d.desktopChannel()
	}
}

func (d DeviceRequest) validChannel() bool {
	return d.Channel != "" && d.Channel == d.releaseChannel() ||
		d.Shop == "ios" && d.Channel == "testflight" ||
		d.Shop == "play" && d.Channel == "play_test"
}

func (s *Service) OpenDeviceCheck(ctx context.Context, d DeviceRequest, actor string) (*DeviceCheck, error) {
	if actor == "" || !d.validBuild() || !d.validChannel() {
		return nil, ErrDeviceInput
	}
	d.Digest = normalize(d.Digest)
	// Pin the package, original report and request to one snapshot.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := d.checkSources(ctx, tx, actor); err != nil {
		return nil, err
	}
	c, err := insertDeviceCheck(ctx, tx, d, actor)
	if err != nil {
		return nil, err
	}
	if d.RecheckOf != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO shopper_device_rechecks(check_id,original_id) VALUES(?,?)", c.ID, d.RecheckOf); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return c, nil
}

func (d DeviceRequest) checkSources(ctx context.Context, tx *sql.Tx, actor string) error {
	if d.Shop == "mac" || d.Shop == "win" {
		if err := d.checkPackage(ctx, tx); err != nil {
			return err
		}
	}
	if d.RecheckOf != "" {
		if err := d.checkOriginal(ctx, tx, actor); err != nil {
			return err
		}
	}
	return nil
}

func (d DeviceRequest) checkPackage(ctx context.Context, tx *sql.Tx) error {
	receipt, err := (storepackage.Store{DB: tx}).Latest(ctx, d.App, d.Shop, d.Version)
	if errors.Is(err, storepackage.ErrInvalid) {
		return ErrDeviceInput
	}
	if err != nil {
		return err
	}
	if receipt == nil || receipt.Status != "local_only" || receipt.SHA256 != d.Digest {
		return ErrDevicePackage
	}
	return nil
}

func (d DeviceRequest) checkOriginal(ctx context.Context, tx *sql.Tx, actor string) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT report FROM shopper_device_checks
 WHERE id=? AND app=? AND profile=? AND shop=? AND channel=? AND digest<>? AND reporter<>?`, d.RecheckOf, d.App, d.Profile, d.Shop, d.Channel, d.Digest, actor).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDeviceInput
	}
	if err != nil {
		return err
	}
	var original DeviceReport
	if err := json.Unmarshal(raw, &original); err != nil {
		return err
	}
	results := original.results()
	if !slices.Contains(results[:], "failed") {
		return ErrDeviceInput
	}
	return nil
}

func (d DeviceObservations) results() [9]string {
	r := [9]string{d.Install, d.Launch, d.Access, d.Update, d.Retained}
	if d.DesktopObservations != nil {
		r[5], r[6], r[7], r[8] = d.Identity, d.Integrity, d.NoWarning, d.Unattended
	}
	return r
}

func (d DeviceObservations) attemptedRepair(original DeviceObservations) bool {
	// A failed update prevents checking saved work. Keep that failure
	// without inferring an outcome for retention.
	if original.Retained == "failed" && d.Update == "failed" {
		return true
	}
	results := d.results()
	for i, outcome := range original.results() {
		if outcome == "failed" && (results[i] == "passed" || results[i] == "failed") {
			return true
		}
	}
	return false
}

func insertDeviceCheck(ctx context.Context, db shared.DBTX, d DeviceRequest, actor string) (*DeviceCheck, error) {
	c := &DeviceCheck{DeviceRequest: d, ID: rand.Text(), CreatedAt: time.Now().UTC()}
	res, err := db.ExecContext(ctx, `INSERT INTO shopper_device_checks(id,app,profile,shop,version,digest,channel,created_at,creator)
 SELECT ?,scenario,id,?,?,?,?,?,? FROM profiles WHERE id=? AND scenario=?`, c.ID, d.Shop, d.Version, d.Digest, d.Channel, c.CreatedAt.Format(time.RFC3339Nano), actor, d.Profile, d.App)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrDeviceMissing
	}
	return c, nil
}

// writer is empty for readers without independent human write authority.
func (s *Service) DeviceChecks(ctx context.Context, d DeviceScope, id, writer string) ([]DeviceCheck, error) {
	if !d.valid() || (id != "" && !label(id)) {
		return nil, ErrDeviceInput
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.version,c.digest,c.channel,c.created_at,c.creator,c.report,coalesce(r.original_id,''),coalesce(o.reporter=? ,0)
 FROM shopper_device_checks c JOIN profiles p ON p.id=c.profile AND p.scenario=c.app
 LEFT JOIN shopper_device_rechecks r ON r.check_id=c.id
 LEFT JOIN shopper_device_checks o ON o.id=r.original_id
 WHERE c.app=? AND c.profile=? AND c.shop=? AND (?='' OR c.id=?) ORDER BY c.seq DESC`, writer, d.App, d.Profile, d.Shop, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeviceCheck{}
	for rows.Next() {
		c, err := scanDeviceCheck(rows, d, writer)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanDeviceCheck(rows *sql.Rows, d DeviceScope, writer string) (DeviceCheck, error) {
	var err error
	var c DeviceCheck
	var created, creator string
	var originalTester bool
	var report []byte
	c.DeviceScope = d
	if err := rows.Scan(&c.ID, &c.Version, &c.Digest, &c.Channel, &created, &creator, &report, &c.RecheckOf, &originalTester); err != nil {
		return c, err
	}
	c.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return c, err
	}
	if report != nil {
		c.Report = &DeviceReport{}
		if err := json.Unmarshal(report, c.Report); err != nil {
			return c, err
		}
	}
	c.CanReport = c.Report == nil && writer != "" && writer != creator && (c.RecheckOf == "" || originalTester)
	return c, nil
}

func (d DeviceObservations) valid(c DeviceCheck) bool {
	if !label(d.Name) || !label(d.System) {
		return false
	}
	if (d.DesktopObservations != nil) != (c.desktopChannel() != "") {
		return false
	}
	if d.DesktopObservations != nil && !validOutcomes(d.CleanStart, d.Identity, d.Integrity, d.NoWarning, d.Unattended) {
		return false
	}
	return validOutcomes(d.Install, d.Launch, d.Access, d.Update, d.Retained) && d.validUpdate(c.Version)
}

func validOutcomes(values ...string) bool {
	for _, o := range values {
		if o != "passed" && o != "failed" && o != "unchecked" {
			return false
		}
	}
	return true
}

func (d DeviceObservations) validUpdate(version string) bool {
	if d.Update != "passed" && d.Retained != "unchecked" {
		return false
	}
	if d.Update == "unchecked" {
		return d.PreviousVersion == ""
	}
	return label(d.PreviousVersion) && d.PreviousVersion != version
}

func (s *Service) ReportDeviceCheck(ctx context.Context, d DeviceSubmission, actor string) (*DeviceCheck, error) {
	if !label(d.ID) || actor == "" {
		return nil, ErrDeviceInput
	}
	checks, err := s.DeviceChecks(ctx, d.DeviceScope, d.ID, actor)
	if err != nil {
		return nil, err
	}
	if len(checks) == 0 {
		return nil, ErrDeviceMissing
	}
	c := checks[0]
	if c.Report != nil {
		return nil, ErrDeviceReported
	}
	if !c.CanReport {
		return nil, ErrDeviceCreator
	}
	if !d.DeviceObservations.valid(c) {
		return nil, ErrDeviceInput
	}
	if c.RecheckOf != "" {
		if err := s.compareConditions(ctx, c, d); err != nil {
			return nil, err
		}
	}
	return s.saveDeviceReport(ctx, c, d, actor)
}

func (s *Service) saveDeviceReport(ctx context.Context, c DeviceCheck, d DeviceSubmission, actor string) (*DeviceCheck, error) {
	c.Report = &DeviceReport{DeviceObservations: d.DeviceObservations, ReportedAt: time.Now().UTC()}
	c.CanReport = false
	data, err := json.Marshal(c.Report)
	if err != nil {
		return nil, err
	}
	// Recheck ownership and the empty slot atomically against concurrent submissions.
	err = s.db.QueryRowContext(ctx, `UPDATE shopper_device_checks SET reporter=?, report=?
 WHERE id=? AND profile=? AND app=? AND shop=? AND creator<>? AND report IS NULL
 AND EXISTS(SELECT 1 FROM profiles WHERE id=? AND scenario=?) RETURNING id`, actor, data, d.ID, d.Profile, d.App, d.Shop, actor, d.Profile, d.App).Scan(&c.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDeviceReported
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// The tester can leave unrelated steps unchecked. A different starting
// version would exercise a different update path.
func (s *Service) compareConditions(ctx context.Context, c DeviceCheck, d DeviceSubmission) error {
	checks, err := s.DeviceChecks(ctx, c.DeviceScope, c.RecheckOf, "")
	if err != nil {
		return err
	}
	if len(checks) != 1 || checks[0].Report == nil {
		return ErrDeviceMissing
	}
	old := checks[0].Report
	if old.System != d.System || !d.attemptedRepair(old.DeviceObservations) {
		return ErrDeviceInput
	}
	if (old.Update == "failed" || old.Retained == "failed") && d.Update != "unchecked" && old.PreviousVersion != d.PreviousVersion {
		return ErrDeviceInput
	}
	return nil
}
