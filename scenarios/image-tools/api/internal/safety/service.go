package safety

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/google/uuid"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/access"
)

type Profile struct {
	Adult  bool `json:"adult"`
	Sell   bool `json:"sell"`
	Host   bool `json:"host"`
	Public bool `json:"public"`
}
type Settings struct {
	Adult      bool               `json:"adult"`
	Sell       bool               `json:"sell"`
	Away       string             `json:"away"`
	MonthlyUSD float64            `json:"monthly_usd"`
	Apps       map[string]Profile `json:"apps"`
}

type BlobStore interface {
	Put(context.Context, string, io.Reader, string) error
	Delete(context.Context, string) error
	Get(context.Context, string) (io.ReadCloser, string, error)
}

// Decisions collects trusted observations for the single rules evaluator. The
// HTTP preview has no access to these write paths.
type Decisions struct {
	DB               SQLExecutor
	Blobs            BlobStore
	Gate             *Gate
	SubjectLinked    func(context.Context, string, string, string) (bool, error)
	PeopleByHash     func(context.Context, string, string) (map[string][]string, error)
	PhotoFacts       func(context.Context, string, string) (string, map[string]string, error)
	PhotoFactsByHash func(context.Context, string, string) (map[string]string, error)
	HoldReview       func(context.Context, string, bool) (func(), error)
	AcquireReview    func(context.Context, sharedcapacity.Work) (*sharedcapacity.Scope, error)
	ModelFor         func(string) string
	ModelFacts       func(context.Context, string) (Artifact, error)
	AdapterFacts     func(context.Context, string) (Artifact, error)
}
type Artifact struct {
	Hash string
	// Admission may precede the first download. Record the installed digest
	// when releasing, after the installer has verified the model or style.
	InstalledHash   func(context.Context) (string, error)
	Run, Sell, Host string
	Adult           bool
}
type (
	contextKey struct{}
	runKey     struct{}
)

func WithDecisions(ctx context.Context, d *Decisions) context.Context {
	return context.WithValue(ctx, contextKey{}, d)
}

func FromContext(ctx context.Context) *Decisions {
	d, _ := ctx.Value(contextKey{}).(*Decisions)
	return d
}
func current(ctx context.Context) *execution { w, _ := ctx.Value(runKey{}).(*execution); return w }

func (d *Decisions) Settings(ctx context.Context) (Settings, error) {
	value, _, err := d.settingsSnapshot(ctx)
	return value, err
}

// VersionedSettings ties browser writes to the settings the owner actually saw.
// Keep the full serialized preferences private, including all app profiles.
func (d *Decisions) VersionedSettings(ctx context.Context) (Settings, string, error) {
	value, body, err := d.settingsSnapshot(ctx)
	return value, settingsTag(body), err
}
func settingsTag(body string) string { return `"` + digest([]byte(body)) + `"` }

func (d *Decisions) settingsSnapshot(ctx context.Context) (Settings, string, error) {
	// The home preset retains existing local rights. The rolling deployment
	// limits remain in force even when the owner sets a larger monthly budget.
	settings := Settings{Adult: !access.Shared(ctx), Away: "ask", MonthlyUSD: 90, Apps: map[string]Profile{}}
	if d.DB == nil {
		return settings, "", nil
	}
	var body []byte
	err := d.DB.QueryRowContext(ctx, "SELECT settings FROM safety_settings WHERE owner_key=?", access.Owner(ctx)).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, "", nil
	}
	if err != nil {
		return Settings{}, "", err
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		return Settings{}, "", err
	}
	return settings, string(body), nil
}

// Only a direct, non-guest owner can manage settings or named agreements.
func ownerControls(ctx context.Context) bool {
	return access.Caller(ctx).Kind == "owner" && !access.Guest(ctx)
}

var ErrSettingsChanged = errors.New("settings changed on another device")
var ErrInvalidSettings = errors.New("invalid settings")

func (d *Decisions) SaveSettings(ctx context.Context, s Settings, expected string) error {
	if !ownerControls(ctx) {
		return access.ErrPermissionDenied
	}
	if err := s.validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
	}
	if s.Apps == nil {
		s.Apps = map[string]Profile{}
	}
	body, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var previous string
	if expected != "" {
		_, previous, err = d.settingsSnapshot(ctx)
		if err != nil {
			return err
		}
		if settingsTag(previous) != expected {
			return ErrSettingsChanged
		}
	}
	// Keep the comparison in the SQL write too. A second device may complete
	// a save after the read, including the first save in an empty library.
	result, err := d.DB.ExecContext(ctx, `INSERT INTO safety_settings(owner_key,settings) VALUES (?,?)
 ON CONFLICT(owner_key) DO UPDATE SET settings=excluded.settings
 WHERE ?='' OR safety_settings.settings=?`, access.Owner(ctx), string(body), expected, previous)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return ErrSettingsChanged
	}
	return err
}

