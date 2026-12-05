package contractscan

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeNotificationFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationManifestParityAllowsScanFixtureWithoutScenarios(t *testing.T) {
	findings, err := NotificationManifestFindings(t.TempDir())
	if err != nil {
		t.Fatalf("empty fixture should produce no notification scan error: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("empty fixture findings = %+v", findings)
	}
}

func TestNotificationManifestParityFindingsDetectBackupCategoryDriftAndKeepOptInSeparate(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join("scenarios", "data-backup-manager", ".vrooli", "notifications.json")
	emitter := filepath.Join("scenarios", "data-backup-manager", "api", "emitter.go")
	writeNotificationFixture(t, root, manifest, `{"appDelivery":false,"categories":[]}`)
	writeNotificationFixture(t, root, emitter, `package api
import "github.com/vrooli/api-core/eventbus"
type event struct{}
var publisher publisherType
func publish() {
  publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "data-backup-manager", EventType: "data_backup_manager.sensitive_coverage.notification.v1", Payload: map[string]any{"category": "backup"}})
  _ = notice{"category": "destinations"}
  _ = notice{Category: "destinations"}
  _ = eventbus.DomainEvent{Source: "data-backup-manager", EventType: "data_backup_manager.ghost.notification.v1", Payload: map[string]any{"category": "ghost-category"}}
}

const unrelatedCategory = "destination"
const unpublishedType = "ghost.alert.notification.v1"
`)
	writeNotificationFixture(t, root, "scenarios/data-backup-manager/api/domain.go", `package api
var domainOptions = map[string]any{"category": "destinations"}
var unused = otherNotification{"category": "unrelated-category"}
type otherNotification struct { category string }
`)

	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_CATEGORY_UNDECLARED" {
		t.Fatalf("missing category findings = %+v", findings)
	}
	if findings[0].Message != `producer category "backup" is absent from its notification manifest` {
		t.Fatalf("finding = %+v", findings[0])
	}

	writeNotificationFixture(t, root, manifest, `{"appDelivery":false,"categories":[{"key":"backup"}]}`)
	findings, err = NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("category-only manifest findings = %+v", findings)
	}
}

func TestNotificationManifestParityFindsComputedBackupMigrationResultCategories(t *testing.T) {
	root := t.TempDir()
	manifest := "scenarios/data-backup-manager/.vrooli/notifications.json"
	writeNotificationFixture(t, root, manifest, `{"categories":[]}`)
	writeNotificationFixture(t, root, "scenarios/data-backup-manager/api/handlers/destinations/fresh_migration.go", `package destinations
import "github.com/vrooli/api-core/eventbus"
const completed = "backup-recovery-completed"
const paused = "backup-recovery-needs-attention"
func publish() {
  extra := map[string]string{}
  extra["result_category"] = completed + "-fresh-migration-complete"
  extra["result_category"] = paused + "-fresh-migration-paused"
  publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "data-backup-manager", EventType: "data_backup_manager.recovery.notification.v1", Payload: map[string]any{"category": "backup-recovery-needs-attention"}})
}

`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, category := range []string{"backup-recovery-completed-fresh-migration-complete", "backup-recovery-needs-attention-fresh-migration-paused"} {
		if !hasFindingMessage(findings, "INTEROP_NOTIFICATION_CATEGORY_UNDECLARED", `producer category "`+category+`" is absent from its notification manifest`) {
			t.Errorf("computed category %q missing from findings: %+v", category, findings)
		}
	}
	writeNotificationFixture(t, root, manifest, `{"categories":[{"key":"backup-recovery-completed-fresh-migration-complete"},{"key":"backup-recovery-needs-attention-fresh-migration-paused"},{"key":"backup-recovery-needs-attention"}]}`)
	findings, err = NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("declared computed categories still fail parity: %+v", findings)
	}
}

