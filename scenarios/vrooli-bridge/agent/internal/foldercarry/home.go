package foldercarry

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/folders"
)

// homeNote remembers a folder in the files folder that the control plane has
// read back whole. The record of its transfer is forgotten soon after, and
// this is what later keeps it from travelling twice.
type homeNote struct {
	Path string `json:"path"`
	// ReadAt is when reading it began. The manifest beside this note lists
	// what was there.
	ReadAt time.Time `json:"read_at"`
}

func (c *Carrier) homeDir() string { return filepath.Join(c.stateDir, "home") }

// noteHome is for folders that a transfer made. A folder somebody made by
// hand is copied whenever it is asked for.
func (c *Carrier) noteHome(r record) {
	if r.Path == "" || filepath.Dir(r.Path) != c.filesDir || !folders.MadeByTransfer(r.Path) {
		return
	}
	if err := c.writeHome(r); err != nil {
		c.logger.Printf("folders: %s may be copied again: %v", r.Path, err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, j := range c.jobs {
		j.mu.Lock()
		if j.record.LeaveOutHome {
			j.sizedAt = time.Time{}
			j.poke()
		}
		j.mu.Unlock()
	}
}

func (c *Carrier) writeHome(r record) error {
	if err := os.MkdirAll(c.homeDir(), 0o700); err != nil {
		return err
	}
	list, err := os.ReadFile(folders.ManifestIn(c.workDir(r.ID)))
	if err != nil {
		return err
	}
	note, err := json.Marshal(homeNote{Path: r.Path, ReadAt: r.ReadAt})
	if err != nil {
		return err
	}
	name := filepath.Join(c.homeDir(), r.ID)
	if err := os.WriteFile(name+".manifest", list, 0o600); err != nil {
		return err
	}
	return os.WriteFile(name+".json", note, 0o600)
}

// home names the folders in the files folder that are home and have not
// changed since. In doubt a folder is not among them.
func (c *Carrier) home(ctx context.Context) []string {
	notes, _ := filepath.Glob(filepath.Join(c.homeDir(), "*.json"))
	var out []string
	for _, name := range notes {
		var note homeNote
		data, err := os.ReadFile(name)
		if err != nil || json.Unmarshal(data, &note) != nil || filepath.Dir(note.Path) != c.filesDir {
			continue
		}
		list := name[:len(name)-len(".json")] + ".manifest"
		if _, err := os.Lstat(note.Path); os.IsNotExist(err) {
			_ = os.Remove(name)
			_ = os.Remove(list)
			continue
		}
		if folders.MadeByTransfer(note.Path) && folders.Unchanged(ctx, note.Path, list, note.ReadAt) {
			out = append(out, filepath.Base(note.Path))
		}
	}
	return out
}

// leaveOut is what a transfer does not have to carry.
func (c *Carrier) leaveOut(ctx context.Context, r record) []string {
	if !r.LeaveOutHome || r.Path != c.filesDir {
		return nil
	}
	return c.home(ctx)
}
