// Package server provides HTTP server lifecycle management with graceful shutdown
// for Vrooli scenarios.
//
// The package handles signal-based graceful shutdown, sensible timeouts, and
// cleanup coordination, eliminating boilerplate server lifecycle code.
//
// Basic usage (reads API_PORT from environment):
//
//	if err := server.Run(server.Config{
//	    Handler: router,
//	}); err != nil {
//	    log.Fatalf("Server error: %v", err)
//	}
//
// With cleanup callback:
//
//	if err := server.Run(server.Config{
//	    Handler: router,
//	    Cleanup: func(ctx context.Context) error {
//	        return db.Close()
//	    },
//	}); err != nil {
//	    log.Fatalf("Server error: %v", err)
//	}
//
// With custom port and timeouts:
//
//	if err := server.Run(server.Config{
//	    Handler:         router,
//	    Port:            "9000",
//	    ShutdownTimeout: 30 * time.Second,
//	}); err != nil {
//	    log.Fatalf("Server error: %v", err)
//	}
//
// With custom server (e.g., Fiber):
//
//	app := fiber.New()
//	// ... setup routes ...
//
//	if err := server.Run(server.Config{
//	    StartServer:    func(addr string) error { return app.Listen(addr) },
//	    ShutdownServer: func(ctx context.Context) error { return app.ShutdownWithContext(ctx) },
//	    Cleanup:        func(ctx context.Context) error { return db.Close() },
//	}); err != nil {
//	    log.Fatalf("Server error: %v", err)
//	}
package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/runtimediagnostics"
	"github.com/vrooli/api-core/scenario"
)

// Config controls HTTP server behavior and lifecycle.
type Config struct {
	// Handler is the HTTP handler to serve.
	// Required unless StartServer/ShutdownServer are provided.
	Handler http.Handler

	// StartServer is a custom function to start the server.
	// Use this for non-standard servers like Fiber.
	// When set, Handler is ignored and ShutdownServer must also be set.
	// The addr parameter contains the configured bind address and port
	// (e.g., "127.0.0.1:8080").
	// Optional.
	StartServer func(addr string) error

	// ShutdownServer is a custom function to gracefully shutdown the server.
	// Required when StartServer is set.
	// The context has ShutdownTimeout remaining for shutdown operations.
	// Optional.
	ShutdownServer func(ctx context.Context) error

	// Port specifies the port to listen on (without colon prefix).
	// If empty, reads from API_PORT environment variable.
	// If API_PORT is also empty, defaults to "8080".
	Port string

	// BindAddress specifies the interface to listen on. An empty value defaults
	// to loopback so a newly-started scenario is not exposed on the network
	// before its operator has configured an explicit trust boundary.
	// Set this explicitly (or use API_BIND_ADDRESS) for a remotely reachable
	// service that has its own authentication boundary.
	BindAddress string

	// ReadTimeout is the maximum duration for reading the entire request.
	// If zero, defaults to 30 seconds.
	// Only used with standard Handler, ignored when StartServer is set.
	ReadTimeout time.Duration

	// WriteTimeout is the maximum duration for writing the response.
	// If zero, defaults to 30 seconds.
	// Only used with standard Handler, ignored when StartServer is set.
	WriteTimeout time.Duration

	// IdleTimeout is the maximum duration to wait for the next request
	// when keep-alives are enabled.
	// If zero, defaults to 120 seconds.
	// Only used with standard Handler, ignored when StartServer is set.
	IdleTimeout time.Duration

	// WrapListener optionally adapts the standard TCP API ingress listener
	// before net/http serves it. The server binds BindAddress and Port, then
	// passes that listener to WrapListener, so the configured address, server
	// timeouts, and graceful shutdown remain owned by the standard server.
	// WrapListener must return a non-nil listener; returning nil fails startup.
	// It is never applied to the private LocalOwnerSocket ingress and is
	// ignored when StartServer is set, because custom servers own their
	// listeners. Optional; nil leaves ingress unchanged.
	WrapListener func(net.Listener) net.Listener

	// ShutdownTimeout is the maximum duration to wait for in-flight
	// requests to complete during graceful shutdown.
	// If zero, defaults to 10 seconds.
	ShutdownTimeout time.Duration

	// CleanupTimeout is the maximum duration budget exposed to Cleanup after
	// the server drain. If zero, it follows ShutdownTimeout. Keeping this
	// separate lets a service use a short request-drain deadline without
	// truncating browser, sidecar, database, or checkpoint teardown.
	CleanupTimeout time.Duration

	// Cleanup is called after the HTTP server stops accepting connections.
	// Cleanup receives a fresh CleanupTimeout budget after the server drain.
	// It is deliberately independent from the drain context so cleanup still
	// runs when in-flight requests exhaust the graceful-shutdown deadline.
	// Cleanup errors are logged but do not affect the return value.
	// Optional.
	Cleanup func(ctx context.Context) error

	// Logger receives server lifecycle messages (starting, shutdown, stopped).
	// If nil, uses log.Printf.
	Logger func(format string, args ...interface{})

	// Authentication enables the passive shared request-identity middleware.
	// Leave nil for a non-gated service. Failures are recorded in context so
	// read-only handlers remain available; domain writers must enforce humans.
	Authentication *authn.Config

	// LocalOwnerSocket enables a second HTTP ingress authenticated by the OS
	// user that owns the process. It uses the same handler and lifecycle gates
	// with no dependency on external identity verification. Domain handlers
	// must still decide which operations accept localhttp.IsOwner.
	LocalOwnerSocket string

	// LifecycleHooks describe scenario-owned background work outside admitted
	// HTTP requests. The standard server installs the shared maintenance-fence
	// endpoint and ingress gate automatically when VROOLI_SCENARIO is set.
	// Supply Quiesce and Resume together when the API owns background goroutines.
	LifecycleHooks lifecycle.Hooks

	// LifecycleConfiguredExternally is for servers that already install a
	// domain-specific LifecycleMaintenanceService and matching ingress gate.
	// It is not a way to disable maintenance fencing without an equivalent owner
	// contract. Custom StartServer implementations must mount lifecycle.Provider
	// (or a domain-specific equivalent) themselves.
	LifecycleConfiguredExternally bool

	// EnvGetter overrides os.Getenv for testing.
	// If nil, uses os.Getenv.
	EnvGetter func(key string) string

	// Signals overrides the shutdown signals for testing.
	// If nil, listens for SIGINT and SIGTERM.
	Signals []os.Signal

	// signalChan is used for testing to inject shutdown signals.
	signalChan   chan os.Signal
	parentDone   <-chan struct{}
	ownerHandler http.Handler
}

