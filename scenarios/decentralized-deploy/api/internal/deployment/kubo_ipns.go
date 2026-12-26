package deployment

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var ipnsKeyName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var ipnsCID = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

type storedNamingAdapter interface {
	SupportsStored(StoredContent) bool
	DeployStored(context.Context, string, StoredContent) (NamedContent, error)
}

// KuboIPNSAdapter publishes a local-only IPNS record beside the content in
// the exact deployment-owned Kubo repo. It has no network publisher route.
// IPNS is a useful local naming path and does not replace the ENS or ArNS gates.
type KuboIPNSAdapter struct {
	Binary string
	Repo   string
	Gate   Gate
	Runner KuboRunner
}

func (k KuboIPNSAdapter) Name() string { return "kubo-ipns" }

func (k KuboIPNSAdapter) SupportsStored(content StoredContent) bool {
	return content.Provider == "kubo" && content.RepoID != ""
}

func (k KuboIPNSAdapter) storage() KuboAdapter {
	return KuboAdapter{Binary: k.Binary, Repo: k.Repo, Gate: k.Gate, Runner: k.Runner}
}

func (k KuboIPNSAdapter) run(ctx context.Context, repoID string, args ...string) ([]byte, error) {
	repo, err := k.storage().contentRepo(repoID)
	if err != nil {
		return nil, err
	}
	return k.storage().run(ctx, repo, args...)
}

func (k KuboIPNSAdapter) Deploy(context.Context, string, string) (NamedContent, error) {
	return NamedContent{}, fmt.Errorf("Kubo IPNS deploy requires the stored content repository")
}

func (k KuboIPNSAdapter) DeployStored(ctx context.Context, name string, content StoredContent) (NamedContent, error) {
	if err := k.Gate.Check(ctx, EffectDevnet, k.Name()); err != nil {
		return NamedContent{}, err
	}
	if !k.SupportsStored(content) {
		return NamedContent{}, fmt.Errorf("Kubo IPNS cannot name storage provider %q", content.Provider)
	}
	if !ipnsKeyName.MatchString(name) {
		return NamedContent{}, fmt.Errorf("Kubo IPNS key name must be 1–64 ASCII letters, digits, underscore or dash")
	}
	cid, err := localIPFSCID(content)
	if err != nil {
		return NamedContent{}, err
	}
	if _, err := k.run(ctx, content.RepoID, "key", "gen", "--type=ed25519", name); err != nil {
		return NamedContent{}, fmt.Errorf("create task IPNS key: %w", err)
	}
	if _, err := k.run(ctx, content.RepoID, "name", "publish", "--allow-offline", "--resolve=false", "--key="+name, "/ipfs/"+cid); err != nil {
		_, _ = k.run(context.Background(), content.RepoID, "key", "rm", name)
		return NamedContent{}, fmt.Errorf("publish task IPNS record: %w", err)
	}
	return NamedContent{Provider: k.Name(), Name: name, Target: content.URI, RepoID: content.RepoID}, nil
}

// UpdateStored moves an existing task-owned IPNS key to already-staged
// content. It deliberately does not generate or replace signing authority.
func (k KuboIPNSAdapter) UpdateStored(ctx context.Context, named NamedContent, content StoredContent) (NamedContent, error) {
	if err := k.validateNamed(ctx, named); err != nil {
		return NamedContent{}, err
	}
	if !k.SupportsStored(content) || content.RepoID != named.RepoID {
		return NamedContent{}, fmt.Errorf("Kubo IPNS update must stay in the existing deployment repository")
	}
	cid, err := localIPFSCID(content)
	if err != nil {
		return NamedContent{}, err
	}
	keys, err := k.run(ctx, named.RepoID, "key", "list")
	if err != nil {
		return NamedContent{}, fmt.Errorf("inspect task IPNS key before update: %w", err)
	}
	found := false
	for _, line := range strings.Split(string(keys), "\n") {
		if strings.TrimSpace(line) == named.Name {
			found = true
			break
		}
	}
	if !found {
		return NamedContent{}, fmt.Errorf("task IPNS key %q is unavailable for update", named.Name)
	}
	if _, err := k.run(ctx, named.RepoID, "name", "publish", "--allow-offline", "--resolve=false", "--key="+named.Name, "/ipfs/"+cid); err != nil {
		return NamedContent{}, fmt.Errorf("publish staged IPNS update: %w", err)
	}
	return NamedContent{Provider: k.Name(), Name: named.Name, Target: content.URI, RepoID: content.RepoID}, nil
}

func (k KuboIPNSAdapter) Renew(ctx context.Context, named NamedContent) error {
	if err := k.validateNamed(ctx, named); err != nil {
		return err
	}
	cid, err := localIPFSCID(StoredContent{Provider: "kubo", URI: named.Target, RepoID: named.RepoID})
	if err != nil {
		return err
	}
	if _, err := k.run(ctx, named.RepoID, "name", "publish", "--allow-offline", "--resolve=false", "--key="+named.Name, "/ipfs/"+cid); err != nil {
		return fmt.Errorf("renew task IPNS record: %w", err)
	}
	return nil
}

func (k KuboIPNSAdapter) Teardown(ctx context.Context, named NamedContent) error {
	if err := k.validateNamed(ctx, named); err != nil {
		return err
	}
	// Kubo IPNS has no delete operation. Removing this task-owned signing key
	// prevents further updates; the enclosing Kubo repo is removed by storage
	// teardown, which removes the local record and blocks together.
	if _, err := k.run(ctx, named.RepoID, "key", "rm", named.Name); err != nil {
		return fmt.Errorf("remove task IPNS signing key: %w", err)
	}
	return nil
}

