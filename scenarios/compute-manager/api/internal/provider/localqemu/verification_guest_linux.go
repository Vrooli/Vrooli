//go:build amd64 && compute_qualification

package localqemu

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/provider"
	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	"golang.org/x/crypto/ssh"
)

// The qualification has no API registration, network interface, host
// forward, shared directory, cloud credentials or persistent machine.
// The admitted process sends its exact workdir to its supervisor over
// private pipes. The supervisor owns the guest process through an actual
// owner restart. It can always reap its own child.
type guestBoot struct {
	Dir, ID  string
	Deadline time.Time
	Receipt  CapacityReceipt
	Checkout bool
}

// Reserve the entire scratch volume even when the guest does not fill it.
// Its encryption key stays in guest memory and is discarded on detach.
const guestStateBytes = 128 << 20

func approvedImage() (string, error) {
	raw, err := os.ReadFile("../../scenario-to-cloud/certification/lanes/qemu-images.json")
	if err != nil {
		return "", err
	}
	var m struct {
		Images []struct{ Path, SHA256, OS, Arch string }
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return "", err
	}
	found := ""
	for _, item := range m.Images {
		if item.OS != "ubuntu-24.04" || item.Arch != "amd64" {
			continue
		}
		file, err := os.Open(item.Path)
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, file)
		file.Close()
		if err != nil {
			return "", err
		}
		if hex.EncodeToString(h.Sum(nil)) != item.SHA256 || found != "" {
			return "", errors.New("unverified or ambiguous Ubuntu image")
		}
		found = item.Path
		fmt.Fprintf(os.Stderr, "Approved Ubuntu 24.04 amd64 image %s\n", item.SHA256)
	}
	if found == "" {
		return "", errors.New("missing recorded image")
	}
	return found, nil
}

func guestLines(dir string) string {
	data, _ := os.ReadFile(filepath.Join(dir, "boot.log"))
	var result []string
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "VMTEST "); i >= 0 {
			result = append(result, strings.TrimSpace(line[i:]))
		}
	}
	return strings.Join(result, "\n")
}

