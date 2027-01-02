package evaluator

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

type ReferrerObservation struct {
	Case                   string `json:"case"`
	Policy                 string `json:"policy"`
	ReceiverOrigin         string `json:"receiver_origin,omitempty"`
	PathOrQueryVisible     bool   `json:"path_or_query_visible"`
	SyntheticMarkerVisible bool   `json:"synthetic_marker_visible"`
	Outcome                string `json:"outcome"`
}

type ResolverObservation struct {
	Observer           string  `json:"observer"`
	PublicName         string  `json:"public_name"`
	TargetID           string  `json:"target_id"`
	ANTID              string  `json:"ant_id"`
	HTTPStatus         int     `json:"http_status"`
	ObservationTimeUTC string  `json:"observation_time_utc"`
	ResolvedAtUTC      string  `json:"resolved_at_utc"`
	AgeSeconds         float64 `json:"age_seconds"`
	TTLSeconds         int64   `json:"ttl_seconds"`
	WithinTTL          bool    `json:"within_ttl"`
	Retries            int     `json:"retries"`
	ResidualRisk       string  `json:"residual_risk"`
}

type RetainedPrivacyReport struct {
	Version          string                `json:"version"`
	ReferrerObserver string                `json:"referrer_observer"`
	ReferrerCases    []ReferrerObservation `json:"referrer_cases"`
	Resolver         ResolverObservation   `json:"resolver_observation"`
	ClaimBoundary    string                `json:"claim_boundary"`
}

// EvaluateRetainedPrivacyFixtures derives bounded observations directly from
// phase 13's captured receiver headers and phase 16's retained raw response and
// request receipt. It does not generalize beyond those recorded sessions.
func EvaluateRetainedPrivacyFixtures(referrerJSON, resolverJSON, receiptJSON io.Reader) (RetainedPrivacyReport, error) {
	var browser struct {
		Scope string `json:"scope"`
		Cases []struct {
			Case     string  `json:"case"`
			Policy   string  `json:"source_policy"`
			Referer  *string `json:"receiver_referer"`
			Accepted bool    `json:"accepted"`
		} `json:"cases"`
	}
	if err := decodeOne(referrerJSON, &browser); err != nil {
		return RetainedPrivacyReport{}, fmt.Errorf("decode referrer capture: %w", err)
	}
	if !strings.Contains(browser.Scope, "loopback-only synthetic") || len(browser.Cases) == 0 {
		return RetainedPrivacyReport{}, fmt.Errorf("referrer capture scope/cases unsupported")
	}
	report := RetainedPrivacyReport{Version: "ci2-retained-privacy/v1", ReferrerObserver: "synthetic loopback gateway receiver", ClaimBoundary: "One loopback browser capture and one Turbo resolver response; no production exposure, observer independence, anonymity, or untraceability claim."}
	for _, c := range browser.Cases {
		if !c.Accepted || c.Case == "" {
			return RetainedPrivacyReport{}, fmt.Errorf("unaccepted or unnamed referrer observation")
		}
		ob := ReferrerObservation{Case: c.Case, Policy: c.Policy, Outcome: "no referer header observed"}
		if c.Referer != nil {
			u, err := url.Parse(*c.Referer)
			if err != nil {
				return RetainedPrivacyReport{}, fmt.Errorf("parse case %q referer: %w", c.Case, err)
			}
			ob.ReceiverOrigin = u.Scheme + "://" + u.Host
			ob.PathOrQueryVisible = u.EscapedPath() != "/" || u.RawQuery != ""
			ob.SyntheticMarkerVisible = strings.Contains(*c.Referer, "synthetic-route-marker-phase13")
			ob.Outcome = "origin observed; path and query hidden"
			if ob.PathOrQueryVisible {
				ob.Outcome = "path or query observed"
			}
		}
		report.ReferrerCases = append(report.ReferrerCases, ob)
	}
	var receipt struct {
		URL      string `json:"url"`
		Started  string `json:"started_at_utc"`
		Finished string `json:"finished_at_utc"`
		Status   int    `json:"http_status"`
		Retries  int    `json:"retries"`
		Hash     string `json:"response_sha256"`
	}
	if err := decodeOne(receiptJSON, &receipt); err != nil {
		return RetainedPrivacyReport{}, fmt.Errorf("decode resolver receipt: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resolverJSON, 4<<20+1))
	if err != nil {
		return RetainedPrivacyReport{}, err
	}
	if len(body) > 4<<20 {
		return RetainedPrivacyReport{}, fmt.Errorf("resolver capture exceeds 4 MiB")
	}
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != receipt.Hash {
		return RetainedPrivacyReport{}, fmt.Errorf("resolver receipt SHA-256 does not match captured body")
	}
	var resolver struct {
		TxID       string `json:"txId"`
		ANTID      string `json:"antId"`
		TTL        int64  `json:"ttlSeconds"`
		ResolvedAt int64  `json:"resolvedAt"`
	}
	if err := decodeOne(bytes.NewReader(body), &resolver); err != nil {
		return RetainedPrivacyReport{}, fmt.Errorf("decode resolver response: %w", err)
	}
	if resolver.TxID == "" || resolver.ANTID == "" || resolver.TTL <= 0 || receipt.Status != 200 || receipt.Retries != 0 {
		return RetainedPrivacyReport{}, fmt.Errorf("resolver response/receipt incomplete or outside one-shot success scope")
	}
	observed, err := time.Parse(time.RFC3339Nano, receipt.Finished)
	if err != nil {
		return RetainedPrivacyReport{}, err
	}
	resolved := time.UnixMilli(resolver.ResolvedAt).UTC()
	age := observed.Sub(resolved).Seconds()
	if age < 0 {
		return RetainedPrivacyReport{}, fmt.Errorf("resolver timestamp is in the future")
	}
	publicName := ""
	if u, e := url.Parse(receipt.URL); e == nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 {
			publicName = parts[len(parts)-1]
		}
	}
	if publicName == "" || receipt.Hash == "" || receipt.Started == "" {
		return RetainedPrivacyReport{}, fmt.Errorf("resolver receipt lacks name or byte provenance")
	}
	report.Resolver = ResolverObservation{Observer: "Turbo", PublicName: publicName, TargetID: resolver.TxID, ANTID: resolver.ANTID, HTTPStatus: receipt.Status, ObservationTimeUTC: observed.UTC().Format(time.RFC3339Nano), ResolvedAtUTC: resolved.Format(time.RFC3339Nano), AgeSeconds: age, TTLSeconds: resolver.TTL, WithinTTL: age <= float64(resolver.TTL), Retries: receipt.Retries, ResidualRisk: "One resolver received the public name and caller network metadata; one within-TTL response matching a prior target does not prove independent operators or fresh chain confirmation."}
	return report, nil
}

func decodeOne(r io.Reader, out any) error {
	d := json.NewDecoder(r)
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected exactly one JSON document")
	}
	return nil
}
