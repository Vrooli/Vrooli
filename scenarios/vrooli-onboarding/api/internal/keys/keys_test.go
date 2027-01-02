package keys

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/encoding/protojson"
)

// ring is a small key store with what apps ask for.
type ring struct {
	uses   []library.KeyUse
	values map[string]string
	locked bool
	// old: the values were stored before there were versions.
	old bool
}

func (r *ring) Keys(context.Context) ([]library.KeyUse, error) { return r.uses, nil }
func (r *ring) ThisComputer() *libraryv1.Computer {
	return &libraryv1.Computer{Target: "local", Name: "desk"}
}
func (r *ring) Refresh() {}
func (r *ring) Look(_ context.Context, logicalID, field string) (Stored, error) {
	if r.locked {
		return Stored{}, errors.New("locked")
	}
	value, here := r.values[address(logicalID, field)]
	if r.old {
		return Stored{Here: here}, nil
	}
	return Stored{Here: here, Version: "of " + value}, nil
}
func (r *ring) Use(_ context.Context, logicalID, field string) (string, error) {
	return r.values[address(logicalID, field)], nil
}

const secret = "test-only-value"

func use(id, name string, own bool, wants ...*libraryv1.Link) library.KeyUse {
	return library.KeyUse{KeyAsk: library.KeyAsk{LogicalID: id, Field: "value", Name: name, Own: own}, WantedBy: wants}
}

func link(name string, required bool) *libraryv1.Link {
	return &libraryv1.Link{Id: strings.ToLower(name), Name: name, Required: required}
}

func service(t *testing.T) (*Service, *ring) {
	t.Helper()
	keys := &ring{values: map[string]string{"stored:value": secret, "forgotten:value": secret}, uses: []library.KeyUse{
		use("stored", "Voices", false, link("Reader", true)),
		use("optional", "Archive", false, link("Reader", false)),
		use("missing", "Weather", false, link("Garden", true)),
		use("forgotten", "Old maps", false),
		use("nobody", "Unwanted", false),
		use("signing", "Signing", true, link("Reader", true)),
		use("idle", "Idle signing", true),
	}}
	dir := t.TempDir()
	return &Service{Asked: keys, Store: keys, Dir: func(context.Context) (string, error) { return dir, nil }, Now: func() time.Time { return time.Unix(1_800_000_000, 0) }}, keys
}

func list(t *testing.T, s *Service) *keysv1.ListKeysResponse {
	t.Helper()
	answer, err := s.List(t.Context(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if text := protojson.Format(answer); strings.Contains(text, secret) {
		t.Fatalf("the answer holds a value: %s", text)
	}
	return answer
}

func said(answer *keysv1.ListKeysResponse) string {
	var words []string
	for _, key := range answer.Keys {
		words = append(words, key.Name+" "+strings.ToLower(strings.TrimPrefix(key.State.String(), "KEY_STATE_")))
	}
	return strings.Join(words, ", ")
}

func TestOnlyKeysAPersonBringsAreListed(t *testing.T) {
	s, keys := service(t)
	answer := list(t, s)
	// What keeps an app from working is first. A key that nobody wants is only
	// shown while it is here.
	if got := said(answer); got != "Weather missing, Archive missing, Old maps stored, Voices stored" {
		t.Errorf("keys = %s", got)
	}
	if answer.OwnCount != 1 || answer.Trouble != "" || answer.GetComputer().GetName() != "desk" {
		t.Errorf("answer = %v", answer)
	}
	keys.locked = true
	if locked := list(t, s); said(locked) != "Archive not_known, Voices not_known, Weather not_known" || locked.Trouble == "" {
		t.Errorf("with a locked store = %s, %q", said(locked), locked.Trouble)
	}
}

// A person follows a link to a key before any app that wants it is in use.
func TestAKeyCanBeAskedForByItsAddress(t *testing.T) {
	s, _ := service(t)
	for id, want := range map[string]string{"nobody": "Unwanted missing", "stored": "Voices stored", "optional": "Archive missing"} {
		answer, err := s.List(t.Context(), id, "value")
		if err != nil || said(answer) != want || strings.Contains(protojson.Format(answer), secret) {
			t.Errorf("%s = %v, %v, want %s", id, answer, err, want)
		}
	}
	// A made-up address, half of one, and a key that nobody has to bring.
	for address, want := range map[[2]string]error{{"nowhere", "value"}: ErrNotFound, {"signing", "value"}: ErrNotFound, {"stored", ""}: ErrHalf, {"", "value"}: ErrHalf} {
		if answer, err := s.List(t.Context(), address[0], address[1]); !errors.Is(err, want) {
			t.Errorf("%v = %v, %v", address, answer, err)
		}
	}
}

func providedBy(t *testing.T, status *int) (seen *http.Request) {
	t.Helper()
	seen = &http.Request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r
		w.Header().Set("Location", "http://elsewhere.test/")
		w.WriteHeader(*status)
	}))
	t.Cleanup(server.Close)
	providers["stored:value"] = provider{StartsWith: []string{"test-"}, Check: &check{URL: server.URL + "/me", Header: "X-Key", Before: "Key "}}
	t.Cleanup(func() { delete(providers, "stored:value") })
	return seen
}

