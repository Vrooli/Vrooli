package prose

import (
	"time"
)

type Document struct {
	ID string `json:"id"`
	// BookBrief is consumer-supplied creative intent. Prose Studio preserves and
	// forwards it; it does not decide editorial direction or render books.
	BookBrief         *BookBrief          `json:"book_brief,omitempty"`
	GenerationRuns    []BookGenerationRun `json:"generation_runs,omitempty"`
	Title             string              `json:"title"`
	ProfileKey        string              `json:"profile_key"`
	OutlineProfileKey string              `json:"outline_profile_key,omitempty"`
	StyleKey          string              `json:"style_key"`
	OutlineID         string              `json:"outline_id,omitempty"`
	OutlineText       string              `json:"outline_text,omitempty"`
	Outline           []OutlineSection    `json:"outline,omitempty"`
	// Artifacts are the literals every section of this document may quote. They
	// belong to the document rather than to a section because a command named
	// once in the opening is still available to the conclusion.
	Artifacts             []string `json:"artifacts,omitempty"`
	OutlineProfileVersion string   `json:"outline_profile_version,omitempty"`
	// SectionCount overrides the profile's composition policy for this document.
	SectionCount          int      `json:"section_count,omitempty"`
	SectionProfileVersion string   `json:"section_profile_version,omitempty"`
	SectionIDs            []string `json:"section_ids"`
	Status                string   `json:"status"`
	AssembledText         string   `json:"assembled_text,omitempty"`
	// Grounding is per-sentence support for the assembled text against the
	// document's supplied artifacts. It is present only when the caller gave a
	// source to check against; documents do not run web research.
	Grounding []GroundingFinding `json:"grounding,omitempty"`
	Coherence any                `json:"coherence,omitempty"`
	Sections  []Section          `json:"sections,omitempty"`
	// CreatedAt exists so a reader can ask for the most recent documents without
	// already knowing an identifier nobody told them.
	CreatedAt time.Time `json:"created_at,omitempty"`
	// Provenance for the document as a whole. A long-form run costs one outline
	// call plus one call per section plus any repair, and none of that is
	// visible in a single round's accounting; a caller reading a standalone
	// generate call's cost was reading a different request entirely.
	Provenance DocumentProvenance `json:"document_provenance,omitempty"`
	// RequestAccounting keeps every request the document actually consumed,
	// including an outline call and repair replacements that are no longer the
	// committed section candidate. Assembly aggregates this into Provenance so
	// superseded work is still reported rather than silently discarded.
	RequestAccounting []RequestAccounting `json:"request_accounting,omitempty"`
	// Assets are the supplemental figures the document carries. A document is
	// text and presentation, not text alone, and it owns its figures so a
	// re-render reproduces them instead of asking the caller to hand them back.
	Assets []Asset `json:"assets,omitempty"`
}

