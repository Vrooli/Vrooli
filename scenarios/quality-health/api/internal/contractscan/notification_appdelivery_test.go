package contractscan

import (
	"strings"
	"testing"
)

func TestStripNotificationUICommentsModes(t *testing.T) {
	source := `import Settings from "./Settings"; // <AppNotificationSettings />
const example = "<AppNotificationSettings /> \\\"quoted\\\"";
/* <AppNotificationSettings /> */
const rendered = <Settings />;`

	preserved := stripNotificationUICommentsPreservingStrings(source)
	if !strings.Contains(preserved, `"./Settings"`) || !strings.Contains(preserved, `<AppNotificationSettings /> \\\"quoted\\\"`) || !strings.Contains(preserved, `<Settings />`) {
		t.Fatalf("import parser did not preserve quoted strings and executable JSX: %q", preserved)
	}
	if strings.Contains(preserved, `// <AppNotificationSettings />`) || strings.Contains(preserved, `/* <AppNotificationSettings /> */`) {
		t.Fatalf("comment text survived import parsing: %q", preserved)
	}

	code := stripNotificationUICommentsAndStrings(source)
	if strings.Contains(code, `"./Settings"`) || strings.Contains(code, `<AppNotificationSettings />`) || strings.Contains(code, `// <AppNotificationSettings />`) || strings.Contains(code, `/* <AppNotificationSettings /> */`) {
		t.Fatalf("non-code text survived executable-code filtering: %q", code)
	}
	if !strings.Contains(code, `import Settings from`) || !strings.Contains(code, `const example =`) || !strings.Contains(code, `<Settings />`) {
		t.Fatalf("executable structure was lost while filtering strings: %q", code)
	}
}

