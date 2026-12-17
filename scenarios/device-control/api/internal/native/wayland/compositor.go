package wayland

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/godbus/dbus/v5"
)

var ErrCompositor = errors.New("no unambiguous GNOME or KDE compositor is running in this login")

func userBus() (*dbus.Conn, error) {
	return dbus.Connect("unix:path=/run/user/" + strconv.Itoa(os.Getuid()) + "/bus")
}

// ActiveLogin resolves only the current user's foreground graphical login.
// A desktop label in the process environment is not compositor evidence.
func ActiveLogin(ctx context.Context) (string, string, error) {
	var probe SessionProbe
	defer probe.Close()
	facts, err := probe.Check(ctx)
	if err != nil || facts == nil || facts.SessionId == "" || VerifySession(facts, facts.SessionId, 0, uint32(os.Getuid()), time.Now()) != nil {
		return "", "", ErrUnavailable
	}
	conn, err := userBus()
	if err != nil {
		return "", "", ErrCompositor
	}
	defer conn.Close()
	backend, _, err := compositorIdentity(ctx, conn)
	return facts.SessionId, backend, err
}

func compositorIdentity(ctx context.Context, conn *dbus.Conn) (string, string, error) {
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	bus := conn.BusObject()
	var names []string
	if bus.CallWithContext(bounded, "org.freedesktop.DBus.ListNames", dbus.FlagNoAutoStart).Store(&names) != nil {
		return "", "", ErrCompositor
	}
	gnome := slices.Contains(names, compositorName("gnome"))
	kde := slices.Contains(names, compositorName("kde"))
	if gnome == kde {
		return "", "", ErrCompositor
	}
	backend := "gnome"
	if kde {
		backend = "kde"
	}
	var owner string
	var uid uint32
	if bus.CallWithContext(bounded, "org.freedesktop.DBus.GetNameOwner", dbus.FlagNoAutoStart, compositorName(backend)).Store(&owner) != nil ||
		owner == "" || bus.CallWithContext(bounded, "org.freedesktop.DBus.GetConnectionUnixUser", dbus.FlagNoAutoStart, owner).Store(&uid) != nil ||
		uid != uint32(os.Getuid()) {
		return "", "", ErrCompositor
	}
	return backend, owner, nil
}

func compositorName(backend string) string {
	if backend == "gnome" {
		return "org.gnome.Mutter.DisplayConfig"
	}
	return "org.kde.KWin"
}

func (b *Backend) sameCompositor(ctx context.Context) bool {
	if b.compositorOwner == "" {
		return true
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var owner string
	return b.conn.BusObject().CallWithContext(bounded, "org.freedesktop.DBus.GetNameOwner", dbus.FlagNoAutoStart, compositorName(b.compositor)).Store(&owner) == nil && owner == b.compositorOwner
}
