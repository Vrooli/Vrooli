package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// Files reads what apps and engines say about themselves. It only reads files
// that exist already; no app has to add anything to be in the library.
type Files struct {
	// Root holds the apps, engines and tools that came with Vrooli.
	Root string
	// Bundled copies supply their own catalogs for the requirements they declare.
	Bundled bool
	// Verified build projection. A legacy bundle without it can still
	// explain its own manifests, but cannot discover or run added apps.
	Contract *repocontract.Contract
	// Home holds the apps folder for added apps and for a person's own.
	Home string

	mu    sync.Mutex
	known map[string]cachedFile
}

type cachedFile struct {
	changed time.Time
	size    int64
	value   any
	err     error
}

// need is one app or engine another one asks for.
type need struct {
	id string
	// required: cannot work without it. Otherwise it only works better with it.
	required bool
}

type appRecord struct {
	id, name, line, description, version string
	kinds                                []string
	locked, hasScreen                    bool
	requiresSafeguards                   bool
	origin                               repocontract.AppOrigin
	// shadows is true for an added app that also came with Vrooli. That one is
	// used again when this one is removed.
	shadows              bool
	engines, apps, tools []need
	asks                 []KeyAsk
	platforms            []string
	icon                 string
	// logsPage is the page of this app that shows the logs of another one.
	logsPage string
	// file is where the app says all this.
	file string
}

type engineRecord struct {
	id, product, file string
	memoryLimit       uint64
	tools             []need
}

// toolRecord is a program that only runs when an app calls it. Any one of its
// commands shows that it is here.
type toolRecord struct {
	id, name, line string
	commands       []string
	platforms      []string
}

type unreadable struct{ id, reason string }

// shelfOfFiles is everything on this disk, read once.
type shelfOfFiles struct {
	apps    map[string]appRecord
	engines map[string]engineRecord
	tools   map[string]toolRecord
	// asks are the keys that engines, tools and accounts ask for, by their id.
	asks       map[string][]KeyAsk
	unreadable []unreadable
}

const (
	appFile    = ".vrooli/service.json"
	engineFile = "resource.json"
	toolFile   = "tool.json"
	lineLength = 64
	// longClause is how much of a sentence must be left when it is cut at a clause.
	longClause = 18

	driverEngine  = "managed-service"
	driverAccount = "cloud-api"

	ignoreNeed = "ignore"
)

// iconFiles are the places an app keeps its own picture, best first.
var iconFiles = []string{"ui/public/public/icon-192.png", "ui/public/public/apple-touch-icon.png", "ui/public/icon-192.png"}

// alsoUnreadable adds what somebody else could not read, once per app.
func (all *shelfOfFiles) alsoUnreadable(found map[string]string, classes map[string]appinstall.Verification) {
	for id := range found {
		if !slices.ContainsFunc(all.unreadable, func(known unreadable) bool { return known.id == id }) {
			reason := "The files of this app are damaged, so it cannot be checked."
			if text := classes[id].Reason(); text != "" {
				reason = text
			}
			all.unreadable = append(all.unreadable, unreadable{id, reason})
		}
	}
	slices.SortFunc(all.unreadable, func(a, b unreadable) int { return strings.Compare(a.id, b.id) })
}

func (f *Files) read() (shelfOfFiles, error) {
	all := shelfOfFiles{apps: map[string]appRecord{}, engines: map[string]engineRecord{}, tools: map[string]toolRecord{}, asks: map[string][]KeyAsk{}}
	ids, locate, err := f.appIDs()
	if err != nil {
		return all, err
	}
	pictures := map[string][]string{}
	for _, id := range ids {
		location, err := locate(id)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			all.unreadable = append(all.unreadable, unreadable{id, "This app's folder cannot be read."})
			continue
		}
		file := filepath.Join(location.Path, filepath.FromSlash(appFile))
		record, err := remember(f, file, parseApp)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			all.unreadable = append(all.unreadable, unreadable{id, "This app's own file cannot be read: " + reason(err) + "."})
			continue
		}
		record.id, record.origin, record.shadows, record.file = id, location.Origin, location.Shadowed != "", file
		if record.name == "" {
			record.name = id
		}
		for _, candidate := range iconFiles {
			path := filepath.Join(location.Path, filepath.FromSlash(candidate))
			if digest, err := remember(f, path, fingerprint); err == nil {
				record.icon = path
				pictures[digest] = append(pictures[digest], id)
				break
			}
		}
		all.apps[id] = record
	}
	// A picture that several apps share is a placeholder, not their icon.
	for _, owners := range pictures {
		if len(owners) < 2 {
			continue
		}
		for _, id := range owners {
			record := all.apps[id]
			record.icon = ""
			all.apps[id] = record
		}
	}
	return all, f.readEngines(&all)
}

