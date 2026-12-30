// Package office owns shared operator decisions. Paper records are attestations,
// never credentials, signatures, payment instructions or proof of publication.
package office

import (
	"context"
	"database/sql"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type Service struct {
	db      shared.RoutedDBTX
	catalog []ramp.Shop
	now     func() time.Time
}

func New(db shared.RoutedDBTX, catalog []ramp.Shop) *Service { return &Service{db, catalog, time.Now} }

type Seller struct {
	PlayJoined string `json:"play_joined,omitempty"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Address    string `json:"address"`
	Phone      string `json:"phone"`
}
type Record struct {
	Requested string `json:"requested,omitempty"`
	Status    string `json:"status"`
	Ends      string `json:"ends"`
}
type State struct {
	Play     map[string]PlayRecord `json:"play,omitempty"`
	Revision int64                 `json:"revision"`
	Seller   Seller                `json:"seller"`
	Records  map[string]Record     `json:"records"`
	Rules    map[string]string     `json:"rules"`
	Alerts   map[string]string     `json:"alerts"`
	Later    []string              `json:"later"`
}
type Edit struct {
	ConfirmPlayReset bool       `json:"confirm_play_reset,omitempty"`
	Test             PlayRecord `json:"test"`
	Revision         int64      `json:"revision"`
	Kind             string     `json:"kind"`
	ID               string     `json:"id"`
	Value            string     `json:"value"`
	Seller           Seller     `json:"seller"`
	Record           Record     `json:"record"`
}

// SellerPlanning exposes the assumptions used by Estimate. These values
// guide a choice in Office and never attest to a provider account.
type SellerPlanning struct {
	BusinessDays int    `json:"business_days"`
	PlayCutoff   string `json:"play_cutoff"`
	TestDays     int    `json:"test_days"`
	TestPeople   int    `json:"test_people"`
}

func sellerPlanning() SellerPlanning {
	return SellerPlanning{BusinessDays: policy.Papers["biz"].Days, PlayCutoff: policy.Play.Cutoff, TestDays: policy.Play.Days, TestPeople: policy.Play.Minimum}
}

type View struct {
	Planning SellerPlanning `json:"planning"`
	State
	Papers    []Paper    `json:"papers"`
	Diary     []Entry    `json:"diary"`
	Reminders []Entry    `json:"reminders"`
	Proposals []Proposal `json:"proposals"`
}

var ErrConflict = errors.New("Office changed on another device. Reload before saving.")
var ErrInvalid = errors.New("Check the office details and try again.")
var ErrAsk = errors.New("Your Office rules require a human decision.")

func (s *Service) Load(ctx context.Context) (State, error) {
	d := State{Records: map[string]Record{}, Rules: map[string]string{"pack": "go", "pictures": "go", "words": "go", "price": "ask"}, Alerts: map[string]string{"shop": "any", "refund": "day", "refusal": "day", "shopper": "day", "paper": "week"}, Later: []string{}}
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT body FROM shop_office WHERE id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal([]byte(raw), &d)
	return d, err
}

func (s *Service) View(ctx context.Context) (View, error) {
	d, err := s.Load(ctx)
	if err != nil {
		return View{}, err
	}
	open, err := s.Proposals(ctx)
	if err != nil {
		return View{}, err
	}
	v := View{State: d, Planning: sellerPlanning(), Papers: s.papers(d), Diary: []Entry{}, Reminders: []Entry{}, Proposals: open}
	err = s.readActivity(ctx, &v)
	return v, err
}

func (s *Service) Save(ctx context.Context, actor string, e Edit) error {
	d, err := s.Load(ctx)
	if err != nil {
		return err
	}
	if e.Revision != d.Revision {
		return ErrConflict
	}

	event, err := s.edit(&d, e)
	if err != nil {
		return err
	}
	d.Revision++
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO shop_office(id,revision,body) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,body=excluded.body WHERE shop_office.revision=?`, d.Revision, string(raw), e.Revision)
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
	_, err = tx.ExecContext(ctx, "INSERT INTO office_diary(at,actor,event) VALUES(?,?,?)", s.now().UTC().Format(time.RFC3339Nano), actor, event)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) edit(d *State, e Edit) (string, error) {
	switch e.Kind {
	case "seller":
		tracked := len(d.Play)
		if err := s.updateSeller(d, e.Seller, e.ConfirmPlayReset); err != nil {
			return "", err
		}
		if tracked > 0 && len(d.Play) == 0 {
			return fmt.Sprintf("Updated seller details and reset Google Play progress for %d apps", tracked), nil
		}
		return "Updated seller details", nil
	case "paper":
		return s.updatePaper(d, e)
	case "play":
		return saveTest(d, e, s.now())
	case "later":
		return "Your part · " + e.ID + " · " + e.Value, d.deferPart(e)
	case "rule":
		return updatePreference(d.Rules, e, ruleNames, ruleChoices)
	case "alert":
		return updatePreference(d.Alerts, e, alertNames, alertChoices)
	default:
		return "", ErrInvalid
	}
}

