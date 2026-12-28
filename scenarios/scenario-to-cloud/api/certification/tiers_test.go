package certification

import "testing"

func TestTiersPartitionRequiredMatrixCells(t *testing.T) {
	m := mustMatrix(t)
	all := m.RequiredCells()
	release := RequiredCellsForTier(m, TierReleaseValidation)
	platform := RequiredCellsForTier(m, TierPlatformQualification)
	if len(release) == 0 || len(platform) == 0 {
		t.Fatalf("tier partition empty: release=%d platform=%d", len(release), len(platform))
	}
	if len(release)+len(platform) != len(all) {
		t.Fatalf("tier cells %d + %d != required %d", len(release), len(platform), len(all))
	}
	if len(release) >= len(all)/4 {
		t.Fatalf("release gate has %d of %d cells; it must stay a small per-release suite", len(release), len(all))
	}
	for _, cell := range release {
		if TierForCase(cell.CaseID) != TierReleaseValidation {
			t.Fatalf("release tier contains platform case %s", cell.CaseID)
		}
	}
	if cells := RequiredCellsForTier(m, TierDestinationValidation); len(cells) != 0 {
		t.Fatalf("destination validation must not be satisfied by static matrix cells: %d", len(cells))
	}
}
