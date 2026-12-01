package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"audio-tools/internal/byok/envelope"
)

func (c UnavailableClient) batchCall(ctx context.Context, path, token, operation string, input, output any, insufficient error) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", operation)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.Doer.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusPaymentRequired:
		return insufficient
	case http.StatusUnauthorized:
		return envelope.ErrHostedBatchUnauthenticated
	case http.StatusForbidden:
		return envelope.ErrHostedBatchForbidden
	case http.StatusConflict, http.StatusGone:
		return envelope.ErrHostedBatchConflict
	}
	if output == nil && response.StatusCode == http.StatusNoContent {
		return nil
	}
	if output == nil || response.StatusCode != http.StatusOK {
		return fmt.Errorf("lpbs-batch: batch endpoint returned %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if err := decoder.Decode(output); err != nil {
		return fmt.Errorf("lpbs-batch: decode batch receipt: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("lpbs-batch: expected exactly one batch receipt")
	}
	return nil
}
