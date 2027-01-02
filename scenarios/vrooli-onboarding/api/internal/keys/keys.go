// Package keys lists the keys a person has to bring. It joins what apps ask for
// with what the key store says. A value passes through here only on its way to
// the provider it belongs to, and is never kept, logged or answered.
package keys

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	fileName = "keys-tried.json"
	// askTogether is how many keys the store is asked about at once.
	askTogether = 16
	// listPatience is how long a list waits for the store. Looks that take longer
	// go on for lookPatience, and the next list has them.
	listPatience = 3 * time.Second
	lookPatience = 30 * time.Second
	tryPatience  = 10 * time.Second
)

var (
	// ErrNotFound is returned for a key that nothing here asks for.
	ErrNotFound = errors.New("no app here asks for this key")
	ErrHalf     = errors.New("a key is named by its address and its field together")
	// ErrNotStored is returned when there is no key to try.
	ErrNotStored = errors.New("this key is not here yet")
	// ErrNoCheck is returned for a provider that has no free way to try a key.
	ErrNoCheck = errors.New("this key can only be tried by using it")
	// ErrSilent means that nobody knows whether the key works.
	ErrSilent = errors.New("they gave no clear answer, so we do not know whether the key works. Try again later")
	// ErrStore means that the store did not give the key.
	ErrStore = errors.New(storeTrouble)
)

const storeTrouble = "The place where your keys are kept does not answer. Unlock it, then look again."

// Stored is what the key store says about one key, without the key.
type Stored struct {
	Here bool
	// Version changes when another key is stored in its place. A key from before
	// there were versions has none, and gets one as soon as it is replaced.
	Version string
}

// Store is where keys are kept. An error means that it did not answer.
type Store interface {
	// Refresh comes before the first look of every request.
	Refresh()
	Look(ctx context.Context, logicalID, field string) (Stored, error)
	// Use hands over one key, for one try.
	Use(ctx context.Context, logicalID, field string) (string, error)
}

// Asked lists the keys that apps here ask for.
type Asked interface {
	Keys(ctx context.Context) ([]library.KeyUse, error)
	ThisComputer() *libraryv1.Computer
}

// Service answers about keys. Dir is the folder for what trying them showed.
type Service struct {
	Asked  Asked
	Store  Store
	Dir    func(context.Context) (string, error)
	Now    func() time.Time
	Client *http.Client

	mu     sync.Mutex
	places chan struct{}
	// seen is what the store said last, for when it is slow.
	seen map[string]Stored
}

// tried is what a provider said about one version of a key.
type tried struct {
	Version string    `json:"version"`
	Refused bool      `json:"refused,omitempty"`
	At      time.Time `json:"at"`
}

func address(logicalID, field string) string { return logicalID + ":" + field }

