package stateformat

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// CanonicalDDL reduces a SQL schema to the only thing a reader depends on:
// the statements themselves. Layout, comments and block spacing do not
// participate, so reformatting or documenting a schema keeps its digest, while
// adding, removing or retyping a column changes it.
//
// Two stores' schemas must never be compared through different rules, so both
// SQL-backed stores use this one function rather than each carrying a copy.
func CanonicalDDL(ddl string) string {
	return strings.Join(strings.Fields(stripSQLComments(ddl)), " ")
}

// DigestDDL is the canonical digest of a SQL schema.
func DigestDDL(ddl string) string {
	sum := sha256.Sum256([]byte(CanonicalDDL(ddl)))
	return hex.EncodeToString(sum[:])
}

// stripSQLComments removes line and block comments that are outside quoted
// literals. A "--" inside a string value is data, not a comment.
func stripSQLComments(ddl string) string {
	var out strings.Builder
	out.Grow(len(ddl))
	quoted := false
	for i := 0; i < len(ddl); i++ {
		c := ddl[i]
		if quoted {
			out.WriteByte(c)
			if c == '\'' {
				quoted = false
			}
			continue
		}
		if c == '\'' {
			quoted = true
			out.WriteByte(c)
			continue
		}
		if c == '-' && i+1 < len(ddl) && ddl[i+1] == '-' {
			for i < len(ddl) && ddl[i] != '\n' {
				i++
			}
			out.WriteByte('\n')
			continue
		}
		if c == '/' && i+1 < len(ddl) && ddl[i+1] == '*' {
			i += 2
			for i+1 < len(ddl) && !(ddl[i] == '*' && ddl[i+1] == '/') {
				i++
			}
			i++
			out.WriteByte(' ')
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}
