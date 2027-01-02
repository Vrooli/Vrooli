package tempopay

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// Give the CLI only a single challenge. Neither the billing key nor the
// payment credential belongs in argv, stdout, telemetry or the ledger.
func Sign(ctx context.Context, binary, challenge, key, limit, payload string) string {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return ""
	}
	path := "/" + rand.Text()
	signed := make(chan string, 1)
	var phase atomic.Int32
	srv := &http.Server{ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 65536, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1024))
		if err != nil || r.Method != "POST" || r.URL.RequestURI() != path || string(body) != payload {
			w.WriteHeader(400)
			return
		}
		credential := r.Header.Get("Authorization")
		if credential == "" && phase.CompareAndSwap(0, 1) {
			w.Header().Set("WWW-Authenticate", challenge)
			w.WriteHeader(402)
			return
		}
		if !strings.HasPrefix(credential, "Payment ") || !phase.CompareAndSwap(1, 2) {
			w.WriteHeader(403)
			return
		}
		signed <- credential
		w.WriteHeader(202)
	})}
	go srv.Serve(listener)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, binary, "--network", "mainnet", "--key", key, "--funding", "off", "--payment-network", "tempo", "--payment-token", OUSD, "--payment-intent", "charge", "--max-spend", limit, "--json", payload, "http://"+listener.Addr().String()+path)
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "NO_PROXY=127.0.0.1"}
	_ = cmd.Run()
	select {
	case result := <-signed:
		return result
	default:
		return ""
	}
}
