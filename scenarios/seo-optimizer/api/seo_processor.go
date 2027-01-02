package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"seo-optimizer-api/internal/capture"
	"seo-optimizer-api/internal/demand"
)

type SEOProcessor struct {
	httpClient    *http.Client
	demandService *demand.Service
}

// SEO Audit types
type SEOAuditResponse struct {
	URL              string                  `json:"url"`
	Status           string                  `json:"status"`
	TechnicalAudit   TechnicalAuditResults   `json:"technical_audit"`
	ContentAudit     ContentAuditResults     `json:"content_audit"`
	PerformanceAudit PerformanceAuditResults `json:"performance_audit"`
	Issues           []SEOIssue              `json:"issues"`
	Score            *int                    `json:"score,omitempty"`
	ScoreBasis       string                  `json:"score_basis"`
	Timestamp        string                  `json:"timestamp"`
}

type TechnicalAuditResults struct {
	ResponseBodySHA256 string   `json:"response_body_sha256,omitempty"`
	FinalURL           string   `json:"final_url"`
	ContentType        string   `json:"content_type"`
	CanonicalURLs      []string `json:"canonical_urls"`
	RobotsMeta         []string `json:"robots_meta"`
	RobotsHeaders      []string `json:"robots_headers"`
	ViewportDeclared   bool     `json:"viewport_declared"`
	HasHTTPS           bool     `json:"has_https"`
	ResponsiveDesign   bool     `json:"responsive_design"`
	MeasurementStatus  string   `json:"measurement_status"`
	MeasurementBasis   string   `json:"measurement_basis"`
	ResponseTransferMS *int64   `json:"response_transfer_ms,omitempty"`
	Missing            []string `json:"missing"`
	StatusCode         int      `json:"status_code"`
	MetaTags           MetaTags `json:"meta_tags"`
	Headers            []string `json:"headers"`
}

type ContentAuditResults struct {
	Actions          []capture.Link `json:"actions"`
	WordCount        int            `json:"word_count"`
	ReadabilityScore int            `json:"readability_score"`
	KeywordDensity   float64        `json:"keyword_density"`
	InternalLinks    int            `json:"internal_links"`
	ExternalLinks    int            `json:"external_links"`
	Images           int            `json:"images"`
	ImagesWithAlt    int            `json:"images_with_alt"`
	Headers          []string       `json:"headers"`
}

type PerformanceAuditResults struct {
	Status         string   `json:"status"`
	Basis          string   `json:"basis"`
	Missing        []string `json:"missing"`
	PageSpeed      *int     `json:"page_speed,omitempty"`
	MobileScore    *int     `json:"mobile_score,omitempty"`
	FirstByte      *int64   `json:"first_byte_ms,omitempty"`
	DOMContentLoad *int64   `json:"dom_content_load_ms,omitempty"`
}

type MetaTags struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Keywords    string `json:"keywords"`
	TitleLength int    `json:"title_length"`
	DescLength  int    `json:"description_length"`
}

type SEOIssue struct {
	Code        string `json:"code,omitempty"`
	Type        string `json:"type"`
	Severity    string `json:"severity"`
	Description string `json:"description"`
	Impact      int    `json:"impact"`
}

// Content Optimization types
type ContentOptimizationResponse struct {
	ContentAnalysis ContentAnalysis           `json:"content_analysis"`
	KeywordAnalysis map[string]KeywordMetrics `json:"keyword_analysis"`
	Issues          []string                  `json:"issues"`
	Recommendations []string                  `json:"recommendations"`
	Score           int                       `json:"score"`
	ContentType     string                    `json:"content_type"`
}

type ContentAnalysis struct {
	WordCount                int     `json:"word_count"`
	SentenceCount            int     `json:"sentence_count"`
	ParagraphCount           int     `json:"paragraph_count"`
	AvgWordsPerSentence      int     `json:"avg_words_per_sentence"`
	AvgSentencesPerParagraph int     `json:"avg_sentences_per_paragraph"`
	ReadabilityScore         float64 `json:"readability_score"`
}

