package contractscan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var notificationEventType = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_.-]+\.notification\.v1$`)
var notificationCategoryKey = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*$`)

const unresolvedNotificationCategory = "\x00notification-category-unresolved"

type notificationManifest struct {
	AppDelivery bool `json:"appDelivery"`
	Categories  []struct {
		Key string `json:"key"`
	} `json:"categories"`
}

type notificationSource struct {
	manifestPath   string
	emitterFiles   map[string]struct{}
	eventTypes     map[string]struct{}
	categories     map[string]struct{}
	emitters       map[string]struct{}
	actual         map[string]struct{}
	categoryConsts map[string]string
	ruleNames      map[string]struct{}
}

type publishedNotificationEvent struct {
	source         string
	typeID         string
	typeUnresolved bool
}

// NotificationManifestFindings checks every notification manifest against
// production Go APIs that publish *.notification.v1 events. Category keys are
// read from source declarations and payload construction; appDelivery remains
// an independent opt-in and is never inferred from producer presence.
func NotificationManifestFindings(root string) ([]Finding, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	sources := map[string]*notificationSource{}
	var findings []Finding
	for slug, manifestPath := range notificationManifestPaths(root) {
		manifest, readErr := readNotificationManifest(manifestPath)
		if readErr != nil {
			return nil, fmt.Errorf("read notification manifest %s: %w", manifestPath, readErr)
		}
		source := &notificationSource{
			manifestPath:   manifestPath,
			emitterFiles:   map[string]struct{}{},
			eventTypes:     map[string]struct{}{},
			categories:     map[string]struct{}{},
			emitters:       map[string]struct{}{},
			actual:         map[string]struct{}{},
			categoryConsts: map[string]string{},
			ruleNames:      map[string]struct{}{},
		}
		for _, category := range manifest.Categories {
			key := strings.TrimSpace(category.Key)
			if key == "" || !notificationCategoryKey.MatchString(key) {
				findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_CATEGORY_INVALID", Message: fmt.Sprintf("notification category key %q is empty or invalid", category.Key), Location: manifestPath, Remediation: "Use a non-empty lowercase category key containing letters, digits, dots, underscores, or hyphens."})
				continue
			}
			if _, duplicate := source.categories[key]; duplicate {
				findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_CATEGORY_DUPLICATE", Message: fmt.Sprintf("notification category key %q is declared more than once", key), Location: manifestPath, Remediation: "Keep exactly one manifest entry for each producer category."})
			}
			source.categories[key] = struct{}{}
		}
		sources[slug] = source
	}

	files, err := productionNotificationGoFiles(root)
	if err != nil {
		return nil, err
	}
	allConstants := notificationConstantsByDirectory(files)
	qualifiedConstants := notificationQualifiedConstantsByScenario(files)
	allFunctions := notificationFunctionsByDirectory(files)
	eventbusAliases := notificationEventbusAliasesByDirectory(files)
	categoryFlows := map[string]notificationCategoryFlow{}
	for _, file := range files {
		if !bytes.Contains(file.body, []byte("PublishDomainEvent")) {
			continue
		}
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if parseErr != nil {
			return nil, fmt.Errorf("parse notification emitter candidate %s: %w", file.rel, parseErr)
		}
		if !publishesDomainEvent(parsed) {
			continue
		}
		owner := strings.TrimPrefix(file.rel, "scenarios/")
		owner = strings.SplitN(owner, "/", 2)[0]
		directory := filepath.ToSlash(filepath.Dir(file.rel))
		for _, event := range collectPublishedNotificationEvents(parsed, allConstants[directory], qualifiedConstants[owner], allFunctions[directory], eventbusAliases[directory]) {
			if event.typeUnresolved {
				if event.source == "" {
					findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_SOURCE_UNRESOLVED", Message: "published notification has no statically resolved source", Location: file.rel, Remediation: "Use a source literal or a statically resolvable source constant on the published DomainEvent."})
					continue
				}
				if event.source != owner {
					findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_SOURCE_MISMATCH", Message: fmt.Sprintf("published notification declares source %q in scenario %q", event.source, owner), Location: file.rel, Remediation: "Set DomainEvent.Source to the owning scenario slug."})
					continue
				}
				emitter := sources[event.source]
				if emitter == nil {
					emitter = &notificationSource{emitterFiles: map[string]struct{}{}, eventTypes: map[string]struct{}{}, categories: map[string]struct{}{}, emitters: map[string]struct{}{}, actual: map[string]struct{}{}, categoryConsts: map[string]string{}, ruleNames: map[string]struct{}{}}
					sources[event.source] = emitter
				}
				emitter.emitters[file.rel] = struct{}{}
				emitter.emitterFiles[file.rel] = struct{}{}
				findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_TYPE_UNRESOLVED", Message: "published DomainEvent type uses a selector or notification-named value that Quality Health cannot resolve", Location: file.rel, Remediation: "Make the notification EventType statically resolvable in the scenario API or extend package/import-aware constant resolution."})
				continue
			}
			if !notificationEventType.MatchString(event.typeID) {
				continue
			}
			if event.source == "" {
				findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_SOURCE_UNRESOLVED", Message: fmt.Sprintf("published notification %q has no statically resolved source", event.typeID), Location: file.rel, Remediation: "Use a source literal or a statically resolvable source constant on the published DomainEvent."})
				continue
			}
			prefix := strings.ReplaceAll(strings.SplitN(event.typeID, ".", 2)[0], "_", "-")
			if event.source != owner || prefix != event.source {
				findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_SOURCE_MISMATCH", Message: fmt.Sprintf("published notification %q declares source %q in scenario %q", event.typeID, event.source, owner), Location: file.rel, Remediation: "Set DomainEvent.Source to the owning scenario slug and keep it aligned with the notification event type prefix."})
				continue
			}
			emitter := sources[event.source]
			if emitter == nil {
				emitter = &notificationSource{emitterFiles: map[string]struct{}{}, eventTypes: map[string]struct{}{}, categories: map[string]struct{}{}, emitters: map[string]struct{}{}, actual: map[string]struct{}{}, categoryConsts: map[string]string{}, ruleNames: map[string]struct{}{}}
				sources[event.source] = emitter
			}
			emitter.emitters[file.rel] = struct{}{}
			emitter.emitterFiles[file.rel] = struct{}{}
			emitter.eventTypes[event.typeID] = struct{}{}
		}
	}
	for slug, source := range sources {
		prefix := "scenarios/" + slug + "/api/"
		for directory, constants := range allConstants {
			if !strings.HasPrefix(directory, prefix) {
				continue
			}
			for name, value := range constants {
				if _, exists := source.categoryConsts[name]; !exists {
					source.categoryConsts[name] = value
				}
			}
		}
	}
	for _, file := range files {
		slug := strings.TrimPrefix(file.rel, "scenarios/")
		slug = strings.SplitN(slug, "/", 2)[0]
		source := sources[slug]
		if source == nil {
			continue
		}
		if !bytes.Contains(file.body, []byte("category")) && !bytes.Contains(file.body, []byte("Category")) && !bytes.Contains(file.body, []byte("recoveryNotification")) && !bytes.Contains(file.body, []byte("alertNotificationCategory")) && !strings.HasSuffix(file.rel, "/alert_rules.go") && !(slug == "system-monitor" && bytes.Contains(file.body, []byte("Rule"))) {
			continue
		}
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if parseErr != nil {
			return nil, fmt.Errorf("parse notification source %s: %w", file.rel, parseErr)
		}
		collectNotificationConstants(parsed, source.categoryConsts)
		_, notificationEmitterFile := source.emitterFiles[file.rel]
		packageDirectory := filepath.ToSlash(filepath.Dir(file.rel))
		flowKey := slug + "\x00" + packageDirectory
		categoryFlow, flowExists := categoryFlows[flowKey]
		if !flowExists {
			categoryFlow = buildNotificationCategoryFlow(allFunctions[packageDirectory], source.categoryConsts)
			categoryFlows[flowKey] = categoryFlow
		}
		fileCategories := map[string]struct{}{}
		collectNotificationCategoryValues(parsed, fileCategories, source.categoryConsts, source.eventTypes, notificationEmitterFile, eventbusAliases[packageDirectory], categoryFlow)
		for category := range fileCategories {
			source.actual[category] = struct{}{}
		}
		if notificationEmitterFile {
			collectNotificationPayloadCategoryConstants(parsed, source.actual, source.categoryConsts, eventbusAliases[filepath.ToSlash(filepath.Dir(file.rel))])
		}
		collectSystemMonitorAlertCategories(parsed, source.actual, source.ruleNames)
	}
	unsupported, unsupportedErr := unsupportedNotificationProducerFindings(root)
	if unsupportedErr != nil {
		return nil, unsupportedErr
	}
	findings = append(findings, unsupported...)
	for _, source := range sources {
		for name := range source.ruleNames {
			if value := source.categoryConsts[name]; value != "" {
				source.actual["alert."+value] = struct{}{}
			}
		}
	}

	// Notification Hub builds this source-owned category for Agent Manager's
	// native-consent events, whose payload is internal to the Hub.
	if hubSource, readErr := os.ReadFile(filepath.Join(root, "scenarios", "notification-hub", "api", "internal", "hub", "native_consents.go")); readErr == nil {
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), "native_consents.go", hubSource, 0)
		if parseErr != nil {
			return nil, parseErr
		}
		constants := map[string]string{}
		collectNotificationConstants(parsed, constants)
		owner, category := constants["nativeConsentSource"], constants["nativeConsentCategory"]
		if owner != "" && category != "" {
			if source := sources[owner]; source != nil {
				source.actual[category] = struct{}{}
			}
		}
	}

	for slug, source := range sources {
		manifest := source.manifestPath
		if manifest == "" {
			findings = append(findings, Finding{
				Code:        "INTEROP_NOTIFICATION_MANIFEST_MISSING",
				Message:     "production notification emitter has no notification category manifest: " + slug,
				Location:    firstSortedKey(source.emitters),
				Remediation: "Declare the emitted categories in scenarios/" + slug + "/.vrooli/notifications.json; set appDelivery separately only when the scenario intentionally supports browser push.",
			})
			continue
		}
		if len(source.emitters) == 0 {
			findings = append(findings, Finding{
				Code:        "INTEROP_NOTIFICATION_EMITTER_MISSING",
				Message:     "notification manifest has no discovered production event emitter: " + slug,
				Location:    manifest,
				Remediation: "Remove the stale notification manifest or add the source's production notification emitter; keep appDelivery opt-in intentional.",
			})
		}
		delete(source.actual, "all") // Agent Manager metrics dimension, not an emitted category.
		for key := range source.actual {
			if key == unresolvedNotificationCategory {
				findings = append(findings, Finding{
					Code: "INTEROP_NOTIFICATION_CATEGORY_UNRESOLVED", Message: "published notification payload has a category value that is not statically resolvable",
					Location: firstSortedKey(source.emitterFiles), Remediation: "Use a statically resolvable category constant or extend the canonical producer data-flow analysis before declaring category parity complete.",
				})
				continue
			}
			if _, ok := source.categories[key]; !ok {
				findings = append(findings, Finding{
					Code:        "INTEROP_NOTIFICATION_CATEGORY_UNDECLARED",
					Message:     fmt.Sprintf("producer category %q is absent from its notification manifest", key),
					Location:    manifest,
					Remediation: "Add this producer category to the source scenario's .vrooli/notifications.json or remove the obsolete emitter.",
				})
			}
		}
		for key := range source.categories {
			if _, ok := source.actual[key]; !ok {
				findings = append(findings, Finding{
					Code:        "INTEROP_NOTIFICATION_CATEGORY_UNUSED",
					Message:     fmt.Sprintf("manifest category %q has no production notification declaration", key),
					Location:    manifest,
					Remediation: "Remove this stale manifest category or add the corresponding production notification.",
				})
			}
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Code != findings[j].Code {
			return findings[i].Code < findings[j].Code
		}
		if findings[i].Location != findings[j].Location {
			return findings[i].Location < findings[j].Location
		}
		return findings[i].Message < findings[j].Message
	})
	return findings, nil
}

