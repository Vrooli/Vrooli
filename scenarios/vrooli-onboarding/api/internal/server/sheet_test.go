package server

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"google.golang.org/protobuf/encoding/protojson"
)

// windowWords are words as a window makes them. They are made up.
const windowWords = "AAAA-BBBB-CCCC-DDDD-EEEE-FFFF"

// keyStore stands in for `vrooli credentials recovery`. It keeps what it was
// asked in a folder, and fails the step named in broken.
func keyStore(t *testing.T, broken string) (asked func() (lines, words string)) {
	t.Helper()
	folder := t.TempDir()
	const script = `
folder=$1 broken=$2; shift 2
echo "$*" >>"$folder/asked"
words=$(cat); printf %s "$words" >"$folder/words"
[ "$4" = "$broken" ] && exit 1
case "$4" in
export) while [ $# -gt 0 ]; do [ "$1" = --output ] && printf 'locked file' >"$2" && printf %s "$2" >"$folder/path"; shift; done; echo '{"written":7,"skipped":[]}' ;;
esac`
	testutil.Swap(t, &doors.Command, func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", append([]string{"-c", script, "fake", folder, broken, name}, args...)...)
	})
	return func() (string, string) {
		lines, _ := os.ReadFile(filepath.Join(folder, "asked"))
		words, _ := os.ReadFile(filepath.Join(folder, "words"))
		if path, err := os.ReadFile(filepath.Join(folder, "path")); err == nil {
			if _, err := os.Stat(filepath.Dir(string(path))); !os.IsNotExist(err) {
				t.Errorf("the file is left behind in %s", filepath.Dir(string(path)))
			}
		}
		return string(lines), string(words)
	}
}

func TestARecoverySheetIsGivenOnceAndKeptNowhere(t *testing.T) {
	server, _ := setupFixture(t)
	asked := keyStore(t, "")
	logged := &strings.Builder{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	response := fakecomputer.Do(t, server, http.MethodPost, setupService+"MakeRecoverySheet", `{"target":"local","words":"`+windowWords+`"}`)
	sheet := &setupv1.MakeRecoverySheetResponse{}
	if err := protojson.Unmarshal(response.Body.Bytes(), sheet); err != nil || response.Code != http.StatusOK {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	lines, words := asked()
	if words != windowWords || strings.Contains(response.Body.String(), words) {
		t.Errorf("the file is locked with %q, and the answer is %s", words, response.Body)
	}
	if string(sheet.GetFile()) != "locked file" || sheet.GetKeyCount() != 7 || sheet.GetMadeAt() == nil || !strings.HasSuffix(sheet.GetFileName(), ".recovery") {
		t.Errorf("sheet = %v", sheet)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a cache may keep it: %q", response.Header().Get("Cache-Control"))
	}
	for _, secret := range []string{words, base64.StdEncoding.EncodeToString(sheet.GetFile())} {
		if strings.Contains(lines+logged.String(), secret) {
			t.Error("the words or the file are on a command line or in the log")
		}
	}
	// The whole of the keys goes in, and the file is opened again before it is given.
	if got := strings.Split(strings.TrimSpace(lines), "\n"); len(got) != 2 ||
		!strings.HasPrefix(got[0], "vrooli credentials recovery export --all --record sheet --output ") || !strings.HasPrefix(got[1], "vrooli credentials recovery verify --input ") {
		t.Errorf("asked = %q", lines)
	}
}

func TestWeakWordsLockNothing(t *testing.T) {
	server, _ := setupFixture(t)
	asked := keyStore(t, "")
	for _, weak := range []string{"", "password", "AAAA-BBBB", strings.ToLower(windowWords), windowWords + "-AAAA"} {
		response := fakecomputer.Do(t, server, http.MethodPost, setupService+"MakeRecoverySheet", `{"words":"`+weak+`"}`)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%q was answered %d", weak, response.Code)
		}
	}
	if lines, _ := asked(); lines != "" {
		t.Errorf("asked = %q", lines)
	}
}

func TestNoSheetWithoutAFileThatOpens(t *testing.T) {
	for _, broken := range []string{"export", "verify"} {
		t.Run(broken, func(t *testing.T) {
			server, _ := setupFixture(t)
			asked := keyStore(t, broken)
			response := fakecomputer.Do(t, server, http.MethodPost, setupService+"MakeRecoverySheet", `{"words":"`+windowWords+`"}`)
			_, words := asked()
			if response.Code != http.StatusBadRequest && response.Code != http.StatusPreconditionFailed {
				t.Errorf("answered %d", response.Code)
			}
			if said := response.Body.String(); !strings.Contains(said, "no sheet was made") || strings.Contains(said, words) {
				t.Errorf("said %s", said)
			}
		})
	}
}

// The sheet shows a secret, so it takes what showing a key takes: a person who
// may change this computer.
func TestOnlyAPersonWhoMayChangeGetsASheet(t *testing.T) {
	server, _ := setupFixture(t)
	asked := keyStore(t, "")
	request := newJSONRequest(http.MethodPost, setupService+"MakeRecoverySheet", `{"words":"`+windowWords+`"}`)
	request.RemoteAddr = "198.51.100.20:44000"
	if response := recordRequest(server.Handler(), request); response.Code != http.StatusUnauthorized {
		t.Errorf("a stranger was answered %d", response.Code)
	}
	if effect, _ := authz.ClassifyProcedure(setupService + "MakeRecoverySheet"); effect != authz.OperationEffectReveal {
		t.Errorf("it counts as %d, not as showing a secret", effect)
	}
	if lines, _ := asked(); lines != "" {
		t.Errorf("asked = %q", lines)
	}
}

// The computer that brings the apps over gets the keys locked with its words.
// Nothing is noted as an export, and nothing stays here.
func TestKeysArePackedForTheComputerThatBringsTheApps(t *testing.T) {
	const pack = "/vrooli.vrooli_onboarding.v1.computers.MovingService/PackKeys"
	server, _ := setupFixture(t)
	asked := keyStore(t, "")
	response := fakecomputer.Do(t, server, http.MethodPost, pack, `{"keys":["vrooli/sky:key"],"words":"`+windowWords+`"}`)
	lines, words := asked()
	if response.Code != http.StatusOK || words != windowWords || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q %s", response.Code, response.Header().Get("Cache-Control"), response.Body)
	}
	if !strings.HasPrefix(lines, "vrooli credentials recovery export --record none --entry vrooli/sky:key --output ") || strings.Contains(lines, windowWords) {
		t.Errorf("asked = %q", lines)
	}
	if weak := fakecomputer.Do(t, server, http.MethodPost, pack, `{"keys":["vrooli/sky:key"],"words":"secret"}`); weak.Code == http.StatusOK {
		t.Errorf("weak words were answered %d", weak.Code)
	}
	stranger := newJSONRequest(http.MethodPost, pack, `{"keys":["vrooli/sky:key"],"words":"`+windowWords+`"}`)
	stranger.RemoteAddr = "198.51.100.20:44000"
	if refused := recordRequest(server.Handler(), stranger); refused.Code != http.StatusUnauthorized {
		t.Errorf("a stranger was answered %d", refused.Code)
	}
}
