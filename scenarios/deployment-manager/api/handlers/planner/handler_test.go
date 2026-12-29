package planner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestLatestPublicationIsScopedAndSurvivesInventoryFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE profiles(id text,scenario text);CREATE TABLE published_versions(id int,profile_id text,version text,published_at int);INSERT INTO profiles VALUES('p','web-console'),('q','unknown'); INSERT INTO published_versions VALUES(2,'p','1.2.0',2),(1,'p','1.1.0',1),(3,'q','1.3.0',3)`)
	require.NoError(t, err)
	req := mux.SetURLVars(httptest.NewRequest("GET", "/api/v1/planner/web-console", nil), map[string]string{"app": "web-console"})
	resp := httptest.NewRecorder()
	handle(db, func(app string) (string, error) { require.Equal(t, "web-console", app); return "0.1.0", nil }, func(context.Context) ([]Device, error) {
		return []Device{{ID: "local", Platform: "linux"}}, errors.New("device service unavailable")
	})(resp, req)
	require.Equal(t, 200, resp.Code)
	var p plan
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &p))
	require.Equal(t, "0.1.0", p.Version)
	require.Equal(t, "1.2.0", p.Previous)
	require.False(t, p.HistoryUnavailable)
	require.True(t, p.InventoryUnavailable)
	require.NotEmpty(t, p.Devices)
}