// Run starts an HTTP server and blocks until a shutdown signal is received.
//
// The server listens for SIGINT and SIGTERM by default. Upon receiving a
// shutdown signal, it:
//  1. Stops accepting new connections
//  2. Waits for in-flight requests to complete (up to ShutdownTimeout)
//  3. Calls the Cleanup function if provided
//  4. Returns nil on success
//
// For custom servers (e.g., Fiber), provide StartServer and ShutdownServer
// callbacks instead of Handler.
//
// Returns an error if the server fails to start or shutdown fails.
func Run(cfg Config) error {
	cfg = withDefaults(cfg)
	protect, err := desktopProof(cfg)
	if err != nil {
		return err
	}
	if cfg.parentDone, err = desktopLifetime(cfg, protect != nil, os.Stdin); err != nil {
		return err
	}

	// Validate configuration
	if cfg.StartServer != nil {
		if cfg.LocalOwnerSocket != "" {
			return errors.New("server.Config.LocalOwnerSocket requires a standard HTTP handler")
		}
		if cfg.ShutdownServer == nil {
			return errors.New("server.Config.ShutdownServer is required when StartServer is set")
		}
		return runCustomServer(cfg)
	}

	if cfg.Handler == nil {
		return errors.New("server.Config.Handler is required (or provide StartServer/ShutdownServer for custom servers)")
	}
	cfg, err = mountLifecycleProvider(cfg)
	if err != nil {
		return err
	}
	// Standard clients used while handling this request inherit verified identity
	// forwarding through api-core. Field scenarios do not attach workflow tokens
	// themselves.
	provenance.InstallDefaultForwardingTransport()
	// One platform-owned receipt boundary for every standard server. It is
	// best-effort and self-disables until lifecycle provides scenario identity.
	runtimeCtx, cancelRuntime := context.WithCancel(context.Background())
	defer cancelRuntime()
	stopDiagnostics, diagnosticErr := runtimediagnostics.StartFromEnv(runtimeCtx, cfg.getenv)
	if diagnosticErr != nil {
		cfg.log("Runtime CPU diagnostics unavailable: %v", diagnosticErr)
	} else {
		defer stopDiagnostics()
	}
	var stopEvents func()
	cfg.Handler, stopEvents = eventbus.AutomaticRuntime(runtimeCtx, cfg.Handler)
	defer stopEvents()
	if cfg.LocalOwnerSocket != "" {
		// Record invocation attribution without turning an ambient agent or
		// bearer credential into a dependency of the private owner channel.
		cfg.ownerHandler = recoverPanics(cfg.log, accessLog(cfg.log, provenance.Middleware(nil)(cfg.Handler)))
	}
	// Every standard API server recognizes a verified Agent Manager caller. The
	// middleware is passive without the identity header, so scenarios inherit
	// request-context capture without custom server wiring. Verification failure
	// remains an explicit context state rather than a request failure.
	if cfg.Authentication != nil {
		cfg.Handler = authn.Middleware(*cfg.Authentication)(cfg.Handler)
	}
	cfg.Handler = provenance.Middleware(provenance.CLIUtilVerifier{})(cfg.Handler)
	cfg.Handler = accessLog(cfg.log, cfg.Handler)
	cfg.Handler = recoverPanics(cfg.log, cfg.Handler)
	if protect != nil {
		cfg.Handler = protect(cfg.Handler)
	}

	return runStandardServer(cfg)
}