// collectNotificationPayloadCategoryConstants handles notification builders
// that assign a typed category constant to a payload map before returning the
// DomainEvent. The value is counted only when the constant is referenced by a
// lowercase payload category field in the same production emitter file.
func collectNotificationPayloadCategoryConstants(file *ast.File, out map[string]struct{}, constants map[string]string, eventbusAliases map[string]struct{}) {
	used := map[string]struct{}{}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		hasDomainEvent := false
		ast.Inspect(function.Body, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok || !isDomainEventType(literal.Type, eventbusAliases) {
				return true
			}
			hasDomainEvent = true
			return true
		})
		if !hasDomainEvent {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			category, ok := node.(*ast.KeyValueExpr)
			if !ok || notificationMapKey(category.Key) != "category" {
				return true
			}
			if identifier, ok := category.Value.(*ast.Ident); ok && constants[identifier.Name] != "" {
				used[identifier.Name] = struct{}{}
			}
			return true
		})
	}
	for name := range used {
		out[constants[name]] = struct{}{}
	}
}

func notificationQualifiedConstantsByScenario(files []notificationGoFile) map[string]map[string]string {
	qualified := map[string]map[string]string{}
	conflicts := map[string]map[string]struct{}{}
	for _, file := range files {
		scenario := strings.TrimPrefix(file.rel, "scenarios/")
		scenario = strings.SplitN(scenario, "/", 2)[0]
		directory := filepath.ToSlash(filepath.Dir(file.rel))
		packageName := filepath.Base(directory)
		parsed, err := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if err != nil {
			continue
		}
		values := map[string]string{}
		collectNotificationConstants(parsed, values)
		if qualified[scenario] == nil {
			qualified[scenario] = map[string]string{}
			conflicts[scenario] = map[string]struct{}{}
		}
		for name, value := range values {
			key := packageName + "." + name
			if previous, exists := qualified[scenario][key]; exists && previous != value {
				conflicts[scenario][key] = struct{}{}
				delete(qualified[scenario], key)
				continue
			}
			if _, ambiguous := conflicts[scenario][key]; !ambiguous {
				qualified[scenario][key] = value
			}
		}
	}
	return qualified
}

