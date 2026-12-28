package pairing

import (
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	shortCodeLength = 6
	// shortAlphabet leaves out the letters people confuse with digits.
	shortAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	// At most maxWrongGuesses short codes may be wrong within guessWindow.
	// After that no short code is accepted until the window passes.
	maxWrongGuesses = 10
	guessWindow     = 15 * time.Minute
)

// ErrTooManyAttempts refuses short codes after repeated wrong guesses.
var ErrTooManyAttempts = errors.New("too many wrong pairing codes; wait a few minutes")

func generateShortCode() (string, error) {
	buf := make([]byte, shortCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	// The alphabet's size divides 256, so every character is equally likely.
	for i, b := range buf {
		buf[i] = shortAlphabet[int(b)%len(shortAlphabet)]
	}
	return string(buf), nil
}

// typed removes the spacing and casing a person adds when typing a code.
func typed(code string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code)))
}

func isShortCode(code string) bool { return len(typed(code)) == shortCodeLength }

// normalizeCode reads a short code the way it was meant. Long codes are used
// as sent: their alphabet keeps the letters a short one leaves out.
func normalizeCode(code string) string {
	if !isShortCode(code) {
		return strings.TrimSpace(code)
	}
	return strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(typed(code))
}

// guessLimit counts wrong short codes in the current window.
type guessLimit struct {
	mu    sync.Mutex
	since time.Time
	count int
}

func (g *guessLimit) allowed(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return now.Sub(g.since) >= guessWindow || g.count < maxWrongGuesses
}

func (g *guessLimit) wrong(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now.Sub(g.since) >= guessWindow {
		g.since, g.count = now, 0
	}
	g.count++
}
