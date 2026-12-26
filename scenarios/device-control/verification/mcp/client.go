package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

const (
	jsonType        = "application/json"
	sandboxMode     = "sandbox"
	exitIncomplete  = 2
	maxReportBytes  = 128 << 10
	maxControlBytes = 4096
	maxReceiptBytes = 8192
	maxPEMBytes     = 64 << 10
	maxRPCBytes     = 32 << 10
	privateFile     = 0o600
	privateDir      = 0o700
)

var (
	errNotFound  = errors.New("verification service returned HTTP 404")
	errNoService = errors.New("offline discovery only. Configure the host with --service-origin for retrieval or --sandbox-origin and --sandbox-ca for a local HTTPS rehearsal, then run --service --ready. See verification/INSTALL.md")
)

func (a *adapter) request(ctx context.Context, method, path string, body []byte, credential, media string, limit int64) ([]byte, error) {
	raw, _, err := a.exchange(ctx, method, path, body, credential, media, limit, "")
	return raw, err
}

func (a *adapter) exchange(ctx context.Context, method, path string, body []byte, credential, media string, limit int64, payment string) ([]byte, http.Header, error) {
	if a.client == nil || a.base == "" {
		return nil, nil, errNoService
	}
	if a.readOnly && method != http.MethodGet {
		return nil, nil, errors.New("remote service supports retrieval only")
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, errors.New("invalid service path")
	}
	req.Header.Set("Accept", media)
	if len(body) > 0 {
		req.Header.Set("Content-Type", jsonType)
	}
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	if payment != "" {
		if a.purchase == nil || a.readOnly || method != http.MethodPost || path != orderPath || a.base != a.purchase.Origin {
			return nil, nil, invalidPayment
		}
		req.Header.Set("Payment-Signature", payment)
	}
	res, err := a.client.Do(req)
	if err != nil {
		return nil, nil, errors.New("verification service unavailable, retry the same request key")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, nil, errNotFound
	}
	if res.StatusCode == http.StatusPaymentRequired && a.purchase != nil && path == orderPath && method == http.MethodPost && payment == "" {
		headers := res.Header.Values("Payment-Required")
		if len(headers) != 1 || len(res.Header.Values("Payment-Response")) != 0 {
			return nil, nil, invalidPayment
		}
		return nil, nil, paymentRequired(headers[0])
	}
	if res.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("verification service returned HTTP %d", res.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind != media {
		return nil, nil, errors.New("unexpected verification response type")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(raw)) > limit || len(raw) == 0 {
		return nil, nil, errors.New("invalid verification response size")
	}
	if media != "application/json" && res.Header.Get("X-Content-SHA256") != contract.Digest(raw) {
		return nil, nil, errors.New("verification response failed digest check")
	}
	return raw, res.Header, nil
}

func (a *adapter) read(ctx context.Context, id, view string) (object, error) {
	var r contract.Report
	var images map[string][]byte
	var err error
	if a.service {
		t, ok := a.tickets[id]
		if !ok {
			return nil, errors.New("order is outside this MCP session")
		}
		delivery, err := a.collect(ctx, t)
		if err != nil {
			return nil, err
		}
		r, images = delivery.report, delivery.images
		if view == "archive" {
			resource := object{"uri": "verification://" + id + "/result.zip", "mimeType": "application/zip", "blob": base64.StdEncoding.EncodeToString(delivery.archive)}
			return object{"content": []object{{"type": "resource", "resource": resource}}}, nil
		}
		if view == "" {
			return content(t.summary(r), false), nil
		}
	} else {
		r, err = a.owner.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if view == "" {
			return content(r, r.Status == contract.Unavailable), nil
		}
	}
	image := images[view]
	if !a.service {
		_, image, err = a.owner.Screenshot(ctx, r, view)
		if err != nil {
			return nil, err
		}
	}
	if len(image) == 0 {
		return nil, errors.New("no retained evidence for this viewport")
	}
	return object{"content": []object{{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(image)}}}, nil
}