func TestNotificationPayloadCategoryConstantsRequireCanonicalEventAndPayloadUse(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "fixture.go", `package fixture
import "github.com/vrooli/api-core/eventbus"
const commitCategory = "commit-message-ready"
func published() eventbus.DomainEvent {
  payload := map[string]any{"category": commitCategory}
  return eventbus.DomainEvent{Source: "producer", EventType: "producer.commit.notification.v1", Payload: payload}
}
func unrelated() map[string]any { return map[string]any{"category": commitCategory} }
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]struct{}{}
	collectNotificationPayloadCategoryConstants(file, got, map[string]string{"commitCategory": "commit-message-ready"}, map[string]struct{}{"eventbus": {}})
	if _, ok := got["commit-message-ready"]; !ok || len(got) != 1 {
		t.Fatalf("canonical DomainEvent payload categories = %v", got)
	}
}

func TestNotificationManifestParityFindingsRequireManifestForNewEmitter(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/new-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "new-producer", EventType: "new_producer.alert.notification.v1"}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_MANIFEST_MISSING" {
		t.Fatalf("missing manifest findings = %+v", findings)
	}
}

func TestNotificationManifestParityLinksCrossFileNotificationBuilderToPublishedPayload(t *testing.T) {
	root := t.TempDir()
	manifest := "scenarios/data-backup-manager/.vrooli/notifications.json"
	writeNotificationFixture(t, root, manifest, `{"categories":[]}`)
	writeNotificationFixture(t, root, "scenarios/data-backup-manager/api/publisher.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, buildNotice()) }
`)
	writeNotificationFixture(t, root, "scenarios/data-backup-manager/api/notification.go", `package api
import "github.com/vrooli/api-core/eventbus"
const NoticeEventType = "data_backup_manager.backup.notification.v1"
func buildNotice() eventbus.DomainEvent {
  return eventbus.DomainEvent{Source: "data-backup-manager", EventType: NoticeEventType, Payload: map[string]any{"category": "backup"}}
}
func unused() {
  _ = eventbus.DomainEvent{Source: "data-backup-manager", EventType: "data_backup_manager.ghost.notification.v1", Payload: map[string]any{"category": "ghost-category"}}
  _ = otherbus.DomainEvent{Source: "data-backup-manager", EventType: "data_backup_manager.ghost.notification.v1", Payload: map[string]any{"category": "fake-eventbus-type"}}
  _ = account{Category: "destinations"}
  _ = unrelatedNotification{category: "unrelated-category"}
}
type account struct { Category string }
type unrelatedNotification struct { category string }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_CATEGORY_UNDECLARED" || findings[0].Message != `producer category "backup" is absent from its notification manifest` {
		t.Fatalf("cross-file producer findings = %+v", findings)
	}
	writeNotificationFixture(t, root, manifest, `{"categories":[{"key":"backup"}]}`)
	findings, err = NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("cross-file producer parity findings after declaration = %+v", findings)
	}
}

func TestNotificationManifestParityBindsPublishedSourceToOwningScenario(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import eb "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eb.DomainEvent{Source: "other-producer", EventType: "real_producer.alert.notification.v1"}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_SOURCE_MISMATCH" {
		t.Fatalf("source mismatch findings = %+v", findings)
	}
}

func TestNotificationManifestParityRejectsUnresolvedPublishedSource(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: sourceFromRequest, EventType: "real_producer.alert.notification.v1"}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_SOURCE_UNRESOLVED" {
		t.Fatalf("unresolved source findings = %+v", findings)
	}
}

func TestNotificationManifestParityBlocksUnresolvedQualifiedEventType(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[]}`)
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "real-producer", EventType: shared.NotificationEventType}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_TYPE_UNRESOLVED" {
		t.Fatalf("unresolved event type findings = %+v", findings)
	}
}

