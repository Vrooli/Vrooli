package contractscan

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var appNotificationInitializerImport = regexp.MustCompile(`(?m)^\s*import\s*\{([^}]*)\}\s*from\s*["']@vrooli/react-component-library/AppNotificationSettings/1["']`)
var appNotificationSettingsImport = regexp.MustCompile(`(?m)^\s*import\s*\{([^}]*)\}\s*from\s*["']@vrooli/react-component-library/AppNotificationSettings/1["']`)
var componentJSXTag = regexp.MustCompile(`<\s*([A-Z][A-Za-z0-9_]*)\b`)
var defaultComponentImport = regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z_$][\w$]*)\s+from\s*["']([^"']+)["']`)
var namedComponentImport = regexp.MustCompile(`(?m)^\s*import\s*\{([^}]*)\}\s*from\s*["']([^"']+)["']`)
var lazyComponentImport = regexp.MustCompile(`(?s)\bconst\s+([A-Z][A-Za-z0-9_]*)\s*=\s*(?:React\.)?lazy\s*\([^;]*?import\s*\(\s*["']([^"']+)["']\s*\)`)
var componentFunction = regexp.MustCompile(`(?m)(?:export\s+)?(?:default\s+)?function\s+([A-Z][A-Za-z0-9_]*)\s*\([^)]*\)\s*\{`)
var componentArrow = regexp.MustCompile(`(?m)(?:export\s+)?(?:const|let|var)\s+([A-Z][A-Za-z0-9_]*)\s*=\s*(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*(?::\s*[^=]+)?=>\s*\{`)

type appNotificationUISurface struct {
	initializer bool
	settings    bool
	locations   []string
}

// NotificationAppDeliveryFindings checks the manifest/UI pairing for the
// browser app-delivery capability. The all-source preferences panel used by
// Notification Hub is not an app-delivery opt-in and is intentionally ignored.
func NotificationAppDeliveryFindings(root string) ([]Finding, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	scenariosRoot := filepath.Join(root, "scenarios")
	entries, err := os.ReadDir(scenariosRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var findings []Finding
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		slug := entry.Name()
		manifestPath := filepath.Join(scenariosRoot, slug, ".vrooli", "notifications.json")
		manifest, manifestErr := readNotificationManifest(manifestPath)
		if manifestErr != nil && !os.IsNotExist(manifestErr) {
			return nil, fmt.Errorf("read app-delivery manifest %s: %w", manifestPath, manifestErr)
		}
		surface, surfaceErr := appNotificationSurface(filepath.Join(scenariosRoot, slug, "ui"))
		if surfaceErr != nil {
			return nil, surfaceErr
		}
		location := filepath.ToSlash(filepath.Join("scenarios", slug, "ui"))
		if manifestErr == nil && manifest.AppDelivery {
			if !surface.initializer {
				findings = append(findings, Finding{
					Code: "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING", Message: "appDelivery is enabled but its UI does not initialize browser notification delivery",
					Location: manifestPath, Remediation: "Call initAppNotifications() once from the production UI entry point, or remove appDelivery if the product does not support browser delivery.",
				})
			}
			if !surface.settings {
				findings = append(findings, Finding{
					Code: "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING", Message: "appDelivery is enabled but its UI has no shared app notification settings surface",
					Location: manifestPath, Remediation: "Expose AppNotificationSettings in the scenario's settings UI so operators can view, enable, confirm, disable, and recover app delivery.",
				})
			}
			continue
		}
		if surface.initializer || surface.settings {
			location = filepath.ToSlash(filepath.Join("scenarios", slug, "ui", firstSortedString(surface.locations)))
			findings = append(findings, Finding{
				Code: "INTEROP_NOTIFICATION_APP_UI_UNDECLARED", Message: "production UI uses app notification delivery without appDelivery:true in its manifest",
				Location: location, Remediation: "Declare appDelivery:true in .vrooli/notifications.json only when the scenario intentionally supports browser delivery; otherwise remove the initializer and settings surface.",
			})
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Location != findings[j].Location {
			return findings[i].Location < findings[j].Location
		}
		return findings[i].Code < findings[j].Code
	})
	return findings, nil
}

func appNotificationSurface(uiRoot string) (appNotificationUISurface, error) {
	var surface appNotificationUISurface
	files := map[string]string{}
	err := filepath.WalkDir(uiRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if skipNotificationUIDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !productionNotificationUIFile(path) {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(uiRoot, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = string(body)
		return nil
	})
	if err != nil {
		return appNotificationUISurface{}, err
	}
	entrypoints := []string{}
	for rel := range files {
		base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
		if (base == "main" || base == "index") && (strings.HasPrefix(rel, "src/") || filepath.Dir(rel) == ".") {
			entrypoints = append(entrypoints, rel)
		}
	}
	sort.Strings(entrypoints)
	for _, rel := range entrypoints {
		text := files[rel]
		code := stripNotificationUICommentsAndStrings(text)
		initializerName := importedNotificationSymbol(appNotificationInitializerImport, text, "initAppNotifications")
		initializer := initializerName != "" && hasTopLevelCall(code, initializerName)
		if initializer {
			surface.locations = append(surface.locations, filepath.ToSlash(rel))
		}
		surface.initializer = surface.initializer || initializer
	}
	surface.settings = reachableAppNotificationSettings(entrypoints, files)
	sort.Strings(surface.locations)
	return surface, nil
}

func hasTopLevelCall(code, name string) bool {
	callAtLineStart := regexp.MustCompile(`^[\t ]*` + regexp.QuoteMeta(name) + `\s*\(`)
	controlHeader := regexp.MustCompile(`^(?:(?:if|for|while|switch|catch)\b|else\s+if\b)`)
	standaloneControlBody := regexp.MustCompile(`^(?:else|do)\s*$`)
	depth := 0
	controlBodyPending := false
	controlConditionOpen := false
	controlParentheses := 0
	arrowBodyPending := false
	for start := 0; start < len(code); {
		end := strings.IndexByte(code[start:], '\n')
		if end < 0 {
			end = len(code)
		} else {
			end += start
		}
		line := code[start:end]
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if depth == 0 && !controlBodyPending && !controlConditionOpen && !arrowBodyPending && callAtLineStart.MatchString(line) && line[0] != ' ' && line[0] != '\t' {
				return true
			}
			if controlBodyPending {
				controlBodyPending = false
			}
			if arrowBodyPending {
				arrowBodyPending = false
			}
			if depth == 0 && strings.HasSuffix(trimmed, "=>") {
				arrowBodyPending = true
			}
			if depth == 0 && !controlConditionOpen {
				switch {
				case controlHeader.MatchString(trimmed):
					controlConditionOpen = true
					controlParentheses = 0
				case standaloneControlBody.MatchString(trimmed):
					controlBodyPending = true
				}
			}
		}
		for index := 0; index < len(line); index++ {
			if controlConditionOpen {
				switch line[index] {
				case '(':
					controlParentheses++
				case ')':
					if controlParentheses > 0 {
						controlParentheses--
						if controlParentheses == 0 {
							tail := strings.TrimSpace(line[index+1:])
							controlConditionOpen = false
							controlBodyPending = tail == ""
						}
					}
				}
			}
			switch line[index] {
			case '{':
				depth++
			case '}':
				if depth > 0 {
					depth--
				}
			}
		}
		start = end + 1
	}
	return false
}

type notificationComponent struct {
	module, name string
}

// reachableAppNotificationSettings follows actual JSX component references
// from each UI entrypoint's React render call. Merely importing a module, a
// lazy chunk, or declaring an unrendered component cannot satisfy adoption.
func reachableAppNotificationSettings(entrypoints []string, files map[string]string) bool {
	queue := []notificationComponent{}
	for _, entry := range entrypoints {
		source := stripNotificationUICommentsPreservingStrings(files[entry])
		open := strings.Index(source, ".render(")
		if open < 0 {
			continue
		}
		open += len(".render")
		end := matchingParen(source, open)
		if end < 0 {
			continue
		}
		for _, match := range componentJSXTag.FindAllStringSubmatch(source[open+1:end], -1) {
			queue = append(queue, notificationComponent{module: entry, name: match[1]})
		}
	}
	seen := map[string]struct{}{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		key := current.module + ":" + current.name
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		source, ok := files[current.module]
		if !ok {
			continue
		}
		imports := notificationComponentImports(current.module, source, files)
		body := componentFunctionBody(source, current.name)
		if body == "" {
			if target, exists := imports[current.name]; exists {
				if target.name == "default" {
					if componentFunctionBody(files[target.module], "default") == "" {
						target.name = current.name
					}
				}
				queue = append(queue, target)
			}
			continue
		}
		moduleCode := stripNotificationUICommentsAndStrings(source)
		settingsName := importedNotificationSymbol(appNotificationSettingsImport, source, "AppNotificationSettings")
		rendered := componentRenderedJSX(body)
		settingsCode := stripNotificationUICommentsAndStrings(rendered)
		settingsMatch := settingsName != "" && regexp.MustCompile(`<\s*`+regexp.QuoteMeta(settingsName)+`\b`).MatchString(settingsCode)
		if settingsMatch {
			return true
		}
		for _, match := range componentJSXTag.FindAllStringSubmatch(stripNotificationUICommentsAndStrings(rendered), -1) {
			if target, exists := imports[match[1]]; exists {
				queue = append(queue, target)
			} else if componentFunctionBody(source, match[1]) != "" {
				queue = append(queue, notificationComponent{module: current.module, name: match[1]})
			}
		}
		if routeCode := renderedRouterRouteConfig(body, source); routeCode != "" {
			for _, match := range componentJSXTag.FindAllStringSubmatch(routeCode, -1) {
				if target, exists := imports[match[1]]; exists {
					queue = append(queue, target)
				}
			}
		}
		// Settings components can be selected from a typed tab registry and
		// rendered through one active-component slot. Follow imported component
		// values only when that slot is itself present in the rendered component.
		if regexp.MustCompile(`<\s*Section\b`).MatchString(stripNotificationUICommentsAndStrings(rendered)) && regexp.MustCompile(`\bSection\s*=\s*SECTION_COMPONENTS\s*\[\s*activeTab\s*\]`).MatchString(moduleCode) {
			registry := componentRegistryBody(moduleCode, "SECTION_COMPONENTS")
			for name, target := range imports {
				if registry != "" && regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).MatchString(registry) {
					queue = append(queue, target)
				}
			}
		}
	}
	return false
}

func componentRegistryBody(source, name string) string {
	pattern := regexp.MustCompile(`\b(?:const|let|var)\s+` + regexp.QuoteMeta(name) + `\b[^=]*=\s*\{`)
	match := pattern.FindStringIndex(source)
	if match == nil {
		return ""
	}
	open := match[1] - 1
	close := matchingDelimiter(source, open, '{', '}')
	if close <= open {
		return ""
	}
	return source[open+1 : close]
}

func renderedRouterRouteConfig(componentBody, moduleSource string) string {
	rendered := stripNotificationUICommentsAndStrings(componentRenderedJSX(componentBody))
	if !regexp.MustCompile(`<\s*RouterProvider\b`).MatchString(rendered) {
		return ""
	}
	routerInput := regexp.MustCompile(`\bcreateBrowserRouter\s*\(\s*([A-Za-z_$][\w$]*)`).FindStringSubmatch(stripNotificationUICommentsAndStrings(componentBody))
	if len(routerInput) != 2 {
		return ""
	}
	pattern := regexp.MustCompile(`(?m)\b(?:export\s+)?(?:const|let|var)\s+` + regexp.QuoteMeta(routerInput[1]) + `(?:\s*:[^=;]+)?\s*=\s*\[`)
	match := pattern.FindStringIndex(stripNotificationUICommentsAndStrings(moduleSource))
	if match == nil {
		return ""
	}
	open := match[1] - 1
	code := stripNotificationUICommentsAndStrings(moduleSource)
	close := matchingDelimiter(code, open, '[', ']')
	if close <= open {
		return ""
	}
	return moduleSource[open+1 : close]
}

func matchingDelimiter(source string, open int, left, right byte) int {
	if open < 0 || open >= len(source) || source[open] != left {
		return -1
	}
	depth := 0
	for index := open; index < len(source); index++ {
		if source[index] == left {
			depth++
		} else if source[index] == right {
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

// componentRenderedJSX keeps only top-level component return expressions.
// JSX inside dormant local functions or assigned to an unused variable is not
// evidence that the user can reach a settings surface.
func componentRenderedJSX(body string) string {
	source := stripNotificationUICommentsPreservingStrings(body)
	code := stripNotificationUICommentsAndStrings(body)
	var rendered strings.Builder
	for index := 0; index < len(source); {
		if !hasTopLevelReturnKeyword(code, index) {
			index++
			continue
		}
		start := index + len("return")
		for start < len(source) && (source[start] == ' ' || source[start] == '\t' || source[start] == '\r' || source[start] == '\n') {
			start++
		}
		end := returnExpressionEnd(code, start)
		if end <= start {
			index = start
			continue
		}
		rendered.WriteString(source[start:end])
		rendered.WriteByte('\n')
		index = end
	}
	return rendered.String()
}

func hasTopLevelReturnKeyword(source string, index int) bool {
	if !strings.HasPrefix(source[index:], "return") {
		return false
	}
	if index > 0 && (isJSIdentifierByte(source[index-1])) {
		return false
	}
	end := index + len("return")
	if end < len(source) && isJSIdentifierByte(source[end]) {
		return false
	}
	depth := 0
	for i := 0; i < index; i++ {
		switch source[i] {
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	return depth == 0
}

func isJSIdentifierByte(value byte) bool {
	return value == '_' || value == '$' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func returnExpressionEnd(source string, start int) int {
	paren, bracket, brace := 0, 0, 0
	for index := start; index < len(source); index++ {
		switch source[index] {
		case '(':
			paren++
		case ')':
			if paren == 0 {
				return index
			}
			paren--
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '{':
			brace++
		case '}':
			if brace == 0 && paren == 0 && bracket == 0 {
				return index
			}
			if brace > 0 {
				brace--
			}
		case ';':
			if paren == 0 && bracket == 0 && brace == 0 {
				return index
			}
		}
	}
	return len(source)
}

func notificationComponentImports(from, source string, files map[string]string) map[string]notificationComponent {
	imports := map[string]notificationComponent{}
	for _, match := range defaultComponentImport.FindAllStringSubmatch(stripNotificationUICommentsPreservingStrings(source), -1) {
		if target := resolveNotificationUIModule(from, match[2], files); target != "" {
			name := notificationDefaultComponentName(files[target])
			if name == "" {
				name = "default"
			}
			imports[match[1]] = notificationComponent{module: target, name: name}
		}
	}
	for _, match := range namedComponentImport.FindAllStringSubmatch(stripNotificationUICommentsPreservingStrings(source), -1) {
		target := resolveNotificationUIModule(from, match[2], files)
		if target == "" {
			continue
		}
		for _, entry := range strings.Split(match[1], ",") {
			parts := strings.SplitN(strings.TrimSpace(entry), " as ", 2)
			name := strings.TrimSpace(parts[0])
			if len(parts) == 2 {
				name = strings.TrimSpace(parts[1])
			}
			if name != "" {
				imports[name] = notificationComponent{module: target, name: strings.TrimSpace(parts[0])}
			}
		}
	}
	for _, match := range lazyComponentImport.FindAllStringSubmatch(stripNotificationUICommentsPreservingStrings(source), -1) {
		if target := resolveNotificationUIModule(from, match[2], files); target != "" {
			name := notificationLazyExportName(source, match[2])
			if name == "default" {
				name = notificationDefaultComponentName(files[target])
			}
			if name == "" {
				name = "default"
			}
			imports[match[1]] = notificationComponent{module: target, name: name}
		}
	}
	return imports
}

func notificationDefaultComponentName(source string) string {
	if match := regexp.MustCompile(`(?m)\bexport\s+default\s+function\s+([A-Z][A-Za-z0-9_]*)\b`).FindStringSubmatch(source); len(match) == 2 {
		return match[1]
	}
	if match := regexp.MustCompile(`(?m)\bexport\s+default\s+([A-Z][A-Za-z0-9_]*)\s*;`).FindStringSubmatch(source); len(match) == 2 {
		return match[1]
	}
	return ""
}

func notificationLazyExportName(source, specifier string) string {
	code := stripNotificationUICommentsPreservingStrings(source)
	index := strings.Index(code, specifier)
	if index < 0 {
		return "default"
	}
	end := strings.Index(code[index:], ";")
	if end < 0 {
		end = len(code) - index
	}
	declaration := code[index : index+end]
	if match := regexp.MustCompile(`default\s*:\s*[A-Za-z_$][\w$]*\.([A-Z][A-Za-z0-9_]*)`).FindStringSubmatch(declaration); len(match) == 2 {
		return match[1]
	}
	if match := regexp.MustCompile(`\)\.([A-Z][A-Za-z0-9_]*)\s*}`).FindStringSubmatch(declaration); len(match) == 2 {
		return match[1]
	}
	return "default"
}

func componentFunctionBody(source, name string) string {
	patterns := []*regexp.Regexp{componentFunction, componentArrow}
	if name == "default" {
		for _, pattern := range patterns {
			if match := pattern.FindStringSubmatchIndex(source); match != nil {
				return functionBodyAt(source, match[1]-1)
			}
		}
		return ""
	}
	for _, pattern := range patterns {
		for _, match := range pattern.FindAllStringSubmatchIndex(source, -1) {
			if match[2] == -1 || source[match[2]:match[3]] != name {
				continue
			}
			return functionBodyAt(source, match[1]-1)
		}
	}
	return ""
}

func functionBodyAt(source string, open int) string {
	if open < 0 || open >= len(source) || source[open] != '{' {
		return ""
	}
	depth := 0
	for index := open; index < len(source); index++ {
		switch source[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return source[open+1 : index]
			}
		}
	}
	return ""
}

func matchingParen(source string, open int) int {
	for open < len(source) && source[open] != '(' {
		open++
	}
	if open >= len(source) {
		return -1
	}
	depth := 0
	for index := open; index < len(source); index++ {
		switch source[index] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

func resolveNotificationUIModule(from, specifier string, files map[string]string) string {
	if !strings.HasPrefix(specifier, ".") {
		return ""
	}
	base := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(from), specifier)))
	candidates := []string{base}
	for _, extension := range []string{".ts", ".tsx", ".js", ".jsx", ".vue", ".svelte"} {
		candidates = append(candidates, base+extension)
	}
	for _, extension := range []string{".ts", ".tsx", ".js", ".jsx"} {
		candidates = append(candidates, filepath.ToSlash(filepath.Join(base, "index"+extension)))
	}
	for _, candidate := range candidates {
		if _, exists := files[candidate]; exists {
			return candidate
		}
	}
	return ""
}

func productionNotificationUIFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".ts", ".tsx", ".js", ".jsx", ".vue", ".svelte":
		name := strings.ToLower(filepath.Base(path))
		return !strings.Contains(name, ".test.") && !strings.Contains(name, ".spec.")
	default:
		return false
	}
}

func importedNotificationSymbol(pattern *regexp.Regexp, source, symbol string) string {
	imports := stripNotificationUICommentsPreservingStrings(source)
	for _, match := range pattern.FindAllStringSubmatch(imports, -1) {
		for _, imported := range strings.Split(match[1], ",") {
			name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(imported), "type "))
			parts := strings.SplitN(name, " as ", 2)
			if strings.TrimSpace(parts[0]) == symbol {
				if len(parts) == 2 {
					return strings.TrimSpace(parts[1])
				}
				return symbol
			}
		}
	}
	return ""
}

func stripNotificationUICommentsPreservingStrings(source string) string {
	return stripNotificationUIComments(source, true)
}

func stripNotificationUICommentsAndStrings(source string) string {
	return stripNotificationUIComments(source, false)
}

// stripNotificationUIComments shares one JavaScript lexical pass for import
// parsing and executable-code matching. Import parsing retains quoted module
// specifiers; executable-code matching blanks strings so examples in strings
// cannot satisfy route or render checks.
func stripNotificationUIComments(source string, preserveStrings bool) string {
	const (
		codeState = iota
		singleQuoted
		doubleQuoted
		templateQuoted
		lineComment
		blockComment
	)
	state := codeState
	var out strings.Builder
	out.Grow(len(source))
	for i := 0; i < len(source); i++ {
		ch := source[i]
		var next byte
		if i+1 < len(source) {
			next = source[i+1]
		}
		switch state {
		case codeState:
			switch {
			case ch == '/' && next == '/':
				state = lineComment
				out.WriteString("  ")
				i++
			case ch == '/' && next == '*':
				state = blockComment
				out.WriteString("  ")
				i++
			case ch == '\'':
				state = singleQuoted
				out.WriteByte(stringQuoteOutput(ch, preserveStrings))
			case ch == '"':
				state = doubleQuoted
				out.WriteByte(stringQuoteOutput(ch, preserveStrings))
			case ch == '`':
				state = templateQuoted
				out.WriteByte(stringQuoteOutput(ch, preserveStrings))
			default:
				out.WriteByte(ch)
			}
		case lineComment:
			if ch == '\n' {
				state = codeState
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
		case blockComment:
			if ch == '*' && next == '/' {
				state = codeState
				out.WriteString("  ")
				i++
			} else if ch == '\n' {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
		case singleQuoted, doubleQuoted, templateQuoted:
			if preserveStrings {
				out.WriteByte(ch)
				if ch == '\\' && i+1 < len(source) {
					i++
					out.WriteByte(source[i])
				} else if (state == singleQuoted && ch == '\'') || (state == doubleQuoted && ch == '"') || (state == templateQuoted && ch == '`') {
					state = codeState
				}
				continue
			}
			if ch == '\\' && i+1 < len(source) {
				out.WriteString("  ")
				i++
			} else if (state == singleQuoted && ch == '\'') || (state == doubleQuoted && ch == '"') || (state == templateQuoted && ch == '`') {
				state = codeState
				out.WriteByte(' ')
			} else if ch == '\n' {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
		}
	}
	return out.String()
}

func stringQuoteOutput(quote byte, preserve bool) byte {
	if preserve {
		return quote
	}
	return ' '
}

func skipNotificationUIDir(name string) bool {
	switch name {
	case "node_modules", "dist", "build", "coverage", "storybook-static", "__tests__", "test", "tests", "stories", "generated", ".next", ".vite":
		return true
	default:
		return strings.HasPrefix(name, ".")
	}
}

func firstSortedString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
