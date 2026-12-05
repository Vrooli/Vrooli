package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/vrooli/crypto-infrastructure-evaluator"
)

func main() {
	if len(os.Args) == 5 && os.Args[1] == "--privacy-captures" {
		evaluatePrivacy(os.Args[2], os.Args[3], os.Args[4])
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--captures" {
		evaluateCaptures(os.Args[2], os.Args[3])
		return
	}
	seeded := len(os.Args) == 3 && os.Args[1] == "--seeded"
	if len(os.Args) != 2 && !seeded {
		fmt.Fprintln(os.Stderr, "usage: ci2-evaluate [--seeded] <private-packet.json>")
		os.Exit(2)
	}
	path := os.Args[len(os.Args)-1]
	f, err := os.Open(path)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	var r any
	if seeded {
		r, err = evaluator.EvaluatePacketSeededSuite(f)
	} else {
		r, err = evaluator.EvaluatePacket(f)
	}
	if err != nil {
		fail(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		fail(err)
	}
}

func evaluatePrivacy(referrerPath, resolverPath, receiptPath string) {
	open := func(path string) *os.File {
		f, err := os.Open(path)
		if err != nil {
			fail(err)
		}
		return f
	}
	r, rr, receipt := open(referrerPath), open(resolverPath), open(receiptPath)
	defer r.Close()
	defer rr.Close()
	defer receipt.Close()
	report, err := evaluator.EvaluateRetainedPrivacyFixtures(r, rr, receipt)
	if err != nil {
		fail(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		fail(err)
	}
}

func evaluateCaptures(root, manifestPath string) {
	f, err := os.Open(manifestPath)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var input struct {
		Evidence    evaluator.CaptureEvidence `json:"evidence"`
		SeededPairs []evaluator.MetadataPair  `json:"seeded_pairs"`
	}
	if err := dec.Decode(&input); err != nil {
		fail(err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		fail(fmt.Errorf("manifest must contain exactly one JSON document"))
	}
	report, err := evaluator.EvaluateCaptureAssessment(root, input.Evidence, input.SeededPairs)
	if err != nil {
		fail(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		fail(err)
	}
}

func fail(err error) { fmt.Fprintln(os.Stderr, "ci2-evaluate:", err); os.Exit(1) }
