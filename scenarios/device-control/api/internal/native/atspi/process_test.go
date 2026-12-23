package atspi

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
)

type applicationBus struct {
	names    []string
	foreign  string
	vanished string
	name     string
	reads    int
	cancel   context.CancelFunc
	desktop  string
}

func (b *applicationBus) call(ctx context.Context, owner string, path dbus.ObjectPath, method string, args ...any) ([]any, error) {
	switch method {
	case "org.a11y.atspi.Accessible.GetRole":
		if owner == b.desktop {
			return []any{uint32(14)}, nil
		}
		return []any{uint32(75)}, nil
	case "org.freedesktop.DBus.GetId":
		return []any{strings.Repeat("a", 32)}, nil
	case "org.freedesktop.DBus.ListNames":
		return []any{b.names}, nil
	case "org.freedesktop.DBus.GetConnectionUnixProcessID":
		return []any{uint32(42)}, nil
	case "org.freedesktop.DBus.GetConnectionUnixUser":
		if args[0] == b.foreign {
			return []any{uint32(1001)}, nil
		}
		return []any{uint32(1000)}, nil
	case "org.freedesktop.DBus.Properties.Get":
		b.reads++
		if b.cancel != nil {
			b.cancel()
		}
		if owner == b.vanished {
			return nil, ErrRefused
		}
		if path != "/org/a11y/atspi/accessible/root" || args[1] != "Name" {
			return nil, ErrRefused
		}
		return []any{dbus.MakeVariant(b.name)}, nil
	}
	return nil, fmt.Errorf("unexpected discovery call %s", method)
}

func TestApplicationsPreserveDistinctOwnersAndExcludeForeignUsers(t *testing.T) {
	b := &applicationBus{names: []string{"org.a11y.Bus", ":1.3", ":1.2", ":1.2", ":1.4", ":1.5", ":1.6"}, foreign: ":1.4", vanished: ":1.5", desktop: ":1.6", name: "Editor"}
	c := &Client{wire: b, uid: 1000, guard: func(context.Context, Ref) error { return nil }}
	apps, err := c.Applications(context.Background(), strings.Repeat("a", 32))
	require.NoError(t, err)
	require.Len(t, apps, 2, "same names and PID do not merge different bus owners")
	require.Equal(t, ":1.2", apps[0].Ref.Owner)
	require.Equal(t, ":1.3", apps[1].Ref.Owner)
	require.Equal(t, 4, b.reads, "foreign UID is refused before reading its name")
}

type windowSummaryBus struct {
	owner string
	root  dbus.ObjectPath
	win   dbus.ObjectPath
}

func (b *windowSummaryBus) call(_ context.Context, owner string, path dbus.ObjectPath, method string, args ...any) ([]any, error) {
	switch method {
	case "org.freedesktop.DBus.GetId":
		return []any{strings.Repeat("a", 32)}, nil
	case "org.freedesktop.DBus.GetConnectionUnixProcessID":
		return []any{uint32(42)}, nil
	case "org.freedesktop.DBus.GetConnectionUnixUser":
		return []any{uint32(1000)}, nil
	case "org.a11y.atspi.Accessible.GetInterfaces":
		return []any{[]string{"org.a11y.atspi.Component"}}, nil
	case "org.a11y.atspi.Accessible.GetChildren":
		if path == b.root {
			return []any{[][]any{{b.owner, b.win}}}, nil
		}
		return []any{[][]any{}}, nil
	case "org.a11y.atspi.Accessible.GetRole":
		return []any{uint32(23)}, nil
	case "org.a11y.atspi.Accessible.GetState":
		return []any{[]uint32{1<<1 | 1<<12, 0}}, nil
	case "org.a11y.atspi.Component.GetExtents":
		// The AT-SPI signature is GetExtents(u coordType); godbus is strict
		// about the integer width, so an int32 argument is refused live.
		if len(args) != 1 {
			return nil, fmt.Errorf("GetExtents expects one coordinate type argument")
		}
		if _, ok := args[0].(uint32); !ok {
			return nil, fmt.Errorf("GetExtents coordinate type must be uint32, got %T", args[0])
		}
		return []any{[]any{int32(10), int32(20), int32(800), int32(600)}}, nil
	}
	return nil, fmt.Errorf("unexpected window summary call %s", method)
}

func TestApplicationWindowReportsBoundsFocusAndMinimized(t *testing.T) {
	bus := &windowSummaryBus{owner: ":1.2", root: "/org/a11y/atspi/accessible/root", win: "/org/a11y/atspi/accessible/window"}
	c := &Client{wire: bus, uid: 1000, guard: func(context.Context, Ref) error { return nil }}
	app := Application{Ref: Ref{BusID: strings.Repeat("a", 32), Owner: ":1.2", Path: bus.root, PID: 42}, Name: "Editor"}
	window, ok := c.ApplicationWindow(context.Background(), app)
	require.True(t, ok)
	require.True(t, window.BoundsKnown)
	require.Equal(t, int32(10), window.X)
	require.Equal(t, int32(20), window.Y)
	require.Equal(t, uint32(800), window.Width)
	require.Equal(t, uint32(600), window.Height)
	require.True(t, window.FocusedKnown)
	require.True(t, window.Focused)
	require.True(t, window.MinimizedKnown)
	require.False(t, window.Minimized)
}

func TestApplicationsRefuseIncompleteOrUntrustedScan(t *testing.T) {
	for _, scenario := range []string{"wrong bus", "cancelled", "too many names", "too many applications", "too many bytes", "guard refusal"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b := &applicationBus{names: []string{":1.2"}, name: "Editor"}
			c := &Client{wire: b, uid: 1000, guard: func(ctx context.Context, _ Ref) error { return ctx.Err() }}
			busID := strings.Repeat("a", 32)
			switch scenario {
			case "wrong bus":
				busID = strings.Repeat("b", 32)
			case "cancelled":
				b.cancel = cancel
			case "too many names":
				b.names = make([]string, 513)
			case "too many applications":
				for i := 0; i < 129; i++ {
					b.names = append(b.names, fmt.Sprintf(":2.%d", i))
				}
			case "too many bytes":
				b.name = strings.Repeat("x", 4096)
				for i := 0; i < 17; i++ {
					b.names = append(b.names, fmt.Sprintf(":2.%d", i))
				}
			case "guard refusal":
				c.guard = func(context.Context, Ref) error { return ErrRefused }
			}
			apps, err := c.Applications(ctx, busID)
			require.ErrorIs(t, err, ErrRefused)
			require.Nil(t, apps)
		})
	}
}
