package atspi

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

const passwordTextRole = 40 // ATSPI_ROLE_PASSWORD_TEXT

// FocusedRole reads only role and state metadata. The process ID must come
// from the authenticated native display, never from a browser request.
func (c *Client) FocusedRole(ctx context.Context, busID string, pid uint32) (Ref, uint32, error) {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	root, err := c.ProcessRoot(ctx, busID, pid)
	if err != nil {
		return Ref{}, 0, ErrRefused
	}
	queue := []Ref{root}
	seen := make(map[dbus.ObjectPath]bool)
	var focused Ref
	var role uint32
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if ctx.Err() != nil || seen[ref.Path] || len(seen) >= 256 {
			return Ref{}, 0, ErrRefused
		}
		seen[ref.Path] = true
		body, err := c.wire.call(ctx, ref.Owner, ref.Path, "org.a11y.atspi.Accessible.GetState")
		var bits []uint32
		// The native GetState array contains two bit-mask words.
		if err != nil || dbus.Store(body, &bits) != nil || len(bits) != 2 {
			return Ref{}, 0, ErrRefused
		}
		const focusedState = 1 << 12
		const defunctState = 1 << 6
		if bits[0]&defunctState != 0 {
			return Ref{}, 0, ErrRefused
		}
		if bits[0]&focusedState != 0 {
			value, err := c.Role(ctx, ref)
			if err != nil || value == 0 {
				return Ref{}, 0, ErrRefused
			}
			if value == passwordTextRole {
				return ref, value, nil
			}
			if focused.Owner != "" {
				return Ref{}, 0, ErrRefused
			}
			focused, role = ref, value
		}
		children, err := c.Children(ctx, ref)
		if err != nil || len(queue)+len(children)+len(seen) > 256 {
			return Ref{}, 0, ErrRefused
		}
		queue = append(queue, children...)
	}
	if focused.Owner == "" || c.identity(ctx, focused) != nil {
		return Ref{}, 0, ErrRefused
	}
	return focused, role, nil
}

func IsPasswordRole(role uint32) bool { return role == passwordTextRole }
