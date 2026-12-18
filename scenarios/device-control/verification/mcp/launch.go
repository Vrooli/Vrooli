package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func main() {
	service := flag.Bool("service", false, "standalone service mode, never use a private owner socket")
	remote := flag.String("service-origin", "", "read-only HTTPS LPBS origin for quotes and existing buyer orders")
	order := flag.String("order-file", "", "private JSON file binding one original buyer proof and order id to this service origin")
	origin := flag.String("sandbox-origin", "", "LPBS rehearsal origin on numeric loopback")
	ca := flag.String("sandbox-ca", "", "public PEM certificate for the HTTPS rehearsal listener")
	cap := flag.Int64("max-sandbox-usd-minor", 0, "maximum USD minor units per simulated verification, zero permits quotes only")
	session := flag.String("sandbox-session", "", "private state path for an HTTPS rehearsal across client processes")
	challenge := flag.String("site-challenge", "", "request a public site grant for a JSON input file, without checkout")
	preflight := flag.String("preflight", "", "test site authorization and capacity for a JSON input file, without checkout")
	ci := flag.String("ci", "", "run one check from a JSON input file, save private evidence and exit")
	key := flag.String("key", "", "CI idempotency key for a new run or recovery")
	output := flag.String("out", "", "new private CI output directory")
	against := flag.String("against", "", "previous CI output directory to compare with the same input")
	ready := flag.Bool("ready", false, "check service discovery or run an isolated owner fixture")
	plan := flag.String("x402-plan", "", "private host JSON for one approved HTTPS check, price, payer and recipient")
	limit := flag.Int64("max-x402-usd-minor", 0, "hard USD minor-unit limit for the one x402 plan")
	wallet := flag.String("x402-authorization", "", "private response file from the caller's wallet for this exact plan")
	walletReview := flag.Bool("x402-challenge", false, "request the exact unsigned x402 challenge and exit")
	flag.Parse()
	if *service {
		if *remote == "" {
			*remote = os.Getenv("DEVICE_CONTROL_VERIFICATION_SERVICE_ORIGIN")
		}
		if *order == "" {
			*order = os.Getenv("DEVICE_CONTROL_VERIFICATION_ORDER_FILE")
		}
		if *origin == "" {
			*origin = os.Getenv("DEVICE_CONTROL_VERIFICATION_SANDBOX_ORIGIN")
		}
		if *ca == "" {
			*ca = os.Getenv("DEVICE_CONTROL_VERIFICATION_SANDBOX_CA")
		}
	}
	site := *challenge != "" || *preflight != ""
	var paid *purchase
	if *plan != "" || *wallet != "" || *limit != 0 || *walletReview {
		if !*service || *plan == "" || *remote != "" || *order != "" || *origin != "" || *ca != "" || *cap != 0 || *session != "" ||
			(*walletReview && (*ready || site || *ci != "" || *key != "")) {
			fmt.Fprintln(os.Stderr, "x402 requires --service, a private --x402-plan and a positive --max-x402-usd-minor only")
			os.Exit(exitIncomplete)
		}
		var err error
		paid, err = readPlan(*plan, *wallet, *limit)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(exitIncomplete)
		}
		*remote = paid.Origin
		if (site || *ci != "") && *key == "" {
			*key = paid.Key
		}
	}
	if flag.NArg() != 0 || (!site && *ci == "" && *key != "") || (*ci == "" && (*output != "" || *against != "")) ||
		(*ci != "" && *ready) || (site && (*ready || *ci != "" || (*session == "" && paid == nil) || (*challenge != "" && *preflight != ""))) {
		fmt.Fprintln(os.Stderr, "use --help to see supported client options")
		os.Exit(exitIncomplete)
	}
	ctx := context.Background()
	a, err := configure(ctx, *service, *remote, *origin, *ca, *order, *cap)
	if err == nil && paid != nil {
		err = a.bindPurchase(paid, *plan, *limit)
	}
	if err == nil && *session != "" {
		err = a.resumeSession(*session)
		a.resumable = err == nil
	}
	code := 0
	if err == nil {
		switch {
		case *walletReview:
			var review walletRequest
			review, err = a.walletChallenge(ctx)
			if err == nil {
				err = json.NewEncoder(os.Stdout).Encode(review)
			}
		case *challenge != "":
			err = a.siteCommand(ctx, *challenge, *key, true, os.Stdout)
		case *preflight != "":
			err = a.siteCommand(ctx, *preflight, *key, false, os.Stdout)
		case *ci != "":
			code, err = a.ci(ctx, *ci, *key, *output, *against, os.Stdout)
		case *ready:
			err = a.ready(ctx, os.Stdout)
		default:
			err = a.serve(ctx, os.Stdin, os.Stdout)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = exitIncomplete
	}
	os.Exit(code)
}

