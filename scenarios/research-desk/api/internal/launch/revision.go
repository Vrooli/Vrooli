package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"unicode/utf8"

	"research-desk/internal/home"
)

// The idempotency key version marks attempts which require a durable revision.
// The file schema remains compatible with readers that predate the binding.
const boundLaunchKeySuffix = "#2"
const maxLaunchInputBytes = 4 << 20

var launchInputFiles = [...]string{home.PacketFile, home.CharterFile, home.StanceFile, home.KernelFile}

type launchInputs struct {
	dir       string
	directory os.FileInfo
	files     [len(launchInputFiles)]os.FileInfo
	revision  string
	messages  Messages
	packet    *home.PacketRecord
	contracts []AdmissionContractSnapshot
}

// AdmissionContractSnapshot is the opaque, exact result contract passed to
// Agent Manager for immutable parent declaration and later child binding.
// Research Desk owns its meaning; Agent Manager owns only byte identity.
type AdmissionContractSnapshot struct {
	ContractID   string
	JSONSnapshot []byte
	SHA256       string
}

func readLaunchInputs(dir string) (launchInputs, error) {
	inputs, err := captureLaunchInputs(dir)
	if err != nil {
		return launchInputs{}, fmt.Errorf("%w: cannot bind launch inputs for %s: %v", home.ErrRefused, filepath.Base(dir), err)
	}
	return inputs, nil
}

