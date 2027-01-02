package serviceofferprototype

import (
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gorilla/mux"
)

// The LPBS cross-owner journey owns stdin and the server's lifetime.
func TestServiceOfferJourneyServer(t *testing.T) {
	if os.Getenv("VROOLI_OFFER_JOURNEY") != "1" {
		t.Skip("LPBS journey subprocess only")
	}
	router := mux.NewRouter()
	Module().Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	fmt.Println("OFFER_URL=" + server.URL)
	_, _ = io.Copy(io.Discard, os.Stdin)
}
