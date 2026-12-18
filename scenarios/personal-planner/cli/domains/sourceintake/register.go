package sourceintake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"

	"github.com/vrooli/cli-core/cliapp"

	"personal-planner/cli/internal/inputfile"
)

const root = "/api/v1/source-intake"
const maxDeliveryBytes = 64 << 10

var intentID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

type handlers struct {
	app   *cliapp.ScenarioApp
	input io.Reader
}

func Register(app *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := handlers{app: app, input: os.Stdin}
	return cliapp.LoadFromManifestPrimitives(manifest, "source-intake", map[string]cliapp.PrimitiveHandler{
		"sources": cliapp.Action(h.sources, sourcesReport),
		"list":    cliapp.Action(h.list, listReport),
		"show":    cliapp.Action(h.show, entryReport),
		"import":  cliapp.Action(h.importDelivery, entryReport),
		"preview": cliapp.Action(h.preview, previewReport),
		"accept":  cliapp.Action(h.accept, entryReport),
		"release": cliapp.Action(h.release, entryReport),
	})
}

// Keep the source owner's complete JSON document for machine consumers.
// Decode only the fields needed for human reports.
type result[T any] struct {
	report T
	raw    json.RawMessage
}

func (r result[T]) MarshalJSON() ([]byte, error) { return r.raw, nil }

func request[T any](app *cliapp.ScenarioApp, method, path string, query url.Values, input any) (result[T], error) {
	var response result[T]
	payload, err := app.RequestRoot(method, root+path, query, input)
	if err != nil {
		return response, err
	}
	if err := json.Unmarshal(payload, &response.report); err != nil {
		return response, fmt.Errorf("decode source intake response: %w", err)
	}
	response.raw = payload
	return response, nil
}

type source struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Validation  string `json:"validation"`
}

type entry struct {
	ID                 string `json:"id"`
	State              string `json:"state"`
	AllocationID       string `json:"allocationId"`
	AllocationRevision int64  `json:"allocationRevision"`
	Intent             struct {
		Title   string `json:"title"`
		Outcome string `json:"outcome"`
		Source  struct {
			SourceRevision string `json:"sourceRevision"`
		} `json:"source"`
	} `json:"intent"`
}

type placement struct {
	Date  string `json:"localDate"`
	Start int    `json:"startMinutes"`
}

type preview struct {
	placement
	Digest   string `json:"digest"`
	Duration int    `json:"durationMinutes"`
}

func (h handlers) sources(_ cliapp.OperationContext) (result[[]source], error) {
	return request[[]source](h.app, http.MethodGet, "/capabilities", nil, nil)
}

func (h handlers) list(op cliapp.OperationContext) (result[[]entry], error) {
	return request[[]entry](h.app, http.MethodGet, "/intents", sourceQuery(op), nil)
}

func (h handlers) show(op cliapp.OperationContext) (result[entry], error) {
	path, err := entryPath(op)
	if err != nil {
		return result[entry]{}, err
	}
	return request[entry](h.app, http.MethodGet, path, sourceQuery(op), nil)
}

func (h handlers) importDelivery(op cliapp.OperationContext) (result[entry], error) {
	in := h.input
	if path := op.Flag("file"); path != "-" {
		file, size, err := inputfile.Open(path)
		if err != nil {
			return result[entry]{}, fmt.Errorf("open source delivery: %w", err)
		}
		defer file.Close()
		if size > maxDeliveryBytes {
			return result[entry]{}, fmt.Errorf("source delivery exceeds %d bytes", maxDeliveryBytes)
		}
		in = file
	}
	data, err := io.ReadAll(io.LimitReader(in, maxDeliveryBytes+1))
	if err != nil {
		return result[entry]{}, fmt.Errorf("read source delivery: %w", err)
	}
	if len(data) > maxDeliveryBytes {
		return result[entry]{}, fmt.Errorf("source delivery exceeds %d bytes", maxDeliveryBytes)
	}
	return request[entry](h.app, http.MethodPost, "/intents", nil, json.RawMessage(data))
}

