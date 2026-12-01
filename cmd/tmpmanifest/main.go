package main

import (
	"fmt"

	"github.com/vrooli/vrooli/internal/scenario"
)

func main() {
	item, err := scenario.Load(".", "audio-tools", scenario.SandboxEnvFromEnv())
	if err != nil {
		panic(err)
	}
	item, err = item.SelectProfile("lab")
	if err != nil {
		panic(err)
	}
	for name, component := range item.Manifest.Components {
		fmt.Printf("profile=%s component=%s tags=%v output=%q\n", item.Profile, name, component.Build.Tags, component.Build.Output)
	}
}
