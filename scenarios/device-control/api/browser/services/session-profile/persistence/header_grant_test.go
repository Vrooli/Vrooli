package persistence

import "testing"

func TestBrowserHeaderOriginsStayWithCredentials(t *testing.T) {
	base := &BrowserProfile{ExtraHeaders: map[string]string{"Authorization": "fixture"}, HeaderOrigins: []string{"https://example.org"}}
	saved := BrowserProfileToProto(base)
	roundtrip := BrowserProfileFromProto(saved)
	saved.ExtraHeaders["Authorization"] = "changed"
	saved.HeaderOrigins[0] = "https://other.invalid"
	for _, p := range []*BrowserProfile{base, roundtrip, MergeBrowserProfiles(base, &BrowserProfile{HeaderOrigins: []string{"https://other.invalid"}})} {
		if len(p.HeaderOrigins) != 1 || p.HeaderOrigins[0] != "https://example.org" || p.ExtraHeaders["Authorization"] != "fixture" {
			t.Fatal("profile copied credentials without preserving their exact scope")
		}
	}
	override := &BrowserProfile{ExtraHeaders: map[string]string{"X-Probe": "new"}, HeaderOrigins: []string{"https://other.invalid"}}
	current := MergeBrowserProfiles(roundtrip, override)
	override.HeaderOrigins[0] = "https://changed.invalid"
	if len(current.ExtraHeaders) != 1 || current.ExtraHeaders["X-Probe"] != "new" || len(current.HeaderOrigins) != 1 || current.HeaderOrigins[0] != "https://other.invalid" {
		t.Fatal("override inherited or redirected unrelated credentials")
	}
}
