// Package workspace binds the document, catalog and delivery HTTP surfaces to cli-core.
package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

type doc = map[string]any
type handler = func(cliapp.RunContext) error

func Register(manifest []byte) ([]cliapp.SubcommandGroup, error) {
	var groups []cliapp.SubcommandGroup
	for _, group := range []struct {
		name     string
		commands map[string]handler
	}{
		{"workspace", map[string]handler{
			"list": list, "get": readBrand, "save": save, "create": create, "approve": approve,
			"version": readBrand, "restore": restore, "export": export,
			"settings": settings, "configure": configure, "storage": storage, "backup": backup, "drawing": func(c cliapp.RunContext) error { return request(c, "GET", "/workspace/drawing", nil, nil) },
		}},
		{"agents", map[string]handler{"list": func(c cliapp.RunContext) error { return request(c, "GET", "/agent-requests", nil, nil) }, "allow": decide("allow"), "decline": decide("deny")}},
		{"intake", map[string]handler{"name": checkName, "site": website, "voice": voice}},
		{"catalog", map[string]handler{"list": func(c cliapp.RunContext) error { return request(c, "GET", "/catalog", nil, nil) }, "get": catalog}},
		{"delivery", map[string]handler{"preview": delivery("preview"), "apply": delivery("apply"), "detach": delivery("detach")}},
	} {
		g, err := cliapp.LoadFromManifest(manifest, group.name, group.commands)
		if err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, nil
}

const brands = "/workspace/brands/"
const pngPrefix = "data:image/png;base64,"

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func request(ctx cliapp.RunContext, method, path string, body, out any) error {
	return send(ctx, method, path, body, out, nil)
}

// CLI documents carry a transient revision so a file edited after "get"
// cannot overwrite a concurrent browser change. Strip it before storage.
func saveDocument(ctx cliapp.RunContext, path string, b doc, out any) error {
	headers := map[string]string{}
	if raw, ok := b["_revision"]; ok {
		rev, ok := raw.(string)
		if !ok || !validRevision.MatchString(rev) {
			return errors.New("invalid _revision, fetch the document again")
		}
		headers["If-Match"] = strconv.Quote(rev)
		delete(b, "_revision")
	}
	return send(ctx, "PUT", path, b, out, headers)
}

var validRevision = regexp.MustCompile("^[a-f0-9]{64}$")

func send(ctx cliapp.RunContext, method, path string, body, out any, headers map[string]string) error {
	data, err := ctx.Core().RequestWithHeaders(method, path, nil, body, headers)
	if err != nil {
		return err
	}
	if out == nil {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	if err = json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: invalid response: %w", path, err)
	}
	return nil
}

func list(ctx cliapp.RunContext) error {
	var result struct{ Brands []doc }
	if err := request(ctx, "GET", "/workspace", nil, &result); err != nil {
		return err
	}
	rows := make([]doc, 0, len(result.Brands))
	for _, b := range result.Brands {
		rows = append(rows, doc{"id": b["id"], "name": b["name"], "st": b["st"], "ver": b["ver"], "apps": b["apps"]})
	}
	return cliapp.PrintJSON(ctx.Stdout(), rows)
}

func settings(ctx cliapp.RunContext) error {
	var result struct {
		Settings  doc
		Revisions map[string]string
	}
	if err := request(ctx, "GET", "/workspace", nil, &result); err != nil {
		return err
	}
	if rev := result.Revisions["$settings"]; rev != "" {
		result.Settings["_revision"] = rev
	}
	return cliapp.PrintJSON(ctx.Stdout(), result.Settings)
}

func version(ctx cliapp.RunContext) (int, error) {
	v, err := strconv.Atoi(ctx.Flag("version"))
	if err != nil || v < 1 {
		return 0, errors.New("expected a positive --version")
	}
	return v, nil
}

func get(ctx cliapp.RunContext, snapshot bool) (doc, error) {
	id := ctx.Positional("id")
	if !identifier.MatchString(id) {
		return nil, errors.New("invalid brand identifier")
	}
	path := brands + id
	if snapshot {
		n, err := version(ctx)
		if err != nil {
			return nil, err
		}
		path += fmt.Sprintf("/versions/%d", n)
	}
	var b doc
	if err := request(ctx, "GET", path, nil, &b); err != nil {
		return nil, err
	}
	if !snapshot {
		canonical, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		b["_revision"] = fmt.Sprintf("%x", sha256.Sum256(canonical))
	}
	if b["id"] != id {
		return nil, errors.New("brand identifier mismatch")
	}
	return b, nil
}

func readBrand(ctx cliapp.RunContext) error {
	b, err := get(ctx, ctx.FlagDeclared("version"))
	if err != nil {
		return err
	}
	return cliapp.PrintJSON(ctx.Stdout(), b)
}

func put(ctx cliapp.RunContext, b doc) error {
	return writeBrand(ctx, b, false)
}

func writeBrand(ctx cliapp.RunContext, b doc, createOnly bool) error {
	id, _ := b["id"].(string)
	if !identifier.MatchString(id) {
		return errors.New("invalid brand identifier")
	}
	var result doc
	var err error
	if createOnly {
		err = send(ctx, "PUT", brands+id, b, &result, map[string]string{"If-None-Match": "*"})
	} else {
		err = saveDocument(ctx, brands+id, b, &result)
	}
	if err != nil {
		return err
	}
	if result["saved"] != true {
		return errors.New("server did not confirm save")
	}
	return cliapp.PrintJSON(ctx.Stdout(), doc{"id": id, "name": b["name"], "ver": b["ver"], "st": b["st"]})
}

func create(ctx cliapp.RunContext) error {
	return writeBrand(ctx, doc{"id": ctx.Positional("id"), "name": ctx.Flag("name"), "ver": 0, "st": "draft", "line": "", "mine": 1}, true)
}

func load(path string) (doc, error) {
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	var b doc
	if err = json.Unmarshal(raw, &b); err != nil || b == nil {
		return nil, errors.New("expected a JSON object")
	}
	return b, nil
}

func save(ctx cliapp.RunContext) error {
	b, err := load(ctx.Flag("file"))
	if err != nil {
		return err
	}
	return put(ctx, b)
}

func configure(ctx cliapp.RunContext) error {
	b, err := load(ctx.Flag("file"))
	if err != nil {
		return err
	}
	return saveDocument(ctx, "/workspace/settings", b, nil)
}

func flatPNG(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	info, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || info.Width != info.Height || info.Width < 16 || info.Width > 4096 {
		return "", fmt.Errorf("%s: expected a square PNG between 16 and 4096 pixels", path)
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		return "", err
	}
	return pngPrefix + base64.StdEncoding.EncodeToString(data), nil
}

func approve(ctx cliapp.RunContext) error {
	b, err := get(ctx, false)
	if err != nil {
		return err
	}
	if err := prepareArtwork(ctx, b); err != nil {
		return err
	}
	if ctx.BoolFlag("review") {
		delete(b, "_revision")
		core := ctx.Core()
		data, err := core.APIClient.WithTimeout(100*time.Second).Request("POST", core.APIPath(brands+ctx.Positional("id")+"/review"), nil, b)
		if err != nil {
			return err
		}
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	return put(ctx, b)
}

func prepareArtwork(ctx cliapp.RunContext, b doc) error {
	icon, err := flatPNG(ctx.Flag("icon"))
	if err != nil {
		return err
	}
	delete(b, "approvedDark")
	if path := ctx.Flag("dark"); path != "" {
		dark, err := flatPNG(path)
		if err != nil {
			return err
		}
		b["approvedDark"] = dark
	}
	model, _ := b["m"].(doc)
	// Keep the editable layer model. A direct flat replacement updates a
	// previously imported whole image so the UI opens the new artwork.
	if model == nil || (model["whole"] != nil && model["src"] == b["approvedIcon"]) {
		b["m"] = doc{"src": icon, "whole": 1}
	}
	return recordApproval(b, icon)
}

func recordApproval(b doc, icon string) error {
	current, ok := b["ver"].(float64)
	if !ok {
		return errors.New("missing brand version")
	}
	n := int(current) + 1
	hist, _ := b["hist"].([]any)
	b["hist"] = append(hist, doc{"v": n, "d": time.Now().UTC().Format(time.DateOnly), "w": "Approved from the command line"})
	b["ver"], b["st"], b["pub"], b["approvedIcon"] = n, "approved", b["m"], icon
	if apps, _ := b["apps"].([]any); len(apps) > 0 {
		b["st"] = "live"
		if b["inApp"] == nil {
			b["inApp"] = 0
		}
	}
	b["reviewNote"] = ""
	if places, ok := b["places"].([]any); ok {
		for _, place := range places {
			if p, ok := place.(doc); ok {
				p["k"] = "w"
			}
		}
	}
	return nil
}

func decide(choice string) handler {
	return func(ctx cliapp.RunContext) error {
		id := ctx.Positional("request")
		if !identifier.MatchString(id) {
			return errors.New("invalid request identifier")
		}
		return request(ctx, "POST", "/agent-requests/"+id+"/"+choice, doc{}, nil)
	}
}

func restore(ctx cliapp.RunContext) error {
	b, err := get(ctx, false)
	if err != nil {
		return err
	}
	snapshot, err := get(ctx, true)
	if err != nil {
		return err
	}
	for _, k := range []string{"name", "line", "cols", "voice", "type", "wd", "lock", "m", "house", "story", "nm"} {
		if v, ok := snapshot[k]; ok {
			b[k] = v
		} else {
			delete(b, k)
		}
	}
	restoreDirection(b, snapshot)
	delete(b, "k0")
	b["st"] = "draft"
	return put(ctx, b)
}

func restoreDirection(b, snapshot doc) {
	var chosen string
	prior, _ := snapshot["att"].([]any)
	for _, entry := range prior {
		if c, ok := entry.(doc); ok && c["s"] == "P" {
			chosen, _ = c["k"].(string)
		}
	}
	directions, _ := b["att"].([]any)
	for _, entry := range directions {
		c, ok := entry.(doc)
		if !ok {
			continue
		}
		if c["s"] == "P" {
			c["s"] = "S"
		}
		if chosen != "" && c["k"] == chosen {
			c["s"] = "P"
		}
	}
}

func export(ctx cliapp.RunContext) error {
	b, err := get(ctx, true)
	if err != nil {
		return err
	}
	icon, _ := b["approvedIcon"].(string)
	payload, ok := strings.CutPrefix(icon, pngPrefix)
	if !ok {
		return errors.New("version has no approved PNG")
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return err
	}
	return outputFile(ctx, func(f *os.File) (int64, error) { n, err := f.Write(raw); return int64(n), err })
}

func outputFile(ctx cliapp.RunContext, write func(*os.File) (int64, error)) error {
	path := ctx.Flag("out")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, err := write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		return err
	}
	return cliapp.PrintJSON(ctx.Stdout(), doc{"path": path, "bytes": n})
}

func catalog(ctx cliapp.RunContext) error {
	slug := ctx.Positional("scenario")
	if !identifier.MatchString(slug) {
		return errors.New("invalid scenario")
	}
	return request(ctx, "GET", "/catalog/"+slug, nil, nil)
}