func (h handlers) preview(op cliapp.OperationContext) (result[preview], error) {
	path, err := entryPath(op)
	if err != nil {
		return result[preview]{}, err
	}
	slot, err := requestedPlacement(op)
	if err != nil {
		return result[preview]{}, err
	}
	return request[preview](h.app, http.MethodPost, path+"/preview", nil, slot)
}

func (h handlers) accept(op cliapp.OperationContext) (result[entry], error) {
	path, err := entryPath(op)
	if err != nil {
		return result[entry]{}, err
	}
	slot, err := requestedPlacement(op)
	if err != nil {
		return result[entry]{}, err
	}
	return request[entry](h.app, http.MethodPost, path+"/apply", nil, struct {
		placement
		Digest string `json:"digest"`
		Key    string `json:"idempotencyKey"`
	}{slot, op.Flag("digest"), op.Flag("idempotency-key")})
}

func (h handlers) release(op cliapp.OperationContext) (result[entry], error) {
	path, err := entryPath(op)
	if err != nil {
		return result[entry]{}, err
	}
	revision, err := strconv.ParseInt(op.Flag("revision"), 10, 64)
	if err != nil || revision < 1 {
		return result[entry]{}, fmt.Errorf("revision must be a positive integer")
	}
	return request[entry](h.app, http.MethodPost, path+"/release", nil, struct {
		Revision int64  `json:"allocationRevision"`
		Key      string `json:"idempotencyKey"`
	}{revision, op.Flag("idempotency-key")})
}

func entryPath(op cliapp.OperationContext) (string, error) {
	id := op.Positional("intent-id")
	if !intentID.MatchString(id) {
		return "", fmt.Errorf("intent-id must be a Planner source intent UUID")
	}
	return "/intents/" + id, nil
}

func sourceQuery(op cliapp.OperationContext) url.Values {
	return url.Values{"source": {op.Flag("source")}}
}

func requestedPlacement(op cliapp.OperationContext) (placement, error) {
	start, err := strconv.Atoi(op.Flag("start-minute"))
	if err != nil || start < 0 || start >= 1440 {
		return placement{}, fmt.Errorf("start-minute must be from 0 to 1439")
	}
	return placement{Date: op.Flag("date"), Start: start}, nil
}

func sourcesReport(_ cliapp.OperationContext, response result[[]source]) cliapp.MutationReport {
	rows := make([]string, 0, len(response.report))
	for _, source := range response.report {
		rows = append(rows, fmt.Sprintf("%s · %s · %s", source.ID, source.DisplayName, source.Validation))
	}
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("%d scheduling sources", len(rows))}, Changes: rows}
}

func listReport(_ cliapp.OperationContext, response result[[]entry]) cliapp.MutationReport {
	rows := make([]string, 0, len(response.report))
	for _, item := range response.report {
		rows = append(rows, describeEntry(item))
	}
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("%d source intents", len(rows))}, Changes: rows}
}

func entryReport(_ cliapp.OperationContext, response result[entry]) cliapp.MutationReport {
	item := response.report
	report := cliapp.MutationReport{Result: []string{describeEntry(item)}}
	if item.AllocationID != "" {
		report.Changes = []string{fmt.Sprintf("Allocation %s at revision %d", item.AllocationID, item.AllocationRevision)}
	}
	return report
}

func previewReport(_ cliapp.OperationContext, response result[preview]) cliapp.MutationReport {
	item := response.report
	return cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Proposed %s at %02d:%02d for %d minutes", item.Date, item.Start/60, item.Start%60, item.Duration)},
		Changes: []string{"Accepted schedule is unchanged.", "Preview digest " + item.Digest},
	}
}

func describeEntry(item entry) string {
	label := item.ID + " · " + item.State + " · source revision " + item.Intent.Source.SourceRevision
	if item.Intent.Title != "" {
		label += " · " + strconv.QuoteToGraphic(item.Intent.Title)
	}
	if item.Intent.Outcome == "completed" {
		label += " · source reports completion"
	}
	return label
}