// mountLifecycleProvider applies the shared process-local lifecycle provider
// only when the application has not installed its own domain-specific owner.
// Keeping this decision in one seam lets scenario servers verify that a
// durable lifecycle handler cannot be silently shadowed by the default.
func mountLifecycleProvider(cfg Config) (Config, error) {
	if cfg.LifecycleConfiguredExternally || scenario.IdentityFromEnv(cfg.getenv) == "" {
		return cfg, nil
	}
	provider, err := lifecycle.NewProviderFromEnv(cfg.getenv, cfg.LifecycleHooks)
	if err != nil {
		return cfg, err
	}
	cfg.Handler = provider.Mount(cfg.Handler)
	return cfg, nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// Flush preserves streaming (SSE, chunked progress) through the access-log
// wrapper. Embedding http.ResponseWriter does NOT promote http.Flusher from the
// wrapped concrete writer, so without this every handler that asserts
// w.(http.Flusher) fails -- which silently broke server-sent events for every
// scenario on the standard server.
func (w *statusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		if !w.wrote {
			w.wrote = true
		}
		flusher.Flush()
	}
}

// Hijack preserves WebSocket upgrades through the wrapper, for the same
// interface-promotion reason as Flush.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hijacker.Hijack()
}

// Unwrap lets net/http helpers reach optional interfaces on the underlying
// writer as the middleware stack evolves.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.status = status
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

// healthProbePath is the lifecycle health endpoint every standard server
// exposes. The runtime supervisor and readiness checks poll it continuously.
const healthProbePath = "/health"

// accessLog writes one line per request. Health probes are the exception: they
// arrive every few seconds for the life of the process, so logging each one
// made them the largest part of every long-running scenario log (a month-old
// process on minimouse had written 75 MB, almost all identical probe lines).
// A probe is logged only when its status differs from the previous probe, so
// the log still records every health transition.
func accessLog(logf func(string, ...interface{}), next http.Handler) http.Handler {
	var lastHealthStatus atomic.Int32
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracked := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		started := time.Now()
		next.ServeHTTP(tracked, r)
		if r.URL.Path == healthProbePath {
			if previous := lastHealthStatus.Swap(int32(tracked.status)); previous == int32(tracked.status) {
				return
			}
			logf("HTTP access method=%s path=%s status=%d duration=%s (health status changed; repeated probes with this status are not logged)", r.Method, r.URL.Path, tracked.status, time.Since(started).Round(time.Millisecond))
			return
		}
		logf("HTTP access method=%s path=%s status=%d duration=%s", r.Method, r.URL.Path, tracked.status, time.Since(started).Round(time.Millisecond))
	})
}

