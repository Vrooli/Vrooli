package hostedsearch

import (
	"strings"
	"testing"

	"github.com/vrooli/cli-core/keycatalog"
)

func TestBoundProviderCatalog(t *testing.T) {
	for name := range keyed {
		c, ok := keycatalog.Lookup(name)
		if !ok || c.Scope == "" {
			t.Fatalf("missing managed search connector %q", name)
		}
		if _, err := Keyed(name, "fixture", nil); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{" ", "bad\r\nvalue", "bad\x00value"} {
			if _, err := Keyed(name, key, nil); err == nil {
				t.Fatal("invalid credential accepted")
			}
		}
	}
	if _, err := Keyed("community", "fixture", nil); err == nil {
		t.Fatal("unmanaged provider accepted")
	}
}

func TestBoundInput(t *testing.T) {
	valid := BoundRequest{ID: "research", Connector: "exa", Query: "topic", Limit: 1}
	if !valid.Valid() {
		t.Fatal("valid request refused")
	}
	for _, change := range []func(*BoundRequest){
		func(r *BoundRequest) { r.ID = " " }, func(r *BoundRequest) { r.ID = strings.Repeat("x", 257) },
		func(r *BoundRequest) { r.Connector = "firecrawl-keyless" }, func(r *BoundRequest) { r.Query = " " },
		func(r *BoundRequest) { r.Query = strings.Repeat("x", 2049) }, func(r *BoundRequest) { r.Limit = 0 },
		func(r *BoundRequest) { r.Limit = 21 },
	} {
		r := valid
		change(&r)
		if r.Valid() {
			t.Fatal("invalid search request accepted")
		}
	}
}
