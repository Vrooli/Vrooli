package screenrecording

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// CreatePrivateDisplay starts an authenticated local display for a validation
// session. The display owns its authority file until Stop, including restarts
// of an application on that display.
func (m *XvfbDisplayManager) CreatePrivateDisplay(width, height int) (_ *ManagedDisplay, err error) {
	root, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, fmt.Errorf("resolve private X11 directory: %w", err)
	}
	dir, err := os.MkdirTemp(root, "s2d-private-x11-")
	if err != nil {
		return nil, fmt.Errorf("create private X11 directory: %w", err)
	}
	display := &ManagedDisplay{Width: width, Height: height, privateDir: dir, authorityFile: filepath.Join(dir, "Xauthority")}
	defer func() {
		if err != nil {
			display.Stop()
		}
	}()
	if err := writeX11Authority(display.authorityFile); err != nil {
		return nil, fmt.Errorf("write private X11 authority: %w", err)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create Xvfb display allocation pipe: %w", err)
	}
	defer reader.Close()
	defer writer.Close()
	if err := reader.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, fmt.Errorf("set Xvfb display allocation deadline: %w", err)
	}
	// Let Xvfb reserve a display number atomically. Probing with an X11 client
	// cannot distinguish an occupied authenticated display from a free one.
	cmd := m.xvfbCommand(width, height, "-displayfd", "3", "-auth", display.authorityFile, "-nolisten", "tcp")
	cmd.ExtraFiles = []*os.File{writer}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start authenticated Xvfb: %w", err)
	}
	display.xvfbCmd = cmd
	_ = writer.Close()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("read allocated Xvfb display number: %w", err)
	}
	number, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || number < 0 {
		return nil, fmt.Errorf("Xvfb returned an invalid display number")
	}
	display.DisplayID = ":" + strconv.Itoa(number)
	if err := display.awaitReady(); err != nil {
		return nil, err
	}
	return display, nil
}

func writeX11Authority(path string) error {
	var cookie [16]byte
	if _, err := rand.Read(cookie[:]); err != nil {
		return err
	}
	// Xauthority records use big-endian 16-bit lengths. FamilyWild with empty
	// address and display fields lets Xvfb load this one session cookie before
	// the display number is known and lets isolated clients use the mounted file.
	record := binary.BigEndian.AppendUint16(nil, 65535) // FamilyWild
	for _, field := range [][]byte{nil, nil, []byte("MIT-MAGIC-COOKIE-1"), cookie[:]} {
		record = binary.BigEndian.AppendUint16(record, uint16(len(field)))
		record = append(record, field...)
	}
	return os.WriteFile(path, record, 0o600)
}

func stopPrivateXvfb(cmd *exec.Cmd) {
	// Give the server a chance to remove its own lock and socket before reaping.
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
	}
}
