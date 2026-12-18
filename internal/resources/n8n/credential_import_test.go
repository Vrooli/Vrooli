package n8n

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSyntheticCredentialProfilesAreAllowlistedAndIdempotent(t *testing.T) {
	workflow := `{"name":"with stand-ins","nodes":[{"name":"GitHub","type":"n8n-nodes-base.github","credentials":{"githubApi":{"id":"client-github-id","name":"Client GitHub"}}},{"name":"Notion","type":"n8n-nodes-base.notion","credentials":{"notionApi":{"id":"client-notion-id","name":"Client Notion"}}},{"name":"Supabase","type":"n8n-nodes-base.supabase","credentials":{"supabaseApi":{"id":"client-supabase-id","name":"Client Supabase"}}},{"name":"WooCommerce","type":"n8n-nodes-base.wooCommerce","credentials":{"wooCommerceApi":{"id":"client-woo-id","name":"Client Woo"}}},{"name":"HTTP","type":"n8n-nodes-base.httpRequest","credentials":{"httpHeaderAuth":{"id":"client-header-id","name":"Client Header"}}},{"name":"Postgres","type":"n8n-nodes-base.postgres","credentials":{"postgres":{"id":"client-postgres-id","name":"Client Postgres"}}},{"name":"OpenAI metadata","type":"n8n-nodes-base.httpRequest","parameters":{"nodeCredentialType":"openAiApi"}},{"name":"Pinecone metadata","type":"n8n-nodes-base.httpRequest","parameters":{"nodeCredentialType":"pineconeApi"}},{"name":"OpenAI chat","type":"@n8n/n8n-nodes-langchain.lmChatOpenAi","parameters":{}},{"name":"OpenAI embedding","type":"@n8n/n8n-nodes-langchain.embeddingsOpenAi","parameters":{}},{"name":"Pinecone vector store","type":"@n8n/n8n-nodes-langchain.vectorStorePinecone","parameters":{}}],"connections":{}}`
	companionRuntimeID := "sandbox.postgres"
	prepared, credentials, err := prepareSyntheticWorkflow([]byte(workflow), "workflow-id", testSandboxID, runtimeIDFor(testSandboxID), companionRuntimeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(credentials) != 11 {
		t.Fatalf("credential count = %d, want 11", len(credentials))
	}
	wantTypes := map[string]bool{"githubApi": true, "notionApi": true, "supabaseApi": true, "wooCommerceApi": true, "httpHeaderAuth": true, "postgres": true, "openAiApi": true, "pineconeApi": true}
	gotTypes := map[string]bool{}
	for _, record := range credentials {
		gotTypes[record.Type] = true
		if len(record.ID) != 20 || !strings.HasPrefix(record.Name, "Vrooli synthetic ") {
			t.Fatalf("credential was not assigned a synthetic owner identity: %#v", record)
		}
		if strings.Contains(record.Name, "Client") || strings.Contains(record.ID, "client-") {
			t.Fatalf("client credential identity leaked into synthetic record: %#v", record)
		}
		if strings.Contains(fmt.Sprint(record.Data), "Client") {
			t.Fatalf("client credential name leaked into stand-in data: %#v", record.Data)
		}
	}
	for credentialType := range wantTypes {
		if !gotTypes[credentialType] {
			t.Errorf("synthetic profile %q was not created", credentialType)
		}
	}
	var imported map[string]any
	if err := json.Unmarshal(prepared, &imported); err != nil {
		t.Fatal(err)
	}
	preparedNodes := imported["nodes"].([]any)
	for _, value := range preparedNodes {
		node := value.(map[string]any)
		refs := node["credentials"].(map[string]any)
		for _, refValue := range refs {
			ref := refValue.(map[string]any)
			if strings.Contains(ref["name"].(string), "Client") || strings.Contains(ref["id"].(string), "client-") {
				t.Fatalf("source credential identity survived remapping: %#v", ref)
			}
		}
	}
	_, credentialsAgain, err := prepareSyntheticWorkflow([]byte(workflow), "workflow-id-2", testSandboxID, runtimeIDFor(testSandboxID), companionRuntimeID)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, record := range credentials {
		ids[record.Type+":"+record.ID] = true
	}
	for _, record := range credentialsAgain {
		if !ids[record.Type+":"+record.ID] {
			t.Fatalf("same Sandbox source credential did not reuse owner ID: %#v", record)
		}
	}
	var postgres syntheticCredentialRecord
	for _, record := range credentials {
		if record.Type == "postgres" {
			postgres = record
		}
	}
	if postgres.Data["host"] != companionAlias(testSandboxID, companionRuntimeID) || postgres.Data["password"] != "vrooli-workflow-rehearsal-only" || postgres.Data["database"] != SyntheticPostgresDB {
		t.Fatalf("Postgres stand-in does not use owner alias and synthetic secret: %#v", postgres.Data)
	}
	unsupported := strings.Replace(workflow, "githubApi", "unapprovedOAuthType", 1)
	if _, _, err := prepareSyntheticWorkflow([]byte(unsupported), "workflow-id", testSandboxID, runtimeIDFor(testSandboxID), ""); err == nil {
		t.Fatal("credential type outside the synthetic allowlist was accepted")
	}
}

func TestSyntheticPublicWorkflowCredentialProfilesHaveNoExternalIdentity(t *testing.T) {
	workflow := `{"name":"public integration profiles","nodes":[{"name":"Gmail","type":"n8n-nodes-base.gmail","parameters":{}},{"name":"Sheets","type":"n8n-nodes-base.googleSheets","parameters":{}},{"name":"GitLab","type":"n8n-nodes-base.gitlab","parameters":{"authentication":"accessToken"},"credentials":{"gitlabApi":{"id":"public-source-id","name":"Public GitLab"}}},{"name":"GitLab OAuth","type":"n8n-nodes-base.gitlab","parameters":{"authentication":"oAuth2"}},{"name":"n8n API","type":"n8n-nodes-base.n8n","parameters":{},"credentials":{"n8nApi":{"id":"public-source-api-id","name":"Public n8n"}}},{"name":"Notion","type":"n8n-nodes-base.notion","parameters":{}},{"name":"Slack","type":"n8n-nodes-base.slack","parameters":{}},{"name":"Telegram","type":"n8n-nodes-base.telegram","parameters":{}},{"name":"Discord webhook","type":"n8n-nodes-base.discord","parameters":{"authentication":"webhook"}}],"connections":{}}`
	prepared, credentials, err := prepareSyntheticWorkflow([]byte(workflow), "workflow-id", testSandboxID, runtimeIDFor(testSandboxID), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(credentials) != 9 {
		t.Fatalf("credentials = %d, want nine shared integration profiles", len(credentials))
	}
	want := map[string]bool{"gmailOAuth2": false, "googleSheetsOAuth2Api": false, "gitlabApi": false, "gitlabOAuth2Api": false, "n8nApi": false, "notionApi": false, "slackApi": false, "telegramApi": false, "discordWebhookApi": false}
	for _, credential := range credentials {
		if _, ok := want[credential.Type]; !ok {
			t.Fatalf("unexpected profile type %q", credential.Type)
		}
		want[credential.Type] = true
		if strings.Contains(credential.Name, "Public") || strings.Contains(fmt.Sprint(credential.Data), "Public") || strings.Contains(fmt.Sprint(credential.Data), "public-source") {
			t.Fatalf("public workflow credential identity leaked into profile: %#v", credential)
		}
	}
	for credentialType, found := range want {
		if !found {
			t.Errorf("missing synthetic profile %q", credentialType)
		}
	}
	var exported map[string]any
	if err := json.Unmarshal(prepared, &exported); err != nil {
		t.Fatal(err)
	}
	nodes := exported["nodes"].([]any)
	for index, credentialType := range []string{"gmailOAuth2", "googleSheetsOAuth2Api", "gitlabApi", "gitlabOAuth2Api", "n8nApi", "notionApi", "slackApi", "telegramApi", "discordWebhookApi"} {
		references := nodes[index].(map[string]any)["credentials"].(map[string]any)
		if _, exists := references[credentialType]; !exists {
			t.Errorf("node %d did not get owner-issued %s reference", index, credentialType)
		}
	}
	for _, credentialType := range []string{"gmailOAuth2", "googleSheetsOAuth2Api"} {
		profile, ok := syntheticCredentialProfile(credentialType)
		if !ok {
			t.Fatalf("missing OAuth profile %q", credentialType)
		}
		data, err := profile(testSandboxID, "")
		if err != nil {
			t.Fatal(err)
		}
		tokens, ok := data["oauthTokenData"].(map[string]any)
		if !ok || tokens["access_token"] != "vrooli-synthetic-no-egress" || tokens["refresh_token"] != "vrooli-synthetic-no-egress" {
			t.Fatalf("OAuth profile %q lacks inert owner tokens: %#v", credentialType, data)
		}
	}
	unsupported := strings.Replace(workflow, `"n8nApi"`, `"unapprovedOAuthType"`, 1)
	if _, _, err := prepareSyntheticWorkflow([]byte(unsupported), "workflow-id", testSandboxID, runtimeIDFor(testSandboxID), ""); err == nil {
		t.Fatal("unknown public credential profile was accepted")
	}
}

func TestCredentialSourceValuesCannotReachRunnerOrError(t *testing.T) {
	secret := "client-secret-must-not-be-logged-or-imported"
	workflow := `{"name":"unsafe","nodes":[{"name":"GitHub","type":"n8n-nodes-base.github","credentials":{"githubApi":{"id":"source-id","name":"source","data":{"accessToken":"` + secret + `"}}}}],"connections":{}}`
	runner := &fakeRunner{}
	owner := &Owner{Runner: runner}
	_, err := owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{OperationID: uuid.MustParse(workflowOperationID), JSON: []byte(workflow)})
	if err == nil || strings.Contains(err.Error(), secret) || len(runner.calls) != 0 {
		t.Fatalf("credential source data was accepted or surfaced: err=%v calls=%#v", err, runner.calls)
	}
}

func TestImportSyntheticCredentialStandInsUsesPinnedCLIAndCleansTmpfs(t *testing.T) {
	workflow := `{"name":"with GitHub stand-in","nodes":[{"name":"GitHub","type":"n8n-nodes-base.github","credentials":{"githubApi":{"id":"client-export-id","name":"Client GitHub"}}}],"connections":{}}`
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	credentialJSON := []byte(nil)
	workflowJSON := []byte(nil)
	runner.inputCall = func(_ context.Context, input []byte, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, ".vrooli-credentials-"):
			credentialJSON = append([]byte(nil), input...)
		case strings.Contains(joined, ".vrooli-workflow-"):
			workflowJSON = append([]byte(nil), input...)
		default:
			return nil, fmt.Errorf("unexpected staged path: %s", joined)
		}
		if strings.Contains(string(input), "Client GitHub") || strings.Contains(string(input), "client-export-id") {
			return nil, fmt.Errorf("source credential identity was staged")
		}
		return nil, nil
	}
	runner.call = func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "n8n import:credentials"):
			return []byte("Successfully imported 1 credential."), nil
		case strings.Contains(joined, "n8n import:workflow"):
			return []byte("Successfully imported 1 workflow."), nil
		case strings.Contains(joined, " rm -f -- /tmp/.vrooli-"):
			return nil, nil
		default:
			return baseCall(context.Background(), args...)
		}
	}
	owner := &Owner{Runner: runner}
	receipt, err := owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{OperationID: uuid.MustParse(workflowOperationID), JSON: []byte(workflow)})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.CredentialCount != 1 || receipt.Status != "imported-inactive" || receipt.InputRetained {
		t.Fatalf("unexpected import receipt: %#v", receipt)
	}
	for _, payload := range [][]byte{credentialJSON, workflowJSON} {
		if len(payload) == 0 || strings.Contains(string(payload), "client-export-id") || strings.Contains(string(payload), "Client GitHub") {
			t.Fatalf("source credential identity reached staged JSON: %s", payload)
		}
	}
	if !strings.Contains(string(credentialJSON), "vrooli-synthetic-no-egress") {
		t.Fatalf("synthetic credential payload is missing inert stand-in value: %s", credentialJSON)
	}
	if !strings.Contains(string(workflowJSON), "Vrooli synthetic githubApi") {
		t.Fatalf("workflow credential ref was not mapped to owner-issued ID: %s", workflowJSON)
	}
	credentialImport, workflowImport, cleanupCount := false, false, 0
	for _, call := range runner.calls {
		joined := strings.Join(call, " ")
		credentialImport = credentialImport || strings.Contains(joined, "n8n import:credentials --input=/tmp/.vrooli-credentials-")
		workflowImport = workflowImport || strings.Contains(joined, "n8n import:workflow --input=/tmp/.vrooli-workflow-")
		if strings.Contains(joined, "rm -f -- /tmp/.vrooli-") {
			cleanupCount++
		}
		if strings.Contains(joined, "Client GitHub") || strings.Contains(joined, "client-export-id") {
			t.Fatalf("source credential identity reached command/log arguments: %s", joined)
		}
	}
	if !credentialImport || !workflowImport || cleanupCount != 2 {
		t.Fatalf("missing import or tmpfs cleanup command: credential=%t workflow=%t cleanup=%d calls=%#v", credentialImport, workflowImport, cleanupCount, runner.calls)
	}
}

