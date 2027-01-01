package prose

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type reqsessionDeclarationEnvelope struct {
	SchemaVersion string `json:"schema_version"`
	Kind          string `json:"kind"`
	Key           string `json:"key"`
	CreatedBy     string `json:"created_by"`
	Record        any    `json:"record"`
}

func reqsessionWriteDeclaration(t *testing.T, root, name, kind, key, createdBy string, record any) string {
	t.Helper()
	dir := filepath.Join(root, ".vrooli", "prose-studio")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	raw, err := json.Marshal(reqsessionDeclarationEnvelope{SchemaVersion: "1", Kind: kind, Key: key, CreatedBy: createdBy, Record: record})
	require.NoError(t, err)
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	return path
}

func reqsessionDeclarationByKey(t *testing.T, declarations []Declaration, key string) Declaration {
	t.Helper()
	for _, declaration := range declarations {
		if declaration.Key == key {
			return declaration
		}
	}
	t.Fatalf("declaration %s not found", key)
	return Declaration{}
}

func TestConsumerOwnedDeclarations(t *testing.T) {
	t.Run("registers consumer styles profiles and axis spaces from files without integration code [REQ:PS-P0-025]", func(t *testing.T) {
		s := newReqsessionService(t, nil)
		ctx := context.Background()
		rootA, rootB := t.TempDir(), t.TempDir()
		styleKey, profileKey := "consumer-a/blog-style", "consumer-a/blog-profile"
		stylePath := reqsessionWriteDeclaration(t, rootA, "blog-style.json", "style", styleKey, "consumer-a", map[string]any{
			"directives": []string{"Use concrete verbs."},
		})
		profilePath := reqsessionWriteDeclaration(t, rootA, "blog-profile.json", "profile", profileKey, "consumer-a", map[string]any{
			"style_refs": []string{styleKey}, "gateway_role": "write.default",
			"sampler": map[string]any{"kind": "direct", "k": 1}, "budget": map[string]any{"max_output_tokens": 256},
		})
		axisKey := "consumer-a/audience-space"
		reqsessionWriteDeclaration(t, rootA, "audience-space.json", "axis_space", axisKey, "consumer-a", map[string]any{
			"axes": []map[string]any{{"name": "audience", "variants": []string{"builder", "operator"}}},
		})
		otherKey := "consumer-b/news-style"
		reqsessionWriteDeclaration(t, rootB, "news-style.json", "style", otherKey, "consumer-b", map[string]any{
			"directives": []string{"Lead with the change."},
		})

		s.SetDeclarationsRoot(rootA)
		declarations, err := s.Reindex(ctx, "")
		require.NoError(t, err)
		require.Len(t, declarations, 3)
		styleDeclaration := reqsessionDeclarationByKey(t, declarations, styleKey)
		profileDeclaration := reqsessionDeclarationByKey(t, declarations, profileKey)
		axisDeclaration := reqsessionDeclarationByKey(t, declarations, axisKey)
		for _, declaration := range []Declaration{styleDeclaration, profileDeclaration, axisDeclaration} {
			require.Equal(t, "registered", declaration.Status, declaration.Error)
			require.Equal(t, "consumer-a", declaration.CreatedBy)
			require.NotEmpty(t, declaration.ContentHash)
			require.NotEmpty(t, declaration.Record)
		}
		style, err := s.latestStyle(ctx, styleKey)
		require.NoError(t, err)
		require.Equal(t, "file", style.Authority)
		require.Equal(t, stylePath, style.SourcePath)
		require.Equal(t, styleDeclaration.ContentHash, style.ContentHash)
		resolved, err := s.ResolveProfile(ctx, profileKey)
		require.NoError(t, err)
		require.Contains(t, resolved.InstructionText, "Use concrete verbs.")
		require.Equal(t, profilePath, profileDeclaration.Path)

		otherDeclarations, err := s.Reindex(ctx, rootB)
		require.NoError(t, err)
		require.Len(t, otherDeclarations, 1)
		require.Equal(t, otherKey, otherDeclarations[0].Key)
		require.Equal(t, "registered", otherDeclarations[0].Status)
		_, err = s.latestStyle(ctx, otherKey)
		require.NoError(t, err)
		_, err = s.latestStyle(ctx, styleKey)
		require.NoError(t, err, "a second consumer scan must not remove the first consumer's declaration")
		var axisSaved int
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM prose_declarations WHERE record_key=?`, axisKey).Scan(&axisSaved))
		require.Equal(t, 1, axisSaved)
	})
}

func TestFileAsAuthority(t *testing.T) {
	t.Run("keeps declaration files authoritative versions by content hash and refuses collisions [REQ:PS-P0-026]", func(t *testing.T) {
		gw := &reqsessionGateway{}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		root := t.TempDir()
		styleKey, profileKey := "consumer-a/style", "consumer-a/profile"
		styleRecord := map[string]any{"directives": []string{"First directive."}}
		stylePath := reqsessionWriteDeclaration(t, root, "style.json", "style", styleKey, "consumer-a", styleRecord)
		profilePath := reqsessionWriteDeclaration(t, root, "profile.json", "profile", profileKey, "consumer-a", map[string]any{
			"style_refs": []string{styleKey}, "gateway_role": "write.default",
			"sampler": map[string]any{"kind": "direct", "k": 1}, "budget": map[string]any{"max_output_tokens": 256},
		})
		_, err := s.Reindex(ctx, root)
		require.NoError(t, err)
		styleHash := reqsessionFileHash(t, stylePath)
		var recordHash, authority, sourcePath, status string
		require.NoError(t, s.db.QueryRow(`SELECT content_hash, authority, source_path, status FROM prose_records WHERE kind='style' AND record_key=? AND version=1`, styleKey).Scan(&recordHash, &authority, &sourcePath, &status))
		require.Equal(t, styleHash, recordHash)
		require.Equal(t, "file", authority)
		require.Equal(t, stylePath, sourcePath)
		require.Equal(t, "active", status)

		_, err = s.Reindex(ctx, root)
		require.NoError(t, err)
		require.Equal(t, 1, reqsessionRecordVersionCount(t, s, "style", styleKey), "unchanged file content keeps its version")

		styleRecord["directives"] = []string{"Second directive."}
		reqsessionWriteDeclaration(t, root, "style.json", "style", styleKey, "consumer-a", styleRecord)
		_, err = s.Reindex(ctx, root)
		require.NoError(t, err)
		require.Equal(t, 2, reqsessionRecordVersionCount(t, s, "style", styleKey), "changed file content appends a version")
		latest, err := s.latestStyle(ctx, styleKey)
		require.NoError(t, err)
		require.Equal(t, 2, latest.Version)
		require.Equal(t, []string{"Second directive."}, latest.Directives)
		require.Equal(t, reqsessionFileHash(t, stylePath), latest.ContentHash)

		_, err = s.CreateStyle(ctx, Style{Key: styleKey, Directives: []string{"API overwrite."}})
		require.ErrorIs(t, err, ErrProfileDeclared)
		require.Contains(t, err.Error(), stylePath)
		_, err = s.CreateProfile(ctx, Profile{Key: profileKey})
		require.ErrorIs(t, err, ErrProfileDeclared)
		require.Contains(t, err.Error(), profilePath)

		badPath := filepath.Join(root, ".vrooli", "prose-studio", "broken.json")
		require.NoError(t, os.WriteFile(badPath, []byte("{not valid json"), 0o644))
		declarations, err := s.Reindex(ctx, root)
		require.NoError(t, err, "a malformed declaration remains invalid without failing the scan")
		broken := reqsessionDeclarationByPath(t, declarations, badPath)
		require.Equal(t, "invalid", broken.Status)
		require.NotEmpty(t, broken.Error)
		_, err = s.latestStyle(ctx, styleKey)
		require.NoError(t, err)

		collisionKey := "consumer-a/collision-style"
		firstCollision := reqsessionWriteDeclaration(t, root, "a-collision.json", "style", collisionKey, "consumer-a", map[string]any{"directives": []string{"First writer."}})
		secondCollision := reqsessionWriteDeclaration(t, root, "b-collision.json", "style", collisionKey, "consumer-a", map[string]any{"directives": []string{"Second writer."}})
		declarations, err = s.Reindex(ctx, root)
		require.NoError(t, err)
		for _, path := range []string{firstCollision, secondCollision} {
			collision := reqsessionDeclarationByPath(t, declarations, path)
			require.Equal(t, "collision", collision.Status, collision.Error)
			require.Contains(t, collision.Error, "declaration_key_collision")
		}
		collided, err := s.latestStyle(ctx, collisionKey)
		require.NoError(t, err)
		require.Equal(t, []string{"First writer."}, collided.Directives, "collisions never resolve by last writer")

		beforeDelete, err := s.Generate(ctx, GenerateRequest{ProfileKey: profileKey, Query: "write", IncludeCandidates: true})
		require.NoError(t, err)
		require.Equal(t, []string{styleKey + "@2"}, beforeDelete.Candidates[0].Provenance.StyleVersions)
		require.NoError(t, os.Remove(stylePath))
		declarations, err = s.Reindex(ctx, root)
		require.NoError(t, err)
		deleted := reqsessionDeclarationByPath(t, declarations, stylePath)
		require.Equal(t, "unregistered", deleted.Status)
		require.Contains(t, deleted.Error, "no longer exists")
		var rowStatus string
		require.NoError(t, s.db.QueryRow(`SELECT status FROM prose_records WHERE kind='style' AND record_key=? ORDER BY version DESC LIMIT 1`, styleKey).Scan(&rowStatus))
		require.Equal(t, "unregistered", rowStatus)
		historical, err := s.latestStyle(ctx, styleKey)
		require.NoError(t, err)
		require.Equal(t, []string{"Second directive."}, historical.Directives)
		resolved, err := s.ResolveProfile(ctx, profileKey)
		require.NoError(t, err)
		require.Len(t, resolved.Styles, 1)
		require.Equal(t, 2, resolved.Styles[0].Version)
		require.True(t, strings.EqualFold(resolved.Styles[0].Key, styleKey))
	})
}

func reqsessionFileHash(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return hash(raw)
}

func reqsessionRecordVersionCount(t *testing.T, s *Service, kind, key string) int {
	t.Helper()
	var count int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM prose_records WHERE kind=? AND record_key=?`, kind, key).Scan(&count))
	return count
}

func reqsessionDeclarationByPath(t *testing.T, declarations []Declaration, path string) Declaration {
	t.Helper()
	for _, declaration := range declarations {
		if declaration.Path == path {
			return declaration
		}
	}
	t.Fatalf("declaration %s not found", path)
	return Declaration{}
}
