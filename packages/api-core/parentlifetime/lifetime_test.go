package parentlifetime

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestParentLifetimeAcceptsOnlyAnExplicitPipe(t *testing.T) {
	if stop, err := Attach(&exec.Cmd{}); err != nil || stop != nil {
		t.Fatal(err)
	}
	requested := Env + "=" + Pipe
	for _, bad := range []*exec.Cmd{
		{Env: []string{Env + "=unknown"}},
		{Env: []string{requested, requested}},
		{Env: []string{requested}, Stdin: strings.NewReader("input")},
	} {
		if _, err := Attach(bad); err == nil {
			t.Fatal("accepted conflicting input")
		}
	}
	file, err := os.CreateTemp(t.TempDir(), "plain")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := Watch(Pipe, file); err == nil {
		t.Fatal("file used as control pipe")
	}
	if done, err := Watch("", nil); err != nil || done != nil {
		t.Fatal(err)
	}
}

func TestParentLifetimeStopsOnlyTheSelectedChild(t *testing.T) {
	open := func() (*os.File, <-chan struct{}) {
		in, out, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { in.Close(); out.Close() })
		done, err := Watch(Pipe, in)
		if err != nil {
			t.Fatal(err)
		}
		return out, done
	}
	first, a := open()
	second, b := open()
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a:
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor close did not end child")
	}
	select {
	case <-b:
		t.Fatal("other app stopped")
	default:
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b:
	case <-time.After(3 * time.Second):
		t.Fatal("other child did not stop")
	}
}
