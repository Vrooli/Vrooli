package serviceorders

import (
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"landing-page-business-suite-api/internal/commerce"
)

// NewApprovedHandler is for agent buyers. Its origin comes from the seller's
// configured price resource, never from a forwarding header or the request.
func NewApprovedHandler(runtime *commerce.ServiceOrders, offers *servicequote.Client, trustedProxy func(string) bool) (*Handler, error) {
	if runtime == nil || !offers.Approved() || !x402order.HostedResource(runtime.ApprovedResource()) {
		return nil, errors.New("approved verification requires an approved quote reader and hosted checkout")
	}
	return newHandler(Dependencies{Runtime: runtime, Offers: offers}, strings.TrimSuffix(runtime.ApprovedResource(), x402order.OrdersPath), trustedProxy)
}

func (h *Handler) mode() string {
	if h.origin != "" {
		return "production"
	}
	return "sandbox"
}

func (h *Handler) boundary(next http.Handler) http.Handler {
	if h.origin == "" {
		return directRehearsal(next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		peer, _, peerErr := net.SplitHostPort(r.RemoteAddr)
		proto := r.Header.Values("X-Forwarded-Proto")
		secure := r.TLS != nil && len(proto) == 0 ||
			peerErr == nil && h.trustedProxy != nil && h.trustedProxy(peer) && len(proto) == 1 && proto[0] == "https"
		if !secure || "https://"+r.Host != h.origin || r.URL.RawPath != "" ||
			len(r.Header.Values("Origin"))+len(r.Header.Values("Cookie"))+len(r.Header.Values("Sec-Fetch-Site"))+len(r.Header.Values("Forwarded"))+len(r.Header.Values("X-Forwarded-Host")) != 0 {
			writeError(w, http.StatusForbidden, "use the seller HTTPS resource without browser credentials")
			return
		}
		quote := r.URL.Path == x402order.OrdersPath+"/offer" || r.URL.Path == x402order.OrdersPath+"/availability"
		if (!quote && (r.URL.RawQuery != "" || r.URL.ForceQuery)) || (r.URL.Path != x402order.OrdersPath && len(r.Header.Values("Payment-Signature")) != 0) {
			writeError(w, http.StatusBadRequest, "unexpected query or payment data")
			return
		}
		next.ServeHTTP(w, r)
	})
}
