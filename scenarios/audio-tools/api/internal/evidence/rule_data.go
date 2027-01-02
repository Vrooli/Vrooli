package evidence

import _ "embed"

//go:embed rule.json
var ruleJSON []byte

// RuleJSON returns a copy of the checked-in data-only selection rule bytes.
func RuleJSON() []byte { return append([]byte(nil), ruleJSON...) }
