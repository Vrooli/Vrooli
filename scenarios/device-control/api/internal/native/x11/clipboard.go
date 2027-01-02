package x11

import (
	"context"
	"errors"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Keep selection requests under the size of a core X11 request. The desktop
// session manager enforces the same bound before calling the provider.
const maxClipboardBytes = 64 * 1024

type clipboardSelection struct {
	conn   *xgb.Conn
	window xproto.Window
	atoms  struct{ clipboard, utf8, targets, property xproto.Atom }
	done   chan struct{}
	check  func(context.Context) error

	mu        sync.Mutex
	text      string
	reading   xproto.Window
	readReply chan xproto.SelectionNotifyEvent
}

func (b *Backend) clipboardLocked() (*clipboardSelection, error) {
	if b.clipboard != nil {
		return b.clipboard, nil
	}
	c := &clipboardSelection{conn: b.conn, done: make(chan struct{}), check: func(ctx context.Context) error {
		return b.check(ctx, b.peer)
	}}
	for _, atom := range []struct {
		name string
		out  *xproto.Atom
	}{
		{"CLIPBOARD", &c.atoms.clipboard},
		{"UTF8_STRING", &c.atoms.utf8},
		{"TARGETS", &c.atoms.targets},
		{"_VROOLI_CLIPBOARD", &c.atoms.property},
	} {
		reply, err := xproto.InternAtom(b.conn, false, uint16(len(atom.name)), atom.name).Reply()
		if err != nil || reply == nil || reply.Atom == xproto.AtomNone {
			return nil, ErrUnavailable
		}
		*atom.out = reply.Atom
	}
	window, err := b.newClipboardWindow()
	if err != nil {
		return nil, err
	}
	c.window = window
	b.clipboard = c
	go c.serve()
	return c, nil
}

func (b *Backend) newClipboardWindow() (xproto.Window, error) {
	window, err := xproto.NewWindowId(b.conn)
	if err != nil {
		return 0, err
	}
	err = xproto.CreateWindowChecked(b.conn, 0, window, b.root, 0, 0, 1, 1, 0, xproto.WindowClassInputOnly, 0, 0, nil).Check()
	return window, err
}

func (b *Backend) WriteClipboard(ctx context.Context, text string) error {
	if len(text) > maxClipboardBytes || !utf8.ValidString(text) {
		return ErrUnavailable
	}
	return b.operation(ctx, true, func() error {
		c, err := b.clipboardLocked()
		if err != nil {
			return err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if err := xproto.SetSelectionOwnerChecked(c.conn, c.window, c.atoms.clipboard, xproto.TimeCurrentTime).Check(); err != nil {
			return err
		}
		owner, err := xproto.GetSelectionOwner(c.conn, c.atoms.clipboard).Reply()
		if err != nil || owner == nil || owner.Owner != c.window {
			return ErrUnavailable
		}
		c.text = text
		return nil
	})
}

func (b *Backend) ReadClipboard(ctx context.Context) (string, error) {
	var text string
	err := b.operation(ctx, true, func() error {
		c, err := b.clipboardLocked()
		if err != nil {
			return err
		}
		owner, err := xproto.GetSelectionOwner(c.conn, c.atoms.clipboard).Reply()
		if err != nil || owner == nil {
			return ErrUnavailable
		}
		if owner.Owner == xproto.AtomNone {
			return nil
		}
		// A separate request window prevents an owner response from a timed-out
		// read from being mistaken for this request's data.
		window, err := b.newClipboardWindow()
		if err != nil {
			return err
		}
		defer xproto.DestroyWindow(c.conn, window)
		reply := make(chan xproto.SelectionNotifyEvent, 1)
		c.mu.Lock()
		c.reading, c.readReply = window, reply
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			c.reading, c.readReply = 0, nil
			c.mu.Unlock()
		}()
		if err := xproto.ConvertSelectionChecked(c.conn, window, c.atoms.clipboard, c.atoms.utf8, c.atoms.property, xproto.TimeCurrentTime).Check(); err != nil {
			return err
		}
		wait, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		select {
		case event := <-reply:
			if event.Property != c.atoms.property {
				return ErrUnavailable
			}
		case <-wait.Done():
			return ErrUnavailable
		case <-c.done:
			return ErrUnavailable
		}
		property, err := xproto.GetProperty(c.conn, true, window, c.atoms.property, c.atoms.utf8, 0, maxClipboardBytes/4).Reply()
		if err != nil || property == nil || property.Type != c.atoms.utf8 || property.Format != 8 || property.BytesAfter != 0 || !utf8.Valid(property.Value) {
			return ErrUnavailable
		}
		text = string(property.Value)
		return nil
	})
	return text, err
}

// clear drops only a selection still owned by this connection. An operator or
// application may already have copied something else on the desktop.
func (c *clipboardSelection) clear() (result error) {
	if err := xproto.GrabServerChecked(c.conn).Check(); err != nil {
		return err
	}
	defer func() { result = errors.Join(result, xproto.UngrabServerChecked(c.conn).Check()) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = ""
	owner, err := xproto.GetSelectionOwner(c.conn, c.atoms.clipboard).Reply()
	if err != nil || owner == nil {
		return ErrUnavailable
	}
	if owner.Owner != c.window {
		return nil
	}
	return xproto.SetSelectionOwnerChecked(c.conn, 0, c.atoms.clipboard, xproto.TimeCurrentTime).Check()
}

func (c *clipboardSelection) serve() {
	defer close(c.done)
	for {
		event, err := c.conn.WaitForEvent()
		if event == nil && err == nil {
			return
		}
		switch event := event.(type) {
		case xproto.SelectionRequestEvent:
			c.respond(event)
		case xproto.SelectionNotifyEvent:
			c.mu.Lock()
			if c.reading == event.Requestor && c.readReply != nil && event.Selection == c.atoms.clipboard && event.Target == c.atoms.utf8 {
				select {
				case c.readReply <- event:
				default:
				}
			}
			c.mu.Unlock()
		case xproto.SelectionClearEvent:
			c.mu.Lock()
			if event.Owner == c.window && event.Selection == c.atoms.clipboard {
				owner, _ := xproto.GetSelectionOwner(c.conn, c.atoms.clipboard).Reply()
				if owner == nil || owner.Owner != c.window {
					c.text = ""
				}
			}
			c.mu.Unlock()
		}
	}
}

func (c *clipboardSelection) respond(event xproto.SelectionRequestEvent) {
	notify := xproto.SelectionNotifyEvent{Requestor: event.Requestor, Time: event.Time, Selection: event.Selection, Target: event.Target}
	property := event.Property
	if property == xproto.AtomNone {
		property = event.Target
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if event.Owner == c.window && event.Selection == c.atoms.clipboard && c.check(ctx) == nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		switch event.Target {
		case c.atoms.targets:
			var targets [8]byte
			xgb.Put32(targets[:4], uint32(c.atoms.targets))
			xgb.Put32(targets[4:], uint32(c.atoms.utf8))
			if xproto.ChangePropertyChecked(c.conn, xproto.PropModeReplace, event.Requestor, property, xproto.AtomAtom, 32, 2, targets[:]).Check() == nil {
				notify.Property = property
			}
		case c.atoms.utf8:
			if xproto.ChangePropertyChecked(c.conn, xproto.PropModeReplace, event.Requestor, property, c.atoms.utf8, 8, uint32(len(c.text)), []byte(c.text)).Check() == nil {
				notify.Property = property
			}
		}
	}
	xproto.SendEvent(c.conn, false, event.Requestor, xproto.EventMaskNoEvent, string(notify.Bytes()))
}
