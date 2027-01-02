package n8n

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/resources/n8n/virtualapi"
)

func TestInitializeSyntheticOwnerUsesOnlyTaskLoopbackAndStdin(t *testing.T) {
	var fakeFailure string
	runner := &fakeRunner{inputCall: func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		wantArgs := []string{"exec", "--interactive", "--user", "node", "task-container", "node", "-e", initializeSyntheticOwnerProgram, testSandboxID, runtimeIDFor(testSandboxID)}
		if strings.Join(args, "\x00") != strings.Join(wantArgs, "\x00") {
			fakeFailure = "unexpected command arguments"
			return nil, errors.New("unexpected command arguments")
		}
		var body map[string]string
		if err := json.Unmarshal(input, &body); err != nil {
			fakeFailure = "malformed JSON payload"
			return nil, errors.New("malformed JSON payload")
		}
		password := body["password"]
		if body["email"] != "owner@synthetic.invalid" || body["firstName"] != "Synthetic" || body["lastName"] != "Rehearsal" || len(password) < 8 || len(password) > 64 || !strings.ContainsAny(password, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") || !strings.ContainsAny(password, "abcdefghijklmnopqrstuvwxyz") || !strings.ContainsAny(password, "0123456789") {
			fakeFailure = "payload or password policy mismatch"
			return nil, errors.New("payload or password policy mismatch")
		}
		if bytes.Contains([]byte(strings.Join(args, " ")), []byte(password)) {
			fakeFailure = "password leaked into arguments"
			return nil, errors.New("password leaked into arguments")
		}
		return []byte("201"), nil
	}}
	if err := initializeSyntheticOwner(context.Background(), runner, "task-container", testSandboxID, runtimeIDFor(testSandboxID)); err != nil {
		t.Fatalf("initialize synthetic owner: %v (%s)", err, fakeFailure)
	}
	if !strings.Contains(initializeSyntheticOwnerProgram, "ownerId:id") || !strings.Contains(initializeSyntheticOwnerProgram, "flag:'wx'") || !strings.Contains(initializeSyntheticOwnerProgram, syntheticOwnerIdentityPath) {
		t.Fatal("owner bootstrap does not persist only the validated task-scoped owner identity")
	}
}

func TestSyntheticOwnerIDRequiresMatchingTaskAndBoundedValue(t *testing.T) {
	valid := `{"sandboxId":"` + testSandboxID + `","runtimeId":"` + runtimeIDFor(testSandboxID) + `","ownerId":"synthetic-owner_7"}`
	cases := []struct {
		name    string
		output  string
		want    string
		wantErr bool
	}{
		{name: "valid task identity", output: valid, want: "synthetic-owner_7"},
		{name: "missing owner identity", output: "__missing__", wantErr: true},
		{name: "wrong sandbox", output: strings.Replace(valid, testSandboxID, "6e33a6f0-b1bf-4f5d-9315-95ba60d9e025", 1), wantErr: true},
		{name: "wrong runtime", output: strings.Replace(valid, runtimeIDFor(testSandboxID), "n8n:6e33a6f0-b1bf-4f5d-9315-95ba60d9e025", 1), wantErr: true},
		{name: "invalid owner ID", output: strings.Replace(valid, "synthetic-owner_7", "owner/id", 1), wantErr: true},
		{name: "oversized owner ID", output: strings.Replace(valid, "synthetic-owner_7", strings.Repeat("x", 129), 1), wantErr: true},
		{name: "invalid JSON", output: `{"ownerId":`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
				if len(args) < 7 || args[0] != "exec" || args[len(args)-2] != "-e" || args[len(args)-1] != readSyntheticOwnerIdentityProgram {
					return nil, fmt.Errorf("unexpected owner identity read command")
				}
				return []byte(tc.output), nil
			}}
			got, err := syntheticOwnerID(context.Background(), runner, "task-container", testSandboxID, runtimeIDFor(testSandboxID))
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("owner ID = %q err=%v, want ID %q error=%t", got, err, tc.want, tc.wantErr)
			}
			if strings.Contains(fmt.Sprint(err), tc.output) {
				t.Fatal("owner identity value escaped diagnostic")
			}
		})
	}
}

func TestValidateTaskTrustCARequiresOneSigningCA(t *testing.T) {
	t.Run("rejects malformed input", func(t *testing.T) {
		if _, _, err := validateTaskTrustCA([]byte("not a certificate")); err == nil {
			t.Fatal("accepted malformed task trust input")
		}
	})
	t.Run("rejects non CA certificate", func(t *testing.T) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := validateTaskTrustCA(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err == nil {
			t.Fatal("accepted a leaf certificate as a task trust CA")
		}
	})
	t.Run("canonicalizes one signing CA", func(t *testing.T) {
		_, gatewayReceipt, err := virtualapi.New(virtualapi.Contract{
			TaskID: testSandboxID,
			Hosts:  []string{"api.notion.com"},
			Routes: []virtualapi.Route{{Host: "api.notion.com", Method: "GET", Path: "/v1/users", Status: 200, ContentType: "application/json", Body: []byte(`{"results":[]}`)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		canonical, fingerprint, err := validateTaskTrustCA(gatewayReceipt.CACertPEM)
		if err != nil {
			t.Fatalf("valid generated task CA rejected: %v", err)
		}
		if len(canonical) == 0 || len(fingerprint) != 64 || fingerprint != gatewayReceipt.CAFingerprint {
			t.Fatalf("CA was not canonically identified: bytes=%d fingerprint=%q", len(canonical), fingerprint)
		}
	})
}
