package inspection

import (
	"strings"
	"testing"
)

func TestEmploymentGapsUseExperienceAndConservativeDates(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		count      int
	}{
		{"month gap reverse order", "Experience\nRole B | Jan 2022 - present\nRole A | Jan 2019 - Jun 2020", 1},
		{"year uncertainty", "Experience\n2018 - 2020\n2021 - 2023", 0},
		{"year gap", "Experience\n2018 - 2019\n2021 - 2023", 1},
		{"overlapping roles", "Experience\n2015 - 2022\n2017 - 2018\n2023 - 2024", 0},
		{"other sections excluded", "Education\n2010 - 2012\nExperience\n2018 - 2020\nSkills\n2022 - 2024", 0},
		{"invalid months", "Experience\n13/2018 - 14/2019\n01/2022 - 12/2023", 0},
		{"present covers later roles", "Experience\n2020 - present\n2024 - 2025", 0},
		{"less than six months", "Experience\nJan 2019 - Dec 2020\nJun 2021 - Dec 2022", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := employmentGapFindings(tc.text)
			if len(got) != tc.count {
				t.Fatalf("got %#v", got)
			}
			for _, f := range got {
				if f.Line == 0 || f.Evidence == "" || f.Severity != "suggestion" {
					t.Fatalf("missing evidence: %#v", f)
				}
			}
		})
	}
}

func TestEmployerChecksAreSituationSpecific(t *testing.T) {
	text := "To whom it may concern,\nI improved sales by 25%."
	for _, tc := range []struct {
		situation          string
		metric, salutation bool
	}{
		{"resume", true, false}, {"cover-letter", true, true}, {"email", false, false},
	} {
		var metric, salutation bool
		for _, f := range Analyze(text, tc.situation).Findings {
			metric = metric || strings.HasPrefix(f.ID, "employment-metric-")
			salutation = salutation || strings.HasPrefix(f.ID, "generic-salutation-")
		}
		if metric != tc.metric || salutation != tc.salutation {
			t.Errorf("%s: metric=%v salutation=%v", tc.situation, metric, salutation)
		}
	}
	resume := "Experience\n2018 - 2019\n2021 - 2023"
	if len(employmentGapFindings(resume)) != 1 {
		t.Fatal("gap not detected")
	}
	for _, f := range Analyze(resume, "email").Findings {
		if strings.HasPrefix(f.ID, "employment-gap-") {
			t.Fatal("gap check leaked into email")
		}
	}
}
