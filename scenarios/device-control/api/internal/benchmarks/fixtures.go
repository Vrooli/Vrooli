package benchmarks

import (
	"embed"
	"regexp"
	"strings"
)

// architectureFixturePages embeds reusable browser fixture pages declared by
// architecture benchmarks. Adding a fixture is a data change: add the HTML
// file and declare its name under architecture.fixture in the catalog.
//
//go:embed fixtures/*.html
var architectureFixturePages embed.FS

var architectureFixtureNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func architectureFixtureHTML(name string) ([]byte, bool) {
	name = strings.TrimSpace(name)
	if !architectureFixtureNamePattern.MatchString(name) {
		return nil, false
	}
	body, err := architectureFixturePages.ReadFile("fixtures/" + name + ".html")
	if err != nil {
		return nil, false
	}
	return body, true
}

func validArchitectureFixtureName(name string) bool {
	name = strings.TrimSpace(name)
	return architectureFixtureNamePattern.MatchString(name)
}
