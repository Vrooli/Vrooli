package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	"google.golang.org/protobuf/encoding/protojson"
)

type bookArtRecipe struct {
	ID             string          `json:"id"`
	Status         string          `json:"status"`
	FinalResultRef string          `json:"final_result_ref"`
	Error          string          `json:"error,omitempty"`
	Stages         []bookArtStage  `json:"stages"`
}

type bookArtStage struct {
	Index      int               `json:"index"`
	Operation  string            `json:"operation"`
	State      string            `json:"state"`
	OutputRef  string            `json:"output_ref,omitempty"`
	ResultMeta map[string]string `json:"result_meta,omitempty"`
}

type bookArtReceipt struct {
	RecipeID       string            `json:"recipe_id"`
	Status         string            `json:"status"`
	Output         string            `json:"output"`
	WidthPixels    int               `json:"width_px"`
	HeightPixels   int               `json:"height_px"`
	DPI            float64           `json:"dpi"`
	ResolvedParams map[string]string `json:"resolved_params"`
	Stages         []bookArtStage    `json:"stages"`
}

func isBookArtPreset(operation string) bool {
	return strings.HasPrefix(operation, "book_art_")
}

// runBookArtRecipe makes the existing durable recipe route the single CLI
// entry point for book art. The coordinator owns generation, upscale and print
// preparation; the CLI only waits, downloads its retained result and reports it.
func runBookArtRecipe(ctx cliapp.RunContext, core *cliapp.ScenarioApp, preset string, params *aiv1.AIParams, widthIn, heightIn float64) error {
	out := strings.TrimSpace(ctx.Flag("out"))
	wait := boolOr(ctx, "wait")
	if wait && out == "" {
		return fmt.Errorf("--out is required with --wait for a book-art recipe")
	}
	operationID := strings.TrimSpace(ctx.Flag("operation-id"))
	if operationID == "" {
		generatedID, err := randomUUID()
		if err != nil {
			return fmt.Errorf("create recipe operation id: %w", err)
		}
		operationID = generatedID
	}
	paramJSON, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode recipe parameters: %w", err)
	}
	requestBody, err := json.Marshal(map[string]any{
		"operation_id": operationID,
		"preset_id":    preset,
		"params":       json.RawMessage(paramJSON),
		"width_in":     widthIn,
		"height_in":    heightIn,
	})
	if err != nil {
		return fmt.Errorf("encode recipe request: %w", err)
	}
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, 0)
	recipe, err := recipeRequest(context.Background(), client, baseURL, http.MethodPost, "/api/v1/recipes", requestBody)
	if err != nil {
		return err
	}
	if !wait {
		return renderBookArtSubmission(ctx, recipe)
	}
	for recipe.Status == "running" {
		time.Sleep(500 * time.Millisecond)
		recipe, err = recipeRequest(context.Background(), client, baseURL, http.MethodGet, "/api/v1/recipes/"+recipe.ID, nil)
		if err != nil {
			return err
		}
	}
	if recipe.Status != "completed" || recipe.FinalResultRef == "" {
		if recipe.Error == "" {
			recipe.Error = "recipe ended without a retained print-ready result"
		}
		return fmt.Errorf("book-art recipe %s %s: %s", recipe.ID, recipe.Status, recipe.Error)
	}
	data, err := fetchBlob(core, recipe.FinalResultRef)
	if err != nil {
		return err
	}
	width, height, dpi, err := validatePrintPNG(data, widthIn, heightIn)
	if err != nil {
		return err
	}
	if len(recipe.Stages) != 3 {
		return fmt.Errorf("book-art recipe %s completed with %d stages; expected generate → upscale → print_prep", recipe.ID, len(recipe.Stages))
	}
	wantStages := []string{"text_to_image", "upscale", "print_prep"}
	for i, stage := range recipe.Stages {
		if stage.Operation != wantStages[i] || stage.State != "succeeded" {
			return fmt.Errorf("book-art recipe %s has unexpected stage %d: %s (%s)", recipe.ID, i, stage.Operation, stage.State)
		}
	}
	resolved := resolvedPrintParams(recipe.Stages[2].ResultMeta)
	for _, key := range []string{"dpi", "width_px", "height_px", "ink_coverage"} {
		if resolved[key] == "" {
			return fmt.Errorf("book-art recipe %s is missing resolved print parameter %q", recipe.ID, key)
		}
	}
	if resolved["width_px"] != strconv.Itoa(width) || resolved["height_px"] != strconv.Itoa(height) || parseFloat(resolved["dpi"]) < 300 {
		return fmt.Errorf("book-art recipe %s resolved print parameters do not match its PNG output", recipe.ID)
	}
	written := pathForContent(out, data)
	if err := os.WriteFile(written, data, 0o644); err != nil {
		return fmt.Errorf("write output %q: %w", written, err)
	}
	receipt := bookArtReceipt{
		RecipeID: recipe.ID, Status: recipe.Status, Output: written,
		WidthPixels: width, HeightPixels: height, DPI: dpi,
		ResolvedParams: resolved,
		Stages:         recipe.Stages,
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), receipt)
	}
	steps := make([]string, 0, len(recipe.Stages))
	for _, stage := range recipe.Stages {
		steps = append(steps, fmt.Sprintf("%s (%s)", stage.Operation, stage.State))
	}
	resolvedJSON, _ := json.Marshal(receipt.ResolvedParams)
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Print-ready PNG %s (%d × %d px, %.0f dpi)", written, width, height, dpi), "Steps: " + strings.Join(steps, " → ")},
		Changes: []string{fmt.Sprintf("recipe: %s", recipe.ID), "resolved_params: " + string(resolvedJSON)},
	})
}