// List answers the keys a person brings: those an app wants, and those that are
// here already. With an address it answers that one key, wanted or not, as long as
// something on this computer knows it.
func (s *Service) List(ctx context.Context, logicalID, field string) (*keysv1.ListKeysResponse, error) {
	one := logicalID != "" || field != ""
	if one && (logicalID == "" || field == "") {
		return nil, ErrHalf
	}
	uses, err := s.Asked.Keys(ctx)
	if err != nil {
		return nil, err
	}
	answer := &keysv1.ListKeysResponse{Computer: s.Asked.ThisComputer()}
	var theirs []library.KeyUse
	for _, use := range uses {
		switch {
		case !use.Own:
			if !one || use.LogicalID == logicalID && use.Field == field {
				theirs = append(theirs, use)
			}
		case len(use.WantedBy) > 0:
			answer.OwnCount++
		}
	}
	if one && len(theirs) == 0 {
		return nil, ErrNotFound
	}
	s.Store.Refresh()
	found, locked := s.look(ctx, theirs)
	before := s.read(ctx)
	for index, use := range theirs {
		if !one && len(use.WantedBy) == 0 && (found[index] == nil || !found[index].Here) {
			continue
		}
		answer.Keys = append(answer.Keys, describe(use, found[index], before[address(use.LogicalID, use.Field)]))
	}
	if locked {
		answer.Trouble = storeTrouble
	}
	slices.SortStableFunc(answer.Keys, func(a, b *keysv1.Key) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return answer, nil
}

// rank puts first what keeps an app from working.
func rank(key *keysv1.Key) int {
	needed := slices.ContainsFunc(key.WantedBy, func(link *libraryv1.Link) bool { return link.Required })
	if key.State == keysv1.KeyState_KEY_STATE_REFUSED || (key.State == keysv1.KeyState_KEY_STATE_MISSING && needed) {
		return 0
	}
	return 1
}

// look asks the store about every key at the same time. Nothing is found for a key
// that it did not answer about. A store that is only slow is not locked: then what
// it said before counts, and the looks go on for the next list.
func (s *Service) look(ctx context.Context, uses []library.KeyUse) (found []*Stored, locked bool) {
	type said struct {
		index  int
		stored Stored
		err    error
	}
	s.mu.Lock()
	if s.places == nil {
		s.places, s.seen = make(chan struct{}, askTogether), map[string]Stored{}
	}
	s.mu.Unlock()
	answers := make(chan said, len(uses))
	longer, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookPatience)
	var looks sync.WaitGroup
	for index, use := range uses {
		looks.Go(func() {
			select {
			case s.places <- struct{}{}:
				defer func() { <-s.places }()
			case <-longer.Done():
				return
			}
			stored, err := s.Store.Look(longer, use.LogicalID, use.Field)
			s.remember(address(use.LogicalID, use.Field), stored, err)
			answers <- said{index, stored, err}
		})
	}
	go func() { looks.Wait(); cancel() }()

	found = make([]*Stored, len(uses))
	answered := make([]bool, len(uses))
	enough := time.NewTimer(listPatience)
	defer enough.Stop()
	for range uses {
		select {
		case one := <-answers:
			answered[one.index] = true
			if one.err != nil {
				locked = true
			} else {
				found[one.index] = &one.stored
			}
			continue
		case <-enough.C:
		case <-ctx.Done():
		}
		break
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, use := range uses {
		if before, ok := s.seen[address(use.LogicalID, use.Field)]; ok && !answered[index] {
			found[index] = &before
		}
	}
	return found, locked
}

func (s *Service) remember(key string, stored Stored, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		delete(s.seen, key)
		return
	}
	s.seen[key] = stored
}

func describe(use library.KeyUse, stored *Stored, last tried) *keysv1.Key {
	about := providers[address(use.LogicalID, use.Field)]
	key := &keysv1.Key{
		LogicalId: use.LogicalID, Field: use.Field, Name: use.Name, Line: use.Line, ObtainUrl: use.ObtainURL,
		WantedBy: use.WantedBy, StartsWith: about.StartsWith, CanCheck: about.Check != nil,
	}
	switch {
	case stored == nil:
		key.State = keysv1.KeyState_KEY_STATE_NOT_KNOWN
	case !stored.Here:
		key.State = keysv1.KeyState_KEY_STATE_MISSING
	default:
		key.State = keysv1.KeyState_KEY_STATE_STORED
		// What was said about an earlier key says nothing about this one.
		if !last.At.IsZero() && last.Version == stored.Version {
			key.CheckedAt = timestamppb.New(last.At)
			if last.Refused {
				key.State = keysv1.KeyState_KEY_STATE_REFUSED
			}
		}
	}
	return key
}

