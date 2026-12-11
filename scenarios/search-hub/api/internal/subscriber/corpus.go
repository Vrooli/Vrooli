package subscriber

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"unicode"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	maxCorpusBytes = 8 << 20
	maxDocuments   = 5000
	MaxQueryBytes  = 4096
)

type document struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Snippet      string `json:"snippet"`
	SourceURL    string `json:"source_url"`
	Version      string `json:"source_version"`
	Publisher    string `json:"publisher"`
	RightsRecord string `json:"rights_approval_ref"`
}

type posting struct {
	document int
	weight   float64
}

type corpus struct {
	documents []document
	terms     map[string][]posting
}

func loadCorpus(path string) (*corpus, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCorpusBytes {
		return nil, errors.New("subscriber corpus must be a readable regular file of at most 8 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("subscriber corpus file could not be opened")
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCorpusBytes {
		return nil, errors.New("subscriber corpus must be a regular file of at most 8 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxCorpusBytes+1))
	if err != nil || len(data) > maxCorpusBytes {
		return nil, errors.New("subscriber corpus could not be read within the size limit")
	}
	var manifest struct {
		Version   int        `json:"version"`
		Documents []document `json:"documents"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("subscriber corpus must contain one valid JSON manifest")
	}
	if manifest.Version != 1 || manifest.Documents == nil || len(manifest.Documents) > maxDocuments {
		return nil, errors.New("subscriber corpus requires version 1 and a documents array with at most 5000 rows")
	}
	index := &corpus{documents: manifest.Documents, terms: make(map[string][]posting)}
	seen := make(map[string]struct{}, len(manifest.Documents))
	for i, doc := range manifest.Documents {
		if _, duplicate := seen[doc.ID]; duplicate || !validDocument(doc) {
			return nil, fmt.Errorf("subscriber corpus row %d is invalid or has a duplicate ID", i+1)
		}
		seen[doc.ID] = struct{}{}
		weights := make(map[string]float64)
		for _, term := range lexicalTerms(doc.Snippet) {
			weights[term] = 1
		}
		for _, term := range lexicalTerms(doc.Title) {
			weights[term] += 2
		}
		for term, weight := range weights {
			index.terms[term] = append(index.terms[term], posting{i, weight})
		}
	}
	return index, nil
}

func validDocument(doc document) bool {
	fields := []struct {
		value string
		limit int
	}{{doc.ID, 128}, {doc.Title, 256}, {doc.Snippet, 2048}, {doc.SourceURL, 1024}, {doc.Version, 128}, {doc.Publisher, 256}, {doc.RightsRecord, 256}}
	for _, field := range fields {
		if strings.TrimSpace(field.value) == "" || field.value != strings.TrimSpace(field.value) || len(field.value) > field.limit {
			return false
		}
	}
	source, err := url.Parse(doc.SourceURL)
	return err == nil && source.Scheme == "https" && source.Hostname() != "" && source.User == nil
}

func lexicalTerms(text string) []string {
	terms := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := make(map[string]struct{}, len(terms))
	out := terms[:0]
	for _, term := range terms {
		if _, ok := seen[term]; !ok {
			out = append(out, term)
			seen[term] = struct{}{}
		}
	}
	return out
}

func (c *corpus) search(ctx context.Context, query string, limit int32) []*routingv1.SearchHit {
	terms := lexicalTerms(query)
	weights := make(map[int]float64)
	for _, term := range terms {
		if ctx.Err() != nil {
			return nil
		}
		for _, match := range c.terms[term] {
			weights[match.document] += match.weight
		}
	}
	matches := make([]int, 0, len(weights))
	for index := range weights {
		matches = append(matches, index)
	}
	slices.SortFunc(matches, func(a, b int) int {
		switch {
		case weights[a] > weights[b]:
			return -1
		case weights[a] < weights[b]:
			return 1
		default:
			return strings.Compare(c.documents[a].ID, c.documents[b].ID)
		}
	})
	matches = matches[:min(len(matches), int(limit))]
	hits := make([]*routingv1.SearchHit, 0, len(matches))
	for _, index := range matches {
		doc := c.documents[index]
		hits = append(hits, &routingv1.SearchHit{
			ProviderId: ID, ProviderGroup: "search-hub", Type: ID,
			Id: doc.ID, Title: doc.Title, Snippet: doc.Snippet, Path: doc.SourceURL,
			Score: weights[index] / (3 * float64(len(terms))),
			Metadata: &structpb.Struct{Fields: map[string]*structpb.Value{
				"publisher":      structpb.NewStringValue(doc.Publisher),
				"source_version": structpb.NewStringValue(doc.Version),
			}},
		})
	}
	return hits
}
