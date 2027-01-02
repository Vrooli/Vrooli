package browsertargets

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

const (
	OwnerHeader = "X-Browser-Target-Owner"
	LeaseHeader = "X-Browser-Target-Lease"

	scope = "device-control:browser-targets.manage"
)

var GatewayRole = principalrole.NewRole("scenario-authenticator:device-control", scope,
	"device-control", "-browser-targets", "browser targets gateway")

// ChromeSharing mints the owner-driven Chrome share an authenticated operator
// picks a tab from, and projects that share as a browser target. It is the
// Device Control "Studio" tab lease: no agent run and no second permission
// gate. browsertargets only relays the one-time pairing code and the owner's
// view/control requests; Device Control owns the tab lease.
type ChromeSharing interface {
	Invite(owner string) (ChromeInvite, error)
	List(owner string) []Target
	State(owner, id string) (Target, bool)
	Frame(ctx context.Context, owner, id string) (ChromeFrame, error)
	Claim(owner, id, token string) (Target, error)
	Release(owner, id, token string) error
	Input(ctx context.Context, owner, id, token string, event InputEvent) error
	NavigationHistory(ctx context.Context, owner, id, token string) (*driver.NavigationHistory, error)
	Navigate(ctx context.Context, owner, id, token string, destination NavigationRequest) (string, error)
}

// ChromeInvite is the one-time, owner-scoped request to share one Chrome tab.
type ChromeInvite struct {
	ID      string    `json:"id"`
	Origin  string    `json:"bridge_origin"`
	Code    string    `json:"pairing_code"`
	Expires time.Time `json:"expires_at"`
}

// ChromeFrame is one fresh JPEG of the owner's shared tab plus the revision
// that binds the next input event to it.
type ChromeFrame struct {
	JPEG     []byte
	Width    int
	Height   int
	Revision string
}

// Register mounts the Web Console TCP contract inside /api/v1/browser.
func Register(r chi.Router, service *Service, verifier authn.TokenVerifier) {
	if verifier == nil {
		registerTargets(r, nil, nil)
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
	registerTargets(r, service, nil, authn.Middleware(authn.Config{Providers: []authn.Provider{provider}}), requireGateway)
}

// PrivateHandler serves only the browser workspace contract. Mount it on the
// native workspace IPC listener, which admits the running Web Console API.
// The gateway supplies the owner key after resolving its human caller.
func PrivateHandler(service *Service, chrome ChromeSharing) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1/browser", func(routes chi.Router) {
		registerTargets(routes, service, chrome)
	})
	return r
}

