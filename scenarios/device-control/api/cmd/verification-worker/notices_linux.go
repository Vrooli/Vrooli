package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// OpenSCAP runs on the target under deployment-owner control. The worker
// only consumes results. It never installs software, accesses apt or checks
// the workstation from which enrollment was authorized.
type noticeReview struct {
	Digest    string    `json:"results_sha256"`
	CheckedAt time.Time `json:"checked_at"`
	Feed      time.Time `json:"feed_at"`
}

func (n noticeReview) covers(now, until time.Time) bool {
	return contract.ValidOwner(n.Digest) && !n.CheckedAt.After(now) && !n.Feed.After(n.CheckedAt) &&
		!n.CheckedAt.Add(24*time.Hour).Before(until) && !n.Feed.Add(72*time.Hour).Before(until)
}

type ovalProducer struct {
	Name string `xml:"product_name"`
	Time string `xml:"timestamp"`
}
type ovalResults struct {
	XMLName     xml.Name     `xml:"oval_results"`
	Scanner     ovalProducer `xml:"generator"`
	Canonical   ovalProducer `xml:"oval_definitions>generator"`
	Definitions []struct {
		ID    string `xml:"id,attr"`
		Class string `xml:"class,attr"`
	} `xml:"oval_definitions>definitions>definition"`
	Systems []struct {
		Results []struct {
			ID     string `xml:"definition_id,attr"`
			Result string `xml:"result,attr"`
		} `xml:"definitions>definition"`
	} `xml:"results>system"`
}

func reviewNotices(path string) (noticeReview, error) {
	var review noticeReview
	invalid := errors.New("require complete current OpenSCAP results for the dedicated Ubuntu 24.04 target")
	f, err := file(path, 128<<20)
	if err != nil {
		return review, invalid
	}
	defer f.Close()
	h := sha256.New()
	var report ovalResults
	d := xml.NewDecoder(io.TeeReader(f, h))
	if d.Decode(&report) != nil || d.Decode(new(any)) != io.EOF ||
		report.Scanner.Name != "cpe:/a:open-scap:oscap" || report.Canonical.Name != "Canonical OVAL Generator" ||
		len(report.Systems) != 1 || len(report.Definitions) < 2 {
		return review, invalid
	}
	const stamp = "2006-01-02T15:04:05"
	review.CheckedAt, _ = time.Parse(stamp, report.Scanner.Time)
	review.Feed, _ = time.Parse(stamp, report.Canonical.Time)
	review.Digest = hex.EncodeToString(h.Sum(nil))
	now := time.Now().UTC()
	if !review.covers(now, now.Add(contract.MaxWorkerLease)) {
		return review, invalid
	}
	// Verify the release inventory, full coverage and explicit negative patch
	// results. A successful scanner process can still report required updates.
	expected := map[string]string{}
	for _, definition := range report.Definitions {
		if !strings.HasPrefix(definition.ID, "oval:com.ubuntu.noble:def:") || expected[definition.ID] != "" || (definition.Class != "inventory" && definition.Class != "patch") {
			return review, invalid
		}
		expected[definition.ID] = definition.Class
	}
	var inventory, updates int
	for _, result := range report.Systems[0].Results {
		switch expected[result.ID] {
		case "inventory":
			if result.Result != "true" {
				return review, invalid
			}
			inventory++
		case "patch":
			if result.Result == "true" {
				updates++
			} else if result.Result != "false" {
				return review, invalid
			}
		default:
			return review, invalid
		}
		delete(expected, result.ID)
	}
	if len(expected) != 0 || inventory != 1 {
		return review, invalid
	}
	if updates != 0 {
		return review, fmt.Errorf("dedicated host blocked by %d Ubuntu patch notices", updates)
	}
	return review, nil
}
