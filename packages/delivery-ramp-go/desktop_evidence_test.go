package deliveryramp

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestPublisherNoticeRequiresExplicitDeclarationAndCompleteNotice(t *testing.T) {
	notice := "Example publisher\nExample terms for the synthetic desktop test.\n"
	inputs, err := PublisherNotice("TEST", []byte(notice))
	if err != nil {
		t.Fatal(err)
	}
	if inputs["desktop.license"] != "TEST" || inputs["desktop.notice_sha256"] != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(notice))) {
		t.Fatalf("matched notice inputs = %#v", inputs)
	}
	for name, test := range map[string]struct {
		declared string
		content  string
	}{
		"absent declaration": {"", notice},
		"label only":         {"MIT", "MIT\n"},
		"heading only":       {"MIT", "# MIT License\nSPDX-License-Identifier: MIT\n"},
		"empty":              {"MIT", ""},
		"conflicting label":  {" Apache-2.0 ", notice},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := PublisherNotice(test.declared, []byte(test.content)); err == nil {
				t.Fatal("incomplete publisher notice qualified")
			}
		})
	}
	if err := CheckDesktopEvidence("linux", "", map[string]string{"desktop.license": "TEST", "desktop.notice_sha256": inputs["desktop.notice_sha256"]}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"desktop.license", "desktop.notice_sha256"} {
		missing := map[string]string{"desktop.license": "TEST", "desktop.notice_sha256": inputs["desktop.notice_sha256"]}
		delete(missing, key)
		if err := CheckDesktopEvidence("linux", "", missing); err == nil {
			t.Fatalf("missing %s qualified", key)
		}
	}
	malformed := map[string]string{"desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + strings.Repeat("Z", 64)}
	if err := CheckDesktopEvidence("linux", "", malformed); err == nil {
		t.Fatal("malformed digest qualified")
	}
}
