package browsertargets

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/browser-automation-studio/automation/driver"
)

const (
	OwnerHeader = "X-Browser-Target-Owner"
	LeaseHeader = "X-Browser-Target-Lease"

	scope = "browser-automation-studio:browser-targets.manage"
)

var GatewayRole = principalrole.NewRole("scenario-authenticator:browser-automation-studio", scope,
	"browser-automation-studio", "-browser-targets", "browser targets gateway")

// Register mounts the signed TCP contract used by previous Web Console builds.
func Register(r chi.Router, service *Service, verifier authn.TokenVerifier) {
	if verifier == nil {
		registerTargets(r, nil)
		return
	}
	provider := authn.TokenProvider{ProviderSource: identity.SourceScenarioAuthenticator, Verifier: verifier,
		Extract: func(req *http.Request) string {
			value, found := strings.CutPrefix(strings.TrimSpace(req.Header.Get("Authorization")), "Bearer ")
			if !found {
				return ""
			}
			return strings.TrimSpace(value)
		}}
	registerTargets(r, service, authn.Middleware(authn.Config{Providers: []authn.Provider{provider}}), requireGateway)
}

// PrivateHandler serves only the browser workspace contract. Mount it on the
// native workspace IPC listener, which admits the running Web Console API.
// The gateway supplies the owner key after resolving its human caller.
func PrivateHandler(service *Service) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(routes chi.Router) {
		registerTargets(routes, service)
	})
	return r
}

func registerTargets(r chi.Router, service *Service, gateway ...func(http.Handler) http.Handler) {
	r.Route("/browser/targets", func(targets chi.Router) {
		if service == nil {
			targets.HandleFunc("/*", func(w http.ResponseWriter, _ *http.Request) {
				writeError(w, ErrUnavailable)
			})
			return
		}
		targets.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				next.ServeHTTP(w, req)
			})
		})
		targets.Use(gateway...)
		targets.Use(requireTargetOwner)

		targets.Get("/", func(w http.ResponseWriter, req *http.Request) {
			list, err := service.List(req.Header.Get(OwnerHeader))
			writeResult(w, http.StatusOK, map[string]any{"targets": list}, err)
		})
		targets.Get("/profiles", func(w http.ResponseWriter, req *http.Request) {
			list, err := service.listSessionProfiles(req.Header.Get(OwnerHeader))
			writeResult(w, http.StatusOK, map[string]any{"profiles": list}, err)
		})
		targets.Post("/", func(w http.ResponseWriter, req *http.Request) {
			var body createRequest
			if err := decodeBody(w, req, &body, 2<<10); err != nil {
				writeError(w, err)
				return
			}
			target, err := service.create(req.Context(), req.Header.Get(OwnerHeader), body, req.Header.Get("Idempotency-Key"))
			writeResult(w, http.StatusCreated, target, err)
		})
		targets.Post("/default/open", func(w http.ResponseWriter, req *http.Request) {
			target, err := service.OpenDefault(req.Context(), req.Header.Get(OwnerHeader))
			writeResult(w, http.StatusOK, target, err)
		})
		targets.Route("/{id}", func(perTarget chi.Router) {
			registerTargetHandoffRoutes(perTarget, service)
			registerTargetStateRoute(perTarget, service)
			registerHistoryRoutes(perTarget, service)
			perTarget.Get("/frame-stream", targetEndpoint(service.serveFrameStream))
			perTarget.Post("/open", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				target, err := service.Open(req.Context(), owner, id)
				writeResult(w, http.StatusOK, target, err)
			}))
			perTarget.Post("/open-address", targetEndpoint(service.serveOpenAddress))
			perTarget.Post("/claim", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				target, err := service.Claim(req.Context(), owner, id, req.Header.Get(LeaseHeader))
				writeResult(w, http.StatusOK, target, err)
			}))
			perTarget.Post("/release", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				if err := service.Release(req.Context(), owner, id, req.Header.Get(LeaseHeader)); err != nil {
					writeError(w, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			perTarget.Get("/frame", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				frame, err := service.Frame(req.Context(), owner, id)
				if err != nil {
					writeError(w, err)
					return
				}
				// The driver hashes the encoded JPEG. Conditional reads skip
				// base64 decode and transfer when its pixels have not changed.
				if hash, err := hex.DecodeString(frame.ContentHash); err == nil && len(hash) == 16 {
					tag := `"` + frame.ContentHash + `"`
					w.Header().Set("ETag", tag)
					if req.Header.Get("If-None-Match") == tag {
						w.WriteHeader(http.StatusNotModified)
						return
					}
				}
				encoded, ok := strings.CutPrefix(frame.Image, "data:image/jpeg;base64,")
				data, err := base64.StdEncoding.DecodeString(encoded)
				if !ok || err != nil || len(data) == 0 {
					writeError(w, ErrUnavailable)
					return
				}
				w.Header().Set("Content-Type", "image/jpeg")
				w.Header().Set("X-Browser-Frame-Width", strconv.Itoa(frame.Width))
				w.Header().Set("X-Browser-Frame-Height", strconv.Itoa(frame.Height))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
			}))
			perTarget.Post("/input", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var event inputEvent
				if err := decodeBody(w, req, &event, 8<<10); err != nil || !event.valid() {
					writeError(w, ErrInvalid)
					return
				}
				body, err := json.Marshal(event)
				if err != nil {
					writeError(w, ErrInvalid)
					return
				}
				receipt, err := service.Input(req.Context(), owner, id, req.Header.Get(LeaseHeader), body)
				writeResult(w, http.StatusOK, receipt, err)
			}))
			perTarget.Post("/navigate", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var body struct {
					URL       string                   `json:"url"`
					Operation driver.HistoryNavigation `json:"operation"`
				}
				if err := decodeBody(w, req, &body, 8<<10); err != nil {
					writeError(w, err)
					return
				}
				if body.Operation != "" && body.URL != "" {
					writeError(w, ErrInvalid)
					return
				}
				var current string
				var err error
				if body.Operation != "" {
					current, err = service.navigateHistory(req.Context(), owner, id, req.Header.Get(LeaseHeader), body.Operation)
				} else {
					current, err = service.Navigate(req.Context(), owner, id, req.Header.Get(LeaseHeader), body.URL)
				}
				writeResult(w, http.StatusOK, map[string]string{"url": current}, err)
			}))
			perTarget.Post("/viewport", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var size viewportSize
				if err := decodeBody(w, req, &size, 2<<10); err != nil {
					writeError(w, err)
					return
				}
				actual, err := service.updateViewport(req.Context(), owner, id, req.Header.Get(LeaseHeader), size)
				writeResult(w, http.StatusOK, actual, err)
			}))
		})
	})
}

