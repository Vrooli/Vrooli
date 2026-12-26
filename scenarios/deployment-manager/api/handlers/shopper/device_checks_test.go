package shopper

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/testutil"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
)

func TestDeviceCheckHandoff(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(shopper.Schema() + `
 CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT);
 INSERT INTO profiles VALUES('p','clock'),('other','clock'),('alien','calendar');`)
	require.NoError(t, err)
	router := mux.NewRouter()
	New(shopper.New(db, nil), nil).RegisterRoutes(router)
	owner := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "private-owner", Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	tester := owner
	tester.Subject = "private-tester"
	reader := tester
	reader.Scopes = []string{authz.ReadCapability}
	agent := tester
	agent.Kind = identity.ActorAgent
	fallback := tester
	fallback.Source = identity.SourceUIFailOpen
	anon := identity.Principal{}
	call := func(actor identity.Principal, path, body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "/api/v1/shopper/device-checks"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(identity.WithPrincipal(req.Context(), actor))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		require.NotContains(t, rec.Body.String(), "private-")
		return rec.Body.String()
	}
	const q = "?app=clock&profile=p&shop=ios"
	open := fmt.Sprintf(`{"app":"clock","profile":"p","shop":"ios","version":"2","digest":"%s","channel":"testflight"}`, strings.Repeat("A", 64))
	call(anon, q, "", 403)
	for _, actor := range []identity.Principal{anon, reader, agent, fallback} {
		call(actor, "", open, 403)
	}
	call(owner, "", strings.Replace(open, `"p"`, `"alien"`, 1), 404)
	call(owner, "", strings.Replace(open, "testflight", "play_test", 1), 400)
	call(owner, "", strings.Replace(open, "AA", "zz", 1), 400)
	call(owner, "", open+open, 400)
	var first, second shopper.DeviceCheck
	require.NoError(t, json.Unmarshal([]byte(call(owner, "", open, 200)), &first))
	require.False(t, first.CanReport)
	require.NotEmpty(t, first.ID)
	require.Equal(t, strings.Repeat("a", 64), first.Digest)
	require.NoError(t, json.Unmarshal([]byte(call(owner, "", open, 200)), &second))
	require.NotEqual(t, first.ID, second.ID)
	var history []shopper.DeviceCheck
	require.NoError(t, json.Unmarshal([]byte(call(tester, q, "", 200)), &history))
	require.Len(t, history, 2)
	require.Equal(t, second.ID, history[0].ID)
	require.True(t, history[1].CanReport)
	exact := q + "&id=" + first.ID
	require.Contains(t, call(reader, exact, "", 200), `"can_report":false`)
	require.NotContains(t, call(tester, exact, "", 200), second.ID)
	for _, path := range []string{q + "&id=missing", strings.Replace(exact, "ios", "play", 1), strings.Replace(exact, "=p", "=other", 1), strings.Replace(exact, "clock", "calendar", 1)} {
		require.JSONEq(t, "[]", call(tester, path, "", 200))
	}
	report := fmt.Sprintf(`{"id":"%s","app":"clock","profile":"p","shop":"ios","name":"Jo","system":"iOS 18","install":"passed","launch":"passed","access":"passed","update":"failed","retained":"unchecked","previous_version":"1"}`, first.ID)
	for _, actor := range []identity.Principal{anon, reader, agent, fallback, owner} {
		call(actor, "/report", report, 403)
	}
	call(tester, "/report", strings.Replace(report, `"p"`, `"other"`, 1), 404)
	for _, bad := range []string{strings.Replace(report, `"1"`, `""`, 1), strings.Replace(report, `"1"`, `"2"`, 1), strings.Replace(report, "passed", "maybe", 1), strings.Replace(report, "Jo", " ", 1), strings.Replace(report, "{", `{"reporter":"Jo",`, 1), strings.Replace(report, "unchecked", "passed", 1), strings.Replace(report, "failed", "unchecked", 1)} {
		call(tester, "/report", bad, 400)
	}
	call(tester, "/report", strings.Replace(report, "{", `{"clean_start":"unchecked",`, 1), 400)
	saved := call(tester, "/report", report, 200)
	require.Contains(t, saved, `"update":"failed"`)
	require.Contains(t, saved, `"reported_at"`)
	call(tester, "/report", strings.Replace(report, "failed", "passed", 1), 409)
	require.JSONEq(t, "["+saved+"]", call(owner, exact, "", 200))
	var creator, reporter string
	require.NoError(t, db.QueryRow("SELECT creator, reporter FROM shopper_device_checks WHERE id=?", first.ID).Scan(&creator, &reporter))
	require.Equal(t, owner.Subject, creator)
	require.Equal(t, tester.Subject, reporter)
	var walks int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM shopper_walks").Scan(&walks))
	require.Zero(t, walks)
}

