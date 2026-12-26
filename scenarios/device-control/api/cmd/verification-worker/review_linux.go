package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
)

const (
	executable = "verification-worker"
	assetDir   = "verification/runtime/dedicated"
	signature  = "release-manifest.sig.json"
	limit      = 64 << 10
)

type launch struct {
	Review   workloads.CapacityReview
	Security securityReview
	Host     hostApproval
	Issuer   publicKeys
	Origins  []string
}

// A release-bound public issuer snapshot avoids a second network or discovery
// capability in the worker. api-core still owns all token verification.
type publicKeys []byte

func (keys publicKeys) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(keys))}, nil
}

func (keys publicKeys) verifier() authn.TokenVerifier {
	return authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{
		Audience: checkoutauth.Role.Audience, ExclusiveAudience: true, Kind: identity.ActorService,
		JWKSURL: "https://issuer.invalid/.well-known/jwks.json", Doer: keys,
	})
}

func decode(raw []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid or unexpected deployment fields")
	}
	return nil
}

func (keys publicKeys) valid() bool {
	var set struct {
		Keys []struct{ Kty, Kid, N, E, Alg, Use string }
	}
	if decode(keys, &set) != nil || len(set.Keys) == 0 || len(set.Keys) > 8 {
		return false
	}
	seen := map[string]bool{}
	for _, k := range set.Keys {
		n, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil || len(n) < 256 || len(n) > 512 || n[0] < 128 || k.E != "AQAB" ||
			k.Kty != "RSA" || k.Kid == "" || seen[k.Kid] || (k.Alg != "" && k.Alg != "RS256") || (k.Use != "" && k.Use != "sig") {
			return false
		}
		seen[k.Kid] = true
	}
	return true
}

func (l launch) validate(now time.Time) error {
	r := l.Review
	if !r.CanStart(now) {
		return errors.New("missing, expired or mismatched Scenario to Cloud capacity review")
	}
	if !l.Host.Host.matches(r) || !l.Host.Notices.covers(now, r.LeaseEndsAt) {
		return errors.New("host evidence does not match the selected Bridge machine and workload")
	}
	if !l.Issuer.valid() {
		return errors.New("a reviewed public RSA issuer set is required")
	}
	if l.Origins == nil || len(l.Origins) > 8 {
		return errors.New("supply an explicit list of up to eight approved origins")
	}
	seen := map[string]bool{}
	for _, origin := range l.Origins {
		u, err := url.Parse(origin)
		if err != nil || origin != "https://"+u.Host || seen[origin] || (contract.Input{URL: origin, Profile: "quick"}).Validate() != nil {
			return errors.New("invalid or repeated approved origin")
		}
		seen[origin] = true
	}
	return nil
}

func file(path string, max int64) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 || info.Size() < 1 || info.Size() > max {
		return nil, fmt.Errorf("missing or unsafe deployment file %s", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		_ = f.Close()
		return nil, errors.New("deployment file changed")
	}
	return f, nil
}

func read(path string) ([]byte, error) {
	f, err := file(path, limit)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// Bind every security-sensitive input, including the exact upstream review,
// to a single external deployment approval using the existing release roles.
func prepare(root string) (launch, []byte, error) {
	var l launch
	if _, err := assets.Verify(filepath.Join(root, assetDir)); err != nil {
		return l, nil, err
	}
	manifest := deployment.ReleaseManifest{SchemaVersion: "v1"}
	add := func(name, hash string) {
		manifest.Artifacts = append(manifest.Artifacts, deployment.ReleaseArtifact{
			Name: name, SHA256: hash, Role: "device-control-dedicated-verification", OS: "linux", Arch: "amd64",
			UpstreamProvenance: "device-control/verification " + contract.DedicatedIsolation + " browser-sha256:" + assets.Pin,
		})
	}
	digest, err := workerDigest(root)
	if err != nil {
		return l, nil, err
	}
	add(executable, digest)
	add("verification-runtime", assets.Pin)
	for _, name := range []string{"capacity.json", "issuer.json", "origins.json", "security.json", "host.json"} {
		body, err := read(filepath.Join(root, name))
		if err != nil {
			return l, nil, err
		}
		add(name, contract.Digest(body))
		switch name {
		case "host.json":
			err = decode(body, &l.Host)
		case "security.json":
			err = decode(body, &l.Security)
		case "capacity.json":
			err = decode(body, &l.Review)
		case "issuer.json":
			l.Issuer = body
		case "origins.json":
			err = decode(body, &l.Origins)
		}
		if err != nil {
			return l, nil, err
		}
	}
	if err := l.validate(time.Now()); err != nil {
		return l, nil, err
	}
	if err := l.Security.validate(time.Now(), l.Review.LeaseEndsAt, digest); err != nil {
		return l, nil, err
	}
	canonical, err := manifest.CanonicalBytes()
	return l, canonical, err
}

func approve(root, keyPath, keyID, expected string, manifest []byte) error {
	canonicalKey, err := filepath.EvalSymlinks(keyPath)
	if err != nil || !filepath.IsAbs(keyPath) || canonicalKey != keyPath ||
		strings.HasPrefix(keyPath, root+"/") || keyID == "" || expected != contract.Digest(manifest) {
		return errors.New("supply the independent approval key, key ID and selected manifest digest")
	}
	key, err := read(keyPath)
	if err != nil {
		return err
	}
	body, err := read(filepath.Join(root, signature))
	var sig deployment.ReleaseSignature
	if err != nil || decode(body, &sig) != nil || sig.KeyID != keyID {
		return errors.New("missing or unexpected deployment signer")
	}
	return deployment.VerifyReleaseSignature(manifest, sig, key)
}
