package ownership

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
)

func header(name, value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

func without(name string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Del(name) }
}

func both(changes ...func(*http.Request)) func(*http.Request) {
	return func(r *http.Request) {
		for _, change := range changes {
			change(r)
		}
	}
}

// fromPage is a browser that asks through this app's page server.
func fromPage(caller, address string) func(*http.Request) {
	return both(header("X-Forwarded-For", caller), header("X-Forwarded-Host", address), header("Origin", "http://"+address))
}

// directly is a device that asks the API's own port.
func directly(caller, address string) func(*http.Request) {
	return func(r *http.Request) {
		r.RemoteAddr, r.Host = caller, address
		r.Header.Set("Origin", "http://"+address)
	}
}

// A device at home is told from everything that only looks like one. Each row
// is tried with a method that only reads and with the one every call here uses.
func TestWhoIsAtHome(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	name, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ = strings.Cut(name, ".")
	const phone, here = "192.168.1.9", "192.168.1.2:24965"
	for name, c := range map[string]struct {
		change    func(*http.Request)
		get, post bool
	}{
		"a phone":                          {fromPage(phone, here), true, true},
		"a phone, by this computer's name": {fromPage(phone, name+":24965"), true, true},
		"a phone, by its .local name":      {fromPage(phone, strings.ToUpper(name)+".local:24965"), true, true},
		"a phone over IPv6":                {fromPage("fe80::1", "[fd00::2]:24965"), true, true},
		"this computer's network address":  {fromPage("127.0.0.1", here), true, true},
		"a phone at the API's port":        {directly("192.168.1.9:5000", "192.168.1.2:16914"), true, true},
		"a program of another device":      {both(directly("192.168.1.9:5000", "192.168.1.2:16914"), without("Origin")), true, false},
		"a page that is not named":         {both(fromPage(phone, here), without("Origin")), true, false},

		"a foreign name":                         {fromPage(phone, "evil.example:24965"), false, false},
		"a foreign name at the API's port":       {directly("192.168.1.9:5000", "evil.example:16914"), false, false},
		"a foreign name that starts like ours":   {fromPage(phone, name+".evil.example:24965"), false, false},
		"a foreign name shaped like a number":    {fromPage(phone, "192.168.1.2.evil.example:24965"), false, false},
		"a public number":                        {fromPage(phone, "203.0.113.2:24965"), false, false},
		"two names":                              {both(fromPage(phone, here), header("X-Forwarded-Host", here+", evil.example")), false, false},
		"a foreign page":                         {both(fromPage(phone, here), header("Origin", "https://evil.example")), false, false},
		"a foreign page at the API's port":       {both(directly("192.168.1.9:5000", "192.168.1.2:16914"), header("Origin", "https://evil.example")), false, false},
		"a page of another device at home":       {both(fromPage(phone, here), header("Origin", "http://192.168.1.7:24965")), false, false},
		"a page of another app here":             {both(fromPage(phone, here), header("Origin", "http://192.168.1.2:9999")), false, false},
		"a page that hides its name":             {both(fromPage(phone, here), header("Origin", "null")), false, false},
		"a public caller":                        {fromPage("203.0.113.9", here), false, false},
		"a public caller at the API's port":      {directly("203.0.113.9:5000", "192.168.1.2:16914"), false, false},
		"two callers in one header":              {fromPage("192.168.1.9, 203.0.113.9", here), false, false},
		"two callers at home":                    {fromPage("192.168.1.9, 192.168.1.8", here), false, false},
		"two callers in two headers":             {both(fromPage(phone, here), func(r *http.Request) { r.Header.Add("X-Forwarded-For", phone) }), false, false},
		"a caller nobody could name":             {fromPage("unknown", here), false, false},
		"a caller without the name it asked for": {both(fromPage(phone, here), without("X-Forwarded-Host")), false, false},
		"a tunnel":                               {both(fromPage(phone, here), header("Cf-Connecting-Ip", "203.0.113.9")), false, false},
		"a tunnel's visitor":                     {both(fromPage(phone, here), header("Cf-Ray", "8f0")), false, false},
		"a proxy we do not know":                 {both(fromPage(phone, here), header("Forwarded", "for=192.168.1.9")), false, false},
		"another proxy we do not know":           {both(fromPage(phone, here), header("Via", "1.1 proxy")), false, false},
		"a stranger who states a caller at home": {both(fromPage(phone, here), without("Origin"), func(r *http.Request) { r.RemoteAddr = "203.0.113.9:5000" }), false, false},
		"a device that claims to be here":        {both(directly("192.168.1.9:5000", "localhost:16914")), false, false},
		"carried from another computer":          {both(fromPage(phone, here), header(nodestate.CarriedHeader, "1")), false, false},
	} {
		for method, want := range map[string]bool{http.MethodGet: c.get, http.MethodPost: c.post} {
			r := httptest.NewRequest(method, "/", nil)
			r.RemoteAddr, r.Host = "127.0.0.1:43121", "127.0.0.1:16914"
			c.change(r)
			if got := fromHome(r); got != want {
				t.Errorf("%s, %s: at home %v", name, method, got)
			}
		}
	}
}

// Two apps that disagree about who is at home would open one and close the
// other to the same phone.
func TestBothAppsKnowTheSameHome(t *testing.T) {
	const theirs = "../../../../system-monitor/api/internal/server/auth_policy.go"
	if _, err := os.Stat(theirs); errors.Is(err, fs.ErrNotExist) {
		t.Skip("System Monitor is not here")
	}
	ours, other := functions(t, "home.go"), functions(t, theirs)
	for _, name := range []string{"fromHome", "atHome", "namesThisComputerAtHome"} {
		if ours[name] == "" || ours[name] != other[name] {
			t.Errorf("%s differs:\n%s\nSystem Monitor has:\n%s", name, ours[name], other[name])
		}
	}
}

func functions(t *testing.T, path string) map[string]string {
	t.Helper()
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, path, bytes.NewReader(source), parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil {
			out[f.Name.Name] = string(source[set.Position(f.Pos()).Offset:set.Position(f.End()).Offset])
		}
	}
	return out
}
