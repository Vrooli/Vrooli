package regionfeedback

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	domain "ui-health/internal/regionfeedback"
)

type fixedPrincipalProvider struct{ tokens map[string]identity.Principal }

func (p fixedPrincipalProvider) Source() identity.AuthSource {
	return identity.SourceScenarioAuthenticator
}
func (p fixedPrincipalProvider) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	principal, ok := p.tokens[token]
	if !ok {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	}
	return principal, nil
}

const validEvent = `{"schema":"ux-region-feedback/v1","kind":"correction","correction_id":"c-1","origin":{"kind":"served-page","id":"cap-1"},"owner_scenario":"nutrition-planner","corpus":"ex1","storage":"local","private":true,"text":"Increase the spacing.","capture":{"id":"cap-1","build_id":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","route":"/home","state_id":"state-1","data_id":"data-1","fidelity":"captured","viewport":{"width":390,"height":844},"image":{"path":"images/page.png","sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}},"region":{"id":"region-1","node_id":"node-1","label":"Primary action","component":"Button","evidence_id":"evidence-1","crop":{"path":"crops/one.png","sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},"bounds":{"x":0.1,"y":0.2,"width":0.5,"height":0.2}}}`

func TestIntakeUsesSharedSchemaAndReturnsIdempotentReceipt(t *testing.T) {
	schema, err := LoadSharedSchema(filepath.Join("..", "..", "..", "docs", "region-feedback-v1.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	r := mux.NewRouter()
	Module(db, schema).Mount(r)
	send := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, intakePath, strings.NewReader(body)))
		return w
	}
	first := send(validEvent)
	if first.Code != http.StatusAccepted || !strings.Contains(first.Body.String(), `"status":"queued"`) {
		t.Fatalf("first response %d %s", first.Code, first.Body.String())
	}
	var receipt domain.Receipt
	if err := json.Unmarshal(first.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	var correction map[string]any
	if err := json.Unmarshal(receipt.Correction, &correction); err != nil {
		t.Fatal(err)
	}
	storedDigest := sha256.Sum256(receipt.Correction)
	region, _ := correction["region"].(map[string]any)
	if receipt.CorrectionID != "c-1" || receipt.OwnerScenario != "nutrition-planner" || receipt.EventSHA256 != hex.EncodeToString(storedDigest[:]) || correction["text"] != "Increase the spacing." || region["id"] != "region-1" {
		t.Fatalf("queue receipt lost exact owner correction identity: %+v correction=%s", receipt, receipt.Correction)
	}
	second := send(validEvent)
	if second.Code != http.StatusOK || second.Body.String() != first.Body.String() {
		t.Fatalf("replay response %d %s", second.Code, second.Body.String())
	}
	bad := strings.TrimSuffix(validEvent, "}") + `,"unexpected":"must be rejected"}`
	if got := send(bad); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", got.Code)
	}
	pathEscape := strings.Replace(validEvent, `"images/page.png"`, `"https://example.test/image.png"`, 1)
	if got := send(pathEscape); got.Code != http.StatusBadRequest {
		t.Fatalf("external evidence path status = %d", got.Code)
	}
	pathAlias := strings.Replace(validEvent, `"images/page.png"`, `"images/../page.png"`, 1)
	if got := send(pathAlias); got.Code != http.StatusBadRequest {
		t.Fatalf("non-normalized evidence path status = %d", got.Code)
	}
	originMismatch := strings.Replace(validEvent, `"origin":{"kind":"served-page","id":"cap-1"}`, `"origin":{"kind":"served-page","id":"other-capture"}`, 1)
	if got := send(originMismatch); got.Code != http.StatusBadRequest {
		t.Fatalf("served-page origin mismatch status = %d", got.Code)
	}
	outsideCapture := strings.Replace(validEvent, `"width":0.5,"height":0.2`, `"width":0.95,"height":0.2`, 1)
	if got := send(outsideCapture); got.Code != http.StatusBadRequest {
		t.Fatalf("region bounds outside capture status = %d", got.Code)
	}
	blankText := strings.Replace(validEvent, `"text":"Increase the spacing."`, `"text":"   "`, 1)
	if got := send(blankText); got.Code != http.StatusBadRequest {
		t.Fatalf("blank correction text status = %d", got.Code)
	}
	blankLabel := strings.Replace(validEvent, `"label":"Primary action"`, `"label":"   "`, 1)
	if got := send(blankLabel); got.Code != http.StatusBadRequest {
		t.Fatalf("blank region label status = %d", got.Code)
	}
	packetEvent := strings.Replace(validEvent, `"correction_id":"c-1"`, `"correction_id":"c-2"`, 1)
	packetEvent = strings.Replace(packetEvent, `"origin":{"kind":"served-page","id":"cap-1"}`, `"origin":{"kind":"hub-packet","id":"ask-1","attachment":"capture-bundle"}`, 1)
	packetResponse := send(packetEvent)
	if packetResponse.Code != http.StatusAccepted {
		t.Fatalf("packet-origin status = %d %s", packetResponse.Code, packetResponse.Body.String())
	}
	var packetReceipt domain.Receipt
	if err := json.Unmarshal(packetResponse.Body.Bytes(), &packetReceipt); err != nil {
		t.Fatal(err)
	}
	var packetCorrection map[string]any
	if err := json.Unmarshal(packetReceipt.Correction, &packetCorrection); err != nil {
		t.Fatal(err)
	}
	origin, _ := packetCorrection["origin"].(map[string]any)
	if packetCorrection["correction_id"] != "c-2" || packetCorrection["text"] != "Increase the spacing." || origin["kind"] != "hub-packet" || origin["id"] != "ask-1" || origin["attachment"] != "capture-bundle" {
		t.Fatalf("packet-origin receipt lost exact packet binding: %s", packetReceipt.Correction)
	}
	var queued string
	if err := db.QueryRow(`SELECT event_json FROM ux_region_feedback_owner_queue WHERE correction_id = 'c-2'`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queued, `"id":"ask-1"`) || !strings.Contains(queued, `"attachment":"capture-bundle"`) {
		t.Fatalf("packet origin was not retained: %s", queued)
	}
	duplicate := strings.Replace(validEvent, `"kind":"correction"`, `"kind":"correction","kind":"proposal"`, 1)
	if got := send(duplicate); got.Code != http.StatusBadRequest {
		t.Fatalf("duplicate key status = %d", got.Code)
	}
	conflict := strings.Replace(validEvent, "Increase the spacing.", "Change the spacing.", 1)
	if got := send(conflict); got.Code != http.StatusConflict {
		t.Fatalf("id conflict status = %d", got.Code)
	}
}