func registerTargets(r chi.Router, service *Service, chrome ChromeSharing, gateway ...func(http.Handler) http.Handler) {
	r.Route("/targets", func(targets chi.Router) {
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

		if chrome != nil {
			// The remote owner picks a Chrome tab to watch at once. Device
			// Control mints the owner's one-time studio code; the extension
			// pairs it directly and the tab streams to the owner, with no
			// agent run and no separate permission.
			targets.Post("/chrome", func(w http.ResponseWriter, req *http.Request) {
				invite, err := chrome.Invite(req.Header.Get(OwnerHeader))
				writeResult(w, http.StatusOK, invite, err)
			})
		}

		targets.Get("/", func(w http.ResponseWriter, req *http.Request) {
			owner := req.Header.Get(OwnerHeader)
			list, err := service.List(owner)
			if err == nil && chrome != nil {
				// The owner's own shared Chrome tabs are browser targets too, so
				// Web Console's existing pane shows and drives them inline.
				list = append(chrome.List(owner), list...)
			}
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
			perTarget.Use(chromeTargetMiddleware(chrome))
			registerTargetHandoffRoutes(perTarget, service)
			registerTargetStateRoute(perTarget, service)
			registerHistoryRoutes(perTarget, service)
			perTarget.Get("/frame-stream", targetEndpoint(service.ServeFrameStream))
			perTarget.Get("/activity", targetEndpoint(service.ServeActivity))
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
			perTarget.Get("/frame", targetEndpoint(service.ServeFrame))
			perTarget.Post("/input", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var event InputEvent
				if err := decodeBody(w, req, &event, 8<<10); err != nil || event.RecordingHint {
					writeError(w, ErrInvalid)
					return
				}
				receipt, err := service.Input(req.Context(), owner, id, req.Header.Get(LeaseHeader), event)
				writeResult(w, http.StatusOK, receipt, err)
			}))
			perTarget.Get("/navigation-history", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				history, err := service.NavigationHistory(req.Context(), owner, id, req.Header.Get(LeaseHeader))
				writeResult(w, http.StatusOK, history, err)
			}))
			perTarget.Post("/extension-action", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var action ExtensionActionRequest
				if err := decodeBody(w, req, &action, 16<<10); err != nil {
					writeError(w, ErrInvalid)
					return
				}
				result, err := service.ExtensionAction(req.Context(), owner, id, req.Header.Get(LeaseHeader), action)
				writeResult(w, http.StatusOK, result, err)
			}))
			perTarget.Post("/navigate", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var body NavigationRequest
				if err := decodeBody(w, req, &body, 8<<10); err != nil || !body.valid() {
					writeError(w, ErrInvalid)
					return
				}
				var current string
				var err error
				if body.Operation == driver.HistoryTraverse {
					current, err = service.TraverseHistory(req.Context(), owner, id, req.Header.Get(LeaseHeader), body.EntryID)
				} else if body.Operation != "" {
					current, err = service.NavigateHistory(req.Context(), owner, id, req.Header.Get(LeaseHeader), body.Operation)
				} else {
					current, err = service.Navigate(req.Context(), owner, id, req.Header.Get(LeaseHeader), body.URL)
				}
				writeResult(w, http.StatusOK, map[string]string{"url": current}, err)
			}))
			perTarget.Post("/viewport", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
				var size ViewportSize
				if err := decodeBody(w, req, &size, 2<<10); err != nil {
					writeError(w, err)
					return
				}
				actual, err := service.UpdateViewport(req.Context(), owner, id, req.Header.Get(LeaseHeader), size)
				writeResult(w, http.StatusOK, actual, err)
			}))
		})
	})
}

// ServeFrame checks the current page binding before returning a conditional JPEG.
func (s *Service) ServeFrame(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
	frame, err := s.Frame(req.Context(), owner, id)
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
		if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != owner || len(req.Header.Values(OwnerHeader)) != 1 || len(req.Header.Values(LeaseHeader)) > 1 {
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
		{ErrHistoryExtension, http.StatusConflict},
		{driver.ErrNavigationUnavailable, http.StatusConflict},
		{ErrNotFound, http.StatusNotFound},
		{ErrCreateConflict, http.StatusConflict},
		{ErrOffline, http.StatusConflict},
		{ErrClaimed, http.StatusConflict},
		{ErrLease, http.StatusConflict},
		{ErrOriginChanged, http.StatusConflict},
		{ErrViewportChanged, http.StatusConflict},
		{ErrInputRejected, http.StatusConflict},
		{ErrPrivateContent, http.StatusLocked},
		{ErrInvalid, http.StatusBadRequest},
	} {
		if errors.Is(err, mapped.failure) {
			reason, status = mapped.failure, mapped.status
			break
		}
	}
	writeResult(w, status, map[string]string{"error": reason.Error()}, nil)
}

// NavigationRequest is shared by managed browsers and owner-shared tabs.
type NavigationRequest struct {
	URL       string                   `json:"url"`
	Operation driver.HistoryNavigation `json:"operation"`
	EntryID   string                   `json:"entryId"`
}

func (n NavigationRequest) valid() bool {
	return (n.Operation == "") != (n.URL == "") && (n.Operation == driver.HistoryTraverse) == (n.EntryID != "") && len(n.EntryID) <= 128
}

