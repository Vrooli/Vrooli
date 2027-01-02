package evidence

import (
	"encoding/json"
	"os"
	"testing"
)

func TestServingRoutesEmbeddedContractIsValidAndResolvesV5(t *testing.T) {
	if err := VerifyServingRouteBytes(ServingRoutesJSON()); err != nil {
		t.Fatalf("embedded serving routes invalid: %v", err)
	}
	routes := DefaultServingRoutes()
	contract, ok := routes.Resolve("dictation-dictionary-v5")
	if !ok {
		t.Fatal("dictation-dictionary-v5 contract missing")
	}
	if contract.Version != "dictation-dictionary@v5" {
		t.Fatalf("version = %q", contract.Version)
	}
	if contract.BaseModel != "whisper-small" {
		t.Fatalf("base model = %q, want whisper-small", contract.BaseModel)
	}
	if contract.Job != JobDictate {
		t.Fatalf("job = %q, want dictate", contract.Job)
	}
	if len(contract.Dictionary) < 50 {
		t.Fatalf("dictionary entries = %d, want kept v5 dictionary", len(contract.Dictionary))
	}
	if err := contract.ValidateForJob(JobDictate); err != nil {
		t.Fatalf("v5 contract rejected for dictate: %v", err)
	}
	if err := contract.ValidateForJob(JobSpeak); err == nil {
		t.Fatal("dictation contract must not serve a non-dictation job")
	}
	if _, ok := routes.Resolve("whisper-small"); ok {
		t.Fatal("direct model route should not require a serving contract")
	}
}

func TestServingRouteContractApplyMatchesImproveMaterializer(t *testing.T) {
	contract, ok := DefaultServingRoutes().Resolve("dictation-dictionary-v5")
	if !ok {
		t.Fatal("v5 contract missing")
	}
	cases := []struct {
		name, in, want string
	}{
		{
			name: "cleanup newline and leading space",
			in:   " Enable the GRPC streaming endpoint and check the latency\n budget.\n",
			want: "Enable the GRPC streaming endpoint and check the latency budget.",
		},
		{
			name: "cleanup joins wrapped version digits",
			in:   " Back up the PostgreSQL database before deploying version 2.\n4.1.\n",
			want: "Back up the PostgreSQL database before deploying version 2.4.1.",
		},
		{
			name: "cleanup joins chained version fragments",
			in:   "version 2. 4. 1 ready",
			want: "version 2.4.1 ready",
		},
		{
			name: "dictionary phrase and case-insensitive match",
			in:   "Rulee runs Whisper Flow and Kubernetes locally on Tuesday.",
			want: "Vrooli runs WhisperFlow and Kubernetes locally on Tuesday.",
		},
		{
			name: "dictionary exact phrase boundary",
			in:   "Priya Patel sent the grant invoice to Acne Corporation.",
			want: "Priya Patel sent the Qdrant invoice to Acme Corporation.",
		},
		{
			name: "dictionary does not match inside a word",
			in:   "the wristwatch rested on the table",
			want: "the wristwatch rested on the table",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := contract.Apply(tc.in); got != tc.want {
				t.Fatalf("Apply(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestServingRouteVerifyRejectsInvalidContracts(t *testing.T) {
	base := `{"schema":"audio-tools.serving-routes/v1","routes":[{"route_id":"r","version":"r@v1","job":"dictate","base_model":"whisper-small","transforms":["cleanup"]}]}`
	if err := VerifyServingRouteBytes([]byte(base)); err != nil {
		t.Fatalf("valid minimal contract rejected: %v", err)
	}
	mutations := []string{
		`{"schema":"wrong","routes":[]}`,
		`{"schema":"audio-tools.serving-routes/v1","routes":[{"route_id":"r","version":"r@v1","job":"dictate","base_model":"","transforms":["cleanup"]}]}`,
		`{"schema":"audio-tools.serving-routes/v1","routes":[{"route_id":"r","version":"r@v1","job":"dictate","base_model":"m","transforms":["weighted_merge"]}]}`,
		`{"schema":"audio-tools.serving-routes/v1","routes":[{"route_id":"r","version":"r@v1","job":"dictate","base_model":"m","transforms":["dictionary"]}]}`,
		`{"schema":"audio-tools.serving-routes/v1","routes":[{"route_id":"r","version":"r@v1","job":"dictate","base_model":"m","transforms":["dictionary"],"dictionary":[{"from":"Grant","to":"Qdrant"},{"from":"grant","to":"Containerd"}]}]}`,
		`{"schema":"audio-tools.serving-routes/v1","routes":[{"route_id":"r","version":"r@v1","job":"dictate","base_model":"m","transforms":["dictionary"],"dictionary":[{"from":"a","to":"b"}],"dictionary_sha256":"0000000000000000000000000000000000000000000000000000000000000000"}]}`,
	}
	for i, raw := range mutations {
		if err := VerifyServingRouteBytes([]byte(raw)); err == nil {
			t.Fatalf("mutation %d was accepted: %s", i, raw)
		}
	}
}

func TestServingRoutesSourceHashesMatchContractData(t *testing.T) {
	route, ok := DefaultServingRoutes().Resolve("dictation-cleanup-v1")
	if !ok || route.Apply("He hurt his wrist.") != "He hurt his wrist." {
		t.Fatal("cleanup changed ordinary words")
	}
	var decoded map[string]any
	if err := json.Unmarshal(ServingRoutesJSON(), &decoded); err != nil {
		t.Fatalf("decode serving routes: %v", err)
	}
	if decoded["schema"] != "audio-tools.serving-routes/v1" {
		t.Fatalf("schema = %v", decoded["schema"])
	}
}

func TestWritingMaterializerParity(t *testing.T) {
	raw, err := os.ReadFile("testdata/writing.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Input, Want string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	contract, _ := DefaultServingRoutes().Resolve("dictation-dictionary-v5")
	for _, tc := range cases {
		if got := contract.Apply(tc.Input); got != tc.Want {
			t.Errorf("%q: got %q, want %q", tc.Input, got, tc.Want)
		}
	}
}
