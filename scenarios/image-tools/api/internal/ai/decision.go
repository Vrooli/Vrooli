package ai

import (
	"context"
	"encoding/json"
	"errors"
	"image-tools/internal/safety"
	"slices"
)

// BatchReviewer retains the single process/model load for all variations.
// It carries facts and duties back to the runner, which owns the bytes.
func BatchReviewer(d *safety.Decisions) OutputScanner {
	return func(ctx context.Context, images [][]byte) (ReviewBatch, error) {
		results, evidence, err := d.Review(ctx, images)
		var missing *safety.MissingWeightsError
		if errors.As(err, &missing) {
			return ReviewBatch{}, &ReviewWeightsMissing{IDs: missing.IDs}
		}
		if err != nil {
			return ReviewBatch{}, err
		}
		batch := ReviewBatch{Evidence: evidence}
		for _, r := range results {
			finding, _ := json.Marshal(r.Finding)
			scan := ScanVerdict{Evidence: evidence, Finding: string(finding), Score: r.Finding.NSFWScore, Detail: r.Finding.Detail, ReasonCode: string(r.Finding.ReasonCode), NSFW: r.Facts["picture.sexual"] != "no", DropVariation: d.Gate.Policy().Tier == safety.TierLocal}
			if denial := r.Answer.Err(); denial != nil {
				scan.HardRefusal = denial.Error()
				scan.ReasonCode = r.Answer.Because[0].ID
				scan.Hold = slices.Contains(r.Answer.Must, "hold") && !slices.Contains(r.Answer.Must, "discard") && r.Facts["person.young"] == "no"
			}
			batch.Verdicts = append(batch.Verdicts, scan)
		}
		return batch, nil
	}
}