// Check tries a stored key once at its own provider, with a question that costs
// nothing, and remembers the answer.
func (s *Service) Check(ctx context.Context, logicalID, field string) (*keysv1.CheckKeyResponse, error) {
	uses, err := s.Asked.Keys(ctx)
	if err != nil {
		return nil, err
	}
	if field == "" {
		field = "value"
	}
	at := slices.IndexFunc(uses, func(use library.KeyUse) bool { return !use.Own && use.LogicalID == logicalID && use.Field == field })
	if at < 0 {
		return nil, ErrNotFound
	}
	about := providers[address(logicalID, field)]
	if about.Check == nil {
		return nil, ErrNoCheck
	}
	s.Store.Refresh()
	stored, err := s.Store.Look(ctx, logicalID, field)
	if err != nil {
		return nil, errors.Join(ErrStore, err)
	}
	if !stored.Here {
		return nil, ErrNotStored
	}
	value, err := s.Store.Use(ctx, logicalID, field)
	if err != nil {
		return nil, errors.Join(ErrStore, err)
	}
	refused, err := about.Check.try(ctx, s.Client, value)
	if err != nil {
		return nil, err
	}
	now := tried{Version: stored.Version, Refused: refused, At: s.Now().UTC().Truncate(time.Second)}
	if err := s.write(ctx, address(logicalID, field), now); err != nil {
		return nil, err
	}
	return &keysv1.CheckKeyResponse{Key: describe(uses[at], &stored, now)}, nil
}

func (s *Service) path(ctx context.Context) (string, error) {
	dir, err := s.Dir(ctx)
	return filepath.Join(dir, fileName), err
}

// read answers nothing when the file is lost or damaged: then a key was simply
// not tried yet.
func (s *Service) read(ctx context.Context) map[string]tried {
	all := map[string]tried{}
	path, err := s.path(ctx)
	if err != nil {
		return all
	}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &all) != nil {
		return map[string]tried{}
	}
	return all
}

func (s *Service) write(ctx context.Context, key string, now tried) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.path(ctx)
	if err != nil {
		return err
	}
	all := s.read(ctx)
	all[key] = now
	data, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("remember that the key was tried: %w", err)
	}
	return storage.WriteFileAtomic(path, data, 0o600)
}

//go:embed providers.json
var providerData []byte

// provider is what is known about the keys of one provider. It is data: nothing
// in this program knows a provider by name.
type provider struct {
	Keys       []string `json:"keys"`
	StartsWith []string `json:"starts_with"`
	Check      *check   `json:"check"`
}

// check is a question to a provider that only a working key gets answered, and
// that costs nothing.
type check struct {
	URL    string            `json:"url"`
	Header string            `json:"header"`
	Before string            `json:"before"`
	Also   map[string]string `json:"also"`
	// Refused are the answers that mean that the key is not good. Without them it
	// is 401. Any other answer that is not a success says nothing about the key.
	Refused []int `json:"refused"`
}

var providers = readProviders(providerData)

func readProviders(data []byte) map[string]provider {
	var list []provider
	if err := json.Unmarshal(data, &list); err != nil {
		panic("keys: providers.json: " + err.Error())
	}
	byKey := map[string]provider{}
	for _, one := range list {
		for _, key := range one.Keys {
			byKey[key] = one
		}
	}
	return byKey
}

// try asks the provider. The key goes to that one address and nowhere else, so an
// answer that points to another place is not followed.
func (c *check) try(ctx context.Context, client *http.Client, value string) (refused bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, tryPatience)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return false, errors.New("this key cannot be tried")
	}
	request.Header.Set(c.Header, c.Before+strings.TrimSpace(value))
	for name, text := range c.Also {
		request.Header.Set(name, text)
	}
	if client == nil {
		client = http.DefaultClient
	}
	once := *client
	once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := once.Do(request)
	if err != nil {
		// The error of the transport is left out: it can repeat what was sent.
		return false, ErrSilent
	}
	defer response.Body.Close()
	bad := c.Refused
	if len(bad) == 0 {
		bad = []int{http.StatusUnauthorized}
	}
	switch {
	case slices.Contains(bad, response.StatusCode):
		return true, nil
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return false, nil
	default:
		return false, ErrSilent
	}
}
