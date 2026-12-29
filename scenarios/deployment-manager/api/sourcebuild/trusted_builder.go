package sourcebuild

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// BuilderToolchainRootEnvVar selects an explicitly provisioned builder root.
// The root uses the same layout as the managed Vrooli runtime home:
//
//	<root>/bin/vrooli
//	<root>/opt/go/go/{VERSION,bin/go,...}
//	<root>/opt/node/node-v<version>-<platform>/bin/node   (optional)
//
// It is only a source of trusted files; it is never mounted as a whole root.
const BuilderToolchainRootEnvVar = "DEPLOYMENT_MANAGER_SOURCE_BUILDER_ROOT"

const builderSandboxRoot = "/opt/deployment-manager-builder"

// BuilderPolicyFile is a content-identified read-only file mounted by
// Workspace Sandbox policyFiles. Its only supported target here is the trusted
// builder executable.
type BuilderPolicyFile struct {
	Source string
	Target string
}

// BuilderToolchainRoot is one allowlisted read-only directory role mounted at
// a fixed Workspace Sandbox destination below builderSandboxRoot.
type BuilderToolchainRoot struct {
	Name   string
	Source string
}

// TrustedBuilder is the narrowly provisioned toolchain used by
// WorkspaceSandboxIsolation. Its identity binds the exact builder executable,
// Go release and complete Go tree content (and optional Node tree) to the
// execution review; it never consults ambient PATH or installs anything.
type TrustedBuilder struct {
	Root           string
	Executable     string
	Identity       string
	BuilderSHA256  string
	GoVersion      string
	GoRootDigest   string
	NodeRootDigest string
	PolicyFiles    []BuilderPolicyFile
	PolicyHashes   map[string]string
	ToolchainRoots []BuilderToolchainRoot
	AuxiliaryRoots []string
	Env            map[string]string
}

// ResolveTrustedBuilder resolves the trusted builder from an explicit root,
// the DEPLOYMENT_MANAGER_SOURCE_BUILDER_ROOT override, or the provisioned
// Vrooli runtime home. It never installs, downloads or executes a host tool.
func ResolveTrustedBuilder(explicitRoot ...string) (*TrustedBuilder, error) {
	root := ""
	if len(explicitRoot) > 0 {
		root = strings.TrimSpace(explicitRoot[0])
	}
	if root == "" {
		root = strings.TrimSpace(os.Getenv(BuilderToolchainRootEnvVar))
	}
	if root == "" {
		resolved, err := defaultManagedBuilderRoot()
		if err != nil {
			return nil, err
		}
		root = resolved
	}
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("trusted builder root must be an absolute path")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root {
		return nil, fmt.Errorf("trusted builder root must exist without symlink components")
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("trusted builder root is not a directory")
	}

	builderPath := filepath.Join(root, "bin", "vrooli")
	if err := requireTrustedExecutable(builderPath); err != nil {
		return nil, fmt.Errorf("trusted builder executable: %w", err)
	}
	builderHash, err := hashRegularFile(builderPath)
	if err != nil {
		return nil, fmt.Errorf("hash trusted builder executable: %w", err)
	}

	goRoot := filepath.Join(root, "opt", "go", "go")
	if err := requireTrustedDirectory(goRoot); err != nil {
		return nil, fmt.Errorf("trusted builder Go toolchain: %w", err)
	}
	versionRaw, err := os.ReadFile(filepath.Join(goRoot, "VERSION"))
	if err != nil {
		return nil, fmt.Errorf("read trusted builder Go version: %w", err)
	}
	versionFields := strings.Fields(string(versionRaw))
	if len(versionFields) == 0 || !trustedGoVersionPattern.MatchString(versionFields[0]) {
		return nil, fmt.Errorf("trusted builder Go toolchain has no supported pinned VERSION")
	}
	goVersion := versionFields[0]
	goExecutable := filepath.Join(goRoot, "bin", "go")
	if err := requireTrustedExecutable(goExecutable); err != nil {
		return nil, fmt.Errorf("trusted builder Go executable: %w", err)
	}
	goRootDigest, err := treeContentDigest(goRoot)
	if err != nil {
		return nil, fmt.Errorf("hash trusted builder Go toolchain: %w", err)
	}

	targetVrooli := filepath.ToSlash(filepath.Join(builderSandboxRoot, "bin", "vrooli"))
	builder := &TrustedBuilder{
		Root:          root,
		Executable:    targetVrooli,
		BuilderSHA256: builderHash,
		GoVersion:     goVersion,
		GoRootDigest:  goRootDigest,
		PolicyFiles: []BuilderPolicyFile{{
			Source: builderPath, Target: targetVrooli,
		}},
		PolicyHashes: map[string]string{builderPath: builderHash},
		ToolchainRoots: []BuilderToolchainRoot{{
			Name: "go", Source: goRoot,
		}},
		AuxiliaryRoots: []string{filepath.Dir(builderPath), filepath.Dir(goRoot)},
		Env: map[string]string{
			"GOROOT":      filepath.ToSlash(filepath.Join(builderSandboxRoot, "go")),
			"GOTOOLCHAIN": "local",
			"GOCACHE":     "/tmp/go-build",
			"GOMODCACHE":  "/tmp/go-mod",
			"GOMAXPROCS":  "2",
			// Keep the fixed system Go directory present after the trusted mounts:
			// existing PATH-recovery helpers only prepend directories absent from
			// PATH, so this prevents an ambient system Go release from winning.
			"PATH": strings.Join([]string{filepath.ToSlash(filepath.Join(builderSandboxRoot, "go", "bin")), filepath.ToSlash(filepath.Join(builderSandboxRoot, "bin")), "/usr/local/go/bin", "/usr/bin", "/bin"}, ":"),
		},
	}
	if nodeRoot, ok := resolveTrustedNode(root); ok {
		nodeDigest, err := treeContentDigest(nodeRoot)
		if err != nil {
			return nil, fmt.Errorf("hash trusted builder Node toolchain: %w", err)
		}
		builder.NodeRootDigest = nodeDigest
		builder.ToolchainRoots = append(builder.ToolchainRoots, BuilderToolchainRoot{Name: "node", Source: nodeRoot})
		builder.AuxiliaryRoots = append(builder.AuxiliaryRoots, filepath.Dir(nodeRoot))
		builder.Env["PATH"] = strings.Join([]string{
			filepath.ToSlash(filepath.Join(builderSandboxRoot, "go", "bin")),
			filepath.ToSlash(filepath.Join(builderSandboxRoot, "node", "bin")),
			filepath.ToSlash(filepath.Join(builderSandboxRoot, "bin")),
			"/usr/local/go/bin", "/usr/bin", "/bin",
		}, ":")
	}
	builder.Identity = builderIdentity(builder.BuilderSHA256, builder.GoVersion, builder.GoRootDigest, builder.NodeRootDigest)
	return builder, nil
}

