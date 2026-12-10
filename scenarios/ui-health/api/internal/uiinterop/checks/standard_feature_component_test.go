package checks

import (
	"os"
	"path/filepath"
	"testing"

	"ui-health/internal/uiinterop"
)

func writeFeatureComponentFixture(t *testing.T, root, rel, source string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFeatureOwnedComponentsAreCanonicalAndAudited(t *testing.T) {
	root := t.TempDir()
	writeFeatureComponentFixture(t, root, "ui/src/features/commitments/CommitmentCard.tsx", "export function CommitmentCard() { return <article />; }")
	writeFeatureComponentFixture(t, root, "ui/src/features/commitments/CommitmentsPage.tsx", "import { CommitmentCard } from './CommitmentCard';\nexport function CommitmentsPage() { return <CommitmentCard />; }")
	ctx := uiinterop.CheckContext{ScenarioRoot: root}

	if result := checkComponentLocation(ctx); !result.Passed {
		t.Fatalf("feature-owned component should be canonical: %+v", result.Violations)
	}
	if result := checkUnusedCustomComponent(ctx); !result.Passed {
		t.Fatalf("referenced feature-owned component should be audited without false positives: %+v", result.Violations)
	}
}

func TestUnreferencedFeatureComponentIsStillAudited(t *testing.T) {
	root := t.TempDir()
	writeFeatureComponentFixture(t, root, "ui/src/features/commitments/UnusedCard.tsx", "export function UnusedCard() { return <article />; }")
	result := checkUnusedCustomComponent(uiinterop.CheckContext{ScenarioRoot: root})
	if result.Passed || len(result.Violations) != 1 || result.Violations[0].FilePath != "ui/src/features/commitments/UnusedCard.tsx" {
		t.Fatalf("expected one unused feature component violation, got %+v", result)
	}
}

func TestFeaturePageLocalComponentsStillRequireExtraction(t *testing.T) {
	root := t.TempDir()
	writeFeatureComponentFixture(t, root, "ui/src/features/commitments/CommitmentsPage.tsx", "function CommitmentCard() { return <article />; }\nexport function CommitmentsPage() { return <CommitmentCard />; }")
	result := checkComponentLocation(uiinterop.CheckContext{ScenarioRoot: root})
	if result.Passed || len(result.Violations) != 1 || result.Violations[0].Title != "Page-local component should be extracted" {
		t.Fatalf("expected page-local component extraction violation, got %+v", result)
	}
}
