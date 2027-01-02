package main

import "testing"

func TestParseVersionRef(t *testing.T) {
	t.Log("[REQ:WS-P1-001]")
	cases := []struct {
		args        []string
		work, label string
		wantErr     bool
	}{
		{[]string{"lpbs", "v4"}, "lpbs", "v4", false},
		{[]string{"lpbs--v4"}, "lpbs", "v4", false},
		{[]string{"lpbs:v3"}, "lpbs", "v3", false},
		{[]string{"lpbs"}, "", "", true},
		{nil, "", "", true},
	}
	for _, tc := range cases {
		w, l, err := parseVersionRef(tc.args)
		if (err != nil) != tc.wantErr {
			t.Fatalf("parseVersionRef(%v) err=%v wantErr=%v", tc.args, err, tc.wantErr)
		}
		if w != tc.work || l != tc.label {
			t.Fatalf("parseVersionRef(%v) = %q,%q want %q,%q", tc.args, w, l, tc.work, tc.label)
		}
	}
}

func TestArtifactLabels(t *testing.T) {
	t.Log("[REQ:WS-P0-002]")
	fk, fl, sk, sl := artifactLabels("component", "")
	if fk != "html" || fl != "HTML component" || sk != "component" || sl != "Component" {
		t.Fatalf("component labels = %q %q %q %q", fk, fl, sk, sl)
	}
	fk, fl, sk, sl = artifactLabels("image", "pageset")
	if fk != "image" || fl != "Images" || sk != "pageset" || sl != "Page set" {
		t.Fatalf("image labels = %q %q %q %q", fk, fl, sk, sl)
	}
}