type KeywordMetrics struct {
	Count            int     `json:"count"`
	Density          float64 `json:"density"`
	InTitle          bool    `json:"in_title"`
	InFirstParagraph bool    `json:"in_first_paragraph"`
	ProminenceScore  float64 `json:"prominence_score"`
}

// Keyword research responses are source-backed and never fill unavailable
// demand metrics with generated values.
type KeywordResearchResponse = demand.Response

func (seo *SEOProcessor) SetDemandService(service *demand.Service) {
	seo.demandService = service
}

// Competitor Analysis types
type CompetitorAnalysisResponse struct {
	YourURL         string               `json:"your_url"`
	CompetitorURL   string               `json:"competitor_url"`
	Comparison      CompetitorComparison `json:"comparison"`
	Opportunities   []string             `json:"opportunities"`
	Threats         []string             `json:"threats"`
	Recommendations []string             `json:"recommendations"`
	OverallScore    CompetitorScore      `json:"overall_score"`
}

type CompetitorComparison struct {
	SEOScore       CompetitorMetric   `json:"seo_score"`
	ContentQuality CompetitorMetric   `json:"content_quality"`
	TechnicalSEO   CompetitorMetric   `json:"technical_seo"`
	UserExperience CompetitorMetric   `json:"user_experience"`
	Keywords       CompetitorKeywords `json:"keywords"`
}

type CompetitorMetric struct {
	Yours      *int   `json:"yours,omitempty"`
	Competitor *int   `json:"competitor,omitempty"`
	Winner     string `json:"winner,omitempty"`
	Difference *int   `json:"difference,omitempty"`
	Status     string `json:"status"`
	Basis      string `json:"basis,omitempty"`
}

type CompetitorKeywords struct {
	SharedKeywords []string `json:"shared_keywords"`
	YourUnique     []string `json:"your_unique"`
	TheirUnique    []string `json:"their_unique"`
	Gaps           []string `json:"gaps"`
	Status         string   `json:"status"`
	Reason         string   `json:"reason"`
}

type CompetitorScore struct {
	Overall    *int     `json:"overall,omitempty"`
	Status     string   `json:"status"`
	Basis      string   `json:"basis"`
	Strengths  []string `json:"strengths"`
	Weaknesses []string `json:"weaknesses"`
}

func NewSEOProcessor() *SEOProcessor {
	return &SEOProcessor{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// PerformSEOAudit conducts comprehensive SEO analysis (replaces seo-audit workflow)
func (seo *SEOProcessor) PerformSEOAudit(ctx context.Context, rawURL string, _ int) (*SEOAuditResponse, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil || !isHTTPURL(request.URL) {
		return unavailableAudit(rawURL, "invalid_url", "Invalid audit URL"), nil
	}

	requestStarted := time.Now()
	resp, err := seo.httpClient.Do(request)
	if err != nil {
		return unavailableAudit(rawURL, "fetch_failed", fmt.Sprintf("Failed to fetch URL: %v", err)), nil
	}
	defer resp.Body.Close()
	firstByteElapsed := time.Since(requestStarted)

	const maxAuditBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAuditBytes+1))
	if err != nil {
		return unavailableAudit(rawURL, "body_read_failed", fmt.Sprintf("Failed to read response body: %v", err)), nil
	}
	if len(body) > maxAuditBytes {
		return unavailableAudit(rawURL, "body_too_large", "Response exceeds the 4 MiB audit limit"), nil
	}
	responseTransferElapsed := time.Since(requestStarted)
	document, err := readAuditDocument(resp, body)
	if err != nil {
		return unavailableAudit(rawURL, "html_parse_failed", "Failed to parse the HTML response"), nil
	}
	technicalAudit := seo.performTechnicalAudit(resp, document, responseTransferElapsed)
	bodyDigest := sha256.Sum256(body)
	technicalAudit.ResponseBodySHA256 = hex.EncodeToString(bodyDigest[:])
	contentAudit := seo.performContentAudit(document)
	contentAudit.Actions = document.links

	// Perform performance audit (simplified)
	perfAudit := seo.performPerformanceAudit(firstByteElapsed)

	// Collect issues and calculate score
	issues := seo.collectSEOIssues(technicalAudit, contentAudit, document.html)
	for _, link := range document.links {
		if link.Status == "fail" {
			issues = append(issues, SEOIssue{Code: "fragment_destination_mismatch", Type: "navigation", Severity: "high", Description: link.Detail, Impact: 20})
			break
		}
	}
	var score *int
	scoreBasis := "unavailable because the response is not successful HTML"
	if document.html && resp.StatusCode == http.StatusOK {
		value := seo.calculateSEOScore(technicalAudit, issues)
		score = &value
		scoreBasis = "Technical and content heuristic only. Visitor interaction, rankings, performance and demand require separate evidence."
	}

	return &SEOAuditResponse{
		URL:              rawURL,
		Status:           "success",
		TechnicalAudit:   technicalAudit,
		ContentAudit:     contentAudit,
		PerformanceAudit: perfAudit,
		Issues:           issues,
		Score:            score,
		ScoreBasis:       scoreBasis,
		Timestamp:        time.Now().Format(time.RFC3339),
	}, nil
}

