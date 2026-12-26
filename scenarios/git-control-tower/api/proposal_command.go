package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// proposalCommand is the complete, bounded input to one Git subprocess. The
// proposal adapter supplies fixed verbs and validated paths/object IDs; tests
// replace the runner so none of these operations reach the host Git binary.
type proposalCommand struct {
	Path  string
	Args  []string
	Stdin []byte
	Env   []string
	// ReplaceEnv preserves candidate isolation when Env is a complete filtered
	// environment. Otherwise Env is overlaid on the inherited process env.
	ReplaceEnv bool
}

// proposalCommandRunner owns process creation for proposal capture and apply.
// Stream and Exchange keep the two protocols that cannot be represented by a
// single captured output behind the same test seam.
type proposalCommandRunner interface {
	Output(context.Context, proposalCommand) ([]byte, error)
	Combined(context.Context, proposalCommand) ([]byte, error)
	Stream(context.Context, proposalCommand, func(io.Reader) error) error
	Exchange(context.Context, proposalCommand, func(io.Reader, io.Writer) error) error
}

type execProposalCommandRunner struct{}

func (execProposalCommandRunner) command(ctx context.Context, spec proposalCommand) *exec.Cmd {
	cmd := exec.CommandContext(ctx, spec.Path, spec.Args...)
	if spec.Stdin != nil {
		cmd.Stdin = bytes.NewReader(spec.Stdin)
	}
	if spec.Env != nil {
		if spec.ReplaceEnv {
			cmd.Env = append([]string(nil), spec.Env...)
		} else {
			cmd.Env = append(os.Environ(), spec.Env...)
		}
	}
	return cmd
}

func (r execProposalCommandRunner) Output(ctx context.Context, spec proposalCommand) ([]byte, error) {
	cmd := r.command(ctx, spec)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%w (%s)", err, stderr.String())
	}
	return out, nil
}

func (r execProposalCommandRunner) Combined(ctx context.Context, spec proposalCommand) ([]byte, error) {
	return r.command(ctx, spec).CombinedOutput()
}

func (r execProposalCommandRunner) Stream(ctx context.Context, spec proposalCommand, consume func(io.Reader) error) error {
	cmd := r.command(ctx, spec)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := consume(stdout); err != nil {
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%w (%s)", err, stderr.String())
	}
	return nil
}

func (r execProposalCommandRunner) Exchange(ctx context.Context, spec proposalCommand, exchange func(io.Reader, io.Writer) error) error {
	cmd := r.command(ctx, spec)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	exchangeErr := exchange(stdout, stdin)
	_ = stdin.Close()
	if exchangeErr != nil {
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return exchangeErr
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%w (%s)", err, stderr.String())
	}
	return nil
}
