package prose

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func (s *Service) CreateStyle(ctx context.Context, style Style) (Style, error) {
	if strings.TrimSpace(style.Key) == "" {
		return Style{}, errors.New("style key is required")
	}
	if err := s.ensureWritable(ctx, "style", style.Key); err != nil {
		return Style{}, err
	}
	var frozen int
	if err := s.db.QueryRowContext(ctx, `SELECT frozen FROM prose_records WHERE kind='style' AND record_key=? ORDER BY version DESC LIMIT 1`, style.Key).Scan(&frozen); err == nil && frozen != 0 {
		return Style{}, fmt.Errorf("style version %s is frozen; create a new style key", style.Key)
	}
	if err := s.checkStyleCycle(ctx, style.Key, style.Parent); err != nil {
		return Style{}, err
	}
	if style.Version == 0 {
		style.Version = s.nextVersion(ctx, "style", style.Key)
	}
	style.Authority = defaultAuthority(style.Authority)
	style.Status = "active"
	style.CreatedAt = s.now()
	if err := s.putRecord(ctx, "style", style.Key, style.Version, style, style.Authority, style.SourcePath, style.ContentHash, style.Status, style.Frozen); err != nil {
		return Style{}, err
	}
	return style, nil
}

func (s *Service) CreateProfile(ctx context.Context, profile Profile) (Profile, error) {
	if strings.TrimSpace(profile.Key) == "" {
		return Profile{}, errors.New("profile key is required")
	}
	if err := s.ensureWritable(ctx, "profile", profile.Key); err != nil {
		return Profile{}, err
	}
	if profile.Version == 0 {
		profile.Version = s.nextVersion(ctx, "profile", profile.Key)
	}
	if profile.Sampler.Kind == "" {
		profile.Sampler.Kind = samplerDirect
	}
	if profile.Sampler.K <= 0 {
		profile.Sampler.K = 1
	}
	if profile.SelectionPolicy == "" {
		profile.SelectionPolicy = "threshold_then_rarest"
	}
	if profile.GatewayRole == "" {
		profile.GatewayRole = "write.default"
	}
	if profile.Budget.MaxOutputTokens <= 0 {
		profile.Budget.MaxOutputTokens = 8192
	}
	if profile.ContextPolicy.FullTextTokenBudget <= 0 {
		// Deliberately not the output cap. How much prior prose a section prompt
		// may carry is an input-context question; how long a section may be is an
		// output question. Seeding one from the other tied a profile's memory of
		// its own document to its section length, so a profile that wrote short
		// sections summarised every prior section through a small model exactly
		// when those sections were short enough to carry whole.
		profile.ContextPolicy.FullTextTokenBudget = defaultFullTextTokenBudget
	}
	if profile.ContextPolicy.SummarizeBeyond <= 0 {
		profile.ContextPolicy.SummarizeBeyond = profile.ContextPolicy.FullTextTokenBudget
	}
	if profile.Sampler.Kind != samplerDirect && profile.Sampler.Kind != samplerVSStandard && profile.Sampler.Kind != samplerComposite {
		return Profile{}, fmt.Errorf("unknown sampler kind %q", profile.Sampler.Kind)
	}
	// A one-candidate distribution is the mode with extra steps: the technique
	// only means anything across a set, so refuse the configuration rather than
	// let a profile claim a strategy it cannot exercise.
	if profile.Sampler.Kind == samplerVSStandard && profile.Sampler.K < 2 {
		return Profile{}, fmt.Errorf("sampler kind %q requires k >= 2, got %d", samplerVSStandard, profile.Sampler.K)
	}
	if profile.Sampler.Kind == samplerVSStandard && (profile.Sampler.Tau < 0 || profile.Sampler.Tau > 1) {
		return Profile{}, fmt.Errorf("sampler tau must fall in [0,1], got %v", profile.Sampler.Tau)
	}
	if profile.Locality == "" {
		profile.Locality = "local_first"
	}
	// Reject an unusable locality or temperature stance at write time, so a
	// profile cannot sit in the registry looking valid and fail every generate.
	if _, err := localityProfile(profile.Locality); err != nil {
		return Profile{}, err
	}
	if _, err := samplingControls(profile.Sampler.TemperatureStance); err != nil {
		return Profile{}, err
	}
	if _, err := profilePrivacyClass(profile); err != nil {
		return Profile{}, err
	}
	if err := s.validateStaticFeasibility(profile); err != nil {
		return Profile{}, err
	}
	profile.Authority = defaultAuthority(profile.Authority)
	profile.Status = "active"
	profile.CreatedAt = s.now()
	if err := s.putRecord(ctx, "profile", profile.Key, profile.Version, profile, profile.Authority, profile.SourcePath, profile.ContentHash, profile.Status, false); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

func (s *Service) ResolveProfile(ctx context.Context, key string) (ResolvedProfile, error) {
	profile, err := s.latestProfile(ctx, key)
	if err != nil {
		return ResolvedProfile{}, err
	}
	if profile.Status == "unregistered" {
		return ResolvedProfile{}, fmt.Errorf("%w: %s", ErrProfileUnregistered, key)
	}
	styles := make([]Style, 0, len(profile.StyleRefs))
	for _, ref := range profile.StyleRefs {
		style, err := s.resolveStyle(ctx, ref, map[string]bool{})
		if err != nil {
			return ResolvedProfile{}, err
		}
		styles = append(styles, style)
	}
	var instruction strings.Builder
	// Machine-generation provenance is carried on the candidate record as a
	// constant (see Provenance.Disclosure). It must never be asked of the model,
	// which answers such an instruction inside the prose itself.
	instruction.WriteString("You are a prose writer. Write the prose the request asks for, and nothing else.\n")
	for _, style := range styles {
		instruction.WriteString("VOICE ")
		instruction.WriteString(style.Key)
		instruction.WriteString(" v")
		instruction.WriteString(fmt.Sprint(style.Version))
		instruction.WriteString(":\n")
		for _, d := range style.Directives {
			instruction.WriteString("- ")
			instruction.WriteString(d)
			instruction.WriteByte('\n')
		}
		for _, exemplar := range style.Exemplars {
			instruction.WriteString("Example voice:\n")
			instruction.WriteString(exemplar)
			instruction.WriteByte('\n')
		}
		if len(style.Lexicon) > 0 {
			instruction.WriteString("Preferred lexicon: ")
			instruction.WriteString(strings.Join(style.Lexicon, ", "))
			instruction.WriteByte('\n')
		}
		for target, value := range style.Targets {
			direction := "at_least"
			if style.TargetDirections != nil && style.TargetDirections[target] != "" {
				direction = style.TargetDirections[target]
			}
			instruction.WriteString("Target ")
			instruction.WriteString(target)
			if direction == "at_most" {
				instruction.WriteString(" <= ")
			} else {
				instruction.WriteString(" >= ")
			}
			instruction.WriteString(strconv.FormatFloat(value, 'f', -1, 64))
			instruction.WriteByte('\n')
		}
		for _, a := range style.AntiPatterns {
			instruction.WriteString("Avoid the marketing failure mode ")
			instruction.WriteString(a)
			instruction.WriteString(": ")
			instruction.WriteString(antiPatternDefinition(a))
			instruction.WriteByte('\n')
		}
	}
	if profile.Constraints.MinWords > 0 || profile.Constraints.MaxWords > 0 {
		instruction.WriteString("Length constraint: ")
		if profile.Constraints.MinWords > 0 {
			fmt.Fprintf(&instruction, "at least %d words", profile.Constraints.MinWords)
		}
		if profile.Constraints.MinWords > 0 && profile.Constraints.MaxWords > 0 {
			instruction.WriteString(" and ")
		}
		if profile.Constraints.MaxWords > 0 {
			fmt.Fprintf(&instruction, "at most %d words", profile.Constraints.MaxWords)
		}
		instruction.WriteString(".\n")
	} else {
		fmt.Fprintf(&instruction, "Length target: approximately %d words; do not answer with a short summary.\n", effectiveOutputCap(profile))
	}
	if profile.Constraints.MaxCodePoints > 0 {
		fmt.Fprintf(&instruction, "Output ceiling: at most %d Unicode code points. The platform may count text differently.\n", profile.Constraints.MaxCodePoints)
	}
	if profile.Constraints.RequireArtifacts {
		instruction.WriteString("Source-fact gate: use only supplied source artifacts for concrete claims. If none are supplied, refuse to draft.\n")
	}
	if profile.Constraints.MinArtifacts > 0 {
		fmt.Fprintf(&instruction, "Concrete-fact minimum: quote at least %d supplied source artifacts verbatim. Do not replace them with stronger claims.\n", profile.Constraints.MinArtifacts)
	}
	// The temperature stance is a transport concern and becomes a SamplingControls
	// message, so it is not named here. The candidate count and threshold are the
	// opposite: the enforceable schema subset carries neither, so a verbalized
	// strategy has to ask for them in words. Built here rather than at the gateway
	// seam so the text ResolveProfile reports is the text that will be sent.
	if profile.Sampler.Kind == samplerVSStandard {
		instruction.WriteString(verbalizedInstruction(profile.Sampler.K, profile.Sampler.Tau))
	} else {
		instruction.WriteString("Return prose only. Respect the declared constraints and preserve the requested intent.")
	}
	return ResolvedProfile{Profile: profile, Styles: styles, InstructionText: instruction.String()}, nil
}

func antiPatternDefinition(name string) string {
	definitions := map[string]string{
		"hype drift":                            "do not promise unshipped features or unverifiable dates",
		"voice drift":                           "keep a concrete builder voice instead of corporate marketing language",
		"hallucinated engagement metrics":       "never invent numbers; label measured, estimated, aspirational, or pending telemetry claims",
		"paywall framing":                       "do not describe subscriptions as gating core capabilities",
		"OSS-as-leak framing":                   "describe self-hosting as a legitimate sovereignty path, not lost revenue",
		"coverage-gap ignorance":                "acknowledge stale or missing coverage before proposing another campaign",
		"acquisition-only hypothesis":           "pair acquisition ideas with retention reasoning or explicitly mark awareness-only",
		"capability-workaround without gap":     "tie manual workarounds to a documented capability gap",
		"narrative-flatness":                    "shape the essay as hook, introduction, body, and conclusion rather than a changelog",
		"internal-vocabulary-leakage":           "translate internal names before using them for readers",
		"missing-introduction-on-first-mention": "introduce each named system and its purpose on first mention",
		"what-without-why":                      "explain why each change mattered, not only what changed",
		"persona-disclosure-violation":          "label substantial AI-generated persona content and sponsorships as required",
		"real-person-impersonation":             "do not resemble or impersonate an identifiable real person",
		"fabricated-real-customer-testimonial":  "never invent a real customer identity or testimonial",
		"recommendation-framing-without-basis":  "do not attribute recommendations to an unidentified third party",
		"regulated-domain-advice-by-persona":    "avoid medical, financial, or legal advice in persona voice",
	}
	if definition, ok := definitions[name]; ok {
		return definition
	}
	return "keep claims grounded in supplied evidence and explain their reader value"
}

func (s *Service) Registry() Registry {
	return Registry{
		Samplers: []RegistryKind{{Kind: "direct", Description: "One gateway call per candidate.", ParameterSchema: map[string]any{"k": "integer >= 1", "temperature_stance": "string"}}, {Kind: "vs_standard", Description: "One call enumerating k candidates under tau.", ParameterSchema: map[string]any{"k": "integer >= 2", "tau": "number 0..1", "temperature_stance": "string"}}},
		Policies: []RegistryKind{{Kind: "take_first", Description: "Measurement control: first eligible.", ParameterSchema: map[string]any{}}, {Kind: "sample_uniform", Description: "Uniform among eligible candidates.", ParameterSchema: map[string]any{}}, {Kind: "threshold_then_rarest", Description: "Eligible candidate with greatest lexical rarity.", ParameterSchema: map[string]any{"threshold": "number"}}, {Kind: "coverage", Description: "Spread for human review; never a quality order.", ParameterSchema: map[string]any{"bins": "integer >= 1"}}, {Kind: "human_pick", Description: "Return the full spread for operator choice.", ParameterSchema: map[string]any{}}},
		Metrics:  []RegistryKind{{Kind: "deterministic", Description: "Reproducible lexical and readability metrics.", ParameterSchema: map[string]any{"lexicon": "string[]"}}},
		Transforms: []RegistryKind{
			{Kind: "reading_level", Description: "Rewrite a candidate toward a target reading grade.", ParameterSchema: map[string]any{"target_grade": "number"}},
			{Kind: "elaboration", Description: "Expand a candidate toward a target word count while preserving its claims.", ParameterSchema: map[string]any{"target_words": "integer >= 1"}},
			{Kind: "simplification", Description: "Shorten a candidate without dropping its declared claim.", ParameterSchema: map[string]any{"target_words": "integer >= 1"}},
		},
	}
}