func builderIdentity(builderHash, goVersion, goRootDigest, nodeRootDigest string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "deployment-manager-trusted-builder/v1\nvrooli\tsha256:%s\ngo-version\t%s\ngo-root\tsha256:%s\nnode-root\tsha256:%s\n", builderHash, goVersion, goRootDigest, nodeRootDigest)
	return hex.EncodeToString(h.Sum(nil))
}

// treeContentDigest binds every path, type, permission bit and content byte
// below a trusted toolchain root. Symlinks are recorded as links, never
// followed; special files are refused.
func treeContentDigest(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		slash := filepath.ToSlash(rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		mode := info.Mode()
		switch {
		case mode.IsDir():
			_, _ = fmt.Fprintf(h, "D\t%s\t%o\n", slash, mode.Perm())
		case mode.IsRegular():
			_, _ = fmt.Fprintf(h, "F\t%s\t%o\t%d\t", slash, mode.Perm(), info.Size())
			input, err := os.Open(path)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(h, input)
			closeErr := input.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			_, _ = io.WriteString(h, "\n")
		case mode&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(h, "L\t%s\t%s\n", slash, target)
		default:
			return fmt.Errorf("trusted toolchain contains unsupported file %q", slash)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func resolveTrustedNode(root string) (string, bool) {
	base := filepath.Join(root, "opt", "node")
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", false
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names {
		candidate := filepath.Join(base, name)
		if info, err := os.Lstat(candidate); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(candidate); err != nil || resolved != candidate {
			continue
		}
		if err := requireTrustedExecutable(filepath.Join(candidate, "bin", "node")); err == nil {
			return candidate, true
		}
	}
	return "", false
}

var trustedGoVersionPattern = regexp.MustCompile(`^go[0-9]+\.[0-9]+(\.[0-9]+)?$`)

func defaultManagedBuilderRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("resolve user home for managed builder root")
	}
	root, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		return "", fmt.Errorf("resolve managed Vrooli builder root: %w", err)
	}
	return root, nil
}

func requireTrustedExecutable(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return fmt.Errorf("not a regular executable file")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return fmt.Errorf("must not contain symlink components")
	}
	return nil
}

func requireTrustedDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("not a directory")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return fmt.Errorf("must not contain symlink components")
	}
	return nil
}
