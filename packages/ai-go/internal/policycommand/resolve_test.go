package policycommand

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type testResult struct {
	Model string `json:"model"`
}

type testRunner struct {
	name string
	args []string
	out  []byte
	err  error
}

func (r *testRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.name = name
	r.args = append([]string(nil), args...)
	return r.out, r.err
}

func TestResolveBuildsCommandAndDecodesModel(t *testing.T) {
	runner := &testRunner{out: []byte(`{"model":"model:latest"}`)}
	got, err := Resolve[testResult](context.Background(), runner, " ", "resource-test", "--role", "chat.default", func(v testResult) string { return v.Model })
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "model:latest" || runner.name != "resource-test" {
		t.Fatalf("result=%+v command=%q", got, runner.name)
	}
	want := []string{"policy", "resolve", "--role", "chat.default", "--json"}
	if strings.Join(runner.args, " ") != strings.Join(want, " ") {
		t.Fatalf("args=%q, want %q", runner.args, want)
	}
}

func TestResolvePreservesCommandOutputOnFailure(t *testing.T) {
	runner := &testRunner{out: []byte("unknown role"), err: errors.New("exit status 1")}
	_, err := Resolve[testResult](context.Background(), runner, "resource-test", "unused", "--role", "missing", func(v testResult) string { return v.Model })
	if err == nil || !strings.Contains(err.Error(), "resource-test policy resolve --role missing --json") || !strings.Contains(err.Error(), "unknown role") {
		t.Fatalf("error=%v", err)
	}
}

func TestResolveRejectsInvalidPolicyOutput(t *testing.T) {
	for name, out := range map[string][]byte{
		"malformed JSON": []byte("not json"),
		"missing model":  []byte(`{"role":"chat.default"}`),
	} {
		t.Run(name, func(t *testing.T) {
			runner := &testRunner{out: out}
			_, err := Resolve[testResult](context.Background(), runner, "resource-test", "unused", "--role", "chat.default", func(v testResult) string { return v.Model })
			if err == nil {
				t.Fatal("expected output validation error")
			}
		})
	}
}
