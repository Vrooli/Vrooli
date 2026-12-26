package orchestration

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"agent-manager/internal/domain"
)

func admissionSnapshot(id, raw string) domain.AdmissionContractSnapshot {
	return domain.AdmissionContractSnapshot{ContractID: id, JSONSnapshot: []byte(raw), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))}
}

func TestValidateAdmissionContractsPreservesOpaqueJSONAndChecksDigest(t *testing.T) {
	contract := admissionSnapshot("research:topic:stream", "{\"target\": \"unchanged\",\"n\":1}\n")
	if err := validateAdmissionContracts([]domain.AdmissionContractSnapshot{contract}); err != nil {
		t.Fatal(err)
	}
	if string(contract.JSONSnapshot) != "{\"target\": \"unchanged\",\"n\":1}\n" {
		t.Fatal("validator changed snapshot bytes")
	}
	for name, values := range map[string][]domain.AdmissionContractSnapshot{
		"bad json":     {{ContractID: "c", JSONSnapshot: []byte("{"), SHA256: admissionSnapshot("c", "{}").SHA256}},
		"wrong digest": {{ContractID: "c", JSONSnapshot: []byte("{}"), SHA256: fmt.Sprintf("%064d", 0)}},
		"duplicate ID": {admissionSnapshot("c", "{}"), admissionSnapshot("c", "[]")},
		"oversized":    {{ContractID: "c", JSONSnapshot: append([]byte("\""), make([]byte, maxAdmissionContractBytes)...), SHA256: fmt.Sprintf("%x", sha256.Sum256(make([]byte, maxAdmissionContractBytes+1)))}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateAdmissionContracts(values); err == nil {
				t.Fatal("expected refusal")
			}
		})
	}
}
