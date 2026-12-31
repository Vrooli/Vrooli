package accounts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/naming"
	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/rental"

	"github.com/vrooli/api-core/operatordecision"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"github.com/vrooli/vrooli/packages/provider-effect-gate"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	none = accountsv1.Permission_PERMISSION_NONE
	look = accountsv1.Permission_PERMISSION_LOOK
	rent = accountsv1.Permission_PERMISSION_RENT
)

var (
	ErrUnknown      = errors.New("no such provider")
	ErrNotConnected = errors.New("this provider is not connected")
	ErrLookOnly     = errors.New("only looking is allowed at this provider")
	ErrKeyMissing   = errors.New("the key for this provider has not been entered")
	// ErrUnsupported means the provider is listed but has no adapter yet.
	ErrUnsupported = errors.New("this provider cannot be connected yet")
	// ErrOtherAccount means the key opens another account than the one the
	// rentals are in. There, every one of them would look gone.
	ErrOtherAccount = errors.New("the key belongs to another account than your rentals")
	ErrPermission   = errors.New("choose what Compute Manager may do there")
)

// InUse refuses to let go of a provider while something rented there still
// needs this app to end it.
type InUse struct{ Reason string }

func (e *InUse) Error() string { return e.Reason }

// Key states, as AccountsService says them.
const (
	keyOK          = "ok"
	keyMissing     = "missing"
	keyRefused     = "refused"
	keyUnreachable = "unreachable"
)

// Keys reads the credential authority. Its answers never leave this package
// except into a request to the provider itself.
type Keys interface {
	Resolve(ctx context.Context, field string) (string, error)
	Configured(ctx context.Context, field string) (bool, error)
}

// Costs says what each provider has cost this month.
type Costs interface {
	ByProvider(ctx context.Context) (map[string]*sharedv1.Money, error)
}

// Rentals is what was rented, and what else a provider takes out of sight with
// it.
type Rentals interface {
	reconcile.Rentals
	OutOfSight(ctx context.Context, providerID string, others []string) ([]*rentalv1.Consequence, error)
}

// Service is the one place that knows what a person allowed at a provider.
type Service struct {
	Repo      Repository
	Keys      Keys
	Providers *provider.Registry
	Reconcile *reconcile.Service
	Rentals   Rentals
	// Costs may be nil. Then an account shows no amount.
	Costs Costs
	// Publisher asks the person on the phone. It may be nil.
	Publisher operatordecision.Publisher
	// KeyPages says whether the installed Vrooli Onboarding has a page for each
	// key. Without it, its list of keys opens.
	KeyPages func(context.Context) bool
	// Others decides for sources that are not accounts, such as this host.
	Others *effectgate.Gate
	Now    func() time.Time
	// Changed hears that a key was checked or another one counts from now on, so
	// an old failure says nothing any more. It may be nil.
	Changed func(providerID string)
}

