package releases

import "testing"

func TestStagingInventoryRetirementSurvivesLaterOrder(t *testing.T) {
	f := terminalOrder(t, "cancelled")
	read := func() StagingOrders {
		t.Helper()
		orders, err := f.repo.StagingOrders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return orders
	}
	if got := read(); got.LatestID != f.id || got.LatestRetired || len(got.Retired) != 0 {
		t.Fatalf("unconfirmed retirement: %+v", got)
	}
	retirementCall(t, f.h, f.id, importQuery, 200)
	retired := read()
	server := retired.Retired["pending-server"]
	if !retired.LatestRetired || server.OperationID != f.id || !server.Matches("machine:machine-198.51.100.1") || !server.Matches("compute-manager:cm-fixture-1") || server.Matches("") || server.Matches("machine:other") {
		t.Fatalf("invalid inventory: %+v", retired)
	}
	beginNextOrder(t, f.repo, true)
	if got := read(); got.LatestID != operationIDForRelease("replacement") || got.LatestRetired || got.Retired["pending-server"] != server {
		t.Fatalf("history lost or a newer purchase was ignored: %+v", got)
	}
}