func notificationFunctionsByDirectory(files []notificationGoFile) map[string]map[string][]*ast.FuncDecl {
	functions := map[string]map[string][]*ast.FuncDecl{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if err != nil {
			continue
		}
		directory := filepath.ToSlash(filepath.Dir(file.rel))
		if functions[directory] == nil {
			functions[directory] = map[string][]*ast.FuncDecl{}
		}
		for _, declaration := range parsed.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && function.Body != nil {
				functions[directory][function.Name.Name] = append(functions[directory][function.Name.Name], function)
			}
		}
	}
	return functions
}

func notificationEventbusAliasesByDirectory(files []notificationGoFile) map[string]map[string]struct{} {
	aliases := map[string]map[string]struct{}{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if err != nil {
			continue
		}
		directory := filepath.ToSlash(filepath.Dir(file.rel))
		if aliases[directory] == nil {
			aliases[directory] = map[string]struct{}{}
		}
		for _, imported := range parsed.Imports {
			path, err := strconv.Unquote(imported.Path.Value)
			if err != nil || path != "github.com/vrooli/api-core/eventbus" {
				continue
			}
			name := filepath.Base(path)
			if imported.Name != nil {
				name = imported.Name.Name
			}
			aliases[directory][name] = struct{}{}
		}
	}
	return aliases
}

func notificationConstantsByDirectory(files []notificationGoFile) map[string]map[string]string {
	constants := map[string]map[string]string{}
	for _, file := range files {
		directory := filepath.ToSlash(filepath.Dir(file.rel))
		parsed, err := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if err != nil {
			continue
		}
		if constants[directory] == nil {
			constants[directory] = map[string]string{}
		}
		collectNotificationConstants(parsed, constants[directory])
	}
	return constants
}

func unsupportedNotificationProducerFindings(root string) ([]Finding, error) {
	var findings []Finding
	codeExtensions := map[string]struct{}{".py": {}, ".js": {}, ".jsx": {}, ".mjs": {}, ".cjs": {}, ".ts": {}, ".tsx": {}, ".rs": {}, ".rb": {}, ".php": {}, ".sh": {}, ".bash": {}}
	base := filepath.Join(root, "scenarios")
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if notificationScanExcludedDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		extension := strings.ToLower(filepath.Ext(path))
		if _, supportedCode := codeExtensions[extension]; !supportedCode || strings.HasSuffix(path, "_test"+extension) {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(body)
		if strings.Contains(text, ".notification.v1") && (strings.Contains(text, "PublishDomainEvent") || strings.Contains(text, "publish_domain_event") || strings.Contains(text, "publishDomainEvent")) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			findings = append(findings, Finding{Code: "INTEROP_NOTIFICATION_PRODUCER_UNSUPPORTED_LANGUAGE", Message: "notification publisher in this source language is not covered by the producer/category parity checker", Location: filepath.ToSlash(rel), Remediation: "Add source-language producer and category extraction to Quality Health contractscan before relying on manifest parity for this emitter."})
		}
		return nil
	})
	return findings, err
}

type notificationGoFile struct {
	rel, path string
	body      []byte
}

func notificationManifestPaths(root string) map[string]string {
	out := map[string]string{}
	paths, _ := filepath.Glob(filepath.Join(root, "scenarios", "*", ".vrooli", "notifications.json"))
	for _, path := range paths {
		out[filepath.Base(filepath.Dir(filepath.Dir(path)))] = path
	}
	return out
}

func readNotificationManifest(path string) (notificationManifest, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return notificationManifest{}, err
	}
	var manifest notificationManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return notificationManifest{}, err
	}
	return manifest, nil
}

func productionNotificationGoFiles(root string) ([]notificationGoFile, error) {
	var paths []string
	base := filepath.Join(root, "scenarios")
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, scenario := range entries {
		if !scenario.IsDir() {
			continue
		}
		apiRoot := filepath.Join(base, scenario.Name(), "api")
		if _, statErr := os.Stat(apiRoot); os.IsNotExist(statErr) {
			continue
		}
		walkErr := filepath.WalkDir(apiRoot, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if notificationScanExcludedDir(entry.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			paths = append(paths, path)
			return nil
		})
		if walkErr != nil {
			return nil, walkErr
		}
	}
	var out []notificationGoFile
	var outMu sync.Mutex
	var workerErr error
	var errMu sync.Mutex
	jobs := make(chan string)
	var workers sync.WaitGroup
	for range 8 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for path := range jobs {
				body, readErr := os.ReadFile(path)
				if readErr != nil {
					errMu.Lock()
					if workerErr == nil {
						workerErr = readErr
					}
					errMu.Unlock()
					continue
				}
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					errMu.Lock()
					if workerErr == nil {
						workerErr = relErr
					}
					errMu.Unlock()
					continue
				}
				outMu.Lock()
				out = append(out, notificationGoFile{filepath.ToSlash(rel), path, body})
				outMu.Unlock()
			}
		}()
	}
	for _, path := range paths {
		jobs <- path
	}
	close(jobs)
	workers.Wait()
	if workerErr != nil {
		return nil, workerErr
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

func notificationScanExcludedDir(name string) bool {
	switch name {
	case ".git", "node_modules", ".venv", "vendor", "dist", "build", ".cache", ".gocache", ".nyc_output", "generated", "gen":
		return true
	default:
		return false
	}
}

func collectNotificationConstants(file *ast.File, out map[string]string) {
	for _, declaration := range file.Decls {
		gen, ok := declaration.(*ast.GenDecl)
		if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
			continue
		}
		for _, spec := range gen.Specs {
			values, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range values.Names {
				if i >= len(values.Values) {
					continue
				}
				literal, ok := values.Values[i].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					continue
				}
				value, err := strconv.Unquote(literal.Value)
				if err == nil {
					out[name.Name] = value
				}
			}
		}
	}
}

