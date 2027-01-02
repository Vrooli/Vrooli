package steps

import (
	"context"
	"errors"
	"strings"
)

var ErrLicense = errors.New("Do this to more needs a household license on this desktop edition")
var ErrUnfinished = errors.New("Finish or undo the earlier steps on this photo before applying more edits.")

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
	for _, step := range strip {
		if _, granted := withoutApprovals(step, false); granted {
			return BatchItem{}, ErrApproval
		}
	}
	list, err := e.List(ctx, photo, "picture")
	if err != nil {
		return BatchItem{}, err
	}
	var original Picture
	if len(list) > 0 {
		original = list[0]
		// A batch is allowed to append to finished work, never to run
		// somebody else's unfinished strip or displace an in-flight head.
		if original.Status != "completed" && (original.Status != "draft" || len(original.Steps) > 0) {
			return BatchItem{}, ErrUnfinished
		}
	} else {
		original, err = e.Edit(ctx, "", Input{Kind: "picture", PhotoID: photo, Steps: []Step{}})
		if err != nil {
			return BatchItem{}, err
		}
	}
	edit := Input{BaseRevision: original.Revision, Kind: "picture", PhotoID: photo, Asks: original.Asks}
	for _, s := range original.Steps {
		step, granted := withoutApprovals(s.Step, false)
		if !s.Off && s.Slow {
			if s.State != "good" || s.ResultRef == "" {
				return BatchItem{}, ErrUnfinished
			}
			// Reuse the exact pixels even if the model changed. A copied
			// approval is never needed to select an already made result.
			step.UseRef = s.ResultRef
		} else if granted && !s.Off {
			return BatchItem{}, ErrApproval
		}
		edit.Steps = append(edit.Steps, step)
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
