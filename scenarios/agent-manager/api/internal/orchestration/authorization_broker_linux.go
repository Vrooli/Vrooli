//go:build linux

package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"agent-manager/internal/domain"
	runidentity "agent-manager/internal/identity"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/cli-core/cliutil"
)

type authorizationPeer struct {
	pid, uid int
	err      error
	conn     *net.UnixConn
}
type authorizationPeerKey struct{}

// StartAuthorizationBroker exposes credentials only to kernel-identified
// descendants of an approved process incarnation. It shares this API owner's
// lifecycle and signer; it is not an independent identity daemon.
func (o *Orchestrator) StartAuthorizationBroker() (func() error, error) {
	// Only the canonical authority owns the host credential socket. Isolated
	// variants use their own socket with workspace target delivery only.
	if !liveAuthorizationBrokerVariant() {
		return o.StartNativeTargetBroker()
	}
	stopOrdinary, err := o.startAuthorizationBrokerAt(cliutil.AgentCredentialSocket())
	if err != nil {
		return stopOrdinary, err
	}
	stopNative, err := o.StartNativeTargetBroker()
	if err != nil {
		// A configured ordinary broker still supports existing conversations.
		// Availability of a native workspace credential is checked separately.
		slog.Warn("Native workspace broker unavailable", "error", err)
		return stopOrdinary, nil
	}
	return func() error { return errors.Join(stopNative(), stopOrdinary()) }, nil
}

func liveAuthorizationBrokerVariant() bool {
	variant := cliutil.OwnVariant()
	return variant == cliutil.DefaultVariant || variant == "default"
}

func (o *Orchestrator) startAuthorizationBrokerAt(path string) (func() error, error) {
	return o.startCredentialBrokerAt(path, false)
}

