package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Read documents and revisions together. Release the store lock before sending
// the response so a slow client cannot stall the next edit.
func (s *store) library() (doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.metadata()
	if err != nil {
		return nil, err
	}
	revisions := map[string]string{"$settings": revision(result["settings"].(doc))}
	all := []doc{}
	dirs, err := os.ReadDir(filepath.Join(s.root, "brands"))
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || !validID.MatchString(dir.Name()) {
			continue
		}
		b, err := read(filepath.Join(s.root, "brands", dir.Name(), "brand.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if b["archived"] != true {
			revisions[dir.Name()] = revision(b)
			all = append(all, b)
		}
	}
	result["brands"] = all
	result["revisions"] = revisions
	return result, nil
}

func (s *store) metadata() (doc, error) {
	var result = doc{"settings": doc{}, "studies": doc{}}
	for _, key := range []string{"settings", "studies"} {
		d, err := read(filepath.Join(s.root, key+".json"))
		if err == nil {
			result[key] = d
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return result, nil
}
