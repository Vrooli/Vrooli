package library

import (
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// The kind of room an app gets is worked out from the words the app already uses
// about itself. The words are data; this file is the only copy of the rule.

//go:embed kinds.json
var kindsData []byte

//go:embed jobs.json
var jobsData []byte

const (
	// plainKind is the room for an app whose words say too little.
	plainKind       = "study"
	enoughEvidence  = 2.0
	nameWeight      = 3.0
	tagWeight       = 2.0
	earlyWeight     = 2.0
	lateWeight      = 1.0
	earlyWords      = 12
	descriptionSize = 40
	// alternativeCount is how many other rooms are worth offering.
	alternativeCount = 5
)

var (
	wordPattern  = regexp.MustCompile(`[a-z0-9]+(?:-[a-z]+)?`)
	camelPattern = regexp.MustCompile(`([a-z]{2})([A-Z])`)
	stopWords    = wordSet("a an and the of for to in with your you that is on by from it its any all or as at")
)

type label struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type kindRule struct {
	kinds  []label
	byWord map[string][]int
	ignore map[string]bool
}

var (
	kinds = mustKinds(kindsData)
	jobs  = mustJobs(jobsData)
)

func mustKinds(data []byte) kindRule {
	var file struct {
		Kinds []struct {
			label
			Words string `json:"words"`
		} `json:"kinds"`
		Ignore string `json:"ignore"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		panic("kinds.json: " + err.Error())
	}
	rule := kindRule{byWord: map[string][]int{}, ignore: wordSet(file.Ignore)}
	for index, kind := range file.Kinds {
		rule.kinds = append(rule.kinds, kind.label)
		for _, word := range strings.Fields(kind.Words) {
			rule.byWord[word] = append(rule.byWord[word], index)
		}
	}
	return rule
}

func mustJobs(data []byte) []label {
	var file struct {
		Jobs []label `json:"jobs"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		panic("jobs.json: " + err.Error())
	}
	return file.Jobs
}

func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(text) {
		set[word] = true
	}
	return set
}

// classify returns the kinds that fit, best first. There is always at least one.
func (r kindRule) classify(name string, tags []string, description string) []string {
	scores := make([]float64, len(r.kinds))
	add := func(word string, weight float64) {
		for _, form := range []string{word, strings.TrimRight(word, "s")} {
			if owners := r.byWord[form]; len(owners) > 0 {
				for _, owner := range owners {
					scores[owner] += weight / float64(len(owners))
				}
				return
			}
		}
	}
	for _, word := range r.split(words(name)) {
		add(word, nameWeight)
	}
	telling := make([]string, 0, len(tags))
	ignored := map[string]bool{}
	for _, tag := range tags {
		if r.ignore[tag] {
			ignored[tag] = true
			continue
		}
		telling = append(telling, tag)
	}
	perTag := tagWeight / math.Sqrt(float64(max(1, len(tags)-len(ignored))))
	for _, tag := range telling {
		for _, word := range r.split(words(tag)) {
			add(word, perTag)
		}
	}
	for index, word := range r.split(words(description)) {
		if index == descriptionSize {
			break
		}
		weight := lateWeight
		if index < earlyWords {
			weight = earlyWeight
		}
		add(word, weight)
	}
	order := make([]int, len(r.kinds))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(i, j int) bool { return scores[order[i]] > scores[order[j]] })

	fitting := make([]string, 0, alternativeCount+1)
	if scores[order[0]] < enoughEvidence {
		fitting = append(fitting, plainKind)
	}
	for _, index := range order {
		id := r.kinds[index].ID
		if scores[index] <= 0 || len(fitting) > alternativeCount {
			break
		}
		if !slices.Contains(fitting, id) {
			fitting = append(fitting, id)
		}
	}
	return fitting
}

func (r kindRule) known(id string) bool {
	return slices.ContainsFunc(r.kinds, func(kind label) bool { return kind.ID == id })
}

func (r kindRule) labelOf(id string) string {
	for _, kind := range r.kinds {
		if kind.ID == id {
			return kind.Label
		}
	}
	return ""
}

func words(text string) []string {
	found := wordPattern.FindAllString(strings.ToLower(camelPattern.ReplaceAllString(text, "$1 $2")), -1)
	return slices.DeleteFunc(found, func(word string) bool { return stopWords[word] })
}

// split keeps a joined word the list knows, such as "text-to", and takes the
// others apart.
func (r kindRule) split(joined []string) []string {
	parts := make([]string, 0, len(joined))
	for _, word := range joined {
		if _, known := r.byWord[word]; known {
			parts = append(parts, word)
			continue
		}
		parts = append(parts, strings.Split(word, "-")...)
	}
	return parts
}

func jobInfos() []*libraryv1.JobInfo {
	infos := make([]*libraryv1.JobInfo, 0, len(jobs))
	for _, job := range jobs {
		infos = append(infos, &libraryv1.JobInfo{Id: job.ID, Label: job.Label})
	}
	return infos
}
