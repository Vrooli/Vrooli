package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRejectedPreferencesPreserveWorkingSettingsAndRevision(t *testing.T) {
	_, mux := fixture(t)
	const working = `{
   "limit":"10","outside":["river"],"families":{"team":{"ids":["river"],"n":"Team","bg":{"a":"#fff","b":"#ccc"}}},
   "activity":{"run":[],"done":[["Created","Today","river"]],"need":[]},
   "customTypes":{"c-cover":["Cover","plus",[["cover.png",512,"Cover",{"round":0}]],1]},
   "future":{"flag":true}
 }`
	request(t, mux, "PUT", "/settings", working, 200)
	before := request(t, mux, "GET", "", "", 200)
	for _, tc := range []struct{ body, hint string }{
		{`{"outside":{}}`, "outside"},
		{`{"Muted":{"app|name":{}}}`, "muted"},
		{`{"m":{"icon":true}}`, "text values in m"},
		{`{"stop":"false"}`, "stop"},
		{`{"when_app":[]}`, "when_app"},
		{`{"backup":1}`, "backup"},
		{`{"bin":30}`, "bin"},
		{`{"knownApps":["river",null]}`, "knownApps"},
		{`{"disabledTypes":"file"}`, "disabledTypes"},
		{`{"families":{"team":{"ids":"river"}}}`, "ids"},
		{`{"activity":{"done":[null]}}`, "activity.done"},
		{`{"activity":{"need":{}}}`, "activity.need"},
		{`{"customTypes":{"c-cover":["Cover","plus",[null]]}}`, "export"},
		{`{"conflicts":[null]}`, "conflicts"},
		{`{"light":"left"}`, "light"},
		{`{"second":"false"}`, "second"},
		{`{"limit":"-1"}`, "monthly"},
	} {
		assertFailure(t, conditional(mux, "PUT", "/settings", tc.body, "", ""), 400, "invalid_document", tc.hint)
	}
	after := request(t, mux, "GET", "", "", 200)
	require.JSONEq(t, before, after)
	var workspace struct{ Settings json.RawMessage }
	require.NoError(t, json.Unmarshal([]byte(after), &workspace))
	require.JSONEq(t, working, string(workspace.Settings))
}

func TestSnapshotSettingsMeetTheSameContractAsAnEditorSave(t *testing.T) {
	s, _ := fixture(t)
	path := filepath.Join(s.root, "settings.json")
	require.NoError(t, ValidateSnapshot(s.root), "a new library has no settings file")
	require.NoError(t, os.WriteFile(path, []byte(`{"outside":{}}`), 0600))
	require.ErrorContains(t, ValidateSnapshot(s.root), "outside")
	require.NoError(t, os.WriteFile(path, []byte("null"), 0600))
	require.Error(t, ValidateSnapshot(s.root))
	require.NoError(t, os.WriteFile(path, []byte(`{"outside":["river"]}`), 0600))
	require.NoError(t, ValidateSnapshot(s.root))
}
