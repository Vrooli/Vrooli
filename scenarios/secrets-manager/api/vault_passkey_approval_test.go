package main

import "testing"

func (f *passkeyFixture) askForApproval() accessRequest {
	f.t.Helper()
	item := seedAskingItem(f.t, f.dbManager)
	req, err := f.dbManager.createAccessRequest(f.t.Context(), "local", "worker", createAccessRequestInput{ItemID: item.ID, Operation: "use", Reason: "Synthetic review"})
	if err != nil {
		f.t.Fatal(err)
	}
	return req
}

func approvalFields(req accessRequest) map[string]any {
	return map[string]any{"operation": approvalAssuranceOperation(req.ID) + ":once", "request_digest": req.RequestDigest}
}

func (f *passkeyFixture) signedApproval(req accessRequest, uv bool) map[string]any {
	f.t.Helper()
	start := f.request(passkeyLocal, "/approval/start", f.owner, approvalFields(req), 200)
	finish := f.response(start, passkeyLocal, false, uv, 1)
	for key, value := range approvalFields(req) {
		finish[key] = value
	}
	return finish
}

// [REQ:SEC-JOB-001]
func TestPrivatePasskeyApprovalBoundToOneDecision(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll()
	req := f.askForApproval()
	other := f.askForApproval()
	finish := f.signedApproval(req, true)
	proof := f.request(passkeyLocal, "/approval/finish", f.owner, finish, 201)
	if proof["operation"] != finish["operation"] || proof["owner_token"] != nil || proof["expires_at"] == nil {
		t.Fatal("unexpected proof shape")
	}
	f.request(passkeyLocal, "/approval/finish", f.owner, finish, 403)
	token := proof["assurance_token"].(string)
	if f.dbManager.consumeAssurance(t.Context(), "local", "local-owner", "reveal:"+req.ItemID, req.RequestDigest, token) == nil {
		t.Fatal("approval allowed another action")
	}
	owner := map[string]string{"Authorization": f.owner}
	decide := func(r accessRequest, duration string, status int) {
		t.Helper()
		body := map[string]string{"duration": duration, "request_digest": r.RequestDigest, "assurance_token": token}
		f.call("POST", "/access-requests/"+r.ID+"/approve", owner, body, status)
	}
	decide(other, "once", 428)
	decide(req, "job", 428)
	decide(req, "once", 200)
	decide(req, "once", 428)
	decided, err := f.dbManager.getAccessRequest(t.Context(), "local", req.ID)
	if err != nil || decided.Status != "approved" || len(decided.GrantIDs) != 1 {
		t.Fatal("expected one approved place")
	}
}

// [REQ:SEC-JOB-001]
func TestPrivatePasskeyApprovalRejectsSubstitution(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll()
	req := f.askForApproval()
	other := f.askForApproval()
	second, _ := f.unlock(fixturePassphrase, nil)
	f.request(passkeyLocal, "/approval/start", "", approvalFields(req), 403)
	f.request(passkeyLocal, "/approval/start", f.owner, map[string]string{"operation": "reveal:" + req.ItemID, "request_digest": req.RequestDigest}, 403)
	f.request(passkeyLocal, "/approval/start", f.owner, map[string]string{"operation": approvalAssuranceOperation(req.ID), "request_digest": "changed"}, 409)
	f.request(passkeyLocal, "/approval/finish", f.owner, f.signedApproval(req, false), 403)
	f.request(passkeyLocal, "/approval/finish", second["Authorization"], f.signedApproval(req, true), 403)
	f.request(passkeyEdge, "/approval/finish", f.owner, f.signedApproval(req, true), 403)
	f.request(passkeyLocal, "/unlock/finish", "", f.signedApproval(req, true), 403)
	f.request(passkeyLocal, "/enroll/finish", f.owner, f.signedApproval(req, true), 403)
	for _, change := range []map[string]any{
		{"operation": approvalAssuranceOperation(req.ID) + ":always"},
		{"request_digest": other.RequestDigest},
		approvalFields(other),
	} {
		finish := f.signedApproval(req, true)
		for k, v := range change {
			finish[k] = v
		}
		f.request(passkeyLocal, "/approval/finish", f.owner, finish, 403)
	}
	unlock := f.request(passkeyLocal, "/unlock/start", "", map[string]string{}, 200)
	finish := f.response(unlock, passkeyLocal, false, true, 1)
	for k, v := range approvalFields(req) {
		finish[k] = v
	}
	f.request(passkeyLocal, "/approval/finish", f.owner, finish, 403)
	stale := f.signedApproval(req, true)
	f.call("POST", "/access-requests/"+req.ID+"/deny", map[string]string{"Authorization": f.owner}, map[string]string{"request_digest": req.RequestDigest}, 200)
	f.request(passkeyLocal, "/approval/finish", f.owner, stale, 409)
	var count int
	if err := f.dbManager.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM pm_assurance_tokens`).Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid assertion created proof")
	}
}

// [REQ:SEC-JOB-001]
func TestPrivatePasskeyAccountCreationChoice(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll()
	req, err := f.dbManager.createAccessRequest(t.Context(), "local", "worker", createAccessRequestInput{Kind: "missing_login", Origin: "https://service.example.test", Username: "test-user", Reason: "Create an invented account"})
	if err != nil {
		t.Fatal(err)
	}
	intent := approvalFields(req)
	intent["operation"] = approvalAssuranceOperation(req.ID) + ":once:new_account"
	start := f.request(passkeyLocal, "/approval/start", f.owner, intent, 200)
	finish := f.response(start, passkeyLocal, false, true, 1)
	for k, v := range intent {
		finish[k] = v
	}
	proof := f.request(passkeyLocal, "/approval/finish", f.owner, finish, 201)
	token := proof["assurance_token"].(string)
	consume := func(op string) error {
		return f.dbManager.consumeAssurance(t.Context(), "local", "local-owner", op, req.RequestDigest, token)
	}
	if consume(approvalAssuranceOperation(req.ID)+":once") == nil {
		t.Fatal("proof crossed account choice")
	}
	if err := consume(intent["operation"].(string)); err != nil {
		t.Fatal(err)
	}
}
