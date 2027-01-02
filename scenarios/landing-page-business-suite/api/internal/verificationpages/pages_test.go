package verificationpages

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// The public sample must remain a reproducible comparison with valid
// standalone JPEGs. No worker, credential or payment is needed to review it.
func TestServedVerificationExample(t *testing.T) {
	router := mux.NewRouter()
	require.NoError(t, RegisterRoutes(router, "../../../ui/public/services/website-verification"))
	get := func(name string) []byte {
		t.Helper()
		out := httptest.NewRecorder()
		router.ServeHTTP(out, httptest.NewRequest("GET", route+name, nil))
		require.Equal(t, 200, out.Code, name)
		require.Equal(t, "noindex, nofollow", out.Header().Get("X-Robots-Tag"))
		require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
		require.Equal(t, "sandbox", out.Header().Get("X-Verification-Rehearsal"))
		return out.Body.Bytes()
	}
	var offer struct {
		Inputs struct {
			Profiles  map[string][]string
			Schema    string
			Example   string
			TextLimit int `json:"assertion_max_characters"`
		}
		Limits struct {
			Seconds int `json:"browser_seconds"`
		}
		Sample struct {
			Notes     string
			NotesSHA  string `json:"notes_sha256"`
			Downloads map[string]struct {
				Path, SHA256 string
				Bytes        int
			}
		}
	}
	require.NoError(t, json.Unmarshal(get("offer.json"), &offer))
	require.Equal(t, int(verification.MaxExecution/time.Second), offer.Limits.Seconds)
	require.Equal(t, verification.MaxTextLength, offer.Inputs.TextLimit)
	require.Equal(t, offer.Sample.NotesSHA, verification.Digest(get(offer.Sample.Notes)))
	fixture, err := verification.ParseInput(get(offer.Inputs.Example))
	require.NoError(t, err)
	require.True(t, fixture.Fixture())
	require.Len(t, offer.Inputs.Profiles, 2)
	for _, profile := range []string{"quick", "standard"} {
		fixture.Profile = profile
		var screens []string
		for _, v := range fixture.Viewports() {
			dimensions := fmt.Sprintf("%dx%d", v.Width, v.Height)
			if v.Name == "mobile" {
				dimensions += " emulated"
			}
			screens = append(screens, dimensions)
		}
		require.Equal(t, screens, offer.Inputs.Profiles[profile])
	}
	var schema struct {
		Properties map[string]struct {
			MaxLength int `json:"maxLength"`
		}
	}
	require.NoError(t, json.Unmarshal(get(offer.Inputs.Schema), &schema))
	require.Equal(t, verification.MaxURLLength, schema.Properties["url"].MaxLength)
	require.Equal(t, verification.MaxTextLength, schema.Properties["expect_text"].MaxLength)
	require.Len(t, offer.Sample.Downloads, 2)
	var input verification.Input
	require.NoError(t, json.Unmarshal(get("sample/check.json"), &input))
	require.NoError(t, input.Validate())
	load := func(stage string) verification.Report {
		folder := "sample/" + stage + "/"
		raw := get(folder + "report.json")
		var report verification.Report
		require.NoError(t, json.Unmarshal(raw, &report))
		require.True(t, report.ValidFor(input, ""))
		for _, image := range report.Evidence {
			require.True(t, image.ValidJPEG(get(folder+image.Path)))
		}
		download := offer.Sample.Downloads[stage]
		require.Equal(t, folder+"report.zip", download.Path)
		archive := get(download.Path)
		require.Len(t, archive, download.Bytes)
		require.Equal(t, download.SHA256, verification.Digest(archive))
		reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		require.NoError(t, err)
		require.Len(t, reader.File, 3)
		files := make(map[string][]byte)
		for _, f := range reader.File {
			require.LessOrEqual(t, f.UncompressedSize64, uint64(verification.MaxImage))
			file, err := f.Open()
			require.NoError(t, err)
			contents, err := io.ReadAll(file)
			require.NoError(t, err)
			require.NoError(t, file.Close())
			files[f.Name] = contents
		}
		require.Equal(t, raw, files["report.json"])
		require.Empty(t, report.Reason)
		require.Zero(t, report.EvidenceExpiresAt)
		require.Nil(t, report.SiteGrant)
		for _, image := range report.Evidence {
			require.True(t, image.ValidJPEG(files[image.Path]))
		}
		major, _, ok := strings.Cut(report.Browser, ".")
		require.True(t, ok)
		_, err = strconv.Atoi(strings.TrimPrefix(major, "Chromium "))
		require.NoError(t, err)
		require.Contains(t, string(get("")), "Checks passed in "+major)
		return report
	}
	comparison, err := verification.Compare(load("before"), load("after"))
	require.NoError(t, err)
	require.Equal(t, 1, comparison.Fixes)
	require.Equal(t, 13, comparison.Unchanged)
	require.Equal(t, "mobile", comparison.Changes[0].After.Viewport)
	require.Equal(t, "layout", comparison.Changes[0].After.Name)
	var published verification.Comparison
	require.NoError(t, json.Unmarshal(get("sample/after/comparison.json"), &published))
	require.Equal(t, comparison, published)
}
