//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/commerce"
)

const hostedLoadPoolSize = 8

type hostedLoadOperation struct {
	id, phase, feature, path   string
	group                      string
	wallet                     hostedLoadWallet
	input                      json.RawMessage
	reserved, processed, meter int64
	ceiling, cost              int64
	latency                    time.Duration
	entered, canceled          chan struct{}
	requests, dispatches       atomic.Int32
	cancelSignals              atomic.Int32
}

type hostedLoadWallet struct {
	account, actor, token string
}

var hostedLoadHotWallet = hostedLoadWallet{"account", "actor", "fixture-user"}

type hostedLoadPhase struct {
	id, group string
	wallet    string
	count     int
	workers   int
	pace      time.Duration
	offset    time.Duration
	after     string
}

type hostedLoadHTTPResult struct {
	status int
	body   []byte
	err    error
}

type hostedLoadTimings struct {
	mu     sync.Mutex
	values map[string][]time.Duration
	codes  map[string]map[int]int
}

func (m *hostedLoadTimings) observe(group string, duration time.Duration, status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[group] = append(m.values[group], duration)
	if m.codes[group] == nil {
		m.codes[group] = make(map[int]int)
	}
	m.codes[group][status]++
}

func TestHostedBatchReplicaLoad(t *testing.T) {
	if os.Getenv("VROOLI_JOURNEY_HOSTED_REPLICA_LOAD") != "1" {
		t.Skip("explicit disposable hosted replica load fixture")
	}
	runHostedBatchLoad(t, false)
}

func TestHostedBatchSustainedReplicaLoad(t *testing.T) {
	if os.Getenv("VROOLI_JOURNEY_HOSTED_SUSTAINED_LOAD") != "1" {
		t.Skip("explicit disposable sustained hosted replica load fixture")
	}
	runHostedBatchLoad(t, true)
}

