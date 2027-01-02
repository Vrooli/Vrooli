package contractscan

import (
	"strings"
	"testing"
)

func TestExtractEventBroadcastEdgesRecordsKnownBrokerAndUnknownContractSemantics(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/publisher.go", `package api
import eb "github.com/vrooli/api-core/eventbus"
type customPublisher struct{}
func (customPublisher) PublishDomainEvent(eb.DomainEvent) error { return nil }
func publish(p eb.Client, event eb.DomainEvent) { _ = p.PublishDomainEvent(nil, event) }
func publishLocal(event eb.DomainEvent) { p := eb.Client{}; _ = p.PublishDomainEvent(nil, event) }
func nestedShadow(p eb.Client, event eb.DomainEvent) { if true { p := customPublisher{}; _ = p.PublishDomainEvent(event) } }
`)
	edges, err := extractEventBroadcastEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("edges = %+v, want typed parameter and local eventbus.Client calls", edges)
	}
	for _, edge := range edges {
		if edge.Target != "vrooli-events" || edge.TargetKind != "scenario" || edge.AddressingMode != "eventbus-api-client-unresolved-address-source" || edge.Transport != "rest" {
			t.Fatalf("broadcast edge = %+v, want the known Vrooli Events broker boundary", edge)
		}
		if edge.Contract != "unknown" || edge.Schema != "packages/proto/schemas/vrooli-events/v1/domain/envelope.proto" {
			t.Fatalf("broker contract = %+v, want the known envelope schema with contract semantics unreviewed", edge)
		}
	}
}

func TestExtractEventBroadcastEdgesExcludesUnrelatedPublishMethods(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/publisher.go", `package api
import eb "github.com/vrooli/api-core/eventbus"
type customPublisher struct{}
func (customPublisher) PublishDomainEvent(eb.DomainEvent) error { return nil }
func publish(p customPublisher, event eb.DomainEvent) { _ = p.PublishDomainEvent(event) }
`)
	edges, err := extractEventBroadcastEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("unrelated method produced event edge: %+v", edges)
	}
}

func TestExtractEventBroadcastEdgesExcludesTestOnlySources(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/publisher_test.go", `package api
import "github.com/vrooli/api-core/eventbus"
func testOnly(p eventbus.Client) { _ = p.PublishDomainEvent(nil, eventbus.DomainEvent{}) }
`)
	edges, err := extractEventBroadcastEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("test source produced production edge: %+v", edges)
	}
}

func TestExtractEventBroadcastEdgesFindsCanonicalEnvelopeHTTPPublisher(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/program-runtime/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/program-runtime/api/internal/telemetry/publisher.go", `package telemetry
import (
  "context"
  "net/http"
  "strings"
  domain "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
  "google.golang.org/protobuf/encoding/protojson"
)
const packageEventPath = "/api/v1/events"
func publishWithLocalPath(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  eventPath := "/api/v1/events"
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+eventPath, strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithPackagePath(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+packageEventPath, strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithAssignedTarget(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{Source: &domain.EventSource{Scenario: "program-runtime"}}
  envelope.Target = &domain.EventTarget{Scenario: "vrooli-events"}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/events", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithOtherRecipient(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{Source: &domain.EventSource{Scenario: "program-runtime"}, Target: &domain.EventTarget{Scenario: "other-service"}}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/events", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithoutRecipient(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{Source: &domain.EventSource{Scenario: "program-runtime"}}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/events", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithAssignedOtherRecipient(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{Source: &domain.EventSource{Scenario: "program-runtime"}}
  envelope.Target = &domain.EventTarget{Scenario: "other-service"}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/events", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithQuery(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{Target: &domain.EventTarget{Scenario: "other-service"}}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events?source=program-runtime", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publishWithPathAndQueryAliases(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  eventPath := "/api/v1/events"
  querySuffix := "?source=program-runtime"
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+eventPath+querySuffix, strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func publish(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{Source: &domain.EventSource{Scenario: "program-runtime"}, Target: &domain.EventTarget{Scenario: "vrooli-events"}}
  body, err := protojson.MarshalOptions{UseProtoNames: false}.Marshal(envelope)
  if err != nil { return err }
  req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  if err != nil { return err }
  client := &http.Client{}
  response, err := client.Do(req)
  if err != nil { return err }
  return response.Body.Close()
}
`)

	edges, err := extractEventBroadcastEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 9 {
		t.Fatalf("envelope publisher edges = %+v, want canonical/path-alias and logical-recipient-independent broker boundaries", edges)
	}
	for _, edge := range edges {
		if edge.Caller != "program-runtime" || edge.Target != "vrooli-events" || edge.AddressingMode != "event-envelope-http-publisher-unresolved-address-source" || edge.Transport != "rest" {
			t.Fatalf("envelope publisher edge = %+v, want Program Runtime to the Events broker", edge)
		}
		if edge.Contract != "unknown" || edge.RecoveryPolicy != "unknown" {
			t.Fatalf("broker policy = %+v, want contract/recovery review to remain open", edge)
		}
	}
}

func TestExtractEventBroadcastEdgesRejectsGenericOrReassignedHTTPRequests(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/publisher.go", `package api
import (
  "bytes"
  "context"
  "net/http"
  "strings"
  domain "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
  "google.golang.org/protobuf/encoding/protojson"
)
type fakeClient struct{}
func (fakeClient) Do(*http.Request) (*http.Response, error) { return nil, nil }
type publisher struct { HTTPClient *http.Client }
type fakeOwner struct { HTTPClient fakeClient }
func generic(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/other", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func replaced(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  req, _ = http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/other", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func genericJSON(ctx context.Context, base string) error {
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader("{\"eventType\":\"example\"}"))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func archivePath(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events/archive", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func prefixedPath(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/prefix"+"/api/v1/events", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func repeatedRoutePath(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events"+"/api/v1/events", strings.NewReader(string(body)))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func unrelatedBody(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  _, _ = protojson.Marshal(envelope)
  other := []byte("unrelated")
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", bytes.NewReader(other))
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func mutatedURL(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  req.URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func mutatedDereferencedPointer(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  (*req).URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func mutatedAlias(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  alias := req
  alias.URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func mutatedWithContextCopy(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  clone := req.WithContext(ctx)
  clone.URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func mutatedWithExplicitDereferenceContextCopy(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  clone := (*req).WithContext(ctx)
  clone.URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func mutatedWithExplicitDereferenceClone(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  clone := (*req).Clone(ctx)
  clone.URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(clone)
  return err
}
func mutatedValueCopy(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  clone := *req
  clone.URL.Path = "/api/v1/events/archive"
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func passedAliasToUnknownHelper(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  alias := req
  mutateRequest(alias)
  client := &http.Client{}
  _, err := client.Do(req)
  return err
}
func customDo(ctx context.Context, base string, client fakeClient) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  _, err := client.Do(req)
  return err
}
func (p publisher) shadowedReceiver(ctx context.Context, base string) error {
  envelope := &domain.EventEnvelope{}
  body, _ := protojson.Marshal(envelope)
  req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/events", strings.NewReader(string(body)))
  {
    p := fakeOwner{HTTPClient: fakeClient{}}
    _, err := p.HTTPClient.Do(req)
    return err
  }
}
`)

	edges, err := extractEventBroadcastEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("unrelated or reassigned requests produced event edges: %+v", edges)
	}
}

func TestExtractEventSubscriptionEdgesFindsDiscoveredBrokerRequests(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/subscriptions.go", `package api
import (
  "context"
  net "net/http"
)
func reconcile(ctx context.Context, base string) {
  payload := map[string]any{"event_pattern": "decision.*"}
  _ = payload
  eventURL := base+"/api/v1/subscriptions?owner=caller"
  if true {
    eventURL := base+"/api/v1/generic"
    _, _ = net.NewRequestWithContext(ctx, net.MethodGet, eventURL, nil)
  }
  req, _ := net.NewRequestWithContext(ctx, net.MethodGet, eventURL, nil)
  _ = req
}
func reconcileWithPathAlias(ctx context.Context, base string) {
  payload := map[string]any{"event_pattern": "decision.*"}
  _ = payload
  eventPath := "/api/v1/subscriptions"
  eventURL := base + eventPath
  _, _ = net.NewRequestWithContext(ctx, net.MethodGet, eventURL, nil)
}
func reconcileWithQueryAlias(ctx context.Context, base string) {
  payload := map[string]any{"event_pattern": "decision.*"}
  _ = payload
  eventURL := base + "/api/v1/subscriptions"
  querySuffix := "?owner=caller"
  _, _ = net.NewRequestWithContext(ctx, net.MethodGet, eventURL+querySuffix, nil)
}
func reconcileWithReassignedPathAlias(ctx context.Context, base string) {
  payload := map[string]any{"event_pattern": "decision.*"}
  _ = payload
  eventPath := "/api/v1/subscriptions"
  eventPath = "/api/v1/generic"
  eventURL := base + eventPath
  _, _ = net.NewRequestWithContext(ctx, net.MethodGet, eventURL, nil)
}
`)
	edges, err := extractEventSubscriptionEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 3 {
		t.Fatalf("subscription edges = %+v, want direct, path-alias, and query-alias broker calls", edges)
	}
	edge := edges[0]
	if edge.Target != "vrooli-events" || edge.Transport != "rest" || edge.Contract != "unknown" || edge.RecoveryPolicy != "unknown" {
		t.Fatalf("subscription boundary facts = %+v, want known broker hop and unresolved remaining semantics", edge)
	}
}

func TestExtractEventSubscriptionEdgesRejectsGenericAndSameScenarioRoutes(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/generic.go", `package api
import "net/http"
func generic(base string) { _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions", nil) }
func genericWithMarkerString(base string) { _ = "event_pattern"; _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions", nil) }
func suffixRoute(base string) { _ = "event_pattern"; _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions/archive", nil) }
func prefixedRoute() { _ = "event_pattern"; _, _ = http.NewRequest(http.MethodGet, "https://example.invalid/prefix/api/v1/subscriptions", nil) }
func concatenatedPrefixRoute(base string) { _ = "event_pattern"; _, _ = http.NewRequest(http.MethodGet, base+"/prefix"+"/api/v1/subscriptions", nil) }
func repeatedRoutePrefix(base string) { _ = "event_pattern"; _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions"+"/api/v1/subscriptions", nil) }
func misleadingHelperArgument(base string) { _ = "event_pattern"; _, _ = http.NewRequest(http.MethodGet, buildUnrelatedURL(base, "/api/v1/subscriptions"), nil) }
`)
	writeScanFixture(t, root, "scenarios/vrooli-events/api/internal.go", `package api
import "net/http"
func internal(base string) {
  _ = "event_pattern"
  _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions", nil)
}
`)
	writeScanFixture(t, root, "scenarios/caller/api/mixed.go", `package api
import "net/http"
func realSubscriptionEvidence() { _ = "event_pattern" }
func unrelatedGenericRequest(base string) { _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions", nil) }
func unrelatedGenericRequestWithMarkerString(base string) { _ = "api-core/eventbus"; _, _ = http.NewRequest(http.MethodGet, base+"/api/v1/subscriptions", nil) }
`)
	edges, err := extractEventSubscriptionEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("generic or same-scenario route produced event edge: %+v", edges)
	}
}

func TestExtractEventSubscriptionEdgesTracksSharedClientCallsites(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/subscriptions.go", `package api
import (
  "context"
  eb "github.com/vrooli/api-core/eventbus"
)
func reconcile(ctx context.Context, base string) {
  client, err := eb.NewSubscriptionClient(base, nil)
  if err != nil { return }
  _, _ = client.ListSubscriptions(ctx, "caller")
  _ = client.EnsureNamedSubscription(ctx, eb.Subscription{Name: "answers", OwnerScenario: "caller"})
  _, _ = client.EnsureNamedSubscriptions(ctx, []eb.Subscription{{Name: "answers", OwnerScenario: "caller"}})
  _ = client.EnsureNamedSubscriptionWithExactRouteAdoption(ctx, eb.Subscription{Name: "answers", OwnerScenario: "caller"})
  _, _ = eb.NewSubscriptionClient(base, nil)
}

type customClient struct{}
func (customClient) ListSubscriptions(context.Context, string) ([]string, error) { return nil, nil }
func unrelated(client customClient, ctx context.Context) { _, _ = client.ListSubscriptions(ctx, "caller") }
`)
	edges, err := extractEventSubscriptionEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 4 || !strings.HasSuffix(edges[0].AddressingMode, "explicit-base") || edges[0].Target != "vrooli-events" || !strings.HasSuffix(edges[1].AddressingMode, "explicit-base") || edges[1].Target != "vrooli-events" || !strings.HasSuffix(edges[2].AddressingMode, "explicit-base") || edges[2].Target != "vrooli-events" || !strings.HasSuffix(edges[3].AddressingMode, "explicit-base") || edges[3].Target != "vrooli-events" {
		t.Fatalf("shared subscription client edges = %+v, want only the typed API Core call", edges)
	}
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 4 || graph.Edges[0].AddressingMode != "eventbus-subscription-client-explicit-base" || graph.Edges[1].AddressingMode != "eventbus-subscription-client-explicit-base" || graph.Edges[2].AddressingMode != "eventbus-subscription-client-explicit-base" || graph.Edges[3].AddressingMode != "eventbus-subscription-client-explicit-base" {
		t.Fatalf("shared subscription client graph edges = %+v", graph.Edges)
	}
}

func TestExtractEventSubscriptionEdgesUsesLexicalClientIdentity(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/subscriptions.go", `package api
import (
  "context"
  eb "github.com/vrooli/api-core/eventbus"
)
type customClient struct{}
func (customClient) ListSubscriptions(context.Context, string) ([]string, error) { return nil, nil }
func reconcile(ctx context.Context, base string, values []customClient) {
  client, _ := eb.NewSubscriptionClient(base, nil)
  func() { _, _ = client.ListSubscriptions(ctx, "caller") }()
  func(client customClient) { _, _ = client.ListSubscriptions(ctx, "caller") }(customClient{})
  for client := range values { _, _ = client.ListSubscriptions(ctx, "caller") }
  _, _ = client.ListSubscriptions(ctx, "caller")
}
`)
	edges, err := extractEventSubscriptionEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("subscription edges = %+v, want only closure capture and outer client calls", edges)
	}
}

func TestBoundaryGraphIncludesKnownEventbusBrokerCall(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/publisher.go", `package api
import "github.com/vrooli/api-core/eventbus"
func publish(p eventbus.Client, event eventbus.DomainEvent) { _ = p.PublishDomainEvent(nil, event) }
`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 || graph.Edges[0].Target != "vrooli-events" || graph.Edges[0].AddressingMode != "eventbus-api-client-unresolved-address-source" {
		t.Fatalf("graph edges = %+v, want the known broker call represented", graph.Edges)
	}
}

func TestRepositoryEventBroadcastInventoryIncludesKnownProducerSources(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := extractEventBroadcastEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	wantSources := []string{
		"scenarios/research-desk/api/internal/courier/hub.go",
		"scenarios/notification-hub/api/internal/integrations/events_publisher.go",
		"scenarios/program-runtime/api/internal/telemetry/publisher.go",
	}
	for _, source := range wantSources {
		found := false
		for _, edge := range edges {
			if strings.HasPrefix(edge.ID, source+":") {
				found = true
				if edge.Target != "vrooli-events" || edge.Caller == "" {
					t.Errorf("repository broadcast source did not retain known broker destination: %+v", edge)
				}
				break
			}
		}
		if !found {
			t.Errorf("production event publisher source %s absent from inventory", source)
		}
	}
}

func TestRepositoryEventSubscriptionInventoryIncludesKnownConsumers(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := extractEventSubscriptionEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 13 {
		t.Fatalf("repository subscription boundary count = %d, want 13 after named reconciliation consolidation; review added or removed production callsites: %+v", len(edges), edges)
	}
	callers := map[string]bool{}
	for _, edge := range edges {
		callers[edge.Caller] = true
	}
	if len(callers) != 8 {
		t.Fatalf("repository subscription caller count = %d, want 8; review scenario adoption", len(callers))
	}
	wantSources := []string{
		"scenarios/notification-hub/api/internal/integrations/events.go",
		"scenarios/agent-manager/api/internal/wiring/program_events.go",
		"scenarios/data-backup-manager/api/handlers/destinations/recovery_notification.go",
		"scenarios/deployment-manager/api/server/decision_subscription.go",
		"scenarios/storage-manager/api/internal/deletiongrant/events.go",
		"scenarios/swarm-manager/api/proposal_decision_wiring.go",
		"scenarios/treasury/api/internal/approval/decision_subscription.go",
		"scenarios/vrooli-autoheal/api/main.go",
	}
	for _, source := range wantSources {
		found := false
		for _, edge := range edges {
			if strings.HasPrefix(edge.ID, source+":") {
				found = true
				if edge.Target != "vrooli-events" || edge.Caller == "" {
					t.Errorf("subscription source did not retain broker destination: %+v", edge)
				}
				break
			}
		}
		if !found {
			t.Errorf("production event subscription source %s absent from inventory", source)
		}
	}
}
