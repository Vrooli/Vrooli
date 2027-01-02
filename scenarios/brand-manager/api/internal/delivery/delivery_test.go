package delivery

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brand-manager/internal/catalog"
	"brand-manager/internal/workspace"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/repo-contract-go/brandlock"
	fixture "github.com/vrooli/repo-contract-go/repocontracttest"
)

func art(t *testing.T, c color.NRGBA) string {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for i := 6; i < 26; i++ {
		for j := 6; j < 26; j++ {
			img.SetNRGBA(i, j, c)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestApprovalToScenario(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("VROOLI_SOURCE_ROOT", tmp)
	t.Setenv("VROOLI_ROOT", tmp)
	fixture.WriteRepoContract(t, tmp, "apps")
	dir := filepath.Join(tmp, "apps", "books")
	root, err := workspace.Root()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(root, tmp+string(os.PathSeparator)), root)
	icon := art(t, color.NRGBA{255, 155, 30, 255})
	dark := art(t, color.NRGBA{12, 34, 56, 255})
	approved := map[string]any{"id": "novel", "ver": 2, "name": "Read & Write", "line": "Share books", "approvedIcon": icon, "approvedDark": dark}
	v, err := json.Marshal(approved)
	require.NoError(t, err)
	fixture.WriteFile(t, filepath.Join(root, "brands/novel/versions/2/brand.json"), string(v))
	fixture.WriteFile(t, filepath.Join(root, "brands/novel/brand.json"), string(v))
	fixture.WriteFile(t, filepath.Join(root, "settings.json"), `{"outside":["books"]}`)
	fixture.WriteFile(t, filepath.Join(dir, service), `{"service":{"name":"books","displayName":"Old"},"branding":{"brand":"old","targets":["electron-v1"]}}`)
	body := "<body>" + strings.Repeat("body text", 2000) + "</body></html>"
	fixture.WriteFile(t, filepath.Join(dir, index), `<html><head><script>const tag="<title>";</script><link href="old.png" rel="icon"><title>Old</title></head>`+body)
	fixture.WriteFile(t, filepath.Join(dir, manifest), `{"start_url":"../welcome","name":"Old"}`)
	mux := http.NewServeMux()
	Register(mux)
	post := func(q request, status int) receipt {
		t.Helper()
		b, e := json.Marshal(q)
		require.NoError(t, e)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/delivery", bytes.NewReader(b)))
		require.Equal(t, status, w.Code, w.Body.String())
		var result receipt
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return result
	}
	q := request{Scenario: "books", Brand: "novel", Version: 2, Preview: true}
	plan := post(q, 200)
	require.NoFileExists(t, filepath.Join(dir, brandlock.Path))
	require.Contains(t, plan.Files, brandlock.Master)
	q.Preview = false
	q.Icon = "unapproved"
	require.Equal(t, plan, post(q, 200))
	read := func(name string) []byte {
		t.Helper()
		d, e := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, e)
		return d
	}
	require.NoError(t, brandlock.Verify(dir))
	require.Contains(t, string(read(index)), "Read &amp; Write")
	require.True(t, strings.HasSuffix(string(read(index)), body))
	require.NotContains(t, string(read(index)), "old.png")
	require.Contains(t, string(read(manifest)), "../welcome")
	for _, key := range []string{"theme_color", "background_color", "maskable", "display"} {
		require.Contains(t, string(read(manifest)), key)
	}
	require.Contains(t, string(read(index)), `name="apple-mobile-web-app-capable" content="yes"`)
	require.FileExists(t, filepath.Join(dir, public, "maskable-icon-512.png"))
	require.Contains(t, string(read(service)), "electron-v1")
	require.Contains(t, string(read(brandlock.Path)), `"blocking": true`)
	require.NotEqual(t, read(public+"favicon-32.png"), read(public+"favicon-dark.png"))
	cfg, e := png.DecodeConfig(bytes.NewReader(read(brandlock.Master)))
	require.NoError(t, e)
	require.Equal(t, 1024, cfg.Width)
	app, e := catalog.Inspect("books", dir, catalog.Policy{})
	require.NoError(t, e)
	for id, answer := range app.Answers {
		require.Empty(t, answer.Kind, "%s: %s", id, answer.Text)
	}
	page := read(index)
	post(q, 200)
	require.Equal(t, page, read(index))
	fixture.WriteFile(t, filepath.Join(dir, public, "favicon-32.png"), "drift")
	require.ErrorContains(t, brandlock.Verify(dir), "favicon-32.png")
	q.Version = 3
	post(q, 422)
	require.Equal(t, "drift", string(read(public+"favicon-32.png")))
	post(request{Scenario: "books", Brand: "novel", Detach: true}, 200)
	require.NoFileExists(t, filepath.Join(dir, brandlock.Path))
	require.FileExists(t, filepath.Join(dir, brandlock.Master))
	require.NoError(t, brandlock.Verify(dir))
	fixture.WriteFile(t, filepath.Join(dir, service), `{"branding":{"brand":"short-story","targets":["web-public-v1"]}}`)
	fixture.WriteFile(t, filepath.Join(root, "brands/novel/versions/2/brand.json"), `{"name":"Short Story","legacyId":"uuid","apps":["books"]}`)
	post(request{Scenario: "books", Brand: "novel", Detach: true}, 200)
	require.NotContains(t, string(read(service)), "branding")
}

func TestCommitLeavesExistingFilesOnFailedStage(t *testing.T) {
	dir := t.TempDir()
	fixture.WriteFile(t, filepath.Join(dir, service), "old")
	require.NoError(t, os.Symlink(filepath.Join(dir, service), filepath.Join(dir, "icon")))
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	err = commit(context.Background(), root, []string{service, "icon"}, map[string][]byte{service: []byte("new"), "icon": []byte("png")}, sourceFiles{service: []byte("old")})
	require.ErrorContains(t, err, "non-regular")
	data, err := root.ReadFile(service)
	require.NoError(t, err)
	require.Equal(t, "old", string(data))
}

func TestEditServicePreservesUnrelatedFields(t *testing.T) {
	for _, raw := range []string{`  {  "branding":{} , "run":"a && b" }`, `{"branding": {},"run":"a && b"}`, `{"run":"a && b","branding":{}}`, `{"run":"a && b"}`, `{ }`, `{"branding":{}}`} {
		next, err := editField([]byte(raw), "branding", json.RawMessage(`{"version":4}`))
		require.NoError(t, err)
		require.True(t, json.Valid(next), string(next))
		plain, err := editField(next, "branding", nil)
		require.NoError(t, err)
		require.True(t, json.Valid(plain), string(plain))
		require.NotContains(t, string(plain), "branding")
		if strings.Contains(raw, "run") {
			require.Contains(t, string(plain), `"run":"a && b"`)
		}
	}
}

func TestDarkAndLightTransparentGlyphsStayVisible(t *testing.T) {
	for _, shade := range []uint8{0, 255} {
		src, err := decode(art(t, color.NRGBA{shade, shade, shade, 255}))
		require.NoError(t, err)
		for _, night := range []bool{true, false} {
			bg, err := backdrop(src, night)
			require.NoError(t, err)
			require.Equal(t, shade == 0, bg.R > 127)
		}
	}
	_, err := render(art(t, color.NRGBA{}), "")
	require.ErrorContains(t, err, "transparent")
}

func TestCommitProtectsSharedFiles(t *testing.T) {
	for _, name := range []string{service, index, manifest} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			require.NoError(t, err)
			defer root.Close()
			source := sourceFiles{}
			if name != manifest {
				fixture.WriteFile(t, filepath.Join(dir, name), "old")
				_, err = source.read(root, name)
				require.NoError(t, err)
			} else {
				_, err = source.read(root, name)
				require.ErrorIs(t, err, os.ErrNotExist)
			}
			fixture.WriteFile(t, filepath.Join(dir, name), "concurrent edit")
			err = commit(context.Background(), root, []string{name}, map[string][]byte{name: []byte("new")}, source)
			require.ErrorIs(t, err, errConflict)
			data, err := root.ReadFile(name)
			require.NoError(t, err)
			require.Equal(t, "concurrent edit", string(data))
		})
	}
}
