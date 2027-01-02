package consumercontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	ctx := CheckContext{ScenarioRoot: root}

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
	result := checkUnusedCustomComponent(CheckContext{ScenarioRoot: root})
	if result.Passed || len(result.Violations) != 1 || result.Violations[0].FilePath != "ui/src/features/commitments/UnusedCard.tsx" {
		t.Fatalf("expected one unused feature component violation, got %+v", result)
	}
}

func TestFeaturePageLocalComponentsStillRequireExtraction(t *testing.T) {
	root := t.TempDir()
	writeFeatureComponentFixture(t, root, "ui/src/features/commitments/CommitmentsPage.tsx", "function CommitmentCard() { return <article />; }\nexport function CommitmentsPage() { return <CommitmentCard />; }")
	result := checkComponentLocation(CheckContext{ScenarioRoot: root})
	if result.Passed || len(result.Violations) != 1 || result.Violations[0].Title != "Page-local component should be extracted" {
		t.Fatalf("expected page-local component extraction violation, got %+v", result)
	}
}

func TestProductionComponentReferences(t *testing.T) {
	root := t.TempDir()
	for path, src := range map[string]string{
		"components/Reader.tsx": `
 export const TIMEOUT_MS = 60_000;
 export const KEYS: readonly Key[] = [ESC_KEY];
 export const EMPTY = "none";
 export const RING_COLORS: Record<string, string> = { done: "green" };
 export const AppContext = React.createContext<Props | null>(null);
 export const Options = createContext({});
 export const GROUP_ORDER: Array<{
   id: string; label: string
 }> = [];
 /* export function Example() { return <div /> } */
 export const Memo = React.memo(() => <div />);
 export const Panel = forwardRef(() => <div />);
 export const CTA = () => <button />;
 /** Example: <Stub/> */
 export function Stub(){ return <p/> }
 export function TestOnly(){ return <p/> }
 export function Skeleton(){ return <p/> }
 export function Reader(){ return <><Skeleton/><StubExtra/></> }
 `,
		"components/AppErrorBoundary.tsx": `export function AppErrorBoundary(){ return null }
 export { AppErrorBoundary as default };`,
		"components/__tests__/harness.tsx": `export function Harness(){ return <TestOnly/> }`,
		"App.tsx": `import Boundary from "./components/AppErrorBoundary";
 import { Reader } from "./components/Reader";
 export function App(){ return <Boundary><Reader/></Boundary> }`,
	} {
		writeFeatureComponentFixture(t, root, "ui/src/"+path, src)
	}
	result := checkUnusedCustomComponent(CheckContext{ScenarioRoot: root})
	if len(result.Violations) != 5 {
		t.Fatalf("expected Memo, Panel, CTA, Stub and TestOnly: %+v", result.Violations)
	}
	for i, name := range []string{"Memo", "Panel", "CTA", "Stub", "TestOnly"} {
		if !strings.Contains(result.Violations[i].Description, " exports "+name+" ") {
			t.Fatalf("unexpected finding: %+v", result.Violations[i])
		}
	}
}
