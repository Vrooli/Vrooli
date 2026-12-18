package components

import "encoding/json"

// StoryReadModel is one story as the API serves it in a story projection's
// stories JSON: the authored definition plus the two fields the contract's single
// render analysis derives. Clients show duplicates and merge stories from these
// fields rather than recomputing the comparison. The type is encode-only; the
// embedded definition's decoder rejects the derived fields.
type StoryReadModel struct {
	StoryDefinition
	// RenderKey digests what the story renders; equal keys mean equal renders.
	RenderKey string `json:"renderKey,omitempty"`
	// DuplicateOf is the id of the surviving story this one duplicates; absent
	// when the story is its own survivor.
	DuplicateOf string `json:"duplicateOf,omitempty"`
}

// StoryReadModelJSON encodes a contract's stories for a story projection. A
// contract whose args cannot resolve has no render to compare, so its stories
// carry no derived fields.
func StoryReadModelJSON(contract *StoryContract) ([]byte, error) {
	analysis, _ := AnalyzeStoryRenders(contract, RenderBasis{})
	stories := make([]StoryReadModel, 0, len(contract.Stories))
	for _, story := range contract.Stories {
		entry := StoryReadModel{StoryDefinition: story}
		if analysis != nil {
			entry.RenderKey = analysis.Render(story.ID).Key()
			entry.DuplicateOf = analysis.DuplicateOf(story.ID)
		}
		stories = append(stories, entry)
	}
	return json.Marshal(stories)
}
