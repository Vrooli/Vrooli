package x11

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"device-control/internal/sessions"
	"github.com/stretchr/testify/require"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestNativeX11ClipboardTransferAndRelease(t *testing.T) {
	ctx := context.Background()
	display := isolatedDisplay(t)
	var allowed atomic.Bool
	allowed.Store(true)
	owner, err := newBackend(ctx, display, strings.Repeat("00", 16), func(context.Context, Peer) error {
		if !allowed.Load() {
			return ErrUnavailable
		}
		return nil
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, owner.Close()) })
	client, err := newBackend(ctx, display, strings.Repeat("00", 16), func(context.Context, Peer) error { return nil })
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	const unicode = "Renée 日本語 🧪\n第二行"
	require.NoError(t, owner.WriteClipboard(ctx, unicode))
	read, err := client.ReadClipboard(ctx)
	require.NoError(t, err)
	require.Equal(t, unicode, read)

	require.Error(t, owner.WriteClipboard(ctx, strings.Repeat("é", maxClipboardBytes/2+1)))
	require.Error(t, owner.WriteClipboard(ctx, "\xff"))
	allowed.Store(false)
	require.Error(t, owner.WriteClipboard(ctx, "refused"))
	_, err = owner.ReadClipboard(ctx)
	require.Error(t, err)
	_, err = client.ReadClipboard(ctx)
	require.Error(t, err)
	require.NoError(t, owner.ReleaseHeld(ctx))
	read, err = client.ReadClipboard(ctx)
	require.NoError(t, err)
	require.Empty(t, read)

	allowed.Store(true)
	require.NoError(t, owner.WriteClipboard(ctx, unicode))
	require.NoError(t, client.WriteClipboard(ctx, "copied locally"))
	require.NoError(t, owner.ReleaseHeld(ctx))
	read, err = owner.ReadClipboard(ctx)
	require.NoError(t, err)
	require.Equal(t, "copied locally", read)
}

func TestNativeX11DisposableSignInWithClipboardAndKeys(t *testing.T) {
	probe := exec.Command("/usr/bin/python3", "-c", "import gi;gi.require_version('Gtk','3.0');from gi.repository import Gtk")
	probe.Env = append(os.Environ(), "DISPLAY=", "NO_AT_BRIDGE=1")
	if probe.Run() != nil {
		t.Skip("GTK Python fixture unavailable")
	}
	display := isolatedDisplay(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := filepath.Join(t.TempDir(), "result")
	focus := filepath.Join(t.TempDir(), "focus")
	app := exec.CommandContext(ctx, "/usr/bin/python3", "-c", `
from pathlib import Path
import sys
import gi
gi.require_version('Gtk', '3.0')
from gi.repository import Gtk, Gdk
window = Gtk.Window(title='Disposable sign-in fixture')
form = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
name = Gtk.Entry(placeholder_text='Account name')
password = Gtk.Entry(placeholder_text='Password', visibility=False)
code = Gtk.Entry(placeholder_text='Verification code')
name.connect('changed', lambda entry: Path(sys.argv[1]).write_text('account' if entry.get_text() == 'Renée 日本語 🧪' else 'different'))
code.connect('activate', lambda entry: Path(sys.argv[1]).write_text('signed-in' if (name.get_text(), password.get_text(), entry.get_text()) == ('Renée 日本語 🧪', 'TestPass!4', '143789') else 'different'))
for field, label in ((name, 'account'), (password, 'password'), (code, 'code')):
    field.connect('notify::has-focus', lambda entry, _, label=label: Path(sys.argv[2]).write_text(label) if entry.has_focus() else None)
    form.add(field)
window.add(form)
window.show_all()
name.grab_focus()
window.get_window().focus(Gdk.CURRENT_TIME)
Gdk.flush()
print('ready', flush=True)
Gtk.main()
`, result, focus)
	app.Env = append(os.Environ(), fmt.Sprintf("DISPLAY=:%d", display), "XAUTHORITY=", "GDK_BACKEND=x11", "NO_AT_BRIDGE=1", "GSETTINGS_BACKEND=memory")
	ready, err := app.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, app.Start())
	defer func() { cancel(); _ = app.Wait() }()
	line, err := bufio.NewReader(ready).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "ready\n", line)

	backend, err := newBackend(ctx, display, strings.Repeat("00", 16), func(context.Context, Peer) error { return nil })
	require.NoError(t, err)
	defer backend.Close()
	view, err := backend.Observe(ctx)
	require.NoError(t, err)
	require.NoError(t, backend.WriteClipboard(ctx, "Renée 日本語 🧪"))
	key := func(kind desktopv1.KeyAction_Kind, name string) {
		action := &desktopv1.KeyAction{Kind: kind, Key: name}
		payload, err := protojson.Marshal(&desktopv1.Action{Action: &desktopv1.Action_Key{Key: action}})
		require.NoError(t, err)
		require.NoError(t, backend.Apply(ctx, sessions.DesktopCommand{GeometryRevision: view.GeometryRevision, Payload: payload}))
	}
	press := func(name string) { key(desktopv1.KeyAction_KIND_PRESS, name) }
	waitFor := func(step string) {
		require.Eventually(t, func() bool {
			value, err := os.ReadFile(result)
			return err == nil && string(value) == step
		}, 2*time.Second, 20*time.Millisecond)
	}
	key(desktopv1.KeyAction_KIND_DOWN, "ControlLeft")
	press("v")
	key(desktopv1.KeyAction_KIND_UP, "ControlLeft")
	waitFor("account")
	press("Tab")
	require.Eventually(t, func() bool {
		value, err := os.ReadFile(focus)
		return err == nil && string(value) == "password"
	}, 2*time.Second, 20*time.Millisecond)
	for _, character := range "TestPass!4" {
		press(string(character))
	}
	press("Tab")
	require.Eventually(t, func() bool {
		value, err := os.ReadFile(focus)
		return err == nil && string(value) == "code"
	}, 2*time.Second, 20*time.Millisecond)
	for _, digit := range "143789" {
		press(string(digit))
	}
	press("Enter")
	waitFor("signed-in")
}