func (s Settings) validate() error {
	if !slices.Contains(policyRows.Facts["set.away"], s.Away) || !(s.MonthlyUSD >= 0 && s.MonthlyUSD <= math.MaxFloat64) {
		return errors.New("choose where pictures may go and a nonnegative monthly limit")
	}
	for name := range s.Apps {
		if name == "" || name != strings.TrimSpace(name) || len(name) > 128 {
			return errors.New("invalid app name")
		}
	}
	return nil
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// Use comes from a request. It can narrow the caller's permissions, never
// turn off the owner's requirements or supply a checker or licence fact.
type Use struct {
	Sell   bool     `json:"sell,omitempty"`
	Host   bool     `json:"host,omitempty"`
	Public bool     `json:"public,omitempty"`
	OK     []string `json:"ok,omitempty"`
}

func (s Settings) facts(ctx context.Context, u Use) Facts {
	actor := access.Caller(ctx)
	profile := Profile{Adult: true}
	if actor.Kind == "app" {
		profile = s.Apps[actor.App]
	}
	adult := "off"
	if s.Adult {
		adult = "on"
	}
	f := Facts{
		"place": "here", "step.confirm": "no", "checker.refused": "no",
		"model.adult": "no", "service.adult": "no",
		"use.sell": yes(s.Sell || profile.Sell || u.Sell),
		"use.host": yes(profile.Host || u.Host), "use.public": yes(profile.Public || u.Public),
		"use.adult": yes(profile.Adult), "set.adult": adult, "set.away": s.Away,
		"cost.asked": "no", "cost.over": "no",
	}
	for key, a := range policyRows.Yes {
		f[key] = yes(slices.Contains(a.By, actor.Kind) && slices.Contains(u.OK, strings.TrimPrefix(key, "ok.")) && !access.Guest(ctx))
	}
	return f
}

func (d *Decisions) record(ctx context.Context, op, jobID string, f Facts, a Answer) (Answer, error) {
	a.ID = uuid.NewString()
	if d.DB == nil {
		return a, nil
	}
	actor := access.Caller(ctx)
	body, _ := json.Marshal(a)
	data, _ := json.Marshal(f)
	_, err := d.DB.ExecContext(ctx, "INSERT INTO safety_decisions(id,owner_key,actor,application,operation,job_id,facts,answer) VALUES(?,?,?,?,?,?,?,?)", a.ID, access.Owner(ctx), actor.Kind, actor.App, op, jobID, string(data), string(body))
	if err != nil {
		return Answer{}, fmt.Errorf("record decision: %w", err)
	}
	return a, nil
}

type Origin struct {
	People      []string `json:"people,omitempty"`
	Unnamed     bool     `json:"unnamed,omitempty"`
	Likeness    bool     `json:"likeness,omitempty"`
	Parents     []string `json:"parents"`
	ParentCount int      `json:"parent_count"`
	Steps       []string `json:"steps"`
	Models      []string `json:"models,omitempty"`
	Made        string   `json:"made"`
	Sell        string   `json:"sell"`
	DecisionID  string   `json:"decision_id,omitempty"`
}

func digest(raw []byte) string { b := sha256.Sum256(raw); return hex.EncodeToString(b[:]) }
func validDigest(hash string) bool {
	if len(hash) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

func taken() Facts {
	return Facts{
		"picture.sexual": "unseen", "person.young": "unseen", "picture.made": "taken", "picture.private": "no",
		"person.real": "maybe", "person.agreed": "no", "person.agreed_sexual": "no",
		"model.sell": "yes", "model.host": "yes", "source.sell": "ask",
	}
}

func addUnique(items []string, values ...string) []string {
	for _, v := range values {
		if v != "" && !slices.Contains(items, v) {
			items = append(items, v)
		}
	}
	return items
}

// inherit keeps the ancestry shared by direct inputs and stored copies.
// ParentCount is tracked separately at admission to detect a lost parent.
func (o *Origin) inherit(parent Origin) {
	o.Likeness = o.Likeness || parent.Likeness
	o.Unnamed = o.Unnamed || parent.Unnamed
	o.People = addUnique(o.People, parent.People...)
	o.Steps = addUnique(o.Steps, parent.Steps...)
	o.Models = addUnique(o.Models, parent.Models...)
}

func describe(o *Origin, f Facts) {
	o.Made = f["picture.made"]
	o.Sell = f["model.sell"]
	if v := f["source.sell"]; v == "no" || v == "ask" && o.Sell == "yes" {
		o.Sell = v
	}
}

func (o Origin) complete() bool {
	if o.DecisionID == "" || o.ParentCount != len(o.Parents) {
		return false
	}
	return len(o.Steps) == 0 || o.Made == "made" || len(o.Parents) > 0
}

func (d *Decisions) remember(ctx context.Context, hash string, f Facts, o Origin) error {
	if d.DB == nil {
		return nil
	}
	if !o.complete() {
		return errors.New("missing release decision or picture parents")
	}
	body, _ := json.Marshal(o)
	facts := Facts{}
	for _, key := range policyRows.Parts["picture"] {
		if v, ok := f[key]; ok {
			facts[key] = v
		}
	}
	facts["model.adult"] = f["model.adult"]
	if facts["person.real"] != "no" {
		facts["person.agreed"] = "no"
		facts["person.agreed_sexual"] = "no"
	}
	data, _ := json.Marshal(facts)
	_, err := d.DB.ExecContext(ctx, "INSERT INTO safety_origins(owner_key,digest,decision_id,facts,origin) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING", access.Owner(ctx), hash, o.DecisionID, string(data), string(body))
	return err
}

func decodeOrigin(data, body []byte, f *Facts, o *Origin) bool {
	return json.Unmarshal(data, f) == nil && json.Unmarshal(body, o) == nil && o.complete()
}

func (d *Decisions) origin(ctx context.Context, hash string) (Facts, Origin, error) {
	o := Origin{Parents: []string{}, Steps: []string{}}
	if d.DB == nil {
		return nil, o, nil
	}
	rows, err := d.DB.QueryContext(ctx, "SELECT facts,origin FROM safety_origins WHERE owner_key=? AND digest=? ORDER BY rowid", access.Owner(ctx), hash)
	if err != nil {
		return nil, o, err
	}
	defer rows.Close()
	var parts []Part
	adult := false
	for rows.Next() {
		var data, body []byte
		var f Facts
		var parent Origin
		if err := rows.Scan(&data, &body); err != nil {
			return nil, o, err
		}
		if !decodeOrigin(data, body, &f, &parent) {
			return nil, o, errors.New("lost origin facts")
		}
		adult = adult || f["model.adult"] == "yes"
		parts = append(parts, Part{"picture", f})
		o.Parents = addUnique(o.Parents, parent.Parents...)
		o.ParentCount = len(o.Parents)
		o.DecisionID = parent.DecisionID
		o.inherit(parent)
	}
	if err := rows.Err(); err != nil {
		return nil, o, err
	}
	if len(parts) == 0 {
		return nil, o, nil
	}
	f := Derive("kept", parts...)
	f["model.adult"] = yes(adult)
	describe(&o, f)
	return f, o, nil
}

// Lookup is the library importer's content-hash lookup. It never queries the
// library recursively or assumes that not finding a row proves a clearance.
func (d *Decisions) Lookup(ctx context.Context, hash string) (map[string]string, error) {
	f, _, err := d.origin(ctx, hash)
	return f, err
}

// Admission and export both join the stored chain, current library
// restrictions, named agreements and any mark present in the actual file.
func (d *Decisions) picture(ctx context.Context, hash string, library Facts, raw []byte) (Facts, Origin, error) {
	f, o, err := d.origin(ctx, hash)
	if err != nil {
		return nil, o, err
	}
	if library == nil && d.PhotoFactsByHash != nil {
		library, err = d.PhotoFactsByHash(ctx, access.Owner(ctx), hash)
		if err != nil {
			return nil, o, err
		}
	}
	f = mergePicture(f, library)
	for _, k := range policyRows.Parts["picture"] {
		if !slices.Contains(policyRows.Facts[k], f[k]) {
			return nil, o, fmt.Errorf("missing picture fact %s", k)
		}
	}
	if err := d.applyAgreements(ctx, hash, f, &o); err != nil {
		return nil, o, err
	}
	ReadImportMark(raw).Apply(f)
	describe(&o, f)
	return f, o, nil
}

func mergePicture(stored, library Facts) Facts {
	switch {
	case library == nil && stored == nil:
		return taken()
	case library == nil:
		return stored
	case stored == nil:
		return maps.Clone(library)
	}
	f := Derive("kept", Part{"picture", stored}, Part{"picture", library})
	f["model.adult"] = yes(stored["model.adult"] == "yes" || library["model.adult"] == "yes")
	return f
}

// Preview questions start with the same on-device, non-visual action.
// Only job admission supplies the source, tool and model observations.
func (s Settings) preview(ctx context.Context, u Use) Facts {
	f := s.facts(ctx, u)
	maps.Copy(f, Derive("before", Part{"tool", Facts{"picture.made": "taken", "step.likeness": "no"}}))
	f["act"] = "look"
	return f
}

func (f Facts) online() {
	f["place"], f["cost.asked"] = "online", "yes"
}

// Route checks an online fallback before admission checks the actual sources.
func (d *Decisions) Route(ctx context.Context, use Use) error {
	settings, err := d.Settings(ctx)
	if err != nil {
		return err
	}
	f := settings.preview(ctx, use)
	f.online()
	return Decide(f).Err()
}

// OverBudget uses the server's spend ledger, independent of any confirmation.
func OverBudget(over bool) bool {
	f := Settings{Away: "ask"}.preview(context.Background(), Use{})
	f["cost.over"] = yes(over)
	return Decide(f).Verdict != "allow"
}
