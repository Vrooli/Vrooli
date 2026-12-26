package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
	byID map[string]ServingRouteContract
	raw  []byte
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
	byID := make(map[string]ServingRouteContract, len(data.Routes))
	for _, route := range data.Routes {
		byID[route.RouteID] = route
	}
	return ServingRoutes{byID: byID, raw: ServingRoutesJSON()}, nil
}

// DefaultServingRoutes returns the embedded contracts and panics when the
// checked-in data violates the serving contract (a build-time defect).
func DefaultServingRoutes() ServingRoutes {
	routes, err := LoadServingRoutes()
	if err != nil {
		panic(err)
	}
	return routes
}

// Resolve returns the executable contract for a measured route id.
func (s ServingRoutes) Resolve(routeID string) (ServingRouteContract, bool) {
	if s.byID == nil {
		return ServingRouteContract{}, false
	}
	contract, ok := s.byID[strings.TrimSpace(routeID)]
	return contract, ok
}

// List returns the declared contracts in file order.
func (s ServingRoutes) List() []ServingRouteContract {
	if len(s.raw) == 0 {
		return nil
	}
	data, err := ParseServingRoutes(s.raw)
	if err != nil {
		return nil
	}
	return data.Routes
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
				value = replaceLiteral(value, entry.From, entry.To)
			}
		}
	}
	return strings.TrimSpace(value)
}

var whitespaceRun = regexp.MustCompile(`\s+`)

func applyCleanup(text string) string {
	value := whitespaceRun.ReplaceAllString(text, " ")
	// Join digit . whitespace digit without consuming the shared digit, so
	// chained version fragments such as "2. 4. 1" collapse like the Python
	// materializer's lookaround replacement.
	b := []byte(value)
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if !isASCIIDigit(b[i]) {
			continue
		}
		for i+3 < len(b) && b[i+1] == '.' && b[i+2] == ' ' && isASCIIDigit(b[i+3]) {
			out = append(out, '.', b[i+3])
			i += 3
		}
	}
	return strings.TrimSpace(string(out))
}

func replaceLiteral(text, from, to string) string {
	if from == "" {
		return text
	}
	needle := strings.ToLower(from)
	lowerText := strings.ToLower(text)
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); {
		idx := strings.Index(lowerText[i:], needle)
		if idx < 0 {
			out.WriteString(text[i:])
			break
		}
		start := i + idx
		end := start + len(needle)
		beforeOK := start == 0 || !isASCIIAlnum(text[start-1])
		afterOK := end == len(text) || !isASCIIAlnum(text[end])
		if beforeOK && afterOK {
			out.WriteString(text[i:start])
			out.WriteString(to)
			i = end
			continue
		}
		// Not a token-boundary match: keep one byte and continue searching.
		out.WriteByte(text[i])
		i++
	}
	return out.String()
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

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
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
