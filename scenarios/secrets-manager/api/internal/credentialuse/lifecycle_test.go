package credentialuse

import "testing"

func TestInvalidationPreservesDomainReasonAndTerminatesLease(t *testing.T) {
	tests := []struct {
		name  string
		event Event
		want  Status
	}{
		{name: "recovery", event: InvalidateByRecovery, want: RecoveryInvalidated},
		{name: "vault", event: InvalidateByVault, want: VaultLocked},
		{name: "grant", event: InvalidateByGrant, want: GrantRevoked},
		{name: "run", event: InvalidateByRun, want: RunTerminal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Transition(Active, tt.event)
			if err != nil || got != tt.want {
				t.Fatalf("Transition(active, %s) = %s, %v; want %s", tt.event, got, err, tt.want)
			}
			if _, err := Transition(got, BeginClose); err == nil {
				t.Fatal("invalidated lease became usable for close")
			}
		})
	}
}
