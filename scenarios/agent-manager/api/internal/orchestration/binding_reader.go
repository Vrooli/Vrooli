package orchestration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Reuse only idle CLI processes, never proofs. Slow checks do not queue
// unrelated runs. Each child has immutable selectors and a short idle life.
type bindingReader struct {
	mu   sync.Mutex
	idle map[SessionBindingRequest]*bindingWorker
}
type bindingWorker struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Reader
	timer  *time.Timer
	uses   int
}

func (r *bindingReader) take(key SessionBindingRequest) *bindingWorker {
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.idle[key]
	if w != nil {
		delete(r.idle, key)
		w.timer.Stop()
	}
	return w
}

func (r *bindingReader) park(key SessionBindingRequest, w *bindingWorker) {
	r.mu.Lock()
	if r.idle == nil {
		r.idle = make(map[SessionBindingRequest]*bindingWorker)
	}
	if len(r.idle) >= 8 || r.idle[key] != nil || w.uses >= 256 {
		r.mu.Unlock()
		w.close()
		return
	}
	r.idle[key] = w
	generation := w.uses
	w.timer = time.AfterFunc(5*time.Second, func() {
		r.mu.Lock()
		expire := r.idle[key] == w && w.uses == generation
		if expire {
			delete(r.idle, key)
		}
		r.mu.Unlock()
		if expire {
			w.close()
		}
	})
	r.mu.Unlock()
}

func startBindingWorker(key SessionBindingRequest) (*bindingWorker, error) {
	cmd := exec.Command("vrooli", append(bindingArgs(key), "--stream")...)
	cmd.Env = withoutAgentIdentity(os.Environ())
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &bindingWorker{cmd: cmd, input: in, output: bufio.NewReaderSize(out, sessionBindingProofMaxBytes)}, nil
}
func (w *bindingWorker) close() {
	w.input.Close()
	w.cmd.Process.Kill()
	w.cmd.Wait()
}

func (w *bindingWorker) check(ctx context.Context) (SessionBindingProof, error) {
	stop := context.AfterFunc(ctx, func() { w.cmd.Process.Kill() })
	defer stop()
	challenge := uuid.New()
	if _, err := w.input.Write(challenge[:]); err != nil {
		return SessionBindingProof{}, err
	}
	line, err := w.output.ReadSlice('\n')
	if err != nil {
		return SessionBindingProof{}, err
	}
	var reply struct {
		Challenge [16]byte
		Proof     SessionBindingProof
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if dec.Decode(&reply) != nil || dec.Decode(new(any)) != io.EOF || reply.Challenge != challenge {
		return SessionBindingProof{}, errBindingProofMismatch
	}
	return reply.Proof, nil
}

func (r *bindingReader) ReadSessionBinding(parent context.Context, key SessionBindingRequest) (SessionBindingProof, error) {
	if key.RunID == uuid.Nil || key.ProcessID <= 1 {
		return readCLISessionBindingProof(parent, key)
	}
	ctx, cancel := context.WithTimeout(parent, sessionBindingProofTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return SessionBindingProof{}, err
	}
	w := r.take(key)
	if w == nil {
		var err error
		w, err = startBindingWorker(key)
		if err != nil {
			return SessionBindingProof{}, err
		}
	}
	proof, err := w.check(ctx)
	if err != nil || ctx.Err() != nil {
		w.close()
		if ctx.Err() == context.DeadlineExceeded {
			return SessionBindingProof{}, errBindingProofTimeout
		}
		if ctx.Err() != nil {
			return SessionBindingProof{}, ctx.Err()
		}
		if err == io.EOF {
			// Older installed CLIs and failed owner probes use the one-shot
			// command's classified diagnostics. This retries only a read.
			return readCLISessionBindingProof(ctx, key)
		}
		return SessionBindingProof{}, errBindingProofUnavailable
	}
	w.uses++
	r.park(key, w)
	return proof, nil
}
