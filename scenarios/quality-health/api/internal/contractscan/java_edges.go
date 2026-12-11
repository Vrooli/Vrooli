package contractscan

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// javaToken is produced by the deliberately small Java lexer below. We only
// need lexical structure for the catalog-to-WebView flow; parsing Android's
// whole language here would add a parser dependency without improving target
// certainty.
type javaToken struct {
	text string
	line int
	col  int
}

type javaNavigationFlow struct {
	resolverIndex int
	sinkIndex     int
}

// ExtractJavaBoundaryEdges records Portal's dynamic application navigation.
// It recognizes the production flow that submits a selected scenario identity
// to ResolveApplication and opens the returned URL in a WebView. Portal's own
// catalog/NSD requests and Device Control's Android service calls are local
// control traffic and do not become scenario edges.
func ExtractJavaBoundaryEdges(root string) ([]Edge, error) {
	base := filepath.Join(root, "scenarios")
	var edges []Edge
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if skipBoundaryDir(entry.Name()) || skipBoundaryPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ToLower(filepath.Ext(path)) != ".java" || strings.HasSuffix(strings.ToLower(path), "_test.java") || strings.Contains(filepath.ToSlash(path), "/verification/") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		caller := scenarioForPath(rel)
		if caller == "" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tokens := lexJava(string(data))
		for i := 0; i < len(tokens); i++ {
			if tokens[i].text != "openApplication" || i == 0 || tokens[i-1].text != "void" || i+1 >= len(tokens) || tokens[i+1].text != "(" {
				continue
			}
			openParen := i + 1
			closeParen := matchingJavaToken(tokens, openParen, "(", ")")
			if closeParen < 0 {
				continue
			}
			body := closeParen + 1
			for body < len(tokens) && tokens[body].text != "{" && tokens[body].text != ";" {
				body++
			}
			if body == len(tokens) || tokens[body].text != "{" {
				continue
			}
			end := matchingJavaToken(tokens, body, "{", "}")
			if end < 0 {
				continue
			}
			identityParameter := javaMethodIdentityParameter(tokens, openParen, closeParen)
			if identityParameter == "" {
				continue
			}
			flow := javaCatalogNavigationFlow(tokens[body+1:end], identityParameter)
			if flow.resolverIndex < 0 || flow.sinkIndex < 0 {
				continue
			}
			// Attribute the edge to the sink, while preserving the resolver
			// callsite as provenance. Both locations remain stable source IDs.
			pos := tokens[body+1+flow.sinkIndex]
			id := boundaryID(rel, pos.line, pos.col)
			resolverPos := tokens[body+1+flow.resolverIndex]
			resolverID := boundaryID(rel, resolverPos.line, resolverPos.col)
			edges = append(edges, Edge{
				ID: id, Provenance: "dynamic scenario identity from ResolveApplication at " + resolverID,
				Caller: caller, Target: "unknown", TargetKind: "dynamic", AddressingMode: "scenario-catalog-resolver",
				Contract: "unknown", Schema: "unknown", Transport: "webview", Authentication: "unknown",
				Dependency: "unknown", DependencyMode: "unknown", ManifestDependencyMode: "unknown",
				RecoveryPolicy: "unknown", Disposition: "unreviewed",
			})
			i = end
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}

func javaCatalogNavigationFlow(tokens []javaToken, identityParameter string) javaNavigationFlow {
	flow := javaNavigationFlow{resolverIndex: -1, sinkIndex: -1}
	urlRead := -1
	addressAssignment := -1
	address := ""
	openWeb := -1
	for i := 0; i < len(tokens); i++ {
		if tokens[i].text == "getString" && i+2 < len(tokens) && tokens[i+1].text == "(" && tokens[i+2].text == `"url"` {
			urlRead = i
			// The assignment's identifier is immediately before '='.
			for j := i - 1; j >= 1 && tokens[j].text != ";"; j-- {
				if tokens[j].text == "=" && isJavaIdentifier(tokens[j-1].text) {
					address = tokens[j-1].text
					addressAssignment = j
					break
				}
			}
		}
		if tokens[i].text == "openWeb" && i+2 < len(tokens) && tokens[i+1].text == "(" {
			openWeb = i
		}
	}
	if urlRead < 0 || openWeb <= urlRead || address == "" || addressAssignment < 0 {
		return flow
	}
	// Find the resolver call inside the address assignment and verify its exact
	// request argument and chained URL response accessor.
	resolver, requestVar := javaResolveApplicationResponse(tokens, addressAssignment, urlRead)
	if resolver < 0 || requestVar == "" {
		return flow
	}
	putIndex := javaRequestScenarioPut(tokens, resolver, requestVar, identityParameter)
	if putIndex < 0 || !javaFreshRequestForFlow(tokens, requestVar, identityParameter, putIndex, resolver) {
		return flow
	}
	if tokens[openWeb+2].text != address || openWeb+3 >= len(tokens) || tokens[openWeb+3].text != "," {
		return flow
	}
	if javaIdentifierReassigned(tokens, address, urlRead+1, openWeb) {
		return flow
	}
	flow.resolverIndex = resolver
	flow.sinkIndex = openWeb
	return flow
}

func javaResolveApplicationResponse(tokens []javaToken, assignment, urlRead int) (int, string) {
	for i := assignment + 1; i+5 < urlRead; i++ {
		if tokens[i].text != "rpc" || tokens[i+1].text != "(" || tokens[i+2].text != `"ResolveApplication"` || tokens[i+3].text != "," || !isJavaIdentifier(tokens[i+4].text) || tokens[i+5].text != ")" {
			continue
		}
		if i+10 >= len(tokens) {
			continue
		}
		if tokens[i+6].text != "." || tokens[i+7].text != "getString" || tokens[i+8].text != "(" || tokens[i+9].text != `"url"` || tokens[i+10].text != ")" {
			continue
		}
		if i+7 == urlRead {
			return i, tokens[i+4].text
		}
	}
	return -1, ""
}

func javaRequestScenarioPut(tokens []javaToken, resolver int, requestVar, identityParameter string) int {
	scopes := javaTokenBraceScopes(tokens)
	match := -1
	for i := 2; i+5 < resolver; i++ {
		if tokens[i].text != "put" || tokens[i-1].text != "." || tokens[i-2].text != requestVar ||
			tokens[i+1].text != "(" || tokens[i+2].text != `"scenario"` || tokens[i+3].text != "," || tokens[i+5].text != ")" {
			continue
		}
		if i < 3 || !oneOf(tokens[i-3].text, ";", "{", "}") {
			return -1
		}
		if match >= 0 || tokens[i+4].text != identityParameter || scopes[i] != scopes[resolver] {
			return -1
		}
		match = i
	}
	return match
}

func javaFreshRequestForFlow(tokens []javaToken, requestVar, identityParameter string, putIndex, resolver int) bool {
	scopes := javaTokenBraceScopes(tokens)
	declaration := -1
	for i := 0; i+5 < putIndex; i++ {
		if tokens[i].text == requestVar && tokens[i+1].text == "=" && tokens[i+2].text == "new" && tokens[i+3].text == "JSONObject" && tokens[i+4].text == "(" && tokens[i+5].text == ")" && scopes[i] == scopes[putIndex] {
			declaration = i
		}
	}
	if declaration < 0 || scopes[declaration] != scopes[resolver] || javaIdentifierReassigned(tokens, identityParameter, 0, putIndex) {
		return false
	}
	return javaRequestUsesAreClosed(tokens, requestVar, declaration, putIndex, resolver)
}

func javaRequestUsesAreClosed(tokens []javaToken, requestVar string, declaration, putIndex, resolver int) bool {
	for i := declaration + 1; i < resolver; i++ {
		if tokens[i].text != requestVar {
			continue
		}
		if i == putIndex-2 {
			continue
		}
		// Portal adds only this known non-target option after selecting the
		// scenario. Reject other reads/escapes/mutations of the mutable object.
		if i > putIndex && i+7 < resolver && oneOf(tokens[i-1].text, ";", "{", "}") && tokens[i+1].text == "." && tokens[i+2].text == "put" && tokens[i+3].text == "(" &&
			tokens[i+4].text == `"useGateway"` && tokens[i+5].text == "," && tokens[i+6].text == "true" && tokens[i+7].text == ")" {
			i += 7
			continue
		}
		return false
	}
	return true
}

func javaIdentifierReassigned(tokens []javaToken, identifier string, start, end int) bool {
	if start < 0 {
		start = 0
	}
	if end > len(tokens) {
		end = len(tokens)
	}
	for i := start; i < end; i++ {
		if tokens[i].text != identifier {
			continue
		}
		if i+1 < end && isJavaAssignmentOperator(tokens[i+1].text) {
			return true
		}
		if i > start && (tokens[i-1].text == "++" || tokens[i-1].text == "--") {
			return true
		}
	}
	return false
}

func isJavaAssignmentOperator(operator string) bool {
	return oneOf(operator, "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=", ">>>=") || operator == "++" || operator == "--"
}

func javaTokenBraceScopes(tokens []javaToken) []int {
	scopes := make([]int, len(tokens))
	stack := make([]int, 0, 8)
	for i, token := range tokens {
		if token.text == "}" && len(stack) > 0 {
			stack = stack[:len(stack)-1]
		}
		scope := 0
		if len(stack) > 0 {
			scope = stack[len(stack)-1]
		}
		scopes[i] = scope
		if token.text == "{" {
			stack = append(stack, i+1)
		}
	}
	return scopes
}

func javaMethodIdentityParameter(tokens []javaToken, openParen, closeParen int) string {
	if closeParen-openParen != 3 || tokens[openParen+1].text != "String" || !isJavaIdentifier(tokens[openParen+2].text) {
		return ""
	}
	return tokens[openParen+2].text
}

func lexJava(source string) []javaToken {
	var out []javaToken
	line, col := 1, 1
	for i := 0; i < len(source); {
		c := source[i]
		if c == '\n' {
			i++
			line++
			col = 1
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' || c == '\f' {
			i++
			col++
			continue
		}
		if i+1 < len(source) && c == '/' && source[i+1] == '/' {
			for i < len(source) && source[i] != '\n' {
				i++
				col++
			}
			continue
		}
		if i+1 < len(source) && c == '/' && source[i+1] == '*' {
			i += 2
			col += 2
			for i < len(source) {
				if i+1 < len(source) && source[i] == '*' && source[i+1] == '/' {
					i += 2
					col += 2
					break
				}
				if source[i] == '\n' {
					i++
					line++
					col = 1
				} else {
					i++
					col++
				}
			}
			continue
		}
		startLine, startCol := line, col
		// Java text blocks are string literals too. Skip their contents as a
		// unit so source examples that resemble boundary code cannot become
		// executable tokens in the lightweight scanner.
		if c == '"' && i+2 < len(source) && source[i+1] == '"' && source[i+2] == '"' {
			i += 3
			col += 3
			for i < len(source) {
				if source[i] == '\\' && i+1 < len(source) {
					if source[i+1] == '\n' {
						i += 2
						line++
						col = 1
					} else {
						i += 2
						col += 2
					}
					continue
				}
				if i+2 < len(source) && source[i] == '"' && source[i+1] == '"' && source[i+2] == '"' {
					i += 3
					col += 3
					break
				}
				if source[i] == '\n' {
					i++
					line++
					col = 1
				} else {
					i++
					col++
				}
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote := c
			i++
			col++
			start := i
			for i < len(source) && source[i] != quote {
				if source[i] == '\\' && i+1 < len(source) {
					i += 2
					col += 2
					continue
				}
				if source[i] == '\n' {
					line++
					col = 1
				} else {
					col++
				}
				i++
			}
			value := source[start:i]
			if i < len(source) {
				i++
				col++
			}
			if quote == '"' {
				out = append(out, javaToken{`"` + value + `"`, startLine, startCol})
			}
			continue
		}
		if isJavaIdentifierByte(c) {
			start := i
			for i < len(source) && isJavaIdentifierByte(source[i]) {
				i++
				col++
			}
			out = append(out, javaToken{source[start:i], startLine, startCol})
			continue
		}
		out = append(out, javaToken{string(c), startLine, startCol})
		i++
		col++
	}
	return out
}

func isJavaIdentifierByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
func isJavaIdentifier(s string) bool { return s != "" && isJavaIdentifierByte(s[0]) }

func matchingJavaToken(tokens []javaToken, start int, left, right string) int {
	depth := 0
	for i := start; i < len(tokens); i++ {
		if tokens[i].text == left {
			depth++
		}
		if tokens[i].text == right {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
