package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
)

// writeRawGet streams a published snapshot file from Web Studio without exposing
// the scenario's storage layout to callers.
func writeRawGet(path string) error {
	base, err := apiBase()
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %s: %s", resp.Status, string(body))
	}
	_, err = io.Copy(os.Stdout, resp.Body)
	return err
}
