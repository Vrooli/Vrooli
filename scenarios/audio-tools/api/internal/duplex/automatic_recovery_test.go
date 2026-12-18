package duplex

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActiveDuplexAutomaticallyReconcilesOnlyItsOwnerAndStopsOnClose(t *testing.T) {
	db := openJournalDB(t, filepath.Join(t.TempDir(), "duplex.sqlite"))
	journal, err := NewSQLJournal(db)
	require.NoError(t, err)
	ctx, err := WithVerifiedHumanBearer(validHumanContext(), "Bearer human-access")
	require.NoError(t, err)
	owner, err := verifiedHumanOwnerKey(ctx)
	require.NoError(t, err)
	usage := ProviderUsage{ProviderReceiptID: "automatic-provider-receipt", Provider: "provider", Model: "model", CostMicros: 15, ActiveSeconds: 3}
	add := func(id, actor string, measured bool) {
		t.Helper()
		op := JournalOperation{OperationID: id, OwnerKey: actor, ProviderID: usage.Provider, ModelID: usage.Model, BudgetMicros: 500}
		require.NoError(t, journal.Create(ctx, op))
		for _, phases := range [][2]string{{"reserve_pending", "reserved"}, {"reserved", "dispatch_pending"}, {"dispatch_pending", "dispatched"}} {
			require.NoError(t, journal.Transition(ctx, id, phases[0], phases[1], ProviderUsage{}))
		}
		if measured {
			require.NoError(t, journal.Transition(ctx, id, "dispatched", "settlement_pending", usage))
		}
	}

	var probes, settlements atomic.Int32
	var fixtureMu sync.Mutex
	fixture := &lifecycleFixture{dispatch: true}
	client, err := NewAccountCreditClient("http://lpbs.test", testAccountToken("service-access"), accountCreditDoerFunc(func(r *http.Request) (*http.Response, error) {
		id, endpoint, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, accountCreditLifecycleBasePath+"/"), "/")
		if endpoint == "recovery" {
			probes.Add(1)
			assert.Equal(t, "measured", id)
			assert.Equal(t, "Bearer human-access", r.Header.Get("Authorization"))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"reservation_id":%q,"phase":"uncertain"}`, id)))}, nil
		}
		if endpoint == "settle-usd-v1" {
			settlements.Add(1)
			var body lifecycleSettlement
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, lifecycleSettlement{ProviderReceiptID: usage.ProviderReceiptID, Provider: usage.Provider,
				Model: usage.Model, CostMicros: 15, ActiveSeconds: 3}, body)
		}
		fixtureMu.Lock()
		defer fixtureMu.Unlock()
		return fixture.Do(r)
	}))
	require.NoError(t, err)
	policy := NewAdmissionPolicy(nil, 4000, eligibleTestProvider).WithConsentVerifier(consentVerifierFixture{})
	admission := &AccountCreditAdmission{Policy: policy, Client: client.WithJournal(journal), recoveryInterval: 15 * time.Millisecond}
	coordinator, err := NewCoordinator(&fakeProvider{}, admission)
	require.NoError(t, err)
	handle, err := coordinator.Open(ctx, validAdmissionRequest())
	require.NoError(t, err)
	defer handle.Close("test-complete")
	add("foreign", "other-owner", true)
	add("unknown", owner, false)
	add("measured", owner, true)
	require.Eventually(t, func() bool {
		var phase string
		return db.QueryRow(`SELECT phase FROM duplex_accounting_operations WHERE operation_id='measured'`).Scan(&phase) == nil && phase == "settled"
	}, 2*time.Second, 5*time.Millisecond)
	require.EqualValues(t, 1, settlements.Load())
	require.EqualValues(t, 1, probes.Load())
	require.NoError(t, handle.Close("client-closed"))
	add("late", owner, true)
	require.Never(t, func() bool { return probes.Load() > 1 }, 100*time.Millisecond, 5*time.Millisecond)
}
