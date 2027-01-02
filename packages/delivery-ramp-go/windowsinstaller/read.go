package windowsinstaller

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const maxBundleBytes int64 = 8 << 30

// Inspect streams the 64-bit payload in archive order. A visitor may inspect
// a prefix, and the full content is always consumed and hashed. No archive
// entry can select a path on the filesystem. The uninstaller is a separate
// NSIS member with an independent signature.
func Inspect(ctx context.Context, installer, product string, uninstall func(name, path string) error, visit func(name string, size int64, content io.Reader) error) (Payload, error) {
	if !ValidName(product) || strings.Contains(product, "/") || uninstall == nil {
		return nil, errors.New("invalid installer product identity")
	}
	tmp, err := os.MkdirTemp("", "candidate-check-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	uninstaller := filepath.Join(tmp, "uninstaller.exe")
	logical := "Uninstall " + product + ".exe"
	if err := checkMembers(ctx, installer, logical); err != nil {
		return nil, err
	}
	if err := readMember(ctx, installer, "$R0/"+logical, uninstaller, 128<<20); err != nil {
		return nil, err
	}
	if err := uninstall(logical, uninstaller); err != nil {
		return nil, err
	}
	payload := filepath.Join(tmp, "payload.7z")
	if err := readMember(ctx, installer, "$PLUGINSDIR/app-64.7z", payload, maxBundleBytes); err != nil {
		return nil, err
	}
	entries, err := readArchiveList(ctx, payload)
	if err != nil {
		return nil, err
	}
	var result Payload
	err = sevenZip(ctx, []string{"x", "-t7z", "-so", "-mmt=1", "--", payload}, func(r io.Reader) error {
		result, err = readPayload(ctx, entries, r, visit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Repeated member names would concatenate under 7z -so. Require one exact
// payload and one exact uninstaller before reading either byte stream.
func checkMembers(ctx context.Context, installer, uninstaller string) error {
	return sevenZip(ctx, []string{"l", "-tNsis", "-slt", "-ba", "-sccUTF-8", "--", installer}, func(r io.Reader) error {
		const limit = 1 << 20
		raw, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil || len(raw) > limit {
			return errors.New("invalid Windows installer member index")
		}
		required := map[string]int{"$PLUGINSDIR/app-64.7z": 0, "$R0/" + uninstaller: 0}
		for row := range strings.SplitSeq(string(raw), "\n") {
			value, ok := strings.CutPrefix(strings.TrimSuffix(row, "\r"), "Path = ")
			if !ok {
				continue
			}
			name := strings.ReplaceAll(value, "\\", "/")
			for exact := range required {
				if strings.EqualFold(name, exact) && name != exact {
					return errors.New("ambiguous Windows installer member name")
				}
			}
			if _, ok := required[name]; ok {
				required[name]++
			}
		}
		for _, count := range required {
			if count != 1 {
				return errors.New("missing or repeated Windows installer member")
			}
		}
		return nil
	})
}

func readPayload(ctx context.Context, entries []payloadEntry, r io.Reader, visit func(name string, size int64, content io.Reader) error) (Payload, error) {
	result := make(Payload, len(entries))
	var folders []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.directory {
			folders = append(folders, entry.name)
			continue
		}
		h := sha256.New()
		limited := &io.LimitedReader{R: r, N: entry.size}
		data := io.TeeReader(limited, h)
		if visit != nil {
			if err := visit(entry.name, entry.size, data); err != nil {
				return nil, err
			}
		}
		if _, err := io.Copy(io.Discard, data); err != nil || limited.N != 0 {
			return nil, errors.New("incomplete Windows payload")
		}
		result[entry.name] = PayloadFile{Bytes: entry.size, SHA256: fmt.Sprintf("%x", h.Sum(nil))}
	}
	if n, err := io.CopyN(io.Discard, r, 1); n != 0 || err != io.EOF {
		return nil, errors.New("extra Windows payload data")
	}
	if err := checkRemovalInventory(result, folders); err != nil {
		return nil, err
	}
	return result, nil
}

func sevenZip(ctx context.Context, args []string, consume func(io.Reader) error) error {
	bounded, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(bounded, "7z", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Windows installer inspection: %w", err)
	}
	if err := consume(out); err != nil {
		cancel()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("read back Windows installer: %w", err)
	}
	return nil
}

func readMember(ctx context.Context, source, member, dest string, limit int64) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = sevenZip(ctx, []string{"x", "-tNsis", "-mmt=1", "-so", "-spd", "--", source, member}, func(reader io.Reader) error {
		n, err := io.Copy(out, io.LimitReader(reader, limit+1))
		if err != nil || n <= 0 || n > limit {
			return fmt.Errorf("missing or oversized NSIS component %q", member)
		}
		return nil
	})
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

type payloadEntry struct {
	directory bool
	name      string
	size      int64
}

func readArchiveList(ctx context.Context, path string) ([]payloadEntry, error) {
	var entries []payloadEntry
	err := sevenZip(ctx, []string{"l", "-t7z", "-slt", "-ba", "-sccUTF-8", "--", path}, func(r io.Reader) error {
		const maxList = 16 << 20
		data, err := io.ReadAll(io.LimitReader(r, maxList+1))
		if err != nil || len(data) > maxList {
			return errors.New("unreadable or oversized Windows archive inventory")
		}
		entries, err = parseArchiveList(string(data))
		return err
	})
	return entries, err
}

func parseArchiveList(text string) ([]payloadEntry, error) {
	var entries []payloadEntry
	var total int64
	seen := make(map[string]bool)
	for _, block := range strings.Split(strings.Trim(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n\n") {
		fields := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			key, value, ok := strings.Cut(line, " = ")
			if _, duplicate := fields[key]; !ok || duplicate {
				return nil, errors.New("malformed Windows archive inventory")
			}
			fields[key] = value
		}
		name := strings.ReplaceAll(fields["Path"], "\\", "/")
		lower := strings.ToLower(name)
		attrs := fields["Attributes"]
		length, err := strconv.ParseInt(fields["Size"], 10, 64)
		if err != nil || length < 0 || length > maxBundleBytes-total || attrs == "" || !ValidName(name) ||
			strings.ContainsAny(name, ":\x00\r\n") || seen[lower] || fields["Encrypted"] != "-" || fields["Symbolic Link"] != "" || fields["Hard Link"] != "" || strings.Contains(attrs, " l") {
			return nil, errors.New("invalid, linked, duplicate or oversized Windows payload entry")
		}
		seen[lower] = true
		if strings.HasPrefix(attrs, "D") {
			if length != 0 {
				return nil, errors.New("invalid Windows archive directory")
			}
			entries = append(entries, payloadEntry{directory: true, name: name})
			continue
		}
		total += length
		entries = append(entries, payloadEntry{name: name, size: length})
	}
	if total == 0 || len(entries) == 0 {
		return nil, errors.New("empty Windows payload")
	}
	return entries, nil
}
