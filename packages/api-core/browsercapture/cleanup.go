package browsercapture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ReleasePublic removes only an external ephemeral URL capture. Accept the
// original envelope so even a privacy-blocked bundle can be released. Device
// Control independently checks eligibility before deleting the archive.
func (c Client) ReleasePublic(ctx context.Context, raw []byte) error {
	var envelope struct {
		Manifest struct {
			ID      string                             `json:"id"`
			Source  struct{ Kind string }              `json:"source"`
			Privacy struct{ External, Ephemeral bool } `json:"privacy"`
		} `json:"manifest"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	m := envelope.Manifest
	id, err := uuid.Parse(m.ID)
	if err != nil || id.String() != m.ID || m.Source.Kind != "url" || !m.Privacy.External || !m.Privacy.Ephemeral {
		return errors.New("refusing cleanup of a non-public capture")
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		req, e := http.NewRequestWithContext(cleanup, http.MethodDelete, strings.TrimRight(c.BaseURL, "/")+Path+"bundles/"+m.ID, nil)
		if e != nil {
			return e
		}
		res, e := c.HTTP.Do(req)
		if e != nil {
			err = e
			continue
		}
		res.Body.Close()
		if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotFound {
			return nil
		}
		err = fmt.Errorf("capture cleanup returned HTTP %d", res.StatusCode)
		if res.StatusCode < 500 {
			break
		}
	}
	return err
}
