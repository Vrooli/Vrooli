package workspace

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

func storage(ctx cliapp.RunContext) error {
	return request(ctx, "GET", "/intake/storage", nil, nil)
}

func backup(ctx cliapp.RunContext) error {
	return outputFile(ctx, func(f *os.File) (int64, error) {
		core := ctx.Core()
		return core.APIClient.WithTimeout(5*time.Minute).DownloadTo(context.Background(), core.APIPath("/intake/library.zip"), f)
	})
}

func checkName(ctx cliapp.RunContext) error {
	return request(ctx, "POST", "/intake/name", doc{"name": ctx.Flag("name"), "us": true, "web": ctx.BoolFlag("web"), "store": ctx.BoolFlag("store")}, nil)
}

func website(ctx cliapp.RunContext) error {
	return request(ctx, "POST", "/intake/site", doc{"url": ctx.Flag("url")}, nil)
}

func voice(ctx cliapp.RunContext) error {
	b, err := load(ctx.Flag("file"))
	if err != nil {
		return err
	}
	core := ctx.Core()
	data, err := core.APIClient.WithTimeout(100*time.Second).Request("POST", core.APIPath("/ideas/voice"), nil, b)
	if err != nil {
		return err
	}
	return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
}
