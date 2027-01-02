package artifacts_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vrooli/api-core/folders"

	"vrooli-bridge/internal/artifacts"
)

func letGo(detail string) folders.Report {
	return folders.Report{State: folders.ReportForgotten, Refusal: &folders.Refusal{Reason: folders.ReasonCannotWrite, Detail: detail}}
}

// A folder that a cancelled send was to replace could not go back on its node.
// The record says where it is, in the node's words, once.
func TestTheRecordNamesAFolderThatStaysAsideOnItsNode(t *testing.T) {
	const words = "The folder that was at /n/files/job could not be put back at once. If it is not there, it is at /n/files/replaced-x."
	b := newBench(t, "node", "other")
	cancelled := func(key string) string {
		t.Helper()
		id := b.underWay(key, artifacts.SendFolder{Here: b.folder("work"), There: "job", IfThere: folders.IfThereReplace}).ID
		if _, err := b.service.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	detail := func(id string) string {
		t.Helper()
		now, err := b.service.Get(t.Context(), id)
		if err != nil || now.State != artifacts.FolderFailed || now.Reason != folders.ReasonCancelled {
			t.Fatalf("%s, %s (%v)", now.State, now.Reason, err)
		}
		return now.Detail
	}

	id := cancelled("named")
	_ = b.as("other").Report(t.Context(), id, letGo("Look at /elsewhere."))
	if got := detail(id); got != "" {
		t.Fatalf("another computer wrote %q", got)
	}
	b.says("node", id, letGo(words))
	if got := detail(id); got != "On The node: "+words {
		t.Fatalf("it says %q", got)
	}
	b.says("node", id, letGo("Something else."))
	if got := detail(id); got != "On The node: "+words {
		t.Fatalf("said a second time, it became %q", got)
	}

	// An agent from before this says only that it let go.
	id = cancelled("older agent")
	b.says("node", id, folders.Report{State: folders.ReportForgotten})
	if got := detail(id); got != "" {
		t.Fatalf("it says %q", got)
	}
	if left := b.until(id, "let go of", func(x artifacts.FolderTransfer) bool { return len(x.Forget) == 0 }); left.State != artifacts.FolderFailed {
		t.Fatal(left.State)
	}

	id = b.underWay("failed", artifacts.SendFolder{Here: b.folder("work"), There: "job", IfThere: folders.IfThereReplace}).ID
	b.says("node", id, folders.Report{State: folders.ReportRefused, Refusal: &folders.Refusal{Reason: folders.ReasonCannotWrite, Detail: "It is open. " + words}})
	b.says("node", id, letGo(words))
	if now, _ := b.service.Get(t.Context(), id); now.Detail != "It is open. "+words {
		t.Fatalf("it says it twice: %q", now.Detail)
	}

	id = cancelled("hostile")
	b.says("node", id, letGo("first\x1b[2J\r\nline\u202e\xff"+strings.Repeat("ä", 100_000)+" at /the/end"))
	got := detail(id)
	if n := utf8.RuneCountInString(got); n > 1100 || !utf8.ValidString(got) || strings.ContainsAny(got, "\x1b\r\n\u202e") {
		t.Fatalf("%d characters: %q", n, got[:min(len(got), 200)])
	}
	if !strings.Contains(got, "first") || !strings.HasSuffix(got, "at /the/end") {
		t.Fatalf("what matters was cut: %q", got)
	}

	// The node a return comes from holds no place of a person's here.
	back, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "return", NodeID: "node", There: "job", Here: b.dir + "/home"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.service.Cancel(t.Context(), back.ID); err != nil {
		t.Fatal(err)
	}
	b.says("node", back.ID, letGo(words))
	if got := detail(back.ID); got != "" {
		t.Fatalf("a return says %q", got)
	}
}
