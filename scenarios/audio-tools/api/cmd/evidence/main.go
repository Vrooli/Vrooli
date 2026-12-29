// Command evidence is the operator and CI surface for the single audio
// evidence store, its sensors, its checked selection rule, the drift canary
// and the explain-this-choice command.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"audio-tools/cmd/evidence/capture"
	"audio-tools/cmd/evidence/ops"
	"audio-tools/internal/evidence"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	args := os.Args[2:]
	var out any
	var err error
	switch command {
	case "verify-rule":
		out, err = verifyRule(args)
	case "init":
		out, err = initStore(args)
	case "ingest-rejection", "qualify":
		out, err = importControl(command, args)
	case "rollback":
		out, err = rollback(args)
	case "ingest":
		out, err = ingest(args)
	case "capture-cpu":
		out, err = captureCPU(args)
	case "apply-dictation":
		if len(args) != 0 {
			err = fmt.Errorf("apply-dictation reads a single JSON request on stdin")
		} else {
			out, err = ops.ApplyDictation(os.Stdin)
		}
	case "replay-dictation":
		out, err = replayDictation(args)
	case "compare-dictation":
		out, err = compareDictation(args)
	case "evaluate":
		out, err = evaluate(args)
	case "ingest-fallbacks":
		out, err = ingestFallbacks(args)
	case "pick":
		out, err = pick(args)
	case "remove-route-readings":
		out, err = removeRouteReadings(args)
	case "choose":
		out, err = choose(args)
	case "explain", "explain-choice":
		out, err = explain(args)
	case "canary":
		out, err = canary(args)
	case "table":
		out, err = table(args)
	case "snapshot":
		out, err = snapshot(args)
	case "record-profile":
		out, err = recordProfile(args)
	case "help", "-h", "--help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown command %q", command)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "evidence:", err)
		os.Exit(1)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, "evidence: encode output:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: evidence <command> [flags]
  verify-rule [--file rule.json]
  init --db path
  qualify --db destination --lock evidence-lock.json --result result.json
  rollback --db destination --result-sha256 HEX --reason text
  ingest-rejection --db destination --lock evidence-lock.json --result result.json
  ingest --db path (--record producer.json | --records producers.jsonl)
  capture-cpu --cohort cases.json --model whisper-small --out new-directory
  apply-dictation < request.json
  evaluate --record producer.json
  replay-dictation --plan replay.json --inputs wav-dir --out new-dir [--port 8090]
  compare-dictation --plan cohort.json --records producers.jsonl [--paired-cases] [--phrase-deltas] [--source-influence] [--word-overlap] [--text-drift] [--text-policy] [--filter-bound] [--transfer-sha256 HEX]
  ingest-fallbacks --db path --usage-db path
  pick --db path --job J --winner-take ID --loser-take ID --operator NAME [--note text]
  remove-route-readings --db path --job J --route R
  choose --db path --job J --platform P --condition C [--write-fallback]
  explain --db path --job J --platform P --condition C [--write-fallback]
  canary --db path --job J --platform P [--device-class gpu|cpu] [--trigger text] [--probe-file file.json]
  table --db path --job J --platform P --conditions gpu,cpu
  snapshot --db path
  record-profile --db path --route R --platform P --condition C --phase cold|warm|peak --latency-ms N --source RUN_ID`)
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("evidence "+name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func verifyRule(args []string) (any, error) {
	fs := newFlagSet("verify-rule")
	file := fs.String("file", "", "optional rule JSON file (defaults to embedded rule.json)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	raw := evidence.RuleSchema()
	if strings.TrimSpace(*file) != "" {
		data, err := os.ReadFile(*file)
		if err != nil {
			return nil, err
		}
		raw = data
	}
	if err := evidence.VerifyRuleBytes(raw); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, err
	}
	rule, err := evidence.ParseRule(raw)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok": true, "schema": rule.Schema, "id": rule.ID, "arithmetic": rule.Arithmetic,
		"aggregation": rule.Aggregation, "ranking": rule.Ranking, "eligibility": rule.Eligibility,
		"fallback": rule.Fallback, "dictation": rule.Dictation, "sha256": rule.SHA256(),
	}, nil
}

func openDB(args []string, name string) (*evidence.Store, []string, error) {
	fs := newFlagSet(name)
	dbPath := fs.String("db", "", "evidence SQLite database path")
	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(*dbPath) == "" {
		return nil, nil, fmt.Errorf("--db is required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, nil, err
	}
	return store, fs.Args(), nil
}

func initStore(args []string) (any, error) {
	store, _, err := openDB(args, "init")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	counts, err := ops.TableCounts(store, context.Background())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "schema": "audio-evidence-store/v1", "counts": counts}, nil
}

func ingest(args []string) (any, error) {
	fs := newFlagSet("ingest")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	recordPath := fs.String("record", "", "producer record JSON path")
	records := fs.String("records", "", "producer records in JSON Lines format")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || (*recordPath == "") == (*records == "") || fs.NArg() != 0 {
		return nil, fmt.Errorf("--db and exactly one of --record or --records are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	sensors, err := evidence.LoadSensors()
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if *recordPath != "" {
		rec, err := ops.ReadProducerFile(*recordPath)
		if err != nil {
			return nil, err
		}
		return ops.IngestProducerRecord(ctx, store, sensors, rec)
	}
	input, err := os.Open(*records)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	count, err := ops.IngestProducers(ctx, store, sensors, input)
	return map[string]int{"ingested": count}, err
}

func compareDictation(args []string) (any, error) {
	fs := newFlagSet("compare-dictation")
	transfer := fs.String("transfer-sha256", "", "verify pinned speech transfer plan and report Model Forge rates")
	bound := fs.Bool("filter-bound", false, "report minimum word errors using reference-guided deletion only")
	policy := fs.Bool("text-policy", false, "also score after the default unary text policy, without confidence or speaker signals")
	drift := fs.Bool("text-drift", false, "compare verbatim and normalized output against the baseline")
	overlap := fs.Bool("word-overlap", false, "compare reference word matches and long baseline omissions")
	influence := fs.Bool("source-influence", false, "report speech edit deltas after leaving out one source at a time")
	phraseDeltas := fs.Bool("phrase-deltas", false, "include paired cases with maximum per-triple copy changes")
	paired := fs.Bool("paired-cases", false, "include per-case error and timing differences from baseline")
	plan := fs.String("plan", "", "frozen dictation cohort JSON")
	records := fs.String("records", "", "completed producer records JSONL")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *plan == "" || *records == "" || fs.NArg() != 0 {
		return nil, fmt.Errorf("--plan and --records are required")
	}
	return (ops.ComparisonOptions{TextDrift: *drift, WordOverlap: *overlap, TextPolicy: *policy, SourceInfluence: *influence, PairedCases: *paired, PhraseDeltas: *phraseDeltas, FilterBound: *bound, TransferSHA256: *transfer}).CompareDictation(*plan, *records)
}

func evaluate(args []string) (any, error) {
	fs := newFlagSet("evaluate")
	recordPath := fs.String("record", "", "producer record JSON path")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *recordPath == "" {
		return nil, fmt.Errorf("--record is required")
	}
	rec, err := ops.ReadProducerFile(*recordPath)
	if err != nil {
		return nil, err
	}
	sensors, err := evidence.LoadSensors()
	if err != nil {
		return nil, err
	}
	result, err := ops.EvaluateProducerRecord(sensors, rec)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"job": rec.Job, "route_id": rec.RouteID, "platform": rec.Platform, "condition": rec.Condition,
		"producer": rec.Producer, "record_id": rec.RecordID,
		"result": result,
	}, nil
}

func ingestFallbacks(args []string) (any, error) {
	fs := newFlagSet("ingest-fallbacks")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	usagePath := fs.String("usage-db", "", "producer usage SQLite database path")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || *usagePath == "" {
		return nil, fmt.Errorf("--db and --usage-db are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	usageStore, err := evidence.Open(*usagePath)
	if err != nil {
		return nil, err
	}
	defer usageStore.Close()
	recorded, err := ops.IngestUsageFallbacks(context.Background(), store, usageStore.DB())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "ingested": len(recorded), "fallbacks": recorded}, nil
}

func pick(args []string) (any, error) {
	fs := newFlagSet("pick")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	job := fs.String("job", "", "job")
	winner := fs.String("winner-take", "", "winning take id")
	loser := fs.String("loser-take", "", "losing take id")
	operator := fs.String("operator", "", "operator identity")
	note := fs.String("note", "", "optional note")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || *job == "" || *winner == "" || *loser == "" || *operator == "" {
		return nil, fmt.Errorf("--db, --job, --winner-take, --loser-take and --operator are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return store.RecordPick(context.Background(), evidence.OperatorPick{
		Job: evidence.Job(*job), WinnerTakeID: *winner, LoserTakeID: *loser, Operator: *operator, Note: *note,
	})
}

func removeRouteReadings(args []string) (any, error) {
	fs := newFlagSet("remove-route-readings")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	job := fs.String("job", "", "job")
	route := fs.String("route", "", "route id whose readings should be removed")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || *job == "" || *route == "" {
		return nil, fmt.Errorf("--db, --job and --route are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	removed, err := store.DeleteRouteReadings(context.Background(), evidence.Job(*job), *route)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "job": *job, "route_id": *route, "readings_removed": removed}, nil
}

func loadRule(fileFlag *string) (evidence.SelectionRule, error) {
	if *fileFlag == "" {
		return evidence.LoadRule()
	}
	raw, err := os.ReadFile(*fileFlag)
	if err != nil {
		return evidence.SelectionRule{}, err
	}
	if err := evidence.VerifyRuleBytes(raw); err != nil {
		return evidence.SelectionRule{}, err
	}
	return evidence.ParseRule(raw)
}

func choiceRequest(args []string, name string) (evidence.ChoiceRequest, evidence.SelectionRule, *evidence.Store, error) {
	fs := newFlagSet(name)
	dbPath := fs.String("db", "", "evidence SQLite database path")
	job := fs.String("job", "", "job: dictate|speak|clone|converse")
	platform := fs.String("platform", "linux/amd64", "platform key")
	condition := fs.String("condition", "unknown", "condition: gpu|cpu|warm|cold|...")
	writeFallback := fs.Bool("write-fallback", false, "record a degraded fallback when no route is eligible")
	ruleFile := fs.String("rule", "", "optional validated rule JSON file")
	if err := fs.Parse(args); err != nil {
		return evidence.ChoiceRequest{}, evidence.SelectionRule{}, nil, err
	}
	if *dbPath == "" || *job == "" {
		return evidence.ChoiceRequest{}, evidence.SelectionRule{}, nil, fmt.Errorf("--db and --job are required")
	}
	rule, err := loadRule(ruleFile)
	if err != nil {
		return evidence.ChoiceRequest{}, evidence.SelectionRule{}, nil, err
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return evidence.ChoiceRequest{}, evidence.SelectionRule{}, nil, err
	}
	return evidence.ChoiceRequest{
		Job: evidence.Job(*job), Platform: *platform, Condition: *condition, WriteFallback: *writeFallback,
	}, rule, store, nil
}

func choose(args []string) (any, error) {
	req, rule, store, err := choiceRequest(args, "choose")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return evidence.Select(context.Background(), store, rule, req)
}

func explain(args []string) (any, error) {
	req, rule, store, err := choiceRequest(args, "explain")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return evidence.ExplainChoice(context.Background(), store, rule, req)
}

func canary(args []string) (any, error) {
	fs := newFlagSet("canary")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	job := fs.String("job", "", "job")
	platform := fs.String("platform", "linux/amd64", "platform key")
	deviceClass := fs.String("device-class", "", "device class override: gpu|cpu (defaults to detected host device)")
	trigger := fs.String("trigger", "device_class_change", "trigger name")
	probeFile := fs.String("probe-file", "", "optional producer-record JSON for fresh canary measurements")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || *job == "" {
		return nil, fmt.Errorf("--db and --job are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	sensors, err := evidence.LoadSensors()
	if err != nil {
		return nil, err
	}
	rule, err := evidence.LoadRule()
	if err != nil {
		return nil, err
	}
	req := ops.CanaryRequest{
		Job: evidence.Job(*job), Platform: *platform, DeviceClass: *deviceClass, Trigger: *trigger,
	}
	if strings.TrimSpace(*probeFile) != "" {
		req.Probe = ops.NewFileCanaryProbe(*probeFile)
	}
	return ops.RunCanary(context.Background(), store, sensors, rule, req)
}

func table(args []string) (any, error) {
	fs := newFlagSet("table")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	job := fs.String("job", "", "job")
	platform := fs.String("platform", "linux/amd64", "platform key")
	conditions := fs.String("conditions", "gpu,cpu", "comma-separated conditions")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || *job == "" {
		return nil, fmt.Errorf("--db and --job are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	rule, err := evidence.LoadRule()
	if err != nil {
		return nil, err
	}
	list := []string{}
	for _, c := range strings.Split(*conditions, ",") {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			list = append(list, trimmed)
		}
	}
	t, err := evidence.SelectionTable(context.Background(), store, rule, evidence.Job(*job), *platform, list)
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": *job, "platform": *platform, "rule_id": rule.ID, "table": t}, nil
}

func snapshot(args []string) (any, error) {
	store, _, err := openDB(args, "snapshot")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return ops.ExportAll(store, context.Background())
}

func recordProfile(args []string) (any, error) {
	fs := newFlagSet("record-profile")
	dbPath := fs.String("db", "", "evidence SQLite database path")
	route := fs.String("route", "", "route id")
	platform := fs.String("platform", "linux/amd64", "platform key")
	condition := fs.String("condition", "gpu", "condition")
	phase := fs.String("phase", "", "cold|warm|peak")
	latency := fs.Float64("latency-ms", 0, "measured latency ms")
	memory := fs.Float64("memory-mb", 0, "memory MB")
	disk := fs.Float64("disk-mb", 0, "disk MB")
	cost := fs.Int64("cost-micros", 0, "cost micros")
	source := fs.String("source", "", "unique run ID shared by all phases")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *dbPath == "" || *route == "" || *phase == "" || *source == "" {
		return nil, fmt.Errorf("--db, --route, --phase and --source are required")
	}
	store, err := evidence.Open(*dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	p := evidence.RouteProfile{
		RouteID: *route, Platform: *platform, Condition: *condition, Phase: *phase,
		LatencyMs: *latency, MemoryMB: *memory, DiskMB: *disk, CostMicros: *cost, Source: *source,
		MeasuredAt: evidence.Now(),
	}
	if err := store.UpsertRouteProfile(context.Background(), p); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "profile": p}, nil
}

func importControl(command string, args []string) (any, error) {
	fs := newFlagSet(command)
	db := fs.String("db", "", "destination evidence store")
	lock := fs.String("lock", "", "trusted evidence lock")
	result := fs.String("result", "", "fixed-reference control result")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *db == "" || *lock == "" || *result == "" {
		return nil, fmt.Errorf("--db, --lock and --result are required")
	}
	if command == "qualify" {
		return ops.ImportQualification(context.Background(), *db, *lock, *result)
	}
	return ops.ImportRejection(context.Background(), *db, *lock, *result)
}
func rollback(args []string) (any, error) {
	fs := newFlagSet("rollback")
	db := fs.String("db", "", "destination evidence store")
	hash := fs.String("result-sha256", "", "exact qualification result")
	reason := fs.String("reason", "", "cause of rollback")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *db == "" || *hash == "" || *reason == "" || fs.NArg() != 0 {
		return nil, fmt.Errorf("--db, --result-sha256 and --reason are required")
	}
	if _, err := os.Stat(*db); err != nil {
		return nil, err
	}
	store, err := evidence.Open(*db)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return map[string]any{"revoked": *hash, "reason": *reason}, store.RevokeQualification(context.Background(), *hash, *reason)
}

func replayDictation(args []string) (any, error) {
	fs := newFlagSet("replay-dictation")
	plan := fs.String("plan", "", "stream replay specification")
	inputs := fs.String("inputs", "", "canonical WAV directory")
	out := fs.String("out", "", "new evidence directory")
	port := fs.Int("port", 8090, "local Whisper port")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *plan == "" || *inputs == "" || *out == "" || fs.NArg() != 0 {
		return nil, fmt.Errorf("--plan, --inputs and --out are required")
	}
	return ops.ReplayDictation(context.Background(), *plan, *inputs, *out, *port)
}

func captureCPU(args []string) (any, error) {
	fs := newFlagSet("capture-cpu")
	cohort := fs.String("cohort", "", "frozen software_regression controls")
	model := fs.String("model", "", "installed Whisper model ID")
	out := fs.String("out", "", "new directory for raw captures and measurement receipt")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *cohort == "" || *model == "" || *out == "" || fs.NArg() != 0 {
		return nil, fmt.Errorf("capture-cpu requires --cohort, --model and --out")
	}
	return capture.CaptureCPU(context.Background(), *cohort, *model, *out)
}
