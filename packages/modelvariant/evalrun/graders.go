package evalrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/vrooli/packages/prosedetect"
)

type graderSet struct {
	schemas      map[string]*jsonschema.Schema
	regexes      map[string]*regexp.Regexp
	calibrations map[string]prosedetect.Calibration
	defaultCal   prosedetect.Calibration
}

func newGraders(suite Suite) (*graderSet, error) {
	set := &graderSet{schemas: map[string]*jsonschema.Schema{}, regexes: map[string]*regexp.Regexp{}, calibrations: map[string]prosedetect.Calibration{}}
	if suite.DetectorCalibration != "" {
		calibration, err := prosedetect.LoadCalibration(suite.DetectorCalibration)
		if err != nil {
			return nil, fmt.Errorf("suite detector_calibration: %w", err)
		}
		set.defaultCal = calibration
	} else {
		calibration, err := prosedetect.DefaultCalibration()
		if err != nil {
			return nil, err
		}
		set.defaultCal = calibration
	}
	for _, evalCase := range suite.Cases {
		switch evalCase.Grader.Kind {
		case "regex":
			compiled, err := regexp.Compile(evalCase.Grader.Value)
			if err != nil {
				return nil, fmt.Errorf("case %q regex: %w", evalCase.ID, err)
			}
			set.regexes[evalCase.ID] = compiled
		case "json_schema":
			compiler := jsonschema.NewCompiler()
			resource := "mem://evalrun/" + evalCase.ID + ".json"
			if err := compiler.AddResource(resource, strings.NewReader(evalCase.Grader.Value)); err != nil {
				return nil, fmt.Errorf("case %q json schema: %w", evalCase.ID, err)
			}
			compiled, err := compiler.Compile(resource)
			if err != nil {
				return nil, fmt.Errorf("case %q json schema: %w", evalCase.ID, err)
			}
			set.schemas[evalCase.ID] = compiled
		case "detector":
			if evalCase.Grader.Value != "" {
				if _, err := set.calibration(evalCase.Grader.Value); err != nil {
					return nil, fmt.Errorf("case %q detector: %w", evalCase.ID, err)
				}
			}
		}
	}
	return set, nil
}

// calibration resolves a case's calibration value: an explicit file, else the
// suite default (or the shipped prior). Results are cached by path.
func (g *graderSet) calibration(path string) (prosedetect.Calibration, error) {
	if path == "" {
		return g.defaultCal, nil
	}
	if cached, ok := g.calibrations[path]; ok {
		return cached, nil
	}
	loaded, err := prosedetect.LoadCalibration(path)
	if err != nil {
		return prosedetect.Calibration{}, err
	}
	g.calibrations[path] = loaded
	return loaded, nil
}

func (g *graderSet) grade(ctx context.Context, evalCase Case, output string) (bool, string, error) {
	switch evalCase.Grader.Kind {
	case "exact":
		left, right := strings.TrimSpace(output), strings.TrimSpace(evalCase.Grader.Value)
		if evalCase.Grader.IgnoreCase {
			left, right = strings.ToLower(left), strings.ToLower(right)
		}
		if left == right {
			return true, "exact match", nil
		}
		return false, "output did not match exactly", nil
	case "contains":
		left, right := output, evalCase.Grader.Value
		if evalCase.Grader.IgnoreCase {
			left, right = strings.ToLower(left), strings.ToLower(right)
		}
		if strings.Contains(left, right) {
			return true, "required text present", nil
		}
		return false, "required text missing", nil
	case "regex":
		if g.regexes[evalCase.ID].MatchString(output) {
			return true, "regex matched", nil
		}
		return false, "regex did not match", nil
	case "json_schema":
		body := extractJSON(output)
		var decoded any
		if err := json.Unmarshal([]byte(body), &decoded); err != nil {
			return false, "output is not valid JSON", nil
		}
		if err := g.schemas[evalCase.ID].Validate(decoded); err != nil {
			return false, "output did not satisfy the schema", nil
		}
		return true, "schema satisfied", nil
	case "numeric":
		want, err := strconv.ParseFloat(strings.TrimSpace(evalCase.Grader.Value), 64)
		if err != nil {
			return false, "", fmt.Errorf("case %q numeric expected value: %w", evalCase.ID, err)
		}
		got, ok := firstNumber(output)
		if !ok {
			return false, "output has no number", nil
		}
		if abs(got-want) <= evalCase.Grader.Tolerance {
			return true, "numeric value within tolerance", nil
		}
		return false, fmt.Sprintf("numeric value %.6g is outside %.6g of %.6g", got, evalCase.Grader.Tolerance, want), nil
	case "command":
		command := exec.CommandContext(ctx, evalCase.Grader.Command[0], evalCase.Grader.Command[1:]...)
		command.Stdin = strings.NewReader(output)
		var stderr strings.Builder
		command.Stderr = &stderr
		err := command.Run()
		if err == nil {
			return true, "command grader accepted", nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return false, "command grader rejected: " + strings.TrimSpace(stderr.String()), nil
		}
		return false, "", fmt.Errorf("case %q command grader: %w", evalCase.ID, err)
	case "rewrite_v2":
		return instructionalRewriteGrade(evalCase.Input, output)
	case "rewrite_v1":
		return rewriteGrade(evalCase.Input, output)
	case "slop":
		if matched, phrase := slopMatch(output, evalCase.Grader.Value); matched {
			return false, "output contains slop phrase: " + phrase, nil
		}
		return true, "no slop phrase detected", nil
	case "detector":
		calibration, err := g.calibration(evalCase.Grader.Value)
		if err != nil {
			return false, "", fmt.Errorf("case %q detector: %w", evalCase.ID, err)
		}
		reading := prosedetect.Score(calibration, output)
		if reading.InsufficientEvidence {
			return false, fmt.Sprintf("insufficient text to certify as human (%d words < %d)", reading.Words, calibration.MinWords), nil
		}
		if reading.Flagged {
			return false, fmt.Sprintf("output reads AI-generated (%.3f >= %.3f)", reading.AILikelihood, calibration.Thresholds.Flag), nil
		}
		return true, fmt.Sprintf("reads not-AI (%.3f)", reading.AILikelihood), nil
	default:
		return false, "", fmt.Errorf("case %q unknown grader %q", evalCase.ID, evalCase.Grader.Kind)
	}
}

var jsonFence = regexp.MustCompile("(?s)^```(?:json)?\\s*(.*?)\\s*```$")

func extractJSON(output string) string {
	trimmed := strings.TrimSpace(output)
	if match := jsonFence.FindStringSubmatch(trimmed); len(match) == 2 {
		return match[1]
	}
	if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			return trimmed[start : end+1]
		}
	}
	return trimmed
}

var numberPattern = regexp.MustCompile(`[-+]?(?:\d+\.?\d*|\.\d+)`)

func firstNumber(output string) (float64, bool) {
	for _, candidate := range numberPattern.FindAllString(output, -1) {
		if value, err := strconv.ParseFloat(candidate, 64); err == nil {
			return value, true
		}
	}
	return 0, false
}

func abs(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}