// collectPublishedNotificationEvents only accepts notification types from
// EventType fields on DomainEvent values (or from the typed argument to the
// local event(...) constructor). A matching string elsewhere in a file is not
// evidence that the type is published.
func collectPublishedNotificationEvents(file *ast.File, packageConstants, qualifiedConstants map[string]string, packageFunctions map[string][]*ast.FuncDecl, eventbusAliases map[string]struct{}) []publishedNotificationEvent {
	constants := make(map[string]string, len(packageConstants)+len(qualifiedConstants))
	for name, value := range packageConstants {
		constants[name] = value
	}
	for name, value := range qualifiedConstants {
		constants[name] = value
	}
	collectNotificationConstants(file, constants)
	resolve := func(expr ast.Expr) string {
		switch value := expr.(type) {
		case *ast.BasicLit:
			if value.Kind == token.STRING {
				text, _ := strconv.Unquote(value.Value)
				return text
			}
		case *ast.Ident:
			return constants[value.Name]
		case *ast.SelectorExpr:
			if packageName, ok := value.X.(*ast.Ident); ok {
				return constants[packageName.Name+"."+value.Sel.Name]
			}
		}
		return ""
	}
	functions := map[string][]*ast.FuncDecl{}
	for name, declarations := range packageFunctions {
		functions[name] = append(functions[name], declarations...)
	}
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Body != nil {
			functions[function.Name.Name] = append(functions[function.Name.Name], function)
		}
	}
	// Only the file being analyzed may own a direct publication call. The
	// package-wide function index above is for following local constructors and
	// helpers; traversing its publisher methods here attributes every package
	// notification to each sibling file and makes ordinary decision/result
	// events look like notification emitters.
	var fileFunctions []*ast.FuncDecl
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Body != nil {
			fileFunctions = append(fileFunctions, function)
		}
	}
	var events []publishedNotificationEvent
	publisherParams := map[string]int{}
	for _, function := range fileFunctions {
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "PublishDomainEvent" && len(call.Args) >= 2 {
				if parameter := notificationParameterIndex(function, call.Args[1]); parameter >= 0 {
					publisherParams[function.Name.Name] = parameter
				}
				collectNotificationEventExpression(call.Args[1], function, call.Pos(), functions, resolve, eventbusAliases, &events, map[string]struct{}{})
			}
			return true
		})
	}
	// Preserve event transport helpers that publish a DomainEvent parameter,
	// including method values assigned to a short scenario-local function field.
	aliases := map[string]int{}
	for _, function := range fileFunctions {
		ast.Inspect(function.Body, func(node ast.Node) bool {
			assignment, ok := node.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for index, target := range assignment.Lhs {
				if index >= len(assignment.Rhs) {
					continue
				}
				lhs, lhsOK := target.(*ast.SelectorExpr)
				rhs, rhsOK := assignment.Rhs[index].(*ast.SelectorExpr)
				if !lhsOK || !rhsOK {
					continue
				}
				if parameter, isPublisher := publisherParams[rhs.Sel.Name]; isPublisher {
					aliases[lhs.Sel.Name] = parameter
				}
			}
			return true
		})
	}
	for _, function := range fileFunctions {
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := notificationCallName(call.Fun)
			parameter, isPublisher := publisherParams[name]
			if !isPublisher {
				parameter, isPublisher = aliases[name]
			}
			if isPublisher && parameter < len(call.Args) {
				collectNotificationEventExpression(call.Args[parameter], function, call.Pos(), functions, resolve, eventbusAliases, &events, map[string]struct{}{})
			}
			return true
		})
	}
	unique := make(map[string]publishedNotificationEvent, len(events))
	for _, event := range events {
		unique[event.source+"\x00"+event.typeID] = event
	}
	events = events[:0]
	for _, event := range unique {
		events = append(events, event)
	}
	return events
}

func notificationParameterIndex(function *ast.FuncDecl, expression ast.Expr) int {
	name, ok := expression.(*ast.Ident)
	if !ok || function.Type.Params == nil {
		return -1
	}
	index := 0
	for _, field := range function.Type.Params.List {
		for _, parameter := range field.Names {
			if parameter.Name == name.Name {
				return index
			}
			index++
		}
		if len(field.Names) == 0 {
			index++
		}
	}
	return -1
}

func collectNotificationEventExpression(expression ast.Expr, function *ast.FuncDecl, at token.Pos, functions map[string][]*ast.FuncDecl, resolve func(ast.Expr) string, eventbusAliases map[string]struct{}, out *[]publishedNotificationEvent, seen map[string]struct{}) {
	if expression == nil {
		return
	}
	if literal, ok := expression.(*ast.CompositeLit); ok && isDomainEventType(literal.Type, eventbusAliases) {
		collectNotificationEventValues(literal, resolve, eventbusAliases, out)
		return
	}
	if identifier, ok := expression.(*ast.Ident); ok && function != nil {
		key := function.Name.Name + ":" + identifier.Name
		if _, visited := seen[key]; visited {
			return
		}
		seen[key] = struct{}{}
		var latest *ast.AssignStmt
		var priorAssignments []*ast.AssignStmt
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if _, nested := node.(*ast.FuncLit); nested {
				return false
			}
			assignment, ok := node.(*ast.AssignStmt)
			if !ok || (at.IsValid() && assignment.Pos() >= at) {
				return true
			}
			for index, target := range assignment.Lhs {
				name, ok := target.(*ast.Ident)
				if ok && name.Name == identifier.Name && index < len(assignment.Rhs) {
					priorAssignments = append(priorAssignments, assignment)
					if latest == nil || assignment.Pos() > latest.Pos() {
						latest = assignment
					}
				}
			}
			return true
		})
		if latest != nil {
			if notificationIdentifierHasConditionalAssignment(function.Body, identifier.Name, at) && notificationIdentifierHasNotificationAssignment(function.Body, identifier.Name, at, resolve, eventbusAliases) {
				source := ""
				for _, assignment := range priorAssignments {
					for index, target := range assignment.Lhs {
						name, ok := target.(*ast.Ident)
						if ok && name.Name == identifier.Name && index < len(assignment.Rhs) {
							if candidate := notificationSourceFromExpression(assignment.Rhs[index], resolve, eventbusAliases); candidate != "" {
								source = candidate
							}
						}
					}
				}
				*out = append(*out, publishedNotificationEvent{source: source, typeUnresolved: true})
				return
			}
			for index, target := range latest.Lhs {
				name, ok := target.(*ast.Ident)
				if ok && name.Name == identifier.Name && index < len(latest.Rhs) {
					collectNotificationEventExpression(latest.Rhs[index], function, latest.Pos(), functions, resolve, eventbusAliases, out, seen)
				}
			}
		}
		return
	}
	call, ok := expression.(*ast.CallExpr)
	if !ok {
		return
	}
	name := notificationCallName(call.Fun)
	if name == "event" && len(call.Args) >= 2 {
		eventType := resolve(call.Args[0])
		if notificationEventType.MatchString(eventType) {
			if source := domainEventSource(functions["event"], resolve, eventbusAliases); source != "" {
				*out = append(*out, publishedNotificationEvent{source: source, typeID: eventType})
			}
		} else if eventType == "" && call.Args[0] != nil && notificationEventExpression(call.Args[0]) {
			if source := domainEventSource(functions["event"], resolve, eventbusAliases); source != "" {
				*out = append(*out, publishedNotificationEvent{source: source, typeUnresolved: true})
			}
		}
		return
	}
	for _, builder := range functions[name] {
		ast.Inspect(builder.Body, func(node ast.Node) bool {
			statement, ok := node.(*ast.ReturnStmt)
			if !ok {
				return true
			}
			for _, result := range statement.Results {
				collectNotificationEventExpression(result, builder, statement.Pos(), functions, resolve, eventbusAliases, out, seen)
			}
			return true
		})
	}
}

