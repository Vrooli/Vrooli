package domains

import (
	"bytes"
	"net/url"
	"reflect"
	"testing"
)

type recordedDesk struct {
	method, path string
	headers      map[string]string
	body         any
}

func (c *recordedDesk) RequestWithHeaders(method, path string, _ url.Values, body any, headers map[string]string) ([]byte, error) {
	c.method, c.path, c.headers, c.body = method, path, headers, body
	return []byte("{\n\"status\":\"available\"}"), nil
}
func TestDeskAcceptUsesExactPreview(t *testing.T) {
	c := new(recordedDesk)
	var out bytes.Buffer
	if err := deskCommand(c, []string{"accept", "--request", "r", "--generation", "12", "--token", "receipt", "--select", "first,last", "--version", "2", "--key", "click"}, &out); err != nil {
		t.Fatal(err)
	}
	if c.method != "POST" || c.path != "/studio/requests/r/decisions" || !reflect.DeepEqual(c.headers, map[string]string{"If-Match": `"12"`, "Idempotency-Key": "click"}) || !reflect.DeepEqual(c.body, map[string]any{"action": "apply", "token": "receipt", "selected": []string{"first", "last"}, "version": 2}) {
		t.Fatalf("wrong acceptance: %+v", c)
	}
	if out.String() != "{\"status\":\"available\"}\n" {
		t.Fatal(out.String())
	}
}
func TestDeskRefusesUnsafeOperationsBeforeSending(t *testing.T) {
	for _, args := range [][]string{
		{"accept", "--request", "r", "--key", "a", "--generation", "1"},
		{"accept", "--request", "r", "--key", "a", "--generation", "1", "--token", "t", "--select", ""},
		{"restore", "--piece", "p", "--revision", "v", "--key", "a"},
		{"open", "--piece", ".."},
		{"feedback", "--piece", "p", "--generation", "1", "--message", "tighten"},
		{"list", "--message", "unexpected"},
	} {
		if deskCommand(nil, args, new(bytes.Buffer)) == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