func recoverPanics(logf func(string, ...interface{}), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracked := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if recovered := recover(); recovered != nil {
				logf("HTTP panic method=%s path=%s panic=%v stack=%s", r.Method, r.URL.Path, recovered, debug.Stack())
				if !tracked.wrote {
					tracked.Header().Set("Content-Type", "application/json")
					tracked.WriteHeader(http.StatusInternalServerError)
					_ = json.NewEncoder(tracked).Encode(map[string]string{"error": "internal server error"})
				}
			}
		}()
		next.ServeHTTP(tracked, r)
	})
}

// RecoveryMiddleware exposes the standard server's panic response boundary
// for composed handler stacks that are exercised outside server.Run.
func RecoveryMiddleware(logger *log.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = log.Default()
	}
	return func(next http.Handler) http.Handler {
		return recoverPanics(logger.Printf, next)
	}
}

// runStandardServer runs a standard net/http server.
func runStandardServer(cfg Config) error {
	srv := &http.Server{
		Addr:         net.JoinHostPort(cfg.BindAddress, cfg.Port),
		Handler:      cfg.Handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	var owner *http.Server
	if cfg.LocalOwnerSocket != "" {
		listener, err := localhttp.Listen(cfg.LocalOwnerSocket)
		if err != nil {
			return fmt.Errorf("start private owner HTTP ingress: %w", err)
		}
		defer listener.Close()
		owner = &http.Server{
			Handler:      cfg.ownerHandler,
			ReadTimeout:  cfg.ReadTimeout,
			WriteTimeout: cfg.WriteTimeout,
			IdleTimeout:  cfg.IdleTimeout,
		}
		defer owner.Close()
		return runHTTPServers(cfg, srv, owner, listener)
	}
	return runHTTPServers(cfg, srv, nil, nil)
}

func runHTTPServers(cfg Config, srv, owner *http.Server, ownerListener net.Listener) error {
	errCh := make(chan error, 2)
	defer srv.Close()
	if owner != nil {
		go func() {
			cfg.log("Starting private owner HTTP ingress for %s", cfg.LocalOwnerSocket)
			if err := localhttp.Serve(owner, ownerListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("private owner HTTP ingress: %w", err)
			}
		}()
	}

	// Start server in goroutine
	go func() {
		cfg.log("Starting server on port %s", cfg.Port)
		if err := serveStandardHTTP(cfg, srv); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	// Wait for shutdown signal or startup error
	if err := waitForShutdown(cfg, errCh); err != nil {
		return err
	}

	drain := srv.Shutdown
	if owner != nil {
		drain = func(ctx context.Context) error {
			ownerErr := make(chan error, 1)
			go func() { ownerErr <- owner.Shutdown(ctx) }()
			return errors.Join(srv.Shutdown(ctx), <-ownerErr)
		}
	}
	return shutdownAndCleanup(cfg, drain, func() {
		// Shutdown leaves active connections in place when its context expires.
		// Close them now so request contexts (including long-polls) are canceled
		// before owner cleanup tears down their dependencies.
		if err := srv.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			cfg.log("forced server close failed: %v", err)
		}
		if owner != nil {
			if err := owner.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				cfg.log("forced private owner server close failed: %v", err)
			}
		}
	})
}

// serveStandardHTTP binds the configured TCP address, applies the optional
// ingress listener wrapper, and serves it with the standard HTTP server. The
// raw listener is closed if the wrapper fails so startup errors do not leak it.
func serveStandardHTTP(cfg Config, srv *http.Server) error {
	listener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	if cfg.WrapListener != nil {
		wrapped := cfg.WrapListener(listener)
		if wrapped == nil {
			_ = listener.Close()
			return errors.New("server.Config.WrapListener returned nil listener")
		}
		listener = wrapped
	}
	return srv.Serve(listener)
}