func runHostedBatchLoad(t *testing.T, sustained bool) {
	t.Helper()
	fixture := newSpineDB(t)
	_, err := fixture.db.ExecContext(t.Context(), aidoor.BatchSchema())
	require.NoError(t, err)

	wallets := seedHostedLoadWallets(t, fixture.db, sustained)
	phases := hostedLoadPhases(sustained)
	operations, byID := hostedLoadOperations(t, phases, wallets)
	signer, err := consumeridentity.GenerateSigner("hosted-replica-load", "replica-load.fixture.invalid", time.Minute)
	require.NoError(t, err)
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	verifier := consumeridentity.NewVerifier(keys, signer.Issuer, 0)
	wav := hostedLoadWAV()
	require.True(t, lpbsbatch.ValidPresetWAV(wav))
	supplier := httptest.NewServer(hostedLoadSupplier(t, byID, *verifier, wav))
	t.Cleanup(supplier.Close)

	transport := &http.Transport{MaxIdleConns: 96, MaxIdleConnsPerHost: 48, MaxConnsPerHost: 64}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
	var observation hostedBatchPollObservation
	pools, replicas := startHostedLoadReplicas(t, fixture.dbURL, supplier.URL, client, signer, wallets, &observation)
	if os.Getenv("VROOLI_JOURNEY_HOSTED_LOAD_DB_WITNESS") == "1" {
		watchHostedLoadPool(t, fixture.db, pools)
	}

	metrics := &hostedLoadTimings{values: make(map[string][]time.Duration), codes: make(map[string]map[int]int)}
	request := func(replica int, op *hostedLoadOperation, method, suffix, group, token string, raw []byte) (result hostedLoadHTTPResult) {
		start := time.Now()
		defer func() { metrics.observe(op.group+"/"+group, time.Since(start), result.status) }()
		req, err := http.NewRequestWithContext(t.Context(), method, replicas[replica].URL+op.path+suffix, bytes.NewReader(raw))
		if err != nil {
			return hostedLoadHTTPResult{err: err}
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", op.id)
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			return hostedLoadHTTPResult{err: err}
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		return hostedLoadHTTPResult{status: response.StatusCode, body: body, err: err}
	}
	var hotOperations atomic.Int32
	var coldOverlapsMu sync.Mutex
	var coldOverlaps []int32

	success := func(index int, op *hostedLoadOperation) error {
		start := time.Now()
		defer func() { metrics.observe(op.group+"/operation", time.Since(start), 0) }()
		if op.group == "hot" {
			hotOperations.Add(1)
			defer hotOperations.Add(-1)
		}
		if op.group == "cold-under-hot" {
			active := hotOperations.Load()
			if active <= 0 {
				return errors.New("cold probe did not overlap a hot operation")
			}
			coldOverlapsMu.Lock()
			coldOverlaps = append(coldOverlaps, active)
			coldOverlapsMu.Unlock()
		}
		responses := make(chan hostedLoadHTTPResult, 2)
		for _, replica := range []int{index % 2, (index + 1) % 2} {
			go func() { responses <- request(replica, op, http.MethodPost, "", "submit", op.wallet.token, op.input) }()
		}
		var receipt aidoor.BatchResult
		for range 2 {
			result := <-responses
			if result.err != nil {
				return result.err
			}
			switch result.status {
			case http.StatusServiceUnavailable:
				if !bytes.Contains(result.body, []byte("batch execution pending")) {
					return fmt.Errorf("unexpected submit conflict: %s", result.body)
				}
			case http.StatusOK:
				var next aidoor.BatchResult
				if err := json.Unmarshal(result.body, &next); err != nil {
					return err
				}
				if next.ReceiptID == "" || (receipt.ReceiptID != "" && receipt.ReceiptID != next.ReceiptID) {
					return errors.New("same operation returned different delivery tokens")
				}
				samples, scalars := int64(0), op.processed
				if op.feature == lpbsbatch.TranscriptionFeature {
					samples, scalars = op.processed, 0
				}
				if next.ProcessedSamples != samples || next.ProcessedUnits != scalars || next.CostMicros != op.cost {
					return fmt.Errorf("unexpected signed receipt accounting: %+v", next)
				}
				receipt = next
			default:
				return fmt.Errorf("submit status=%d body=%s", result.status, result.body)
			}
		}
		if receipt.ReceiptID == "" {
			return errors.New("no replica returned a prepared delivery")
		}
		body, _ := json.Marshal(map[string]string{"receipt_id": receipt.ReceiptID})
		for replica := range 2 {
			go func() {
				responses <- request(replica, op, http.MethodPost, "/ack", "concurrent-ack", op.wallet.token, body)
			}()
		}
		var failures []error
		for range 2 {
			failures = append(failures, (<-responses).expect(http.StatusNoContent))
		}
		failures = append(failures, request(index%2, op, http.MethodPost, "/ack", "ack-retry", op.wallet.token, body).expect(http.StatusNoContent))
		return errors.Join(failures...)
	}

	cancel := func(index int, op *hostedLoadOperation) error {
		response := make(chan hostedLoadHTTPResult, 1)
		go func() { response <- request(index%2, op, http.MethodPost, "", "submit", op.wallet.token, op.input) }()
		select {
		case <-op.entered:
		case <-time.After(6 * time.Second):
			return errors.New("supplier never began blocked operation")
		}
		start := time.Now()
		first := request((index+1)%2, op, http.MethodDelete, "", "delete", op.wallet.token, nil)
		select {
		case <-op.canceled:
			metrics.observe(op.group+"/supplier-cancel", time.Since(start), 0)
		case <-time.After(6 * time.Second):
			return errors.New("other replica did not cancel blocked supplier")
		}
		finished := <-response
		if finished.err != nil || (finished.status != http.StatusBadGateway && finished.status != http.StatusGone) {
			return fmt.Errorf("blocked submit status=%d body=%s err=%v", finished.status, finished.body, finished.err)
		}
		return errors.Join(first.expect(http.StatusNoContent),
			request(index%2, op, http.MethodDelete, "", "delete-retry", op.wallet.token, nil).expect(http.StatusNoContent),
			request((index+1)%2, op, http.MethodPost, "", "submit-retry", op.wallet.token, op.input).expect(http.StatusGone))
	}

	loadStart := time.Now()
	spans := make(map[string]float64)
	actions := map[string]func(int, *hostedLoadOperation) error{
		"cancel": cancel,
		"cap": func(index int, op *hostedLoadOperation) error {
			return request(index%2, op, http.MethodPost, "", "submit", op.wallet.token, op.input).expect(http.StatusBadGateway)
		},
		"denied": func(index int, op *hostedLoadOperation) error {
			return request(index%2, op, http.MethodPost, "", "submit", "fixture-denied", op.input).expect(http.StatusForbidden)
		},
	}
	var phaseMu sync.Mutex
	runPhase := func(phase hostedLoadPhase) error {
		action := actions[phase.group]
		if action == nil {
			action = success
		}
		start := time.Now()
		err := runHostedLoadPhase(operations, phase.id, phase.workers, phase.pace, action)
		phaseMu.Lock()
		spans[phase.id] = float64(time.Since(start).Microseconds()) / 1000
		phaseMu.Unlock()
		return err
	}
	if sustained {
		require.NoError(t, runPhase(phases[0]))
		require.NoError(t, runSustainedHostedPhases(phases[1:], operations, runPhase))
		for _, op := range operations {
			if op.group == "hot" {
				other := wallets["cold"].token
				require.NoError(t, request(1, op, http.MethodPost, "", "cross-account-repeat", other, op.input).expect(http.StatusConflict))
				require.NoError(t, request(0, op, http.MethodDelete, "", "cross-account-delete", other, nil).expect(http.StatusConflict))
				break
			}
		}
	} else {
		for _, phase := range phases {
			require.NoError(t, runPhase(phase))
		}
	}
	elapsed := time.Since(loadStart)

	outcomes, perWallet := verifyHostedLoadLedger(t, fixture.db, operations)
	poolStats := make([]map[string]any, 0, len(pools))
	for index, pool := range pools {
		stats := pool.Stats()
		var physical int
		require.NoError(t, fixture.db.QueryRowContext(t.Context(),
			`SELECT COUNT(*) FROM pg_stat_activity WHERE application_name=$1`, fmt.Sprintf("audio-load-replica-%d", index+1)).Scan(&physical))
		require.Positive(t, physical)
		require.Equal(t, hostedLoadPoolSize, stats.MaxOpenConnections)
		require.Equal(t, physical, stats.OpenConnections)
		poolStats = append(poolStats, map[string]any{
			"replica": index + 1, "max_open": stats.MaxOpenConnections, "max_idle": hostedLoadPoolSize,
			"physical_at_end": physical, "wait_count": stats.WaitCount, "wait_ms": float64(stats.WaitDuration.Microseconds()) / 1000,
		})
	}
	percentiles := make(map[string]map[string]any)
	for group, durations := range metrics.values {
		slices.Sort(durations)
		percentile := func(n float64) float64 {
			index := int(math.Ceil(float64(len(durations))*n)) - 1
			return float64(durations[index].Microseconds()) / 1000
		}
		percentiles[group] = map[string]any{"n": len(durations), "p50_ms": percentile(.50), "p95_ms": percentile(.95), "p99_ms": percentile(.99), "statuses": metrics.codes[group]}
	}
	receipt, err := json.Marshal(map[string]any{
		"distinct_operations": len(operations), "workload_ms": float64(elapsed.Microseconds()) / 1000,
		"phase_ms": spans, "latency": percentiles, "pools": poolStats, "outcomes": outcomes,
		"wallets": perWallet, "cold_hot_overlap": coldOverlaps,
		"poll_queries": map[string]int64{"single": observation.single.Load(), "grouped": observation.grouped.Load()},
	})
	require.NoError(t, err)
	fmt.Printf("HOSTED_REPLICA_LOAD_RECEIPT=%s\n", receipt)
}

func (r hostedLoadHTTPResult) expect(want int) error {
	if r.err != nil {
		return r.err
	}
	if r.status != want {
		return fmt.Errorf("status=%d want=%d body=%s", r.status, want, r.body)
	}
	return nil
}

func watchHostedLoadPool(t *testing.T, db *sql.DB, pools []*sql.DB) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() { stop(); <-done })
	go func() {
		defer close(done)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for sample := 0; sample < 8; {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			first, second := pools[0].Stats(), pools[1].Stats()
			if first.InUse != hostedLoadPoolSize || second.InUse != hostedLoadPoolSize {
				continue
			}
			rows, err := db.QueryContext(ctx, `
				SELECT application_name, state, COALESCE(wait_event_type,''), COALESCE(wait_event,''),
					LEFT(split_part(query, E'\n', 1), 120), COUNT(*)
				FROM pg_stat_activity WHERE application_name LIKE 'audio-load-replica-%'
				GROUP BY 1,2,3,4,5 ORDER BY 1,2,3,4,5`)
			if err != nil {
				continue
			}
			var states []string
			for rows.Next() {
				var application, state, waitType, waitEvent, query string
				var count int
				if rows.Scan(&application, &state, &waitType, &waitEvent, &query, &count) == nil {
					states = append(states, fmt.Sprintf("%s %d %s %s/%s %s", application, count, state, waitType, waitEvent, query))
				}
			}
			_ = rows.Close()
			t.Logf("saturated pool witness: in-use=%d/%d idle=%d/%d waits=%d/%d completed_wait_ms=%d/%d pg=%v",
				first.InUse, second.InUse, first.Idle, second.Idle, first.WaitCount, second.WaitCount,
				first.WaitDuration.Milliseconds(), second.WaitDuration.Milliseconds(), states)
			sample++
		}
	}()
}

