package serviceoffer

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ReviewedVerification applies an operator-controlled deployment decision
// to the exact embedded terms. A request cannot supply this decision or
// change price, target scope, sample, retention or delivery.
func ReviewedVerification(review string) (Record, error) {
	var approval struct {
		SHA256   string        `json:"offer_sha256"`
		Approval ApprovalState `json:"operator_approval"`
		Legal    LegalGate     `json:"legal"`
	}
	decoder := json.NewDecoder(strings.NewReader(review))
	decoder.DisallowUnknownFields()
	if len(review) > 16384 || decoder.Decode(&approval) != nil || decoder.Decode(new(any)) != io.EOF {
		return Record{}, errors.New("verification release decision unavailable")
	}
	raw, err := prototypeFiles.ReadFile("testdata/website-verification-offer.json")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != approval.SHA256 {
		return Record{}, errors.New("verification offer differs from reviewed terms")
	}
	record, samples, err := Staged("website-verification", 1)
	if err != nil || record.OperatorApproval == ApprovalDeclined || record.Legal.Status == "fail" || VerifySample(samples, record.Sample) != nil {
		return Record{}, errors.New("verification offer unavailable")
	}
	record.CheckoutMode, record.OperatorApproval, record.Legal = "production", approval.Approval, approval.Legal
	if err := Validate(record); err != nil {
		return Record{}, err
	}
	record.Legal.Notes, record.Legal.Evidence = nil, nil
	return record, nil
}