var ruleNames = map[string]string{"pack": "Build preparation", "pictures": "Listing pictures", "words": "Listing text", "price": "Price changes"}
var alertNames = map[string]string{"shop": "Shop outage alerts", "shopper": "Shopper alerts", "refund": "Refund alerts", "refusal": "Refusal alerts", "paper": "Paper renewal alerts"}
var ruleChoices = map[string]string{"ask": "Ask me", "go": "Go ahead"}
var alertChoices = map[string]string{"any": "Any time", "day": "In the day", "week": "Once a week"}

func updatePreference(values map[string]string, e Edit, names, choices map[string]string) (string, error) {
	if values[e.ID] == "" || names[e.ID] == "" || choices[e.Value] == "" {
		return "", ErrInvalid
	}
	values[e.ID] = e.Value
	return names[e.ID] + " · " + choices[e.Value], nil
}

func (d *State) deferPart(e Edit) error {
	if len(e.ID) > 160 || e.ID == "" || !slices.Contains([]string{"later", "now"}, e.Value) {
		return ErrInvalid
	}
	d.Later = slices.DeleteFunc(d.Later, func(id string) bool { return id == e.ID })
	if e.Value == "later" {
		if len(d.Later) >= 500 {
			return ErrInvalid
		}
		d.Later = append(d.Later, e.ID)
	}
	return nil
}

func (s *Service) updateSeller(d *State, seller Seller, confirmReset bool) error {
	seller.Name = strings.TrimSpace(seller.Name)
	if !validContact(seller) {
		return ErrInvalid
	}

	if !validSellerDates(seller, s.now) {
		return ErrInvalid
	}
	if seller.Kind != "me" {
		seller.PlayJoined = ""
	}

	if d.Seller.Kind != seller.Kind || d.Seller.PlayJoined != seller.PlayJoined {
		if len(d.Play) > 0 && !confirmReset {
			return fmt.Errorf("%w Confirm resetting tracked Google Play tests before changing the account.", ErrInvalid)
		}
		d.Play = nil
	}
	d.Seller = seller
	return nil
}

func validSellerDates(seller Seller, now func() time.Time) bool {
	if seller.Kind != "me" || seller.PlayJoined == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, seller.PlayJoined)
	return err == nil && seller.PlayJoined <= date(now())
}

func (s *Service) updatePaper(d *State, e Edit) (string, error) {
	var name string
	for _, p := range s.papers(*d) {
		if p.ID == e.ID {
			name = p.Name
		}
	}
	if name == "" || !slices.Contains([]string{"missing", "waiting", "ok"}, e.Record.Status) {
		return "", ErrInvalid
	}
	if e.Record.Ends != "" {
		if _, err := time.Parse(time.DateOnly, e.Record.Ends); err != nil || e.Record.Status != "ok" {
			return "", ErrInvalid
		}
	}

	e.Record.Requested = s.requestDate(d, e)
	d.Records[e.ID] = e.Record
	event := name + " · " + e.Record.Status
	if e.Record.Ends != "" {
		event += " · ends " + e.Record.Ends
	}

	return event, nil
}

func (s *Service) requestDate(d *State, e Edit) string {
	e.Record.Requested = ""
	if e.Record.Status == "waiting" {
		e.Record.Requested = d.Records[e.ID].Requested
		if e.Record.Requested == "" {
			e.Record.Requested = date(s.now())
		}
	}

	return e.Record.Requested
}

// Permit only narrows existing write authority. No preference authorizes
// opening, spending, signing or supplying a human's answers.
func (s *Service) Permit(ctx context.Context, actions ...string) error {
	d, err := s.Load(ctx)
	if err != nil {
		return err
	}
	for _, action := range actions {
		if d.Rules[action] != "go" {
			return fmt.Errorf("%w (%s)", ErrAsk, action)
		}
	}
	return nil
}

func validContact(seller Seller) bool {
	return slices.Contains([]string{"company", "me"}, seller.Kind) && seller.Name != "" && len(seller.Name) <= 150 && len(seller.Address) <= 360 && len(seller.Phone) <= 50 && len(seller.Email) <= 254
}