func runHostedLoadPhase(operations []*hostedLoadOperation, phase string, workers int, pace time.Duration, run func(int, *hostedLoadOperation) error) error {
	semaphore := make(chan struct{}, workers)
	failures := make(chan error, len(operations))
	var group sync.WaitGroup
	for index, operation := range operations {
		if phase != operation.phase {
			continue
		}
		semaphore <- struct{}{}
		group.Go(func() {
			defer func() { <-semaphore }()
			if err := run(index, operation); err != nil {
				failures <- fmt.Errorf("%s operation %s: %w", phase, operation.id, err)
			}
		})
		if pace > 0 {
			time.Sleep(pace)
		}
	}
	group.Wait()
	close(failures)
	var all []error
	for err := range failures {
		all = append(all, err)
	}
	return errors.Join(all...)
}

func runSustainedHostedPhases(phases []hostedLoadPhase, operations []*hostedLoadOperation, run func(hostedLoadPhase) error) error {
	firstByPhase := make(map[string]*hostedLoadOperation)
	for _, operation := range operations {
		if firstByPhase[operation.phase] == nil {
			firstByPhase[operation.phase] = operation
		}
	}
	start := time.Now()
	failures := make(chan error, len(phases))
	var group sync.WaitGroup
	for _, phase := range phases {
		group.Go(func() {
			if wait := time.Until(start.Add(phase.offset)); wait > 0 {
				time.Sleep(wait)
			}
			if phase.after != "" {
				select {
				case <-firstByPhase[phase.after].entered:
				case <-time.After(6 * time.Second):
					failures <- fmt.Errorf("%s never observed hot supplier work", phase.id)
					return
				}
			}
			failures <- run(phase)
		})
	}
	group.Wait()
	close(failures)
	var all []error
	for err := range failures {
		all = append(all, err)
	}
	return errors.Join(all...)
}

