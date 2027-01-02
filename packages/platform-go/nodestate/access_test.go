package nodestate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func question(id, level string) AccessAsk {
	return AccessAsk{ID: id, Level: level, Reason: "to update your apps", AskedBy: "Demo", AskedAt: noon, ExpiresAt: noon.Add(time.Hour)}
}

func mustBe(t *testing.T, dir, want, when string) {
	t.Helper()
	if level, err := AllowedLevel(dir); level != want || err != nil {
		t.Errorf("%s: %q, %v, want %q", when, level, err, want)
	}
}

// Joining is the one yes. Nothing has to be written for it.
func TestAComputerWithoutALimitAllowsEverything(t *testing.T) {
	dir := t.TempDir()
	mustBe(t, dir, LevelFull, "after joining")
	mustBe(t, "", LevelFull, "without a place")
	for _, level := range []string{LevelOperate, LevelLook, LevelFull, LevelFull} {
		if err := LimitAccess(dir, level, "me", noon); err != nil {
			t.Fatal(err)
		}
		mustBe(t, dir, level, "set to "+level)
	}
	if limit, err := ReadAccessLimit(dir); limit != nil || err != nil {
		t.Errorf("a lifted limit left %v, %v", limit, err)
	}
	if err := LimitAccess(dir, "root", "me", noon); err == nil {
		t.Error("a level nobody knows is set")
	}
	// Whoever this computer joins later finds the same limit.
	if err := LimitAccess(dir, LevelOperate, "me", noon); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ControlPlaneKeyPath(dir), []byte("another"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustBe(t, dir, LevelOperate, "with another control plane")
	if limit, err := ReadAccessLimit(dir); err != nil || limit.SetBy != "me" || !limit.SetAt.Equal(noon) {
		t.Errorf("who set it: %+v, %v", limit, err)
	}
}

func TestALimitThatCannotBeReadCountsAsTheLowest(t *testing.T) {
	for name, content := range map[string]string{"cut off": `{"level":"oper`, "unknown": `{"level":"anything"}`, "none": `{}`, "full": `{"level":"full-control"}`} {
		dir := t.TempDir()
		if err := LimitAccess(dir, LevelOperate, "me", noon); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "access", "limit.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if level, err := AllowedLevel(dir); level != LevelLook || err == nil {
			t.Errorf("%s: %q, %v", name, level, err)
		}
		// A person at this computer can still say yes, and set it again.
		if err := KeepAccessAsk(dir, question("again", LevelOperate)); err != nil {
			t.Fatal(err)
		}
		if _, err := AnswerAccessAsk(dir, "again", true, "me", noon); err != nil {
			t.Fatal(err)
		}
		mustBe(t, dir, LevelOperate, name+", after a yes")
	}
}

func TestAYesLiftsTheLimitAsFarAsWasAsked(t *testing.T) {
	dir := t.TempDir()
	if err := LimitAccess(dir, LevelLook, "me", noon); err != nil {
		t.Fatal(err)
	}
	for _, ask := range []AccessAsk{question("no", LevelFull), question("some", LevelOperate), question("all", LevelFull), question("less", LevelOperate)} {
		if err := KeepAccessAsk(dir, ask); err != nil {
			t.Fatal(err)
		}
	}
	mustBe(t, dir, LevelLook, "a question alone")
	for _, step := range []struct {
		id    string
		allow bool
		want  string
	}{{"no", false, LevelLook}, {"some", true, LevelOperate}, {"all", true, LevelFull}, {"less", true, LevelFull}} {
		if _, err := AnswerAccessAsk(dir, step.id, step.allow, "me", noon); err != nil {
			t.Fatal(err)
		}
		mustBe(t, dir, step.want, step.id)
	}
	if _, err := AnswerAccessAsk(dir, "no", true, "me", noon); !errors.Is(err, ErrAskAnswered) {
		t.Errorf("a second answer counts: %v", err)
	}
	// The question comes again, and it stays as it was asked and answered.
	if err := KeepAccessAsk(dir, question("less", LevelFull)); err != nil {
		t.Fatal(err)
	}
	entries, err := AccessAsks(dir)
	if err != nil || len(entries) != 4 {
		t.Fatalf("%v, %v", entries, err)
	}
	for _, entry := range entries {
		if entry.ID == "less" && entry.Level != LevelOperate {
			t.Error("the question changed after it was asked")
		}
		if entry.Answer == nil || entry.Answer.AnsweredBy != "me" {
			t.Errorf("%s lost its answer", entry.ID)
		}
		if err := ForgetAccessAsk(dir, entry.ID); err != nil {
			t.Error(err)
		}
	}
	if entries, _ := AccessAsks(dir); len(entries) != 0 {
		t.Errorf("after forgetting: %v", entries)
	}
	mustBe(t, dir, LevelFull, "after forgetting")
}

func TestAQuestionThatIsOverOrOddIsNotAnswered(t *testing.T) {
	dir := t.TempDir()
	if err := LimitAccess(dir, LevelLook, "me", noon); err != nil {
		t.Fatal(err)
	}
	if err := KeepAccessAsk(dir, question("late", LevelFull)); err != nil {
		t.Fatal(err)
	}
	if _, err := AnswerAccessAsk(dir, "late", true, "me", noon.Add(time.Hour)); !errors.Is(err, ErrAskNotFound) {
		t.Errorf("a late yes counts: %v", err)
	}
	for _, id := range []string{"", "../up", "a/b", "a.b"} {
		if KeepAccessAsk(dir, question(id, LevelFull)) == nil {
			t.Errorf("%q is kept", id)
		}
		if ForgetAccessAsk(dir, id) == nil {
			t.Errorf("%q is forgotten", id)
		}
	}
	for _, level := range []string{"root", LevelLook, ""} {
		if KeepAccessAsk(dir, question("odd", level)) == nil {
			t.Errorf("a question for %q is kept", level)
		}
	}
	mustBe(t, dir, LevelLook, "at the end")
}
