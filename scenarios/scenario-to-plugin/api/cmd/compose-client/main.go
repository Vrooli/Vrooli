// Command compose-client applies the owner pipeline to a detached source
// tree. A foreign executable is data only. Rehearsal is always separate.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"scenario-to-plugin/handlers/pipeline"
)

func main() {
	root := flag.String("root", "", "absolute root containing scenarios/<scenario>")
	name := flag.String("scenario", "", "scenario with one standalone service client")
	flag.Parse()
	if flag.NArg() != 0 || *root == "" || *name == "" {
		flag.Usage()
		os.Exit(2)
	}
	data, err := pipeline.ComposeServiceClient(context.Background(), *root, *name)
	if err == nil {
		_, err = os.Stdout.Write(data)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
