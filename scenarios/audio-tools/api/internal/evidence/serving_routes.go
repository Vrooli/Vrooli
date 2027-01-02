package evidence

import (
	"audio-tools/internal/text/normalizer"

	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// ServingRouteContract is one executable plan for a measured route id. A
// direct model route needs no contract; a kept post-processor version (such as
// a curated dictionary) declares its base STT model and ordered transforms here
// so the live request path can serve the route the checked rule selected
// instead of recording an unservable fallback.
type ServingRouteContract struct {
	RouteID             string            `json:"route_id"`
	Version             string            `json:"version"`
	Job                 Job               `json:"job"`
	BaseModel           string            `json:"base_model"`
	Transforms          []string          `json:"transforms"`
	Dictionary          []DictionaryEntry `json:"dictionary,omitempty"`
	DictionarySHA256    string            `json:"dictionary_sha256,omitempty"`
	SourceDictionarySHA string            `json:"source_dictionary_sha256,omitempty"`
	SourceVersionSHA256 string            `json:"source_version_sha256,omitempty"`
	Deliverable         string            `json:"deliverable,omitempty"`

	// Read-only after preparation. Keep order and replacements in Dictionary
	// so edits to a resolved contract always use its current values.
	patterns map[string]*regexp.Regexp
}

// DictionaryEntry is one ordered literal correction. Entries are stored in
// application order (longest source first) so Go and the improve skill's
// Python materializer apply the same sequence with no map-order drift.
type DictionaryEntry struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ServingRouteData is the data-only serving route contract file.
type ServingRouteData struct {
	Schema string                 `json:"schema"`
	Notes  string                 `json:"notes,omitempty"`
	Routes []ServingRouteContract `json:"routes"`
}

// ServingRoutes is the validated, indexed serving contract data.
type ServingRoutes struct {
	byID  map[string]ServingRouteContract
	order []string
}

// ServingRoutesJSON returns a copy of the embedded serving route bytes.
func ServingRoutesJSON() []byte { return append([]byte(nil), servingRoutesJSON...) }

// ServingRoutesSHA256 returns the digest of the embedded serving route data.
func ServingRoutesSHA256() string {
	sum := sha256.Sum256(servingRoutesJSON)
	return hex.EncodeToString(sum[:])
}

// ParseServingRoutes decodes serving route JSON without policy checks.
func ParseServingRoutes(raw []byte) (ServingRouteData, error) {
	var data ServingRouteData
	if err := json.Unmarshal(raw, &data); err != nil {
		return ServingRouteData{}, fmt.Errorf("parse serving routes: %w", err)
	}
	return data, nil
}

// VerifyServingRouteBytes enforces the executable plan contract: known
// transforms, non-empty base model, unambiguous dictionary entries and a
// recomputed dictionary digest. An invalid contract fails closed at load.
func VerifyServingRouteBytes(raw []byte) error {
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return fmt.Errorf("serving routes are not valid JSON: %w", err)
	}
	data, err := ParseServingRoutes(raw)
	if err != nil {
		return err
	}
	if data.Schema != "audio-tools.serving-routes/v1" {
		return fmt.Errorf("unexpected serving routes schema %q", data.Schema)
	}
	seen := map[string]bool{}
	for _, route := range data.Routes {
		if strings.TrimSpace(route.RouteID) == "" || strings.TrimSpace(route.Version) == "" {
			return errors.New("serving route requires route_id and version")
		}
		if seen[route.RouteID] {
			return fmt.Errorf("duplicate serving route %q", route.RouteID)
		}
		seen[route.RouteID] = true
		if strings.TrimSpace(route.BaseModel) == "" {
			return fmt.Errorf("serving route %q requires a base model", route.RouteID)
		}
		if route.Job == "" {
			return fmt.Errorf("serving route %q requires a job", route.RouteID)
		}
		if len(route.Transforms) == 0 {
			return fmt.Errorf("serving route %q requires at least one transform", route.RouteID)
		}
		needsDictionary := false
		for _, transform := range route.Transforms {
			switch transform {
			case "cleanup", "dictionary":
				if transform == "dictionary" {
					needsDictionary = true
				}
			default:
				return fmt.Errorf("serving route %q has unknown transform %q", route.RouteID, transform)
			}
		}
		if needsDictionary && len(route.Dictionary) == 0 {
			return fmt.Errorf("serving route %q declares dictionary transform with no entries", route.RouteID)
		}
		folded := map[string]string{}
		for _, entry := range route.Dictionary {
			if strings.TrimSpace(entry.From) == "" || strings.TrimSpace(entry.To) == "" {
				return fmt.Errorf("serving route %q dictionary entries require from and to", route.RouteID)
			}
			lower := strings.ToLower(entry.From)
			if prior, ok := folded[lower]; ok && prior != entry.To {
				return fmt.Errorf("serving route %q has conflicting case-insensitive dictionary source %q", route.RouteID, entry.From)
			}
			folded[lower] = entry.To
		}
		if len(route.Dictionary) > 0 && route.DictionarySHA256 != "" {
			if canonicalDictionarySHA(route.Dictionary) != route.DictionarySHA256 {
				return fmt.Errorf("serving route %q dictionary digest mismatch", route.RouteID)
			}
		}
	}
	return nil
}