func unavailableAudit(rawURL, code, message string) *SEOAuditResponse {
	return &SEOAuditResponse{
		URL: rawURL, Status: "error", Timestamp: time.Now().Format(time.RFC3339),
		Issues:     []SEOIssue{{Code: code, Type: "connectivity", Severity: "critical", Description: message, Impact: 100}},
		ScoreBasis: "unavailable because the target could not be audited",
	}
}

// OptimizeContent analyzes content for SEO optimization (replaces content-optimizer workflow)
func (seo *SEOProcessor) OptimizeContent(ctx context.Context, content, targetKeywords, contentType string) (*ContentOptimizationResponse, error) {
	if contentType == "" {
		contentType = "general"
	}

	// Parse target keywords
	keywords := strings.Split(targetKeywords, ",")
	for i := range keywords {
		keywords[i] = strings.TrimSpace(keywords[i])
	}
	keywords = seo.filterEmptyStrings(keywords)

	// Analyze content structure
	contentAnalysis := seo.analyzeContentStructure(content)

	// Analyze keyword usage
	keywordAnalysis := seo.analyzeKeywordUsage(content, keywords)

	// Identify issues and generate recommendations
	issues := seo.identifyContentIssues(contentAnalysis, keywordAnalysis, contentType)
	recommendations := seo.generateContentRecommendations(contentAnalysis, keywordAnalysis, contentType)

	// Calculate content score
	score := seo.calculateContentScore(contentAnalysis, keywordAnalysis, issues)

	return &ContentOptimizationResponse{
		ContentAnalysis: contentAnalysis,
		KeywordAnalysis: keywordAnalysis,
		Issues:          issues,
		Recommendations: recommendations,
		Score:           score,
		ContentType:     contentType,
	}, nil
}

// ResearchKeywords reports only source readiness. It never synthesizes demand values or
// keyword suggestions when no measured source is connected.
func (seo *SEOProcessor) ResearchKeywords(ctx context.Context, line, targetName, seedKeyword, targetLocation, language string) (*KeywordResearchResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req := demand.Request{Line: line, Target: targetName, Query: seedKeyword, Location: targetLocation, Language: language}
	if seo.demandService == nil {
		response := demand.NewService(nil, nil).Research(ctx, req)
		return &response, nil
	}
	response := seo.demandService.Research(ctx, req)
	return &response, nil
}

// AnalyzeCompetitor performs competitive SEO analysis (replaces competitor-analyzer workflow)
func (seo *SEOProcessor) AnalyzeCompetitor(ctx context.Context, yourURL, competitorURL, analysisType string) (*CompetitorAnalysisResponse, error) {
	if analysisType == "" {
		analysisType = "comprehensive"
	}

	// Fetch both websites for analysis
	yourAudit, err := seo.PerformSEOAudit(ctx, yourURL, 2)
	if err != nil {
		return nil, fmt.Errorf("failed to audit your URL: %w", err)
	}

	competitorAudit, err := seo.PerformSEOAudit(ctx, competitorURL, 2)
	if err != nil {
		return nil, fmt.Errorf("failed to audit competitor URL: %w", err)
	}

	// Perform comparative analysis
	comparison := seo.compareWebsites(yourAudit, competitorAudit)
	opportunities := seo.identifyOpportunities(yourAudit, competitorAudit)
	threats := seo.identifyThreats(yourAudit, competitorAudit)
	recommendations := seo.generateCompetitorRecommendations(comparison, opportunities, threats)
	overallScore := seo.calculateCompetitorScore(yourAudit, competitorAudit)

	return &CompetitorAnalysisResponse{
		YourURL:         yourURL,
		CompetitorURL:   competitorURL,
		Comparison:      comparison,
		Opportunities:   opportunities,
		Threats:         threats,
		Recommendations: recommendations,
		OverallScore:    overallScore,
	}, nil
}

