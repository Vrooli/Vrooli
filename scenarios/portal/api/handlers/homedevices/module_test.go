package homedevices

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"portal/internal/homedevices"
)

func TestOnlyThisComputerLearnsWhichDevicesAreChosen(t *testing.T) {
	devices, failure := []homedevices.Device{{ID: "tv", Address: "192.168.1.20"}}, error(nil)
	router := mux.NewRouter()
	Module(func() ([]homedevices.Device, error) { return devices, failure }).Mount(router)
	ask := func(from string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		req.RemoteAddr = "127.0.0.1:40000"
		if from != "" {
			req.Header.Set("X-Forwarded-For", from)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	require.JSONEq(t, `{"devices":[{"id":"tv","address":"192.168.1.20"}]}`, ask("").Body.String())
	require.Equal(t, http.StatusForbidden, ask("192.168.1.20").Code)
	require.Equal(t, http.StatusForbidden, ask("203.0.113.9").Code)
	devices = nil
	require.JSONEq(t, `{"devices":[]}`, ask("").Body.String())
	failure = errors.New("unreadable")
	require.Equal(t, http.StatusServiceUnavailable, ask("").Code)
}