func configure(ctx context.Context, service bool, remote, origin, ca, file string, cap int64) (*adapter, error) {
	a := &adapter{}
	if _, err := rand.Read(a.seed[:]); err != nil {
		return nil, err
	}
	if remote == "" && origin == "" && ca == "" && file == "" && cap == 0 && !service {
		a.owner = contract.NewOwnerClient()
		return a, nil
	}
	a.service = true
	a.tickets = map[string]ticket{}
	switch {
	case remote != "":
		u, err := url.Parse(remote)
		if err != nil || "https://"+u.Host != remote || origin != "" || ca != "" || cap != 0 {
			return nil, errors.New("use an HTTPS service origin without credentials, port or sandbox settings")
		}
		a.client, err = contract.PublicHTTPS(ctx, u.Host)
		if err != nil {
			return nil, errors.New("service requires a publicly routable HTTPS origin")
		}
		a.base, a.readOnly, a.remote = remote, true, true
	case origin != "":
		transport, err := a.sandboxTransport(origin, ca)
		if err != nil || cap < 0 {
			return nil, errors.New("use a numeric loopback sandbox origin, its public certificate for HTTPS and a non-negative cap")
		}
		a.base, a.cap, a.readOnly = origin, cap, cap == 0
		a.client = &http.Client{Timeout: contract.MaxExecution + 10*time.Second, Transport: transport, CheckRedirect: contract.RefuseRedirect}
	case service && file == "" && ca == "" && cap == 0:
		// Keep MCP discovery available before the host supplies configuration.
		return a, nil
	default:
		return nil, errors.New("configure a service or sandbox origin")
	}
	if file != "" {
		if !strings.HasPrefix(a.base, "https://") || cap != 0 {
			return nil, errors.New("order retrieval requires HTTPS and no sandbox checkout budget")
		}
		t, err := buyerTicket(file, a.base)
		if err != nil {
			return nil, err
		}
		a.imported, a.readOnly = t, true
	}
	return a, nil
}

func (a *adapter) sandboxTransport(origin, ca string) (*http.Transport, error) {
	u, err := url.Parse(origin)
	if err != nil || origin != u.Scheme+"://"+u.Host || (u.Scheme != "http" && u.Scheme != "https") || (ca != "") != (u.Scheme == "https") {
		return nil, errors.New("invalid origin")
	}
	address, err := netip.ParseAddrPort(u.Host)
	if err != nil || !address.Addr().IsLoopback() || address.Addr().Zone() != "" || address.Port() == 0 {
		return nil, errors.New("invalid sandbox address")
	}
	tr := &http.Transport{MaxResponseHeaderBytes: contract.MaxHeaderBytes}
	if ca != "" {
		pem, err := readFile(ca, maxPEMBytes)
		roots := x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid sandbox CA certificate")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
		a.sandboxPin = contract.Digest(pem)
	}
	return tr, nil
}

func readFile(path string, limit int64) ([]byte, error) {
	return readBounded(path, limit, false)
}

func readBounded(path string, limit int64, private bool) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("missing, non-regular or oversized input file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open input file")
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) || info.Mode() != current.Mode() {
		return nil, errors.New("input file changed before opening")
	}
	if private && !privateAccess(f) {
		return nil, errors.New("owner-only file permissions required")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("cannot read bounded input file")
	}
	return b, nil
}

func (a *adapter) ready(ctx context.Context, out io.Writer) error {
	status := object{"status": "READY"}
	switch {
	case a.imported != nil:
		result, err := a.recoverOrder(ctx)
		if err != nil {
			return err
		}
		status["check"], status["report_id"] = "verified_delivery", result.report.ID
	case a.service:
		price, err := a.quote(ctx)
		if err != nil {
			return err
		}
		status["check"], status["offer"] = "offer_discovery", price
		if price.Capacity.Status != contract.Ready {
			status["status"] = strings.ToUpper(price.Capacity.Status)
			if err := json.NewEncoder(out).Encode(status); err != nil {
				return err
			}
			return errors.New("no browser slot is available for a new check")
		}
	default:
		job := contract.Input{URL: "fixture://healthy", Profile: "quick", ExpectText: "Ready"}
		r, err := a.owner.Start(ctx, job, "ready:"+a.derive("check", "fixture"))
		if err != nil {
			return err
		}
		if r.Status != contract.Passed {
			return fmt.Errorf("worker not ready: %s", r.Reason)
		}
		if _, _, err = a.owner.Screenshot(ctx, r, "desktop"); err != nil {
			return err
		}
		status["check"], status["report_id"] = "chromium_fixture", r.ID
	}
	return json.NewEncoder(out).Encode(status)
}
