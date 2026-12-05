package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const (
	runtimeVersion = "20261129140919"
	runtimeName    = "kombucha-" + runtimeVersion
	runtimeURL     = "https://github.com/vinegarhq/kombucha/releases/download/" + runtimeVersion + "/" + runtimeName + ".tar.xz"
	runtimeSHA256  = "4db3c17d9996e6de456292bb84e6e38a80b79828f4ade4a4c551f0d12e72c96e"
)

func (s studio) installRuntime() error {
	if os.Getenv("ROBLOX_STUDIO_WINE") != "" {
		return nil
	}
	parent := filepath.Join(s.root, "runtime")
	destination := filepath.Join(parent, runtimeName)
	if _, err := os.Stat(destination); err == nil {
		return checkRuntime(destination)
	} else if !os.IsNotExist(err) {
		return err
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return fmt.Errorf("managed Kombucha requires Linux x86-64 (found %s/%s)", runtime.GOOS, runtime.GOARCH)
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	archive := filepath.Join(stage, runtimeName+".tar.xz")
	if err := downloadRuntime(archive); err != nil {
		return fmt.Errorf("download Kombucha %s: %w", runtimeVersion, err)
	}
	// Extract only the pinned release after verifying its complete contents.
	cmd := exec.Command("tar", "--extract", "--no-same-owner", "--file", archive, "--directory", stage)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("extract Kombucha %s: %w: %s", runtimeVersion, err, out)
	}
	extracted := filepath.Join(stage, runtimeName)
	if err := checkRuntime(extracted); err != nil {
		return err
	}
	return os.Rename(extracted, destination)
}

func checkRuntime(path string) error {
	for _, executable := range []string{"wine", "wineserver"} {
		if _, err := exec.LookPath(filepath.Join(path, "bin", executable)); err != nil {
			return fmt.Errorf("invalid Kombucha runtime: %w", err)
		}
	}
	return nil
}

func downloadRuntime(path string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	response, err := client.Get(runtimeURL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected HTTP status %s", response.Status)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	const limit = 64 << 20
	size, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, limit+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if size > limit || fmt.Sprintf("%x", hash.Sum(nil)) != runtimeSHA256 {
		return fmt.Errorf("Kombucha %s archive failed SHA-256 verification", runtimeVersion)
	}
	return nil
}