func TestPostgresStandInRequiresOwnedAttachedCompanionBeforeStaging(t *testing.T) {
	workflow := `{"name":"Postgres","nodes":[{"name":"Postgres","type":"n8n-nodes-base.postgres","credentials":{"postgres":{"id":"source-db-id","name":"Client database"}}}],"connections":{}}`
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	owner := &Owner{Runner: runner}
	_, err := owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{
		OperationID: uuid.MustParse(workflowOperationID), JSON: []byte(workflow), PostgresCompanionRuntimeID: "sandbox.postgres",
	})
	if err == nil {
		t.Fatal("Postgres stand-in imported without proving its declared companion attachment")
	}
	if len(runner.stdin) != 0 {
		t.Fatalf("credential data staged before attached companion proof: %#v", runner.stdin)
	}
	for _, call := range runner.calls {
		if strings.Contains(strings.Join(call, " "), "n8n import:") {
			t.Fatalf("credential import ran without attached companion: %#v", runner.calls)
		}
	}
}

func TestCredentialImportFailureCleansInputsAndPreventsWorkflowImport(t *testing.T) {
	workflow := `{"name":"GitHub","nodes":[{"name":"GitHub","type":"n8n-nodes-base.github","credentials":{"githubApi":{"id":"source-id","name":"Source"}}}],"connections":{}}`
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	runner.inputCall = func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), ".vrooli-credentials-") {
			return nil, nil
		}
		return nil, fmt.Errorf("unexpected staged path: %s", strings.Join(args, " "))
	}
	runner.call = func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "n8n import:credentials") {
			return []byte("Skipped 1 credential blocked by policy"), nil
		}
		if strings.Contains(joined, " rm -f -- /tmp/.vrooli-credentials-") {
			return nil, nil
		}
		if strings.Contains(joined, " rm -f -- /tmp/.vrooli-workflow-") {
			return nil, nil
		}
		return baseCall(context.Background(), args...)
	}
	owner := &Owner{Runner: runner}
	receipt, err := owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{OperationID: uuid.MustParse(workflowOperationID), JSON: []byte(workflow)})
	if err == nil || receipt.Status != "credential-import-failed" {
		t.Fatalf("policy-skipped credentials were reported as successful: receipt=%#v err=%v", receipt, err)
	}
	for _, call := range runner.calls {
		if strings.Contains(strings.Join(call, " "), "n8n import:workflow") {
			t.Fatalf("workflow import proceeded after credentials were skipped: %#v", runner.calls)
		}
	}
}
