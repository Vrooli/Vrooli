package androidinput

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEncodeRejectsUnsafeCommands(t *testing.T) {
	for _, tc := range []struct {
		sequence uint64
		command  Command
	}{
		{0, Command{Kind: "key", Key: "KEYCODE_SPACE"}},
		{1, Command{Kind: "key", Key: "KEYCODE_SPACE;id"}},
		{1, Command{Kind: "tap", X: -1, Y: 4}},
		{1, Command{Kind: "swipe", EndX: 16384}},
		{1, Command{Kind: "swipe", DurationMS: 10001}},
		{1, Command{Kind: "text", Text: ""}},
		{1, Command{Kind: "text", Text: strings.Repeat("a", 1025)}},
	} {
		if _, err := Encode(tc.sequence, tc.command); err == nil {
			t.Fatalf("accepted invalid command %#v", tc.command)
		}
	}
	got, err := Encode(42, Command{Kind: "swipe", X: 2, Y: 3, EndX: 20, EndY: 30, DurationMS: 400})
	if err != nil || string(got) != "42 S 2 3 20 30 400\n" {
		t.Fatalf("encoded %q: %v", got, err)
	}
	got, err = Encode(43, Command{Kind: "text", Text: "hello%sworld"})
	if err != nil || string(got) != "43 X aGVsbG8lc3dvcmxk\n" {
		t.Fatalf("encoded text %q: %v", got, err)
	}
	jar := BridgeJar()
	if len(jar) < 100 || string(jar[:2]) != "PK" {
		t.Fatal("missing embedded Android dex archive")
	}
	jar[0] = 0
	if BridgeJar()[0] != 'P' {
		t.Fatal("caller mutated embedded artifact")
	}
}

// The host JVM runs the real protocol against a fake Android input class. This
// checks routing and refusal without requiring a device or shell permissions.
func TestBridgeProtocolRunsOnlyValidatedCommands(t *testing.T) {
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Skip("javac unavailable")
	}
	java, err := exec.LookPath("java")
	if err != nil {
		t.Skip("java unavailable")
	}
	dir := t.TempDir()
	mock := filepath.Join(dir, "Input.java")
	const source = `package com.android.commands.input;
import java.nio.file.*;
import java.nio.charset.StandardCharsets;
public class Input {
  public static void main(String[] args) throws Exception {
    if (args[args.length-1].equals("KEYCODE_FAIL")) throw new Exception("fixture");
    Files.write(Paths.get(System.getenv("INPUT_RECEIPT")), (String.join(" ",args)+"\n").getBytes(StandardCharsets.UTF_8), StandardOpenOption.CREATE, StandardOpenOption.APPEND);
  }
}`
	if err := os.WriteFile(mock, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	keyMock := filepath.Join(dir, "KeyEvent.java")
	const keySource = `package android.view;
public class KeyEvent {
  public static int keyCodeFromString(String value) { return value.equals("KEYCODE_UNKNOWN_TEST") ? 0 : 1; }
}`
	if err := os.WriteFile(keyMock, []byte(keySource), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	compile := exec.CommandContext(ctx, javac, "--release", "8", "-d", dir, "bridge/InputBridge.java", mock, keyMock)
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %s: %v", out, err)
	}
	receipt := filepath.Join(dir, "receipt")
	cmd := exec.CommandContext(ctx, java, "-cp", dir, "InputBridge")
	cmd.Env = append(os.Environ(), "INPUT_RECEIPT="+receipt)
	cmd.Stdin = strings.NewReader("1 K KEYCODE_SPACE\n2 T 10 20\n3 S 1 2 3 4 100\n4 K KEYCODE_SPACE;id\n5 T 16384 0\n6 K KEYCODE_UNKNOWN_TEST\n7 K KEYCODE_HOME\n8 X aGVsbG8lc3dvcmxk\n9 X !!!\n10 K KEYCODE_FAIL\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run helper: %s: %v", out, err)
	}
	if string(out) != "READY 1\nOK 1\nOK 2\nOK 3\nERR 4\nERR 5\nERR 6\nOK 7\nOK 8\nERR 9\nERR 10\n" {
		t.Fatalf("unexpected protocol responses: %q", out)
	}
	observed, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if string(observed) != "keyevent KEYCODE_SPACE\ntap 10 20\nswipe 1 2 3 4 100\nkeyevent KEYCODE_HOME\ntext hello%sworld\n" {
		t.Fatalf("unexpected dispatched commands: %q", observed)
	}
}
