package plain

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"syscall"
	"testing"

	"connectrpc.com/connect"
)

func TestAProgramsOwnWordsGoToTheLog(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	full := &fs.PathError{Op: "mkdir", Path: "/home/someone/files", Err: syscall.ENOSPC}
	for name, c := range map[string]struct {
		err    error
		says   string
		logged bool
	}{
		"the disk":                      {full, Fault, true},
		"the disk, further down":        {fmt.Errorf("save: %w", full), Fault, true},
		"a sentence":                    {New("it has not joined yet"), "it has not joined yet", false},
		"a sentence inside an error":    {fmt.Errorf("copy /x: %w", New("it has not joined yet")), "it has not joined yet", true},
		"a sentence with a cause":       {&Error{Says: "Bridge does not answer", Cause: full}, "Bridge does not answer", true},
		"a sentence beside the disk":    {errors.Join(New("it is copied again"), full), "it is copied again", true},
		"a sentence made of a sentence": {Errorf("%w: %d left", New("no room"), 2), "no room: 2 left", true},
	} {
		log.Reset()
		if says := Of(c.err, Fault); says != c.says {
			t.Errorf("%s: says %q", name, says)
		}
		if logged := log.Len() > 0; logged != c.logged {
			t.Errorf("%s: logged %v", name, logged)
		}
	}
	log.Reset()
	if err := Failed(full); connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), "mkdir") || !strings.Contains(log.String(), "mkdir /home/someone/files") {
		t.Errorf("%v, and the log says %s", err, &log)
	}
}
