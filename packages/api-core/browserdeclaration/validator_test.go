package browserdeclaration

import (
	"strings"
	"testing"
)

func TestValidateAcceptsPublicDeclaration(t *testing.T) {
	_, got := Validate([]byte(`{"schemaVersion":"browser-automation-studio.consumer-declaration/v1","profiles":[{"key":"operator-browser","workflowRef":"bas/workflows/publish.json","allowedVariables":["POST_ID"],"preferences":{"locale":"en-US","headless":false}}]}`))
	if !got.Valid() {
		t.Fatalf("issues = %#v", got.Issues)
	}
}
func TestValidateRejectsSecretsRuntimeProfilesAndDuplicates(t *testing.T) {
	_, got := Validate([]byte(`{"schemaVersion":"browser-automation-studio.consumer-declaration/v1","profiles":[{"key":"dup","workflowRef":"a","preferences":{"password":"nope"}},{"key":"dup","workflowRef":"b","runtimeProfile":"abc"}]}`))
	if got.Valid() {
		t.Fatal("expected invalid declaration")
	}
}

func TestInvalidDeclarationsDoNotProjectPrivateData(t *testing.T) {
	for _, profile := range []string{
		`{"key":"one","key":"two","workflowRef":"bad"}`,
		`{"key":"one","workflowRef":"bad","preferences":{"storage_state":"private"}}`,
		`{"key":"one","workflowRef":"bad","preferences":{"runtimeProfile":"private"}}`,
		`{"key":"one","workflowRef":"bad","preferences":{"nested":{"private":true}}}`,
		`{"key":"one","workflowRef":"bad","preferences":{"odd":null}}`,
		`{"key":"one","workflowRef":"bad","allowedVariables":["A","A"]}`,
		`{"key":"one","workflowRef":"bad","allowedVariables":"private"}`,
		`{"key":"one","workflowRef":"bad","private":false}`,
	} {
		data := []byte(`{"schemaVersion":"` + SchemaVersion + `","profiles":[` + profile + `]}`)
		decl, result := Validate(data)
		if result.Valid() || len(decl.Profiles) != 0 || strings.Contains(strings.Join(result.Issues, " "), "private") {
			t.Fatalf("unexpected public projection: %+v, %+v", decl, result)
		}
	}
}
