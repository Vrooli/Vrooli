package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestWorkspaceRevision(t *testing.T) {
	url := newTestEnv(t).server.URL + "/api/v1/workspace"
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{}`, 400},
		{`{"key":"cut-a","revision":0,"value":{"beats":["intro"]}}`, 200},
		{`{"key":"cut-a","revision":0,"value":{}}`, 409},
		{`{"key":"cut-a","revision":1,"value":{"beats":["hook"]}}`, 200},
		{`{"key":"cut-a","revision":1,"value":{}}`, 409},
	} {
		req, _ := http.NewRequest("PUT", url, strings.NewReader(tc.body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.code {
			t.Fatalf("%s got %d", tc.body, res.StatusCode)
		}
	}
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got []workspaceRecord
	if json.NewDecoder(res.Body).Decode(&got) != nil || len(got) != 1 || got[0].Revision != 2 || string(got[0].Value) != `{"beats":["hook"]}` {
		t.Fatalf("unexpected workspace %v", got)
	}
}