func TestTryingAKeyRemembersWhatTheProviderSaid(t *testing.T) {
	s, keys := service(t)
	status := http.StatusOK
	seen := providedBy(t, &status)
	answer, err := s.Check(t.Context(), "stored", "")
	if err != nil || answer.Key.State != keysv1.KeyState_KEY_STATE_STORED || answer.Key.CheckedAt.GetSeconds() != 1_800_000_000 || !answer.Key.CanCheck {
		t.Fatalf("a good key = %v, %v", answer, err)
	}
	if seen.Method != http.MethodGet || seen.URL.Path != "/me" || seen.Header.Get("X-Key") != "Key "+secret {
		t.Errorf("asked %s %s", seen.Method, seen.URL)
	}
	status = http.StatusUnauthorized
	if answer, err = s.Check(t.Context(), "stored", "value"); err != nil || answer.Key.State != keysv1.KeyState_KEY_STATE_REFUSED {
		t.Fatalf("a refused key = %v, %v", answer, err)
	}
	if got := said(list(t, s)); !strings.Contains(got, "Voices refused, Weather missing, Archive") {
		t.Errorf("keys = %s", got)
	}
	// A shrug or a pointer to another place says nothing about the key, and what
	// was known stays.
	for _, status = range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusFound} {
		if _, err := s.Check(t.Context(), "stored", ""); !errors.Is(err, ErrSilent) {
			t.Errorf("%d = %v", status, err)
		}
	}
	if got := said(list(t, s)); !strings.Contains(got, "Voices refused") {
		t.Errorf("keys = %s", got)
	}
	// Another key in its place was not tried yet.
	keys.values["stored:value"] = "test-only-other"
	if got := list(t, s); !strings.Contains(said(got), "Voices stored") || got.Keys[3].CheckedAt != nil {
		t.Errorf("keys = %v", got.Keys)
	}
	path, _ := s.path(t.Context())
	if data, err := os.ReadFile(path); err != nil || strings.Contains(strings.ReplaceAll(string(data), "of "+secret, ""), secret) {
		t.Errorf("the file = %s, %v", data, err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), fileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := said(list(t, s)); !strings.Contains(got, "Voices stored") {
		t.Errorf("with a damaged file = %s", got)
	}
}

// Found with a real key: the provider refused it, and we said it was fine.
func TestARefusedKeyWithoutAVersionIsRefused(t *testing.T) {
	s, keys := service(t)
	keys.old = true
	status := http.StatusUnauthorized
	providedBy(t, &status)
	answer, err := s.Check(t.Context(), "stored", "")
	if err != nil || answer.Key.State != keysv1.KeyState_KEY_STATE_REFUSED || answer.Key.CheckedAt == nil {
		t.Fatalf("the answer = %v, %v", answer, err)
	}
	if got := said(list(t, s)); !strings.Contains(got, "Voices refused") || !strings.Contains(got, "Old maps stored") {
		t.Errorf("keys = %s", got)
	}
	// Its replacement has a version, so the old verdict is not about it.
	keys.old = false
	if got := said(list(t, s)); !strings.Contains(got, "Voices stored") {
		t.Errorf("keys = %s", got)
	}
}

func TestAKeyThatCannotBeTriedIsNotUsed(t *testing.T) {
	s, keys := service(t)
	status := http.StatusOK
	seen := providedBy(t, &status)
	for id, want := range map[string]error{"nowhere": ErrNotFound, "signing": ErrNotFound, "missing": ErrNoCheck} {
		if _, err := s.Check(t.Context(), id, ""); !errors.Is(err, want) {
			t.Errorf("%s = %v, want %v", id, err, want)
		}
	}
	delete(keys.values, "stored:value")
	if _, err := s.Check(t.Context(), "stored", ""); !errors.Is(err, ErrNotStored) {
		t.Errorf("a key that is not here = %v", err)
	}
	keys.locked = true
	if _, err := s.Check(t.Context(), "stored", ""); !errors.Is(err, ErrStore) {
		t.Errorf("a locked store = %v", err)
	}
	if seen.URL != nil {
		t.Errorf("a provider was asked: %s", seen.URL)
	}
}

// slowRing answers after a while, and only then.
type slowRing struct {
	*ring
	ready chan struct{}
}

func (r slowRing) Look(ctx context.Context, logicalID, field string) (Stored, error) {
	select {
	case <-r.ready:
		return r.ring.Look(ctx, logicalID, field)
	case <-ctx.Done():
		return Stored{}, ctx.Err()
	}
}

func TestASlowStoreIsNotCalledLocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, keys := service(t)
		slow := slowRing{keys, make(chan struct{})}
		s.Store = slow
		began := time.Now()
		if got := list(t, s); said(got) != "Archive not_known, Voices not_known, Weather not_known" || got.Trouble != "" {
			t.Errorf("answer = %s, %q", said(got), got.Trouble)
		}
		if took := time.Since(began); took != listPatience {
			t.Errorf("it took %s", took)
		}
		// The looks went on, so a list that finds the store slow again has them.
		close(slow.ready)
		synctest.Wait()
		s.Store = slowRing{keys, make(chan struct{})}
		if got := list(t, s); said(got) != "Weather missing, Archive missing, Old maps stored, Voices stored" {
			t.Errorf("answer = %s", said(got))
		}
		time.Sleep(lookPatience)
	})
}

// A mistake in the data would send a key to the wrong place.
func TestProviderDataIsSound(t *testing.T) {
	var starts int
	for key, one := range providers {
		id, field, ok := strings.Cut(key, ":")
		if !ok || id == "" || field == "" {
			t.Errorf("%q names no key", key)
		}
		starts += len(one.StartsWith)
		if one.Check == nil {
			continue
		}
		if !strings.HasPrefix(one.Check.URL, "https://") || one.Check.Header == "" {
			t.Errorf("%s would send a key to %q in %q", key, one.Check.URL, one.Check.Header)
		}
	}
	if starts == 0 {
		t.Error("no provider says how its keys start")
	}
}