// runCustomServer runs a custom server using the provided callbacks.
func runCustomServer(cfg Config) error {
	addr := net.JoinHostPort(cfg.BindAddress, cfg.Port)

	// Channel for server startup errors
	errCh := make(chan error, 1)

	// Start server in goroutine
	go func() {
		cfg.log("Starting server on port %s", cfg.Port)
		if err := cfg.StartServer(addr); err != nil {
			errCh <- err
		}
	}()

	// Wait for shutdown signal or startup error
	if err := waitForShutdown(cfg, errCh); err != nil {
		return err
	}

	return shutdownAndCleanup(cfg, cfg.ShutdownServer, nil)
}

// shutdownAndCleanup keeps the graceful-drain and owner-cleanup budgets
// independent. net/http (and custom servers) return context.DeadlineExceeded
// when a long-poll or streaming request outlives the drain budget. Cleanup is
// still mandatory in that case: it owns databases, browser sessions, sidecars
// and other resources that must not survive a process shutdown. The shutdown
// error remains the operation result; cleanup errors are logged by runCleanup.
func shutdownAndCleanup(cfg Config, shutdown func(context.Context) error, forceClose func()) error {
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	shutdownErr := shutdown(shutdownCtx)
	cancelShutdown()
	if shutdownErr != nil && forceClose != nil {
		forceClose()
	}

	cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), cfg.CleanupTimeout)
	cleanupErr := runCleanup(cleanupCtx, cfg)
	cancelCleanup()
	if cleanupErr != nil {
		return cleanupErr
	}
	if shutdownErr != nil {
		return fmt.Errorf("server shutdown failed: %w", shutdownErr)
	}
	return nil
}

// waitForShutdown waits for either a shutdown signal or a startup error.
func waitForShutdown(cfg Config, errCh <-chan error) error {
	sigCh := cfg.signalChan
	if sigCh == nil {
		sigCh = make(chan os.Signal, 1)
		signal.Notify(sigCh, cfg.Signals...)
		defer signal.Stop(sigCh)
	}

	select {
	case err := <-errCh:
		return fmt.Errorf("server failed to start: %w", err)
	case <-cfg.parentDone:
		cfg.log("Desktop supervisor closed the app, shutting down gracefully...")
		return nil
	case sig := <-sigCh:
		cfg.log("Received %v, shutting down gracefully...", sig)
		return nil
	}
}

// runCleanup runs the cleanup function and logs the server stop message.
func runCleanup(ctx context.Context, cfg Config) error {
	if cfg.Cleanup != nil {
		if err := cfg.Cleanup(ctx); err != nil {
			cfg.log("Cleanup error: %v", err)
		}
	}

	cfg.log("Server stopped")
	return nil
}

// withDefaults fills in zero values with sensible defaults.
func withDefaults(cfg Config) Config {
	// Port from environment or default
	if cfg.Port == "" {
		cfg.Port = cfg.getenv("API_PORT")
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	if cfg.BindAddress == "" {
		cfg.BindAddress = cfg.getenv("API_BIND_ADDRESS")
	}
	if cfg.BindAddress == "" {
		cfg.BindAddress = "127.0.0.1"
	}

	// Timeouts
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 30 * time.Second
	}
	if cfg.WriteTimeout == 0 {
		cfg.WriteTimeout = 30 * time.Second
	}
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = 120 * time.Second
	}
	if cfg.ShutdownTimeout == 0 {
		cfg.ShutdownTimeout = 10 * time.Second
	}
	if cfg.CleanupTimeout == 0 {
		cfg.CleanupTimeout = cfg.ShutdownTimeout
	}

	// Signals
	if len(cfg.Signals) == 0 {
		cfg.Signals = []os.Signal{syscall.SIGINT, syscall.SIGTERM}
	}

	// Logger
	if cfg.Logger == nil {
		cfg.Logger = log.Printf
	}

	return cfg
}

// getenv returns environment variable value using custom getter or os.Getenv.
func (cfg Config) getenv(key string) string {
	if cfg.EnvGetter != nil {
		return cfg.EnvGetter(key)
	}
	return os.Getenv(key)
}

// log writes a message using the configured logger.
func (cfg Config) log(format string, args ...interface{}) {
	if cfg.Logger != nil {
		cfg.Logger(format, args...)
	}
}
