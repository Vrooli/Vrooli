package sessions

import "testing"

func TestLivePaneDestinationSurvivesProjection(t *testing.T) {
	archived := archivedToProto(ArchivedSession{ID: "old", LiveSessionID: "live", RestoreState: RestoreStateReadOnly})
	interrupted := recoverableToProto(RecoverableSession{ID: "old", LiveSessionID: "live"})
	if archived.GetLiveSessionId() != "live" || interrupted.GetLiveSessionId() != "live" || interrupted.GetRecoverable() {
		t.Fatalf("unexpected navigation targets: %v %v", archived, interrupted)
	}
}
