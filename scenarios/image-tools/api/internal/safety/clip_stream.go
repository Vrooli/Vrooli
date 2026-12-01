package safety

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// clipReviewerSession is optional. Operator-supplied reviewers continue to use
// the one-shot contract; only a bundled reviewer opts into this protocol.
type clipReviewerSession interface {
	OpenClip(context.Context) (MinorReviewer, io.Closer, error)
}

type streamReviewer struct {
	owner    *CommandReviewer
	cmd      *exec.Cmd
	input    io.WriteCloser
	output   *bufio.Reader
	stderr   *boundedProgramOutput
	cancel   context.CancelFunc
	mu       sync.Mutex
	closed   bool
	sequence uint64
}

func (r *CommandReviewer) OpenClip(ctx context.Context) (MinorReviewer, io.Closer, error) {
	if !r.clipStream {
		return r, io.NopCloser(nilReader{}), nil
	}
	processCtx, cancel := context.WithCancel(ctx)
	args := append(append([]string(nil), r.args...), "--clip-stream")
	cmd := exec.CommandContext(processCtx, r.program, args...)
	if len(r.env) > 0 {
		cmd.Env = append(os.Environ(), r.env...)
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		_ = input.Close()
		return nil, nil, err
	}
	stderr := &boundedProgramOutput{limit: maxProgramDiagnostic}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		_ = input.Close()
		return nil, nil, err
	}
	s := &streamReviewer{owner: r, cmd: cmd, input: input, output: bufio.NewReaderSize(output, 64<<10), stderr: stderr, cancel: cancel}
	return s, s, nil
}

type nilReader struct{}

func (nilReader) Read([]byte) (int, error) { return 0, io.EOF }

func (s *streamReviewer) Review(ctx context.Context, images [][]byte) (MinorVerdict, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return MinorVerdict{}, errors.New("clip reviewer is closed")
	}
	return s.owner.reviewWith(ctx, images, s.exchange)
}

type streamResult struct {
	data []byte
	err  error
}

func (s *streamReviewer) exchange(ctx context.Context, raw []byte) ([]byte, string, error) {
	s.sequence++
	sequence := s.sequence
	request, err := json.Marshal(struct {
		ID      uint64          `json:"id"`
		Request json.RawMessage `json:"request"`
	}{sequence, raw})
	if err != nil {
		return nil, "", err
	}
	result := make(chan streamResult, 1)
	go func() {
		if _, err := s.input.Write(append(request, '\n')); err != nil {
			result <- streamResult{err: err}
			return
		}
		data, err := readBoundedLine(s.output, maxProgramResponse)
		if err == nil {
			var response struct {
				ID      uint64          `json:"id"`
				Verdict json.RawMessage `json:"verdict"`
			}
			if parseErr := json.Unmarshal(data, &response); parseErr != nil || response.ID != sequence || len(response.Verdict) == 0 {
				err = errors.New("clip reviewer response does not match its request")
			} else {
				data = response.Verdict
			}
		}
		result <- streamResult{data: data, err: err}
	}()
	timer := time.NewTimer(s.owner.timeout)
	defer timer.Stop()
	select {
	case item := <-result:
		if item.err == nil {
			return item.data, "", nil
		}
		s.cancel()
		_ = s.input.Close()
		waitErr := s.cmd.Wait()
		s.closed = true
		return nil, s.stderr.buffer.String(), errors.Join(item.err, waitErr)
	case <-ctx.Done():
		s.cancel()
		_ = s.input.Close()
		<-result
		_ = s.cmd.Wait()
		s.closed = true
		return nil, "", ctx.Err()
	case <-timer.C:
		s.cancel()
		_ = s.input.Close()
		<-result
		_ = s.cmd.Wait()
		s.closed = true
		return nil, "", &programTimeout{}
	}
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(out)+len(part) > limit {
			return nil, errors.New("clip reviewer response exceeds output limit")
		}
		out = append(out, part...)
		if err == nil {
			return out, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, fmt.Errorf("incomplete clip reviewer response: %w", err)
		}
	}
}

func (s *streamReviewer) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if err := s.input.Close(); err != nil {
		s.cancel()
		_ = s.cmd.Wait()
		return err
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.output.ReadByte()
		if !errors.Is(err, io.EOF) {
			if err == nil {
				err = errors.New("clip reviewer emitted excess output")
			}
			s.cancel()
			_ = s.cmd.Wait()
			done <- err
			return
		}
		done <- s.cmd.Wait()
	}()
	select {
	case err := <-done:
		s.cancel()
		if s.stderr.overflow {
			return errors.New("clip reviewer exceeded diagnostic output limit")
		}
		return err
	case <-time.After(5 * time.Second):
		s.cancel()
		<-done
		return errors.New("clip reviewer did not stop after its input closed")
	}
}
