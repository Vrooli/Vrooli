// Package guides stores time-limited, read-only snapshots. A shared guide
// contains only exported text and a rendered PNG, never the editable record.
package guides

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Snapshot struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Icon  string `json:"icon"`
}

var (
	ErrMissingText = errors.New("Include guide text.")
	ErrInvalidIcon = errors.New("Include a valid PNG no larger than 2048 pixels per side.")
	shareID        = regexp.MustCompile(`^[A-Z2-7]{26}$`)
)

const lifetime = 30 * 24 * time.Hour
const prefix = "data:image/png;base64,"

type Shares struct {
	Root func() (string, error)
	Now  func() time.Time
}

// Validate at both edges. A restored snapshot must meet the same contract
// as newly shared content before its icon can become a trusted template URL.
func (g *Snapshot) normalize() error {
	if strings.TrimSpace(g.Text) == "" {
		return ErrMissingText
	}
	if g.Icon != "" {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(g.Icon, prefix))
		if err != nil {
			return ErrInvalidIcon
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width > 2048 || cfg.Height > 2048 {
			return ErrInvalidIcon
		}
		if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
			return ErrInvalidIcon
		}
		g.Icon = prefix + base64.StdEncoding.EncodeToString(raw)
	}
	return nil
}

func (s Shares) Save(g Snapshot) (string, error) {
	if err := g.normalize(); err != nil {
		return "", err
	}
	root, err := s.Root()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "shares")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	s.expire(dir)
	id := rand.Text()
	data, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, id)
	if err = os.WriteFile(path, data, 0600); err != nil {
		return "", err
	}
	return id, nil
}

// Cleanup is opportunistic. Load enforces expiry even if cleanup cannot run.
func (s Shares) expire(dir string) {
	entries, _ := os.ReadDir(dir)
	now := s.Now()
	for _, entry := range entries {
		if !shareID.MatchString(entry.Name()) {
			continue
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) >= lifetime {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

func (s Shares) Load(id string) (Snapshot, error) {
	if !shareID.MatchString(id) {
		return Snapshot{}, fs.ErrNotExist
	}
	root, err := s.Root()
	if err != nil {
		return Snapshot{}, err
	}
	path := filepath.Join(root, "shares", id)
	info, err := os.Lstat(path)
	if err != nil {
		return Snapshot{}, err
	}
	if !info.Mode().IsRegular() || s.Now().Sub(info.ModTime()) >= lifetime {
		return Snapshot{}, fs.ErrNotExist
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	var g Snapshot
	if err = json.Unmarshal(data, &g); err != nil {
		return Snapshot{}, err
	}
	if err := g.normalize(); err != nil {
		return Snapshot{}, err
	}
	return g, nil
}
