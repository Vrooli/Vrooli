package auth

import (
	"bytes"
	"fmt"
	"unicode/utf8"
)

// What a person supplies for an unlock method.
const (
	SecretNone    = "none"
	SecretDigits  = "digits"
	SecretText    = "text"
	SecretPattern = "pattern"
)

const MethodSwipe = "swipe"

// UnlockMethod describes one way a lock screen opens. The list is the single
// description shared by validation, the strategy adapters and the setup form.
// A pattern is written as the dots it visits, numbered 1 to 9 from the top
// left, the same form Android's own lock settings tool accepts.
type UnlockMethod struct {
	ID        string `json:"id"`
	Secret    string `json:"secret"`
	MinLength int    `json:"min_length,omitempty"`
	MaxLength int    `json:"max_length,omitempty"`
}

var unlockMethods = []UnlockMethod{
	{ID: MethodSwipe, Secret: SecretNone},
	{ID: MethodPIN, Secret: SecretDigits, MinLength: 4, MaxLength: 16},
	{ID: MethodPassword, Secret: SecretText, MinLength: 4, MaxLength: 16},
	{ID: MethodPattern, Secret: SecretPattern, MinLength: 4, MaxLength: 9},
}

// UnlockMethods lists the methods a person can choose, in display order.
func UnlockMethods() []UnlockMethod { return append([]UnlockMethod(nil), unlockMethods...) }

// LookupUnlockMethod resolves a stored method name. Profiles written before
// the list existed call a PIN a numeric passcode.
func LookupUnlockMethod(id string) (UnlockMethod, bool) {
	if id == MethodNumeric {
		id = MethodPIN
	}
	for _, method := range unlockMethods {
		if method.ID == id {
			return method, true
		}
	}
	return UnlockMethod{}, false
}

// Check reports whether secret has the form this method enters. It never
// echoes the value.
func (m UnlockMethod) Check(secret []byte) error {
	if m.Secret == SecretNone {
		if len(secret) != 0 {
			return fmt.Errorf("%s takes no code", m.ID)
		}
		return nil
	}
	if !utf8.Valid(secret) {
		return fmt.Errorf("%s must be text", m.ID)
	}
	if length := utf8.RuneCount(secret); length < m.MinLength || length > m.MaxLength {
		return fmt.Errorf("%s must have %d to %d characters", m.ID, m.MinLength, m.MaxLength)
	}
	// The credential store trims surrounding space, so a code cannot rely on it.
	if len(secret) != len(bytes.TrimSpace(secret)) {
		return fmt.Errorf("%s cannot start or end with a space", m.ID)
	}
	seen := map[byte]bool{}
	for _, c := range secret {
		switch m.Secret {
		case SecretDigits:
			if c < '0' || c > '9' {
				return fmt.Errorf("%s must contain digits only", m.ID)
			}
		case SecretPattern:
			if c < '1' || c > '9' || seen[c] {
				return fmt.Errorf("%s must visit each of its dots at most once", m.ID)
			}
			seen[c] = true
		case SecretText:
			if c < 0x20 || c > 0x7e {
				return fmt.Errorf("%s must use printable keyboard characters", m.ID)
			}
		}
	}
	return nil
}