func TestNotificationManifestParityBlocksArbitraryRuntimeEventType(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[]}`)
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func chooseType() string { return runtimeType() }
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "real-producer", EventType: chooseNotificationType(), Payload: map[string]any{"category": "alerts"}}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_TYPE_UNRESOLVED") {
		t.Fatalf("arbitrary runtime EventType must fail closed: %+v", findings)
	}
}

func TestNotificationManifestParityBlocksBranchSensitiveEventAssignments(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[]}`)
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish(condition bool) {
  var event eventbus.DomainEvent
  if condition {
    event = eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.first.notification.v1"}
  } else {
    event = eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.second.notification.v1"}
  }
  publisher.PublishDomainEvent(ctx, event)
}
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_TYPE_UNRESOLVED") {
		t.Fatalf("branch-sensitive event assignment must fail closed: %+v", findings)
	}
}

func TestNotificationManifestParityBlocksUnresolvedPublishedCategory(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[{"key":"alerts"}]}`)
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.alert.notification.v1", Payload: map[string]any{"category": chooseCategory()}}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_CATEGORY_UNRESOLVED") {
		t.Fatalf("unresolved published category must fail closed: %+v", findings)
	}
}

func TestNotificationManifestParityResolvesCategoryThroughTypedNotice(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[{"key":"notice.waiting"},{"key":"notice.done"}]}`)
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
const waitingCategory = "notice.waiting"
const doneCategory = "notice.done"
type sessionNotice struct { Category string }
func decide(waiting bool) sessionNotice {
  if waiting { return sessionNotice{Category: waitingCategory} }
  return sessionNotice{Category: doneCategory}
}
func deliver(notice sessionNotice) {
  payload := map[string]any{"category": notice.Category}
  publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.notice.notification.v1", Payload: payload})
}
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("statically constructed typed notice should resolve category flow: %+v", findings)
	}
}

