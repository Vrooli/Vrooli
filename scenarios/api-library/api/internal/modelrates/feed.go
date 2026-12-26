// Package modelrates tracks public catalog prices separately from the
// per-request plans in pricing_tiers and Agent Manager's usage accounting.
package modelrates

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strings"
)

const (
	Source   = "https://openrouter.ai/api/v1/models"
	maxBytes = 8 << 20
)

var (
	modelID = regexp.MustCompile(`^~?[a-zA-Z0-9_.:+-]+/[a-zA-Z0-9_.:+-]+$`)
	decimal = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,18})?$`)
	invalid = errors.New("invalid public pricing feed")
)

// Rate is the default USD price per million tokens. Preserve precision and
// distinguish unavailable prices (empty strings) from explicit zero rates.
type Rate struct {
	Input       string `json:"input,omitempty"`
	Output      string `json:"output,omitempty"`
	Conditional bool   `json:"conditional"`
}
type Rates map[string]Rate

type feedModel struct {
	ID      string `json:"id"`
	Pricing struct {
		Prompt     string            `json:"prompt"`
		Completion string            `json:"completion"`
		Overrides  []json.RawMessage `json:"overrides"`
	} `json:"pricing"`
}

func perMillion(raw string) (string, error) {
	if raw == "-1" {
		return "", nil
	}
	if !decimal.MatchString(raw) {
		return "", invalid
	}
	n, ok := new(big.Rat).SetString(raw)
	if !ok {
		return "", invalid
	}
	value := n.Mul(n, big.NewRat(1000000, 1)).FloatString(12)
	return strings.TrimSuffix(strings.TrimRight(value, "0"), "."), nil
}

func decode(raw []byte) (Rates, error) {
	var data struct {
		Data []feedModel `json:"data"`
	}
	if len(raw) > maxBytes || json.Unmarshal(raw, &data) != nil || len(data.Data) == 0 || len(data.Data) > 10000 {
		return nil, invalid
	}
	result := make(Rates, len(data.Data))
	for _, model := range data.Data {
		if err := addModelRate(result, model); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func addModelRate(rates Rates, model feedModel) error {
	if _, dup := rates[model.ID]; dup || len(model.ID) > 256 || !modelID.MatchString(model.ID) {
		return invalid
	}
	input, err := perMillion(model.Pricing.Prompt)
	if err != nil {
		return err
	}
	output, err := perMillion(model.Pricing.Completion)
	if err != nil {
		return err
	}
	rates[model.ID] = Rate{Input: input, Output: output, Conditional: len(model.Pricing.Overrides) > 0}
	return nil
}
