package setupprivilege

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/privilegebroker"
	onboardingapplyprivileges "github.com/vrooli/vrooli/internal/safeguards/onboarding-apply-privileges"
	"github.com/vrooli/vrooli/internal/tuning"
)

func validateAptRepository(repository string, keyData []byte, sourceLine string) error {
	spec, ok := aptRepositories[repository]
	if !ok {
		return fmt.Errorf("APT repository %q is not allowed in setup privilege session", repository)
	}
	if len(keyData) == 0 || len(keyData) > 256<<10 {
		return errors.New("APT repository key data is empty or exceeds 256 KiB")
	}
	if strings.ContainsAny(sourceLine, "\r\n\x00") || len(sourceLine) > 2048 {
		return errors.New("APT repository source does not match its fixed repository identity")
	}
	fields := strings.Fields(sourceLine)
	switch repository {
	case "stripe":
		if sourceLine != "deb [signed-by="+spec.keyPath+"] https://packages.stripe.dev/stripe-cli-debian-local stable main" {
			return errors.New("APT repository source does not match its fixed repository identity")
		}
	case "hashicorp":
		if len(fields) != 6 || fields[0] != "deb" || fields[1] != "[signed-by="+spec.keyPath ||
			(fields[2] != "arch=amd64]" && fields[2] != "arch=arm64]") ||
			fields[3] != "https://apt.releases.hashicorp.com" || !aptCodename.MatchString(fields[4]) || fields[5] != "main" {
			return errors.New("APT repository source does not match its fixed repository identity")
		}
	}
	return nil
}

var aptRepositories = map[string]aptRepositorySpec{
	"hashicorp": {
		keyPath: "/usr/share/keyrings/hashicorp-archive-keyring.gpg", sourcePath: "/etc/apt/sources.list.d/hashicorp.list",
		primaryFingerprint: "D55C0D1AC78A8D8126CB631CFC9CA96ACA026560",
	},
	"stripe": {
		keyPath: "/usr/share/keyrings/stripe.gpg", sourcePath: "/etc/apt/sources.list.d/stripe.list",
		primaryFingerprint: "6681D7C3D103DAC65D79C25EDEEBD57F917C83E3",
	},
}

func RunSystemAptRepository(ctx context.Context, repository string, keyData []byte, sourceLine string) error {
	if err := validateAptRepository(repository, keyData, sourceLine); err != nil {
		return err
	}
	commandCtx, cancel := context.WithTimeout(ctx, tuning.SetupExtendedOperationTimeout())
	defer cancel()
	if err := verifyAptSigningKey(commandCtx, repository, keyData); err != nil {
		return err
	}
	spec := aptRepositories[repository]
	return applyAptRepository(commandCtx, spec, keyData, sourceLine, writeAptFile, updateAptIndexes)
}

func verifyAptSigningKey(ctx context.Context, repository string, keyData []byte) error {
	spec, ok := aptRepositories[repository]
	if !ok {
		return fmt.Errorf("APT repository %q is not allowed in setup privilege session", repository)
	}
	file, err := os.CreateTemp("", "vrooli-apt-key-check-*")
	if err != nil {
		return fmt.Errorf("prepare APT signing-key verification: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err := file.Write(keyData); err != nil {
		_ = file.Close()
		return fmt.Errorf("write APT signing-key verification input: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close APT signing-key verification input: %w", err)
	}
	stdout, stderr := &boundedBuffer{}, &boundedBuffer{}
	cmd := exec.CommandContext(ctx, "gpg", "--batch", "--no-options", "--show-keys", "--with-colons", "--fingerprint", path)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("inspect APT signing key: %w: %s", err, strings.TrimSpace(stdout.String()+"\n"+stderr.String()))
	}
	fingerprint, err := primaryFingerprint(stdout.String())
	if err != nil {
		return err
	}
	if fingerprint != spec.primaryFingerprint {
		return fmt.Errorf("APT repository %s signing-key fingerprint mismatch: got %s", repository, fingerprint)
	}
	return nil
}

func primaryFingerprint(output string) (string, error) {
	primaryKeySeen := false
	waitingForPrimaryFingerprint := false
	fingerprint := ""
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, ":")
		if len(fields) < 10 {
			continue
		}
		if fields[0] == "pub" {
			if primaryKeySeen {
				return "", errors.New("APT signing key contains more than one primary key")
			}
			primaryKeySeen = true
			waitingForPrimaryFingerprint = true
			continue
		}
		if waitingForPrimaryFingerprint && fields[0] == "fpr" {
			fingerprint = strings.ToUpper(fields[9])
			waitingForPrimaryFingerprint = false
		}
	}
	if !primaryKeySeen || fingerprint == "" {
		return "", errors.New("APT signing key has no primary fingerprint")
	}
	return fingerprint, nil
}