func TestExactOwnerReadAndAckRequireOwnerScopeAndPreserveEventProvenance(t *testing.T) {
	schema, err := LoadSharedSchema(filepath.Join("..", "..", "..", "docs", "region-feedback-v1.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(db, schema).Mount(router)
	ownerRead := identity.Principal{Kind: identity.ActorAgent, Subject: "nutrition-planner-run-7", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: []string{"nutrition-planner:read"}}
	ownerWrite := identity.Principal{Kind: identity.ActorAgent, Subject: "nutrition-planner-run-7", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: []string{"nutrition-planner:write"}}
	otherWrite := identity.Principal{Kind: identity.ActorAgent, Subject: "nutrition-planner-run-8", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: []string{"nutrition-planner:read", "nutrition-planner:write"}}
	wrongOwner := identity.Principal{Kind: identity.ActorAgent, Subject: "another-run", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: []string{"notification-hub:read", "notification-hub:write"}}
	wrongOwnerAndScope := identity.Principal{Kind: identity.ActorAgent, Subject: "cross-owner-run", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: []string{"nutrition-planner:read", "notification-hub:read"}}
	protected := authn.Middleware(authn.Config{Providers: []authn.Provider{fixedPrincipalProvider{tokens: map[string]identity.Principal{"read": ownerRead, "write": ownerWrite, "other": otherWrite, "wrong": wrongOwner, "wrong-object": wrongOwnerAndScope}}}})(router)
	request := func(method, token, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		protected.ServeHTTP(w, req)
		return w
	}
	if got := request(http.MethodPost, "", intakePath, validEvent); got.Code != http.StatusAccepted {
		t.Fatalf("intake %d %s", got.Code, got.Body.String())
	}
	secondEvent := strings.Replace(validEvent, `"correction_id":"c-1"`, `"correction_id":"c-2"`, 1)
	secondEvent = strings.Replace(secondEvent, "Increase the spacing.", "Move the action closer to the thumb.", 1)
	if got := request(http.MethodPost, "", intakePath, secondEvent); got.Code != http.StatusAccepted {
		t.Fatalf("second intake %d %s", got.Code, got.Body.String())
	}
	ownerPath := intakePath + "/owners/nutrition-planner/corrections/c-1"
	readPath := ownerPath + "/read"
	ackPath := ownerPath + "/ack"
	if got := request(http.MethodPost, "", readPath, ""); got.Code != http.StatusUnauthorized || strings.Contains(got.Body.String(), "Increase the spacing.") {
		t.Fatalf("anonymous read status=%d", got.Code)
	}
	if got := request(http.MethodPost, "wrong", readPath, ""); got.Code != http.StatusForbidden || strings.Contains(got.Body.String(), "Increase the spacing.") {
		t.Fatalf("wrong owner scope status=%d", got.Code)
	}
	if got := request(http.MethodPost, "wrong-object", intakePath+"/owners/notification-hub/corrections/c-1/read", ""); got.Code != http.StatusNotFound || strings.Contains(got.Body.String(), "Increase the spacing.") {
		t.Fatalf("wrong owner object status=%d body=%s", got.Code, got.Body.String())
	}
	if got := request(http.MethodPost, "write", ackPath, `{"event_sha256":"`+strings.Repeat("a", 64)+`"}`); got.Code != http.StatusConflict {
		t.Fatalf("ack before read status=%d body=%s", got.Code, got.Body.String())
	}
	read := request(http.MethodPost, "read", readPath, "")
	if read.Code != http.StatusOK {
		t.Fatalf("owner read %d %s", read.Code, read.Body.String())
	}
	var readReceipt domain.OwnerReceipt
	if err := json.Unmarshal(read.Body.Bytes(), &readReceipt); err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(readReceipt.Correction, &event); err != nil {
		t.Fatal(err)
	}
	region, _ := event["region"].(map[string]any)
	capture, _ := event["capture"].(map[string]any)
	origin, _ := event["origin"].(map[string]any)
	image, _ := capture["image"].(map[string]any)
	crop, _ := region["crop"].(map[string]any)
	if readReceipt.Status != "read" || readReceipt.ReadBy != ownerRead.Subject || readReceipt.QueuedAt == "" || readReceipt.AgeSeconds < 0 || readReceipt.CorrectionID != "c-1" || readReceipt.OwnerScenario != "nutrition-planner" || readReceipt.EventSHA256 == "" || event["schema"] != "ux-region-feedback/v1" || event["text"] != "Increase the spacing." || event["corpus"] != "ex1" || event["storage"] != "local" || event["private"] != true || origin["kind"] != "served-page" || origin["id"] != "cap-1" || region["id"] != "region-1" || region["node_id"] != "node-1" || region["evidence_id"] != "evidence-1" || region["component"] != "Button" || crop["path"] != "crops/one.png" || crop["sha256"] != strings.Repeat("b", 64) || capture["build_id"] != "sha256:"+strings.Repeat("a", 64) || capture["route"] != "/home" || capture["state_id"] != "state-1" || capture["data_id"] != "data-1" || capture["fidelity"] != "captured" || image["path"] != "images/page.png" || image["sha256"] != strings.Repeat("c", 64) {
		t.Fatalf("exact correction or provenance lost on owner read: %+v correction=%s", readReceipt, readReceipt.Correction)
	}
	firstPage := request(http.MethodGet, "read", intakePath+"/owners/nutrition-planner/corrections?limit=1", "")
	if firstPage.Code != http.StatusOK {
		t.Fatalf("owner inbox %d %s", firstPage.Code, firstPage.Body.String())
	}
	var page domain.OwnerCorrectionPage
	if err := json.Unmarshal(firstPage.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Corrections) != 1 || page.Corrections[0].CorrectionID != "c-1" || page.NextCursor == "" {
		t.Fatalf("first owner page = %+v", page)
	}
	secondPage := request(http.MethodGet, "read", intakePath+"/owners/nutrition-planner/corrections?limit=1&cursor="+page.NextCursor, "")
	if secondPage.Code != http.StatusOK {
		t.Fatalf("owner inbox next page %d %s", secondPage.Code, secondPage.Body.String())
	}
	var nextPage domain.OwnerCorrectionPage
	if err := json.Unmarshal(secondPage.Body.Bytes(), &nextPage); err != nil {
		t.Fatal(err)
	}
	var secondCorrection map[string]any
	if len(nextPage.Corrections) == 1 {
		_ = json.Unmarshal(nextPage.Corrections[0].Correction, &secondCorrection)
	}
	if len(nextPage.Corrections) != 1 || nextPage.Corrections[0].CorrectionID != "c-2" || nextPage.NextCursor != "" || secondCorrection["text"] != "Move the action closer to the thumb." {
		t.Fatalf("second owner page = %+v", nextPage)
	}
	if got := request(http.MethodPost, "other", ackPath, `{"event_sha256":"`+readReceipt.EventSHA256+`"}`); got.Code != http.StatusConflict {
		t.Fatalf("ack by unread actor status=%d %s", got.Code, got.Body.String())
	}
	if got := request(http.MethodPost, "write", ackPath, `{"event_sha256":"`+strings.Repeat("f", 64)+`"}`); got.Code != http.StatusConflict {
		t.Fatalf("wrong digest status=%d %s", got.Code, got.Body.String())
	}
	body := `{"event_sha256":"` + readReceipt.EventSHA256 + `"}`
	ack := request(http.MethodPost, "write", ackPath, body)
	if ack.Code != http.StatusOK {
		t.Fatalf("owner ack %d %s", ack.Code, ack.Body.String())
	}
	var ackReceipt domain.OwnerReceipt
	if err := json.Unmarshal(ack.Body.Bytes(), &ackReceipt); err != nil {
		t.Fatal(err)
	}
	if ackReceipt.Status != "acknowledged" || ackReceipt.AcknowledgedBy != ownerWrite.Subject || ackReceipt.EventSHA256 != readReceipt.EventSHA256 || string(ackReceipt.Correction) != string(readReceipt.Correction) {
		t.Fatalf("ack receipt changed correction provenance: %+v", ackReceipt)
	}
	otherRead := request(http.MethodPost, "other", readPath, "")
	var otherReceipt domain.OwnerReceipt
	if otherRead.Code != http.StatusOK || json.Unmarshal(otherRead.Body.Bytes(), &otherReceipt) != nil || otherReceipt.Status != "acknowledged" || otherReceipt.AcknowledgedBy != ownerWrite.Subject {
		t.Fatalf("later owner read must surface the single existing acknowledgment: %d %s", otherRead.Code, otherRead.Body.String())
	}
	if got := request(http.MethodPost, "other", ackPath, body); got.Code != http.StatusConflict || strings.Contains(got.Body.String(), "Increase the spacing.") {
		t.Fatalf("second actor cannot create another acknowledgment: %d %s", got.Code, got.Body.String())
	}
	replay := request(http.MethodPost, "write", ackPath, body)
	if replay.Code != http.StatusOK || replay.Body.String() != ack.Body.String() {
		t.Fatalf("ack replay %d %s; want %s", replay.Code, replay.Body.String(), ack.Body.String())
	}
	readAfterAck := request(http.MethodPost, "read", readPath, "")
	if readAfterAck.Code != http.StatusOK || !strings.Contains(readAfterAck.Body.String(), `"status":"acknowledged"`) {
		t.Fatalf("readback after ack %d %s", readAfterAck.Code, readAfterAck.Body.String())
	}
}
