// Command desktop-companion is the Device Control-owned user-session process
// installed by Bridge. Only the local owner socket exposes the typed desktop
// session service. Bridge and its agent own the remote trust boundary.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopcompanion"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
)

var companionVersion = "0.1.0"

func main() {
	managed := flag.Bool("bridge-pipe", false, "stop when the paired Windows Bridge process closes its lifetime pipe")
	check := flag.Bool("preflight", false, "report readiness as JSON without creating a session, opening a socket or requesting permission")
	configPath := flag.String("config", "", "user-scoped companion configuration path")
	sessionID := flag.String("x11-session", "", "exact local logind session ID or active-user")
	display := flag.Uint("x11-display", 0, "local X11 display number")
	authority := flag.String("x11-authority", "", "private Xauthority file path")
	waylandSession := flag.String("wayland-session", "", "exact local Wayland logind session ID")
	waylandPeer := flag.Int("wayland-peer-pid", 0, "optional exact login process; zero discovers a user-owned peer in the session scope")
	waylandCompositor := flag.String("wayland-compositor", "", "Wayland compositor: gnome or kde")
	checkPreferences := sharingPreferences()
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected positional argument")
	}
	x11, wayland := false, false
	if checkPreferences() {
		return
	}
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "x11-session", "x11-display", "x11-authority":
			x11 = true
		case "wayland-session", "wayland-peer-pid", "wayland-compositor":
			wayland = true
		}
	})
	if (x11 || wayland) && runtime.GOOS != "linux" || x11 && wayland || x11 && *sessionID == "" || wayland && *waylandSession == "" {
		log.Fatal("select exactly one supported desktop binding")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *managed {
		if runtime.GOOS != "windows" || *check || *configPath != "" {
			log.Fatal("unexpected Bridge session binding")
		}
		info, err := os.Stdin.Stat()
		if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			log.Fatal("missing Bridge lifetime pipe")
		}
		go func() { var b [1]byte; _, _ = os.Stdin.Read(b[:]); stop() }()
	}
	var selectedDisplay string
	if *configPath != "" {
		var err error
		selectedDisplay, err = readDisplay(*configPath)
		if err != nil {
			log.Fatalf("desktop companion configuration failed: %v", err)
		}
	}

	var provider desktopwebrtc.Provider
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		backend, err := desktopcompanion.NewHostBackend("")
		if err != nil {
			if *check && runtime.GOOS == "windows" {
				if err := preflight(ctx, os.Stdout, runtime.GOOS, nil, selectedDisplay); err != nil {
					log.Fatal(err)
				}
				return
			}
			log.Printf("desktop companion native backend failed: %v", err)
			os.Exit(desktopowner.ExitDesktopLogin)
		}
		provider = desktopcompanion.HostProvider{Backend: backend, CompanionVersion: companionVersion, DisplayID: selectedDisplay}
	}

	var listener net.Listener
	if runtime.GOOS == "linux" && (!*check || x11 || wayland) {
		if !*check {
			var err error
			listener, err = activationListener()
			if err != nil {
				log.Fatal(err)
			}
			defer listener.Close()
		}
		if *waylandSession != "" {
			if *sessionID != "" || *authority != "" || *waylandPeer < 0 {
				log.Fatal("Wayland companion requires an exact Wayland session and an optional user-owned peer")
			}
			linux, err := newWaylandCompanion(*waylandSession, *waylandPeer, *waylandCompositor, companionVersion)
			if err != nil {
				log.Fatalf("desktop Wayland binding failed: %v", err)
			}
			defer linux.Shutdown()
			provider = linux
		} else {
			if *sessionID == "" || *display > 65535 || !filepath.IsAbs(*authority) || *waylandPeer != 0 || *waylandCompositor != "" {
				log.Fatal("Linux companion requires an exact X11 session and private authority file")
			}
			linux, err := desktopcompanion.NewX11(desktopcompanion.X11Config{
				Display: uint16(*display), AuthorityFile: *authority, SessionID: *sessionID,
				SessionBusSocket: filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "bus"),
			}, companionVersion)
			if err != nil {
				log.Fatalf("desktop X11 binding failed: %v", err)
			}
			defer linux.Shutdown()
			provider = linux
		}
	}
	if *check {
		if err := preflight(ctx, os.Stdout, runtime.GOOS, provider, selectedDisplay); err != nil {
			log.Fatal("unable to write readiness report")
		}
		return
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if err := approveSession(ctx, *managed); err != nil {
			log.Print(err)
			os.Exit(desktopowner.ExitDesktopNotApproved)
		}
		var err error
		listener, err = localhttp.Listen(desktopowner.Service)
		if err != nil {
			log.Printf("desktop companion owner socket failed: %v", err)
			os.Exit(desktopowner.ExitDesktopListener)
		}
		defer listener.Close()
	}
	if listener == nil {
		log.Fatal("desktop companion requires a supported owner socket")
	}

	manager := desktopwebrtc.NewManager(provider)
	go manager.Maintain(ctx)
	httpServer := &http.Server{
		Handler: desktop.WorkspaceHandler(desktop.Module(manager)),
		// The Wayland portal may wait up to 30 seconds for an on-device grant.
		// Leave time to return its result before the upstream 45-second proxy limit.
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 45 * time.Second, WriteTimeout: 40 * time.Second,
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(drain); err != nil {
			_ = httpServer.Close()
		}
	}()
	var err error
	if runtime.GOOS == "windows" {
		fmt.Fprintln(os.Stdout, "Bridge desktop sharing is available. Press Ctrl+C to stop.")
	} else {
		log.Printf("device-control companion listening on owner socket")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		err = localhttp.Serve(httpServer, listener)
	} else {
		err = httpServer.Serve(listener)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("desktop companion listener failed: %v", err)
	}
	stop()
	<-drained
	cleanup, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := manager.Shutdown(cleanup); err != nil {
		log.Printf("desktop companion cleanup incomplete: %v", err)
	}
}

func activationListener() (net.Listener, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("Linux companion requires one systemd-activated Unix listener")
	}
	file := os.NewFile(3, "desktop-owner-socket")
	defer file.Close()
	listener, err := net.FileListener(file)
	if err != nil {
		return nil, err
	}
	address, ok := listener.Addr().(*net.UnixAddr)
	if !ok || address.Name != desktopowner.SocketPath(os.Getuid()) {
		listener.Close()
		return nil, errors.New("invalid desktop owner socket")
	}
	info, err := os.Lstat(address.Name)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 {
		listener.Close()
		return nil, errors.New("desktop owner socket must have mode 0600")
	}
	return listener, nil
}

func readDisplay(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
		return "", errors.New("expected a private user-scoped desktop configuration")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read desktop configuration: %w", err)
	}
	var config struct {
		DisplayID string `json:"display_id"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return "", fmt.Errorf("decode desktop configuration: %w", err)
	}
	if len(config.DisplayID) > 256 {
		return "", errors.New("display_id exceeds 256 bytes")
	}
	return config.DisplayID, nil
}
