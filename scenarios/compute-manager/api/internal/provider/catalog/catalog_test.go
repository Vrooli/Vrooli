package catalog_test

import (
	"slices"
	"testing"

	"compute-manager/internal/accounts"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
	"compute-manager/internal/provider/rentable"
)

// The declared scope is the only place a consumer reads what a provider can do.
// Nothing may say something its adapter does not do.
func TestADeclaredScopeMatchesItsAdapter(t *testing.T) {
	for _, d := range catalog.Implemented() {
		t.Run(d.ID, func(t *testing.T) {
			built := d.New(catalog.Conn{})
			if built == nil || built.Name() != d.ID {
				t.Fatalf("row %s builds %v", d.ID, built)
			}
			_, ends := built.(provider.SelfEnder)
			if ends != d.Scope.SelfEnds {
				t.Errorf("SelfEnds is %v, and the adapter %v", d.Scope.SelfEnds, map[bool]string{true: "ends rentals itself", false: "does not"}[ends])
			}
			// A watcher key is needed exactly when the provider does not end a
			// rental itself.
			if (d.Watch.Field == "") != d.Scope.SelfEnds {
				t.Errorf("SelfEnds is %v with a watcher key %q", d.Scope.SelfEnds, d.Watch.Field)
			}
			if (d.Look.Field != "") != d.Scope.SmallKeys {
				t.Errorf("SmallKeys is %v with a look key %q", d.Scope.SmallKeys, d.Look.Field)
			}
			if _, containers := built.(provider.ContainerHost); containers != d.Scope.Containers {
				t.Errorf("Containers is %v and the adapter says %v", d.Scope.Containers, containers)
			}
			// Whether a rental can be reached is its own declaration: renting
			// containers does not by itself make a rental unjoinable.
			if _, no := built.(provider.Unjoinable); no == d.Scope.Joinable {
				t.Errorf("Joinable is %v and the adapter says %v", d.Scope.Joinable, map[bool]string{true: "it cannot be joined", false: "it can be joined"}[no])
			}
			if _, lease := built.(provider.LeaseHost); lease != d.Scope.Lease {
				t.Errorf("Lease is %v and the adapter says %v", d.Scope.Lease, lease)
			}
			// A lease leaves nothing behind, so it is never also an imaged
			// machine that can be parked.
			if d.Scope.Lease && d.Scope.Containers == false {
				t.Error("a lease that is not a container is not declared")
			}
			// A flag about the watcher's key means nothing without one.
			if d.Watch.Field == "" && d.Scope.FullKeyOnly {
				t.Error("FullKeyOnly is set with no watcher key")
			}
			named, ok := built.(provider.DefaultImager)
			got := ""
			if ok {
				got = named.DefaultImage()
			}
			if got != d.DefaultImage {
				t.Errorf("the declared image is %q and the adapter names %q", d.DefaultImage, got)
			}
			if d.Rent.Field == "" {
				t.Error("a provider that can be rented from has no renting key")
			}
			if !d.Scope.Monthly && !d.Scope.Graphics {
				t.Error("a provider sells neither computers nor graphics computers")
			}
		})
	}
}

// Every row is one provider: a unique id, a name, and — when it has no adapter
// yet — a sentence saying what is missing.
func TestEveryRowIsOneProvider(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range catalog.All() {
		if d.ID == "" || d.Name == "" || seen[d.ID] {
			t.Errorf("row %q is not one provider", d.ID)
		}
		seen[d.ID] = true
		if d.Implemented() {
			continue
		}
		if d.Unproven == "" {
			t.Errorf("%s has no adapter and does not say what is missing", d.ID)
		}
	}
}

// One table feeds every consumer: the rentable rows and the account catalogue
// are projections of it, so neither can drift from the other.
func TestEveryConsumerReadsTheSameTable(t *testing.T) {
	var implemented, all []string
	for _, d := range catalog.All() {
		all = append(all, d.ID)
		if d.Implemented() {
			implemented = append(implemented, d.ID)
		}
	}
	var rows []string
	for _, row := range rentable.All() {
		rows = append(rows, row.ID)
	}
	if !slices.Equal(rows, implemented) {
		t.Errorf("rentable rows are %v, and the implemented rows are %v", rows, implemented)
	}
	var catalogue []string
	for _, p := range accounts.Catalogue() {
		catalogue = append(catalogue, p.ID)
	}
	if !slices.Equal(catalogue, all) {
		t.Errorf("the account catalogue is %v, and the table has %v", catalogue, all)
	}
}

// The provider a bare setup connects is one that can actually be connected.
func TestTheRecommendedProviderIsImplemented(t *testing.T) {
	first, ok := catalog.Recommended()
	if !ok || !first.Implemented() {
		t.Fatalf("recommended %v", first)
	}
}

// Joinability is its own declaration, not a consequence of what is sold. A
// container a workload can expose a port from and run a service in is joinable,
// as a decentralized lease is; a container that runs one command is not.
func TestJoinabilityIsIndependentOfWhatIsSold(t *testing.T) {
	seen := map[[2]bool]bool{}
	for _, d := range catalog.Implemented() {
		seen[[2]bool{d.Scope.Containers, d.Scope.Joinable}] = true
	}
	for _, want := range [][2]bool{{true, true}, {true, false}, {false, true}} {
		if !seen[want] {
			t.Errorf("no implemented provider is containers=%v joinable=%v", want[0], want[1])
		}
	}
}

// A lease is a rental of a workload, not a machine, so it is always something
// sold as a container and is never parked from an image.
func TestEveryLeaseIsAContainer(t *testing.T) {
	for _, d := range catalog.All() {
		if d.Scope.Lease && !d.Scope.Containers {
			t.Errorf("%s is a lease that is not a container", d.ID)
		}
	}
}
