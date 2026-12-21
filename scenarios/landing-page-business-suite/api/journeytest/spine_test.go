//go:build lpbs_qualification

package journeytest

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

type spine struct {
	trace   *requestTrace
	db      *sql.DB
	server  *httptest.Server
	key     aidoor.Key
	gateway string
	dbURL   string
}

func newSpine(t *testing.T, observe ...func([]byte)) *spine {
	t.Helper()
	fixture := newSpineDB(t)
	db, key, url := fixture.db, fixture.key, fixture.dbURL
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		for _, f := range observe {
			f(payload)
		}
		var envelope struct {
			MaxTokens int `json:"max_tokens"`
			N         int `json:"n"`
			Provider  struct {
				DataCollection string   `json:"data_collection"`
				Only           []string `json:"only"`
				AllowFallbacks bool     `json:"allow_fallbacks"`
			} `json:"provider"`
		}
		if json.Unmarshal(payload, &envelope) != nil || envelope.MaxTokens <= 0 || envelope.MaxTokens > 65536 || envelope.N != 1 || envelope.Provider.DataCollection != "deny" || len(envelope.Provider.Only) != 1 || envelope.Provider.Only[0] != "fixture-host" || envelope.Provider.AllowFallbacks {
			t.Errorf("supplier received an unbounded request or lost downstream constraints: %s", payload)
			w.WriteHeader(400)
			return
		}
		var request struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(payload, &request)
		if len(request.Messages) > 0 && request.Messages[0].Content == "fail" {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"choices\":[{\"delta\":{\"content\":\"Hello from router\"}}]}\n\n")
		w.(http.Flusher).Flush()
		if len(request.Messages) > 0 && request.Messages[0].Content == "crash" {
			time.Sleep(2 * time.Second)
		}
		if len(request.Messages) > 0 && request.Messages[0].Content == "slow" {
			time.Sleep(125 * time.Second)
		}
		if len(request.Messages) > 0 && request.Messages[0].Content == "ten-minute" {
			time.Sleep(605 * time.Second)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":3,\"cost\":0.000002}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(upstream.Close)
	routerURL := upstream.URL
	if override := os.Getenv("VROOLI_JOURNEY_ROUTER_URL"); override != "" {
		routerURL = override
	}
	gateway := startGateway(t, routerURL)
	live := false
	wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{DB: db, Limits: commerce.NewLimitsService(db, "postgres", nil), Dialect: "postgres", LiveMode: &live})
	keys := aidoor.KeyStore{DB: db}
	trace := newRequestTrace(t)
	door := &aidoor.Door{Keys: keys, Wallet: wallet, GatewayURL: gateway, ObserveTransition: trace.observe, SignCreditAssertion: func(aidoor.Key, string, string) (string, error) { return "fixture-credit-assertion", nil }}
	server := httptest.NewUnstartedServer(door)
	server.Config.WriteTimeout = 30 * time.Second
	server.Start()
	t.Cleanup(server.Close)
	return &spine{trace: trace, db: db, server: server, key: key, gateway: gateway, dbURL: url}
}

// Build the schema once in a private template. No test or worker receives
// the template connection, and each clone gets its own keys and funding rows.
type journeyCluster struct {
	container *postgres.PostgresContainer
	admin     *sql.DB
	endpoint  url.URL
	template  string
	next      atomic.Uint64
}

var openJourneyCluster func() (*journeyCluster, error)

func (c *journeyCluster) start() (*journeyCluster, error) {
	ctx := context.Background()
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" {
		// The offline guest has a private, RAM-backed PostgreSQL cluster.
		// It accepts local sockets only. Never resolve another database.
		if !inVerificationGuest() {
			return nil, fmt.Errorf("missing isolated checkout guest")
		}
		const admin = "postgres://journey@/postgres?host=/run/verification-orders/db&sslmode=disable"
		db, err := sql.Open("postgres", admin)
		if err != nil {
			return nil, err
		}
		defer db.Close()
		c.template = fmt.Sprintf("guest_journey_%d", os.Getpid())
		if _, err = db.ExecContext(ctx, "CREATE DATABASE "+c.template); err != nil {
			return nil, err
		}
		return c.initialize(ctx, strings.Replace(admin, "/postgres?", "/"+c.template+"?", 1))
	}
	c.template = "journey"
	var err error
	c.container, err = postgres.Run(ctx, "postgres:16-alpine", postgres.WithDatabase(c.template), postgres.WithUsername("journey"), postgres.WithPassword("isolated-fixture-password"), postgres.BasicWaitStrategies())
	if err != nil {
		return nil, err
	}
	dsn, err := c.container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}
	return c.initialize(ctx, dsn)
}

func (c *journeyCluster) initialize(ctx context.Context, dsn string) (*journeyCluster, error) {
	template, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	defer template.Close()
	for _, schema := range []string{businessaccount.Schema(), commerce.FinancialSchema(), commerce.OperationsSchema(), aidoor.Schema()} {
		if _, err := template.ExecContext(ctx, schema); err != nil {
			return nil, err
		}
	}
	adminURL, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	c.endpoint = *adminURL
	adminURL.Path = "/postgres"
	c.admin, err = sql.Open("postgres", adminURL.String())
	return c, err
}

func (c *journeyCluster) close() {
	if c.admin != nil {
		_ = c.admin.Close()
	}
	if c.container != nil {
		_ = c.container.Terminate(context.Background())
	}
}