func (s *Service) changed(providerID string) {
	if s.Changed != nil {
		s.Changed(providerID)
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) load(ctx context.Context, providerID string) (Provider, record, error) {
	p, ok := find(providerID)
	if !ok {
		return Provider{}, record{}, fmt.Errorf("%w: %q", ErrUnknown, providerID)
	}
	if !p.Implemented {
		return Provider{}, record{}, fmt.Errorf("%w: %s", ErrUnsupported, p.Name)
	}
	rec, err := s.Repo.account(ctx, providerID)
	return p, rec, err
}

// Account is what the rental engine needs to know about one provider. A rental
// there is always charged to the person's own account.
func (s *Service) Account(ctx context.Context, providerID string) (rental.Account, error) {
	p, rec, err := s.load(ctx, providerID)
	if err != nil {
		return rental.Account{}, err
	}
	return rental.Account{
		Name: p.Name, Permission: rec.Permission, KeyRefused: rec.KeyState == keyRefused, Payer: sharedv1.Payer_PAYER_OWN_ACCOUNT,
		FullKeyOnly: p.FullKeyOnly && p.Watch.Field != "",
	}, nil
}

// Allows says whether something may be done at a provider now. It holds to
// what the person chose, even when the key could do more.
func (s *Service) Allows(ctx context.Context, providerID string, want accountsv1.Permission) error {
	p, rec, err := s.load(ctx, providerID)
	if err != nil {
		return err
	}
	switch {
	case rec.Permission < look:
		return ErrNotConnected
	case want == rent && rec.Permission != rent:
		return ErrLookOnly
	case rec.KeyState == keyRefused:
		return provider.ErrKeyRefused
	}
	_, err = s.field(ctx, p, rec.Permission, want == rent)
	return err
}

// field picks the smallest key that can do it. A change always takes the key
// the person entered for renting.
func (s *Service) field(ctx context.Context, p Provider, allowed accountsv1.Permission, change bool) (string, error) {
	switch {
	case allowed < look:
		return "", ErrNotConnected
	case change && allowed != rent:
		return "", ErrLookOnly
	}
	fields := p.fields(allowed == rent)
	if change {
		fields = []string{p.Rent.Field}
	}
	for _, field := range fields {
		configured, err := s.Keys.Configured(ctx, field)
		if err != nil {
			return "", fmt.Errorf("the key store cannot be read: %w", err)
		}
		if configured {
			return field, nil
		}
	}
	return "", ErrKeyMissing
}

// Token hands an adapter the key for one request. An adapter marks a request
// that changes something, and that request gets no key unless the person
// allowed renting, whoever made the call.
func (s *Service) Token(providerID string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		p, rec, err := s.load(ctx, providerID)
		if err != nil {
			return "", err
		}
		field, err := s.field(ctx, p, rec.Permission, provider.Writing(ctx))
		if err != nil {
			return "", err
		}
		return s.Keys.Resolve(ctx, field)
	}
}

