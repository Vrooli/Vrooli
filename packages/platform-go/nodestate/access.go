package nodestate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The computer that this one joined runs it: joining is the yes to everything.
// Only a person at this computer can limit that, and only a person at this
// computer lifts it. The limit is kept in the agent's state folder. The agent,
// Vrooli Bridge and the apps of this computer all read it there. When the other
// side needs more, it asks, and the answer is kept there too.

// Levels, the lowest first. A computer without a limit is at LevelFull.
const (
	LevelLook    = "look-only"
	LevelOperate = "operate"
	LevelFull    = "full-control"
)

// LimitedHere starts every refusal by a limit. The agent sends it, and Vrooli
// Bridge on the other computer knows it by this.
const LimitedHere = "a person at that computer limited it: "

// Levels lists them, the lowest first.
func Levels() []string { return []string{LevelLook, LevelOperate, LevelFull} }

const (
	accessDirName      = "access"
	accessAskSuffix    = ".ask.json"
	accessAnswerSuffix = ".answer.json"
	accessLimitFile    = "limit.json"
)

var (
	ErrAskNotFound = errors.New("nobody asks this any more")
	ErrAskAnswered = errors.New("this was answered already")
)

// AccessAsk is a question for more rights, as it arrived.
type AccessAsk struct {
	ID        string    `json:"id"`
	Level     string    `json:"level"`
	Reason    string    `json:"reason"`
	AskedBy   string    `json:"asked_by"`
	AskedAt   time.Time `json:"asked_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AccessAnswer is what a person here said.
type AccessAnswer struct {
	Allowed    bool      `json:"allowed"`
	AnsweredBy string    `json:"answered_by"`
	AnsweredAt time.Time `json:"answered_at"`
}

// AccessEntry is a question with its answer, if there is one.
type AccessEntry struct {
	AccessAsk
	Answer *AccessAnswer
}

// AccessLimit is the most that the computer this one joined may do here, and who
// said so.
type AccessLimit struct {
	Level string    `json:"level"`
	SetBy string    `json:"set_by"`
	SetAt time.Time `json:"set_at"`
}

// valid refuses what could leave the folder or cannot be shown.
func (a AccessAsk) valid() error {
	if a.ID == "" || len(a.ID) > 64 || strings.ContainsFunc(a.ID, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-'
	}) {
		return errors.New("the question has no usable id")
	}
	if a.Level != LevelOperate && a.Level != LevelFull {
		return fmt.Errorf("%q is not a level that can be asked for", a.Level)
	}
	if a.ExpiresAt.IsZero() {
		return errors.New("the question has no end")
	}
	return nil
}

func accessPath(stateDir, name string) string { return filepath.Join(stateDir, accessDirName, name) }

// KeepAccessAsk stores a question until somebody answers or it ends. When it comes
// again the first one stays, so nobody says yes to something else than they read.
func KeepAccessAsk(stateDir string, ask AccessAsk) error {
	if err := ask.valid(); err != nil {
		return err
	}
	if _, err := os.Lstat(accessPath(stateDir, ask.ID+accessAskSuffix)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return writeAccess(accessPath(stateDir, ask.ID+accessAskSuffix), ask)
}

// AccessAsks lists the questions, the oldest first.
func AccessAsks(stateDir string) ([]AccessEntry, error) {
	names, err := filepath.Glob(accessPath(stateDir, "*"+accessAskSuffix))
	if err != nil {
		return nil, err
	}
	var entries []AccessEntry
	for _, name := range names {
		var entry AccessEntry
		if err := readAccess(name, &entry.AccessAsk); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		if entry.valid() != nil || entry.ID+accessAskSuffix != filepath.Base(name) {
			continue
		}
		var answer AccessAnswer
		switch err := readAccess(accessPath(stateDir, entry.ID+accessAnswerSuffix), &answer); {
		case err == nil:
			entry.Answer = &answer
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b AccessEntry) int { return a.AskedAt.Compare(b.AskedAt) })
	return entries, nil
}

// AnswerAccessAsk records what a person here said. The caller has made sure that
// it is a person. A yes lifts the limit to the level that was asked, and never
// lowers it.
func AnswerAccessAsk(stateDir, id string, allow bool, by string, now time.Time) (AccessEntry, error) {
	entries, err := AccessAsks(stateDir)
	if err != nil {
		return AccessEntry{}, err
	}
	at := slices.IndexFunc(entries, func(entry AccessEntry) bool { return entry.ID == id })
	if at < 0 || !now.Before(entries[at].ExpiresAt) {
		return AccessEntry{}, ErrAskNotFound
	}
	entry := entries[at]
	if entry.Answer != nil {
		return entry, ErrAskAnswered
	}
	answer := AccessAnswer{Allowed: allow, AnsweredBy: by, AnsweredAt: now.UTC()}
	if allow {
		// This computer's own record comes first: the other side is told of nothing
		// that is not true here. A record that cannot be read is replaced.
		if has, _ := AllowedLevel(stateDir); slices.Index(Levels(), has) < slices.Index(Levels(), entry.Level) {
			if err := LimitAccess(stateDir, entry.Level, by, now); err != nil {
				return AccessEntry{}, err
			}
		}
	}
	if err := writeAccess(accessPath(stateDir, id+accessAnswerSuffix), answer); err != nil {
		return AccessEntry{}, err
	}
	entry.Answer = &answer
	return entry, nil
}

// ForgetAccessAsk removes a question that is over. The limit stays as it is.
func ForgetAccessAsk(stateDir, id string) error {
	if (AccessAsk{ID: id, Level: LevelOperate, ExpiresAt: time.Unix(1, 0)}).valid() != nil {
		return ErrAskNotFound
	}
	var failures []error
	for _, suffix := range []string{accessAskSuffix, accessAnswerSuffix} {
		if err := os.Remove(accessPath(stateDir, id+suffix)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// LimitAccess sets the most that the other computer may do here. LevelFull takes
// the limit away. The caller has made sure that a person at this computer says it.
func LimitAccess(stateDir, level, by string, now time.Time) error {
	if stateDir == "" {
		return errors.New("this computer has no place for its limit")
	}
	path := accessPath(stateDir, accessLimitFile)
	switch level {
	case LevelFull:
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	case LevelLook, LevelOperate:
		return writeAccess(path, AccessLimit{Level: level, SetBy: by, SetAt: now.UTC()})
	}
	return fmt.Errorf("%q is not a level: use one of %s", level, strings.Join(Levels(), ", "))
}

// ReadAccessLimit answers the limit, or nil when there is none. A record that
// cannot be read may have been any limit, so it counts as the lowest: then there
// is a limit and an error.
func ReadAccessLimit(stateDir string) (*AccessLimit, error) {
	if stateDir == "" {
		return nil, nil
	}
	var limit AccessLimit
	err := readAccess(accessPath(stateDir, accessLimitFile), &limit)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && limit.Level != LevelLook && limit.Level != LevelOperate {
		err = fmt.Errorf("%q is not a limit", limit.Level)
	}
	if err != nil {
		return &AccessLimit{Level: LevelLook}, fmt.Errorf("the limit of this computer cannot be read, so others may only look: %w", err)
	}
	return &limit, nil
}

// AllowedLevel is what the computer that this one joined may do here. With an
// error it is LevelLook, and that is what counts.
func AllowedLevel(stateDir string) (string, error) {
	limit, err := ReadAccessLimit(stateDir)
	if limit == nil {
		return LevelFull, err
	}
	return limit.Level, err
}

func readAccess(path string, into any) error {
	data, err := os.ReadFile(path) // #nosec G304 -- the agent's own state folder.
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return nil
}

func writeAccess(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".access-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(append(data, '\n'))
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// CallerProof is what the control plane signs to say which person asks for one
// call. The prefix keeps it apart from everything else that key signs.
func CallerProof(caller []byte) []byte {
	return append([]byte("vrooli/caller/v1\x00"), caller...)
}

// Headers that the agent puts on every call it carries to an app on this
// computer. Such a call comes from this computer's own address, so an app must
// not take it for a person who sits here.
const (
	CarriedHeader = "Vrooli-Carried"
	CallerHeader  = "Vrooli-Caller"
)

// CarriedEnv marks a command that the agent runs for another computer. The
// command line of Vrooli Bridge turns it into CarriedHeader.
const CarriedEnv = "VROOLI_CARRIED"
