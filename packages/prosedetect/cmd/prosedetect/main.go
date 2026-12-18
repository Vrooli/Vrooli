// Command prosedetect is the file-and-pipe interface to the detector package.
//
// It exists so callers that are not Go (the calibration fitter, prose-studio
// scripts, a shell sensor) can score text and extract the versioned feature
// vector without reimplementing the feature math. It never downloads, serves or
// trains anything; it reads text and writes JSON.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/vrooli/vrooli/packages/prosedetect"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "prosedetect:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: prosedetect <score|features|version|calibration> [flags]")
	}
	switch args[0] {
	case "score":
		return scoreCmd(args[1:])
	case "features":
		return featuresCmd(args[1:])
	case "version":
		return versionCmd(args[1:])
	case "calibration":
		return calibrationCmd(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func scoreCmd(args []string) error {
	flags := flag.NewFlagSet("score", flag.ContinueOnError)
	text := flags.String("text", "", "text to score (else --file or stdin)")
	file := flags.String("file", "", "read text from this file")
	calPath := flags.String("calibration", "", "calibration JSON (else the shipped prior)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cal := prosedetect.MustDefaultCalibration()
	if *calPath != "" {
		loaded, err := prosedetect.LoadCalibration(*calPath)
		if err != nil {
			return err
		}
		cal = loaded
	}
	body, err := readText(*text, *file)
	if err != nil {
		return err
	}
	return writeJSON(prosedetect.Score(cal, body))
}

func featuresCmd(args []string) error {
	flags := flag.NewFlagSet("features", flag.ContinueOnError)
	text := flags.String("text", "", "text to extract (else --file or stdin)")
	file := flags.String("file", "", "read text from this file")
	jsonl := flags.Bool("jsonl", false, "read {\"id\",\"text\"} objects, one per line, and echo the id")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *jsonl {
		return featuresJSONL()
	}
	body, err := readText(*text, *file)
	if err != nil {
		return err
	}
	return writeJSON(prosedetect.Features(body))
}

func featuresJSONL() error {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 1024*1024), 64*1024*1024)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var row struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return fmt.Errorf("invalid jsonl row: %w", err)
		}
		record := struct {
			ID     string                    `json:"id"`
			Vector prosedetect.FeatureVector `json:"vector"`
		}{ID: row.ID, Vector: prosedetect.Features(row.Text)}
		if err := encoder.Encode(record); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func versionCmd(args []string) error {
	cal := prosedetect.MustDefaultCalibration()
	return writeJSON(map[string]string{
		"feature_version":     prosedetect.FeatureVersion,
		"calibration_schema":  prosedetect.CalibrationSchema,
		"default_calibration": cal.ID,
	})
}

func calibrationCmd(args []string) error {
	cal := prosedetect.MustDefaultCalibration()
	return writeJSON(cal)
}

func readText(text, file string) (string, error) {
	switch {
	case text != "":
		return text, nil
	case file != "":
		body, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		return string(body), nil
	default:
		body, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", err
		}
		return string(body), nil
	}
}

func writeJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
