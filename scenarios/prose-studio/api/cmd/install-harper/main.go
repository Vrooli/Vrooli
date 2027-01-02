// Command install-harper provisions Prose Studio's optional grammar checker.
// Grammar inspection itself never downloads anything.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"prose-studio/internal/harper"
)

const (
	maxDownload = 64 << 20
	maxExpanded = 128 << 20
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Harper setup:", err)
		os.Exit(1)
	}
}

func run() error {
	release, destination, err := harper.Managed()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 165*time.Second)
	defer cancel()
	client := &http.Client{
		Timeout: 150 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) >= 10 {
				return errors.New("refused insecure or excessive release redirects")
			}
			return nil
		},
	}
	if err := install(ctx, client, release, destination); err != nil {
		return err
	}
	fmt.Printf("Harper %s ready at %s\n", harper.Version, destination)
	return nil
}

func install(ctx context.Context, client *http.Client, release harper.Release, destination string) error {
	if destination == harper.Binary() && hasVersion(ctx, destination) {
		return nil
	}
	archive, err := download(ctx, client, release)
	if err != nil {
		return err
	}
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	binary := filepath.Join(stage, harper.Name)
	if err := extract(archive, binary); err != nil {
		return err
	}
	if !hasVersion(ctx, binary) {
		return fmt.Errorf("downloaded checker did not report %s %s", harper.Name, harper.Version)
	}
	return os.Rename(binary, destination)
}

func hasVersion(ctx context.Context, binary string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	return err == nil && strings.TrimSpace(string(out)) == harper.Name+" "+harper.Version
}

func download(ctx context.Context, client *http.Client, release harper.Release) ([]byte, error) {
	url := fmt.Sprintf("https://github.com/Automattic/harper/releases/download/v%s/harper-cli-%s.tar.gz", harper.Version, release.Target)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		resp, err := client.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				return verifiedArchive(resp.Body, release.SHA256)
			}
			resp.Body.Close()
			err = fmt.Errorf("release download returned HTTP %d", resp.StatusCode)
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return nil, err
			}
		}
		if attempt >= 2 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second << attempt):
		}
	}
}

func extract(archive []byte, binary string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(io.LimitReader(gz, maxExpanded))
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return errors.New("release archive missing harper-cli")
		}
		if err != nil {
			return err
		}
		if header.Name != harper.Name {
			continue
		}
		if header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > maxExpanded {
			return errors.New("expected a bounded regular harper-cli file")
		}
		file, err := os.OpenFile(binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if err != nil {
			return err
		}
		_, copyErr := io.CopyN(file, tr, header.Size)
		return errors.Join(copyErr, file.Close())
	}
}

func verifiedArchive(body io.ReadCloser, expected string) ([]byte, error) {
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload || fmt.Sprintf("%x", sha256.Sum256(data)) != expected {
		return nil, errors.New("release archive size or SHA-256 mismatch")
	}
	return data, nil
}
