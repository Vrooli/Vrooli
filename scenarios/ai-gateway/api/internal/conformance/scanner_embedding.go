package conformance

import (
	"fmt"
	"regexp"
	"strings"

	conformancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/conformance"
)

// Check the declaration that persists vectors. An inventory, index name,
// migration receipt or count of vectors says nothing about the stored values.
var (
	tableStart      = regexp.MustCompile(`\bcreate\s+(?:(?:temp|temporary|unlogged)\s+)?table\s+(?:if\s+not\s+exists\s+)?(?:[a-z_0-9]+\.)?["` + "\x60" + `\[]?([a-z_][a-z_0-9]*)`)
	columnTokens    = regexp.MustCompile(`--.*|/\*|\*/|'(?:''|[^'])*'|"[^"]*"|[a-z_][a-z_0-9]*|[(),;]`)
	vectorColumn    = regexp.MustCompile(`(^|_)(vec|vectors?|embeddings?)(_(blob|json|data|bytes|values))?$`)
	vectorType      = regexp.MustCompile(`^(blob|bytea|text|jsonb?|float[0-9]*|double|real|array|binary|varbinary)$`)
	collectionWrite = regexp.MustCompile(`\b(?:create|ensure|upsert|recreate)_?(?:vector_?)?collection\s*\(`)
)

// Keep only column names and types across lines. Parentheses in type widths,
// checks and defaults must not terminate the enclosing CREATE TABLE.
type embeddingStorageScan struct {
	table       string
	line, depth int
	comment     bool
	column      string
	typed       bool
	vector      bool
	fields      map[string]bool
}

func (s *embeddingStorageScan) scan(path string, line int, text string) []*conformancev1.ConformanceFinding {
	var findings []*conformancev1.ConformanceFinding
	if s.table == "" && !s.comment && (strings.Contains(text, "embedding") || strings.Contains(text, "vector")) &&
		collectionWrite.MatchString(text) && !strings.HasPrefix(strings.TrimSpace(text), "//") {
		if !strings.Contains(text, "recipe") && !strings.Contains(text, "metadata") {
			findings = append(findings, embeddingFinding(path, line, "Vector collection creation has no visible embedding recipe or metadata."))
		}
	}
	for len(text) > 0 {
		if s.comment {
			_, tail, ok := strings.Cut(text, "*/")
			if !ok {
				break
			}
			s.comment = false
			text = tail
			continue
		}
		if s.table == "" {
			if i := strings.Index(text, "/*"); i >= 0 && strings.TrimSpace(text[:i]) == "" {
				s.comment = true
				text = text[i+2:]
				continue
			}
			if !strings.Contains(text, "create") {
				break
			}
			match := tableStart.FindStringSubmatchIndex(text)
			if match == nil || strings.Contains(text[:match[0]], "--") || strings.HasPrefix(strings.TrimSpace(text), "//") {
				break
			}
			*s = embeddingStorageScan{table: text[match[2]:match[3]], line: line, fields: map[string]bool{}}
			text = text[match[1]:]
		}
		loc := columnTokens.FindStringIndex(text)
		if loc == nil {
			break
		}
		token := text[loc[0]:loc[1]]
		text = text[loc[1]:]
		switch token {
		case "/*":
			s.comment = true
		case ";":
			*s = embeddingStorageScan{}
		case "(":
			s.depth++
		case ")":
			s.depth--
			if s.depth <= 0 {
				if s.vector {
					if missing := s.missing(); len(missing) > 0 {
						findings = append(findings, embeddingFinding(path, s.line, fmt.Sprintf("Vector storage in %s lacks visible %s.", s.table, strings.Join(missing, ", "))))
					}
				}
				*s = embeddingStorageScan{}
			}
		case ",":
			if s.depth == 1 {
				s.column = ""
				s.typed = false
			}
		default:
			if s.depth != 1 || s.typed || strings.HasPrefix(token, "--") || strings.HasPrefix(token, "'") {
				continue
			}
			token = strings.Trim(token, "\"")
			if s.column == "" {
				s.column = token
				continue
			}
			s.typed = true
			s.fields[s.column] = true
			if token == "vector" || token == "halfvec" || token == "sparsevec" || (vectorColumn.MatchString(s.column) && vectorType.MatchString(token)) {
				s.vector = true
			}
		}
	}
	return findings
}

func (s *embeddingStorageScan) missing() []string {
	var missing []string
	for _, aliases := range [][]string{
		{"role", "embedding_role"}, {"model", "model_name", "embedding_model", "model_id"},
		{"dimensions", "dimension", "embedding_dim", "vector_dim"},
		{"content_version", "content_hash", "text_hash", "corpus_version", "source_version"},
		{"retarget_strategy", "migration", "migration_status", "retarget_status"},
	} {
		found := false
		for _, name := range aliases {
			found = found || s.fields[name]
		}
		if !found {
			missing = append(missing, aliases[0])
		}
	}
	return missing
}

func embeddingFinding(path string, line int, message string) *conformancev1.ConformanceFinding {
	return conformanceFinding("ai.embedding_metadata_missing", "high", fmt.Sprintf("%s:%d", path, line), message,
		"Verify the linked recipe and migration policy or persist embedding role, resolved model, dimensions, content version and retarget strategy beside vectors.")
}
