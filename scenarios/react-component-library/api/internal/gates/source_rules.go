package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"react-component-library/internal/librarywalk"
)

type SourceTextRule struct {
	ID          string
	Severity    string
	PastFailure string
	Remediation string
	Source      string
	Calibration string
	Threshold   json.RawMessage
}

type sourceTextThreshold struct {
	Operation       string   `json:"operation"`
	Pattern         string   `json:"pattern"`
	SelectorPattern string   `json:"selectorPattern"`
	MediaPattern    string   `json:"mediaPattern"`
	TriggerPattern  string   `json:"triggerPattern"`
	RequiredPattern string   `json:"requiredPattern"`
	Phrases         []string `json:"phrases"`
	Extensions      []string `json:"extensions"`
}

type sourceMatch struct {
	offset int
	text   string
}

var (
	sourceCSSComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	sourceJSXText    = regexp.MustCompile(`>\s*([^<>{}\n]+?)\s*</`)
	sourceQuotedText = regexp.MustCompile(`"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`)
)

// ValidateSourceRules applies the generated source-rule rows to each current
// library source file. Rule semantics stay in the registry; this runner owns
// only the small set of declared text operations.
func ValidateSourceTextRules(scope Scope) (Result, error) {
	paths, err := activeSourceRuleFiles(scope)
	if err != nil {
		return Result{}, err
	}
	result := Result{Inspected: len(paths)}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return Result{}, err
		}
		assetID, err := sourceRuleAssetIdentity(path)
		if err != nil {
			return Result{}, err
		}
		if assetID != "" {
			result.InspectedAssets = appendUnique(result.InspectedAssets, assetID)
		}
		for _, rule := range sourceTextRules {
			threshold, err := decodeSourceTextThreshold(rule)
			if err != nil {
				return Result{}, err
			}
			if !containsString(threshold.Extensions, strings.ToLower(filepath.Ext(path))) {
				continue
			}
			matches, err := sourceRuleMatches(rule, threshold, data, filepath.Ext(path))
			if err != nil {
				return Result{}, err
			}
			for _, match := range matches {
				severity, blocking := sourceRuleSeverity(rule.Severity)
				result.Findings = append(result.Findings, Finding{
					Code: "catalog.source_rule." + rule.ID, AssetID: assetID, File: repoRel(scope.Root, path),
					Line: lineAt(data, match.offset), Message: rule.PastFailure + " (" + match.text + ")",
					Remediation: rule.Remediation, DocsRef: rule.Source, Severity: severity, Blocking: blocking,
				})
			}
		}
	}
	return nonEmpty(result, "source-text-rules"), nil
}

