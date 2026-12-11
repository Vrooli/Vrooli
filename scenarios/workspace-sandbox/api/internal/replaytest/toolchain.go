package replaytest

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const PinnedEsbuildVersion = "0.28.2"

// Toolchain is a pair of trusted, read-only host files mounted by the
// Workspace Sandbox owner for TypeScript acceptance scripts. The source root
// is registered as an auxiliary root only so the contained Exec owner can
// validate the two exact policy-file mounts; the process sees no other files
// from that root.
type Toolchain struct {
	AuxiliaryRoot     string
	EsbuildAPI        string
	EsbuildAPIHash    string
	EsbuildBinary     string
	EsbuildBinaryHash string
	PythonBinary      string
	PythonBinaryHash  string
}

func (t Toolchain) Fingerprint() string {
	input := struct {
		HarnessSHA256     string `json:"harnessSha256"`
		EsbuildVersion    string `json:"esbuildVersion"`
		EsbuildAPIHash    string `json:"esbuildApiSha256"`
		EsbuildBinaryHash string `json:"esbuildBinarySha256"`
		PythonBinaryHash  string `json:"pythonBinarySha256,omitempty"`
	}{HarnessSHA256: RuntimeHarnessDigest(), EsbuildVersion: PinnedEsbuildVersion, EsbuildAPIHash: t.EsbuildAPIHash, EsbuildBinaryHash: t.EsbuildBinaryHash, PythonBinaryHash: t.PythonBinaryHash}
	body, _ := json.Marshal(input)
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}

// RuntimeHarness is the owner-maintained loader used by evaluator bundles that
// call loadTS/assert/test/finish. The evaluator does not select its compiler.
//
//go:embed runtime.cjs
var runtimeHarness []byte

func RuntimeHarness() []byte { return append([]byte(nil), runtimeHarness...) }

func RuntimeHarnessDigest() string {
	digest := sha256.Sum256(runtimeHarness)
	return hex.EncodeToString(digest[:])
}

func ResolveToolchain(projectRoot string, managedRoots ...string) (Toolchain, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return Toolchain{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Toolchain{}, fmt.Errorf("resolve configured toolchain root: %w", err)
	}
	packageRoot := filepath.Join(root, "node_modules", ".pnpm", "esbuild@"+PinnedEsbuildVersion, "node_modules", "esbuild")
	packageJSON, err := os.ReadFile(filepath.Join(packageRoot, "package.json"))
	if err != nil {
		return Toolchain{}, fmt.Errorf("read pinned esbuild package metadata: %w", err)
	}
	var metadata struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(packageJSON, &metadata); err != nil || metadata.Version != PinnedEsbuildVersion {
		return Toolchain{}, fmt.Errorf("configured esbuild toolchain is not pinned at %s", PinnedEsbuildVersion)
	}
	api, apiHash, err := trustedFile(root, filepath.Join(packageRoot, "lib", "main.js"))
	if err != nil {
		return Toolchain{}, fmt.Errorf("resolve pinned esbuild API: %w", err)
	}
	binary, binaryHash, err := trustedFile(root, filepath.Join(root, "node_modules", ".pnpm", "esbuild@"+PinnedEsbuildVersion, "node_modules", "@esbuild", "linux-x64", "bin", "esbuild"))
	if err != nil {
		return Toolchain{}, fmt.Errorf("resolve pinned esbuild executable: %w", err)
	}
	// Python evaluator support is optional for Node-only installs. When present,
	// pin the owner-selected host interpreter by its resolved path and digest;
	// the replay handler never accepts a caller-selected command.
	var python, pythonHash string
	if configured, lookErr := exec.LookPath("python3"); lookErr == nil {
		// An interpreter outside the owner's trusted system root is simply not
		// available to replay tests. It must not make Node-only replay unusable.
		if resolved, digest, resolveErr := trustedFile("/usr", configured); resolveErr == nil {
			python, pythonHash = resolved, digest
		}
	}
	auxiliaryRoot := root
	if len(managedRoots) > 0 && strings.TrimSpace(managedRoots[0]) != "" {
		auxiliaryRoot, err = publishManagedToolchain(managedRoots[0], api, apiHash, binary, binaryHash, python, pythonHash)
		if err != nil {
			return Toolchain{}, fmt.Errorf("publish owner-managed replay toolchain: %w", err)
		}
		api = filepath.Join(auxiliaryRoot, "esbuild-main-"+apiHash+".js")
		binary = filepath.Join(auxiliaryRoot, "esbuild-"+binaryHash)
		if pythonHash != "" {
			python = filepath.Join(auxiliaryRoot, "python3-"+pythonHash)
		}
	}
	return Toolchain{AuxiliaryRoot: auxiliaryRoot, EsbuildAPI: api, EsbuildAPIHash: apiHash, EsbuildBinary: binary, EsbuildBinaryHash: binaryHash, PythonBinary: python, PythonBinaryHash: pythonHash}, nil
}

func publishManagedToolchain(root, apiSource, apiHash, binarySource, binaryHash, pythonSource, pythonHash string) (string, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return "", err
	}
	for _, item := range []struct{ source, name, digest string }{
		{apiSource, "esbuild-main-" + apiHash + ".js", apiHash},
		{binarySource, "esbuild-" + binaryHash, binaryHash},
	} {
		destination := filepath.Join(root, item.name)
		if err := copyVerifiedFile(item.source, destination, item.digest); err != nil {
			return "", err
		}
		if item.name == "esbuild-"+binaryHash {
			if err := os.Chmod(destination, 0o555); err != nil {
				return "", err
			}
		}
	}
	if pythonHash != "" {
		destination := filepath.Join(root, "python3-"+pythonHash)
		if err := copyVerifiedFile(pythonSource, destination, pythonHash); err != nil {
			return "", err
		}
		if err := os.Chmod(destination, 0o555); err != nil {
			return "", err
		}
	}
	return root, nil
}

func copyVerifiedFile(source, destination, wantHash string) error {
	if info, err := os.Lstat(destination); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("managed toolchain destination is not a regular file")
		}
		if err := verifyFileHash(destination, wantHash); err != nil {
			return err
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".toolchain-stage-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	input, err := os.Open(source)
	if err != nil {
		_ = tmp.Close()
		return err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(tmp, hash), input)
	closeInputErr := input.Close()
	if copyErr != nil {
		_ = tmp.Close()
		return copyErr
	}
	if closeInputErr != nil {
		_ = tmp.Close()
		return closeInputErr
	}
	if hex.EncodeToString(hash.Sum(nil)) != wantHash {
		_ = tmp.Close()
		return fmt.Errorf("toolchain source changed while it was being copied")
	}
	if err := tmp.Chmod(0o444); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, destination); err != nil {
		if _, statErr := os.Lstat(destination); statErr == nil {
			return verifyFileHash(destination, wantHash)
		}
		return err
	}
	return verifyFileHash(destination, wantHash)
}

func verifyFileHash(path, wantHash string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("managed toolchain file is not a regular file")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Nlink != 1 {
		return fmt.Errorf("managed toolchain file has unexpected hard links")
	}
	_, digest, err := trustedFile(filepath.Dir(path), path)
	if err != nil {
		return err
	}
	if digest != wantHash {
		return fmt.Errorf("managed toolchain file digest mismatch")
	}
	return nil
}

func trustedFile(root, path string) (string, string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", err
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("trusted tool path escapes configured root")
	}
	info, err := os.Lstat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("trusted tool path is not a regular file")
	}
	f, err := os.Open(resolved)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", "", err
	}
	return resolved, hex.EncodeToString(h.Sum(nil)), nil
}