func awaitBoot(ctx context.Context, vm Instance) error {
	limit := time.NewTimer(90 * time.Second)
	defer limit.Stop()
	for {
		lines := guestLines(vm.Workdir)
		if strings.Contains(lines, "VMTEST boot-ready") {
			return nil
		}
		if strings.Contains(lines, "VMTEST FAILED") {
			return errors.New(lines)
		}
		if live, err := verifyQEMUProcess(vm.PID, vm.ID); err != nil || !live {
			return fmt.Errorf("guest exited before first boot: %s", lines)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-limit.C:
			return fmt.Errorf("first-boot timeout %s", lines)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func removeGuestHome(home string) error {
	root := filepath.Join(home, "local-qemu")
	for _, name := range []string{filepath.Join(root, ".compute-manager.lock"), root, home} {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// AdmitVerificationGuest runs in the short-lived, original manager.
// It uses the normal host ledger and registers the guest before any disk
// allocation. The parent can reattach only after this process exits.
func AdmitVerificationGuest(ctx context.Context, in io.Reader, out io.Writer) (result error) {
	media := os.Getenv("VROOLI_VERIFICATION_GUEST_PAYLOAD")
	if os.Geteuid() == 0 || !filepath.IsAbs(media) {
		return errors.New("use the unprivileged verification-guest target")
	}
	source, err := os.Stat(filepath.Join(media, "guest.tar"))
	if err != nil || !source.Mode().IsRegular() || source.Size() > 768<<20 {
		return errors.New("invalid private guest media")
	}
	image, err := approvedImage()
	if err != nil {
		return err
	}
	probe, err := os.ReadFile("internal/provider/localqemu/testdata/verification/probe.sh")
	if err != nil {
		return err
	}
	shared, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return err
	}
	defer shared.Close()
	home, err := os.MkdirTemp("", "verification-host-*")
	if err != nil {
		return err
	}
	if strings.ContainsAny(home, ",\n") {
		_ = os.Remove(home)
		return errors.New("unsuitable guest workdir")
	}
	a := &Adapter{DataDir: home, Admission: NewBrokerAdmission(shared), RequireCapacity: true}
	defer func() {
		result = errors.Join(result, a.CloseCapacity())
		if result != nil {
			result = errors.Join(result, removeGuestHome(home))
		}
	}()
	if err = a.RecoverCapacity(ctx); err != nil {
		return err
	}
	base := LocalQEMUProvider{}
	size, err := base.ImageVirtualSize(image)
	if err != nil {
		return err
	}
	mediaFiles := []string{filepath.Join(media, "guest.tar")}
	mediaBytes := source.Size()
	checkoutPath := filepath.Join(media, "checkout.tar")
	if contents, e := os.Lstat(checkoutPath); e == nil {
		if !contents.Mode().IsRegular() || contents.Size() <= 0 || contents.Size() > 384<<20 {
			return errors.New("invalid checkout media")
		}
		mediaBytes += contents.Size()
		mediaFiles = append(mediaFiles, checkoutPath)
	} else if !os.IsNotExist(e) {
		return e
	}
	a.QEMU.MeasureImage = func(string) (int64, error) { return size + mediaBytes + guestStateBytes, nil }
	// The private test peer provides the exact synthetic provider payload
	// and raw S2C review. Reject any script that the bootstrap owner would
	// not itself render from that public key and lease deadline.
	transfer := os.Getenv("VROOLI_GUEST_REVIEW_DIR")
	if !filepath.IsAbs(transfer) {
		return errors.New("missing qualification transfer directory")
	}
	reviewPath := filepath.Join(transfer, "capacity.json")
	raw, err := os.ReadFile(reviewPath)
	var review workloads.CapacityReview
	now := time.Now()
	if err != nil || len(raw) > 32<<10 || json.Unmarshal(raw, &review) != nil || !review.CanStart(now) || review.LiveUntil(review, now).IsZero() {
		return errors.New("missing private capacity review")
	}
	targetPath := filepath.Join(transfer, "target.test")
	target, err := os.ReadFile(targetPath)
	if err != nil || len(target) > 256 || !strings.HasPrefix(string(target), "machine:") || fmt.Sprintf("%x", sha256.Sum256(target)) != review.TargetSHA256 {
		return errors.New("guest target differs from the reviewed enrollment")
	}
	deadline := review.LeaseEndsAt.UTC()
	left := time.Until(deadline)
	if left < 4*time.Minute || left > 5*time.Minute {
		return errors.New("invalid guest qualification deadline")
	}
	boot, err := os.ReadFile(filepath.Join(transfer, "bootstrap"))
	if err != nil || len(boot) > 16<<10 {
		return errors.New("missing guest bootstrap")
	}
	_, tail, found := strings.Cut(string(boot), "\nkey='")
	key, _, closed := strings.Cut(tail, "'\n")
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if !found || !closed || err != nil {
		return errors.New("invalid synthetic onboarding key")
	}
	first, err := enroll.RenderFirstBoot(key, ssh.FingerprintSHA256(pub), deadline)
	if err != nil || first != string(boot) {
		return errors.New("bootstrap and original lease do not match")
	}
	fmt.Fprintf(os.Stderr, "Verified synthetic provider bootstrap against reviewed lease. Admission closes at %s, shutdown at %s.\n", review.AdmitBefore.UTC().Format(time.RFC3339), deadline.Format(time.RFC3339))
	a.QEMU.BuildCloudInit = func(tool, iso, user, meta string) error {
		state, err := os.OpenFile(filepath.Join(filepath.Dir(iso), "private.raw"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if err = errors.Join(state.Truncate(guestStateBytes), state.Close()); err != nil {
			return fmt.Errorf("create guest state volume: %w", err)
		}
		disk := filepath.Join(filepath.Dir(iso), "payload.iso")
		args := []string{"-quiet", "-R", "-o", disk, "-V", "VERIFY", reviewPath, targetPath}
		if err := exec.CommandContext(ctx, "genisoimage", append(args, mediaFiles...)...).Run(); err != nil {
			return fmt.Errorf("make guest media: %w", err)
		}
		if err = os.WriteFile(user, append([]byte(first), probe...), 0600); err != nil {
			return err
		}
		// Ubuntu waits for an online link before cloud-final. A kernel
		// dummy device satisfies that dependency inside the guest only.
		network := filepath.Join(filepath.Dir(iso), "network-config")
		if err := os.WriteFile(network, []byte("version: 2\ndummy-devices:\n  isolated0:\n    addresses: [192.0.2.1/32]\n    link-local: []\n"), 0600); err != nil {
			return err
		}
		return exec.CommandContext(ctx, tool, "--network-config="+network, iso, user, meta).Run()
	}
	a.QEMU.Binary = "/usr/bin/qemu-system-x86_64"
	a.QEMU.StartProcess = func(_ string, _ []string, dir string) (int, error) {
		current, err := readLocalInstance(filepath.Join(dir, metadataName))
		if err != nil {
			return 0, err
		}
		if current.State != StateStarting || current.Capacity == nil {
			return 0, errors.New("missing persisted host admission")
		}
		if err = json.NewEncoder(out).Encode(guestBoot{dir, current.ID, deadline, *current.Capacity, len(mediaFiles) > 1}); err != nil {
			return 0, err
		}
		var pid int
		if err = json.NewDecoder(in).Decode(&pid); err != nil {
			return 0, err
		}
		if live, err := verifyQEMUProcess(pid, current.ID); err != nil || !live {
			return 0, errors.Join(errors.New("launched guest identity mismatch"), err)
		}
		return pid, nil
	}
	vm, err := a.createWithReadiness(ctx, provider.Spec{Region: "local", Size: string(ProfileHeadlessLinux), Profile: string(ProfileHeadlessLinux), Image: image, Memory: "2048", CPUs: 2, SSHUser: "verification", SSHAuthorizedKey: key, Tags: map[string]string{"vrooli-request": rand.Text()}}, awaitBoot)
	if err != nil {
		return err
	}
	a.leaseMu.Lock()
	active := a.leases[vm.ID]
	a.leaseMu.Unlock()
	if active == nil {
		return errors.New("initial manager lost its admission")
	}
	if err = active.capacity.Heartbeat(ctx); err != nil {
		return errors.Join(err, a.Destroy(context.Background(), vm.ID))
	}
	return nil
}

// QualifyVerificationGuest holds no access to any existing guest. Recovery
// scans only the new manager's private directory. KVM is required and the
// fallback to CPU emulation is deliberately absent for the time bounds.
func QualifyVerificationGuest(ctx context.Context) (result error) {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	owner := exec.CommandContext(ctx, exe, "--admission")
	owner.Stderr = os.Stderr
	input, err := owner.StdinPipe()
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := owner.StdoutPipe()
	if err != nil {
		return err
	}
	if err = owner.Start(); err != nil {
		return err
	}
	defer func() {
		if owner.ProcessState == nil {
			_ = input.Close()
			result = errors.Join(result, owner.Wait())
		}
	}()
	var boot guestBoot
	if err = json.NewDecoder(output).Decode(&boot); err != nil {
		return fmt.Errorf("admission unavailable: %w", err)
	}
	root := filepath.Dir(filepath.Dir(boot.Dir))
	rc := boot.Receipt
	if filepath.Base(boot.Dir) != boot.ID || filepath.Join(root, "local-qemu", boot.ID) != boot.Dir || rc.DiskPath != boot.Dir || rc.RAMBytes != 2<<30 || rc.CPUMilli != 2000 || rc.DiskFloorBytes <= 0 {
		return errors.New("missing bounded owner receipt")
	}
	fmt.Printf("Host admission RAM=%d MiB CPU=%dm disk=%d MiB floor=%d MiB\n", rc.RAMBytes>>20, rc.CPUMilli, rc.DiskPeakBytes>>20, rc.DiskFloorBytes>>20)
	reviewPort := filepath.Join(os.Getenv("VROOLI_GUEST_REVIEW_DIR"), "review.sock")
	if info, e := os.Lstat(reviewPort); e != nil || info.Mode()&os.ModeSocket == 0 || !filepath.IsAbs(reviewPort) || strings.ContainsAny(reviewPort, ",\n\r") {
		return errors.New("missing private review socket")
	}
	vm := exec.CommandContext(ctx, "/usr/bin/qemu-system-x86_64", "-name", "vrooli-local-qemu:"+boot.ID, "-pidfile", filepath.Join(boot.Dir, "qemu.pid"),
		"-m", "2048", "-smp", "2", "-machine", "q35,accel=kvm", "-cpu", "host", "-display", "none", "-monitor", "none", "-nic", "none",
		"-serial", "file:boot.log", "-smbios", "type=1,product=VrooliOfflineVerification", "-sandbox", "on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny",
		"-device", "virtio-serial-pci", "-chardev", "socket,id=review,path="+reviewPort, "-device", "virtserialport,chardev=review,name=org.vrooli.review",
		"-drive", "file="+instanceDiskName+",if=none,format=qcow2,id=boot", "-device", "virtio-blk-pci,drive=boot,bootindex=1",
		"-drive", "file=cloud-init.iso,if=none,format=raw,readonly=on,id=seed", "-device", "virtio-blk-pci,drive=seed",
		"-drive", "file=payload.iso,if=none,format=raw,readonly=on,id=payload", "-device", "virtio-blk-pci,drive=payload,serial=vrooli-fixtures",
		"-drive", "file=private.raw,if=none,format=raw,id=private", "-device", "virtio-blk-pci,drive=private,serial=vrooli-ephemeral")
	vm.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + boot.Dir}
	vm.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	vm.Dir = boot.Dir
	vm.Stderr = os.Stderr
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	start := time.Now()
	if err = vm.Start(); err != nil {
		return err
	}
	// Reap the child even when the admission owner asks it to stop.
	// A zombie cannot prove kernel process identity during cleanup.
	stopped := make(chan struct{})
	var waitErr error
	go func() { waitErr = vm.Wait(); close(stopped) }()
	defer func() {
		select {
		case <-stopped:
		default:
			_ = vm.Process.Kill()
			<-stopped
		}
	}()
	for {
		raw, readErr := os.ReadFile(filepath.Join(boot.Dir, "qemu.pid"))
		if readErr == nil && strings.TrimSpace(string(raw)) == strconv.Itoa(vm.Process.Pid) {
			live, err := verifyQEMUProcess(vm.Process.Pid, boot.ID)
			if err != nil || !live {
				return errors.Join(errors.New("supervisor could not verify child"), err)
			}
			break
		}
		if time.Since(start) > 10*time.Second {
			return errors.New("guest did not report its own PID")
		}
		select {
		case <-stopped:
			return errors.Join(errors.New("guest exited during startup"), waitErr)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if err = json.NewEncoder(input).Encode(vm.Process.Pid); err != nil {
		return err
	}
	if err = owner.Wait(); err != nil {
		return fmt.Errorf("first boot failed: %w", err)
	}
	shared, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return err
	}
	defer shared.Close()
	a := &Adapter{DataDir: root, Admission: NewBrokerAdmission(shared), RequireCapacity: true}
	defer func() { result = errors.Join(result, a.CloseCapacity()) }()
	if err = a.RecoverCapacity(ctx); err != nil {
		return err
	}
	defer func() {
		if err := a.Destroy(context.Background(), boot.ID); err != nil {
			result = errors.Join(result, err)
			return
		}
		if _, err := os.Stat(boot.Dir); !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, errors.New("guest workdir not removed"))
			return
		}
		disk, e := shared.GetDiskJob(context.Background(), rc.DiskOwnerID, rc.DiskLeaseID)
		if e != nil || !disk.CleanupVerified || (disk.Status != "completed" && disk.Status != "reconciled") {
			result = errors.Join(result, errors.New("disk lease remains open"))
			return
		}
		_, found, e := shared.ReattachResources(context.Background(), rc.ResourceOwnerID, rc.RAMBytes, rc.CPUMilli)
		if e != nil || found {
			result = errors.Join(result, errors.New("host resource lease remains open"))
			return
		}
		fmt.Printf("Process reaped, disk removed, disk receipt=%s, RAM/CPU released\n", disk.Status)
		result = errors.Join(result, removeGuestHome(root))
	}()
	a.leaseMu.Lock()
	recovered := a.leases[boot.ID]
	a.leaseMu.Unlock()
	if recovered == nil || recovered.instance.PID != vm.Process.Pid || recovered.capacity.Receipt != rc {
		return errors.New("guest lease identity changed")
	}
	if err = recovered.capacity.Heartbeat(ctx); err != nil {
		return err
	}
	fmt.Printf("First boot and manager restart in %s. Original process, disk and resource receipts reattached, heartbeat confirmed.\n", time.Since(start).Round(time.Millisecond))
	<-stopped
	err = waitErr
	exit := time.Now().UTC()
	report := guestLines(boot.Dir)
	fmt.Println(report)
	fmt.Printf("Guest exit relative to UTC timer %s\n", exit.Sub(boot.Deadline).Round(time.Millisecond))
	if err != nil {
		return err
	}
	required := []string{
		"READY LPBS pinned checkout", "READY withdrawing deployment health stopped the listener",
		"READY ordinary disk rejected", "READY disk pressure", "READY fresh operator review", "READY revoked enrollment stopped the listener",
		"VMTEST state attached", "VMTEST state detached", "VMTEST worker-finished",
		"VMTEST reboot-verified", "VMTEST all-tests-passed",
	}
	if boot.Checkout {
		required = append(required,
			"READY supervisor pipe closure stopped worker",
			"READY installed client and independent x402 delivery on packaged worker",
			"READY x402 lost reply", "VMTEST checkout retired",
		)
	}
	for _, marker := range required {
		if !strings.Contains(report, marker) {
			return fmt.Errorf("missing qualification outcome: %s", marker)
		}
	}
	if strings.Contains(report, "VMTEST FAILED") || exit.Before(boot.Deadline.Add(-time.Second)) || exit.After(boot.Deadline.Add(25*time.Second)) {
		return errors.New("guest did not complete verification and expiry")
	}
	return nil
}
