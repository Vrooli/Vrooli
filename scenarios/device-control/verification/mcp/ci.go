package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

func writePrivate(path string, data []byte) error {
	f, err := createPrivate(path)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// Validate the complete prior delivery before sending a new request. Only
// normalized relative evidence paths are accepted in a portable CI directory.
func priorResult(dir string, in contract.Input) (contract.Report, error) {
	var r contract.Report
	data, err := readFile(filepath.Join(dir, "report.json"), maxReportBytes)
	if err != nil || strict(data, &r) != nil || !r.ValidFor(in, "") {
		return r, errors.New("previous report must be complete and match this URL, profile and assertions")
	}
	for _, e := range r.Evidence {
		b, err := readFile(filepath.Join(dir, e.Path), contract.MaxImage)
		if err != nil || !e.ValidJPEG(b) {
			return r, errors.New("previous evidence is missing or changed")
		}
	}
	return r, nil
}

func (a *adapter) ci(ctx context.Context, path, key, out, against string, stdout io.Writer) (int, error) {
	if out == "" || (a.imported == nil && !contract.ValidKey(key)) {
		return exitIncomplete, errors.New("CI requires a new --out directory and a --key for each new check")
	}
	data, err := readFile(path, contract.MaxInputBytes)
	if err != nil {
		return exitIncomplete, err
	}
	in, err := contract.ParseInput(data)
	if err != nil {
		return exitIncomplete, err
	}
	if a.service && a.imported == nil {
		if err := a.canCheckout(); err != nil {
			return exitIncomplete, err
		}
		if !a.purchase.matches(in, key) {
			return exitIncomplete, invalidPayment
		}
		if !in.Fixture() && !a.resumable {
			return exitIncomplete, errors.New("hosted HTTPS CI needs the --sandbox-session and --key used for site authorization")
		}
	}
	var previous contract.Report
	if against != "" {
		previous, err = priorResult(against, in)
		if err != nil {
			return exitIncomplete, err
		}
	}
	if err := makePrivateDir(out); err != nil {
		return exitIncomplete, errors.New("use a new writable output directory on a filesystem that enforces owner-only access")
	}
	var delivery *result
	if a.imported != nil {
		delivery, err = a.recoverOrder(ctx)
	} else {
		delivery, err = a.run(ctx, in, key)
	}
	if err != nil {
		return exitIncomplete, err
	}
	r := delivery.report
	if r.Status == contract.Unavailable || r.Status == contract.Running {
		_ = json.NewEncoder(stdout).Encode(r)
		return exitIncomplete, fmt.Errorf("check %s has no complete evidence (%s %s)", r.ID, r.Status, r.Reason)
	}
	if !r.ValidFor(in, r.Key) {
		return exitIncomplete, errors.New("delivery did not match the CI input")
	}
	images := delivery.images
	if !a.service {
		images = map[string][]byte{}
		for _, e := range r.Evidence {
			_, image, err := a.owner.Screenshot(ctx, r, e.Viewport)
			if err != nil {
				return exitIncomplete, err
			}
			images[e.Viewport] = image
		}
	}
	r.Key, r.EvidenceExpiresAt = "", time.Time{}
	if err := makePrivateDir(filepath.Join(out, "evidence")); err != nil {
		return exitIncomplete, err
	}
	for i, e := range r.Evidence {
		r.Evidence[i].Path = "evidence/" + e.Viewport + ".jpg"
		if err := writePrivate(filepath.Join(out, r.Evidence[i].Path), images[e.Viewport]); err != nil {
			return exitIncomplete, err
		}
	}
	writeJSON := func(name string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		return writePrivate(filepath.Join(out, name), append(b, '\n'))
	}
	summary := object{"id": r.ID, "status": r.Status, "checks": len(r.Checks), "evidence": len(r.Evidence), "output": out}
	if t := delivery.ticket; t != nil && t.order.Mode == paidMode {
		summary["order_id"], summary["transaction"], summary["amount_minor"] = t.order.ID, t.order.Transaction, t.order.Amount
		receipt := object{"order_id": t.order.ID, "amount_minor": t.order.Amount, "currency": t.order.Currency, "network": x402order.Network, "transaction": t.order.Transaction, "receipt_id": t.order.Receipt, "result_sha256": t.hash}
		if err := writeJSON("receipt.json", receipt); err != nil {
			return exitIncomplete, err
		}
	}
	if len(delivery.archive) != 0 {
		summary["result_sha256"] = contract.Digest(delivery.archive)
		if err := writePrivate(filepath.Join(out, "result.zip"), delivery.archive); err != nil {
			return exitIncomplete, err
		}
	}
	if against != "" {
		diff, err := contract.Compare(previous, r)
		if err != nil {
			return exitIncomplete, err
		}
		summary["regressions"], summary["fixes"], summary["previous_id"] = diff.Regressions, diff.Fixes, diff.PreviousID
		if err := writeJSON("comparison.json", diff); err != nil {
			return exitIncomplete, err
		}
	}
	if err := writeJSON("report.json", r); err != nil {
		return exitIncomplete, err
	}
	if err := json.NewEncoder(stdout).Encode(summary); err != nil {
		return exitIncomplete, err
	}
	if r.Status == contract.Failed {
		return 1, nil
	}
	return 0, nil
}
