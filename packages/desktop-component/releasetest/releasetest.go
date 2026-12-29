// Package releasetest signs packages and lists with a throwaway key, for tests.
// It makes a new key each time and can never use the real one.
package releasetest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"testing"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"google.golang.org/protobuf/proto"
)

const algorithm = "rsa-pkcs1v15-sha256"

// Key is a throwaway release key.
type Key struct {
	private *rsa.PrivateKey
	// PublicPEM is the public half, as a trust anchor holds it.
	PublicPEM []byte
}

// NewKey makes a key.
func NewKey(t testing.TB) Key {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return Key{private: private, PublicPEM: pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})}
}

func (k Key) sign(t testing.TB, payload []byte) string {
	t.Helper()
	digest := sha256.Sum256(payload)
	signature, err := rsa.SignPKCS1v15(rand.Reader, k.private, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(signature)
}

// Entry signs a package's description. The entry must be valid.
func (k Key) Entry(t testing.TB, entry component.Entry) component.SignedEntry {
	t.Helper()
	canonical, err := entry.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	return component.SignedEntry{Entry: entry, Signature: resourcedeployment.ReleaseSignature{SchemaVersion: "v1", KeyID: "throwaway", Algorithm: algorithm, Signature: k.sign(t, canonical)}}
}

// List signs a list as it is, valid or not, so tests can sign a bad one.
func (k Key) List(t testing.TB, list *listv1.AppList) *listv1.SignedAppList {
	t.Helper()
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return &listv1.SignedAppList{List: encoded, Signature: &listv1.AppListSignature{SchemaVersion: "v1", KeyId: "throwaway", Algorithm: algorithm, Signature: k.sign(t, offers.SigningBytes(encoded))}}
}