func sourceRuleAssetIdentity(path string) (string, error) {
	if assetID := implementationName(path); assetID != "" {
		return assetID, nil
	}
	versionDir := filepath.Dir(path)
	for current := versionDir; current != filepath.Dir(current); current = filepath.Dir(current) {
		manifestPath := filepath.Join(current, "component.json")
		data, err := os.ReadFile(manifestPath)
		if err == nil {
			var manifest struct {
				LibraryID    string `json:"libraryId"`
				Supplemental bool   `json:"supplemental"`
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return "", err
			}
			if manifest.Supplemental && manifest.LibraryID != "" {
				return "supplemental." + strings.ReplaceAll(manifest.LibraryID, ":", "."), nil
			}
			return "", nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
	return "", nil
}

func sourceRuleSeverity(value string) (FindingSeverity, bool) {
	switch value {
	case "error":
		return FindingSeverityBlocking, true
	case "info":
		return FindingSeverityInfo, false
	default:
		return FindingSeverityWarning, false
	}
}

func decodeSourceTextThreshold(rule SourceTextRule) (sourceTextThreshold, error) {
	var threshold sourceTextThreshold
	if err := json.Unmarshal(rule.Threshold, &threshold); err != nil {
		return threshold, fmt.Errorf("decode source rule %q threshold: %w", rule.ID, err)
	}
	return threshold, nil
}

func sourceRuleMatches(rule SourceTextRule, threshold sourceTextThreshold, source []byte, extension string) ([]sourceMatch, error) {
	source = maskSourceComments(source, extension)
	compile := func(expression string) (*regexp.Regexp, error) {
		pattern, err := regexp.Compile(expression)
		if err != nil {
			return nil, fmt.Errorf("source rule %q has invalid pattern: %w", rule.ID, err)
		}
		return pattern, nil
	}
	patternMatches := func(expression string) ([]sourceMatch, error) {
		pattern, err := compile(expression)
		if err != nil {
			return nil, err
		}
		indices := pattern.FindAllIndex(source, -1)
		matches := make([]sourceMatch, 0, len(indices))
		for _, index := range indices {
			matches = append(matches, sourceMatch{offset: index[0], text: string(source[index[0]:index[1]])})
		}
		return matches, nil
	}
	switch threshold.Operation {
	case "forbid-pattern":
		return patternMatches(threshold.Pattern)
	case "hover-media":
		selector, err := compile(threshold.SelectorPattern)
		if err != nil {
			return nil, err
		}
		media, err := compile(threshold.MediaPattern)
		if err != nil {
			return nil, err
		}
		return cssHoverMediaViolations(source, selector, media), nil
	case "require-pattern-for-trigger":
		trigger, err := compile(threshold.TriggerPattern)
		if err != nil {
			return nil, err
		}
		required, err := compile(threshold.RequiredPattern)
		if err != nil {
			return nil, err
		}
		if match := trigger.FindIndex(source); match != nil && !required.Match(source) {
			return []sourceMatch{{offset: match[0], text: string(source[match[0]:match[1]])}}, nil
		}
		return nil, nil
	case "generic-copy":
		return genericCopyMatches(source, threshold.Phrases), nil
	default:
		return nil, fmt.Errorf("source rule %q uses unsupported operation %q", rule.ID, threshold.Operation)
	}
}

func cssHoverMediaViolations(source []byte, selector, media *regexp.Regexp) []sourceMatch {
	var stack []string
	var matches []sourceMatch
	start := 0
	for index, character := range source {
		switch character {
		case '{':
			header := strings.TrimSpace(string(source[start:index]))
			if selector.MatchString(header) {
				insideAllowedMedia := false
				for _, parent := range stack {
					if media.MatchString(parent) {
						insideAllowedMedia = true
						break
					}
				}
				if !insideAllowedMedia {
					location := selector.FindIndex([]byte(header))
					offset := start
					if location != nil {
						offset += location[0]
					}
					matches = append(matches, sourceMatch{offset: offset, text: header})
				}
			}
			stack = append(stack, header)
			start = index + 1
		case '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			start = index + 1
		}
	}
	return matches
}

func genericCopyMatches(source []byte, phrases []string) []sourceMatch {
	var texts []sourceMatch
	for _, match := range sourceQuotedText.FindAllIndex(source, -1) {
		if match[1]-match[0] < 2 {
			continue
		}
		text := strings.TrimSpace(string(source[match[0]+1 : match[1]-1]))
		if text != "" {
			texts = append(texts, sourceMatch{offset: match[0] + 1, text: text})
		}
	}
	for _, match := range sourceJSXText.FindAllSubmatchIndex(source, -1) {
		group := match[2:4]
		if group[0] >= 0 {
			text := strings.TrimSpace(string(source[group[0]:group[1]]))
			if text != "" {
				texts = append(texts, sourceMatch{offset: group[0], text: text})
			}
		}
	}
	var matches []sourceMatch
	for _, text := range texts {
		for _, phrase := range phrases {
			if strings.EqualFold(text.text, phrase) {
				matches = append(matches, sourceMatch{offset: text.offset, text: text.text})
				break
			}
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].offset < matches[j].offset })
	return matches
}

func maskSourceComments(source []byte, extension string) []byte {
	if strings.EqualFold(extension, ".css") {
		return sourceCSSComment.ReplaceAllFunc(source, func(comment []byte) []byte {
			masked := append([]byte(nil), comment...)
			for index, value := range masked {
				if value != '\n' && value != '\r' {
					masked[index] = ' '
				}
			}
			return masked
		})
	}
	masked := append([]byte(nil), source...)
	const (
		code = iota
		singleQuoted
		doubleQuoted
		templateQuoted
		lineComment
		blockComment
	)
	state := code
	for index := 0; index < len(source); index++ {
		switch state {
		case code:
			if source[index] == '\'' {
				state = singleQuoted
			} else if source[index] == '"' {
				state = doubleQuoted
			} else if source[index] == '`' {
				state = templateQuoted
			} else if index+1 < len(source) && source[index] == '/' && source[index+1] == '/' {
				state = lineComment
				masked[index], masked[index+1] = ' ', ' '
				index++
			} else if index+1 < len(source) && source[index] == '/' && source[index+1] == '*' {
				state = blockComment
				masked[index], masked[index+1] = ' ', ' '
				index++
			}
		case singleQuoted, doubleQuoted, templateQuoted:
			quote := byte('\'')
			if state == doubleQuoted {
				quote = '"'
			} else if state == templateQuoted {
				quote = '`'
			}
			if source[index] == '\\' {
				index++
			} else if source[index] == quote {
				state = code
			}
		case lineComment:
			if source[index] == '\n' || source[index] == '\r' {
				state = code
			} else {
				masked[index] = ' '
			}
		case blockComment:
			if index+1 < len(source) && source[index] == '*' && source[index+1] == '/' {
				masked[index], masked[index+1] = ' ', ' '
				index++
				state = code
			} else if source[index] != '\n' && source[index] != '\r' {
				masked[index] = ' '
			}
		}
	}
	return masked
}

func activeSourceRuleFiles(scope Scope) ([]string, error) {
	sources, err := activeLibrarySources(scope)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(sources))
	var paths []string
	add := func(path string) {
		path = filepath.Clean(path)
		if seen[path] || isStorySource(path) || isTestSource(path) {
			return
		}
		extension := strings.ToLower(filepath.Ext(path))
		if extension != ".ts" && extension != ".tsx" && extension != ".css" {
			return
		}
		if sourceInScope(scope.Root, path, scope) {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	for _, path := range sources {
		add(path)
		versionDir := filepath.Dir(path)
		styles, err := librarywalk.Glob(filepath.Join(versionDir, "*.css"))
		if err != nil {
			return nil, err
		}
		for _, style := range styles {
			add(style)
		}
	}
	if scope.Set.Files != nil {
		for _, path := range scope.Set.Files {
			add(path)
		}
	}
	sort.Strings(paths)
	return paths, nil
}
