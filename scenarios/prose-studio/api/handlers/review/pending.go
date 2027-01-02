package review

import (
	"context"
	"encoding/json"
	"errors"
)

// Pending counts current copies that the shared review ledger cannot close.
// Neither the draft text nor the records' owner paths leave Prose Studio.
func (s *Support) Pending(ctx context.Context) (int, error) {
	data, err := s.Worker(ctx, nil, "--owner", s.Owner, "list", "--json")
	if err != nil {
		return 0, err
	}
	var ledger struct {
		Items []struct {
			CanClose *bool `json:"can_close"`
		} `json:"items"`
	}
	if err = json.Unmarshal(data, &ledger); err != nil {
		return 0, err
	}
	if ledger.Items == nil {
		return 0, errors.New("missing review items")
	}
	n := 0
	for _, item := range ledger.Items {
		if item.CanClose == nil {
			return 0, errors.New("missing review status")
		}
		if !*item.CanClose {
			n++
		}
	}
	return n, nil
}
