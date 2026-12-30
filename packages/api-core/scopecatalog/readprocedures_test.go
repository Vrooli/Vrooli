package scopecatalog

import (
	"reflect"
	"testing"
)

func TestReadProceduresProjectsExplicitReadOnlyBindingsAndOmissions(t *testing.T) {
	catalog := Catalog{
		Scopes: []Scope{
			{Scenario: "change-feed", Service: "ChangeFeedService", Method: "WatchChanges", Effect: EffectRead, Value: "change-feed:read", Command: "changes/watch", RunEligible: true},
			{Scenario: "archive-feed", Service: "ChangeFeedService", Method: "WatchChanges", Effect: EffectRead, Value: "archive-feed:read"},
			{Scenario: "other-method", Service: "ChangeFeedService", Method: "PublishChange", Effect: EffectRead, Value: "other-method:read"},
			{Scenario: "other-service", Service: "OtherService", Method: "WatchChanges", Effect: EffectRead, Value: "other-service:read"},
		},
		OmittedResolutions: []OmittedResolution{
			{Scenario: "feed-reader", Service: "ChangeFeedService", Method: "WatchChanges", Scope: "feed-reader:read", Effect: EffectRead, Reason: "explicit read omission"},
		},
	}

	got := catalog.ReadProcedures("ChangeFeedService", "WatchChanges")
	want := map[string]string{
		"change-feed":  "change-feed:read",
		"archive-feed": "archive-feed:read",
		"feed-reader":  "feed-reader:read",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReadProcedures() = %#v, want %#v", got, want)
	}
}

func TestReadProceduresExcludesNonReadOnlyAndInvalidDeclarations(t *testing.T) {
	const service = "ChangeFeedService"
	const method = "WatchChanges"
	readScope := func(scenario string) Scope {
		return Scope{Scenario: scenario, Service: service, Method: method, Effect: EffectRead, Value: scenario + ":read"}
	}
	readOmission := func(scenario string) OmittedResolution {
		return OmittedResolution{Scenario: scenario, Service: service, Method: method, Scope: scenario + ":read", Effect: EffectRead}
	}

	tests := []struct {
		name         string
		catalog      Catalog
		want         map[string]string
		wantExcluded []string
	}{
		{
			name: "write binding",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "demo", Service: service, Method: method, Effect: EffectWrite, Value: "demo:write",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "destructive binding",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "demo", Service: service, Method: method, Effect: EffectDestructive, Value: "demo:destructive",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "write omitted resolution",
			catalog: Catalog{OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "demo:write", Effect: EffectWrite,
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "destructive omitted resolution",
			catalog: Catalog{OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "demo:destructive", Effect: EffectDestructive,
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "undeclared default omitted resolution",
			catalog: Catalog{OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "demo:read",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "malformed value despite read effect",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "demo", Service: service, Method: method, Effect: EffectRead, Value: "demo",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "mismatched canonical value",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "demo", Service: service, Method: method, Effect: EffectRead, Value: "other:read",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "malformed omitted scope despite read effect",
			catalog: Catalog{OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "demo:read:extra", Effect: EffectRead,
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "wildcard binding value",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "demo", Service: service, Method: method, Effect: EffectRead, Value: "demo:*",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "wildcard omitted scope",
			catalog: Catalog{OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "*:read", Effect: EffectRead,
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "malformed scenario name",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "demo:extra", Service: service, Method: method, Effect: EffectRead, Value: "demo:extra:read",
			}}},
			want: map[string]string{},
		},
		{
			name: "wildcard scenario name",
			catalog: Catalog{Scopes: []Scope{{
				Scenario: "*", Service: service, Method: method, Effect: EffectRead, Value: "*:read",
			}}},
			want: map[string]string{},
		},
		{
			name: "whitespace scenario name",
			catalog: Catalog{OmittedResolutions: []OmittedResolution{{
				Scenario: " demo", Service: service, Method: method, Scope: " demo:read", Effect: EffectRead,
			}}},
			want: map[string]string{},
		},
		{
			name: "conflicting read and write bindings for same scenario",
			catalog: Catalog{Scopes: []Scope{
				readScope("demo"),
				{Scenario: "demo", Service: service, Method: method, Effect: EffectWrite, Value: "demo:write"},
			}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "conflicting read and destructive omission for same scenario",
			catalog: Catalog{Scopes: []Scope{readScope("demo")}, OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "demo:destructive", Effect: EffectDestructive,
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "ambiguous read binding and undeclared default omission",
			catalog: Catalog{Scopes: []Scope{readScope("demo")}, OmittedResolutions: []OmittedResolution{{
				Scenario: "demo", Service: service, Method: method, Scope: "demo:read",
			}}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "malformed read declaration invalidates scenario with another read",
			catalog: Catalog{Scopes: []Scope{
				readScope("demo"),
				{Scenario: "demo", Service: service, Method: method, Effect: EffectRead, Value: "demo:*"},
			}},
			want:         map[string]string{},
			wantExcluded: []string{"demo"},
		},
		{
			name: "non-read declaration for another scenario does not poison explicit read",
			catalog: Catalog{Scopes: []Scope{
				readScope("readable"),
				{Scenario: "writer", Service: service, Method: method, Effect: EffectWrite, Value: "writer:write"},
			}},
			want:         map[string]string{"readable": "readable:read"},
			wantExcluded: []string{"writer"},
		},
		{
			name:    "duplicate explicit read declarations collapse",
			catalog: Catalog{Scopes: []Scope{readScope("demo")}, OmittedResolutions: []OmittedResolution{readOmission("demo")}},
			want:    map[string]string{"demo": "demo:read"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := test.catalog.ReadProcedures(service, method)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("ReadProcedures() = %#v, want %#v", got, test.want)
			}
			for _, scenario := range test.wantExcluded {
				if _, ok := got[scenario]; ok {
					t.Fatalf("invalid scenario %q was projected in %#v", scenario, got)
				}
			}
		})
	}
}

func TestReadProceduresRejectsMalformedProcedureLookup(t *testing.T) {
	catalog := Catalog{Scopes: []Scope{
		{Scenario: "demo", Service: "ChangeFeedService", Method: "WatchChanges", Effect: EffectRead, Value: "demo:read"},
		{Scenario: "wild", Service: "*", Method: "WatchChanges", Effect: EffectRead, Value: "wild:read"},
	}}
	for _, tc := range []struct{ service, method string }{
		{"", "WatchChanges"},
		{"ChangeFeedService", ""},
		{" ChangeFeedService", "WatchChanges"},
		{"ChangeFeedService", "WatchChanges "},
		{"ChangeFeedService", "Watch Changes"},
		{"*", "WatchChanges"},
		{"ChangeFeedService", "Watch:Changes"},
	} {
		got := catalog.ReadProcedures(tc.service, tc.method)
		if got == nil || len(got) != 0 {
			t.Fatalf("ReadProcedures(%q, %q) = %#v, want empty map", tc.service, tc.method, got)
		}
	}
}

func TestReadProceduresDoesNotProjectInvalidScenarioNames(t *testing.T) {
	for _, id := range []string{"../bad", "Case", "app/name", "-prefix"} {
		c := Catalog{Scopes: []Scope{{Scenario: id, Value: id + ":read", Effect: EffectRead, Service: "ChangeFeedService", Method: "WatchChanges"}}}
		if got := c.ReadProcedures("ChangeFeedService", "WatchChanges"); len(got) != 0 {
			t.Fatalf("unexpected scope for %q: %v", id, got)
		}
	}
}