func (o *Orchestrator) startCredentialBrokerAt(path string, nativeOnly bool) (func() error, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm() != 0o700 || !info.IsDir() {
		return nil, errors.New("unsafe agent credential socket directory")
	}
	if _, err := os.Lstat(path); err == nil {
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			conn.Close()
			return nil, errors.New("agent credential broker already running")
		}
		dialErr := err
		if err := removeStaleAuthorizationSocket(path, dialErr); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	server := &http.Server{
		ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second,
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			peer := authorizationPeer{err: errors.New("peer credentials unavailable")}
			if unix, ok := conn.(*net.UnixConn); ok {
				peer.conn = unix
				raw, err := unix.SyscallConn()
				if err == nil {
					err = raw.Control(func(fd uintptr) {
						credentials, e := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
						peer.err = e
						if e == nil {
							peer.pid, peer.uid = int(credentials.Pid), int(credentials.Uid)
						}
					})
					if err != nil {
						peer.err = err
					}
				}
			}
			return context.WithValue(ctx, authorizationPeerKey{}, peer)
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			path := "/credential"
			if nativeOnly {
				path = nativeTargetCredentialPath
			}
			if r.Method != http.MethodGet || r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			peer, ok := r.Context().Value(authorizationPeerKey{}).(authorizationPeer)
			if !ok || peer.err != nil || peer.uid != os.Getuid() {
				http.Error(w, "verified local peer required", http.StatusUnauthorized)
				return
			}
			if nativeOnly {
				o.serveNativeTargetCredential(w, r, peer)
				return
			}
			baselineToken := strings.TrimSpace(r.Header.Get(cliutil.HeaderAgentIdentityToken))
			purpose := ""
			if values, present := r.URL.Query()["purpose"]; present {
				if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
					http.Error(w, "invalid credential purpose", http.StatusBadRequest)
					return
				}
				purpose = values[0]
			}
			operation, target := strings.TrimSpace(r.URL.Query().Get("operation")), strings.TrimSpace(r.URL.Query().Get("target"))
			rotationRequest, hasRotationRequest := r.URL.Query()["rotation_request"]
			if (operation == "") != (target == "") || (operation != "" && (purpose != "" || len(r.URL.Query()["operation"]) != 1 || len(r.URL.Query()["target"]) != 1)) ||
				(purpose == "treasury_session_key" && (operation != "" || len(r.URL.Query()) > 2 || hasRotationRequest && (len(rotationRequest) != 1 || strings.TrimSpace(rotationRequest[0]) == ""))) ||
				(purpose != "treasury_session_key" && hasRotationRequest) {
				http.Error(w, "invalid operation target request", http.StatusBadRequest)
				return
			}
			if purpose == "local_owner_eligibility" {
				if baselineToken != "" {
					localOwnerEligibilityRefusal(w, "agent_identity_present")
					return
				}
				owned, err := activeRunOwnsPeer(r.Context(), o.runs, peer.pid)
				if err != nil {
					localOwnerEligibilityRefusal(w, "local_owner_binding_unavailable")
					return
				}
				if owned {
					localOwnerEligibilityRefusal(w, "agent_run_peer")
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			var credentials AuthorizationCredentials
			var err error
			switch purpose {
			case "":
				if operation != "" {
					credentials, err = o.ResolveAuthorizationCredentialsForOperation(r.Context(), peer.pid, baselineToken, operation, target)
				} else {
					credentials, err = o.ResolveAuthorizationCredentials(r.Context(), peer.pid, baselineToken)
				}
			case "ordinary_identity":
				credentials, err = o.resolveOrdinaryRunIdentityCredential(r.Context(), peer.pid, baselineToken)
			case "treasury_session_key":
				credentials, err = o.resolveOrdinaryRunIdentityCredential(r.Context(), peer.pid, baselineToken)
				if err == nil {
					claims, verifyErr := runidentity.VerifyToken(credentials.BaselineToken, o.identitySecret)
					if verifyErr != nil || !scopecatalog.MatchCapability(claims.Scopes, "treasury:write") {
						err = errors.New("current run lacks Treasury write capability")
					} else if id := claims.RunID; id == uuid.Nil {
						err = errors.New("verified Treasury identity omits a managed run ID")
					} else if store, ok := o.treasurySessionKeys.(interface {
						Acquire(context.Context, uuid.UUID) (string, func(), error)
					}); !ok {
						err = errors.New("run-owned Treasury key store is unavailable")
					} else if len(rotationRequest) == 1 {
						rotator, rotateOK := o.treasurySessionKeys.(interface {
							AcquireRotation(context.Context, uuid.UUID, string) (string, func(), error)
						})
						if !rotateOK {
							err = errors.New("run-owned Treasury key rotation is unavailable")
						} else {
							value, release, rotateErr := rotator.AcquireRotation(r.Context(), id, rotationRequest[0])
							if rotateErr != nil {
								err = rotateErr
							} else {
								writeTreasurySessionKeyResponse(w, value, release)
								return
							}
						}
					} else {
						value, release, resolveErr := store.Acquire(r.Context(), id)
						if resolveErr != nil {
							err = resolveErr
						} else {
							writeTreasurySessionKeyResponse(w, value, release)
							return
						}
					}
				}
			default:
				http.Error(w, "unknown credential purpose", http.StatusBadRequest)
				return
			}
			if err != nil {
				code := "unavailable"
				var refused *domain.AuthorizationError
				if errors.As(err, &refused) {
					code = refused.Code
				}
				if code == "identity_refresh_unavailable" {
					fmt.Fprintln(os.Stderr, "agent identity renewal unavailable:", identityRefreshDiagnostic(err))
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				json.NewEncoder(w).Encode(map[string]string{"code": code, "recovery": "vrooli agent authorization <session-or-run>"})
				return
			}
			if credentials.BaselineToken == "" && credentials.LegacyToken == "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(credentials)
		}),
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			o.logAuthorizationBrokerFailure(err)
		}
	}()
	return func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}, nil
}

func removeStaleAuthorizationSocket(path string, dialErr error) error {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return errors.New("unsafe agent credential socket path")
	}
	if !errors.Is(dialErr, syscall.ECONNREFUSED) {
		return fmt.Errorf("agent credential broker socket is present but not connectable; preserving it: %w", dialErr)
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return nil
}
func writeTreasurySessionKeyResponse(w http.ResponseWriter, value string, release func()) {
	if release != nil {
		defer release()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"treasury_session_private_key": value})
}

func (o *Orchestrator) logAuthorizationBrokerFailure(err error) {
	fmt.Fprintln(os.Stderr, "agent authorization broker stopped:", err)
}

func localOwnerEligibilityRefusal(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"code":     code,
		"recovery": "use the original agent identity or retry after local caller binding is available",
	})
}
