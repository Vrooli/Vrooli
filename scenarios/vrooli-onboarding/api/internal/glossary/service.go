// Package glossary explains the words of Vrooli, and says on which screen something
// is changed. Search Hub asks it.
package glossary

import (
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"

	glossaryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/glossary"
)

var entries = []*glossaryv1.GlossaryEntry{
	{Term: "resource", Description: "A local service that your applications can use, like a database or AI model", Category: "core"},
	{Term: "scenario", Description: "A complete application or microservice built from resources and other scenarios", Category: "core"},
	{Term: "service.json", Description: "The main configuration file that defines how your application is set up", Category: "config"},
	{Term: "postgres", Description: "A powerful relational database for storing structured data", Category: "database"},
	{Term: "redis", Description: "A fast in-memory data store for caching and messaging", Category: "database"},
	{Term: "ollama", Description: "A local AI model runner that lets you use language models without cloud services", Category: "ai"},
	{Term: "qdrant", Description: "A vector database for storing and searching AI embeddings", Category: "database"},
	{Term: "vault", Description: "A secrets management tool that securely stores passwords and API keys", Category: "security"},
	{Term: "health check", Description: "An automatic test that verifies a service is running correctly", Category: "operations"},
	{Term: "port", Description: "A numbered channel that services use to communicate (like a phone extension)", Category: "networking"},
	{Term: "dependency", Description: "A service that another service needs to work properly", Category: "core"},
	{Term: "lifecycle", Description: "The stages a service goes through: setup, start, run, and stop", Category: "operations"},
	{Term: "API", Description: "Application Programming Interface - how software components talk to each other", Category: "core"},
	{Term: "endpoint", Description: "A specific URL where a service accepts requests", Category: "networking"},
}

// placesFile lists the screens on which a person changes something. It holds what a
// screen is for and how to get there, and never a value that somebody chose.
//
//go:embed places.json
var placesFile []byte

type place struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Purpose string   `json:"purpose"`
	Route   string   `json:"route"`
	Tags    []string `json:"tags"`
}

var places = func() []place {
	var list []place
	if err := json.Unmarshal(placesFile, &list); err != nil {
		panic("internal/glossary/places.json: " + err.Error())
	}
	return list
}()

func Search(_ context.Context, query string) (*glossaryv1.SearchGlossaryResponse, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	result := &glossaryv1.SearchGlossaryResponse{Entries: []*glossaryv1.GlossaryEntry{}, Query: q}
	type rankedEntry struct {
		entry *glossaryv1.GlossaryEntry
		score int
	}
	ranked := make([]rankedEntry, 0, len(entries))
	for _, entry := range entries {
		if q == "" || strings.Contains(strings.ToLower(entry.GetTerm()), q) || strings.Contains(strings.ToLower(entry.GetDescription()), q) {
			ranked = append(ranked, rankedEntry{entry: proto.CloneOf(entry), score: glossaryScore(entry, q)})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	for _, match := range ranked {
		result.Entries = append(result.Entries, match.entry)
	}
	result.Count = int32(len(result.Entries))
	return result, nil
}

func glossaryScore(entry *glossaryv1.GlossaryEntry, query string) int {
	if query == "" {
		return 0
	}
	term := strings.ToLower(entry.GetTerm())
	switch {
	case term == query:
		return 3
	case strings.HasPrefix(term, query):
		return 2
	default:
		return 1
	}
}

func SearchConfiguration(_ context.Context, query, target string) (*glossaryv1.SearchConfigurationResponse, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	result := &glossaryv1.SearchConfigurationResponse{Results: []*glossaryv1.ConfigurationDescriptor{}, Query: q, Target: strings.TrimSpace(target), Fallback: true}
	for _, place := range places {
		score := place.score(q)
		if score == 0 {
			continue
		}
		result.Results = append(result.Results, &glossaryv1.ConfigurationDescriptor{
			Id: place.ID, Title: place.Title, Purpose: place.Purpose, Route: place.Route,
			TargetKinds: []string{"local", "remote"}, Tags: slices.Clone(place.Tags), Score: score,
		})
	}
	sort.SliceStable(result.Results, func(i, j int) bool { return result.Results[i].GetScore() > result.Results[j].GetScore() })
	result.Count = int32(len(result.Results))
	return result, nil
}

// score is how well a screen fits the words of a question: 0 is not at all.
func (p place) score(query string) float32 {
	if query == "" {
		return 0.5
	}
	if strings.EqualFold(p.ID, query) || strings.EqualFold(p.Title, query) {
		return 1
	}
	tokens := configurationQueryTokens(query)
	if len(tokens) == 0 {
		return 0
	}
	fields := []struct {
		values []string
		weight float32
	}{
		{[]string{p.ID, p.Title}, 3},
		{p.Tags, 2},
		{[]string{p.Purpose}, 1},
	}
	matchedWeight := float32(0)
	for _, token := range tokens {
		for _, field := range fields {
			if containsConfigurationToken(field.values, token) {
				matchedWeight += field.weight
				break
			}
		}
	}
	if matchedWeight == 0 {
		return 0
	}
	// Keep exact title/id/tag matches above broad purpose matches while
	// retaining a stable, bounded score for Search Hub's result mapper.
	score := 0.5 + matchedWeight/(float32(len(tokens))*3.0)*0.49
	if score > 0.99 {
		return 0.99
	}
	return score
}

func configurationQueryTokens(query string) []string {
	stopWords := map[string]struct{}{
		"a": {}, "an": {}, "and": {}, "are": {}, "before": {}, "can": {}, "configure": {},
		"do": {}, "for": {}, "find": {}, "how": {}, "i": {}, "is": {}, "me": {}, "my": {},
		"of": {}, "on": {}, "please": {}, "setting": {}, "settings": {}, "show": {}, "the": {},
		"to": {}, "turn": {}, "what": {}, "where": {}, "which": {}, "with": {},
	}
	seen := map[string]struct{}{}
	tokens := make([]string, 0)
	for _, token := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if len(token) < 2 {
			continue
		}
		if _, stop := stopWords[token]; stop {
			continue
		}
		if _, duplicate := seen[token]; duplicate {
			continue
		}
		seen[token] = struct{}{}
		tokens = append(tokens, token)
	}
	return tokens
}

func containsConfigurationToken(values []string, token string) bool {
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), token) {
			return true
		}
	}
	return false
}
