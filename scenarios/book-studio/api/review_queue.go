package main

import (
	"context"
	"encoding/json"
	"errors"
)

// Count the same concepts shown by ConceptList in review mode. A failed
// portfolio projection must never be interpreted as clearing the queue.
func pendingConcepts(ctx context.Context, worker reviewWorker) (int, error) {
	data, err := worker(ctx, nil, "concepts")
	if err != nil {
		return 0, err
	}
	var result struct {
		Concepts []struct {
			Review struct {
				State string `json:"state"`
			} `json:"review"`
		} `json:"concepts"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return 0, err
	}
	if result.Concepts == nil {
		return 0, errors.New("missing portfolio concepts")
	}
	count := 0
	for _, concept := range result.Concepts {
		switch concept.Review.State {
		case "attention", "awaiting":
			count++
		case "":
			return 0, errors.New("missing concept review state")
		}
	}
	return count, nil
}
