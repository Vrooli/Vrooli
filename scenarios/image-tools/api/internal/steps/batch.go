package steps

import (
	"context"
	"errors"
	"strings"
)

var ErrLicense = errors.New("Do this to more needs a household license on this desktop edition")

// BatchItem retains the prior revision so undo can restore one photo even
// after another fails. Each accepted row follows ordinary render recovery.
type BatchItem struct {
	Before  string  `json:"before"`
	Picture Picture `json:"picture"`
}

func (e *Engine) Batch(ctx context.Context, photo string, strip []Step) (BatchItem, error) {
	if e.BatchAllowed != nil && !e.BatchAllowed(ctx) {
		return BatchItem{}, ErrLicense
	}
	if strings.TrimSpace(photo) == "" || len(strip) == 0 {
		return BatchItem{}, errors.New("choose a photo and at least one step")
	}
	list, err := e.List(ctx, photo, "picture")
	if err != nil {
		return BatchItem{}, err
	}
	var original Picture
	if len(list) > 0 {
		original = list[0]
	} else {
		original, err = e.Edit(ctx, "", Input{Kind: "picture", PhotoID: photo, Steps: []Step{}})
		if err != nil {
			return BatchItem{}, err
		}
	}
	edit := Input{BaseRevision: original.Revision, Kind: "picture", PhotoID: photo, Asks: original.Asks}
	for _, s := range original.Steps {
		edit.Steps = append(edit.Steps, s.Step)
	}
	edit.Steps = append(edit.Steps, strip...)
	p, err := e.Edit(ctx, original.ID, edit)
	if err != nil {
		return BatchItem{}, err
	}
	p, err = e.Render(ctx, p.ID, p.Revision, false)
	if err != nil {
		return BatchItem{}, err
	}
	return BatchItem{Before: original.Revision, Picture: p}, nil
}
