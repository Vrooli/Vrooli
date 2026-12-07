package androidinput

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// ErrUncertainDelivery means an input may have reached Android. The caller
// must not replay it automatically; the associated transport is closed.
var ErrUncertainDelivery = errors.New("Android input delivery is uncertain")
var ErrClosed = errors.New("Android input bridge is closed")

// Client serializes commands on a single owner-supplied private stream. The
// owner must check lease and display authority before each Execute call.
type Client struct {
	wire      io.ReadWriteCloser
	reader    *bufio.Reader
	gate      chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool
	sequence  uint64 // protected by gate
}

func NewClient(ctx context.Context, wire io.ReadWriteCloser) (*Client, error) {
	if ctx == nil || wire == nil {
		return nil, ErrClosed
	}
	c := &Client{wire: wire, reader: bufio.NewReaderSize(wire, 128), gate: make(chan struct{}, 1)}
	c.gate <- struct{}{}
	result := make(chan error, 1)
	go func() {
		line, err := c.reader.ReadSlice('\n')
		if err == nil && string(line) != "READY 1\n" {
			err = errors.New("invalid Android input bridge handshake")
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err != nil {
			_ = c.Close()
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			_ = c.Close()
			return nil, err
		}
		return c, nil
	case <-ctx.Done():
		_ = c.Close()
		return nil, ctx.Err()
	}
}

func (c *Client) Close() error {
	var err error
	c.closeOnce.Do(func() { c.closed.Store(true); err = c.wire.Close() })
	return err
}

func (c *Client) Execute(ctx context.Context, command Command) error {
	if ctx == nil || c.closed.Load() {
		return ErrClosed
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.gate:
	}
	defer func() { c.gate <- struct{}{} }()
	if c.closed.Load() {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sequence := c.sequence + 1
	data, err := Encode(sequence, command)
	if err != nil {
		return err
	}
	c.sequence = sequence
	result := make(chan error, 1)
	go func() {
		n, err := c.wire.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		if err == nil {
			var line []byte
			line, err = c.reader.ReadSlice('\n')
			if err == nil && string(line) != fmt.Sprintf("OK %d\n", sequence) {
				err = errors.New("invalid or refused Android input acknowledgement")
			}
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil && ctx.Err() == nil {
			return nil
		}
		_ = c.Close()
		return ErrUncertainDelivery
	case <-ctx.Done():
		_ = c.Close()
		return ErrUncertainDelivery
	}
}
