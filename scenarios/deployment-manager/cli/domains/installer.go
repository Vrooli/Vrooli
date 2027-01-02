package domains

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const installerPath = shops + "/website/installer"

func (api streetAPI) downloadInstaller(ctx cliapp.RunContext) error {
	return api.downloadBuild(ctx, installerPath)
}

func (api streetAPI) downloadBuild(ctx cliapp.RunContext, route string) error {
	q := query(ctx, "app", "profile", "sha256")
	q.Set("download", ctx.Positional("build"))
	digest := q.Get("sha256")
	if raw, err := hex.DecodeString(digest); err != nil || len(raw) != sha256.Size {
		return fmt.Errorf("provide the SHA-256 from the private build")
	}
	dest := ctx.Positional("output")
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fmt.Errorf("choose a new output file")
	}
	// The temporary file is private and never executable. Install it without
	// replacing another file, even if one appears while downloading.
	f, err := os.CreateTemp(filepath.Dir(dest), ".installer-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	download, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	sum := sha256.New()
	n, err := api.app.APIClient.WithoutTimeout().WithoutRedirects().DownloadTo(download, route+"?"+q.Encode(), io.MultiWriter(f, sum))
	if err != nil {
		return err
	}
	if n <= 0 || hex.EncodeToString(sum.Sum(nil)) != digest {
		return fmt.Errorf("download did not match this build, check again")
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Link(f.Name(), dest); err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), dest)
	return err
}
