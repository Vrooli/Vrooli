package rehearsals

import "encoding/json"

// Inspection deliberately contains no supplied strings. Values, expressions,
// names, URLs and arbitrary keys can all carry private information.
type Inspection struct {
	Supported       bool   `json:"supported_shape"`
	Workflows       int    `json:"workflows"`
	Nodes           int    `json:"nodes"`
	SensitiveFields uint32 `json:"sensitive_fields"`
	ReviewPairs     int    `json:"review_pairs"`
}

// InspectExport counts fields matching the importer's rules without running
// nodes. A zero count does not certify that the source is safe to share.
func InspectExport(data []byte) Inspection {
	var doc map[string]any
	if len(data) > maxWorkflowBytes || json.Unmarshal(data, &doc) != nil || doc == nil {
		return Inspection{}
	}
	root := doc
	if nested, ok := doc["workflow"].(map[string]any); ok {
		root = nested
	}
	docs, err := unpackWorkflowDocs(root)
	if err != nil {
		return Inspection{}
	}
	result := Inspection{Supported: true, Workflows: len(docs)}
	for _, w := range docs {
		if len(w.Nodes) == 0 {
			return Inspection{}
		}
		for _, node := range w.Nodes {
			obj, ok := node.(map[string]any)
			if !ok {
				return Inspection{}
			}
			if typ, _ := obj["type"].(string); typ == "" {
				return Inspection{}
			}
			result.Nodes++
		}
	}
	result.ReviewPairs = countNamedSecrets(doc)
	result.SensitiveFields = sanitize(doc)
	return result
}

// A header's sensitivity can be declared by its name rather than its JSON key.
func countNamedSecrets(v any) int {
	n := 0
	switch obj := v.(type) {
	case []any:
		for _, child := range obj {
			n += countNamedSecrets(child)
		}
	case map[string]any:
		if name, _ := obj["name"].(string); secretKey(name) && nonEmpty(obj["value"]) {
			n++
		}
		for _, child := range obj {
			n += countNamedSecrets(child)
		}
	}
	return n
}