// Helper methods

func (seo *SEOProcessor) performTechnicalAudit(resp *http.Response, document auditDocument, responseTransfer time.Duration) TechnicalAuditResults {
	responseTransferMS := responseTransfer.Milliseconds()
	return TechnicalAuditResults{
		FinalURL:           resp.Request.URL.String(),
		ContentType:        document.contentType,
		CanonicalURLs:      document.canonicals,
		RobotsMeta:         document.robotsMeta,
		RobotsHeaders:      resp.Header.Values("X-Robots-Tag"),
		HasHTTPS:           resp.Request.URL.Scheme == "https",
		ViewportDeclared:   document.viewport,
		ResponsiveDesign:   document.viewport,
		MeasurementStatus:  "partial",
		MeasurementBasis:   "HTTP request start to response body read completion; one request, no browser, device, cache, or repeat-run controls.",
		ResponseTransferMS: &responseTransferMS,
		Missing:            []string{"browser_render_time", "core_web_vitals"},
		StatusCode:         resp.StatusCode,
		MetaTags:           document.meta,
		Headers:            document.headings,
	}
}

func (seo *SEOProcessor) performContentAudit(document auditDocument) ContentAuditResults {
	visibleText := strings.Join(document.visibleText, " ")
	return ContentAuditResults{
		WordCount:        len(strings.Fields(visibleText)),
		ReadabilityScore: seo.calculateReadability(visibleText),
		KeywordDensity:   0.0, // Will be calculated per keyword
		InternalLinks:    document.internalLinks,
		ExternalLinks:    document.externalLinks,
		Images:           document.images,
		ImagesWithAlt:    document.imagesWithAlt,
		Headers:          document.headings,
	}
}

func (seo *SEOProcessor) performPerformanceAudit(firstByte time.Duration) PerformanceAuditResults {
	// The HTTP round trip provides a real response-header timing. It says nothing
	// about browser rendering, mobile performance or DOMContentLoaded.
	if firstByte < 0 {
		firstByte = 0
	}
	firstByteMS := firstByte.Milliseconds()
	return PerformanceAuditResults{
		Status:    "partial",
		Basis:     "HTTP request start to response headers; one request, no browser, device, cache, or repeat-run controls.",
		Missing:   []string{"page_speed", "mobile_score", "dom_content_load_ms"},
		FirstByte: &firstByteMS,
	}
}

func (seo *SEOProcessor) stripHTML(content string) string {
	// Simple HTML tag removal
	htmlRegex := regexp.MustCompile(`<[^>]+>`)
	return htmlRegex.ReplaceAllString(content, " ")
}

func (seo *SEOProcessor) calculateReadability(content string) int {
	// Simplified Flesch Reading Ease calculation
	text := seo.stripHTML(content)
	sentences := strings.FieldsFunc(text, func(c rune) bool {
		return c == '.' || c == '!' || c == '?'
	})
	words := strings.Fields(text)

	if len(sentences) == 0 || len(words) == 0 {
		return 50
	}

	avgSentenceLength := float64(len(words)) / float64(len(sentences))
	score := 206.835 - (1.015 * avgSentenceLength) - (84.6 * 1.5) // Simplified syllable count

	return int(math.Max(0, math.Min(100, score)))
}