func newSpineDB(t *testing.T) *spine {
	t.Helper()
	ctx := context.Background()
	cluster, err := openJourneyCluster()
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("journey_%d", cluster.next.Add(1))
	if _, err := cluster.admin.ExecContext(ctx, "CREATE DATABASE "+name+" TEMPLATE "+cluster.template); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := cluster.admin.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	endpoint := cluster.endpoint
	endpoint.Path = "/" + name
	db, err := sql.Open("postgres", endpoint.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now().UTC()
	for _, query := range []string{
		`INSERT INTO business_accounts(id,display_name,billing_email) VALUES('account','Journey','actor@example.invalid')`,
		`INSERT INTO business_account_members(business_account_id,user_id,role) VALUES('account','actor','owner')`,
		`INSERT INTO subscription_tier_limits(tier_id,limit_type,limit_key,limit_value) VALUES('free','cost_based','ai_credits',10000)`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO credit_funding_lots(id,business_account_id,source_kind,provider,provider_ref,livemode,settlement_state,granted,remaining,status,created_at) VALUES(gen_random_uuid(),'account','paid','stripe','fixture-payment',FALSE,'settled',10000,10000,'open',$1)`, now)
	if err != nil {
		t.Fatal(err)
	}
	keys := aidoor.KeyStore{DB: db}
	key, err := keys.IssueDevice(ctx, "account", "actor", "web-console", 10000)
	if err != nil {
		t.Fatal(err)
	}
	return &spine{db: db, key: key, dbURL: endpoint.String()}
}

// Share the compiled test binary. Each journey owns a new process,
// upstream, SQLite file and shutdown sequence.
var gatewayBinary func() (string, error)

func TestMain(m *testing.M) {
	cluster := new(journeyCluster)
	openJourneyCluster = sync.OnceValues(cluster.start)
	defer cluster.close()
	dir, err := os.MkdirTemp("", "lpbs-journey-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	gatewayBinary = sync.OnceValues(func() (string, error) {
		binary, err := filepath.Abs(filepath.Join(dir, "gateway.test"))
		if err != nil {
			return "", err
		}
		build := exec.Command("go", "test", "-c", "-o", binary, "./handlers/routing")
		build.Dir = "../../../ai-gateway/api"
		build.Env = append(os.Environ(), "GOWORK=off")
		if out, err := build.CombinedOutput(); err != nil {
			return "", fmt.Errorf("compile journey gateway: %w: %s", err, out)
		}
		return binary, nil
	})
	m.Run()
}

func startGateway(t *testing.T, upstream string) string {
	t.Helper()
	binary, err := gatewayBinary()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run=^TestJourneyGatewayServer$", "-test.v", "-test.timeout=20m")
	// Preserve go test's package working directory for resource resolution.
	cmd.Dir = "../../../ai-gateway/api/handlers/routing"
	cmd.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_UPSTREAM="+upstream, "VROOLI_JOURNEY_GATEWAY_DB="+filepath.Join(t.TempDir(), "gateway.db"))
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("Gateway process: %v: %s", err, stderr.String())
		}
	})
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "GATEWAY_URL=") {
			go io.Copy(io.Discard, output)
			url := strings.TrimPrefix(line, "GATEWAY_URL=")
			t.Cleanup(func() {
				resp, err := http.Post(url+"/__journey/stop", "text/plain", nil)
				if err == nil {
					resp.Body.Close()
				}
			})
			return url
		}
	}
	t.Fatalf("Gateway failed to start: %s", stderr.String())
	return ""
}

func TestJ2_RequestThroughRealLPBSAndRealGatewayStreams(t *testing.T) {
	s := newSpine(t)
	req, err := http.NewRequest("POST", s.server.URL+"/api/v1/ai/chat/completions", strings.NewReader(`{"model":"fixture-model","messages":[{"role":"user","content":"Hello"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.key.Token)
	req.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 || !strings.Contains(string(body), "Hello from router") || !strings.Contains(string(body), "[DONE]") {
		t.Fatalf("stream status=%d body=%s", response.StatusCode, body)
	}
	var charged, allocated, remaining int64
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM business_account_usage_events`).Scan(&charged); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credit_lot_allocations`).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT SUM(remaining) FROM credit_funding_lots`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	s.trace.require(t, "accepted", "plan", "reserve", "dispatch", "receive", "commit")
	if charged != 200 || allocated != 200 || remaining != 9800 {
		t.Fatalf("ledger charged=%d allocated=%d remaining=%d; want 200,200,9800", charged, allocated, remaining)
	}
}

func TestJourneyDatabaseIsolation(t *testing.T) {
	first := newSpineDB(t)
	if _, err := first.db.Exec("UPDATE credit_funding_lots SET remaining=1"); err != nil {
		t.Fatal(err)
	}
	second := newSpineDB(t)
	if first.dbURL == second.dbURL {
		t.Fatal("journeys share a database")
	}
	for _, tc := range []struct {
		fixture *spine
		want    int
	}{{first, 1}, {second, 10000}} {
		var got int
		if err := tc.fixture.db.QueryRow("SELECT remaining FROM credit_funding_lots WHERE provider_ref='fixture-payment'").Scan(&got); err != nil || got != tc.want {
			t.Fatalf("remaining=%d want=%d error=%v", got, tc.want, err)
		}
	}
}
