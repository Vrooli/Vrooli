package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"audio-tools/internal/byok/envelope"
	"github.com/vrooli/api-core/lpbsbatch"
)

const (
	batchPendingWait       = 4 * time.Second
	batchPendingFirstDelay = 200 * time.Millisecond
	batchPendingRetries    = 4
)

func (c UnavailableClient) batchCall(ctx context.Context, path, token, operation string, input, output any, insufficient error) error {
	return c.batchRequest(ctx, http.MethodPost, path, token, operation, input, output, insufficient)
}

func (c UnavailableClient) batchRequest(ctx context.Context, method, path, token, operation string, input, output any, insufficient error) error {
	var body []byte
	if input != nil {
		var err error
		body, err = json.Marshal(input)
		if err != nil {
			return err
		}
	}
	submit := method == http.MethodPost && (path == sttBatchPath || path == ttsPresetBatchPath)
	err := c.batchAttempt(ctx, method, path, token, operation, body, output, insufficient, submit)
	if !errors.Is(err, envelope.ErrHostedBatchPending) {
		return err
	}

	// Follow only LPBS's authenticated exact-operation replay. Preserve the
	// serialized payload and idempotency key through the bounded check window.
	wait, stop := context.WithTimeout(ctx, batchPendingWait)
	defer stop()
	for attempt := range batchPendingRetries {
		delay := batchPendingFirstDelay << attempt
		// Desynchronize duplicate callers polling the same replicas.
		delay -= time.Duration(rand.Int64N(int64(delay / 4)))
		timer := time.NewTimer(delay)
		select {
		case <-wait.Done():
			timer.Stop()
		case <-timer.C:
			err = c.batchAttempt(wait, method, path, token, operation, body, output, insufficient, submit)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if wait.Err() != nil {
			return envelope.ErrHostedBatchPending
		}
		if !errors.Is(err, envelope.ErrHostedBatchPending) {
			return err
		}
	}
	return envelope.ErrHostedBatchPending
}

func (c UnavailableClient) batchAttempt(ctx context.Context, method, path, token, operation string, body []byte, output any, insufficient error, submit bool) error {
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", operation)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.Doer.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusServiceUnavailable:
		if submit && response.Header.Get(lpbsbatch.StateHeader) == lpbsbatch.StatePending {
			return envelope.ErrHostedBatchPending
		}
	case http.StatusPaymentRequired:
		if insufficient != nil {
			return insufficient
		}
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
	feature := ""
	if path == ttsPresetBatchPath {
		feature = lpbsbatch.PresetSynthesisFeature
	}
	if err := lpbsbatch.DecodeReceipt(response.Body, feature, output); err != nil {
		return fmt.Errorf("lpbs-batch: decode batch receipt: %w", err)
	}
	return nil
}