func hostedLoadPhases(sustained bool) []hostedLoadPhase {
	if !sustained {
		return []hostedLoadPhase{
			{id: "paced", group: "paced", wallet: "hot", count: 64, workers: 6, pace: 35 * time.Millisecond},
			{id: "burst", group: "burst", wallet: "hot", count: 48, workers: 24},
			{id: "cancel", group: "cancel", wallet: "hot", count: 12, workers: 12},
			{id: "cap", group: "cap", wallet: "hot", count: 8, workers: 8},
			{id: "denied", group: "denied", wallet: "hot", count: 8, workers: 8},
		}
	}
	phases := []hostedLoadPhase{
		{id: "cold-reference", group: "cold-reference", wallet: "cold", count: 24, workers: 4, pace: 35 * time.Millisecond},
		{id: "paced", group: "paced", wallet: "background", count: 360, workers: 8, pace: 90 * time.Millisecond},
		{id: "cancel", group: "cancel", wallet: "background", count: 12, workers: 12, offset: 10 * time.Second},
		{id: "cap", group: "cap", wallet: "background", count: 12, workers: 8, offset: 18 * time.Second},
		{id: "denied", group: "denied", wallet: "background", count: 12, workers: 8, offset: 26 * time.Second},
	}
	for index, offset := range []time.Duration{6 * time.Second, 14 * time.Second, 22 * time.Second} {
		hot := fmt.Sprintf("hot-%d", index+1)
		phases = append(phases,
			hostedLoadPhase{id: hot, group: "hot", wallet: "hot", count: 24, workers: 24, offset: offset},
			hostedLoadPhase{id: fmt.Sprintf("cold-%d", index+1), group: "cold-under-hot", wallet: "cold",
				count: 8, workers: 4, pace: 35 * time.Millisecond, offset: offset, after: hot})
	}
	return phases
}