type InputEvent struct {
	RecordingHint          bool     `json:"recording_hint,omitempty"`
	Type                   string   `json:"type"`
	Action                 string   `json:"action,omitempty"`
	X                      *float64 `json:"x,omitempty"`
	Y                      *float64 `json:"y,omitempty"`
	X2                     *float64 `json:"x2,omitempty"`
	Y2                     *float64 `json:"y2,omitempty"`
	DurationMS             *int     `json:"duration_ms,omitempty"`
	ClickCount             *int     `json:"click_count,omitempty"`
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

func (event InputEvent) valid() bool {
	if len(event.ID) > 128 || len(event.Modifiers) > 4 || len(event.Text) > 8192 || len(event.Key) > 128 ||
		(event.X == nil) != (event.Y == nil) ||
		event.RecordingHint && event.Type != "touch" && (event.Type != "pointer" || !slices.Contains([]string{"click", "down", "up"}, event.Action)) ||
		event.Type != "touch" && (event.X2 != nil || event.Y2 != nil || event.DurationMS != nil) ||
		event.ClickCount != nil && (event.Type != "pointer" || event.Action != "click" || *event.ClickCount < 1 || *event.ClickCount > 3) {
		return false
	}
	width, height := viewportMaxSide, viewportMaxSide
	if event.ExpectedViewportWidth != nil || event.ExpectedViewportHeight != nil {
		if event.ExpectedViewportWidth == nil || event.ExpectedViewportHeight == nil ||
			event.Type == "keyboard" || event.Action == "up" {
			return false
		}
		size := ViewportSize{Width: *event.ExpectedViewportWidth, Height: *event.ExpectedViewportHeight}
		if !size.valid() {
			return false
		}
		width, height = size.Width, size.Height
	}
	if event.X != nil && !(*event.X >= 0 && *event.X < float64(width) && *event.Y >= 0 && *event.Y < float64(height)) {
		return false
	}
	for i, modifier := range event.Modifiers {
		if slices.Contains(event.Modifiers[:i], modifier) {
			return false
		}
		switch modifier {
		case "Alt", "Control", "Meta", "Shift":
		default:
			return false
		}
	}
	switch event.Type {
	case "touch":
		if event.ExpectedViewportWidth == nil || !(driver.Viewport{Width: width, Height: height}).Phone() || event.X == nil || event.Key != "" || event.Text != "" || event.Button != "" ||
			len(event.Modifiers) > 0 || event.DeltaX != nil || event.DeltaY != nil {
			return false
		}
		if event.Action == "swipe" {
			return event.DurationMS != nil && *event.DurationMS >= 1 && *event.DurationMS <= 4000 &&
				event.X2 != nil && event.Y2 != nil && *event.X2 >= 0 && *event.X2 < float64(width) && *event.Y2 >= 0 && *event.Y2 < float64(height) &&
				(*event.X != *event.X2 || *event.Y != *event.Y2)
		}
		if event.X2 != nil || event.Y2 != nil {
			return false
		}
		if event.Action == "long-press" {
			return event.DurationMS != nil && *event.DurationMS >= 500 && *event.DurationMS <= 4000
		}
		return event.DurationMS == nil && (event.Action == "tap" || event.Action == "double-tap")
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
		return event.X != nil && event.Key == "" && event.Text == "" && event.DeltaX == nil && event.DeltaY == nil
	case "keyboard":
		return event.Action == "" && event.Button == "" && event.X == nil && event.DeltaX == nil && event.DeltaY == nil &&
			(event.Key != "") != (event.Text != "") && (event.Text == "" || len(event.Modifiers) == 0)
	case "wheel":
		validDelta := func(delta *float64) bool { return delta == nil || math.Abs(*delta) < 1e6 }
		return event.Action == "" && event.Key == "" && event.Text == "" && event.Button == "" && len(event.Modifiers) == 0 &&
			(event.DeltaX != nil || event.DeltaY != nil) && validDelta(event.DeltaX) && validDelta(event.DeltaY)
	default:
		return false
	}
}