func (seo *SEOProcessor) analyzeContentStructure(content string) ContentAnalysis {
	words := strings.Fields(seo.stripHTML(content))
	sentences := strings.FieldsFunc(content, func(c rune) bool {
		return c == '.' || c == '!' || c == '?'
	})
	paragraphs := strings.Split(content, "\n\n")

	// Filter empty elements
	sentences = seo.filterEmptyStrings(sentences)
	paragraphs = seo.filterEmptyStrings(paragraphs)

	var avgWordsPerSentence, avgSentencesPerParagraph int
	if len(sentences) > 0 {
		avgWordsPerSentence = len(words) / len(sentences)
	}
	if len(paragraphs) > 0 {
		avgSentencesPerParagraph = len(sentences) / len(paragraphs)
	}

	return ContentAnalysis{
		WordCount:                len(words),
		SentenceCount:            len(sentences),
		ParagraphCount:           len(paragraphs),
		AvgWordsPerSentence:      avgWordsPerSentence,
		AvgSentencesPerParagraph: avgSentencesPerParagraph,
		ReadabilityScore:         float64(seo.calculateReadability(content)),
	}
}

func (seo *SEOProcessor) analyzeKeywordUsage(content string, keywords []string) map[string]KeywordMetrics {
	analysis := make(map[string]KeywordMetrics)
	contentLower := strings.ToLower(content)
	words := strings.Fields(seo.stripHTML(content))
	firstParagraph := ""

	// Get first paragraph
	paragraphs := strings.Split(content, "\n\n")
	if len(paragraphs) > 0 {
		firstParagraph = strings.ToLower(paragraphs[0])
	}

	for _, keyword := range keywords {
		keywordLower := strings.ToLower(keyword)

		// Count occurrences
		count := strings.Count(contentLower, keywordLower)

		// Calculate density
		density := 0.0
		if len(words) > 0 {
			density = (float64(count) / float64(len(words))) * 100
		}

		// Check positioning
		inTitle := strings.Contains(content[:min(100, len(content))], keywordLower)
		inFirstParagraph := strings.Contains(firstParagraph, keywordLower)

		// Calculate prominence score
		prominenceScore := seo.calculateProminenceScore(count, density, inTitle, inFirstParagraph)

		analysis[keyword] = KeywordMetrics{
			Count:            count,
			Density:          density,
			InTitle:          inTitle,
			InFirstParagraph: inFirstParagraph,
			ProminenceScore:  prominenceScore,
		}
	}

	return analysis
}

func (seo *SEOProcessor) calculateProminenceScore(count int, density float64, inTitle, inFirstParagraph bool) float64 {
	score := 0.0

	// Base score from density (optimal 1-3%)
	if density >= 1.0 && density <= 3.0 {
		score += 40.0
	} else if density > 0.5 && density < 1.0 {
		score += 20.0
	} else if density > 3.0 && density < 5.0 {
		score += 15.0
	}

	// Bonus for positioning
	if inTitle {
		score += 30.0
	}
	if inFirstParagraph {
		score += 20.0
	}

	// Bonus for frequency
	if count >= 5 {
		score += 10.0
	} else if count >= 2 {
		score += 5.0
	}

	return math.Min(100.0, score)
}

func (seo *SEOProcessor) identifyContentIssues(contentAnalysis ContentAnalysis, keywordAnalysis map[string]KeywordMetrics, contentType string) []string {
	var issues []string

	// Word count issues
	minWords := 300
	maxWords := 3000
	if contentType == "blog" {
		minWords = 500
		maxWords = 2500
	}

	if contentAnalysis.WordCount < minWords {
		issues = append(issues, fmt.Sprintf("Content is too short (%d words, minimum %d)", contentAnalysis.WordCount, minWords))
	}
	if contentAnalysis.WordCount > maxWords {
		issues = append(issues, fmt.Sprintf("Content might be too long (%d words, maximum %d)", contentAnalysis.WordCount, maxWords))
	}

	// Readability issues
	if contentAnalysis.ReadabilityScore < 30 {
		issues = append(issues, "Content is difficult to read")
	}

	// Sentence length issues
	if contentAnalysis.AvgWordsPerSentence > 25 {
		issues = append(issues, "Sentences are too long on average")
	}

	// Structure issues
	if contentAnalysis.ParagraphCount < 3 {
		issues = append(issues, "Not enough paragraphs for good structure")
	}

	// Keyword issues
	for keyword, metrics := range keywordAnalysis {
		if metrics.Density < 0.5 {
			issues = append(issues, fmt.Sprintf("Keyword '%s' density too low (%.2f%%)", keyword, metrics.Density))
		}
		if metrics.Density > 5.0 {
			issues = append(issues, fmt.Sprintf("Keyword '%s' density too high (%.2f%%) - keyword stuffing", keyword, metrics.Density))
		}
		if !metrics.InFirstParagraph {
			issues = append(issues, fmt.Sprintf("Keyword '%s' not in first paragraph", keyword))
		}
	}

	return issues
}

