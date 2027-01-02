package browserclient

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObservationDelivery(t *testing.T) {
	var raw, stdout bytes.Buffer
	if err := png.Encode(&raw, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(raw.Bytes())
	response := []byte(`{"screenshot":{"media_type":"image/png","data":"` + encoded + `"},"events":[{"authorization_receipt":"private","identity-Token":"private","sequence":9007199254740993}],"permission_ref":"private"}`)
	path := filepath.Join(t.TempDir(), "view.png")
	out := Output{JSON: &stdout, Screenshot: path}
	if err := out.WriteResponse(response); err != nil {
		t.Fatal(err)
	}
	if err := out.WriteResponse(response); err == nil {
		t.Fatal("overwrote an existing screenshot")
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, raw.Bytes()) {
		t.Fatalf("saved image: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("image is not private")
	}
	result, err := MCPResult(response)
	blocks, _ := result["content"].([]any)
	if err != nil || len(blocks) != 2 {
		t.Fatalf("MCP blocks: %v", err)
	}
	b := blocks[1].(map[string]any)
	if b["type"] != "image" || b["data"] != encoded || b["mimeType"] != "image/png" {
		t.Fatal("invalid image block")
	}
	for _, text := range []string{stdout.String(), blocks[0].(map[string]any)["text"].(string)} {
		if !json.Valid([]byte(text)) || strings.Contains(text, "private") || strings.Contains(text, encoded) || !strings.Contains(text, "9007199254740993") {
			t.Fatal("unsafe or lossy output")
		}
	}
}
func TestRejectsInvalidResponse(t *testing.T) {
	for _, s := range []string{`{"identity_token":"private"`, `{}{}`, `{"screenshot":{"media_type":"image/png","data":"YWJj"}}`} {
		out := Output{JSON: &bytes.Buffer{}, Screenshot: filepath.Join(t.TempDir(), "bad")}
		if err := out.WriteResponse([]byte(s)); err == nil {
			t.Fatal("accepted invalid screenshot")
		}
		if _, err := os.Stat(out.Screenshot); !os.IsNotExist(err) {
			t.Fatal("invalid response left an artifact")
		}
	}
}

func TestActionFailureStatus(t *testing.T) {
	for _, tc := range []struct {
		body   string
		failed bool
	}{
		{`{"outcome":{"success":false,"step_type":"click"}}`, true},
		{`{"outcome":{"success":true}}`, false},
		{`{"events":[{"outcome":{"success":false}}]}`, false},
	} {
		var out bytes.Buffer
		err := (Output{JSON: &out}).WriteResponse([]byte(tc.body))
		if (err != nil) != tc.failed || !json.Valid(out.Bytes()) {
			t.Errorf("CLI status %s = %v", tc.body, err)
		}
		result, err := MCPResult([]byte(tc.body))
		if err != nil || (result["isError"] == true) != tc.failed || result["content"] == nil {
			t.Errorf("MCP status %s = %v, %v", tc.body, result, err)
		}
	}
}