func captureLaunchInputs(dir string) (launchInputs, error) {
	var inputs launchInputs
	inputs.dir = dir
	directory, err := os.Lstat(dir)
	if err != nil {
		return inputs, err
	}
	if !directory.IsDir() {
		return inputs, fmt.Errorf("commission path is not a directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return inputs, err
	}
	defer root.Close()
	inputs.directory, err = root.Stat(".")
	if err != nil {
		return inputs, err
	}
	if !os.SameFile(inputs.directory, directory) {
		return inputs, fmt.Errorf("commission directory was replaced")
	}

	var data [len(launchInputFiles)][]byte
	hash := sha256.New()
	fmt.Fprintf(hash, "research-desk.launch-inputs/v1\x00%s\x00", filepath.Base(dir))
	for i, name := range launchInputFiles {
		info, bytes, err := readLaunchInput(root, name)
		if err != nil && !(name == home.PacketFile && os.IsNotExist(err)) {
			return inputs, fmt.Errorf("%s: %w", name, err)
		}
		inputs.files[i], data[i] = info, bytes
		fmt.Fprintf(hash, "%s\x00%t\x00%d\x00", name, info != nil, len(bytes))
		hash.Write(bytes)
	}
	if inputs.files[0] != nil {
		inputs.packet, _, err = home.ParsePacket(filepath.Join(dir, home.PacketFile), data[0])
		if err != nil {
			return inputs, err
		}
		if inputs.packet.CommissionID != filepath.Base(dir) {
			return inputs, fmt.Errorf("PACKET.json names a different commission")
		}
		inputs.contracts, err = packetAdmissionContracts(data[0])
		if err != nil {
			return inputs, err
		}
	}
	inputs.revision = hex.EncodeToString(hash.Sum(nil))
	inputs.messages = packetMessages(dir, data[2], data[3])
	if strings.TrimSpace(inputs.messages.Stance) == "" || inputs.messages.Kernel == "" ||
		strings.ContainsAny(inputs.messages.Kernel, "\r\n") || strings.TrimSpace(string(data[1])) == "" {
		return inputs, fmt.Errorf("launch requires a charter, a stance and a one-line kernel")
	}
	return inputs, inputs.checkFileIdentities(root)
}

const handoffContractID = "research-handoffs:v1"

// packetAdmissionContracts extracts contracts from the same checked packet
// bytes used to bind the launch revision. RawMessage preserves each contract's
// exact source bytes instead of re-encoding a parsed value.
func packetAdmissionContracts(packet []byte) ([]AdmissionContractSnapshot, error) {
	var source struct {
		CommissionID string `json:"commission_id"`
		Spec         struct {
			Handoffs []struct {
				Topic     string   `json:"topic"`
				Consumers []string `json:"consumers"`
			} `json:"handoffs"`
		} `json:"spec"`
		Plan struct {
			Rows    []packetContractRow `json:"rows"`
			Carried []packetContractRow `json:"carried"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(packet, &source); err != nil {
		return nil, fmt.Errorf("decode managed result contracts: %w", err)
	}
	rows := append(source.Plan.Rows, source.Plan.Carried...)
	contracts := make([]AdmissionContractSnapshot, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for i, row := range rows {
		if strings.TrimSpace(row.Topic) == "" || strings.TrimSpace(row.Workstream) == "" || len(row.Contract) == 0 || !json.Valid(row.Contract) {
			return nil, fmt.Errorf("managed result contract row %d is incomplete", i)
		}
		id := "research:" + row.Topic + ":" + row.Workstream
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("managed result contract %q is duplicated", id)
		}
		seen[id] = struct{}{}
		contracts = append(contracts, newAdmissionContract(id, row.Contract))
	}
	if len(source.Spec.Handoffs) == 0 {
		return contracts, nil
	}
	if !home.FolderID.MatchString(source.CommissionID) {
		return nil, fmt.Errorf("invalid handoff commission")
	}
	// Multiple producers may gate one consumer. The owner checks all edges
	// against the frozen packet, so the routing index needs each ID only once.
	var consumers []string
	indexed := map[string]bool{}
	for _, edge := range source.Spec.Handoffs {
		if len(edge.Consumers) == 0 {
			return nil, fmt.Errorf("handoff has no consumers")
		}
		for _, ws := range edge.Consumers {
			id := "research:" + edge.Topic + ":" + ws
			if _, ok := seen[id]; !ok {
				return nil, fmt.Errorf("unknown handoff consumer %q", id)
			}
			if !indexed[id] {
				consumers = append(consumers, id)
				indexed[id] = true
			}
		}
	}
	sum := sha256.Sum256(packet)
	snapshot, err := json.Marshal(struct {
		CommissionID string   `json:"commission_id"`
		PacketSHA256 string   `json:"packet_sha256"`
		Consumers    []string `json:"consumers"`
	}{source.CommissionID, hex.EncodeToString(sum[:]), consumers})
	if err != nil {
		return nil, err
	}
	return append(contracts, newAdmissionContract(handoffContractID, snapshot)), nil
}

func newAdmissionContract(id string, snapshot []byte) AdmissionContractSnapshot {
	sum := sha256.Sum256(snapshot)
	return AdmissionContractSnapshot{ContractID: id, JSONSnapshot: snapshot, SHA256: hex.EncodeToString(sum[:])}
}

type packetContractRow struct {
	Topic      string          `json:"topic"`
	Workstream string          `json:"ws"`
	Contract   json.RawMessage `json:"result_contract"`
}

func readLaunchInput(root *os.Root, name string) (os.FileInfo, []byte, error) {
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > maxLaunchInputBytes {
		return nil, nil, fmt.Errorf("expected a regular file no larger than %d bytes", maxLaunchInputBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxLaunchInputBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxLaunchInputBytes || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return nil, nil, fmt.Errorf("input is too large or is not UTF-8 text")
	}
	return before, data, nil
}

func (in launchInputs) checkFileIdentities(root *os.Root) error {
	current, err := os.Lstat(in.dir)
	if err != nil || !os.SameFile(in.directory, current) {
		return fmt.Errorf("commission directory was replaced")
	}
	for i, name := range launchInputFiles {
		current, err := root.Lstat(name)
		original := in.files[i]
		if original == nil && os.IsNotExist(err) {
			continue
		}
		if err != nil || original == nil || !os.SameFile(original, current) ||
			original.Size() != current.Size() || !original.ModTime().Equal(current.ModTime()) {
			return fmt.Errorf("%s changed during read", name)
		}
	}
	return nil
}

func (in launchInputs) verify() error {
	current, err := readLaunchInputs(in.dir)
	if err != nil {
		return err
	}
	if in.revision != current.revision || !os.SameFile(in.directory, current.directory) {
		return fmt.Errorf("%w: launch inputs changed after binding", home.ErrRefused)
	}
	for i, old := range in.files {
		if old != nil && !os.SameFile(old, current.files[i]) {
			return fmt.Errorf("%w: launch input %s was replaced after binding", home.ErrRefused, launchInputFiles[i])
		}
	}
	return nil
}

func (in launchInputs) matchesPacket(p *home.PacketRecord) bool {
	return reflect.DeepEqual(in.packet, p)
}

func (s *Service) revisionMessages(c *home.Commission, record *home.LaunchRecord) (Messages, func() error, error) {
	if record.InputRevision == "" && record.IdempotencyKey != c.ID+boundLaunchKeySuffix {
		msgs, err := messages(c)
		return msgs, nil, err
	}
	inputs, err := readLaunchInputs(c.Dir)
	if err != nil {
		return Messages{}, nil, err
	}
	if inputs.revision != record.InputRevision {
		return Messages{}, nil, fmt.Errorf("%w: current launch inputs do not match the retained revision", home.ErrRefused)
	}
	return inputs.messages, inputs.verify, nil
}
