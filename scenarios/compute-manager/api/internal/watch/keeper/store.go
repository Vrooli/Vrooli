package keeper

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/encoding/protojson"
)

// state is everything the watcher must still know after a restart.
type state struct {
	// Seq rises with every save, so the newer of two good copies is known.
	Seq  int64
	List *watchv1.WatchList
	// Results holds the latest result for each rental.
	Results map[string]*kept
	// Seen lists things this watcher's key has looked at and found. Only for
	// those can "not found" later mean gone.
	Seen map[string]bool
}

type kept struct {
	Result *watchv1.WatchResult
	// Taken is set once the sender has stored it.
	Taken bool
}

func emptyState() *state {
	return &state{List: &watchv1.WatchList{}, Results: map[string]*kept{}, Seen: map[string]bool{}}
}

// Two copies, each written whole. A list is confirmed only after both hold it,
// so whichever copy survives a power cut is either the confirmed list or a
// newer one that nobody was told about.
var copies = [2]string{"list-a.json", "list-b.json"}

type store struct{ dir string }

type envelope struct {
	Sum  string `json:"sha256"`
	Body string `json:"body"`
}

type body struct {
	Seq     int64           `json:"seq"`
	List    json.RawMessage `json:"list"`
	Results []keptBody      `json:"results,omitempty"`
	Seen    []string        `json:"seen,omitempty"`
}

type keptBody struct {
	Result json.RawMessage `json:"result"`
	Taken  bool            `json:"taken,omitempty"`
}

// load returns the newest good copy, and the problem with any bad one.
func (s store) load() (*state, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	best := emptyState()
	var problems error
	good := 0
	for _, name := range copies {
		found, err := s.read(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("%s: %w", name, err))
			continue
		}
		good++
		if found.Seq > best.Seq {
			best = found
		}
	}
	if good == 0 && problems != nil {
		return best, fmt.Errorf("no good copy of the list: %w", problems)
	}
	return best, problems
}

func (s store) read(name string) (*state, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return nil, err
	}
	var wrapped envelope
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return nil, fmt.Errorf("damaged: %w", err)
	}
	if sum(wrapped.Body) != wrapped.Sum {
		return nil, errors.New("damaged: checksum differs")
	}
	var in body
	if err := json.Unmarshal([]byte(wrapped.Body), &in); err != nil {
		return nil, fmt.Errorf("damaged: %w", err)
	}
	out := emptyState()
	out.Seq = in.Seq
	lenient := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := lenient.Unmarshal(in.List, out.List); err != nil {
		return nil, fmt.Errorf("damaged list: %w", err)
	}
	for _, item := range in.Results {
		result := &watchv1.WatchResult{}
		if err := lenient.Unmarshal(item.Result, result); err != nil {
			return nil, fmt.Errorf("damaged result: %w", err)
		}
		out.Results[result.GetRentalId()] = &kept{Result: result, Taken: item.Taken}
	}
	for _, key := range in.Seen {
		out.Seen[key] = true
	}
	return out, nil
}

// save writes both copies, one after the other.
func (s store) save(in *state) error {
	in.Seq++
	list, err := protojson.Marshal(in.List)
	if err != nil {
		return err
	}
	out := body{Seq: in.Seq, List: list}
	for _, item := range in.Results {
		result, err := protojson.Marshal(item.Result)
		if err != nil {
			return err
		}
		out.Results = append(out.Results, keptBody{Result: result, Taken: item.Taken})
	}
	for key := range in.Seen {
		out.Seen = append(out.Seen, key)
	}
	text, err := json.Marshal(out)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(envelope{Sum: sum(string(text)), Body: string(text)})
	if err != nil {
		return err
	}
	for _, name := range copies {
		if err := s.write(name, raw); err != nil {
			return fmt.Errorf("save the list: %w", err)
		}
	}
	return nil
}

func (s store) write(name string, raw []byte) error {
	next, err := os.CreateTemp(s.dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	_, err = next.Write(raw)
	if err == nil {
		err = next.Sync()
	}
	if err = errors.Join(err, next.Close()); err != nil {
		return err
	}
	if err := os.Rename(next.Name(), filepath.Join(s.dir, name)); err != nil {
		return err
	}
	// Windows has no way to flush a folder. The rename there is journalled.
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func sum(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}