// Asset is one supplemental figure a document carries. A chart is drawn from
// data (Chart); an image carries its bytes (Content). The two are separate
// payloads because they are separate truths: the same numbers always draw the
// same chart on any renderer, while an image is opaque bytes someone supplied.
type Asset struct {
	// ID is stable within a document. Adding an asset that repeats an ID
	// replaces the earlier one, so a corrected chart does not accumulate.
	ID string `json:"id"`
	// Kind selects the payload: "chart" reads Chart, "image" reads Content.
	Kind      string `json:"kind"`
	Caption   string `json:"caption,omitempty"`
	Alt       string `json:"alt,omitempty"`
	Source    string `json:"source,omitempty"`
	Chart     *Chart `json:"chart,omitempty"`
	Content   []byte `json:"content,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

// Chart is a chart spec: a title and one or more labelled series. It is
// deliberately data, not drawing, so the same numbers always draw the same
// figure and any renderer can reproduce it.
type Chart struct {
	Title  string        `json:"title,omitempty"`
	XLabel string        `json:"x_label,omitempty"`
	YLabel string        `json:"y_label,omitempty"`
	Series []ChartSeries `json:"series,omitempty"`
}

type ChartSeries struct {
	Label  string       `json:"label"`
	Points []ChartPoint `json:"points,omitempty"`
}

type ChartPoint struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// DocumentSummary is the listing shape: enough to choose which document to
// read, without carrying the prose of every document into the response.
type DocumentSummary struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	ProfileKey      string    `json:"profile_key,omitempty"`
	Status          string    `json:"status"`
	WordCount       int       `json:"word_count"`
	SectionCount    int       `json:"section_count"`
	TotalCostMicros int64     `json:"total_cost_micros"`
	CreatedAt       time.Time `json:"created_at,omitempty"`
	Coherent        bool      `json:"coherent"`
	// AssetCount is how many supplemental figures the document carries, so a
	// listing shows a document with presentation, not text alone.
	AssetCount int `json:"asset_count,omitempty"`
}

// RequestAccounting is the provenance of one provider request a document made.
type RequestAccounting struct {
	Kind         string   `json:"kind"`
	CandidateID  string   `json:"candidate_id,omitempty"`
	Providers    []string `json:"providers,omitempty"`
	Models       []string `json:"models,omitempty"`
	InputTokens  int      `json:"input_tokens,omitempty"`
	OutputTokens int      `json:"output_tokens,omitempty"`
	CostMicros   int64    `json:"cost_micros,omitempty"`
}

// DocumentProvenance aggregates what an assembled document actually consumed.
type DocumentProvenance struct {
	SectionCount    int      `json:"section_count"`
	WordCount       int      `json:"word_count"`
	TotalCostMicros int64    `json:"total_cost_micros"`
	InputTokens     int      `json:"input_tokens"`
	OutputTokens    int      `json:"output_tokens"`
	Providers       []string `json:"providers,omitempty"`
	Models          []string `json:"models,omitempty"`
}

type OutlineSection struct {
	Intent      string `json:"intent"`
	Summary     string `json:"summary"`
	TargetWords int    `json:"target_words"`
	Kind        string `json:"kind,omitempty"`
}

type CoherenceThresholds struct {
	MaxCrossSectionRepetition float64 `json:"max_cross_section_repetition,omitempty"`
	MaxStyleDrift             float64 `json:"max_style_drift,omitempty"`
	// MinSectionNovelty is the per-section floor enforced at generation time,
	// as distinct from the whole-document repetition measures beside it. Those
	// report after assembly, when the only remaining move is repair; this one
	// makes a section that added nothing ineligible while a reroll is still
	// cheap.
	MinSectionNovelty float64 `json:"min_section_novelty,omitempty"`
	// MaxSemanticSectionRepetition bounds mean pairwise cosine similarity over
	// section embeddings. It exists because the lexical measure passes text that
	// paraphrases itself: three sections restating one argument in different
	// words score as low lexical overlap while carrying near-identical meaning.
	MaxSemanticSectionRepetition float64 `json:"max_semantic_section_repetition,omitempty"`
}

// CompositionPolicy is the long-form half of a profile. Composition is a
// different problem from candidate variation: a document has a shape, a length
// band per section, and a redundancy ceiling, none of which the sampler or the
// candidate-level constraints can express.
type CompositionPolicy struct {
	// SectionCount pins the outline length. Zero derives it from the word
	// budget and TargetSectionWords instead, because the right number of
	// sections is a function of how long the article is.
	SectionCount int `json:"section_count,omitempty"`
	// TargetSectionWords is the words-per-section the derived count aims for.
	TargetSectionWords int `json:"target_section_words,omitempty"`
	// MinSections and MaxSections bound the derived count only.
	MinSections int `json:"min_sections,omitempty"`
	MaxSections int `json:"max_sections,omitempty"`
	// SectionWordTolerance is the fractional band around a section's outline
	// target that the section gate accepts, e.g. 0.25 admits 75%-125%. A band
	// is required in both directions: a ceiling pinned exactly at the target
	// gives the model only one direction to miss in, and it always misses low.
	SectionWordTolerance float64 `json:"section_word_tolerance,omitempty"`
	// SectionFormat is the required_format applied to each section. Empty means
	// paragraph. A long-form consumer that needs headings, lists, or code sets
	// rich_prose here rather than having paragraph forced on it.
	SectionFormat string `json:"section_format,omitempty"`
	// MaxRepairRounds bounds regeneration after a failed coherence verdict.
	// Zero disables repair and preserves the report-only behaviour.
	MaxRepairRounds int `json:"max_repair_rounds,omitempty"`
	// SectionSamplerKind and SectionCandidates decide how a section's candidate
	// set is drawn. They are separate from the profile's sampler because the two
	// levels want different things: an outline wants a distribution over
	// framings, which is what verbalized sampling elicits, while a section wants
	// the best continuation of a framing already chosen. Drawing sections
	// through the verbalized envelope also buys a failure mode composition has
	// no use for, since one malformed entry in the set fails the whole document.
	// GatewayAttempts bounds how many times one long-form step re-asks the
	// provider before the document fails. Long-form is a multi-request
	// composition -- one outline call, one call per section, plus summarisation
	// and repair -- and at that arity a single malformed provider response is an
	// ordinary event rather than an exceptional one. Zero uses the default.
	GatewayAttempts int `json:"gateway_attempts,omitempty"`
	// SectionMaxOutputTokens overrides the derived per-section output budget.
	SectionMaxOutputTokens int    `json:"section_max_output_tokens,omitempty"`
	SectionSamplerKind     string `json:"section_sampler_kind,omitempty"`
	SectionCandidates      int    `json:"section_candidates,omitempty"`
	// SectionSelectionPolicy overrides the continuation default for sections.
	// It is separate from the profile's SelectionPolicy because those two
	// choices answer different questions: which candidate is most unlike its
	// siblings, and which candidate best continues this document.
	SectionSelectionPolicy string `json:"section_selection_policy,omitempty"`
}

type Section struct {
	ID                   string              `json:"id"`
	DocumentID           string              `json:"document_id"`
	Position             int                 `json:"position"`
	Intent               string              `json:"intent"`
	Summary              string              `json:"summary,omitempty"`
	TargetWords          int                 `json:"target_words,omitempty"`
	ProfileKey           string              `json:"profile_key,omitempty"`
	SessionID            string              `json:"session_id,omitempty"`
	CommittedCandidateID string              `json:"committed_candidate_id,omitempty"`
	Context              ContextSnapshot     `json:"context_snapshot"`
	GenerationRun        *BookGenerationRun  `json:"generation_run,omitempty"`
	PartGenerationRuns   []BookGenerationRun `json:"part_generation_runs,omitempty"`
	Kind                 string              `json:"kind,omitempty"`
}
type ContextSnapshot struct {
	OutlineRef            string   `json:"outline_ref,omitempty"`
	OutlineText           string   `json:"outline_text,omitempty"`
	PriorSectionRefs      []string `json:"prior_section_refs,omitempty"`
	FullTextSectionRefs   []string `json:"full_text_section_refs,omitempty"`
	FollowingIntents      []string `json:"following_intents,omitempty"`
	SummarizedSectionRefs []string `json:"summarized_section_refs,omitempty"`
	// DegradedSummaryRefs names sections whose summary came from a deterministic
	// excerpt because the summarising call could not be completed. The snapshot
	// records what it carried, so a locally derived summary must be
	// distinguishable from a model-written one rather than silently equivalent.
	DegradedSummaryRefs []string          `json:"degraded_summary_refs,omitempty"`
	SectionSummaries    map[string]string `json:"section_summaries,omitempty"`
	EstimatedTokens     int               `json:"estimated_tokens"`
}
