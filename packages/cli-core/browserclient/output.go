// Package browserclient presents broker results to agent CLIs and MCP.
// Owner credentials and permission evidence never belong in model output.
package browserclient

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strings"
)

// ReadResponse allows a full viewport image without ever returning truncated
// JSON. Truncated responses must not bypass the authority filter.
func ReadResponse(r io.Reader) ([]byte, error) {
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("browser response exceeds 32 MiB")
	}
	return data, nil
}

type Output struct {
	JSON       io.Writer
	Screenshot string
}

func (o Output) WriteResponse(data []byte) error {
	if o.JSON == nil {
		return nil
	}
	value, err := decode(data)
	if err != nil {
		return err
	}
	if o.Screenshot != "" {
		shot, ok := imageFields(value)
		if !ok {
			return errors.New("the browser did not return a screenshot")
		}
		if err := save(shot, o.Screenshot); err != nil {
			return err
		}
		delete(shot, "data")
		shot["path"] = o.Screenshot
	}
	writer := json.NewEncoder(o.JSON)
	if err := writer.Encode(value); err != nil {
		return err
	}
	if failedAction(value) {
		return errors.New("browser action failed, check the reported outcome before retrying")
	}
	return nil
}

// An HTTP success delivers an action outcome. The browser may still have
// failed the step. Only the current result sets the tool status. A prior
// failure in a trace must not make reading the trace itself fail.
func failedAction(value any) bool {
	root, _ := value.(map[string]any)
	outcome, _ := root["outcome"].(map[string]any)
	return outcome["success"] == false
}

// MCPResult keeps image bytes in one native image block, outside model text.
func MCPResult(data []byte) (map[string]any, error) {
	value, err := decode(data)
	if err != nil {
		return nil, err
	}
	content := make([]any, 1, 2)
	if shot, ok := imageFields(value); ok {
		content = append(content, map[string]any{"type": "image", "data": shot["data"], "mimeType": shot["media_type"]})
		delete(shot, "data")
	}
	summary, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	content[0] = map[string]any{"type": "text", "text": string(summary)}
	result := map[string]any{"content": content}
	if failedAction(value) {
		result["isError"] = true
	}
	return result, nil
}

func imageFields(value any) (map[string]any, bool) {
	root, _ := value.(map[string]any)
	shot, _ := root["screenshot"].(map[string]any)
	data, _ := shot["data"].(string)
	media, _ := shot["media_type"].(string)
	return shot, data != "" && (media == "image/png" || media == "image/jpeg")
}

func save(shot map[string]any, path string) error {
	raw, err := base64.StdEncoding.DecodeString(shot["data"].(string))
	if err != nil {
		return errors.New("invalid browser image encoding")
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || "image/"+format != shot["media_type"] {
		return errors.New("invalid browser image")
	}
	// The destination comes from the local caller. A remote browser cannot
	// select a filename, overwrite an existing file or follow a final symlink.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("save screenshot: %w", err)
	}
	_, writeErr := file.Write(raw)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("save screenshot: %w", err)
	}
	return nil
}

func decode(data []byte) (any, error) {
	var value any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if d.Decode(&value) != nil || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid browser response")
	}
	redact(value)
	return value, nil
}

var normalize = strings.NewReplacer("_", "", "-", "")

func redact(value any) {
	switch current := value.(type) {
	case map[string]any:
		for key, nested := range current {
			switch strings.ToLower(normalize.Replace(key)) {
			case "permissionref", "permissionprofile", "profile", "profileref", "profileid", "identityprofile", "identityevidence", "identitytoken", "grantreceipt", "browsergrantreceipt", "credential", "credentialid", "credentials", "authorizationreceipt", "approvalreceipt":
				delete(current, key)
			default:
				redact(nested)
			}
		}
	case []any:
		for _, nested := range current {
			redact(nested)
		}
	}
}
