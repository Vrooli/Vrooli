package prose

import (
	"context"
	"database/sql"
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
	if err := s.checkStyleWrite(ctx, style.Key, style.Version); err != nil {
		return Style{}, err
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

func (s *Service) checkStyleWrite(ctx context.Context, key string, version int) error {
	var latestVersion, frozen int
	err := s.db.QueryRowContext(ctx, `SELECT version, frozen FROM prose_records WHERE kind='style' AND record_key=? ORDER BY version DESC LIMIT 1`, key).Scan(&latestVersion, &frozen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if version > 0 && version <= latestVersion {
		return fmt.Errorf("style %s@%d already exists; create a new version %d", key, version, latestVersion+1)
	}
	if frozen != 0 && version <= latestVersion {
		return fmt.Errorf("style %s@%d is frozen; create a new version %d", key, latestVersion, latestVersion+1)
	}
	return nil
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
	profile.applyDefaults()
	if err := profile.checkMode(); err != nil {
		return Profile{}, err
	}
	if err := profile.checkSelectionPolicy(); err != nil {
		return Profile{}, err
	}
	if err := profile.checkSampler(); err != nil {
		return Profile{}, err
	}
	if err := profile.checkGateway(); err != nil {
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

func (profile *Profile) applyDefaults() {
	if profile.Sampler.Kind == "" {
		profile.Sampler.Kind = samplerDirect
	}
	if profile.Sampler.K <= 0 {
		profile.Sampler.K = 1
	}
	if profile.Mode == "" {
		profile.Mode = "agent"
	}
	if profile.SelectionPolicy == "" {
		profile.SelectionPolicy = defaultSelectionPolicy(profile.Mode)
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
	if profile.Locality == "" {
		profile.Locality = "local_first"
	}
}

func defaultSelectionPolicy(mode string) string {
	if mode == "human" {
		return "coverage"
	}
	return "threshold_then_rarest"
}

func (profile Profile) checkMode() error {
	if profile.Mode != "agent" && profile.Mode != "human" {
		return fmt.Errorf("unknown profile mode %q", profile.Mode)
	}
	return nil
}

var selectionPolicies = map[string]bool{
	"take_first":            true,
	"sample_uniform":        true,
	"threshold_then_rarest": true,
	policyContinuation:      true,
	"coverage":              true,
	"human_pick":            true,
}

func (profile Profile) checkSelectionPolicy() error {
	if !selectionPolicies[profile.SelectionPolicy] {
		return fmt.Errorf("unknown selection policy %q", profile.SelectionPolicy)
	}
	return nil
}

func (profile Profile) checkSampler() error {
	if profile.Sampler.Kind != samplerDirect && profile.Sampler.Kind != samplerVSStandard && profile.Sampler.Kind != samplerComposite {
		return fmt.Errorf("unknown sampler kind %q", profile.Sampler.Kind)
	}
	// A one-candidate distribution is the mode with extra steps: the technique
	// only means anything across a set, so refuse the configuration rather than
	// let a profile claim a strategy it cannot exercise.
	if profile.Sampler.Kind == samplerVSStandard && profile.Sampler.K < 2 {
		return fmt.Errorf("sampler kind %q requires k >= 2, got %d", samplerVSStandard, profile.Sampler.K)
	}
	if profile.Sampler.Kind == samplerVSStandard && (profile.Sampler.Tau < 0 || profile.Sampler.Tau > 1) {
		return fmt.Errorf("sampler tau must fall in [0,1], got %v", profile.Sampler.Tau)
	}
	return nil
}

func (profile Profile) checkGateway() error {
	// Reject an unusable locality or temperature stance at write time, so a
	// profile cannot sit in the registry looking valid and fail every generate.
	if _, err := localityProfile(profile.Locality); err != nil {
		return err
	}
	if _, err := samplingControls(profile.Sampler.TemperatureStance); err != nil {
		return err
	}
	_, err := profilePrivacyClass(profile)
	return err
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
		style.writeInstructions(&instruction)
	}
	profile.Constraints.writeInstructions(&instruction)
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

func (style Style) writeInstructions(instruction *strings.Builder) {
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
		direction := style.targetDirection(target)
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

func (c Constraints) writeInstructions(instruction *strings.Builder) {
	if c.MinWords > 0 || c.MaxWords > 0 {
		instruction.WriteString("Length constraint: ")
		if c.MinWords > 0 {
			fmt.Fprintf(instruction, "at least %d words", c.MinWords)
		}
		if c.MinWords > 0 && c.MaxWords > 0 {
			instruction.WriteString(" and ")
		}
		if c.MaxWords > 0 {
			fmt.Fprintf(instruction, "at most %d words", c.MaxWords)
		}
		instruction.WriteString(".\n")
	}
	if c.MaxCodePoints > 0 {
		fmt.Fprintf(instruction, "Output ceiling: at most %d Unicode code points. The platform may count text differently.\n", c.MaxCodePoints)
	}
	if c.RequireArtifacts {
		instruction.WriteString("Source-fact gate: use only supplied source artifacts for concrete claims. If none are supplied, refuse to draft.\n")
	}
	if c.MinArtifacts > 0 {
		fmt.Fprintf(instruction, "Concrete-fact minimum: quote at least %d supplied source artifacts verbatim. Do not replace them with stronger claims.\n", c.MinArtifacts)
	}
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
		Samplers: []RegistryKind{
			{Kind: samplerDirect, Description: "One gateway call per candidate.", ParameterSchema: map[string]any{"k": "integer >= 1", "temperature_stance": "string"}},
			{Kind: samplerVSStandard, Description: "One call enumerating k candidates under tau.", ParameterSchema: map[string]any{"k": "integer >= 2", "tau": "number 0..1", "temperature_stance": "string"}},
			{Kind: samplerComposite, Description: "One bounded round per planned axis cell.", ParameterSchema: map[string]any{"k": "integer >= 1", "axis_space_key": "string"}},
		},
		Policies: []RegistryKind{
			{Kind: "take_first", Description: "Measurement control: first eligible.", ParameterSchema: map[string]any{}},
			{Kind: "sample_uniform", Description: "Uniform among eligible candidates.", ParameterSchema: map[string]any{}},
			{Kind: "threshold_then_rarest", Description: "Eligible candidate with greatest lexical rarity above threshold.", ParameterSchema: map[string]any{"threshold": "number"}},
			{Kind: policyContinuation, Description: "Least redundant continuation against committed text and outline target.", ParameterSchema: map[string]any{}},
			{Kind: "coverage", Description: "Spread for human review; never a quality order.", ParameterSchema: map[string]any{"bins": "integer >= 1"}},
			{Kind: "human_pick", Description: "Return the full spread for operator choice.", ParameterSchema: map[string]any{}},
		},
		Metrics: []RegistryKind{{Kind: "deterministic", Description: "Reproducible lexical and readability metrics.", ParameterSchema: map[string]any{"lexicon": "string[]"}}},
		Transforms: []RegistryKind{
			{Kind: "reading_level", Description: "Rewrite a candidate toward a target reading grade.", ParameterSchema: map[string]any{"target_grade": "number"}},
			{Kind: "elaboration", Description: "Expand a candidate toward a target word count while preserving its claims.", ParameterSchema: map[string]any{"target_words": "integer >= 1"}},
			{Kind: "simplification", Description: "Shorten a candidate without dropping its declared claim.", ParameterSchema: map[string]any{"target_words": "integer >= 1"}},
		},
	}
}