func notificationIdentifierHasNotificationAssignment(body *ast.BlockStmt, identifier string, at token.Pos, resolve func(ast.Expr) string, eventbusAliases map[string]struct{}) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || (at.IsValid() && assignment.Pos() >= at) {
			return true
		}
		for index, target := range assignment.Lhs {
			name, ok := target.(*ast.Ident)
			if !ok || name.Name != identifier || index >= len(assignment.Rhs) {
				continue
			}
			rhs := assignment.Rhs[index]
			if call, ok := rhs.(*ast.CallExpr); ok && len(call.Args) > 0 && notificationEventExpression(call.Args[0]) {
				found = true
				return false
			}
			ast.Inspect(rhs, func(candidate ast.Node) bool {
				literal, ok := candidate.(*ast.CompositeLit)
				if !ok || !isDomainEventType(literal.Type, eventbusAliases) {
					return true
				}
				var eventType ast.Expr
				for _, element := range literal.Elts {
					field, ok := element.(*ast.KeyValueExpr)
					if ok && notificationMapKey(field.Key) == "EventType" {
						eventType = field.Value
					}
				}
				found = (eventType != nil && notificationEventType.MatchString(resolve(eventType))) || domainEventHasCategoryPayload(literal)
				return !found
			})
		}
		return true
	})
	return found
}

func notificationEventExpression(expression ast.Expr) bool {
	likely := false
	ast.Inspect(expression, func(node ast.Node) bool {
		var name string
		switch value := node.(type) {
		case *ast.Ident:
			name = value.Name
		case *ast.SelectorExpr:
			name = value.Sel.Name
		case *ast.BasicLit:
			if value.Kind == token.STRING {
				name, _ = strconv.Unquote(value.Value)
			}
		}
		if strings.Contains(strings.ToLower(name), "notification") {
			likely = true
			return false
		}
		return true
	})
	return likely
}

func domainEventHasCategoryPayload(literal *ast.CompositeLit) bool {
	for _, element := range literal.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok || notificationMapKey(field.Key) != "Payload" {
			continue
		}
		found := false
		ast.Inspect(field.Value, func(node ast.Node) bool {
			entry, ok := node.(*ast.KeyValueExpr)
			if ok && notificationMapKey(entry.Key) == "category" {
				found = true
				return false
			}
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

func notificationIdentifierHasConditionalAssignment(body *ast.BlockStmt, identifier string, at token.Pos) bool {
	conditional := false
	ast.Inspect(body, func(node ast.Node) bool {
		if conditional {
			return false
		}
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || (at.IsValid() && assignment.Pos() >= at) {
			return true
		}
		assigned := false
		for _, target := range assignment.Lhs {
			name, ok := target.(*ast.Ident)
			if ok && name.Name == identifier {
				assigned = true
				break
			}
		}
		if !assigned {
			return true
		}
		ast.Inspect(body, func(candidate ast.Node) bool {
			if candidate == nil {
				return true
			}
			switch candidate.(type) {
			case *ast.IfStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.ForStmt, *ast.RangeStmt:
				if candidate.Pos() < assignment.Pos() && assignment.End() < candidate.End() {
					conditional = true
					return false
				}
			}
			return !conditional
		})
		return true
	})
	return conditional
}

func notificationSourceFromExpression(expression ast.Expr, resolve func(ast.Expr) string, eventbusAliases map[string]struct{}) string {
	source := ""
	ast.Inspect(expression, func(node ast.Node) bool {
		literal, ok := node.(*ast.CompositeLit)
		if !ok || !isDomainEventType(literal.Type, eventbusAliases) {
			return true
		}
		for _, element := range literal.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok || notificationMapKey(field.Key) != "Source" {
				continue
			}
			source = resolve(field.Value)
		}
		return true
	})
	return source
}

func collectNotificationEventValues(expression ast.Expr, resolve func(ast.Expr) string, eventbusAliases map[string]struct{}, out *[]publishedNotificationEvent) {
	ast.Inspect(expression, func(node ast.Node) bool {
		literal, ok := node.(*ast.CompositeLit)
		if !ok || !isDomainEventType(literal.Type, eventbusAliases) {
			return true
		}
		var source, eventType string
		var eventTypeExpr ast.Expr
		for _, element := range literal.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			name, ok := field.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch name.Name {
			case "Source":
				source = resolve(field.Value)
			case "EventType":
				eventType = resolve(field.Value)
				eventTypeExpr = field.Value
			}
		}
		if notificationEventType.MatchString(eventType) {
			*out = append(*out, publishedNotificationEvent{source: source, typeID: eventType})
		} else if eventTypeExpr != nil && eventType == "" && (notificationEventExpression(eventTypeExpr) || domainEventHasCategoryPayload(literal)) {
			*out = append(*out, publishedNotificationEvent{source: source, typeUnresolved: true})
		}
		return true
	})
}

func domainEventSource(functions []*ast.FuncDecl, resolve func(ast.Expr) string, eventbusAliases map[string]struct{}) string {
	for _, function := range functions {
		var source string
		ast.Inspect(function.Body, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok || !isDomainEventType(literal.Type, eventbusAliases) {
				return true
			}
			for _, element := range literal.Elts {
				field, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				name, ok := field.Key.(*ast.Ident)
				if ok && name.Name == "Source" {
					source = resolve(field.Value)
				}
			}
			return true
		})
		if source != "" {
			return source
		}
	}
	return ""
}

func isDomainEventType(expr ast.Expr, eventbusAliases map[string]struct{}) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "DomainEvent" {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	// The producer contract is api-core/eventbus.DomainEvent. Go's publisher
	// interface requires this exact type, so matching the canonical package
	// qualifier excludes unrelated structs that happen to share its name.
	if !ok {
		return false
	}
	_, imported := eventbusAliases[packageName.Name]
	return imported
}

type notificationCategoryFlow struct {
	params    map[string]map[string]map[string]struct{}
	results   map[string]map[string]struct{}
	structs   map[string]map[string]struct{}
	persisted map[string]struct{}
	facts     map[string]struct{}
}