// ExportAuthority returns the task-owned IPNS signing key as cleartext PEM.
// Callers must retain it only in an owner-only portable package and remove it
// after the successor operator has restored the name.
func (k KuboIPNSAdapter) ExportAuthority(ctx context.Context, named NamedContent) ([]byte, error) {
	if err := k.validateNamed(ctx, named); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "decentralized-deploy-ipns-export-")
	if err != nil {
		return nil, fmt.Errorf("create private IPNS export directory: %w", err)
	}
	defer os.RemoveAll(dir)
	keyPath := filepath.Join(dir, "authority.pem")
	if _, err := k.run(ctx, named.RepoID, "key", "export", "--format=pem-pkcs8-cleartext", "--output="+keyPath, named.Name); err != nil {
		return nil, fmt.Errorf("export task IPNS authority: %w", err)
	}
	info, err := os.Lstat(keyPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, fmt.Errorf("exported task IPNS authority must be a regular owner-only 0600 file: %v", err)
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read task IPNS authority: %w", err)
	}
	return data, nil
}

// ImportAuthority restores local disposable IPNS signing material, publishes
// the supplied v1 content target, and confirms the resulting local name.
func (k KuboIPNSAdapter) ImportAuthority(ctx context.Context, name string, authority []byte, content StoredContent) (NamedContent, error) {
	if err := k.Gate.Check(ctx, EffectDevnet, k.Name()); err != nil {
		return NamedContent{}, err
	}
	if !k.SupportsStored(content) || !ipnsKeyName.MatchString(name) || len(authority) == 0 || len(authority) > portableAuthorityMaxBytes {
		return NamedContent{}, fmt.Errorf("portable IPNS authority or Kubo content is invalid")
	}
	cid, err := localIPFSCID(content)
	if err != nil {
		return NamedContent{}, err
	}
	dir, err := os.MkdirTemp("", "decentralized-deploy-ipns-import-")
	if err != nil {
		return NamedContent{}, fmt.Errorf("create private IPNS import directory: %w", err)
	}
	defer os.RemoveAll(dir)
	keyPath := filepath.Join(dir, "authority.pem")
	if err := writePortableFile(keyPath, authority); err != nil {
		return NamedContent{}, fmt.Errorf("stage portable IPNS authority: %w", err)
	}
	if _, err := k.run(ctx, content.RepoID, "key", "import", "--format=pem-pkcs8-cleartext", name, keyPath); err != nil {
		return NamedContent{}, fmt.Errorf("import portable IPNS authority: %w", err)
	}
	named := NamedContent{Provider: k.Name(), Name: name, Target: content.URI, RepoID: content.RepoID}
	if _, err := k.run(ctx, content.RepoID, "name", "publish", "--allow-offline", "--resolve=false", "--key="+name, "/ipfs/"+cid); err != nil {
		_, _ = k.run(context.Background(), content.RepoID, "key", "rm", name)
		return NamedContent{}, fmt.Errorf("publish restored local IPNS v1: %w", err)
	}
	resolved, err := k.Resolve(ctx, named)
	if err != nil || resolved != content.URI {
		_, _ = k.run(context.Background(), content.RepoID, "key", "rm", name)
		if err != nil {
			return NamedContent{}, fmt.Errorf("verify restored local IPNS v1: %w", err)
		}
		return NamedContent{}, fmt.Errorf("restored local IPNS name points at %q, expected %q", resolved, content.URI)
	}
	return named, nil
}

func (k KuboIPNSAdapter) Resolve(ctx context.Context, named NamedContent) (string, error) {
	if err := k.validateNamed(ctx, named); err != nil {
		return "", err
	}
	keys, err := k.run(ctx, named.RepoID, "key", "list", "-l")
	if err != nil {
		return "", fmt.Errorf("list task IPNS keys: %w", err)
	}
	peerID := ""
	for _, line := range strings.Split(string(keys), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == named.Name {
			peerID = fields[0]
			break
		}
	}
	if peerID == "" {
		return "", fmt.Errorf("task IPNS key %q was not found", named.Name)
	}
	resolved, err := k.run(ctx, named.RepoID, "name", "resolve", "--nocache", peerID)
	if err != nil {
		return "", fmt.Errorf("resolve task IPNS record: %w", err)
	}
	path := strings.TrimSpace(string(resolved))
	if !strings.HasPrefix(path, "/ipfs/") || !ipnsCID.MatchString(strings.TrimPrefix(path, "/ipfs/")) {
		return "", fmt.Errorf("Kubo returned invalid IPNS target %q", path)
	}
	return "ipfs://" + strings.TrimPrefix(path, "/ipfs/"), nil
}

func (k KuboIPNSAdapter) validateNamed(ctx context.Context, named NamedContent) error {
	if err := k.Gate.Check(ctx, EffectDevnet, k.Name()); err != nil {
		return err
	}
	if named.Provider != k.Name() || !ipnsKeyName.MatchString(named.Name) || named.RepoID == "" {
		return fmt.Errorf("invalid task Kubo IPNS reference")
	}
	_, err := k.storage().contentRepo(named.RepoID)
	return err
}

func localIPFSCID(content StoredContent) (string, error) {
	if content.Provider != "kubo" || content.RepoID == "" || !strings.HasPrefix(content.URI, "ipfs://") {
		return "", fmt.Errorf("Kubo IPNS requires content from a task-owned Kubo repository")
	}
	cid := strings.TrimPrefix(content.URI, "ipfs://")
	if !ipnsCID.MatchString(cid) {
		return "", fmt.Errorf("invalid Kubo content URI %q", content.URI)
	}
	return cid, nil
}
