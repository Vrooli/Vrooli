package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPlaybackSurvivesOrdinaryResponseDeadline(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream := mediaStream{w}
		io.WriteString(stream, "opening")
		http.NewResponseController(w).Flush()
		time.Sleep(150 * time.Millisecond)
		io.WriteString(stream, "ending")
	}))
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != "openingending" {
		t.Fatalf("incomplete playback %q, %v", body, err)
	}
}