func TestNotificationManifestParityUsesEventValueAtPublicationTime(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[]}`)
	writeNotificationFixture(t, root, "scenarios/real-producer/api/emitter.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish() {
  event := eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.alert.notification.v1"}
  publisher.PublishDomainEvent(ctx, event)
  event = eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.ghost.notification.v1"}
}
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("post-publish reassignment changed event discovery: %+v", findings)
	}
}

func TestNotificationManifestParityBlocksUnsupportedProducerLanguages(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/foreign-producer/api/emitter.py", `publish_domain_event("foreign_producer.alert.notification.v1")`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_NOTIFICATION_PRODUCER_UNSUPPORTED_LANGUAGE" {
		t.Fatalf("unsupported producer findings = %+v", findings)
	}
}

func TestNotificationManifestParityFindingsRequireProducerForManifest(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/stale/.vrooli/notifications.json", `{"categories":[{"key":"orphan"}]}`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || !hasCode(findings, "INTEROP_NOTIFICATION_EMITTER_MISSING") || !hasCode(findings, "INTEROP_NOTIFICATION_CATEGORY_UNUSED") {
		t.Fatalf("stale manifest findings = %+v", findings)
	}
}

func TestNotificationManifestParityRejectsInvalidAndDuplicateCategoryKeys(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/source/.vrooli/notifications.json", `{"categories":[{"key":""},{"key":"bad key"},{"key":"valid-key"},{"key":"valid-key"}]}`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_CATEGORY_INVALID") || !hasCode(findings, "INTEROP_NOTIFICATION_CATEGORY_DUPLICATE") {
		t.Fatalf("manifest validation findings = %+v", findings)
	}
}

func TestNotificationManifestParityMatchesRepositoryProducers(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("notification manifest parity findings = %+v", findings)
	}
}

// This golden is an independent observation of the current production event
// publisher surface. It protects against a detector silently returning no
// findings because it stopped recognizing a real emitter; it is not used as
// the checker’s producer registry.
func TestNotificationProducerEventInventoryMatchesGoldenSources(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	files, err := productionNotificationGoFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]struct{}{}
	constants := notificationConstantsByDirectory(files)
	qualifiedConstants := notificationQualifiedConstantsByScenario(files)
	functions := notificationFunctionsByDirectory(files)
	eventbusAliases := notificationEventbusAliasesByDirectory(files)
	for _, file := range files {
		if !bytes.Contains(file.body, []byte("PublishDomainEvent")) {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file.path, file.body, 0)
		if err != nil {
			t.Fatal(err)
		}
		directory := filepath.ToSlash(filepath.Dir(file.rel))
		scenario := strings.TrimPrefix(file.rel, "scenarios/")
		scenario = strings.SplitN(scenario, "/", 2)[0]
		for _, event := range collectPublishedNotificationEvents(parsed, constants[directory], qualifiedConstants[scenario], functions[directory], eventbusAliases[directory]) {
			if event.source == "" {
				t.Errorf("published notification %s has no statically resolved source in %s", event.typeID, file.rel)
			}
			if got[event.source] == nil {
				got[event.source] = map[string]struct{}{}
			}
			got[event.source][event.typeID] = struct{}{}
		}
	}
	want := map[string][]string{
		"agent-manager":       {"agent_manager.coding_backup.notification.v1", "agent_manager.run.notification.v1", "agent_manager.usage.notification.v1"},
		"data-backup-manager": {"data_backup_manager.backup_health.notification.v1", "data_backup_manager.sensitive_coverage.notification.v1", "data_backup_manager.volume_recovery.notification.v1"},
		"git-control-tower":   {"git_control_tower.commit_message.notification.v1", "git_control_tower.proposal.notification.v1"},
		"research-desk":       {"research_desk.needs_you.notification.v1"},
		"system-monitor":      {"system_monitor.alert.notification.v1"},
		"web-console":         {"web_console.session.notification.v1"},
	}
	if len(got) != len(want) {
		t.Fatalf("producer source set = %v; want %v", sortedNotificationSources(got), sortedNotificationGoldenSources(want))
	}
	for source, expected := range want {
		for _, eventType := range expected {
			if _, ok := got[source][eventType]; !ok {
				t.Errorf("producer event %s/%s was not discovered", source, eventType)
			}
		}
		if len(got[source]) != len(expected) {
			t.Errorf("producer event set for %s = %v; want %v", source, got[source], expected)
		}
	}
}

// This hand-reviewed catalog is intentionally separate from the production
// producer scanner. It is checked against the committed notification manifests
// and records the category surface audited at producer callsites for E03.
var notificationSourceCategoryGolden = map[string][]string{
	"agent-manager":       {"authorization-requested", "coding-backup-switched", "run-completed", "run-failed", "usage-at-risk", "usage-back-on-track", "usage-digest", "usage-mode-ended", "usage-mode-evidence", "usage-mode-quality-drop", "usage-mode-started", "usage-mode-unreachable", "usage-will-exhaust"},
	"data-backup-manager": {"backup", "backup-exception-active", "backup-plan-disabled", "backup-recovery-completed", "backup-recovery-completed-fresh-migration-complete", "backup-recovery-needs-attention", "backup-recovery-needs-attention-fresh-migration-paused", "backup-stalled", "fresh-destination-registration-complete", "fresh-destination-registration-pending", "fresh-migration-plan-changed", "volume-mount-failed", "volume-recovery-completed", "volume-recovery-failed"},
	"git-control-tower":   {"commit-message-failed", "commit-message-ready", "proposal-received"},
	"research-desk":       {"research"},
	"system-monitor":      {"alert.cpu_usage", "alert.disk_pressure", "alert.gpu_capable_work_on_cpu", "alert.gpu_usage", "alert.investigation", "alert.memory_pressure", "alert.memory_usage", "alert.metrics_snapshot", "alert.orphaned_agents", "alert.owner_action_age", "alert.storage_writer", "alert.sustained_process_cpu", "alert.tcp_connections", "alert.unattended_heavy_job"},
	"web-console":         {"session.agent_interrupted", "session.input_needed", "session.turn_completed"},
}

func TestNotificationProducerCategoryInventoryMatchesIndependentGolden(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string][]string{}
	for source := range notificationSourceCategoryGolden {
		path := filepath.Join(root, "scenarios", source, ".vrooli", "notifications.json")
		manifest, err := readNotificationManifest(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, category := range manifest.Categories {
			actual[source] = append(actual[source], category.Key)
		}
		sort.Strings(actual[source])
	}
	if diffs := notificationCategoryGoldenDiff(notificationSourceCategoryGolden, actual); len(diffs) > 0 {
		t.Fatalf("hand-reviewed producer category catalog drifted: %s", strings.Join(diffs, "; "))
	}
	// Research Desk publishes a category for the Hub's decision courier but
	// intentionally does not opt into browser app delivery.
	research, err := readNotificationManifest(filepath.Join(root, "scenarios", "research-desk", ".vrooli", "notifications.json"))
	if err != nil {
		t.Fatal(err)
	}
	if research.AppDelivery {
		t.Fatal("Research Desk category-only producer must not gain blanket appDelivery opt-in")
	}
}

func TestNotificationProducerCategoryGoldenDetectsOmittedMapping(t *testing.T) {
	actual := map[string][]string{}
	for source, categories := range notificationSourceCategoryGolden {
		actual[source] = append([]string(nil), categories...)
	}
	actual["data-backup-manager"] = append([]string(nil), actual["data-backup-manager"][1:]...)
	if diffs := notificationCategoryGoldenDiff(notificationSourceCategoryGolden, actual); len(diffs) == 0 {
		t.Fatal("omitting a producer category mapping must fail the independent golden comparison")
	}
}

func TestNotificationProducerCategoryParityDetectsSourceMappingOmission(t *testing.T) {
	root := t.TempDir()
	writeNotificationFixture(t, root, "scenarios/real-producer/.vrooli/notifications.json", `{"categories":[{"key":"notice.waiting"}]}`)
	emitter := "scenarios/real-producer/api/emitter.go"
	writeNotificationFixture(t, root, emitter, `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.notice.notification.v1", Payload: map[string]any{"category": "notice.waiting"}}) }