// LoadServingRoutes parses and verifies the embedded serving route data.
func LoadServingRoutes() (ServingRoutes, error) {
	if err := VerifyServingRouteBytes(servingRoutesJSON); err != nil {
		return ServingRoutes{}, err
	}
	data, err := ParseServingRoutes(servingRoutesJSON)
	if err != nil {
		return ServingRoutes{}, err
	}
	routes := ServingRoutes{byID: make(map[string]ServingRouteContract, len(data.Routes))}
	for _, route := range data.Routes {
		routes.byID[route.RouteID] = route.prepared()
		routes.order = append(routes.order, route.RouteID)
	}
	return routes, nil
}

var embeddedServingRoutes = sync.OnceValue(func() ServingRoutes {
	routes, err := LoadServingRoutes()
	if err != nil {
		panic(err)
	}
	return routes
})

// DefaultServingRoutes shares the verified embedded index across requests.
// Invalid checked-in data is a build-time defect and causes a panic.
func DefaultServingRoutes() ServingRoutes { return embeddedServingRoutes() }

func (c ServingRouteContract) clone() ServingRouteContract {
	c.Transforms = slices.Clone(c.Transforms)
	c.Dictionary = slices.Clone(c.Dictionary)
	return c
}

// Resolve returns the executable contract for a measured route id.
func (s ServingRoutes) Resolve(routeID string) (ServingRouteContract, bool) {
	contract, ok := s.byID[strings.TrimSpace(routeID)]
	return contract.clone(), ok
}

// List returns the declared contracts in file order.
func (s ServingRoutes) List() []ServingRouteContract {
	var routes []ServingRouteContract
	for _, id := range s.order {
		routes = append(routes, s.byID[id].clone())
	}
	return routes
}

// ValidateForJob reports whether the contract may serve the requested job.
func (c ServingRouteContract) ValidateForJob(job Job) error {
	if c.Job != job {
		return fmt.Errorf("route %s (%s) is declared for job %s, not %s", c.RouteID, c.Version, c.Job, job)
	}
	if strings.TrimSpace(c.BaseModel) == "" {
		return fmt.Errorf("route %s has no base model", c.RouteID)
	}
	return nil
}

func (c ServingRouteContract) prepared() ServingRouteContract {
	if c.patterns == nil && slices.Contains(c.Transforms, "dictionary") {
		c.patterns = make(map[string]*regexp.Regexp, len(c.Dictionary))
		for _, entry := range c.Dictionary {
			c.patterns[entry.From] = c.literalPattern(entry.From)
		}
	}
	return c
}

// ApplyBatch transforms texts in place, compiling an experimental dictionary
// once for the batch without retaining candidate data between experiments.
func (c ServingRouteContract) ApplyBatch(texts []string) {
	c = c.prepared()
	for i, text := range texts {
		texts[i] = c.Apply(text)
	}
}

// Apply runs the contract's declared transforms in order over raw transcript
// text. It mirrors the improve materializer semantics exactly so a take
// measured offline is what the live request path serves.
func (c ServingRouteContract) Apply(text string) string {
	value := text
	for _, transform := range c.Transforms {
		switch transform {
		case "cleanup":
			value = applyCleanup(value)
		case "dictionary":
			for _, entry := range c.Dictionary {
				value = replaceLiteral(value, c.literalPattern(entry.From), entry.To)
			}
		}
	}
	return strings.TrimSpace(value)
}

var wrappedVersion = regexp.MustCompile(`(?i)\bversion [0-9]+\. +[0-9]+\. ?[0-9]+\b`)

// Keep sentence-ending numbers separate unless an explicit version
// cue and a multi-part version identify a wrapped token.
func applyCleanup(text string) string {
	return wrappedVersion.ReplaceAllStringFunc(normalizer.Transcript(text), func(fragment string) string {
		return strings.ReplaceAll(fragment, ". ", ".")
	})
}

func wordPart(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
}

func (c *ServingRouteContract) literalPattern(from string) *regexp.Regexp {
	if pattern := c.patterns[from]; pattern != nil || from == "" {
		return pattern
	}
	// Match on the original UTF-8 bytes. Case conversion can change offsets.
	return regexp.MustCompile("(?i)" + regexp.QuoteMeta(from))
}

func replaceLiteral(text string, pattern *regexp.Regexp, to string) string {
	if pattern == nil {
		return text
	}
	var out strings.Builder
	last := 0
	for _, match := range pattern.FindAllStringIndex(text, -1) {
		start, end := match[0], match[1]
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if wordPart(before) || wordPart(after) {
			continue
		}
		out.WriteString(text[last:start])
		out.WriteString(to)
		last = end
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

func canonicalDictionarySHA(entries []DictionaryEntry) string {
	// The canonical form is the compact JSON array of entries in order.
	raw, err := json.Marshal(entries)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// SHA256 binds a measured post-processor to the full serving contract,
// including the ordered transforms, dictionary and base model.
func (c ServingRouteContract) SHA256() string {
	// Invalidate takes measured before structure-preserving cleanup and
	// Unicode dictionary boundaries, even when the dictionary is unchanged.
	raw, _ := json.Marshal(struct {
		Revision string
		Contract ServingRouteContract
	}{"writing-v3", c})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