func (seo *SEOProcessor) generateContentRecommendations(contentAnalysis ContentAnalysis, keywordAnalysis map[string]KeywordMetrics, contentType string) []string {
	var recommendations []string

	// Content length recommendations
	if contentAnalysis.WordCount < 500 {
		recommendations = append(recommendations, "Add more content to reach at least 500 words")
	}

	// Readability recommendations
	if contentAnalysis.ReadabilityScore < 50 {
		recommendations = append(recommendations, "Simplify sentences and use shorter words to improve readability")
	}

	// Structure recommendations
	if contentAnalysis.AvgWordsPerSentence > 20 {
		recommendations = append(recommendations, "Break up long sentences for better readability")
	}

	// Keyword recommendations
	for keyword, metrics := range keywordAnalysis {
		if metrics.ProminenceScore < 50 {
			recommendations = append(recommendations, fmt.Sprintf("Improve prominence of keyword '%s' by using it in title and first paragraph", keyword))
		}
	}

	// General recommendations
	recommendations = append(recommendations, "Use header tags (H1, H2, H3) to structure content")
	recommendations = append(recommendations, "Add internal links to related content")
	recommendations = append(recommendations, "Optimize images with descriptive alt text")

	return recommendations
}

func (seo *SEOProcessor) calculateContentScore(contentAnalysis ContentAnalysis, keywordAnalysis map[string]KeywordMetrics, issues []string) int {
	score := 100

	// Deduct points for issues
	score -= len(issues) * 10

	// Bonus for good readability
	if contentAnalysis.ReadabilityScore > 60 {
		score += 10
	}

	// Bonus for good keyword optimization
	totalProminence := 0.0
	for _, metrics := range keywordAnalysis {
		totalProminence += metrics.ProminenceScore
	}
	if len(keywordAnalysis) > 0 {
		avgProminence := totalProminence / float64(len(keywordAnalysis))
		if avgProminence > 70 {
			score += 15
		} else if avgProminence > 50 {
			score += 10
		}
	}

	return int(math.Max(0, math.Min(100, float64(score))))
}

func (seo *SEOProcessor) compareWebsites(yours, competitor *SEOAuditResponse) CompetitorComparison {
	if yours.Status != "success" || competitor.Status != "success" {
		reason := "A successful fetch for both pages is required to compare audit scores, visible text, or technical checks."
		missing := func(basis string) CompetitorMetric {
			return CompetitorMetric{Status: "missing", Basis: basis + "; " + reason}
		}
		return CompetitorComparison{
			SEOScore: missing("rule-based audit score"), ContentQuality: missing("extracted visible-text word count"),
			TechnicalSEO: missing("four observed technical checks"), UserExperience: missing("browser performance measurements"),
			Keywords: CompetitorKeywords{
				SharedKeywords: []string{}, YourUnique: []string{}, TheirUnique: []string{}, Gaps: []string{},
				Status: "missing", Reason: "No keyword-extraction source is configured; no overlap, unique terms, or gaps were inferred.",
			},
		}
	}
	return CompetitorComparison{
		SEOScore:       seo.comparableOptionalMetric(yours.Score, competitor.Score, "provisional audit heuristic"),
		ContentQuality: seo.comparableMetric(yours.ContentAudit.WordCount, competitor.ContentAudit.WordCount, "extracted visible-text word count"),
		TechnicalSEO:   seo.comparableMetric(seo.calculateTechnicalScore(yours.TechnicalAudit), seo.calculateTechnicalScore(competitor.TechnicalAudit), "four observed checks: HTTPS, viewport, HTTP 200, title present"),
		UserExperience: CompetitorMetric{
			Status: "unavailable",
		},
		Keywords: CompetitorKeywords{
			SharedKeywords: []string{},
			YourUnique:     []string{},
			TheirUnique:    []string{},
			Gaps:           []string{},
			Status:         "missing",
			Reason:         "No keyword-extraction source is configured; no overlap, unique terms, or gaps were inferred.",
		},
	}
}

