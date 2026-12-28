package delivery

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	internal "landing-page-business-suite-api/internal/delivery"
)

type AppRequest struct {
	AppKey          string                 `json:"app_key"`
	Name            string                 `json:"name"`
	Tagline         string                 `json:"tagline"`
	Description     string                 `json:"description"`
	IconURL         string                 `json:"icon_url"`
	ScreenshotURL   string                 `json:"screenshot_url"`
	InstallOverview string                 `json:"install_overview"`
	InstallSteps    []string               `json:"install_steps"`
	Storefronts     []internal.Storefront  `json:"storefronts"`
	Metadata        map[string]interface{} `json:"metadata"`
	DisplayOrder    *int                   `json:"display_order"`
	Platforms       []json.RawMessage      `json:"platforms"`
}

type (
	AppCatalog interface {
		ListApps(string) ([]internal.App, error)
		UpsertApp(internal.App) (*internal.App, error)
		DeleteApp(string, string) error
	}
	AppDependencies struct {
		BundleKey    func() string
		PathParam    func(*http.Request, string) (string, bool)
		DecodeJSON   func(http.ResponseWriter, *http.Request, any) bool
		WriteError   func(http.ResponseWriter, int, string, string)
		WriteData    func(http.ResponseWriter, any)
		WriteSuccess func(http.ResponseWriter)
	}
)

type appPayloadValidationError struct{ err error }

func (e *appPayloadValidationError) Error() string { return e.err.Error() }

// upsertAppFromPayload is the shared app-catalog mutation boundary. REST and
// Connect own only decoding/projection and transport-specific error mapping.
func upsertAppFromPayload(payload AppRequest, bundleKey, overrideKey string, catalog AppCatalog) (*internal.App, error) {
	app, err := BuildAppFromPayload(payload, bundleKey, overrideKey)
	if err != nil {
		return nil, &appPayloadValidationError{err: err}
	}
	return catalog.UpsertApp(app)
}

func ListApps(deps AppDependencies, catalog AppCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apps, err := catalog.ListApps(deps.BundleKey())
		if err != nil {
			deps.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("failed to list download apps: %v", err), "server_error")
			return
		}
		deps.WriteData(w, map[string]interface{}{"apps": apps})
	}
}

// CreateApp creates a new application using its payload key.
func CreateApp(deps AppDependencies, catalog AppCatalog) http.HandlerFunc {
	return saveApp(deps, catalog, "")
}

// SaveApp updates listing details while preserving installer versions.
func SaveApp(deps AppDependencies, catalog AppCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, ok := deps.PathParam(r, "app_key")
		if !ok || strings.TrimSpace(appKey) == "" {
			deps.WriteError(w, http.StatusBadRequest, "app_key path parameter is required", "validation")
			return
		}
		saveApp(deps, catalog, appKey)(w, r)
	}
}

func saveApp(deps AppDependencies, catalog AppCatalog, overrideKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload AppRequest
		if !deps.DecodeJSON(w, r, &payload) {
			return
		}
		saved, err := upsertAppFromPayload(payload, deps.BundleKey(), overrideKey, catalog)
		if err != nil {
			var payloadErr *appPayloadValidationError
			if errors.As(err, &payloadErr) {
				deps.WriteError(w, http.StatusBadRequest, payloadErr.Error(), "validation")
				return
			}
			deps.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("failed to save download app: %v", err), "server_error")
			return
		}
		deps.WriteData(w, saved)
	}
}

// DeleteApp removes an application identified by the route key.
func DeleteApp(deps AppDependencies, catalog AppCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appKey, ok := deps.PathParam(r, "app_key")
		if !ok || strings.TrimSpace(appKey) == "" {
			deps.WriteError(w, http.StatusBadRequest, "app_key path parameter is required", "validation")
			return
		}
		if err := catalog.DeleteApp(deps.BundleKey(), appKey); err != nil {
			if errors.Is(err, internal.ErrAppNotFound) {
				deps.WriteError(w, http.StatusNotFound, "download app not found", "not_found")
			} else {
				deps.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("failed to delete download app: %v", err), "server_error")
			}
			return
		}
		deps.WriteSuccess(w)
	}
}

func BuildAppFromPayload(payload AppRequest, bundleKey, overrideKey string) (internal.App, error) {
	appKey := strings.TrimSpace(overrideKey)
	if appKey == "" {
		appKey = strings.TrimSpace(payload.AppKey)
	}
	if appKey == "" {
		return internal.App{}, fmt.Errorf("app_key is required")
	}
	displayOrder := 0
	if payload.DisplayOrder != nil {
		displayOrder = *payload.DisplayOrder
	}
	app := internal.App{
		BundleKey:       bundleKey,
		AppKey:          appKey,
		Name:            strings.TrimSpace(payload.Name),
		Tagline:         strings.TrimSpace(payload.Tagline),
		Description:     strings.TrimSpace(payload.Description),
		IconURL:         strings.TrimSpace(payload.IconURL),
		ScreenshotURL:   strings.TrimSpace(payload.ScreenshotURL),
		InstallOverview: strings.TrimSpace(payload.InstallOverview),
		InstallSteps:    FilterStrings(payload.InstallSteps),
		Storefronts:     payload.Storefronts,
		Metadata:        payload.Metadata,
		DisplayOrder:    displayOrder,
	}
	if app.Name == "" {
		return internal.App{}, fmt.Errorf("name is required")
	}
	storefronts, err := internal.NormalizeStorefrontLinks(app.Storefronts)
	if err != nil {
		return internal.App{}, err
	}
	app.Storefronts = storefronts
	if len(payload.Platforms) > 0 {
		return internal.App{}, fmt.Errorf("platforms are read-only. Promote releases through Deployment Manager")
	}
	return app, nil
}

func FilterStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			result = append(result, v)
		}
	}
	return result
}
