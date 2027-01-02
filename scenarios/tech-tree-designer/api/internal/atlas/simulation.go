package atlas

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

// These are inert descriptions of a finite model. Simulations never dispatch
// owner operations, even when the supplied name looks like an address.
type simulationContract struct {
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Mode        string `json:"mode"`
	Actor       string `json:"actor"`
	Operation   string `json:"operation"`
	Item        string `json:"item"`
	Rule        string `json:"rule"`
	Guard       *bool  `json:"guard"`
	Deduplicate *bool  `json:"deduplicate"`
	Owner       string `json:"owner"`
	Required    string `json:"required"`
	Provided    string `json:"provided"`
	Payload     string `json:"payload"`
	Capacity    *int   `json:"capacity"`
}

type simulationRun struct {
	ID       string             `json:"id"`
	Revision int64              `json:"revision"`
	Subject  string             `json:"subject"`
	Contract simulationContract `json:"contract"`
	At       time.Time          `json:"at"`
	Fault    string             `json:"fault"`
	Result   string             `json:"result"`
	Previous *simulationRun     `json:"previous"`
}

func validateContract(raw json.RawMessage) error {
	var contract simulationContract
	if err := json.Unmarshal(raw, &contract); err != nil {
		return fmt.Errorf("invalid operation contract: %w", err)
	}
	return contract.validate()
}

func (c simulationContract) validate() error {
	switch c.Mode {
	case "review", "handoff", "reservation":
	default:
		return fmt.Errorf("unknown operation model %q", c.Mode)
	}
	if c.ID == "" || c.Revision < 1 || c.Guard == nil || c.Deduplicate == nil {
		return fmt.Errorf("contract requires an id, positive revision, guard and retry policy")
	}
	for _, s := range []string{c.Actor, c.Operation, c.Item, c.Rule} {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("contract requires a role, action, item and rule")
		}
	}
	if c.Capacity == nil || *c.Capacity < 0 || *c.Capacity > 999999 {
		return fmt.Errorf("starting capacity must be between 0 and 999999")
	}
	if c.Mode == "reservation" {
		_, err := c.units()
		return err
	}
	return nil
}

var requestField = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]{0,48}):(string|number|boolean)$`)

func requestFields(spec string) (map[string]string, error) {
	fields := make(map[string]string)
	for _, token := range strings.Split(spec, ",") {
		pair := requestField.FindStringSubmatch(strings.TrimSpace(token))
		if pair == nil || fields[pair[1]] != "" {
			return nil, fmt.Errorf("use unique request fields such as requestId:string, units:number")
		}
		fields[pair[1]] = pair[2]
	}
	return fields, nil
}

func (c simulationContract) units() (float64, error) {
	if strings.TrimSpace(c.Owner) == "" {
		return 0, fmt.Errorf("enter the proposed provider")
	}
	required, err := requestFields(c.Required)
	if err != nil {
		return 0, err
	}
	provided, err := requestFields(c.Provided)
	if err != nil {
		return 0, err
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(c.Payload), &body); err != nil || body == nil {
		return 0, fmt.Errorf("supply one JSON request object")
	}
	for name, target := range required {
		var actual string
		switch body[name].(type) {
		case string:
			actual = "string"
		case float64:
			actual = "number"
		case bool:
			actual = "boolean"
		}
		if provided[name] != target || actual != target {
			return 0, fmt.Errorf("request and provider must both supply %s:%s", name, target)
		}
	}
	id, _ := body["requestId"].(string)
	units, _ := body["units"].(float64)
	if required["requestId"] != "string" || strings.TrimSpace(id) == "" ||
		required["units"] != "number" || units < 1 || units != math.Trunc(units) || units > (1<<53)-1 {
		return 0, fmt.Errorf("reservation requires a nonempty requestId and positive whole units")
	}
	return units, nil
}

// Independently replay the finite fault model at the persistence boundary.
// A successful replay attests only to the outcome for the submitted inputs.
// The UI also binds the snapshot to the current release scope on every read.
func (c simulationContract) replay(fault string) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	switch fault {
	case "normal", "missing", "outage", "duplicate", "lost":
	default:
		return "", fmt.Errorf("unknown fault %q", fault)
	}
	if fault == "outage" || (fault == "missing" && *c.Guard) {
		return "Held", nil
	}
	retry := (fault == "duplicate" || fault == "lost") && !*c.Deduplicate
	if c.Mode == "reservation" {
		units, err := c.units()
		if err != nil {
			return "", err
		}
		if units > float64(*c.Capacity) {
			return "Held", nil
		}
		retry = retry && 2*units <= float64(*c.Capacity)
	}
	if retry || fault == "missing" {
		return "Counterexample", nil
	}
	return "Passed", nil
}

func validateSimulation(raw json.RawMessage) error {
	var latest simulationRun
	if err := json.Unmarshal(raw, &latest); err != nil {
		return fmt.Errorf("invalid simulation: %w", err)
	}
	if latest.Previous != nil && latest.Previous.Previous != nil {
		return fmt.Errorf("keep one comparison run, earlier runs are in world history")
	}
	for run := &latest; run != nil; run = run.Previous {
		if run.ID != latest.ID || run.ID != run.Contract.ID || run.Revision != run.Contract.Revision ||
			run.At.IsZero() || strings.TrimSpace(run.Subject) == "" {
			return fmt.Errorf("simulation requires matching contract id, revision, time and subject")
		}
		expected, err := run.Contract.replay(run.Fault)
		if err != nil {
			return err
		}
		if run.Result != expected {
			return fmt.Errorf("simulation reports %s but replay yielded %s", run.Result, expected)
		}
	}
	return nil
}
