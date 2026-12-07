package stagedmessages

import (
	"context"
	"fmt"
	"strings"
	"testing"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestRenderPatchProducesBoundedUnifiedHunksWithoutGit(t *testing.T) {
	beforeLines := make([]string, 20)
	afterLines := make([]string, 20)
	for index := range beforeLines {
		beforeLines[index] = "line-" + string(rune('a'+index)) + "\n"
		afterLines[index] = beforeLines[index]
	}
	afterLines[1] = "changed-first\n"
	afterLines[18] = "changed-last\n"
	before := []byte(strings.Join(beforeLines, ""))
	after := []byte(strings.Join(afterLines, ""))

	patch, err := renderPatch(context.Background(), "src/example.go", before, after)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(patch, "@@ ") != 2 {
		t.Fatalf("distant changes should form two hunks, got:\n%s", patch)
	}
	if !strings.HasPrefix(patch, "--- a/src/example.go\n+++ b/src/example.go\n") || !strings.Contains(patch, "-line-b\n+changed-first\n") || !strings.Contains(patch, "-line-s\n+changed-last\n") {
		t.Fatalf("unified patch lost file identity or changed lines:\n%s", patch)
	}
}

func TestUnifiedDiffLineAlignmentReconstructsInputs(t *testing.T) {
	cases := []struct {
		name   string
		before string
		after  string
	}{
		{name: "replace", before: "a\nb\nc\n", after: "a\nx\nc\n"},
		{name: "insert", before: "a\nc\n", after: "a\nb\nc\n"},
		{name: "delete", before: "a\nb\nc\n", after: "a\nc\n"},
		{name: "empty sides", before: "", after: "new file\n"},
		{name: "no final newline", before: "old", after: "new"},
		{name: "repeated lines", before: "same\nsame\nend\n", after: "same\ninsert\nsame\nend\n"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			before, after := splitLines([]byte(test.before)), splitLines([]byte(test.after))
			ops := unifiedDiffLines(before, after)
			var reconstructedBefore, reconstructedAfter strings.Builder
			for _, op := range ops {
				if op.tag != '+' {
					reconstructedBefore.WriteString(op.text)
				}
				if op.tag != '-' {
					reconstructedAfter.WriteString(op.text)
				}
			}
			if reconstructedBefore.String() != test.before || reconstructedAfter.String() != test.after {
				t.Fatalf("ops reconstructed before=%q after=%q", reconstructedBefore.String(), reconstructedAfter.String())
			}
			patch, err := renderPatch(context.Background(), "path with space.txt", []byte(test.before), []byte(test.after))
			if err != nil || !strings.Contains(patch, "--- a/path with space.txt\n") || !strings.Contains(patch, "+++ b/path with space.txt\n") {
				t.Fatalf("patch headers missing: %q err=%v", patch, err)
			}
			if test.name == "empty sides" && !strings.Contains(patch, "@@ -0,0 +1 @@") {
				t.Fatalf("empty-file addition has invalid unified range: %q", patch)
			}
			if test.name == "no final newline" && strings.Count(patch, "\\ No newline at end of file") != 2 {
				t.Fatalf("missing final-newline markers: %q", patch)
			}
		})
	}
}

func TestRenderPatchQuotesControlCharactersAndHonorsCancellation(t *testing.T) {
	patch, err := renderPatch(context.Background(), "tab\tname.txt", []byte("old\n"), []byte("new\n"))
	if err != nil || !strings.Contains(patch, `--- "a/tab\tname.txt"`) {
		t.Fatalf("control-character path was not quoted: %q err=%v", patch, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = renderPatch(ctx, "file.txt", []byte("old\n"), []byte("new\n")); err == nil {
		t.Fatal("canceled patch render succeeded")
	}
}

func TestUnifiedDiffReconstructsSmallRepeatedLineMatrices(t *testing.T) {
	var inputs []string
	for length := 0; length <= 4; length++ {
		for mask := 0; mask < 1<<length; mask++ {
			var input strings.Builder
			for index := 0; index < length; index++ {
				if mask&(1<<index) == 0 {
					input.WriteString("a\n")
				} else {
					input.WriteString("b\n")
				}
			}
			inputs = append(inputs, input.String())
		}
	}
	for _, before := range inputs {
		for _, after := range inputs {
			ops := unifiedDiffLines(splitLines([]byte(before)), splitLines([]byte(after)))
			var gotBefore, gotAfter strings.Builder
			for _, op := range ops {
				if op.tag != '+' {
					gotBefore.WriteString(op.text)
				}
				if op.tag != '-' {
					gotAfter.WriteString(op.text)
				}
			}
			if gotBefore.String() != before || gotAfter.String() != after {
				t.Fatalf("before=%q after=%q reconstructed as %q and %q", before, after, gotBefore.String(), gotAfter.String())
			}
		}
	}
}

func TestBlobIDForBytesUsesExpectedGitObjectFormat(t *testing.T) {
	data := []byte("hello\n")
	sha1ID, err := blobIDForBytes(data, strings.Repeat("0", 40))
	if err != nil || sha1ID != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Fatalf("SHA-1 Git blob id = %q, err=%v", sha1ID, err)
	}
	sha256ID, err := blobIDForBytes(data, strings.Repeat("0", 64))
	if err != nil || len(sha256ID) != 64 {
		t.Fatalf("SHA-256 Git blob id = %q, err=%v", sha256ID, err)
	}
	if _, err = blobIDForBytes(data, "not-an-object-id"); err == nil {
		t.Fatal("unsupported object identity width was accepted")
	}
}

func TestCapturedWorktreeEvidenceChecksGitBlobIDsInProcess(t *testing.T) {
	before, after := []byte("before\n"), []byte("after\n")
	oldID, err := gitBlobID("sha1", before)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := gitBlobID("sha1", after)
	if err != nil {
		t.Fatal(err)
	}
	file := &v1.StagedMessageFile{Path: "file.txt", OldBlobId: oldID, NewBlobId: newID, OldMode: "100644", NewMode: "100644"}
	evidence, err := capturedWorktreeEvidence(context.Background(), t.TempDir(), file, FileBytes{Before: before, After: after})
	if err != nil || !evidence.CompletePatch || !strings.Contains(evidence.Patch, "+after") {
		t.Fatalf("captured evidence failed pure blob verification/rendering: %+v, %v", evidence, err)
	}
	if _, err = capturedWorktreeEvidence(context.Background(), t.TempDir(), file, FileBytes{Before: before, After: []byte("drifted\n")}); err == nil {
		t.Fatal("captured worktree bytes that do not match immutable blob ID were accepted")
	}
}

func BenchmarkRenderPatchInMemory(b *testing.B) {
	var before, after strings.Builder
	for index := 0; index < 240; index++ {
		fmt.Fprintf(&before, "line-%03d stable value\n", index)
		value := "stable value"
		if index == 12 || index == 120 || index == 220 {
			value = "changed value"
		}
		fmt.Fprintf(&after, "line-%03d %s\n", index, value)
	}
	oldBytes, newBytes := []byte(before.String()), []byte(after.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(oldBytes) + len(newBytes)))
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := renderPatch(context.Background(), "scenarios/example.go", oldBytes, newBytes); err != nil {
			b.Fatal(err)
		}
	}
}
