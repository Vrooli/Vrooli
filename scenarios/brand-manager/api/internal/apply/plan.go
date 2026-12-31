package apply

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/vrooli/repo-contract-go/brandlock"
)

var ErrChanged = errors.New("The app or brand changed while preparing these files. Preview the changes again.")

// Previews and writes use one plan. Renderers never write into the scenario.
// A second element can build on a previous element's output, such as typography
// and colors sharing one stylesheet.
type plan struct {
	*service
	scenario      string
	inputs, files map[string][]byte
}

func (p *plan) read(ctx context.Context, name string) ([]byte, error) {
	if data, ok := p.files[name]; ok {
		return data, nil
	}
	if data, ok := p.inputs[name]; ok {
		return data, nil
	}
	raw, err := p.workspace.ReadFile(ctx, p.scenario, name)
	if err == nil {
		p.inputs[name] = raw
	}
	return raw, err
}

func (p *plan) validate(ctx context.Context) error {
	for name, before := range p.inputs {
		current, err := p.workspace.ReadFile(ctx, p.scenario, name)
		if err != nil {
			return err
		}
		if (before == nil) != (current == nil) || !bytes.Equal(before, current) {
			return ErrChanged
		}
	}
	return ctx.Err()
}

type pinState int

const (
	unpinned pinState = iota
	matchingPin
	conflictingPin
)

// Both markers must agree before a Connect assignment can keep an existing
// pin. Only delivery can replace the files covered by the lock.
func (p *plan) releasePin(ctx context.Context, brand BrandView) (pinState, error) {
	lock, err := p.read(ctx, brandlock.Path)
	if err != nil {
		return unpinned, err
	}
	raw, err := p.read(ctx, ".vrooli/service.json")
	if err != nil {
		return unpinned, err
	}
	var doc struct {
		Branding struct {
			Brand   string
			Version int
		}
	}
	if raw != nil && json.Unmarshal(raw, &doc) != nil {
		return unpinned, ErrInvalidApply{Field: "scenario_name", Reason: "check the app's service.json before applying changes"}
	}
	if lock == nil && doc.Branding.Version == 0 {
		return unpinned, nil
	}
	var receipt brandlock.Release
	if json.Unmarshal(lock, &receipt) != nil || len(receipt.Files) == 0 ||
		receipt.Version < 1 || receipt.Brand != doc.Branding.Brand || receipt.Version != doc.Branding.Version ||
		receipt.Brand != brand.ID || receipt.Version != brand.Version {
		return conflictingPin, nil
	}
	return matchingPin, nil
}