func buildNotificationCategoryFlow(functions map[string][]*ast.FuncDecl, constants map[string]string) notificationCategoryFlow {
	flow := notificationCategoryFlow{
		params:    map[string]map[string]map[string]struct{}{},
		results:   map[string]map[string]struct{}{},
		structs:   map[string]map[string]struct{}{},
		persisted: map[string]struct{}{},
		facts:     map[string]struct{}{},
	}
	for _, declarations := range functions {
		for _, function := range declarations {
			if function.Body == nil {
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				literal, ok := node.(*ast.CompositeLit)
				if !ok {
					return true
				}
				typeName := notificationASTTypeName(literal.Type)
				for _, element := range literal.Elts {
					field, ok := element.(*ast.KeyValueExpr)
					if !ok || (notificationMapKey(field.Key) != "category" && notificationMapKey(field.Key) != "Category") {
						continue
					}
					if value := notificationCategoryValue(field.Value, constants); value != "" {
						addCategoryValue(flow.structs, typeName, value)
					}
				}
				return true
			})
		}
	}
	for _, declarations := range functions {
		for _, function := range declarations {
			if function.Name.Name != "alertNotificationCategory" || function.Body == nil {
				continue
			}
			rules := map[string]struct{}{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				switch current := node.(type) {
				case *ast.Ident:
					if strings.HasPrefix(current.Name, "Rule") {
						rules[current.Name] = struct{}{}
					}
				case *ast.ReturnStmt:
					for _, result := range current.Results {
						if value := notificationCategoryValue(result, constants); strings.HasPrefix(value, "alert.") {
							addCategoryValue(flow.results, function.Name.Name, value)
						}
					}
				}
				return true
			})
			for rule := range rules {
				if value := constants[rule]; value != "" {
					addCategoryValue(flow.results, function.Name.Name, "alert."+value)
				}
			}
		}
	}

	// Resolve category values through local parameters and assignments to a
	// fixed point. This covers shared notification builders whose payload map
	// carries a category parameter, as well as persisted result_category fields.
	for iteration := 0; iteration < len(functions)+4; iteration++ {
		changed := false
		localsByFunction := map[*ast.FuncDecl]map[string]map[string]struct{}{}
		for _, declarations := range functions {
			for _, function := range declarations {
				locals := map[string]map[string]struct{}{}
				if flow.params[function.Name.Name] != nil {
					for name, values := range flow.params[function.Name.Name] {
						mergeCategoryValues(locals, name, values)
					}
				}
				seedStructParams := func(fields []*ast.Field) {
					if fields == nil {
						return
					}
					for _, field := range fields {
						typeName := notificationASTTypeName(field.Type)
						for _, name := range field.Names {
							mergeCategoryValues(locals, name.Name+".Category", flow.structs[typeName])
							mergeCategoryValues(locals, name.Name+".category", flow.structs[typeName])
						}
					}
				}
				if function.Type.Params != nil {
					seedStructParams(function.Type.Params.List)
				}
				if function.Recv != nil {
					seedStructParams(function.Recv.List)
				}
				localsByFunction[function] = locals
			}
		}
		for _, declarations := range functions {
			for _, function := range declarations {
				if function.Body == nil {
					continue
				}
				locals := localsByFunction[function]
				ast.Inspect(function.Body, func(node ast.Node) bool {
					switch current := node.(type) {
					case *ast.AssignStmt:
						for index, target := range current.Lhs {
							if index >= len(current.Rhs) {
								continue
							}
							values := notificationStaticCategoryValues(current.Rhs[index], constants, locals, flow.results, flow.structs, flow.persisted, flow.facts)
							if identifier, ok := target.(*ast.Ident); ok {
								changed = mergeCategoryValues(locals, identifier.Name, values) || changed
							}
							if indexExpr, ok := target.(*ast.IndexExpr); ok && notificationMapKey(indexExpr.Index) == "result_category" {
								changed = mergeSet(flow.persisted, values) || changed
							}
							if indexExpr, ok := target.(*ast.IndexExpr); ok && notificationMapKey(indexExpr.Index) == "category" {
								if selector, ok := indexExpr.X.(*ast.SelectorExpr); ok && selector.Sel.Name == "facts" {
									changed = mergeSet(flow.facts, values) || changed
								}
							}
						}
					case *ast.CallExpr:
						name := notificationCallName(current.Fun)
						for _, callee := range functions[name] {
							params := callee.Type.Params
							if params == nil {
								continue
							}
							argIndex := 0
							for _, field := range params.List {
								for _, parameter := range field.Names {
									if strings.Contains(strings.ToLower(parameter.Name), "category") && argIndex < len(current.Args) {
										values := notificationStaticCategoryValues(current.Args[argIndex], constants, locals, flow.results, flow.structs, flow.persisted, flow.facts)
										if flow.params[callee.Name.Name] == nil {
											flow.params[callee.Name.Name] = map[string]map[string]struct{}{}
										}
										changed = mergeCategoryValues(flow.params[callee.Name.Name], parameter.Name, values) || changed
									}
									argIndex++
								}
								if len(field.Names) == 0 {
									argIndex++
								}
							}
						}
					}
					return true
				})
			}
		}
		if !changed {
			break
		}
	}
	return flow
}

func addCategoryValue(target map[string]map[string]struct{}, key, value string) {
	if target[key] == nil {
		target[key] = map[string]struct{}{}
	}
	target[key][value] = struct{}{}
}

func mergeCategoryValues(target map[string]map[string]struct{}, key string, values map[string]struct{}) bool {
	if len(values) == 0 {
		return false
	}
	if target[key] == nil {
		target[key] = map[string]struct{}{}
	}
	changed := false
	for value := range values {
		if _, exists := target[key][value]; !exists {
			target[key][value] = struct{}{}
			changed = true
		}
	}
	return changed
}

func mergeSet(target, values map[string]struct{}) bool {
	changed := false
	for value := range values {
		if _, exists := target[value]; !exists {
			target[value] = struct{}{}
			changed = true
		}
	}
	return changed
}

func notificationStaticCategoryValues(expression ast.Expr, constants map[string]string, locals map[string]map[string]struct{}, results, structs map[string]map[string]struct{}, persisted, facts map[string]struct{}) map[string]struct{} {
	values := map[string]struct{}{}
	if value := notificationCategoryValue(expression, constants); value != "" {
		values[value] = struct{}{}
	}
	switch current := expression.(type) {
	case *ast.Ident:
		for value := range locals[current.Name] {
			values[value] = struct{}{}
		}
	case *ast.SelectorExpr:
		key := notificationExprName(current)
		for value := range locals[key] {
			values[value] = struct{}{}
		}
		if current.Sel.Name == "facts" {
			for value := range facts {
				values[value] = struct{}{}
			}
		}
	case *ast.IndexExpr:
		if notificationMapKey(current.Index) == "result_category" {
			for value := range persisted {
				values[value] = struct{}{}
			}
		}
	case *ast.CallExpr:
		for value := range results[notificationCallName(current.Fun)] {
			values[value] = struct{}{}
		}
	}
	return values
}

func notificationExprName(expression ast.Expr) string {
	switch current := expression.(type) {
	case *ast.Ident:
		return current.Name
	case *ast.SelectorExpr:
		return notificationExprName(current.X) + "." + current.Sel.Name
	default:
		return ""
	}
}