func TestDeviceCheckUpgradeAndPlayInstall(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	_, err := db.Exec(shopper.Schema() + `
 INSERT INTO shopper_boots VALUES('prior-boot');
 DROP TABLE shopper_device_rechecks;
 DROP TABLE shopper_device_checks;
 CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT);
 INSERT INTO profiles VALUES('p','clock');`)
	require.NoError(t, err)
	require.NoError(t, coredb.EnsureSchemas(ctx, db, coredb.SchemaProviderFunc(shopper.Schema)))
	var boot string
	require.NoError(t, db.QueryRow("SELECT id FROM shopper_boots").Scan(&boot))
	require.Equal(t, "prior-boot", boot)
	service := shopper.New(db, nil)
	scope := shopper.DeviceScope{App: "clock", Profile: "p", Shop: "play"}
	c, err := service.OpenDeviceCheck(ctx, shopper.DeviceRequest{DeviceScope: scope, Version: "2", Channel: "google_play", Digest: strings.Repeat("a", 64)}, "publisher")
	require.NoError(t, err)
	result, err := service.ReportDeviceCheck(ctx, shopper.DeviceSubmission{ID: c.ID, DeviceScope: scope, DeviceObservations: shopper.DeviceObservations{Name: "Alex", System: "Android 15", Install: "passed", Launch: "passed", Access: "passed", Update: "unchecked", Retained: "unchecked"}}, "tester")
	require.NoError(t, err)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(data), "previous_version")
}

func TestLinuxDeviceReport(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(shopper.Schema() + `
 CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT);
 INSERT INTO profiles VALUES('p','clock');`)
	require.NoError(t, err)
	service := shopper.New(db, nil)
	scope := shopper.DeviceScope{App: "clock", Profile: "p", Shop: "linux"}
	d := shopper.DeviceRequest{DeviceScope: scope, Version: "2", Channel: "developer_id", Digest: strings.Repeat("a", 64)}
	_, err = service.OpenDeviceCheck(t.Context(), d, "owner")
	require.ErrorIs(t, err, shopper.ErrDeviceInput)
	d.Channel = "linux_download"
	c, err := service.OpenDeviceCheck(t.Context(), d, "owner")
	require.NoError(t, err)
	router := mux.NewRouter()
	New(service, nil).RegisterRoutes(router)
	report := func(fields string, status int) string {
		t.Helper()
		body := fmt.Sprintf(`{"id":"%s","app":"clock","profile":"p","shop":"linux","name":"Jo","system":"Debian","install":"passed","launch":"passed","access":"passed","update":"unchecked","retained":"unchecked"%s}`, c.ID, fields)
		req := httptest.NewRequest("POST", "/api/v1/shopper/device-checks/report", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "tester", Scopes: []string{authz.WriteCapability}}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	const fields = `,"clean_start":"passed","identity":"failed","integrity":"unchecked","no_warning":"failed","unattended":"passed"`
	report("", 400)
	for _, field := range strings.Split(fields[1:], ",") {
		report(strings.Replace(fields, ","+field, "", 1), 400)
	}
	report(strings.Replace(fields, "passed", "other", 1), 400)
	saved := report(fields, 200)
	checks, err := service.DeviceChecks(t.Context(), scope, c.ID, "owner")
	require.NoError(t, err)
	require.Len(t, checks, 1)
	require.Equal(t, "failed", checks[0].Report.NoWarning)
	data, err := json.Marshal(checks[0])
	require.NoError(t, err)
	require.JSONEq(t, saved, string(data))
}
