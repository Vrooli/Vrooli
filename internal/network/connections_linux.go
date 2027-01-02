//go:build linux

package network

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var procRootPath = "/proc"

const tcpEstablished = "01"

// socketOwners remembers which process holds a socket. A connection keeps its
// inode for life, so the walk over every process is only needed when one shows
// up that was not there before.
var socketOwners = struct {
	sync.Mutex
	pids map[string]int
}{pids: map[string]int{}}

func captureConnections(ctx context.Context) ([]Connection, error) {
	var connections []Connection
	var inodes []string
	for _, file := range []string{procNetTCPv4Path, procNetTCPv6Path} {
		data, err := os.ReadFile(file) // #nosec G304 -- fixed procfs paths.
		if errors.Is(err, fs.ErrNotExist) && file == procNetTCPv6Path {
			continue // IPv6 is off
		}
		if err != nil {
			return nil, fmt.Errorf("read connections: %w", err)
		}
		found, owners, err := parseEstablished(string(data))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		connections, inodes = append(connections, found...), append(inodes, owners...)
	}

	socketOwners.Lock()
	defer socketOwners.Unlock()
	known := make(map[string]int, len(inodes))
	unknown := false
	for _, inode := range inodes {
		if pid, ok := socketOwners.pids[inode]; ok {
			known[inode] = pid
		} else {
			unknown = true
		}
	}
	if unknown {
		wanted := make(map[string]bool, len(inodes))
		for _, inode := range inodes {
			wanted[inode] = true
		}
		found, err := findSocketOwners(ctx, wanted)
		if err != nil {
			return nil, err
		}
		for _, inode := range inodes {
			known[inode] = found[inode] // zero: held by somebody we may not look at
		}
	}
	socketOwners.pids = known
	for i := range connections {
		connections[i].PID = known[inodes[i]]
	}
	return connections, nil
}

func parseEstablished(table string) ([]Connection, []string, error) {
	var connections []Connection
	var inodes []string
	for _, line := range strings.Split(table, "\n")[1:] {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[3] != tcpEstablished {
			continue
		}
		local, err := parseProcAddress(fields[1])
		if err != nil {
			return nil, nil, err
		}
		remote, err := parseProcAddress(fields[2])
		if err != nil {
			return nil, nil, err
		}
		connections = append(connections, Connection{Local: local, Remote: remote})
		inodes = append(inodes, fields[9])
	}
	return connections, inodes, nil
}

// parseProcAddress reads "0100007F:1F90": the address in 32-bit words of the
// host's byte order, which is little-endian on every system Vrooli runs on, and
// the port in hexadecimal.
func parseProcAddress(value string) (netip.AddrPort, error) {
	host, portText, ok := strings.Cut(value, ":")
	raw, err := hex.DecodeString(host)
	if !ok || err != nil || (len(raw) != 4 && len(raw) != 16) {
		return netip.AddrPort{}, fmt.Errorf("malformed address %q", value)
	}
	port, err := strconv.ParseUint(portText, 16, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("malformed port in %q", value)
	}
	for word := 0; word < len(raw); word += 4 {
		raw[word], raw[word+1], raw[word+2], raw[word+3] = raw[word+3], raw[word+2], raw[word+1], raw[word]
	}
	address, _ := netip.AddrFromSlice(raw)
	return netip.AddrPortFrom(address, uint16(port)), nil
}

func findSocketOwners(ctx context.Context, wanted map[string]bool) (map[string]int, error) {
	processes, err := os.ReadDir(procRootPath)
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	owners := make(map[string]int, len(wanted))
	for _, process := range processes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(process.Name())
		if err != nil {
			continue
		}
		folder := filepath.Join(procRootPath, process.Name(), "fd")
		descriptors, err := os.ReadDir(folder)
		if err != nil {
			continue // it ended, or it belongs to another user
		}
		for _, descriptor := range descriptors {
			target, err := os.Readlink(filepath.Join(folder, descriptor.Name()))
			if err != nil {
				continue
			}
			inode, ok := strings.CutPrefix(target, "socket:[")
			if !ok {
				continue
			}
			if inode = strings.TrimSuffix(inode, "]"); wanted[inode] {
				owners[inode] = pid
			}
		}
	}
	return owners, nil
}
