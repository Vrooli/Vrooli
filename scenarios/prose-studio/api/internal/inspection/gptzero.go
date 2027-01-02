package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

// GPTZero reports document-class probabilities, not fractions of the text.
// https://docs.gptzero.me/quickstart/
type GPTZero struct {
	Client *http.Client
	APIKey string
}

func (g GPTZero) Name() string    { return "gptzero" }
func (g GPTZero) Available() bool { return strings.TrimSpace(g.APIKey) != "" }
func (g GPTZero) Detect(ctx context.Context, text string) DetectorResult {
	result := DetectorResult{Name: g.Name(), Status: "unavailable", Detail: "GPTZERO_API_KEY is not configured. No text sent."}
	if !g.Available() {
		return result
	}
	if utf8.RuneCountInString(text) > 150000 {
		return DetectorResult{Name: g.Name(), Status: "error", Detail: "GPTZero accepts at most 150,000 characters per request. No text was sent; shorten the document and retry."}
	}
	result.Status = "error"
	result.Detail = "GPTZero request failed."
	body, _ := json.Marshal(map[string]string{"document": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.gptzero.me/v2/predict/text", bytes.NewReader(body))
	if err != nil {
		return result
	}
	req.Header.Set("x-api-key", g.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := detectorClient(g.Client).Do(req)
	if err != nil {
		return result
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		result.Detail = "GPTZero returned HTTP " + resp.Status
		return result
	}
	return g.classification(resp.Body)
}

func (g GPTZero) classification(body io.Reader) DetectorResult {
	result := DetectorResult{Name: g.Name(), Status: "error"}
	var data struct {
		Documents []struct {
			Class  string              `json:"predicted_class"`
			Scores map[string]*float64 `json:"class_probabilities"`
		} `json:"documents"`
	}
	result.Detail = "GPTZero returned no usable document classification."
	if json.NewDecoder(io.LimitReader(body, 8<<20)).Decode(&data) != nil || len(data.Documents) != 1 {
		return result
	}
	doc := data.Documents[0]
	switch doc.Class {
	case "ai", "human", "mixed":
	default:
		return result
	}
	for _, key := range []string{"ai", "human", "mixed"} {
		if v := doc.Scores[key]; v == nil || *v < 0 || *v > 1 {
			return result
		}
	}
	result.Status = "complete"
	result.Summary = "Predicted document class · " + doc.Class
	result.Detail = "Class probabilities · AI " + formatPercent(*doc.Scores["ai"]) + " · mixed " + formatPercent(*doc.Scores["mixed"]) + " · human " + formatPercent(*doc.Scores["human"])
	return result
}