func seedHostedLoadWallets(t *testing.T, db *sql.DB, sustained bool) map[string]hostedLoadWallet {
	t.Helper()
	wallets := map[string]hostedLoadWallet{"hot": hostedLoadHotWallet}
	if !sustained {
		return wallets
	}
	for _, name := range []string{"cold", "background-0", "background-1", "background-2", "background-3"} {
		wallet := hostedLoadWallet{account: "fixture-" + name, actor: "actor-" + name, token: "token-" + name}
		wallets[name] = wallet
		_, err := db.ExecContext(t.Context(),
			`INSERT INTO business_accounts(id,display_name,billing_email) VALUES($1,$1,$2)`, wallet.account, wallet.actor+"@example.invalid")
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(),
			`INSERT INTO business_account_members(business_account_id,user_id,role) VALUES($1,$2,'owner')`, wallet.account, wallet.actor)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), `INSERT INTO credit_funding_lots
			(business_account_id,source_kind,provider,provider_ref,livemode,settlement_state,granted,remaining,status)
			VALUES($1,'paid','stripe',$2,FALSE,'settled',10000,10000,'open')`, wallet.account, "synthetic-fund-"+name)
		require.NoError(t, err)
	}
	return wallets
}

func hostedLoadOperations(t *testing.T, phases []hostedLoadPhase, wallets map[string]hostedLoadWallet) ([]*hostedLoadOperation, map[string]*hostedLoadOperation) {
	t.Helper()
	var operations []*hostedLoadOperation
	byID := make(map[string]*hostedLoadOperation)
	for _, phase := range phases {
		for index := range phase.count {
			op := &hostedLoadOperation{
				id:    fmt.Sprintf("00000000-0000-4000-8000-%012d", 6000+len(operations)),
				phase: phase.id, group: phase.group, reserved: 2, latency: time.Duration(32+index%5*8) * time.Millisecond,
				entered: make(chan struct{}), canceled: make(chan struct{}),
			}
			if phase.wallet == "background" {
				op.wallet = wallets[fmt.Sprintf("background-%d", (index/2)%4)]
			} else {
				op.wallet = wallets[phase.wallet]
			}
			if phase.group == "hot" {
				op.latency += 490 * time.Millisecond
			}
			if (phase.group == "paced" || phase.group == "burst") && index%3 == 0 {
				op.latency += 360 * time.Millisecond
			}
			var input any
			if index%2 == 0 {
				op.feature, op.path, op.ceiling, op.cost, op.meter = lpbsbatch.TranscriptionFeature, batchFeaturePath, 37, 3+int64(index%3), 8000
				op.processed = 16000
				if index%4 == 0 {
					op.processed = 8000
				}
				input = pcmBatch(byte(index), 16000)
			} else {
				op.feature, op.path, op.ceiling, op.cost, op.meter = lpbsbatch.PresetSynthesisFeature, presetFeaturePath, 53, 7+int64(index%3), 5
				op.processed = 9
				input = presetBatch("hé界 there", "af_heart")
			}
			raw, err := json.Marshal(input)
			require.NoError(t, err)
			op.input = raw
			operations, byID[op.id] = append(operations, op), op
		}
	}
	return operations, byID
}

func startHostedLoadReplicas(t *testing.T, dsn, supplier string, client *http.Client, signer *consumeridentity.Signer, wallets map[string]hostedLoadWallet, observation *hostedBatchPollObservation) ([]*sql.DB, []*httptest.Server) {
	t.Helper()
	tokenWallets := make(map[string]hostedLoadWallet, len(wallets))
	for _, wallet := range wallets {
		tokenWallets[wallet.token] = wallet
	}
	var pools []*sql.DB
	var replicas []*httptest.Server
	for index := range 2 {
		target, err := url.Parse(dsn)
		require.NoError(t, err)
		query := target.Query()
		query.Set("application_name", fmt.Sprintf("audio-load-replica-%d", index+1))
		target.RawQuery = query.Encode()
		pool, err := openCountedHostedBatchPool(target.String(), observation)
		require.NoError(t, err)
		t.Cleanup(func() { _ = pool.Close() })
		pool.SetMaxOpenConns(hostedLoadPoolSize)
		pool.SetMaxIdleConns(hostedLoadPoolSize)
		require.NoError(t, pool.PingContext(t.Context()))
		pools = append(pools, pool)
		live := false
		wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
			DB: pool, Limits: commerce.NewLimitsService(pool, "postgres", nil), Dialect: "postgres", LiveMode: &live,
		})
		door := &aidoor.BatchDoor{
			Door:  &aidoor.Door{Wallet: wallet, GatewayURL: supplier, Client: client},
			Store: aidoor.BatchStore{DB: pool},
			Features: map[string]aidoor.BatchFeature{
				lpbsbatch.TranscriptionFeature: {AppKey: lpbsbatch.SpeechApp, MeterVersion: "load-samples-v1", UnitsPerCredit: 8000,
					MaxInputBytes: lpbsbatch.MaxLPBSRequestBytes, MaxCostMicros: 37, InputUnits: fixturePCMUnits},
				lpbsbatch.PresetSynthesisFeature: {AppKey: lpbsbatch.SpeechApp, MeterVersion: "load-scalars-v1", UnitsPerCredit: 5,
					MaxInputBytes: lpbsbatch.MaxLPBSRequestBytes, MaxCostMicros: 53, InputUnits: fixturePresetUnits,
					FullDelivery: true, ValidateOutput: validateFixturePresetOutput},
			},
			Authenticate: func(r *http.Request, _, _ string) (aidoor.BatchActor, error) {
				wallet, ok := tokenWallets[consumeridentity.RequestAccessToken(r)]
				if !ok {
					return aidoor.BatchActor{}, aidoor.ErrBatchEntitlement
				}
				return aidoor.BatchActor{Account: wallet.account, Actor: wallet.actor, Tier: "free"}, nil
			},
			Sign: func(expect consumeridentity.CreditAssertionExpectation) (string, error) {
				token, _, err := signer.SignCreditAssertion(expect, 30*time.Second)
				return token, err
			},
			WorkTimeout: 12 * time.Second, DeliveryWindow: time.Minute,
		}
		server := httptest.NewServer(door)
		t.Cleanup(server.Close)
		replicas = append(replicas, server)
	}
	return pools, replicas
}

