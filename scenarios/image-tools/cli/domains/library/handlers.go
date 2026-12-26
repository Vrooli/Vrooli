package library

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

type handlers struct {
	core *cliapp.ScenarioApp
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries", nil)
}

func (h *handlers) audit(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"limit", "cursor"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/audit-events"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) create(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost, "/api/v1/library/libraries", map[string]string{
		"name": ctx.Flag("name"), "timezone": ctx.Flag("timezone"),
	})
}

func (h *handlers) updateLibrary(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPut,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id")),
		map[string]string{"name": ctx.Flag("name"), "timezone": ctx.Flag("timezone"), "default_metadata_policy": ctx.Flag("default-metadata-policy")})
}

func (h *handlers) folders(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/folders"
	if state := ctx.Flag("state"); state != "" {
		endpoint += "?state=" + url.QueryEscape(state)
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) folderCreate(ctx cliapp.RunContext) error {
	settings, err := parseJSONFlag(ctx.Flag("settings"))
	if err != nil {
		return fmt.Errorf("--settings: %w", err)
	}
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/folders",
		map[string]any{"label": ctx.Flag("label"), "settings": settings})
}

func (h *handlers) folderUpdate(ctx cliapp.RunContext) error {
	settings, err := parseJSONFlag(ctx.Flag("settings"))
	if err != nil {
		return fmt.Errorf("--settings: %w", err)
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/folders/" + url.PathEscape(ctx.Positional("folder-id"))
	return h.request(ctx, http.MethodPut, endpoint, map[string]any{"label": ctx.Flag("label"), "settings": settings})
}

func (h *handlers) folderArchive(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/folders/"+url.PathEscape(ctx.Positional("folder-id")), nil)
}

func (h *handlers) folderRestore(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/folders/"+url.PathEscape(ctx.Positional("folder-id"))+"/restore", nil)
}

func (h *handlers) folderLocations(ctx cliapp.RunContext) error {
	return h.folderReconciliationRead(ctx, "locations")
}

// Only the owner-selected destination is opened. Both paths on the wire are
// catalog names, even when this folder stores a flattened hierarchy.
func (h *handlers) folderRelink(ctx cliapp.RunContext) error {
	from, to := ctx.Positional("from-relative-path"), ctx.Positional("to-relative-path")
	if err := validateFolderReconciliationPath(from); err != nil {
		return fmt.Errorf("from-relative-path: %w", err)
	}
	if err := validateFolderReconciliationPath(to); err != nil {
		return fmt.Errorf("to-relative-path: %w", err)
	}
	root, err := openFolderRoot(ctx.Positional("source-dir"))
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := openFolderFile(root, to)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	candidate := folderImportCandidate{RelativePath: to, SizeBytes: info.Size(), SourceModifiedAt: info.ModTime().UTC()}
	digest, err := fingerprintFolderFile(file, candidate, io.Discard)
	if err != nil {
		return err
	}
	transfer := h.transfer(ctx)
	if err = transfer.load(context.Background(), ""); err != nil {
		return err
	}
	if !transfer.run.Settings.PreserveHierarchy {
		to = flattenedFolderImportPath(to)
	}
	return h.request(ctx, http.MethodPost, transfer.folderPath()+"/relink", map[string]any{
		"from_relative_path": from, "to_relative_path": to, "sha256": digest,
		"size_bytes": candidate.SizeBytes, "source_modified_at": candidate.SourceModifiedAt,
	})
}

func (h *handlers) assets(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, pair := range [][2]string{{"q", "q"}, {"cursor", "cursor"}, {"limit", "limit"}, {"sort", "sort"}, {"state", "state"}, {"favorite", "favorite"}, {"review-state", "review_state"}, {"min-rating", "min_rating"}, {"min-width", "min_width"}, {"max-width", "max_width"}, {"min-height", "min_height"}, {"max-height", "max_height"}, {"format", "format"}, {"media-type", "media_type"}, {"orientation-state", "orientation_state"}} {
		if value := ctx.Flag(pair[0]); value != "" {
			values.Set(pair[1], value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) configurationImport(ctx cliapp.RunContext) error {
	configPath := strings.TrimSpace(ctx.Flag("config"))
	if configPath == "" {
		return fmt.Errorf("--config is required")
	}
	file, err := os.Open(configPath)
	if err != nil {
		return fmt.Errorf("open configuration file %q: %w", configPath, err)
	}
	defer file.Close()

	encoded, err := io.ReadAll(io.LimitReader(file, maxConfigurationBytes+1))
	if err != nil {
		return fmt.Errorf("read configuration file: %w", err)
	}
	if !validConfiguration(encoded) {
		return fmt.Errorf("--config must contain a version 1 collection configuration no larger than 8 MiB")
	}
	applyDetectionPolicies := strings.TrimSpace(ctx.Flag("apply-detection-policies"))
	if applyDetectionPolicies != "" && !strings.EqualFold(applyDetectionPolicies, "true") && !strings.EqualFold(applyDetectionPolicies, "false") {
		return fmt.Errorf("--apply-detection-policies must be true or false")
	}
	payload := struct {
		Configuration          json.RawMessage `json:"configuration"`
		ApplyDetectionPolicies bool            `json:"apply_detection_policies"`
	}{Configuration: encoded, ApplyDetectionPolicies: strings.EqualFold(applyDetectionPolicies, "true")}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/configuration/import"
	return h.request(ctx, http.MethodPost, endpoint, payload)
}

func (h *handlers) request(ctx cliapp.RunContext, method, path string, payload any) error {
	data, err := h.requestBytes(method, path, payload)
	if err != nil || len(data) == 0 {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, data, "", "  "); err != nil {
		return fmt.Errorf("decode library response: %w", err)
	}
	_, err = fmt.Fprintln(ctx.Stdout(), pretty.String())
	return err
}

func (h *handlers) requestBytes(method, path string, payload any) ([]byte, error) {
	body, err := h.openResponse(method, path, payload)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, 8<<20+1))
	if err != nil {
		return nil, fmt.Errorf("read library response: %w", err)
	}
	if len(data) > 8<<20 {
		return nil, fmt.Errorf("library response exceeds 8 MiB")
	}
	return data, nil
}

func (h *handlers) openResponse(method, path string, payload any) (io.ReadCloser, error) {
	client, baseURL := cliapp.NewConnectHTTPClient(h.core)
	req, err := libraryRequest(context.Background(), method, strings.TrimRight(baseURL, "/")+path, payload)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("library %s: %w", strings.ToLower(method), err)
	}
	if err = checkTransferStatus(resp); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp.Body, nil
}

func newOperationID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func parseJSONFlag(raw string) (any, error) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, fmt.Errorf("expected a JSON object: %w", err)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return value, nil
}

func parseJSONObjectFlag(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil || value == nil {
		if err == nil {
			err = fmt.Errorf("expected a JSON object")
		}
		return nil, err
	}
	return value, nil
}

func parseIDList(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			return nil, fmt.Errorf("provide comma-separated photo IDs")
		}
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("duplicate photo ID %q", id)
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 || len(ids) > 200 {
		return nil, fmt.Errorf("provide between 1 and 200 photo IDs")
	}
	return ids, nil
}