func TestNotificationAppDeliveryFindingsRequireInitializerAndSettings(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/interactive/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/interactive/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
initAppNotifications();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/interactive/ui/src/App.tsx", `import { Settings } from "./Settings"; export default function App() { return <Settings />; }`)
	writeNotificationFixture(t, root, "scenarios/interactive/ui/src/Settings.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; export function Settings() { return <AppNotificationSettings />; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("complete app-delivery UI findings = %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsRequireManifestForUI(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/unregistered/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
initAppNotifications();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/unregistered/ui/src/App.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; export default function App() { return <AppNotificationSettings />; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_APP_UI_UNDECLARED" {
		t.Fatalf("undeclared app UI findings = %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsIgnoreSameNamedLocalHelpers(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/unrelated/ui/src/main.tsx", `function initAppNotifications() {} const view = <AppNotificationSettings />;`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("unrelated local helper should not count as shared app delivery: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsDoNotAcceptCommentedOutImportsOrUI(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/comment-only/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/comment-only/ui/src/main.tsx", `/*
import { initAppNotifications, AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";
initAppNotifications();
const panel = <AppNotificationSettings />;
*/
function initAppNotifications() {}
function AppNotificationSettings() {}
initAppNotifications();
const panel = <AppNotificationSettings />;
`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") || !hasCode(findings, "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING") {
		t.Fatalf("commented capability must not satisfy app-delivery gate: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsRequireSettingsSurfaceReachableFromEntry(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/orphan/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/orphan/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
initAppNotifications();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/orphan/ui/src/App.tsx", `export default function App() { return <h1>Dashboard</h1>; }`)
	writeNotificationFixture(t, root, "scenarios/orphan/ui/src/OldSettings.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; export const OldSettings = () => <AppNotificationSettings />;`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING") || hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") {
		t.Fatalf("unreachable settings component must not satisfy adoption: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsRequireExecutedInitializerAndRenderedSettings(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/dead/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/dead/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1"; import App from "./App"; import Ghost from "./Ghost"; import LazySettings from "./LazySettings"; function boot() { initAppNotifications(); } const unused = lazy(() => import("./UnusedSettings")); ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/dead/ui/src/App.tsx", `export default function App() { return <h1>Dashboard</h1>; }`)
	writeNotificationFixture(t, root, "scenarios/dead/ui/src/Ghost.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; export default function Ghost() { return <AppNotificationSettings />; }`)
	writeNotificationFixture(t, root, "scenarios/dead/ui/src/LazySettings.tsx", `import { AppNotificationSettings, initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
initAppNotifications();
export default function LazySettings() { return <AppNotificationSettings />; }`)
	writeNotificationFixture(t, root, "scenarios/dead/ui/src/UnusedSettings.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; export default function UnusedSettings() { return <AppNotificationSettings />; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") || !hasCode(findings, "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING") {
		t.Fatalf("dead initializer, ghost, and unused lazy modules must not satisfy adoption: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsIgnoreModuleNestedInitializer(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/nested-init/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/nested-init/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
function boot() {
initAppNotifications();
}
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/nested-init/ui/src/App.tsx", `export default function App() { return <h1>Dashboard</h1>; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") {
		t.Fatalf("module-nested initializer in uncalled boot function must not satisfy adoption: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsIgnoreConditionalInitializer(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/conditional-init/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/conditional-init/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
if (false)
  initAppNotifications();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/conditional-init/ui/src/App.tsx", `export default function App() { return <h1>Dashboard</h1>; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") {
		t.Fatalf("conditional initializer must not satisfy adoption: %+v", findings)
	}
	if hasTopLevelCall("if (\nfalse\n)\ninitAppNotifications();", "initAppNotifications") {
		t.Fatal("initializer in a multiline top-level condition must not satisfy module-scope execution")
	}
	if hasTopLevelCall("const boot = () =>\ninitAppNotifications();", "initAppNotifications") {
		t.Fatal("initializer in an uncalled expression-bodied arrow must not satisfy module-scope execution")
	}
}

func TestNotificationAppDeliveryFindingsIgnoreDormantFunctionsAndUnusedJSX(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/dormant/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/dormant/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
initAppNotifications();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/dormant/ui/src/App.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";
export default function App() {
  function Dormant() { return <AppNotificationSettings />; }
  const unused = <AppNotificationSettings />;
  return <h1>Dashboard</h1>;
}`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING") {
		t.Fatalf("dormant function and unused JSX must not satisfy settings: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsRequireTheRenderedRouterConfig(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/router/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/router/ui/src/main.tsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import App from "./App";
initAppNotifications();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/router/ui/src/App.tsx", `import { AppRouter } from "./Router"; export default function App() { return <AppRouter />; }`)
	writeNotificationFixture(t, root, "scenarios/router/ui/src/Router.tsx", `import { createBrowserRouter, RouterProvider } from "react-router-dom";
import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";
import { RealSettings } from "./RealSettings";
import { GhostSettings } from "./GhostSettings";
const routes = [{ path: "/settings", element: <RealSettings /> }];
const unusedRoutes = [{ path: "/ghost", element: <GhostSettings /> }];
function Dormant() { return <AppNotificationSettings />; }
export function AppRouter() { const router = createBrowserRouter(routes); return <RouterProvider router={router} />; }`)
	writeNotificationFixture(t, root, "scenarios/router/ui/src/RealSettings.tsx", `export function RealSettings() { return <h1>Settings</h1>; }`)
	writeNotificationFixture(t, root, "scenarios/router/ui/src/GhostSettings.tsx", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; export function GhostSettings() { return <AppNotificationSettings />; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING") {
		t.Fatalf("router source must follow only the config passed to the rendered RouterProvider: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsRequireDirectEntryInitialization(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/bootstrap/.vrooli/notifications.json", `{"appDelivery":true}`)
	writeNotificationFixture(t, root, "scenarios/bootstrap/ui/src/main.tsx", `import App from "./App";
import { bootstrap } from "./notifications";
bootstrap();
ReactDOM.createRoot(root).render(<App />);`)
	writeNotificationFixture(t, root, "scenarios/bootstrap/ui/src/notifications.ts", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1"; export function bootstrap() { initAppNotifications(); }`)
	writeNotificationFixture(t, root, "scenarios/bootstrap/ui/src/App.tsx", `export default function App() { return <h1>Settings</h1>; }`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") {
		t.Fatalf("only direct top-level entrypoint initialization is covered by the E03 pairing gate: %+v", findings)
	}
}

func TestNotificationAppDeliveryFindingsIgnoreCrossSourcePreferencesPanelAndTests(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/notification-hub/ui/src/Sources.tsx", `const panel = <NotificationPreferencesPanel />;`)
	writeNotificationFixture(t, root, "scenarios/stale/ui/src/settings.test.tsx", `initAppNotifications(); const view = <AppNotificationSettings />;`)
	writeNotificationFixture(t, root, "scenarios/stale/ui/src/settings.test.jsx", `import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1"; initAppNotifications();`)
	writeNotificationFixture(t, root, "scenarios/stale/ui/src/settings.spec.js", `import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1"; const view = <AppNotificationSettings />;`)
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("manager panel and test fixture should not be treated as app-delivery opt-in: %+v", findings)
	}
}

func TestNotificationAppDeliveryRepositoryPairsEveryEnabledManifest(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	findings, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("repository appDelivery/UI pairings have unresolved gaps: %+v", findings)
	}
}

func TestNotificationAppDeliveryPairingFindingsReachScanAndReadiness(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/interactive/.vrooli/notifications.json", `{"appDelivery":true}`)
	for name, run := range map[string]func(string) ([]Finding, error){
		"scan":      func(root string) ([]Finding, error) { return Scan(root) },
		"readiness": func(root string) ([]Finding, error) { return BoundaryReadinessFindings(root, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			findings, err := run(root)
			if err != nil {
				t.Fatal(err)
			}
			if !hasCode(findings, "INTEROP_NOTIFICATION_APP_INITIALIZER_MISSING") || !hasCode(findings, "INTEROP_NOTIFICATION_APP_SETTINGS_MISSING") {
				t.Fatalf("app-delivery pairing findings missing from %s: %+v", name, findings)
			}
		})
	}
}
