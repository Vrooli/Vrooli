// Command release prepares and verifies the portable website client using
// the shared Vrooli release envelope. It never loads a private key.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	exitRefused   = 2
	dataMode      = 0o600
	execMode      = 0o700
	maxEnvelope   = 8192
	maxExpanded   = 2 * maxArchive
	testKeyID     = "website-verification-ephemeral-rehearsal"
	archiveName   = "client.tar.gz"
	manifestName  = "release-manifest.json"
	signatureName = "release-manifest.sig.json"
	maxArchive    = 32 << 20
)

type authority struct {
	target
	pub, id   string
	rehearsal bool
}

type verified struct {
	archive []byte
	files   map[string][]byte
}

func main() {
	list := flag.Bool("targets", false, "list client targets and Go build parameters")
	platform := flag.String("target", nativeTarget(), "exact platform for preparation and verification, defaults to this host")
	install := flag.String("install", "", "install this host's verified plugin to a dedicated directory")
	previous := flag.String("previous", "", "prior signed release directory authorizing replacement during --install")
	remove := flag.String("remove", "", "remove only the matching installed plugin directory")
	prepare := flag.Bool("prepare", false, "write canonical manifest bytes to stdout for the external release authority")
	rehearsal := flag.Bool("rehearsal", false, "use the isolated rehearsal role and synthetic key identity")
	dir := flag.String("dir", ".", "directory containing the client archive and release envelope")
	pub := flag.String("public-key", "", "independently trusted release public PEM")
	id := flag.String("key-id", "", "trusted signer identity")
	expected := flag.String("sha256", "", "expected archive hash from the approved build")
	out := flag.String("out", "", "new private file for verified archive bytes")
	flag.Parse()
	if *list && flag.NFlag() == 1 && flag.NArg() == 0 {
		for _, t := range targets {
			fmt.Printf("%s %s %s %s\n", t, t.goos(), t.Arch, t.executable())
		}
		return
	}
	t, err := lookupTarget(*platform)
	if err == nil {
		trust := authority{t, *pub, *id, *rehearsal}
		switch {
		case flag.NArg() != 0 || *list || *previous != "" && *install == "":
			err = errors.New("use --help for supported options")
		case *prepare:
			if *pub != "" || *id != "" || *out != "" || *expected != "" || *install != "" || *remove != "" {
				err = errors.New("preparation takes only --dir, --target and optionally --rehearsal")
				break
			}
			var manifest []byte
			manifest, err = t.prepareManifest(*dir, *rehearsal)
			if err == nil {
				_, err = os.Stdout.Write(manifest)
			}
		case *install != "" || *remove != "":
			if *out != "" || *install != "" && *remove != "" {
				err = errors.New("choose one of --install, --remove or --out")
				break
			}
			dest := *install
			if *remove != "" {
				dest = *remove
			}
			err = trust.manage(*dir, *expected, dest, *previous, *remove != "")
		default:
			err = trust.verify(*dir, *expected, *out)
		}
		if err == nil && !*prepare {
			scope := "release"
			if *rehearsal {
				scope = "synthetic rehearsal only"
			}
			fmt.Printf("Verified website-verification client %s %s (%s)\n", t, *expected, scope)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitRefused)
	}
}

func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func regular(name string, max int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > max {
		return nil, fmt.Errorf("missing, linked, empty or oversized %s", filepath.Base(name))
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("file changed during admission")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("incomplete or changed file")
	}
	return data, nil
}

func exclusive(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, dataMode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func (t target) prepareManifest(dir string, rehearsal bool) ([]byte, error) {
	archive, err := regular(filepath.Join(dir, archiveName), maxArchive)
	if err != nil {
		return nil, err
	}
	m, _, err := t.manifestFor(archive, rehearsal)
	return m, err
}

func (t target) manifestFor(archive []byte, rehearsal bool) ([]byte, map[string][]byte, error) {
	files, source, err := t.inspectClient(archive)
	if err != nil {
		return nil, nil, err
	}
	role := "website-verification-client"
	if rehearsal {
		role += "-rehearsal"
	}
	m := deployment.ReleaseManifest{SchemaVersion: "v1", Artifacts: []deployment.ReleaseArtifact{{
		Name: archiveName, SHA256: digest(archive), Role: role, OS: t.OS, Arch: t.Arch, UpstreamProvenance: source,
	}}}
	raw, err := m.CanonicalBytes()
	return raw, files, err
}

func (a authority) verify(dir, expected, out string) error {
	if out == "" {
		return errors.New("choose one of --out, --install or --remove")
	}
	v, err := a.admit(dir, expected)
	if err != nil {
		return err
	}
	return exclusive(out, v.archive)
}

func (a authority) admit(dir, expected string) (*verified, error) {
	pub, id, rehearsal := a.pub, a.id, a.rehearsal
	if pub == "" || id == "" || (id == testKeyID) != rehearsal || len(expected) != 64 {
		return nil, errors.New("provide --public-key, --key-id and --sha256 matching the selected release or rehearsal")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	path, err := filepath.Abs(pub)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if relative, err := filepath.Rel(root, path); err != nil || filepath.IsLocal(relative) {
		return nil, errors.New("use a public key from outside the incoming release directory")
	}
	canonical, err := regular(filepath.Join(dir, manifestName), maxEnvelope)
	if err != nil {
		return nil, err
	}
	envelope, err := regular(filepath.Join(dir, signatureName), maxEnvelope)
	if err != nil {
		return nil, err
	}
	var signature deployment.ReleaseSignature
	decoder := json.NewDecoder(bytes.NewReader(envelope))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&signature) != nil || decoder.Decode(new(any)) != io.EOF || signature.KeyID != id {
		return nil, errors.New("unexpected release signature identity or envelope")
	}
	key, err := regular(pub, maxEnvelope)
	if err != nil {
		return nil, err
	}
	if err = deployment.VerifyReleaseSignature(canonical, signature, key); err != nil {
		return nil, err
	}
	archive, err := regular(filepath.Join(dir, archiveName), maxArchive)
	if err != nil {
		return nil, err
	}
	if digest(archive) != expected {
		return nil, errors.New("archive differs from the approved build")
	}
	m, files, err := a.manifestFor(archive, rehearsal)
	if err != nil || !bytes.Equal(m, canonical) {
		return nil, errors.New("signed manifest does not match this client, platform and release role")
	}
	// Retain the exact approved bytes. Never reopen an incoming archive
	// for extraction or trust a digest supplied by an installed receipt.
	files[manifestName], files[signatureName] = canonical, envelope
	return &verified{archive, files}, nil
}
