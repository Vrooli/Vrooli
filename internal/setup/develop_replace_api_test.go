package setup

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWaitForHTTPHealthReturnsLastCriticalResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"unhealthy","system":{"process_health":"critical","zombie_processes":31}}`))
	}))
	defer server.Close()
	_, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	err = waitForHTTPHealth(port, time.Nanosecond)
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") || !strings.Contains(err.Error(), `"process_health":"critical"`) {
		t.Fatalf("health error = %v, want last status and critical body", err)
	}
}

// Only the project API's own process is stopped; a port held by another
// program is left alone for the launch to report.
func TestStopManagedProjectAPIStopsOnlyTheProjectAPI(t *testing.T) {
	running := map[int]bool{11: true, 22: true, 33: true, 44: true, 55: true, 66: true}
	var killed []int
	ops := apiProcessOps{
		listeners: func(int) []int { return []int{11, 22, 33, 44, 55, 66} },
		exePath: func(pid int) (string, error) {
			switch pid {
			case 11:
				return "/Users/owner/vrooli/.vrooli/build/vrooli-api (deleted)", nil
			case 22:
				return "/usr/sbin/nginx", nil
			case 44:
				return "/Users/owner/vrooli/.vrooli-displaced-vrooli-api (deleted)", nil
			case 55:
				return "/opt/product-vrooli-api (deleted)", nil
			case 66:
				return "/opt/.vrooli-displaced-vrooli-api-helper (deleted)", nil
			}
			return "", errors.New("gone")
		},
		kill: func(pid int, _ bool) error {
			killed = append(killed, pid)
			running[pid] = false
			return nil
		},
		alive: func(pid int) bool { return running[pid] },
		grace: time.Second,
	}
	stopped := stopManagedProjectAPI(8092, ops)
	if len(stopped) != 2 || stopped[0] != 11 || stopped[1] != 44 || len(killed) != 2 || killed[0] != 11 || killed[1] != 44 {
		t.Fatalf("stopped=%v killed=%v, want only the live and exact displaced vrooli-api pids", stopped, killed)
	}
}
