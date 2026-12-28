package foldercarry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/folders"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// record is what this node remembers about one transfer. It is on disk before
// the work starts, because the control plane may be off when it matters.
type record struct {
	ID     string                 `json:"id"`
	Action channelv1.FolderAction `json:"action"`
	// Path is the resolved full path. It is empty when giving a held folder.
	Path        string               `json:"path,omitempty"`
	IfThere     folders.IfThere      `json:"if_there,omitempty"`
	Description *folders.Description `json:"description,omitempty"`

	Settings    int64     `json:"settings,omitempty"`
	LeaveAt     time.Time `json:"leave_at,omitzero"`
	Peer        *peer     `json:"peer,omitempty"`
	ExpectBytes int64     `json:"expect_bytes,omitempty"`
	// Asked means the control plane wants the folder now, whatever LeaveAt says.
	Asked bool `json:"asked,omitempty"`

	// LeaveOutHome leaves out folders that are home and unchanged.
	LeaveOutHome bool `json:"leave_out_home,omitempty"`
	// ReadAt is when reading the folder for Offer began.
	ReadAt time.Time `json:"read_at,omitzero"`

	// Offer is the signed description of a folder this node gives or holds.
	Offer *folders.Offer `json:"offer,omitempty"`
	// Done is where the folder ended up here, for one this node took or holds.
	Done string `json:"done,omitempty"`
	// Given means the other side has read the folder back.
	Given     bool      `json:"given,omitempty"`
	ChangedAt time.Time `json:"changed_at"`
}

type peer struct {
	NodeID    string   `json:"node_id"`
	PublicKey []byte   `json:"public_key"`
	Addresses []string `json:"addresses,omitempty"`
}

// keepRecords is how long a finished or abandoned transfer is remembered, so
// a late repeat of its command is answered instead of done again.
const keepRecords = 30 * 24 * time.Hour

// holding means that another computer's files are here and whole.
func (r record) holding() bool {
	return r.Action == channelv1.FolderAction_FOLDER_ACTION_HOLD && r.Done != ""
}

// settled means that this computer's part is done: the folder is in place
// here, or the other side has it. Saying so again takes no right.
func (r record) settled() bool { return r.Done != "" || r.Given }

func validID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_'
	})
}

func (c *Carrier) recordFile(id string) string { return filepath.Join(c.stateDir, id+".json") }

// workDir holds a transfer's manifest and hashes.
func (c *Carrier) workDir(id string) string { return filepath.Join(c.stateDir, id+".work") }

// waitingDir holds another node's folder. It is outside the files folder, so
// no command can name it.
func (c *Carrier) waitingDir(id string) string {
	return filepath.Join(c.stateDir, "waiting", id, "files")
}

func (c *Carrier) save(r record) error {
	r.ChangedAt = c.now().UTC()
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.stateDir, 0o700); err != nil {
		return err
	}
	name := c.recordFile(r.ID)
	if err := os.WriteFile(name+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(name+".new", name)
}

func (c *Carrier) load() []record {
	names, _ := filepath.Glob(filepath.Join(c.stateDir, "*.json"))
	var records []record
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		var r record
		if json.Unmarshal(data, &r) != nil || r.ID+".json" != filepath.Base(name) || !validID(r.ID) {
			c.logger.Printf("folders: %s is not readable and is left alone", name)
			continue
		}
		records = append(records, r)
	}
	return records
}

func (c *Carrier) erase(id string) error {
	if err := os.RemoveAll(c.workDir(id)); err != nil {
		return err
	}
	if err := folders.RemoveTree(filepath.Dir(c.waitingDir(id))); err != nil {
		return err
	}
	if err := os.Remove(c.recordFile(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
