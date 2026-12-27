package setup

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"time"
)

// KeyFile writes what the key store holds into one locked file.
type KeyFile interface {
	// Write gives a file that only words opens, and says how many keys are in it.
	// It gives one only after the file was opened with those words again. name is
	// what the file is called on the way.
	Write(ctx context.Context, words, name string) (file []byte, keys int, err error)
}

// Sheet is what a person keeps away from this computer: a file with its saved
// keys, among them those that open its copies. The words that open it stay with
// the person. Neither is kept here.
type Sheet struct {
	File     []byte
	FileName string
	Keys     int
	MadeAt   time.Time
}

// ErrOldVrooli says that the installed vrooli is from before recovery sheets.
var ErrOldVrooli = errors.New("this comes with the next Vrooli update")

// ErrNoSheet is returned when no file came that the words open.
var ErrNoSheet = errors.New("the key store gave no file that opens, so no sheet was made")

// ErrWords is returned for words that are too weak to lock every key with.
var ErrWords = errors.New("the words for a sheet are six groups of four letters and digits")

// Six groups of four letters, each one of 32: 120 bits.
var sheetWords = regexp.MustCompile(`^([A-Z2-7]{4}-){5}[A-Z2-7]{4}$`)

// ValidWords says whether words are strong enough to lock keys with.
func ValidWords(words string) bool { return sheetWords.MatchString(words) }

// MakeSheet locks the saved keys into a new file that words opens. It can be
// asked again: each sheet opens its own file only.
func (s *Service) MakeSheet(ctx context.Context, words string) (Sheet, error) {
	if !ValidWords(words) {
		return Sheet{}, ErrWords
	}
	if s.Keys == nil {
		return Sheet{}, ErrNoSheet
	}
	now := s.Now().UTC()
	sheet := Sheet{FileName: "vrooli-keys-" + now.Format("2006-01-02") + ".recovery", MadeAt: now}
	var err error
	if sheet.File, sheet.Keys, err = s.Keys.Write(ctx, words, sheet.FileName); err != nil {
		slog.WarnContext(ctx, "no recovery sheet was made", "error", err)
		if errors.Is(err, ErrOldVrooli) {
			return Sheet{}, ErrOldVrooli
		}
		return Sheet{}, ErrNoSheet
	}
	return sheet, nil
}
