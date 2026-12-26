package database

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"

	"agent-manager/internal/domain"
)

// This file owns SQLite encoding and decoding for immutable admission contract snapshots and bindings.

func marshalAdmissionContractsJSON(value []domain.AdmissionContractSnapshot) string {
	if len(value) == 0 {
		return "[]"
	}
	type storedContract struct {
		ContractID     string `json:"contract_id"`
		SnapshotBase64 string `json:"snapshot_base64"`
		SHA256         string `json:"sha256"`
	}
	stored := make([]storedContract, 0, len(value))
	for _, contract := range value {
		stored = append(stored, storedContract{ContractID: contract.ContractID, SnapshotBase64: base64.StdEncoding.EncodeToString(contract.JSONSnapshot), SHA256: contract.SHA256})
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return "[]"
	}
	return string(raw)
}
func parseAdmissionContractsJSON(value sql.NullString) []domain.AdmissionContractSnapshot {
	type storedContract struct {
		ContractID     string `json:"contract_id"`
		SnapshotBase64 string `json:"snapshot_base64"`
		SHA256         string `json:"sha256"`
	}
	var stored []storedContract
	if !value.Valid || json.Unmarshal([]byte(value.String), &stored) != nil {
		return nil
	}
	result := make([]domain.AdmissionContractSnapshot, 0, len(stored))
	for _, contract := range stored {
		snapshot, err := base64.StdEncoding.DecodeString(contract.SnapshotBase64)
		if err != nil {
			continue
		}
		result = append(result, domain.AdmissionContractSnapshot{ContractID: contract.ContractID, JSONSnapshot: snapshot, SHA256: contract.SHA256})
	}
	return result
}
func marshalAdmissionContractBindingJSON(value *domain.AdmissionContractBinding) string {
	if value == nil {
		return ""
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}
func parseAdmissionContractBindingJSON(value sql.NullString) *domain.AdmissionContractBinding {
	if !value.Valid || value.String == "" {
		return nil
	}
	var result domain.AdmissionContractBinding
	if json.Unmarshal([]byte(value.String), &result) != nil {
		return nil
	}
	return &result
}
