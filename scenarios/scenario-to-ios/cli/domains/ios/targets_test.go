package ios

import "testing"

func TestTargetRows(t *testing.T) {
	rows, err := targetRows([]byte(`{"targets":[{"label":"Mac","available":true},{"label":"Linux","available":false,"reason":"No simulator","next_action":"Use WebKit"}]}`))
	if err != nil || len(rows) != 2 || rows[0] != "Mac — available" || rows[1] != "Linux — unavailable — No simulator. Use WebKit" {
		t.Fatalf("%v: %v", rows, err)
	}
}