// Repository file updates are convergent rather than transactional. Setup
// stops before package installation on any error; a retry writes the same
// validated files and reruns apt-get update to complete the state.
func applyAptRepository(ctx context.Context, spec aptRepositorySpec, keyData []byte, sourceLine string, writeFile func(string, []byte) error, update func(context.Context) error) error {
	if err := writeFile(spec.keyPath, keyData); err != nil {
		return fmt.Errorf("write APT signing key: %w", err)
	}
	if err := writeFile(spec.sourcePath, []byte(sourceLine+"\n")); err != nil {
		return fmt.Errorf("write APT source: %w", err)
	}
	if err := update(ctx); err != nil {
		return fmt.Errorf("update APT package indexes: %w", err)
	}
	return nil
}

func updateAptIndexes(ctx context.Context) error {
	return runBoundedCommand(ctx, "apt-get", "update", "-qq")
}

func writeAptFile(path string, content []byte) error {
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&tuning.PermGroupAndOtherWriteMask != 0 {
		return fmt.Errorf("refusing unsafe APT directory %s", dir)
	}
	if !isRootOwnedDirectory(info) {
		return fmt.Errorf("APT directory %s is not owned by root", dir)
	}
	tmp, err := os.CreateTemp(dir, ".vrooli-apt-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(tuning.PermFile); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func RunSystemBrokerInstall(ctx context.Context, repoRoot string) (privilegebroker.SetupStatus, error) {
	executable, err := os.Executable()
	if err != nil {
		return privilegebroker.SetupStatus{}, fmt.Errorf("resolve setup executable: %w", err)
	}
	return privilegebroker.DefaultInstallerForRepo(executable, repoRoot).Install(ctx)
}

func RunSystemOnboardingApplyGrant(ctx context.Context, tools, safeguards []string) error {
	content, err := onboardingapplyprivileges.PolicyContentForCurrentProcess(tools, safeguards)
	if err != nil {
		return err
	}
	return installOnboardingGrant(ctx, content)
}

func installOnboardingGrant(ctx context.Context, content string) error {
	const grantPath = "/etc/sudoers.d/vrooli-onboarding-apply"
	if err := ensureSudoersDirectory(); err != nil {
		return fmt.Errorf("prepare sudoers directory: %w", err)
	}
	tmp, err := os.CreateTemp("", "vrooli-onboarding-apply-*.sudoers")
	if err != nil {
		return fmt.Errorf("prepare onboarding grant: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := io.WriteString(tmp, content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write onboarding grant: %w", err)
	}
	if err := tmp.Chmod(tuning.PermSudoers); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set onboarding grant mode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close onboarding grant: %w", err)
	}
	if err := runBoundedCommand(ctx, "visudo", "-c", "-f", tmpPath); err != nil {
		return fmt.Errorf("validate onboarding grant: %w", err)
	}
	if err := runBoundedCommand(ctx, "install", "-m", "440", tmpPath, grantPath); err != nil {
		return fmt.Errorf("install onboarding grant: %w", err)
	}
	return nil
}

func runBoundedCommand(ctx context.Context, program string, args ...string) error {
	stdout, stderr := &boundedBuffer{}, &boundedBuffer{}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w: %s", program, err, strings.TrimSpace(stdout.String()+"\n"+stderr.String()))
	}
	return nil
}

func RunSystemPackageInstall(ctx context.Context, manager, packageName string, stdout, stderr io.Writer) error {
	program, args, err := packageCommand(manager, packageName)
	if err != nil {
		return err
	}
	commandCtx, cancel := context.WithTimeout(ctx, tuning.SetupExtendedOperationTimeout())
	defer cancel()
	cmd := exec.CommandContext(commandCtx, program, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func packageCommand(manager, packageName string) (string, []string, error) {
	manager = strings.ToLower(strings.TrimSpace(manager))
	packageName = strings.TrimSpace(packageName)
	if !packageToken.MatchString(packageName) {
		return "", nil, errors.New("invalid package identifier for setup privilege session")
	}
	switch manager {
	case "apt", "apt-get":
		return "apt-get", []string{"install", "-y", packageName}, nil
	case "dnf":
		return "dnf", []string{"install", "-y", packageName}, nil
	case "yum":
		return "yum", []string{"install", "-y", packageName}, nil
	case "pacman":
		return "pacman", []string{"-S", "--noconfirm", packageName}, nil
	case "apk":
		return "apk", []string{"add", packageName}, nil
	default:
		return "", nil, fmt.Errorf("package manager %q is not allowed in the setup privilege session", manager)
	}
}

type boundedBuffer struct {
	data      []byte
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := maxOutputBytes - len(b.data)
	if remaining > 0 {
		if len(p) > remaining {
			b.data = append(b.data, p[:remaining]...)
		} else {
			b.data = append(b.data, p...)
		}
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string { return string(b.data) }
