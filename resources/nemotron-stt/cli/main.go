package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

const appName = "nemotron-stt"

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	env := cliapp.StandardResourceEnv(appName, cliapp.ResourceEnvOptions{})
	app, err := cliapp.NewResourceApp(cliapp.ResourceOptions{
		Name: appName, Version: "0.1.0", Description: "Nemotron STT resource CLI",
		SourceRootEnvVars: env.SourceRootEnvVars, ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint: buildFingerprint, BuildTimestamp: buildTimestamp, BuildSourceRoot: buildSourceRoot,
	})
	if err != nil {
		return err
	}
	edge, err := activityedge.ForResource(appName)
	if err != nil {
		return err
	}
	app.SetCommandsWithSubgroups(
		append(app.StandardLifecycleCommands(), cliapp.CommandGroup{Title: "Runtime", Commands: []cliapp.Command{
			activityedge.Command(edge), activityedge.BridgeCommand(),
			{Name: "ready", Usage: "ready <model>", Description: "Check warmed streaming ASR and diarization models", Run: ready},
		}}),
		[]cliapp.SubcommandGroup{companion.LifecycleCapacityCommands(companion.LifecycleVerbsConfig{
			Resource: appName,
			Steps:    companion.DeviceSteps("vulkan"),
		})},
	)
	return app.CLI.Run(args)
}

func ready(args []string) error {
	if len(args) != 1 || args[0] == "" {
		return fmt.Errorf("usage: ready <model>")
	}
	port, err := strconv.ParseUint(os.Getenv("RESOURCE_PORT_HTTP"), 10, 16)
	if err != nil || port == 0 {
		return fmt.Errorf("RESOURCE_PORT_HTTP must name the assigned loopback port")
	}
	return checkReady(&http.Client{Timeout: 2 * time.Second}, fmt.Sprintf("http://127.0.0.1:%d", port), args[0])
}

func checkReady(client *http.Client, base, expectedModel string) error {
	var status struct {
		Ready        bool     `json:"ready"`
		Device       string   `json:"device"`
		Capabilities []string `json:"capabilities"`
	}
	if err := fetchJSON(client, base+"/ready", &status); err != nil {
		return err
	}
	if !status.Ready || status.Device == "" || !slices.Contains(status.Capabilities, "asr") || !slices.Contains(status.Capabilities, "diarization") {
		return fmt.Errorf("Nemotron speech and diarization models have not finished warming up")
	}
	var models struct {
		Data []struct {
			ID                 string `json:"id"`
			Capability         string `json:"capability"`
			Streaming          bool   `json:"streaming"`
			Device             string `json:"device"`
			SpeakerDiarization bool   `json:"speaker_diarization"`
		} `json:"data"`
	}
	if err := fetchJSON(client, base+"/v1/models", &models); err != nil {
		return err
	}
	for _, model := range models.Data {
		if model.ID == expectedModel && model.Capability == "transcription" && model.Streaming && model.Device == status.Device && model.SpeakerDiarization {
			return nil
		}
	}
	return fmt.Errorf("Nemotron has not advertised %s with speaker diarization for streaming transcription on %s", expectedModel, status.Device)
}

func fetchJSON(client *http.Client, url string, output any) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %s", url, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(output); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}
	return nil
}
