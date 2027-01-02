package wiring

import "testing"

func TestReleaseCheckSourcesComeFromServerConfigurationOnly(t *testing.T) {
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "Other/Repo")
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", "")
	sources := releaseCheckSources()
	if len(sources) != 1 || sources[0].ID != "signed" ||
		sources[0].ReleaseURL != "https://github.com/Other/Repo/releases/latest/download" || sources[0].Files != "" {
		t.Fatalf("sources = %+v", sources)
	}
	dir := t.TempDir()
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", dir)
	sources = releaseCheckSources()
	if len(sources) != 2 || sources[1].ID != "media" || sources[1].Files != dir || sources[1].ReleaseURL != "" {
		t.Fatalf("sources = %+v", sources)
	}
	service := ReleaseCheck(nil)
	if service == nil || service.Discover == nil || len(service.Sources) != 2 {
		t.Fatalf("wired release check = %+v", service)
	}
	if sources[0].ID != "signed" || service.Sources[0].ReleaseURL == "" {
		t.Fatalf("wired sources = %+v", service.Sources)
	}
}

func TestLatestReleaseURLNeverFollowsArbitraryLocators(t *testing.T) {
	for input, want := range map[string]string{
		"https://github.com/Vrooli/Vrooli/releases/download":        "https://github.com/Vrooli/Vrooli/releases/latest/download",
		"https://github.com/Vrooli/Vrooli/releases/download/":       "https://github.com/Vrooli/Vrooli/releases/latest/download",
		"https://github.com/Vrooli/Vrooli/releases/latest/download": "https://github.com/Vrooli/Vrooli/releases/latest/download",
		"":                              "",
		"https://example.test/anything": "",
		"http://github.com/Vrooli/Vrooli/releases/download":             "",
		"C:/Users/person/releases/download":                             "",
		"https://github.com/Vrooli/Vrooli/releases/download/../../evil": "",
	} {
		if got := latestReleaseURL(input); got != want {
			t.Errorf("latestReleaseURL(%q) = %q, want %q", input, got, want)
		}
	}
}