// AllowsMutation answers for the effect gate. A provider that has not been
// used for real opens only once a person connects it and allows renting.
func (s *Service) AllowsMutation(providerID string) bool {
	if _, ok := find(providerID); !ok {
		return s.Others.AllowsMutation(providerID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rec, err := s.Repo.account(ctx, providerID)
	return err == nil && rec.Permission == rent
}

// Ready says whether another app may order this size: renting is allowed, the
// key works, and the size has a current price.
func (s *Service) Ready(ctx context.Context, providerID, region, size string) (bool, error) {
	if err := s.Allows(ctx, providerID, rent); err != nil {
		if s.refusal(err) {
			return false, nil
		}
		return false, err
	}
	fact, found, err := s.Repo.Price(ctx, providerID, region, size)
	return err == nil && found && usable(fact, s.now()), err
}

func (s *Service) refusal(err error) bool {
	for _, known := range []error{ErrUnknown, ErrUnsupported, ErrNotConnected, ErrLookOnly, ErrKeyMissing, provider.ErrKeyRefused} {
		if errors.Is(err, known) {
			return true
		}
	}
	return false
}

// Offers reads what a provider sells now, for the price catalogue.
func (s *Service) Offers(ctx context.Context, providerID string) ([]provider.Offer, error) {
	p, err := s.Providers.Get(providerID)
	if err != nil {
		return nil, err
	}
	source, ok := p.(provider.OfferSource)
	if !ok {
		return nil, fmt.Errorf("%s publishes no prices", providerID)
	}
	return source.Offers(ctx)
}

// Catalog is the price catalogue that keeps itself current through this
// account.
func (s *Service) Catalog() Catalog { return Catalog{Repo: s.Repo, Now: s.Now, Offers: s.Offers} }

// List shows every provider, connected or not.
func (s *Service) List(ctx context.Context) ([]*accountsv1.Account, error) {
	costs := map[string]*sharedv1.Money{}
	if s.Costs != nil {
		// A month that cannot be counted leaves the amount off. It must not hide
		// the accounts, where a broken key is put right.
		if known, err := s.Costs.ByProvider(ctx); err == nil {
			costs = known
		} else {
			slog.Warn("costs by provider are not known", "error", err)
		}
	}
	computers, err := s.computers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*accountsv1.Account, 0, len(catalogue))
	for _, p := range catalogue {
		account, err := s.view(ctx, p, unspecified)
		if err != nil {
			return nil, err
		}
		if account.Permission >= look {
			account.MonthSoFar, account.Computers = costs[p.ID], computers[p.ID]
		}
		out = append(out, account)
	}
	return out, nil
}

const unspecified = accountsv1.Permission_PERMISSION_UNSPECIFIED

func (s *Service) computers(ctx context.Context) (map[string]int32, error) {
	out := map[string]int32{}
	rentals, err := s.Rentals.Rented(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rentals {
		if r.Live {
			out[r.Provider]++
		}
	}
	found, err := s.Reconcile.Found(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		if f.Kind == provider.ResourceServer && f.GoneAt.IsZero() {
			out[f.Provider]++
		}
	}
	return out, nil
}

// view shows one account. Steps are for the permission being asked for, or for
// the one already given.
func (s *Service) view(ctx context.Context, p Provider, asked accountsv1.Permission) (*accountsv1.Account, error) {
	rec, err := s.Repo.account(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	out := &accountsv1.Account{
		ProviderId: p.ID, ProviderName: p.Name, Permission: rec.Permission, KeyState: rec.KeyState, KeyAllows: rec.KeyAllows,
		HasSmallKeys: p.Look.Field != "", ConsoleUrl: p.ConsoleURL, HasGraphics: p.Graphics,
		Problem: rec.Problem, Unproven: p.Unproven,
		Implemented: p.Implemented, Recommended: p.Recommended,
	}
	if !rec.CheckedAt.IsZero() {
		out.CheckedAt = timestamppb.New(rec.CheckedAt)
	}
	for _, r := range regionsOf(p, rec) {
		out.Regions = append(out.Regions, &accountsv1.Region{Id: r.ID, Name: r.Name})
	}
	if asked == unspecified {
		asked = max(rec.Permission, look)
	}
	key := p.key(asked)
	entered, storeErr := s.Keys.Configured(ctx, key.Field)
	if storeErr == nil && !entered && asked == look {
		// A full key that is already here serves for looking too.
		entered, storeErr = s.Keys.Configured(ctx, p.Rent.Field)
	}
	switch {
	case !p.Implemented:
		out.KeyState, out.Problem = "", "Compute Manager cannot connect here yet. Its adapter is not built."
	case storeErr != nil:
		out.KeyState, out.Problem = keyUnreachable, "The key store on this computer cannot be read."
	case !entered:
		out.KeyState, out.Problem = keyMissing, noKey(p, rec.Permission)
	case out.KeyState == keyMissing:
		// It was entered after the last check, so nothing is known about it yet.
		out.KeyState, out.Problem = "", ""
	}
	payment, err := s.Repo.Step(ctx, p.ID, stepPayment)
	if err != nil {
		return nil, err
	}
	out.Steps = steps(p, asked, key, entered, payment.State)
	return out, nil
}

func regionsOf(p Provider, rec record) []Region {
	if len(rec.Regions) > 0 {
		return rec.Regions
	}
	return p.Regions
}

func steps(p Provider, asked accountsv1.Permission, key Key, entered bool, payment string) []*accountsv1.ConnectStep {
	const todo, waiting, done = "todo", "waiting", "done"
	state := func(ok bool) string {
		if ok {
			return done
		}
		return todo
	}
	how := key.How
	if len(key.Scopes) > 0 {
		how += " " + strings.Join(key.Scopes, ", ") + "."
	}
	out := []*accountsv1.ConnectStep{{Id: stepAccount, Title: "Open your " + p.Name + " account", Instructions: "Sign in there. You make a new account yourself if you have none.", Url: p.ConsoleURL, State: state(entered)}}
	if asked == rent {
		paid := state(payment == complete)
		if payment == pending {
			paid = waiting
		}
		out = append(out, &accountsv1.ConnectStep{Id: stepPayment, Title: "Check that it can be paid", Instructions: "Add a payment method there if it has none. Compute Manager never sees it.", Url: p.PaymentURL, State: paid})
	}
	return append(out, &accountsv1.ConnectStep{Id: stepKey, Title: "Make a key for Compute Manager", Instructions: how, Url: p.KeysURL, State: state(entered)})
}

// Connect records what the person allows from now on. The handler has already
// verified the person. Asking for less is refused while something rented there
// still needs this app to end it.
func (s *Service) Connect(ctx context.Context, providerID string, want accountsv1.Permission) (*accountsv1.Account, error) {
	p, rec, err := s.load(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if want != look && want != rent {
		return nil, ErrPermission
	}
	if want < rec.Permission {
		if blocked, err := s.mustEnd(ctx, p); err != nil {
			return nil, err
		} else if blocked != "" {
			return nil, &InUse{blocked}
		}
	}
	if err := s.Repo.allow(ctx, p.ID, want, s.now()); err != nil {
		return nil, err
	}
	s.changed(p.ID)
	if want == rent {
		s.remind(ctx, p)
	}
	return s.view(ctx, p, want)
}

// key is the one that serves this permission.
func (p Provider) key(want accountsv1.Permission) Key {
	if want == look && p.Look.Field != "" {
		return p.Look
	}
	return p.Rent
}

// KeyPrompt is where a person types the key for this permission.
func (s *Service) KeyPrompt(ctx context.Context, providerID string, want accountsv1.Permission) string {
	p, known := find(providerID)
	if !known || s.KeyPages == nil || !s.KeyPages(ctx) {
		return keyPages
	}
	return p.key(want).Prompt()
}

// Check tests the key with calls that only read, compares the account with our
// records and keeps the answer.
func (s *Service) Check(ctx context.Context, providerID string) (*accountsv1.Account, []*accountsv1.FoundComputer, error) {
	p, rec, err := s.load(ctx, providerID)
	if err != nil {
		return nil, nil, err
	}
	if rec.Permission < look {
		return nil, nil, ErrNotConnected
	}
	cause := s.probe(ctx, p, &rec)
	rec.CheckedAt = s.now()
	rec.KeyState, rec.Problem = keyStateOf(p, rec.Permission, cause)
	if err := s.Repo.checked(ctx, rec); err != nil {
		return nil, nil, err
	}
	s.changed(p.ID)
	account, err := s.view(ctx, p, unspecified)
	if err != nil {
		return nil, nil, err
	}
	found, err := s.found(ctx, p.ID)
	return account, found, err
}

// noKey says which key is missing. A provider nobody connected misses nothing.
func noKey(p Provider, allowed accountsv1.Permission) string {
	switch {
	case allowed < look:
		return ""
	case allowed == look && p.Look.Field != "":
		return "There is no key for " + p.Name + " here yet. It needs one that can only look."
	}
	return "There is no key for " + p.Name + " here yet. It needs one that can look, rent and end."
}

func keyStateOf(p Provider, allowed accountsv1.Permission, cause error) (state, problem string) {
	switch {
	case cause == nil:
		return keyOK, ""
	case errors.Is(cause, ErrKeyMissing):
		return keyMissing, noKey(p, allowed)
	case errors.Is(cause, ErrOtherAccount):
		return keyRefused, "This key opens another " + p.Name + " account than the one your rentals are in. Enter a key from the first one."
	case errors.Is(cause, provider.ErrKeyRefused):
		return keyRefused, p.Name + " refuses the key. It may have been deleted or have expired."
	}
	return keyUnreachable, p.Name + " does not answer. What you see is from before."
}

// probe reads the account through its adapter. A key for another account is
// caught before anything is compared, because there every rental looks gone.
func (s *Service) probe(ctx context.Context, p Provider, rec *record) error {
	adapter, err := s.Providers.Get(p.ID)
	if err != nil {
		return err
	}
	if _, err := s.field(ctx, p, rec.Permission, false); err != nil {
		return errors.Join(err, s.Reconcile.Unreadable(ctx, p.ID, err))
	}
	prober, ok := adapter.(provider.KeyProber)
	if !ok {
		return fmt.Errorf("the %s adapter cannot test a key", p.ID)
	}
	powers, err := prober.ProbeKey(ctx)
	if err != nil {
		return errors.Join(err, s.Reconcile.Unreadable(ctx, p.ID, err))
	}
	if powers.Account != "" && rec.Account != "" && powers.Account != rec.Account {
		rentals, err := s.live(ctx, p.ID)
		if err != nil {
			return err
		}
		if len(rentals) > 0 {
			return errors.Join(ErrOtherAccount, s.Reconcile.Unreadable(ctx, p.ID, provider.ErrKeyRefused))
		}
	}
	rec.Account = powers.Account
	rec.KeyAllows = allows(powers)
	offers, err := s.Offers(ctx, p.ID)
	if err != nil {
		// The account can be read, so its computers are still listed. Their
		// prices come back with the next good answer.
		slog.Warn("provider prices were not read", "provider", p.ID, "error", err)
		offers = nil
	} else if err := s.Catalog().Record(ctx, p.ID, offers); err != nil {
		return err
	} else {
		rec.Regions = regionsIn(offers)
	}
	return s.Reconcile.Compare(ctx, p.ID, offers)
}

func allows(powers provider.KeyPowers) accountsv1.Permission {
	yes := func(b *bool) bool { return b != nil && *b }
	switch {
	case yes(powers.Create) && yes(powers.Delete):
		return rent
	case yes(powers.Look) && powers.Create != nil && powers.Delete != nil:
		return look
	}
	return unspecified
}

func regionsIn(offers []provider.Offer) []Region {
	var out []Region
	for _, o := range offers {
		if o.Region == "" || slices.ContainsFunc(out, func(r Region) bool { return r.ID == o.Region }) {
			continue
		}
		name := o.RegionName
		if name == "" {
			name = o.Region
		}
		out = append(out, Region{ID: o.Region, Name: name})
	}
	slices.SortFunc(out, func(a, b Region) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// found lists the computers in the account, ours among them, so a person sees
// that nothing was missed.
func (s *Service) found(ctx context.Context, providerID string) ([]*accountsv1.FoundComputer, error) {
	rentals, err := s.live(ctx, providerID)
	if err != nil {
		return nil, err
	}
	var out []*accountsv1.FoundComputer
	for _, r := range rentals {
		out = append(out, &accountsv1.FoundComputer{ComputerId: r.ComputerID(), Name: r.Name, Summary: cmp.Or(naming.English.Hardware(naming.Machine{Cores: r.Offer.Cores, MemoryBytes: r.Offer.MemoryBytes, GPUName: r.Offer.GPUName, GPUMemoryBytes: r.Offer.GPUMemoryBytes}), r.Offer.Name), Monthly: r.Offer.Monthly, AlreadyListed: true})
	}
	found, err := s.Reconcile.Found(ctx, providerID)
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		if f.Kind == provider.ResourceServer && f.GoneAt.IsZero() {
			out = append(out, &accountsv1.FoundComputer{ComputerId: f.PublicID(), Name: f.Name, Summary: f.Summary(), Monthly: f.Monthly})
		}
	}
	return out, nil
}

func (s *Service) live(ctx context.Context, providerID string) ([]reconcile.Rented, error) {
	rentals, err := s.Rentals.Rented(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rentals, func(r reconcile.Rented) bool { return r.Provider != providerID || !r.Live }), nil
}

// mustEnd names what still has to end here, and when. Without the key nothing
// could end it.
func (s *Service) mustEnd(ctx context.Context, p Provider) (string, error) {
	rentals, err := s.live(ctx, p.ID)
	if err != nil {
		return "", err
	}
	var said []string
	for _, r := range rentals {
		switch {
		case r.StillCharging:
			said = append(said, fmt.Sprintf("%s is still being ended.", r.Name))
		case !r.Kept && !r.Parked && !r.EndsAt.IsZero():
			said = append(said, fmt.Sprintf("%s ends on %s.", r.Name, r.EndsAt.Local().Format("2 January at 15:04")))
		case !r.Kept && !r.Parked:
			said = append(said, fmt.Sprintf("%s still has to end.", r.Name))
		}
	}
	if len(said) == 0 {
		return "", nil
	}
	return fmt.Sprintf("%s Without the key we could not end that at %s. End it first, or disconnect afterwards.", strings.Join(said, " "), p.Name), nil
}

// ReviewDisconnect names what goes on charging out of sight, and what else goes
// out of sight with it.
func (s *Service) ReviewDisconnect(ctx context.Context, providerID string) ([]*rentalv1.Consequence, string, error) {
	p, _, err := s.load(ctx, providerID)
	if err != nil {
		return nil, "", err
	}
	blocked, err := s.mustEnd(ctx, p)
	if err != nil {
		return nil, "", err
	}
	var out []*rentalv1.Consequence
	add := func(id, name string, monthly *sharedv1.Money) {
		out = append(out, &rentalv1.Consequence{Kind: "keeps_charging", Subject: name, SubjectId: id, Destination: p.Name, Monthly: monthly})
	}
	rentals, err := s.live(ctx, p.ID)
	if err != nil {
		return nil, "", err
	}
	for _, r := range rentals {
		add(r.ComputerID(), r.Name, r.Offer.Monthly)
	}
	found, err := s.Reconcile.Found(ctx, p.ID)
	if err != nil {
		return nil, "", err
	}
	var others []string
	for _, f := range found {
		if f.GoneAt.IsZero() {
			add(f.PublicID(), f.Name, f.Monthly)
			others = append(others, f.PublicID())
		}
	}
	hidden, err := s.Rentals.OutOfSight(ctx, p.ID, others)
	if err != nil {
		return nil, "", err
	}
	return append(out, hidden...), blocked, nil
}

// Disconnect stops using the provider. Its record and everything it cost stay, and connecting again brings the computers back.
func (s *Service) Disconnect(ctx context.Context, providerID string) (*accountsv1.Account, error) {
	p, _, err := s.load(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if blocked, err := s.mustEnd(ctx, p); err != nil {
		return nil, err
	} else if blocked != "" {
		return nil, &InUse{blocked}
	}
	if err := s.Repo.allow(ctx, p.ID, none, s.now()); err != nil {
		return nil, err
	}
	return s.view(ctx, p, unspecified)
}

// Connected lists the providers the person lets us look at.
func (s *Service) Connected(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	for _, p := range catalogue {
		rec, err := s.Repo.account(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		if rec.Permission >= look {
			out[p.ID] = true
		}
	}
	return out, nil
}

// Disconnected says since when each provider that was let go is out of sight.
func (s *Service) Disconnected(ctx context.Context) (map[string]time.Time, error) {
	return DisconnectedIn(ctx, s.Repo.DB)
}

// DisconnectedIn reads the same inside a caller's transaction.
func DisconnectedIn(ctx context.Context, q limit.Querier) (map[string]time.Time, error) {
	rows, err := q.QueryContext(ctx, `SELECT provider_id,changed_at FROM provider_accounts WHERE permission<? AND checked_at<>''`, look)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var id, since string
		if err := rows.Scan(&id, &since); err != nil {
			return nil, err
		}
		out[id] = parse(since)
	}
	return out, rows.Err()
}

// Name is what people call a provider.
func Name(providerID string) string {
	if p, ok := find(providerID); ok {
		return p.Name
	}
	return providerID
}

// CheckAll checks every connected provider. One that does not answer never
// holds back the others.
func (s *Service) CheckAll(ctx context.Context) error {
	connected, err := s.Connected(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for id := range connected {
		if _, _, err := s.Check(ctx, id); err != nil && !errors.Is(err, ErrNotConnected) {
			failures = append(failures, fmt.Errorf("check %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

// Run compares with every provider now and then every interval.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := s.CheckAll(ctx); err != nil && ctx.Err() == nil {
			slog.Error("provider check failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