func collectNotificationCategoryValues(file *ast.File, out map[string]struct{}, constants map[string]string, eventTypes map[string]struct{}, allowPlain bool, eventbusAliases map[string]struct{}, flow notificationCategoryFlow) {
	localStructCategories := map[string]map[string]struct{}{}
	ast.Inspect(file, func(node ast.Node) bool {
		literal, ok := node.(*ast.CompositeLit)
		if !ok {
			return true
		}
		typeName := notificationASTTypeName(literal.Type)
		for _, element := range literal.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok || (notificationMapKey(field.Key) != "Category" && notificationMapKey(field.Key) != "category") {
				continue
			}
			for _, value := range notificationCategoryValues(field.Value, constants, nil) {
				addCategoryValue(localStructCategories, typeName, value)
			}
		}
		return true
	})
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		locals := map[string]map[string]struct{}{}
		payloadMaps := map[string]ast.Expr{}
		seedStructParams := func(fields []*ast.Field) {
			for _, field := range fields {
				typeName := notificationASTTypeName(field.Type)
				for _, name := range field.Names {
					mergeCategoryValues(locals, name.Name+".Category", flow.structs[typeName])
					mergeCategoryValues(locals, name.Name+".Category", localStructCategories[typeName])
					mergeCategoryValues(locals, name.Name+".category", flow.structs[typeName])
					mergeCategoryValues(locals, name.Name+".category", localStructCategories[typeName])
					mergeCategoryValues(locals, name.Name+".facts", flow.facts)
				}
			}
		}
		if function.Type.Params != nil {
			seedStructParams(function.Type.Params.List)
			for _, field := range function.Type.Params.List {
				for _, name := range field.Names {
					mergeCategoryValues(locals, name.Name, flow.params[function.Name.Name][name.Name])
				}
			}
		}
		if function.Recv != nil {
			seedStructParams(function.Recv.List)
			for _, field := range function.Recv.List {
				for _, name := range field.Names {
					mergeCategoryValues(locals, name.Name+".facts", flow.facts)
					mergeCategoryValues(locals, name.Name+".Category", flow.structs[notificationASTTypeName(field.Type)])
				}
			}
		}
		mergeCategoryValues(locals, "ask.Extra.result_category", flow.persisted)
		mergeCategoryValues(locals, "task.Extra.result_category", flow.persisted)
		mergeCategoryValues(locals, "result_category", flow.persisted)
		mergeCategoryValues(locals, "facts", flow.facts)
		ast.Inspect(function.Body, func(node ast.Node) bool {
			switch current := node.(type) {
			case *ast.AssignStmt:
				for index, target := range current.Lhs {
					if index >= len(current.Rhs) {
						continue
					}
					if name, ok := target.(*ast.Ident); ok {
						if literal, ok := current.Rhs[index].(*ast.CompositeLit); ok {
							for _, element := range literal.Elts {
								field, ok := element.(*ast.KeyValueExpr)
								if !ok {
									continue
								}
								key := notificationMapKey(field.Key)
								if key == "Category" || key == "category" {
									mergeCategoryValues(locals, name.Name+"."+key, notificationStaticCategoryValues(field.Value, constants, locals, flow.results, flow.structs, flow.persisted, flow.facts))
								}
								if key == "facts" || key == "payload" {
									mergeCategoryValues(locals, name.Name+"."+key, notificationStaticCategoryValues(field.Value, constants, locals, flow.results, flow.structs, flow.persisted, flow.facts))
								}
							}
						}
						if _, isMap := current.Rhs[index].(*ast.CompositeLit); isMap {
							payloadMaps[name.Name] = current.Rhs[index]
						}
						mergeCategoryValues(locals, name.Name, notificationStaticCategoryValues(current.Rhs[index], constants, locals, flow.results, flow.structs, flow.persisted, flow.facts))
					}
					if indexExpr, ok := target.(*ast.IndexExpr); ok && notificationMapKey(indexExpr.Index) == "category" && isNotificationPayloadName(indexExpr.X) {
						addNotificationCategoryValuesFlow(current.Rhs[index], out, constants, locals, allowPlain, flow)
					}
					if indexExpr, ok := target.(*ast.IndexExpr); ok && notificationMapKey(indexExpr.Index) == "result_category" {
						addNotificationCategoryValuesFlow(current.Rhs[index], out, constants, locals, true, flow)
					}
					if target, ok := current.Lhs[index].(*ast.IndexExpr); ok && notificationMapKey(target.Index) == "category" {
						if base, ok := target.X.(*ast.Ident); ok {
							for _, value := range notificationCategoryValues(current.Rhs[index], constants, locals) {
								if locals[base.Name] == nil {
									locals[base.Name] = map[string]struct{}{}
								}
								locals[base.Name][value] = struct{}{}
							}
						}
					}
				}
			case *ast.CompositeLit:
				typeName := notificationASTTypeName(current.Type)
				if isDomainEventType(current.Type, eventbusAliases) {
					eventType := ""
					for _, element := range current.Elts {
						field, ok := element.(*ast.KeyValueExpr)
						if ok && notificationMapKey(field.Key) == "EventType" {
							eventType = notificationCategoryValue(field.Value, constants)
						}
					}
					if _, matchedPublisherType := eventTypes[eventType]; !matchedPublisherType {
						return true
					}
					for _, element := range current.Elts {
						field, ok := element.(*ast.KeyValueExpr)
						if !ok || notificationMapKey(field.Key) != "Payload" {
							continue
						}
						payload := field.Value
						if identifier, ok := payload.(*ast.Ident); ok {
							if resolved := payloadMaps[identifier.Name]; resolved != nil {
								payload = resolved
							}
							for value := range locals[identifier.Name] {
								if allowPlain || strings.Contains(value, "-") || strings.Contains(value, ".") {
									out[value] = struct{}{}
								}
							}
						}
						addNotificationPayloadCategoriesFlow(payload, out, constants, locals, true, flow)
					}
				} else if typeName == "noticeText" || typeName == "Notice" || (allowPlain && (typeName == "notification" || strings.Contains(typeName, "Notification") || strings.HasSuffix(typeName, "Notice") || strings.HasSuffix(typeName, "NoticeSpec"))) {
					addNotificationStructCategoriesFlow(current, out, constants, locals, flow)
				}
			case *ast.CallExpr:
				callName := notificationCallName(current.Fun)
				if allowPlain && callName == "recoveryNotification" && len(current.Args) >= 3 {
					addNotificationCategoryValuesFlow(current.Args[2], out, constants, locals, allowPlain, flow)
				}
				if allowPlain && callName == "notice" && len(current.Args) >= 3 {
					addNotificationCategoryValuesFlow(current.Args[2], out, constants, locals, allowPlain, flow)
				}
				if callName == "finishWithoutRepair" && len(current.Args) >= 4 {
					addNotificationCategoryValuesFlow(current.Args[3], out, constants, locals, true, flow)
				}
				if callName == "queueResult" && len(current.Args) >= 7 {
					addNotificationCategoryValuesFlow(current.Args[6], out, constants, locals, true, flow)
				}
				eventType := ""
				if len(current.Args) > 0 {
					eventType = notificationCategoryValue(current.Args[0], constants)
				}
				if _, isPublishedType := eventTypes[eventType]; allowPlain && callName == "event" && len(current.Args) >= 2 && isPublishedType {
					addNotificationPayloadCategoriesFlow(current.Args[1], out, constants, locals, allowPlain, flow)
				}
			}
			return true
		})
	}
}

func isNotificationPayloadName(expression ast.Expr) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name == "payload" || value.Name == "facts"
	case *ast.SelectorExpr:
		return value.Sel.Name == "payload" || value.Sel.Name == "facts"
	default:
		return false
	}
}

func notificationASTTypeName(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.SelectorExpr:
		return value.Sel.Name
	default:
		return ""
	}
}

func notificationCallName(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.SelectorExpr:
		return value.Sel.Name
	default:
		return ""
	}
}

