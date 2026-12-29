package cloudtarget

import "testing"

func TestVerifyStartAcceptsOperatorPreambleBeforeJSONReceipt(t *testing.T) {
	activation := Activation{}
	output := []byte("Credentials for ai-gateway are optional.\n{\n  \"success\": true,\n  \"scenarios\": [{\"name\": \"app\", \"status\": \"started\"}]\n}\n")
	if err := activation.verifyStart("app", output); err != nil {
		t.Fatalf("preamble receipt rejected: %v", err)
	}
	if !receiptReportsSuccess(output) {
		t.Fatal("preamble receipt did not report success")
	}
	broken := []byte("Credentials for ai-gateway are optional.\n{\"success\": false}")
	if receiptReportsSuccess(broken) {
		t.Fatal("failed receipt reported success")
	}
}
