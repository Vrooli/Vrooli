package parentlifetime

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Env is an opt-in child contract for supervisors that cannot
// depend on console signals. Closing the private write end, or losing the
// supervisor, asks one child to run its normal shutdown and cleanup path.
// The pipe carries no data, executable commands or credentials.
const Env = "VROOLI_PARENT_LIFETIME"
const Pipe = "stdin-eof-v1"

// Attach reserves stdin only when requested explicitly in
// cmd.Env. Call before Start. A non-nil writer belongs to the supervisor.
func Attach(cmd *exec.Cmd) (io.WriteCloser, error) {
	requested := false
	for _, item := range cmd.Env {
		name, value, ok := strings.Cut(item, "=")
		if name != Env {
			continue
		}
		if requested || !ok || value != Pipe {
			return nil, errors.New("invalid parent lifetime request")
		}
		requested = true
	}
	if !requested {
		return nil, nil
	}
	return cmd.StdinPipe()
}

// Watch accepts only a pipe, never a terminal or input file.
// An unexpected byte or a broken pipe also ends the supervised lifetime.
func Watch(request string, stdin *os.File) (<-chan struct{}, error) {
	if request == "" {
		return nil, nil
	}
	if request != Pipe || stdin == nil {
		return nil, errors.New("invalid parent lifetime request")
	}
	info, err := stdin.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return nil, errors.New("missing supervisor lifetime pipe")
	}
	closed := make(chan struct{})
	go func() {
		var b [1]byte
		_, _ = stdin.Read(b[:])
		close(closed)
	}()
	return closed, nil
}