func (seo *SEOProcessor) comparableMetric(yours, competitor int, basis string) CompetitorMetric {
	difference := abs(yours - competitor)
	return CompetitorMetric{
		Yours: &yours, Competitor: &competitor,
		Winner: seo.getWinner(yours, competitor), Difference: &difference,
		Status: "observed", Basis: basis,
	}
}

func (seo *SEOProcessor) comparableOptionalMetric(yours, competitor *int, basis string) CompetitorMetric {
	if yours == nil || competitor == nil {
		return CompetitorMetric{Status: "missing", Basis: basis + "; one or both audits did not produce a score"}
	}
	return seo.comparableMetric(*yours, *competitor, basis)
}

func (seo *SEOProcessor) calculateTechnicalScore(technical TechnicalAuditResults) int {
	score := 0
	if technical.HasHTTPS {
		score += 25
	}
	if technical.ResponsiveDesign {
		score += 25
	}
	if technical.StatusCode == 200 {
		score += 25
	}
	if technical.MetaTags.Title != "" {
		score += 25
	}
	return score
}

func (seo *SEOProcessor) identifyOpportunities(yours, competitor *SEOAuditResponse) []string {
	var opportunities []string
	if yours.Status != "success" || competitor.Status != "success" {
		return opportunities
	}

	if competitor.Score != nil && yours.Score != nil && *competitor.Score > *yours.Score {
		opportunities = append(opportunities, "Overall SEO score can be improved")
	}
	if competitor.ContentAudit.WordCount > yours.ContentAudit.WordCount {
		opportunities = append(opportunities, "Review the extracted visible-text word-count difference")
	}
	if seo.calculateTechnicalScore(yours.TechnicalAudit) < seo.calculateTechnicalScore(competitor.TechnicalAudit) {
		opportunities = append(opportunities, "Review observed technical checks where competitor is stronger")
	}

	return opportunities
}

func (seo *SEOProcessor) identifyThreats(yours, competitor *SEOAuditResponse) []string {
	var threats []string
	if yours.Status != "success" || competitor.Status != "success" {
		return threats
	}

	if competitor.Score != nil && yours.Score != nil && *competitor.Score > *yours.Score+20 {
		threats = append(threats, "Competitor's provisional audit heuristic score is more than 20 points higher")
	}
	if competitor.ContentAudit.WordCount > yours.ContentAudit.WordCount*2 {
		threats = append(threats, "Competitor page has more than twice the extracted visible text")
	}

	return threats
}

func (seo *SEOProcessor) generateCompetitorRecommendations(comparison CompetitorComparison, opportunities, threats []string) []string {
	var recommendations []string

	if comparison.SEOScore.Winner == "competitor" {
		recommendations = append(recommendations, "Focus on improving overall SEO score")
	}
	if comparison.ContentQuality.Winner == "competitor" {
		recommendations = append(recommendations, "Review the measured visible-text difference before changing content")
	}
	if comparison.UserExperience.Winner == "competitor" {
		recommendations = append(recommendations, "Optimize page speed and user experience")
	}

	recommendations = append(recommendations,
		"Connect a keyword source before claiming overlap or gaps",
		"Review source-page differences before changing content",
		"Use repeatable browser measurements before comparing user experience")

	return recommendations
}

