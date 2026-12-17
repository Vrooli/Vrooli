package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

type siteOffer struct {
	Offer   string `json:"offer_id"`
	Version int    `json:"offer_version"`
	Mode    string `json:"mode"`
}

// Challenge and preflight share the exact same client-derived buyer as the
// final order. Return only typed public grant data, never the private proof.
func (a *adapter) checkSite(ctx context.Context, in contract.Input, key string, challenge bool) (object, error) {
	if !a.service || a.readOnly || a.client == nil || in.Fixture() {
		return nil, errors.New("site authorization requires a configured rehearsal service and an HTTPS check")
	}
	proof := a.derive("buyer", key)
	binding, err := contract.SiteBinding(contract.Digest([]byte(proof)), in)
	if err != nil {
		return nil, err
	}
	action := "/preflight"
	if challenge {
		action = "/site-challenge"
	}
	payload, _ := json.Marshal(object{"offer_id": tool, "offer_version": 1, "job_input": in})
	raw, err := a.request(ctx, "POST", orderPath+action, payload, proof, jsonType, maxControlBytes)
	if err != nil {
		return nil, err
	}
	expected := siteOffer{tool, 1, sandboxMode}
	if challenge {
		var grant struct {
			siteOffer
			Path  string             `json:"path"`
			Grant contract.SiteGrant `json:"grant"`
		}
		if strict(raw, &grant) != nil || grant.siteOffer != expected || !grant.Grant.ValidFor(binding, in, time.Now()) || grant.Path != grant.Grant.Path() {
			return nil, errors.New("site challenge did not match this buyer and check")
		}
		return content(grant, false), nil
	}
	var check struct {
		siteOffer
		contract.Preflight
	}
	if strict(raw, &check) != nil || check.siteOffer != expected || !check.Valid() {
		return nil, errors.New("invalid site eligibility response")
	}
	return content(check, check.Status != contract.Ready), nil
}

// An opt-in private seed lets separate CI commands derive the same buyer.
// It is bound to one direct TLS rehearsal origin and its pinned certificate.
// Neither the seed nor a proof enters command arguments, reports or stdout.
func (a *adapter) resumeSession(path string) error {
	if !a.service || a.readOnly || a.client == nil || a.sandboxPin == "" || !filepath.IsAbs(path) {
		return errors.New("use an absolute session path and a configured HTTPS rehearsal with a positive budget")
	}
	type state struct {
		Origin      string `json:"origin"`
		Certificate string `json:"certificate_sha256"`
		Seed        []byte `json:"seed"`
	}
	f, err := createPrivate(path)
	if err == nil {
		err = json.NewEncoder(f).Encode(state{a.base, a.sandboxPin, a.seed[:]})
		return errors.Join(err, f.Close())
	}
	if !errors.Is(err, os.ErrExist) {
		return errors.New("cannot create an owner-only session file on this filesystem")
	}
	raw, err := readBounded(path, maxControlBytes, true)
	if err != nil {
		return errors.New("sandbox session requires a private regular file")
	}
	var saved state
	if strict(raw, &saved) != nil || saved.Origin != a.base || saved.Certificate != a.sandboxPin || len(saved.Seed) != len(a.seed) {
		return errors.New("sandbox session does not match the configured authority")
	}
	copy(a.seed[:], saved.Seed)
	return nil
}

func (a *adapter) siteCommand(ctx context.Context, path, key string, challenge bool, out io.Writer) error {
	if !contract.ValidKey(key) {
		return errors.New("site checks require a stable --key")
	}
	raw, err := readFile(path, contract.MaxInputBytes)
	if err != nil {
		return err
	}
	in, err := contract.ParseInput(raw)
	if err != nil {
		return err
	}
	reply, err := a.checkSite(ctx, in, key, challenge)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(reply["structuredContent"]); err != nil {
		return err
	}
	if reply["isError"] == true {
		return errors.New("site is not ready for this check")
	}
	return nil
}