func addNotificationPayloadCategories(expression ast.Expr, out map[string]struct{}, constants map[string]string, locals map[string]map[string]struct{}, allowPlain bool) {
	literal, ok := expression.(*ast.CompositeLit)
	if !ok {
		out[unresolvedNotificationCategory] = struct{}{}
		return
	}
	for _, element := range literal.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok || notificationMapKey(field.Key) != "category" {
			continue
		}
		addNotificationCategoryValues(field.Value, out, constants, locals, allowPlain)
	}
}

func addNotificationStructCategoriesFlow(literal *ast.CompositeLit, out map[string]struct{}, constants map[string]string, locals map[string]map[string]struct{}, flow notificationCategoryFlow) {
	for _, element := range literal.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key := notificationMapKey(field.Key)
		if key == "facts" || key == "payload" {
			addNotificationPayloadCategoriesFlow(field.Value, out, constants, locals, true, flow)
			continue
		}
		if key != "category" && key != "Category" {
			continue
		}
		addNotificationCategoryValuesFlow(field.Value, out, constants, locals, true, flow)
	}
}

func addNotificationPayloadCategoriesFlow(expression ast.Expr, out map[string]struct{}, constants map[string]string, locals map[string]map[string]struct{}, allowPlain bool, flow notificationCategoryFlow) {
	if literal, ok := expression.(*ast.CompositeLit); ok {
		for _, element := range literal.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok || notificationMapKey(field.Key) != "category" {
				continue
			}
			addNotificationCategoryValuesFlow(field.Value, out, constants, locals, allowPlain, flow)
		}
		return
	}
	values := notificationStaticCategoryValues(expression, constants, locals, flow.results, flow.structs, flow.persisted, flow.facts)
	if len(values) == 0 {
		addNotificationPayloadCategories(expression, out, constants, locals, allowPlain)
		return
	}
	for value := range values {
		if allowPlain || strings.Contains(value, "-") || strings.Contains(value, ".") {
			out[value] = struct{}{}
		}
	}
}

func addNotificationStructCategories(literal *ast.CompositeLit, out map[string]struct{}, constants map[string]string) {
	for _, element := range literal.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key := notificationMapKey(field.Key)
		if key == "facts" || key == "payload" {
			addNotificationPayloadCategories(field.Value, out, constants, nil, true)
			continue
		}
		if key != "category" && key != "Category" {
			continue
		}
		value := notificationCategoryValue(field.Value, constants)
		if key == "Category" {
			name, ok := field.Value.(*ast.Ident)
			if !ok || (!strings.Contains(name.Name, "Category") && !strings.Contains(name.Name, "category")) {
				continue
			}
		}
		if value != "" {
			out[value] = struct{}{}
		}
	}
}

func notificationMapKey(expression ast.Expr) string {
	switch key := expression.(type) {
	case *ast.Ident:
		return key.Name
	case *ast.BasicLit:
		if key.Kind == token.STRING {
			value, _ := strconv.Unquote(key.Value)
			return value
		}
	}
	return ""
}

func addNotificationCategoryValues(expression ast.Expr, out map[string]struct{}, constants map[string]string, locals map[string]map[string]struct{}, allowPlain bool) {
	values := notificationCategoryValues(expression, constants, locals)
	if len(values) == 0 {
		out[unresolvedNotificationCategory] = struct{}{}
		return
	}
	for _, value := range values {
		if allowPlain || strings.Contains(value, "-") || strings.Contains(value, ".") {
			out[value] = struct{}{}
		}
	}
}

func addNotificationCategoryValuesFlow(expression ast.Expr, out map[string]struct{}, constants map[string]string, locals map[string]map[string]struct{}, allowPlain bool, flow notificationCategoryFlow) {
	values := notificationStaticCategoryValues(expression, constants, locals, flow.results, flow.structs, flow.persisted, flow.facts)
	if len(values) == 0 {
		addNotificationCategoryValues(expression, out, constants, locals, allowPlain)
		return
	}
	for value := range values {
		if allowPlain || strings.Contains(value, "-") || strings.Contains(value, ".") {
			out[value] = struct{}{}
		}
	}
}

func notificationCategoryValues(expression ast.Expr, constants map[string]string, locals map[string]map[string]struct{}) []string {
	if identifier, ok := expression.(*ast.Ident); ok {
		values := map[string]struct{}{}
		if value := constants[identifier.Name]; value != "" {
			values[value] = struct{}{}
		}
		for value := range locals[identifier.Name] {
			values[value] = struct{}{}
		}
		out := make([]string, 0, len(values))
		for value := range values {
			out = append(out, value)
		}
		return out
	}
	if value := notificationCategoryValue(expression, constants); value != "" {
		return []string{value}
	}
	if selector, ok := expression.(*ast.SelectorExpr); ok {
		if values := locals[notificationExprName(selector)]; len(values) > 0 {
			out := make([]string, 0, len(values))
			for value := range values {
				out = append(out, value)
			}
			return out
		}
	}
	return nil
}

func notificationCategoryValue(expression ast.Expr, constants map[string]string) string {
	switch value := expression.(type) {
	case *ast.BasicLit:
		if value.Kind == token.STRING {
			text, _ := strconv.Unquote(value.Value)
			return text
		}
	case *ast.Ident:
		return constants[value.Name]
	case *ast.SelectorExpr:
		if packageName, ok := value.X.(*ast.Ident); ok {
			if qualified := constants[packageName.Name+"."+value.Sel.Name]; qualified != "" {
				return qualified
			}
		}
		return constants[value.Sel.Name]
	case *ast.BinaryExpr:
		if value.Op == token.ADD {
			left := notificationCategoryValue(value.X, constants)
			right := notificationCategoryValue(value.Y, constants)
			if left != "" && right != "" {
				return left + right
			}
		}
	}
	return ""
}

func collectSystemMonitorAlertCategories(file *ast.File, out map[string]struct{}, rules map[string]struct{}) {
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "alertNotificationCategory" || function.Body == nil {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			switch current := node.(type) {
			case *ast.Ident:
				if strings.HasPrefix(current.Name, "Rule") {
					rules[current.Name] = struct{}{}
				}
			case *ast.ReturnStmt:
				for _, result := range current.Results {
					literal, ok := result.(*ast.BasicLit)
					if !ok || literal.Kind != token.STRING {
						continue
					}
					value, err := strconv.Unquote(literal.Value)
					if err == nil && strings.HasPrefix(value, "alert.") {
						out[value] = struct{}{}
					}
				}
			}
			return true
		})
	}
}

func addNotificationValue(expr ast.Expr, out map[string]struct{}, constants map[string]string) {
	switch value := expr.(type) {
	case *ast.BasicLit:
		if value.Kind == token.STRING {
			if text, err := strconv.Unquote(value.Value); err == nil && text != "" {
				out[text] = struct{}{}
			}
		}
	case *ast.Ident:
		if text := constants[value.Name]; text != "" {
			out[text] = struct{}{}
		}
	}
}

func publishesDomainEvent(file *ast.File) bool {
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if ok && selector.Sel.Name == "PublishDomainEvent" {
			found = true
		}
		return true
	})
	return found
}

func firstSortedKey(values map[string]struct{}) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}