// appIDs lists every app folder once, and says how to find the copy that runs.
func (f *Files) appIDs() ([]string, func(string) (repocontract.AppLocation, error), error) {
	if f.Root == "" {
		return nil, nil, installation.MissingCatalog("catalog")
	}
	folder := filepath.Join(f.Root, "scenarios")
	bundled := func(id string) (repocontract.AppLocation, error) {
		return repocontract.AppLocation{ID: id, Path: filepath.Join(folder, id), Origin: repocontract.AppBundled}, nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, nil, installation.MissingCatalog("catalog/scenarios")
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && repocontract.IsScenarioSlug(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	contract := f.Contract
	if !f.Bundled {
		contract, err = repocontract.LoadDefault(f.Root)
	}
	if contract == nil || err != nil {
		return ids, bundled, nil
	}
	own, err := contract.AppFolderNames(f.Home)
	if err != nil {
		return nil, nil, fmt.Errorf("your own apps folder cannot be read: %w", err)
	}
	if len(own) == 0 {
		return ids, bundled, nil
	}
	ids = append(ids, own...)
	slices.Sort(ids)
	return slices.Compact(ids), func(id string) (repocontract.AppLocation, error) { return contract.LocateApp(f.Root, f.Home, id) }, nil
}

func (f *Files) readEngines(all *shelfOfFiles) error {
	folder := filepath.Join(f.Root, "resources")
	entries, err := os.ReadDir(folder)
	var parts, tools, safeguards bool
	if f.Bundled {
		for _, app := range all.apps {
			parts = parts || slices.ContainsFunc(app.engines, required)
			tools = tools || slices.ContainsFunc(app.tools, required)
			safeguards = safeguards || app.requiresSafeguards
		}
	}
	if err != nil && (parts || !errors.Is(err, fs.ErrNotExist)) {
		return installation.MissingCatalog("catalog/resources")
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(folder, entry.Name(), engineFile)
		file, err := remember(f, path, parseEngine)
		if err == nil && f.Bundled {
			tools = tools || slices.ContainsFunc(file.tools, required)
			safeguards = safeguards || file.requiresSafeguards
		}
		if err == nil && len(file.asks) > 0 {
			all.asks[entry.Name()] = file.asks
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			all.unreadable = append(all.unreadable, unreadable{entry.Name(), "This shared part's own file cannot be read: " + reason(err) + "."})
		case file.driver == driverEngine:
			record := engineRecord{id: entry.Name(), product: file.product, file: path, memoryLimit: file.memoryLimit, tools: file.tools}
			if record.product == "" {
				record.product = record.id
			}
			all.engines[record.id] = record
		case file.driver != driverAccount && !file.agent:
			tool := file.tool
			tool.id = entry.Name()
			all.addTool(tool)
		}
	}
	// Losing a whole required directory invalidates the setup. Individual
	// missing or damaged files still affect only their own rows.
	for _, section := range []struct {
		name   string
		needed bool
	}{{"tools", tools}, {"safeguards", safeguards}} {
		if section.needed {
			if info, err := os.Stat(filepath.Join(f.Root, "internal", section.name)); err != nil || !info.IsDir() {
				return installation.MissingCatalog("catalog/internal/" + section.name)
			}
		}
	}
	return f.readTools(all)
}

func required(n need) bool { return n.required }

// readTools adds the tools of this computer. A tool that is also packed for apps
// is one program, and its packed file has the better name.
func (f *Files) readTools(all *shelfOfFiles) error {
	paths, err := filepath.Glob(filepath.Join(f.Root, "internal", "tools", "*", toolFile))
	if err != nil {
		return err
	}
	for _, path := range paths {
		tool, err := remember(f, path, parseTool)
		if err != nil {
			all.unreadable = append(all.unreadable, unreadable{filepath.Base(filepath.Dir(path)), "This tool's own file cannot be read: " + reason(err) + "."})
			continue
		}
		if _, packed := all.tools[tool.id]; !packed {
			all.addTool(tool)
		}
	}
	return nil
}

// addTool leaves out what cannot be on this computer, and what has no program.
func (all *shelfOfFiles) addTool(tool toolRecord) {
	system := map[string]string{"darwin": "macos"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	if len(tool.commands) == 0 || (len(tool.platforms) > 0 && !slices.Contains(tool.platforms, system)) {
		return
	}
	if tool.name == "" {
		tool.name = tool.id
	}
	all.tools[tool.id] = tool
}

// remember reads and parses a file once, and again when the file changed.
func remember[T any](f *Files, path string, parse func([]byte) (T, error)) (T, error) {
	var none T
	info, err := os.Stat(path)
	if err != nil {
		return none, err
	}
	f.mu.Lock()
	cached, ok := f.known[path]
	f.mu.Unlock()
	if !ok || cached.size != info.Size() || !cached.changed.Equal(info.ModTime()) {
		cached = cachedFile{changed: info.ModTime(), size: info.Size()}
		data, err := os.ReadFile(path)
		if err != nil {
			return none, err
		}
		cached.value, cached.err = parse(data)
		f.mu.Lock()
		if f.known == nil {
			f.known = map[string]cachedFile{}
		}
		f.known[path] = cached
		f.mu.Unlock()
	}
	if cached.err != nil {
		return none, cached.err
	}
	return cached.value.(T), nil
}

func fingerprint(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

type dependency struct {
	Required      bool   `json:"required"`
	Enabled       *bool  `json:"enabled"`
	StartupPolicy string `json:"startup_policy"`
}

// appInPage stands for the id of an app in a page that another app declares.
const appInPage = "{app}"

func parseApp(data []byte) (appRecord, error) {
	var file struct {
		Service struct {
			DisplayName    string   `json:"displayName"`
			Description    string   `json:"description"`
			Version        string   `json:"version"`
			Tags           []string `json:"tags"`
			SystemRequired bool     `json:"system_required"`
			Pages          struct {
				AppLogs string `json:"app_logs"`
			} `json:"pages"`
			Platforms map[string]map[string]json.RawMessage `json:"platform_capabilities"`
		} `json:"service"`
		Components   map[string]json.RawMessage `json:"components"`
		Dependencies struct {
			Resources map[string]dependency `json:"resources"`
			Scenarios map[string]dependency `json:"scenarios"`
		} `json:"dependencies"`
		HostSafeguards []hostTool     `json:"hostSafeguards"`
		HostTools      []hostTool     `json:"hostTools"`
		Credentials    keyDeclaration `json:"credentials"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return appRecord{}, err
	}
	service := file.Service
	_, hasScreen := file.Components["ui"]
	record := appRecord{
		name: strings.TrimSpace(service.DisplayName), description: strings.TrimSpace(service.Description), version: service.Version,
		line: firstLine(service.Description), locked: service.SystemRequired, hasScreen: hasScreen,
		engines: needs(file.Dependencies.Resources), apps: needs(file.Dependencies.Scenarios), tools: toolNeeds(file.HostTools), platforms: platforms(service.Platforms),
		asks: file.Credentials.asks(), requiresSafeguards: slices.ContainsFunc(file.HostSafeguards, func(item hostTool) bool { return item.Required }),
	}
	// A common description starts with the product name and a dash. Use
	// the next phrase as the subtitle instead of repeating the heading.
	if record.name != "" && strings.EqualFold(record.name, record.line) {
		record.line = ""
		for _, separator := range []string{" — ", " - ", ": "} {
			if rest, ok := strings.CutPrefix(record.description, record.name+separator); ok {
				record.line = firstLine(rest)
				break
			}
		}
	}
	if page := service.Pages.AppLogs; strings.HasPrefix(page, "/") && strings.Contains(page, appInPage) {
		record.logsPage = page
	}
	record.kinds = kinds.classify(record.name, service.Tags, service.Description)
	return record, nil
}

func needs(declared map[string]dependency) []need {
	list := make([]need, 0, len(declared))
	for id, spec := range declared {
		if (spec.Enabled != nil && !*spec.Enabled) || spec.StartupPolicy == ignoreNeed {
			continue
		}
		list = append(list, need{id: id, required: spec.Required})
	}
	slices.SortFunc(list, func(a, b need) int { return strings.Compare(a.id, b.id) })
	return list
}

type hostTool struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

func toolNeeds(declared []hostTool) []need {
	list := make([]need, 0, len(declared))
	for _, tool := range declared {
		list = append(list, need{id: tool.Name, required: tool.Required})
	}
	return list
}

// platforms lists the systems on which every part of the app was at least built
// and tested. What is only planned is not a claim.
func platforms(declared map[string]map[string]json.RawMessage) []string {
	works := map[string]bool{}
	for _, systems := range declared {
		for system, claim := range systems {
			var said struct {
				Status string `json:"status"`
			}
			// Some files put notes next to the systems. A note is not a claim.
			if json.Unmarshal(claim, &said) != nil || said.Status == "" {
				continue
			}
			good := said.Status == "supported" || said.Status == "build-verified"
			if before, seen := works[system]; seen {
				good = good && before
			}
			works[system] = good
		}
	}
	list := make([]string, 0, len(works))
	for system, good := range works {
		if good {
			list = append(list, system)
		}
	}
	slices.Sort(list)
	return list
}

type engineManifest struct {
	requiresSafeguards bool
	driver, product    string
	agent              bool
	memoryLimit        uint64
	tools              []need
	asks               []KeyAsk
	// tool is how it looks when it is a program and not an engine.
	tool toolRecord
}

func parseEngine(data []byte) (engineManifest, error) {
	var file struct {
		Driver         string          `json:"driver"`
		DisplayName    string          `json:"display_name"`
		Description    string          `json:"description"`
		Binary         string          `json:"binary"`
		Platforms      json.RawMessage `json:"platforms"`
		Harness        json.RawMessage `json:"harness"`
		HostSafeguards []hostTool      `json:"hostSafeguards"`
		HostTools      []hostTool      `json:"hostTools"`
		Credentials    keyDeclaration  `json:"credentials"`
		Requirements   struct {
			RAMMB float64 `json:"ram_mb"`
		} `json:"requirements"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return engineManifest{}, err
	}
	product := strings.TrimSpace(file.DisplayName)
	engine := engineManifest{driver: file.Driver, product: product, agent: len(file.Harness) > 0, memoryLimit: uint64(max(0, file.Requirements.RAMMB)) << 20, tools: toolNeeds(file.HostTools), asks: file.Credentials.asks()}
	engine.requiresSafeguards = slices.ContainsFunc(file.HostSafeguards, func(item hostTool) bool { return item.Required })
	engine.tool = toolRecord{name: product, line: firstLine(file.Description)}
	if file.Binary != "" {
		engine.tool.commands = []string{file.Binary}
	}
	var systems map[string]string
	// A file that says it in another way says nothing we can use.
	if json.Unmarshal(file.Platforms, &systems) == nil {
		for system, status := range systems {
			if status != "unsupported" {
				engine.tool.platforms = append(engine.tool.platforms, system)
			}
		}
	}
	return engine, nil
}

func parseTool(data []byte) (toolRecord, error) {
	var file struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Commands    []string `json:"commands"`
		Platforms   []string `json:"platforms"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return toolRecord{}, err
	}
	if file.Name == "" {
		return toolRecord{}, errors.New("it has no name")
	}
	return toolRecord{id: file.Name, line: firstLine(file.Description), commands: file.Commands, platforms: file.Platforms}, nil
}

var (
	sentenceEnd = regexp.MustCompile(`[a-z0-9)][.;:](\s|$)| — | - `)
	clauseEnd   = regexp.MustCompile(`, | with | for | that | across | so `)
)

// firstLine is one short sentence out of a description, cut at a clause or a
// word when it is long.
func firstLine(text string) string {
	line := strings.TrimSpace(text)
	if at := sentenceEnd.FindStringIndex(line); at != nil {
		end := at[0]
		if line[end] != ' ' {
			end++ // keep the letter before the full stop
		}
		line = line[:end]
	}
	if len([]rune(line)) > lineLength {
		if at := clauseEnd.FindStringIndex(line); at != nil && at[0] > longClause {
			line = line[:at[0]]
		}
	}
	if letters := []rune(line); len(letters) > lineLength {
		line = string(letters[:lineLength])
		if at := strings.LastIndex(line, " "); at > 0 {
			line = line[:at]
		}
		line = strings.TrimRight(line, ",.;:") + "…"
	}
	if line == "" {
		return ""
	}
	letters := []rune(line)
	return strings.ToUpper(string(letters[0])) + string(letters[1:])
}

// reason says what is wrong with a file without repeating what is in it.
func reason(err error) string {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		return fmt.Sprintf("it is damaged at character %d", syntax.Offset)
	case errors.As(err, &kind):
		return fmt.Sprintf("%q is not what it should be", kind.Field)
	case errors.Is(err, fs.ErrPermission):
		return "Vrooli may not open it"
	default:
		return "it could not be opened"
	}
}