`)
	findings, err := NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("baseline producer mapping findings = %+v", findings)
	}
	// Keep the event type but remove its category mapping. The manifest's
	// category must now be reported unused, proving category parity is separate
	// from producer/event-type discovery.
	writeNotificationFixture(t, root, emitter, `package api
import "github.com/vrooli/api-core/eventbus"
func publish() { publisher.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "real-producer", EventType: "real_producer.notice.notification.v1"}) }
`)
	findings, err = NotificationManifestFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_NOTIFICATION_CATEGORY_UNUSED") {
		t.Fatalf("omitted category mapping must fail while event type remains: %+v", findings)
	}
}

func notificationCategoryGoldenDiff(expected, actual map[string][]string) []string {
	var diffs []string
	for source, expectedCategories := range expected {
		want := map[string]struct{}{}
		got := map[string]struct{}{}
		for _, category := range expectedCategories {
			want[category] = struct{}{}
		}
		for _, category := range actual[source] {
			got[category] = struct{}{}
		}
		for category := range want {
			if _, ok := got[category]; !ok {
				diffs = append(diffs, source+" missing "+category)
			}
		}
		for category := range got {
			if _, ok := want[category]; !ok {
				diffs = append(diffs, source+" extra "+category)
			}
		}
	}
	for source := range actual {
		if _, ok := expected[source]; !ok {
			diffs = append(diffs, "unexpected source "+source)
		}
	}
	sort.Strings(diffs)
	return diffs
}

func sortedNotificationSources(values map[string]map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedNotificationGoldenSources(values map[string][]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func hasFindingMessage(findings []Finding, code, message string) bool {
	for _, finding := range findings {
		if finding.Code == code && finding.Message == message {
			return true
		}
	}
	return false
}

func repositoryRoot() (string, error) {
	current, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(current, ".vrooli", "repo-contract.json")); err == nil {
			return current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", os.ErrNotExist
		}
		current = parent
	}
}