func hostedLoadSupplier(t *testing.T, byID map[string]*hostedLoadOperation, verifier consumeridentity.Verifier, wav []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var raw struct {
			OperationID   string `json:"operation_id"`
			MaxCostMicros int64  `json:"max_cost_micros"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/private/provider-routes/batch" ||
			json.NewDecoder(http.MaxBytesReader(w, r.Body, lpbsbatch.MaxGatewayRequestBytes)).Decode(&raw) != nil || byID[raw.OperationID] == nil {
			t.Error("unexpected receipt service request")
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		op := byID[raw.OperationID]
		if op.requests.Add(1) != 1 {
			t.Errorf("duplicate supplier receipt attempt for %s", op.id)
			http.Error(w, "duplicate fixture dispatch", http.StatusConflict)
			return
		}
		expect := consumeridentity.CreditAssertionExpectation{
			BusinessAccountID: op.wallet.account, ActorID: op.wallet.actor, AppKey: lpbsbatch.SpeechApp, FeatureID: op.feature,
			MaxCredits: op.reserved, MaxCostMicros: op.ceiling, Audience: consumeridentity.CreditGatewayAudience,
			OperationID: op.id, Source: consumeridentity.CreditAssertionSource,
		}
		_, err := consumeridentity.VerifyCreditAssertion(verifier, consumeridentity.RequestAccessToken(r), expect)
		if raw.MaxCostMicros != op.ceiling || err != nil {
			t.Errorf("operation %s supplier bound=%d want=%d assertion=%v", op.id, raw.MaxCostMicros, op.ceiling, err)
			http.Error(w, "unbound supplier cost", http.StatusUnauthorized)
			return
		}
		required := op.cost
		if op.group == "cap" {
			required = op.ceiling + 1
		}
		if required > raw.MaxCostMicros {
			http.Error(w, "supplier cost exceeds signed bound", http.StatusUnprocessableEntity)
			return
		}
		op.dispatches.Add(1)
		if op.group == "hot" || op.group == "cancel" {
			close(op.entered)
		}
		if op.group == "cancel" {
			<-r.Context().Done()
			op.cancelSignals.Add(1)
			close(op.canceled)
			return
		}
		timer := time.NewTimer(op.latency)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
		}
		result := aidoor.BatchResult{Language: "en", ReceiptID: "supplier-" + op.id, CostMicros: op.cost}
		if op.feature == lpbsbatch.TranscriptionFeature {
			result.Provider, result.Model, result.ProcessedSamples, result.Text = "fixture-stt", "fixture-stt-v1", op.processed, "Synthetic speech."
		} else {
			result.Provider, result.Model, result.ProcessedUnits = "fixture-tts", "fixture-tts-v1", op.processed
			result.Audio, result.Format, result.Voice = wav, lpbsbatch.PresetWAVFormat, "af_heart"
		}
		_ = json.NewEncoder(w).Encode(result)
	}
}

func hostedLoadWAV() []byte {
	const samples = 1024
	wav := make([]byte, 44+2*samples)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], lpbsbatch.PresetWAVRate)
	binary.LittleEndian.PutUint32(wav[28:], 2*lpbsbatch.PresetWAVRate)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], 2*samples)
	for index := range samples {
		binary.LittleEndian.PutUint16(wav[44+2*index:], uint16(index%32*100))
	}
	return wav
}

func verifyHostedLoadLedger(t *testing.T, db *sql.DB, operations []*hostedLoadOperation) (map[string]int64, map[string]map[string]int64) {
	t.Helper()
	result := make(map[string]int64)
	wallets := make(map[string]map[string]int64)
	for _, op := range operations {
		var phase, walletStatus, feature, scope, reservationScope string
		var capMicros, samples, charged, eventCredits, eventCost, allocations, allocatedCredits, allocatedCost, storedBytes, foreignAllocations int64
		var present, live bool
		err := db.QueryRowContext(t.Context(), `
			SELECT COALESCE(d.phase,''),COALESCE(r.status,''),COALESCE(d.feature_id,''),COALESCE(d.account_id||':'||d.actor_id||':'||d.app_key,''),
				COALESCE(r.business_account_id||':'||r.actor_identity||':'||r.app_bundle_key,''),
				COALESCE(d.max_cost_micros,0),COALESCE(d.processed_units,0),COALESCE(r.charged_amount,0),
				COALESCE(u.credits,0), COALESCE(u.cost_micros,0), (u.id IS NOT NULL),
				(SELECT COUNT(*) FROM credit_lot_allocations WHERE operation_id=requested.id),
				(SELECT COALESCE(SUM(credits),0) FROM credit_lot_allocations WHERE operation_id=requested.id),
				(SELECT COALESCE(SUM(cost_micros),0) FROM credit_lot_allocations WHERE operation_id=requested.id),
				(SELECT COUNT(*) FROM credit_lot_allocations a JOIN credit_funding_lots l ON a.lot_id=l.id
					WHERE a.operation_id=requested.id AND l.business_account_id<>$2),
				COALESCE(length(d.result_json),0),COALESCE(r.livemode,false)
			FROM (SELECT $1::text AS id) requested
			LEFT JOIN ai_batch_deliveries d ON d.operation_id=requested.id
			LEFT JOIN business_account_credit_reservations r ON r.id::text=requested.id
			LEFT JOIN business_account_usage_events u ON u.operation_id=requested.id AND u.feature_id=d.feature_id
				AND u.business_account_id=d.account_id AND u.actor_identity=d.actor_id AND u.app_bundle_key=d.app_key
		`, op.id, op.wallet.account).Scan(&phase, &walletStatus, &feature, &scope, &reservationScope, &capMicros, &samples, &charged, &eventCredits,
			&eventCost, &present, &allocations, &allocatedCredits, &allocatedCost, &foreignAllocations, &storedBytes, &live)
		require.NoError(t, err)
		require.False(t, live, op.id)
		require.Zero(t, foreignAllocations, op.id)
		requests, dispatches, cancelSignals := op.requests.Load(), op.dispatches.Load(), op.cancelSignals.Load()
		result["supplier_requests"] += int64(requests)
		result["supplier_dispatches"] += int64(dispatches)
		result["supplier_cancellations"] += int64(cancelSignals)
		result[op.group]++
		result[op.feature]++
		wallet := wallets[op.wallet.account]
		if wallet == nil {
			wallet = make(map[string]int64)
			wallets[op.wallet.account] = wallet
		}
		wallet[op.group]++
		if op.group != "denied" {
			require.Equal(t, op.ceiling, capMicros, op.id)
			require.Equal(t, op.feature, feature, op.id)
			require.Equal(t, op.wallet.account+":"+op.wallet.actor+":"+lpbsbatch.SpeechApp, scope, op.id)
			require.Equal(t, scope, reservationScope, op.id)
			wallet["admissions"]++
		}
		switch op.group {
		case "denied":
			require.Empty(t, phase, op.id)
			require.Empty(t, walletStatus, op.id)
			require.Equal(t, []int32{0, 0, 0}, []int32{requests, dispatches, cancelSignals}, op.id)
		case "cap":
			require.Equal(t, "released", phase, op.id)
			require.Equal(t, "released", walletStatus, op.id)
			require.Equal(t, []int32{1, 0, 0}, []int32{requests, dispatches, cancelSignals}, op.id)
		case "cancel":
			require.Equal(t, "released", phase, op.id)
			require.Equal(t, "released", walletStatus, op.id)
			require.Equal(t, []int32{1, 1, 1}, []int32{requests, dispatches, cancelSignals}, op.id)
		default:
			require.Equal(t, []int32{1, 1, 0}, []int32{requests, dispatches, cancelSignals}, op.id)
			require.Equal(t, "delivered", phase, op.id)
			require.Equal(t, "finalized", walletStatus, op.id)
			require.True(t, present, op.id)
			require.Equal(t, op.processed, samples, op.id)
			credits := (op.processed + op.meter - 1) / op.meter
			require.Equal(t, []int64{credits, credits, op.cost, 1, credits, op.cost},
				[]int64{charged, eventCredits, eventCost, allocations, allocatedCredits, allocatedCost}, op.id)
			result["settlements"]++
			result["credits"] += credits
			result["cost_micros"] += op.cost
			wallet["settlements"]++
			wallet["credits"] += credits
			wallet["cost_micros"] += op.cost
			continue
		}
		require.False(t, present, op.id)
		require.Equal(t, []int64{0, 0, 0, 0, 0, 0, 0, 0}, []int64{samples, charged, eventCredits, eventCost, allocations, allocatedCredits, allocatedCost, storedBytes}, op.id)
	}
	var pending, deliveries, reservations, events, allocations, remaining int64
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT
		(SELECT COUNT(*) FROM business_account_credit_reservations WHERE status NOT IN ('finalized','released')),
		(SELECT COUNT(*) FROM ai_batch_deliveries), (SELECT COUNT(*) FROM business_account_credit_reservations),
		(SELECT COUNT(*) FROM business_account_usage_events), (SELECT COUNT(*) FROM credit_lot_allocations),
		(SELECT SUM(remaining) FROM credit_funding_lots)
	`).Scan(&pending, &deliveries, &reservations, &events, &allocations, &remaining))
	require.Zero(t, pending)
	accepted := result["settlements"] + result["cancel"] + result["cap"]
	require.Equal(t, []int64{accepted, accepted, result["settlements"], result["settlements"], 10000*int64(len(wallets)) - result["credits"]},
		[]int64{deliveries, reservations, events, allocations, remaining})
	for account, wallet := range wallets {
		var settlements, credits, cost, reserved, allocations, allocatedCredits, allocatedCost, remaining, monthlyUsage int64
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT
			(SELECT COUNT(*) FROM business_account_usage_events WHERE business_account_id=$1),
			(SELECT COALESCE(SUM(credits),0) FROM business_account_usage_events WHERE business_account_id=$1),
			(SELECT COALESCE(SUM(cost_micros),0) FROM business_account_usage_events WHERE business_account_id=$1),
			(SELECT COUNT(*) FROM business_account_credit_reservations WHERE business_account_id=$1),
			(SELECT COUNT(*) FROM credit_lot_allocations a JOIN credit_funding_lots l ON a.lot_id=l.id WHERE l.business_account_id=$1),
			(SELECT COALESCE(SUM(a.credits),0) FROM credit_lot_allocations a JOIN credit_funding_lots l ON a.lot_id=l.id WHERE l.business_account_id=$1),
			(SELECT COALESCE(SUM(a.cost_micros),0) FROM credit_lot_allocations a JOIN credit_funding_lots l ON a.lot_id=l.id WHERE l.business_account_id=$1),
			(SELECT SUM(remaining) FROM credit_funding_lots WHERE business_account_id=$1),
			(SELECT COALESCE(SUM(usage_amount),0) FROM business_account_usage_records
				WHERE business_account_id=$1 AND app_bundle_key=$2 AND limit_key='ai_credits')
		`, account, lpbsbatch.SpeechApp).Scan(&settlements, &credits, &cost, &reserved, &allocations, &allocatedCredits, &allocatedCost, &remaining, &monthlyUsage))
		require.Equal(t, []int64{wallet["settlements"], wallet["credits"], wallet["cost_micros"], wallet["admissions"],
			wallet["settlements"], wallet["credits"], wallet["cost_micros"], 10000 - wallet["credits"], wallet["credits"]},
			[]int64{settlements, credits, cost, reserved, allocations, allocatedCredits, allocatedCost, remaining, monthlyUsage}, account)
		wallet["remaining_credits"] = remaining
		wallet["pending_holds"] = 0
	}
	result["pending_holds"], result["funding_allocations"], result["remaining_credits"] = pending, allocations, remaining
	return result, wallets
}