func (seo *SEOProcessor) calculateCompetitorScore(yours, competitor *SEOAuditResponse) CompetitorScore {
	if yours.Status != "success" || competitor.Status != "success" || yours.Score == nil || competitor.Score == nil {
		return CompetitorScore{Status: "missing", Basis: "both successfully fetched pages are required to compare heuristic scores"}
	}
	yourScore := *yours.Score
	competitorScore := *competitor.Score

	strengths := []string{}
	weaknesses := []string{}

	if yours.ContentAudit.WordCount > competitor.ContentAudit.WordCount {
		strengths = append(strengths, "More extracted visible text")
	} else if yours.ContentAudit.WordCount < competitor.ContentAudit.WordCount {
		weaknesses = append(weaknesses, "Less extracted visible text")
	}

	result := CompetitorScore{
		Status:     "missing",
		Basis:      "relative share of two rule-based audit heuristic scores; not a ranking or market measure",
		Strengths:  strengths,
		Weaknesses: weaknesses,
	}
	if yourScore+competitorScore > 0 {
		overall := int((float64(yourScore) / float64(yourScore+competitorScore)) * 100)
		result.Overall = &overall
		result.Status = "available"
	}
	return result
}

func (seo *SEOProcessor) collectSEOIssues(technical TechnicalAuditResults, content ContentAuditResults, html bool) []SEOIssue {
	issues := make([]SEOIssue, 0)
	add := func(code, issueType, severity, description string, impact int) {
		issues = append(issues, SEOIssue{Code: code, Type: issueType, Severity: severity, Description: description, Impact: impact})
	}
	if technical.StatusCode != http.StatusOK {
		add("unexpected_http_status", "indexability", "critical", fmt.Sprintf("Final response is HTTP %d", technical.StatusCode), 40)
	}
	if !html {
		add("non_html_response", "content", "high", "Response has no auditable HTML document", 30)
		return issues
	}
	if !technical.HasHTTPS {
		add("http_without_tls", "security", "high", "Final URL uses HTTP", 20)
	}
	if technical.MetaTags.Title == "" {
		add("missing_title", "meta", "critical", "HTML head has no nonempty title", 25)
	}
	if technical.MetaTags.Description == "" {
		add("missing_description", "meta", "medium", "HTML head has no nonempty meta description", 5)
	}
	switch len(technical.CanonicalURLs) {
	case 0:
		add("missing_canonical", "indexability", "medium", "HTML head has no explicit canonical URL", 5)
	case 1:
		if technical.CanonicalURLs[0] == "" {
			add("invalid_canonical", "indexability", "high", "Canonical link has no valid HTTP(S) URL", 10)
		} else if technical.CanonicalURLs[0] != technical.FinalURL {
			add("canonical_points_elsewhere", "indexability", "medium", "Canonical differs from final URL; review against intended canonical", 5)
		}
	default:
		add("multiple_canonicals", "indexability", "high", "HTML head declares multiple canonical links", 10)
	}
	if hasNoIndex(technical.RobotsMeta) || hasNoIndex(technical.RobotsHeaders) {
		add("noindex_declared", "indexability", "high", "An observed crawler directive declares noindex; compare with intended visibility", 20)
	}
	if content.ImagesWithAlt < content.Images {
		add("missing_image_alt", "content", "medium", "Some images have no alt attribute", 5)
	}
	return issues
}

func hasNoIndex(directives []string) bool {
	for _, directive := range directives {
		for _, token := range strings.Split(strings.ToLower(directive), ",") {
			// The optional prefix identifies a crawler for this directive.
			_, value, found := strings.Cut(strings.TrimSpace(token), ":")
			if found {
				token = value
			}
			if value := strings.TrimSpace(token); value == "noindex" || value == "none" {
				return true
			}
		}
	}
	return false
}

func (seo *SEOProcessor) calculateSEOScore(technical TechnicalAuditResults, issues []SEOIssue) int {
	score := 100

	// Deduct points for issues
	for _, issue := range issues {
		score -= issue.Impact
	}

	// Bonus points for good practices
	if technical.HasHTTPS {
		score += 5
	}
	if technical.MetaTags.TitleLength > 30 && technical.MetaTags.TitleLength < 60 {
		score += 5
	}
	return int(math.Max(0, math.Min(100, float64(score))))
}

// Utility functions
func (seo *SEOProcessor) filterEmptyStrings(slice []string) []string {
	var result []string
	for _, s := range slice {
		if strings.TrimSpace(s) != "" {
			result = append(result, strings.TrimSpace(s))
		}
	}
	return result
}

func (seo *SEOProcessor) getWinner(yours, competitor int) string {
	if yours > competitor {
		return "yours"
	} else if competitor > yours {
		return "competitor"
	}
	return "tie"
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
