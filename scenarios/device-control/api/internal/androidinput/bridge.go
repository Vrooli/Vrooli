// Package androidinput owns the bounded shell-side Android input helper and
// its wire protocol. It does not grant device access or manage device leases.
package androidinput

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
)

//go:embed bridge/input-bridge.jar
var embeddedBridge []byte

var keyName = regexp.MustCompile(`^KEYCODE_[A-Z0-9_]{1,56}$`)

var ErrInvalidCommand = errors.New("invalid Android input bridge command")

// BridgeJar returns a copy to prevent a caller mutating the shared artifact.
func BridgeJar() []byte { return bytes.Clone(embeddedBridge) }

type Command struct {
	Kind       string
	Key        string
	X, Y       int
	EndX, EndY int
	DurationMS int
}

// Encode returns exactly one bounded ASCII command; it is not shell syntax.
func Encode(sequence uint64, command Command) ([]byte, error) {
	if sequence == 0 || sequence > 9999999999 {
		return nil, ErrInvalidCommand
	}
	validCoord := func(n int) bool { return n >= 0 && n <= 16383 }
	switch command.Kind {
	case "key":
		if !keyName.MatchString(command.Key) {
			return nil, ErrInvalidCommand
		}
		return []byte(fmt.Sprintf("%d K %s\n", sequence, command.Key)), nil
	case "tap":
		if !validCoord(command.X) || !validCoord(command.Y) {
			return nil, ErrInvalidCommand
		}
		return []byte(fmt.Sprintf("%d T %d %d\n", sequence, command.X, command.Y)), nil
	case "swipe":
		if !validCoord(command.X) || !validCoord(command.Y) || !validCoord(command.EndX) || !validCoord(command.EndY) || command.DurationMS < 0 || command.DurationMS > 10000 {
			return nil, ErrInvalidCommand
		}
		return []byte(fmt.Sprintf("%d S %d %d %d %d %d\n", sequence, command.X, command.Y, command.EndX, command.EndY, command.DurationMS)), nil
	default:
		return nil, ErrInvalidCommand
	}
}