func parseFloat(value string) float64 {
	parsed, _ := strconv.ParseFloat(value, 64)
	return parsed
}

func resolvedPrintParams(meta map[string]string) map[string]string {
	resolved := make(map[string]string)
	for key, value := range meta {
		if strings.HasPrefix(key, "resolved_") {
			resolved[strings.TrimPrefix(key, "resolved_")] = value
		}
	}
	return resolved
}

func randomUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16]), nil
}

func recipeRequest(ctx context.Context, client connect.HTTPClient, baseURL, method, endpoint string, body []byte) (bookArtRecipe, error) {
	var recipe bookArtRecipe
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(baseURL, "/")+endpoint, bytes.NewReader(body))
	if err != nil {
		return recipe, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return recipe, fmt.Errorf("%s book-art recipe: %w", strings.ToLower(method), err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return recipe, fmt.Errorf("book-art recipe API returned %d: %s", response.StatusCode, strings.TrimSpace(string(message)))
	}
	if err := json.NewDecoder(response.Body).Decode(&recipe); err != nil {
		return recipe, fmt.Errorf("decode book-art recipe response: %w", err)
	}
	return recipe, nil
}

func validatePrintPNG(data []byte, widthIn, heightIn float64) (int, int, float64, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("print_prep result is not a PNG: %w", err)
	}
	wantWidth, wantHeight := int(math.Round(widthIn*300)), int(math.Round(heightIn*300))
	if config.Width != wantWidth || config.Height != wantHeight {
		return 0, 0, 0, fmt.Errorf("print_prep returned %d × %d px; expected %d × %d px for the placed size at 300 dpi", config.Width, config.Height, wantWidth, wantHeight)
	}
	dpi, ok := pngDPI(data)
	if !ok || dpi < 300 {
		return 0, 0, 0, fmt.Errorf("print_prep PNG resolution is %.2f dpi; expected at least 300 dpi", dpi)
	}
	return config.Width, config.Height, dpi, nil
}

func pngDPI(data []byte) (float64, bool) {
	for offset := 8; offset+12 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		end := offset + 12 + length
		if length < 0 || end > len(data) {
			return 0, false
		}
		if string(data[offset+4:offset+8]) == "pHYs" && length == 9 && data[offset+16] == 1 {
			pixelsPerMeter := binary.BigEndian.Uint32(data[offset+8 : offset+12])
			return float64(pixelsPerMeter) * 0.0254, true
		}
		offset = end
	}
	return 0, false
}

func renderBookArtSubmission(ctx cliapp.RunContext, recipe bookArtRecipe) error {
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), recipe)
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Book-art recipe %s is %s", recipe.ID, recipe.Status)},
		Changes: []string{"stages: generate → upscale → print_prep", "add --wait --out <path.png> to download the final print-ready PNG"},
	})
}