func requireGateway(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		principal, ok := identity.PrincipalFromContext(req.Context())
		if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService {
			http.Error(w, "Verified Web Console service identity required", http.StatusUnauthorized)
			return
		}
		source, err := GatewayRole.Source(principal)
		if err != nil || source != "web-console" {
			http.Error(w, "Web Console browser targets role required", http.StatusForbidden)
			return
		}
		if _, err := authn.RequireCapability(req.Context(), scope); err != nil {
			http.Error(w, "Browser targets capability required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, req)
	})
}

func requireTargetOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		owner := req.Header.Get(OwnerHeader)
		decoded, err := hex.DecodeString(owner)
		if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != owner {
			writeError(w, ErrInvalid)
			return
		}
		next.ServeHTTP(w, req)
	})
}

func targetEndpoint(handle func(http.ResponseWriter, *http.Request, string, uuid.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		value := chi.URLParam(req, "id")
		id, err := uuid.Parse(value)
		if err != nil || id == uuid.Nil || id.String() != value {
			writeError(w, ErrNotFound)
			return
		}
		handle(w, req, req.Header.Get(OwnerHeader), id)
	}
}

func decodeBody(w http.ResponseWriter, req *http.Request, value any, limit int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return ErrInvalid
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ErrInvalid
	}
	return nil
}

func writeResult(w http.ResponseWriter, status int, value any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	reason := ErrUnavailable
	for _, mapped := range []struct {
		failure error
		status  int
	}{
		{ErrNotFound, http.StatusNotFound},
		{ErrCreateConflict, http.StatusConflict},
		{ErrOffline, http.StatusConflict},
		{ErrClaimed, http.StatusConflict},
		{ErrLease, http.StatusConflict},
		{ErrOriginChanged, http.StatusConflict},
		{ErrViewportChanged, http.StatusConflict},
		{ErrInvalid, http.StatusBadRequest},
	} {
		if errors.Is(err, mapped.failure) {
			reason, status = mapped.failure, mapped.status
			break
		}
	}
	writeResult(w, status, map[string]string{"error": reason.Error()}, nil)
}

type inputEvent struct {
	Type                   string   `json:"type"`
	Action                 string   `json:"action,omitempty"`
	X                      *float64 `json:"x,omitempty"`
	Y                      *float64 `json:"y,omitempty"`
	Button                 string   `json:"button,omitempty"`
	Modifiers              []string `json:"modifiers,omitempty"`
	Key                    string   `json:"key,omitempty"`
	Text                   string   `json:"text,omitempty"`
	DeltaX                 *float64 `json:"delta_x,omitempty"`
	DeltaY                 *float64 `json:"delta_y,omitempty"`
	ID                     string   `json:"input_id,omitempty"`
	ExpectedViewportWidth  *int     `json:"expected_viewport_width,omitempty"`
	ExpectedViewportHeight *int     `json:"expected_viewport_height,omitempty"`
}

func (event inputEvent) valid() bool {
	if len(event.ID) > 128 || len(event.Modifiers) > 4 {
		return false
	}
	if event.ExpectedViewportWidth != nil || event.ExpectedViewportHeight != nil {
		if event.ExpectedViewportWidth == nil || event.ExpectedViewportHeight == nil ||
			event.Type == "keyboard" || event.Action == "up" {
			return false
		}
		size := viewportSize{Width: *event.ExpectedViewportWidth, Height: *event.ExpectedViewportHeight}
		if !size.valid() {
			return false
		}
	}
	for _, modifier := range event.Modifiers {
		switch modifier {
		case "Alt", "Control", "Meta", "Shift":
		default:
			return false
		}
	}
	switch event.Type {
	case "pointer":
		switch event.Action {
		case "", "move", "down", "up", "click":
		default:
			return false
		}
		switch event.Button {
		case "", "left", "right", "middle":
		default:
			return false
		}
		return event.X != nil && event.Y != nil && *event.X >= 0 && *event.Y >= 0
	case "keyboard":
		return (event.Key != "") != (event.Text != "")
	case "wheel":
		return event.DeltaX != nil || event.DeltaY != nil
	default:
		return false
	}
}
