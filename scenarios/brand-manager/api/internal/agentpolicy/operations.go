package agentpolicy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"reflect"
	"strings"

	"brand-manager/internal/workspace"
)

type operation struct {
	keys    []string
	subject string
	locked  bool
}

func classify(r *http.Request, route string, body []byte) (operation, error) {
	op := operation{keys: []string{read}, subject: route}
	if r.Method == "GET" || r.Method == "HEAD" {
		return op, nil
	}
	op.keys = []string{draft}
	switch {
	case appRoute(route):
		return appOperation(route, body)
	case strings.HasPrefix(route, "/api/v1/workspace/brands/"):
		return workspaceOperation(r, route, body)
	case route == "/api/v1/intake/name" || route == "/api/v1/intake/site":
		op.keys = []string{read}
	case strings.HasPrefix(route, "/vrooli."):
		return rpcOperation(r, route, body)
	}
	return op, nil
}

func appRoute(route string) bool {
	return route == "/api/v1/delivery" || strings.HasPrefix(route, "/api/v1/catalog/") && strings.HasSuffix(route, "/fix")
}

func appOperation(route string, body []byte) (operation, error) {
	op := operation{keys: []string{draft}, subject: route}
	var q struct {
		Preview, Apply, Detach bool
		Scenario, Brand        string
		Version                int
	}
	if json.Unmarshal(body, &q) != nil {
		return op, errors.New("Invalid app request.")
	}
	if route == "/api/v1/delivery" {
		op.subject = fmt.Sprintf("%.128s · %.128s v%d", q.Scenario, q.Brand, q.Version)
		if q.Detach {
			op.subject = fmt.Sprintf("Detach %.128s from %.128s", q.Brand, q.Scenario)
		}
		if q.Preview && !q.Detach {
			op.keys = []string{read}
		} else {
			op.keys = []string{publish}
		}
	} else if q.Apply {
		op.keys = []string{publish}
	} else {
		op.keys = []string{read}
	}
	return op, nil
}

func workspaceOperation(r *http.Request, route string, body []byte) (operation, error) {
	op := operation{keys: []string{draft}, subject: route}
	if r.Method == http.MethodPost && strings.HasSuffix(route, "/review") {
		return op, nil
	}
	old, err := workspace.Current(path.Base(route))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return op, errors.New("Cannot check the saved brand.")
	}
	if r.Method == "DELETE" {
		op.locked = hasLocks(old)
		return op, nil
	}
	var b document
	if json.Unmarshal(body, &b) != nil || b == nil {
		return op, errors.New("Invalid brand document.")
	}
	ver, _ := b["ver"].(float64)
	previous, _ := old["ver"].(float64)
	if ver > previous {
		op.keys = append(op.keys, approve)
	}
	name, _ := b["name"].(string)
	op.subject = fmt.Sprintf("%s · %.150s v%.0f", path.Base(route), name, ver)
	op.locked = lockedChanges(old, b)
	return op, nil
}

func hasLocks(b document) bool {
	locks, _ := b["lock"].(document)
	for _, locked := range locks {
		if locked == true {
			return true
		}
	}
	return false
}
func lockedChanges(old, b document) bool {
	locks, _ := old["lock"].(document)
	after, _ := b["lock"].(document)
	for key, locked := range locks {
		if locked != true {
			continue
		}
		if after[key] != true {
			return true
		}
		if key == "colours" {
			key = "cols"
		}
		if !reflect.DeepEqual(old[key], b[key]) {
			return true
		}
	}
	return false
}

func guide(w http.ResponseWriter, id string) {
	data, err := workspace.Approved(id, 0)
	var b document
	if err != nil || json.Unmarshal(data, &b) != nil {
		refuse(w, 404, "Approved guide unavailable.")
		return
	}
	out := document{}
	for _, key := range []string{"name", "line", "story", "voice", "type", "cols", "ver", "approvedIcon", "approvedDark"} {
		out[key] = b[key]
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
