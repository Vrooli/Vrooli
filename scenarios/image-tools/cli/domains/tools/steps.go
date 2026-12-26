package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func Steps(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	bindings := map[string]func(cliapp.RunContext) error{}
	for _, verb := range []string{"list", "get", "create", "update", "render", "restore", "asset", "keep", "preview"} {
		bindings[verb] = func(ctx cliapp.RunContext) error {
			client, base := cliapp.NewConnectHTTPClient(core)
			req, err := stepRequest(verb, base, ctx)
			if err != nil {
				return err
			}
			resp, err := client.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 400 {
				var failure struct {
					Message string `json:"message"`
				}
				_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&failure)
				return fmt.Errorf("steps %s (%s): %s", verb, resp.Status, failure.Message)
			}
			if verb == "preview" {
				dest := ctx.Flag("out")
				f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
				_, err = io.Copy(f, resp.Body)
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					_ = os.Remove(dest)
					return err
				}
				return cliapp.PrintJSON(ctx.Stdout(), map[string]string{"path": dest})
			}
			_, err = io.Copy(ctx.Stdout(), resp.Body)
			return err
		}
	}
	return cliapp.LoadFromManifest(manifest, "steps", bindings)
}

func stepRequest(verb, base string, ctx cliapp.RunContext) (*http.Request, error) {
	path := strings.TrimRight(base, "/") + "/api/v1/steps"
	var data []byte
	method, content := http.MethodPost, "application/json"
	if verb == "update" || verb == "get" || verb == "restore" || verb == "render" {
		id := ctx.Positional("id")
		if id == "." || id == ".." || strings.ContainsAny(id, "/\\") || id == "" {
			return nil, fmt.Errorf("invalid document id")
		}
		path += "/" + url.PathEscape(id)
	}
	switch verb {
	case "list":
		q := url.Values{}
		for _, name := range []string{"photo-id", "kind"} {
			if v := ctx.Flag(name); v != "" {
				q.Set(strings.ReplaceAll(name, "-", "_"), v)
			}
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		method = http.MethodGet
	case "get":
		method = http.MethodGet
		if rev := ctx.Flag("revision"); rev != "" {
			path += "?revision=" + url.QueryEscape(rev)
		}
	case "keep":
		path += "/keep"
		data, _ = json.Marshal(map[string]string{"ref": ctx.Positional("ref")})
	case "render", "restore":
		path += "/" + verb
		args := map[string]any{"revision": ctx.Flag("revision")}
		if verb == "render" {
			args["remake"] = ctx.BoolFlag("remake")
		} else if args["revision"] == "" {
			return nil, fmt.Errorf("restore needs --revision")
		}
		data, _ = json.Marshal(args)
	case "create", "update", "asset", "preview":
		file, err := os.Open(ctx.Positional("file"))
		if err != nil {
			return nil, err
		}
		defer file.Close()
		if verb == "asset" {
			path += "/assets"
			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			part, err := writer.CreateFormFile("file", filepath.Base(file.Name()))
			if err != nil {
				return nil, err
			}
			n, err := io.Copy(part, io.LimitReader(file, (64<<20)+1))
			if err != nil {
				return nil, err
			}
			if n > 64<<20 {
				return nil, fmt.Errorf("asset exceeds 64 MiB")
			}
			if err := writer.Close(); err != nil {
				return nil, err
			}
			content = writer.FormDataContentType()
			data = buf.Bytes()
		} else {
			if verb == "update" {
				method = http.MethodPut
			}
			if verb == "preview" {
				path += "/preview"
			}
			data, err = io.ReadAll(io.LimitReader(file, (1<<20)+1))
			if err != nil {
				return nil, err
			}
			if len(data) > 1<<20 || !object(data) {
				return nil, fmt.Errorf("expected one JSON object up to 1 MiB")
			}
		}
	}
	req, err := http.NewRequestWithContext(context.Background(), method, path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", content)
	return req, nil
}
