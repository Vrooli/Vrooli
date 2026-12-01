// Package repoctx resolves a Vrooli destination name into everything needed to
// run a kopia command against that repository: the registry entry, the kopia
// global args that address its config file/cache, and the secret env overlay
// (KOPIA_PASSWORD + S3 creds) sourced from the credential authority. It is shared by the repo,
// snapshot, policy, and maintenance command groups so secret-injection and
// repo-addressing logic lives in exactly one place.
package repoctx

import (
	"context"
	"fmt"
	"strings"

	storage "github.com/vrooli/vrooli/internal/kopiastorage"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/credentials"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/registry"
)

// Env var names kopia reads for the passphrase and S3 credentials. Secrets are
// passed exclusively through these — never as argv flags.
const (
	EnvPassword       = "KOPIA_PASSWORD"
	EnvAWSAccessKey   = "AWS_ACCESS_KEY_ID"
	EnvAWSSecretKey   = "AWS_SECRET_ACCESS_KEY"
	EnvSFTPPrivateKey = "VROOLI_KOPIA_SFTP_PRIVATE_KEY"
)

// Target bundles a resolved repository's addressing and secret env.
type Target struct {
	Entry registry.Entry
	// Env is the secret overlay for kexec.Call.Env (KOPIA_PASSWORD, AWS_*).
	Env map[string]string
	// Credentials and LegacyPath let command owners retire a legacy sidecar only
	// after their repository operation has returned success.
	Credentials credentials.Store
	LegacyPath  string
}

// RetireLegacyPassphrase removes the old sidecar after a successful operation
// using the authority-backed value.
func (t Target) RetireLegacyPassphrase() error {
	return credentials.RetireLegacyPassphrase(t.Credentials, t.Entry.Name, t.LegacyPath)
}

// GlobalArgs returns the kopia global flags that address this repository's
// config file. --config-file is a kopia global (persistent) flag and must
// prefix the subcommand verb so concurrent repositories never share a config.
// The cache directory is a create/connect-time flag (persisted in the config),
// not a per-command global, so it is not emitted here.
func (t Target) GlobalArgs() []string {
	return []string{"--config-file", t.Entry.ConfigFile}
}

// Resolver loads registry entries and sources every repository credential from
// the credential authority and has no provider-shaped dependency.
type Resolver struct {
	Registry      *registry.Registry
	Credentials   credentials.Store
	StoragePolicy storage.Policy
}

// Resolve returns the Target for a registered repository, failing closed if the
// repo is unknown or its authority credentials are absent.
func (r Resolver) Resolve(ctx context.Context, name string) (Target, error) {
	entry, found, err := r.Registry.Get(name)
	if err != nil {
		return Target{}, err
	}
	if !found {
		return Target{}, fmt.Errorf("unknown repository %q; create or connect it first", name)
	}
	if r.StoragePolicy.Enabled() {
		if err := r.StoragePolicy.CheckBackend(entry.Backend); err != nil {
			return Target{}, err
		}
		if err := r.StoragePolicy.CheckCachePath(entry.CacheDir); err != nil {
			return Target{}, err
		}
		connection, err := storage.ReadNativeConnection(entry.ConfigFile)
		if err != nil {
			return Target{}, fmt.Errorf("check repository %q configuration; reconnect to rebind filesystem and cache: %w", name, err)
		}
		if connection.RepositoryPath != entry.Path || connection.CachePath != entry.CacheDir {
			return Target{}, fmt.Errorf("repository %q configuration disagrees with registry; reconnect to rebind filesystem and cache", name)
		}
	}
	return r.targetFor(ctx, entry)
}

// ResolveEntry builds the same credential-backed runtime target as Resolve,
// but for an explicit uncommitted backend entry. Connect uses this so it can
// probe the requested path before committing that entry to the registry.
func (r Resolver) ResolveEntry(ctx context.Context, entry registry.Entry) (Target, error) {
	return r.targetFor(ctx, entry)
}

// targetFor builds the secret env overlay for an entry.
func (r Resolver) targetFor(ctx context.Context, entry registry.Entry) (Target, error) {
	if err := r.StoragePolicy.CheckBackend(entry.Backend); err != nil {
		return Target{}, err
	}
	if err := r.StoragePolicy.CheckCachePath(entry.CacheDir); err != nil {
		return Target{}, err
	}
	release, err := r.StoragePolicy.Guard(ctx, entry.Path, entry.CacheDir)
	if err != nil {
		return Target{}, err
	}
	defer release()
	if r.Credentials == nil {
		return Target{}, fmt.Errorf("credential authority is unavailable")
	}
	legacyPath := entry.ConfigFile + ".kopia-password"
	passphrase, err := credentials.ResolvePassphrase(r.Credentials, entry.Name, legacyPath)
	if err != nil {
		return Target{}, fmt.Errorf("read repository passphrase for %q: %w", entry.Name, err)
	}
	if strings.TrimSpace(passphrase) == "" {
		return Target{}, fmt.Errorf("repository passphrase for %q is not configured", entry.Name)
	}
	env := map[string]string{EnvPassword: passphrase}

	if entry.Backend == registry.BackendS3 {
		creds, found, err := credentials.S3CredentialsFor(r.Credentials, entry.Name)
		if err != nil {
			return Target{}, err
		}
		if !found || !creds.Valid() {
			return Target{}, fmt.Errorf("S3 credentials for repository %q are not configured in the credential authority", entry.Name)
		}
		env[EnvAWSAccessKey] = creds.AccessKeyID
		env[EnvAWSSecretKey] = creds.SecretAccessKey
	} else if entry.Backend == registry.BackendSFTP {
		key, err := credentials.SFTPPrivateKeyFor(r.Credentials, entry.Name)
		if err != nil {
			return Target{}, err
		}
		env[EnvSFTPPrivateKey] = key
	}

	return Target{Entry: entry, Env: env, Credentials: r.Credentials, LegacyPath: legacyPath}, nil
}
