package hub

import "testing"

func TestPushTitleIsTheProducerHeadline(t *testing.T) {
	cases := []struct {
		name, display, title, want string
	}{
		{"no source prefix", "Web Console", "Agent turn finished", "Agent turn finished"},
		{"no display is passthrough", "", "Agent needs your input", "Agent needs your input"},
		{"empty title falls back to name", "Web Console", "", "Web Console"},
		{"trims whitespace", "  Web Console  ", "  Agent turn finished  ", "Agent turn finished"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pushTitle(tc.display, tc.title); got != tc.want {
				t.Fatalf("pushTitle(%q, %q) = %q, want %q", tc.display, tc.title, got, tc.want)
			}
		})
	}
}

func TestDecisionPushCopy(t *testing.T) {
	const question = "Allow one read-only audit of Vrooli’s working copies?"
	const recommendation = "Recommended: Allow the audit."
	const pointer = "Notification available in notification-hub"
	for _, tc := range []struct {
		title, body         string
		approved            bool
		wantTitle, wantBody string
	}{
		{"Decision required", question, true, question, "Open to review your choices."},
		{"Decision needed: Allow one read-only audit…", question + "\n" + recommendation, true, question, recommendation},
		{"Storage needs attention", question, true, "Storage needs attention", question},
		{question, pointer, false, "Decision available", pointer},
	} {
		title, body := decisionPushCopy(tc.title, tc.body, question, tc.approved)
		if title != tc.wantTitle || body != tc.wantBody {
			t.Fatalf("copy for %q = (%q, %q), want (%q, %q)", tc.title, title, body, tc.wantTitle, tc.wantBody)
		}
	}
}

func TestStatusPushBodyExplainsOptionalSteering(t *testing.T) {
	const prompt = "What should change?"
	cases := []struct {
		template, body, want string
		questions            int
	}{
		{"daily-briefing", prompt, "See what’s moving, what’s blocked, and what’s planned. Reply only if you want to change the plan.", 0},
		{"opportunity-roadmap", prompt, "See what’s up next and what’s on hold. Reply only if you want to change the priorities.", 0},
		{"daily-briefing", "Two projects shipped.", "Two projects shipped.", 0},
		{"daily-briefing", prompt, prompt, 1},
		{"other", prompt, prompt, 0},
	}
	for _, tc := range cases {
		if got := statusPushBody(tc.body, prompt, tc.template, tc.questions); got != tc.want {
			t.Errorf("%s with %d questions: got %q, want %q", tc.template, tc.questions, got, tc.want)
		}
	}
}
