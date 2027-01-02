//go:build image_tools_contract

package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/boottest"
)

// These contracts need the local CLI and raster operations. Do not install
// model weights or sync a multi-gigabyte sidecar to a short-lived test root.
func contractEnv(dir, mode string) []string {
	return []string{
		"VROOLI_HOME=" + dir, "VROOLI_AUTH_MODE=" + mode,
		"IMAGE_TOOLS_MODEL_AUTO_ACQUIRE=off",
		"UV_OFFLINE=1", "UV_NO_CACHE=1", "UV_PYTHON_DOWNLOADS=never",
		"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=127.0.0.1,localhost",
	}
}

// TestAccessContract exercises the binary's actual provider chain with a
// temporary local issuer. The seed contains no real user or media.
func TestAccessContract(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	pub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"keys":[{"kid":"local","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, encode(key.N.Bytes()))
	}))
	defer pub.Close()
	token := func(who, kind string) string {
		scopes := []string{"image-tools:read", "image-tools:write"}
		if kind == "service" {
			scopes = []string{"image-tools:write"}
		}
		body, err := json.Marshal(map[string]any{
			"user_id": who, "actor_kind": kind, "scope": scopes,
			"iss": "scenario-authenticator", "aud": "scenario-authenticator:image-tools",
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		if err != nil {
			t.Fatal(err)
		}
		msg := encode([]byte(`{"kid":"local","alg":"RS256","typ":"JWT"}`)) + "." + encode(body)
		sum := sha256.Sum256([]byte(msg))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		return msg + "." + encode(sig)
	}
	one, two := token("first", "human"), token("second", "human")
	app := token("fixture-image-tools", "service")
	for _, mode := range []string{"personal_local", "local_multi_user", "remote_vrooli"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			sample := filepath.Join(dir, "photo.png")
			writeSample(t, sample, "SAMPLE IMAGE")
			env := append(contractEnv(dir, mode),
				"VROOLI_AUTH_PROVIDERS=scenario_authenticator",
				"VROOLI_AUTH_SCENARIO_ISSUER=scenario-authenticator",
				"VROOLI_AUTH_SCENARIO_AUDIENCE=scenario-authenticator:image-tools",
				"VROOLI_AUTH_SCENARIO_JWKS_URL="+pub.URL,
			)
			boottest.Run(t, boottest.Config{Service: "image-tools-api", Variant: "accesscheck", StartupTimeout: 30 * time.Second, Env: env, AfterHealthy: func(ctx context.Context, api string) error {
				call := func(bearer, method, path, body, mime string, status int) string {
					t.Helper()
					req, err := http.NewRequestWithContext(ctx, method, api+path, strings.NewReader(body))
					if err != nil {
						t.Fatal(err)
					}
					if bearer != "" {
						req.Header.Set("Authorization", "Bearer "+bearer)
					}
					if body != "" {
						req.Header.Set("Content-Type", mime)
					}
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						t.Fatal(err)
					}
					defer resp.Body.Close()
					data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
					if err != nil || resp.StatusCode != status {
						t.Fatalf("%s %s: %d want %d, %v %.240s", method, path, resp.StatusCode, status, err, data)
					}
					return string(data)
				}
				request := func(bearer, path, body string, status int) string {
					t.Helper()
					method := "GET"
					if body != "" {
						method = "POST"
					}
					return call(bearer, method, path, body, "application/json", status)
				}
				const libs = "/api/v1/library/libraries"
				const jobs = "/vrooli.image_tools.v1.jobs.JobsService/"
				const guest = "/api/v1/access/guest"
				owner := one
				if mode == "personal_local" {
					owner = ""
				} else {
					request("", libs, "", 401)
					request("", jobs+"ListJobs", "{}", 401)
					request("", "/api/v1/blobs/out/sample.png", "", 401)
					request("", "/api/v1/safety/quarantine/42", "", 401)
				}
				body := request(owner, libs, `{"name":"Owner photos","timezone":"UTC"}`, 201)
				var lib struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal([]byte(body), &lib); err != nil || lib.ID == "" {
					return fmt.Errorf("create library: %v %.140s", err, body)
				}
				base := libs + "/" + lib.ID
				folderBody := request(owner, base+"/folders", `{"label":"Camera"}`, 201)
				var folder struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal([]byte(folderBody), &folder); err != nil || folder.ID == "" {
					return fmt.Errorf("create folder: %v %s", err, folderBody)
				}
				upload := func(path string) string {
					t.Helper()
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					buf := new(bytes.Buffer)
					form := multipart.NewWriter(buf)
					if err := form.WriteField("source_folder_id", folder.ID); err != nil {
						t.Fatal(err)
					}
					if err := form.WriteField("relative_path", filepath.Base(path)); err != nil {
						t.Fatal(err)
					}
					dst, err := form.CreateFormFile("file", filepath.Base(path))
					if err != nil {
						t.Fatal(err)
					}
					if _, err := dst.Write(data); err != nil {
						t.Fatal(err)
					}
					if err := form.Close(); err != nil {
						t.Fatal(err)
					}
					uploadBody := call(owner, "POST", base+"/import", buf.String(), form.FormDataContentType(), 201)
					var result struct {
						Asset struct {
							ID string `json:"id"`
						} `json:"asset"`
					}
					if err := json.Unmarshal([]byte(uploadBody), &result); err != nil || result.Asset.ID == "" {
						t.Fatalf("upload: %v %.80s", err, uploadBody)
					}
					return result.Asset.ID
				}
				visible := upload(sample)
				secret := filepath.Join(dir, "private.png")
				writeSample(t, secret, "PRIVATE PHOTO")
				hidden := upload(secret)
				assets := base + "/assets"
				call(owner, "PUT", assets+"/"+hidden+"/private", `{"private":true}`, "application/json", 200)
				request(owner, assets+"/"+visible, "", 200)
				id, ref, err := convertSample(ctx, api, sample, owner)
				if err != nil {
					return err
				}
				blob := "/api/v1/blobs/" + ref
				lookup := fmt.Sprintf(`{"id":%q}`, id)
				request(owner, blob, "", 200)
				request(owner, jobs+"GetJob", lookup, 200)
				if !strings.Contains(request(owner, libs, "", 200), lib.ID) {
					return fmt.Errorf("missing owner's library")
				}
				if mode == "personal_local" {
					if !strings.Contains(request(two, libs, "", 200), lib.ID) {
						return fmt.Errorf("verified phone saw a different library")
					}
				} else {
					if strings.Contains(request(two, libs, "", 200), lib.ID) || strings.Contains(request(two, jobs+"ListJobs", "{}", 200), id) {
						return fmt.Errorf("second person saw another owner's work")
					}
					if got := request(two, assets, "", 200); !strings.Contains(got, `"assets":[]`) {
						return fmt.Errorf("second person saw another person's photo: %s", got)
					}
					request(two, assets+"/"+visible, "", 404)
					request(two, assets+"/"+visible+"/thumbnail", "", 404)
					request(two, blob, "", 404)
					request(two, jobs+"GetJob", lookup, 404)
					request(app, libs, "", 403)
					request(app, blob, "", 404)
					request(app, jobs+"GetJob", lookup, 404)
					appJob, appRef, err := convertSample(ctx, api, sample, app)
					if err != nil {
						return err
					}
					request(app, "/api/v1/blobs/"+appRef, "", 200)
					request(owner, jobs+"GetJob", fmt.Sprintf(`{"id":%q}`, appJob), 404)
				}
				request(owner, guest, `{"guest":true,"code":"012345"}`, 200)
				if strings.Contains(request(owner, libs, "", 200), "Owner photos") {
					return fmt.Errorf("guest saw the library name")
				}
				photos := request(owner, assets, "", 200)
				if !strings.Contains(photos, visible) || strings.Contains(photos, hidden) || strings.Contains(photos, "photo.png") {
					return fmt.Errorf("guest projection leaked personal data or hid a visible asset: %s", photos)
				}
				request(owner, assets+"/"+hidden, "", 404)
				request(owner, assets+"/"+hidden+"/details", "", 404)
				request(owner, assets+"/"+hidden+"/thumbnail", "", 404)
				request(owner, blob, "", 403)
				request(owner, jobs+"GetJob", lookup, 403)
				request(owner, "/api/v1/safety/settings", "", 403)
				if mode == "personal_local" {
					request(two, blob, "", 403)
				} else {
					request(two, jobs+"ListJobs", "{}", 200)
				}
				request(owner, guest, `{"guest":false,"code":"999999"}`, 403)
				request(owner, guest, `{"guest":false,"code":"012345"}`, 200)
				request(owner, blob, "", 200)
				return nil
			}})
		})
	}
}
