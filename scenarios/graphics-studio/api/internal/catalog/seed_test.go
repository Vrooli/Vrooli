package catalog

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func freshDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	return db
}

// TestSeedContentIsValid runs at build time over the shipped data files. Seed
// content is data now, so nothing but this test stands between a typo in a JSON
// file and an install that cannot start.
func TestSeedContentIsValid(t *testing.T) {
	require.NotContains(t, string(catalogFile), `"retune_reasons"`)
	catalog, err := loadCatalog()
	require.NoError(t, err)
	require.Equal(t, 16, catalog.Version)
	require.Len(t, catalog.Styles, 44, "the head catalog has one row for each shipped style")
	require.True(t, len(catalog.Styles) > 0 || len(catalog.Surfaces) > 0, "catalog ships neither styles nor surfaces")
	styleIDs := map[string]bool{}
	for i := range catalog.Styles {
		style := catalog.Styles[i]
		require.NoErrorf(t, validateStyle(&style), "catalog style %q is invalid", style.ID)
		require.Falsef(t, styleIDs[style.ID], "catalog contains duplicate style id %q", style.ID)
		styleIDs[style.ID] = true
	}
	for _, surface := range catalog.Surfaces {
		require.NoErrorf(t, validateSurface(surface), "catalog surface %q is invalid", surface.ID)
	}
}

// TestSeedIsIdempotent proves a restart is free. Seed runs on every start, so a
// second application that duplicated or reset rows would corrupt a live install
// on an ordinary restart.
func TestSeedIsIdempotent(t *testing.T) {
	store := NewStore(freshDB(t))
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))
	first, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)

	require.NoError(t, store.Seed(ctx))
	second, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)
	require.Equal(t, first, second)
	firstSurfaces, err := store.ListSurfaces(ctx)
	require.NoError(t, err)
	require.NoError(t, store.Seed(ctx))
	secondSurfaces, err := store.ListSurfaces(ctx)
	require.NoError(t, err)
	require.Equal(t, firstSurfaces, secondSurfaces)
}

func TestSeedListMatchesMergedCatalogIds(t *testing.T) {
	catalog, err := loadCatalog()
	require.NoError(t, err)
	store := NewStore(freshDB(t))
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))
	listed, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)
	require.Len(t, listed, 44)

	want := make(map[string]bool, len(catalog.Styles))
	for _, style := range catalog.Styles {
		want[style.ID] = true
	}
	for _, style := range listed {
		require.Truef(t, want[style.ID], "catalog list added unexpected style id %q", style.ID)
		delete(want, style.ID)
	}
	require.Empty(t, want, "catalog list omitted merged head ids")
}

func TestSeedUpsertsOnlyChangedContent(t *testing.T) {
	db := freshDB(t)
	store := NewStore(db)
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))
	_, err := db.Exec(`CREATE TABLE seed_update_counts (styles INTEGER NOT NULL, surfaces INTEGER NOT NULL);
		INSERT INTO seed_update_counts VALUES(0, 0);
		CREATE TRIGGER count_style_updates AFTER UPDATE ON backdrop_styles BEGIN UPDATE seed_update_counts SET styles=styles+1; END;
		CREATE TRIGGER count_surface_updates AFTER UPDATE ON backdrop_surfaces BEGIN UPDATE seed_update_counts SET surfaces=surfaces+1; END;`)
	require.NoError(t, err)
	require.NoError(t, store.Seed(ctx))
	var styleUpdates, surfaceUpdates int
	require.NoError(t, db.QueryRow(`SELECT styles,surfaces FROM seed_update_counts`).Scan(&styleUpdates, &surfaceUpdates))
	require.Zero(t, styleUpdates, "matching content hashes must skip style writes")
	require.Zero(t, surfaceUpdates, "matching content hashes must skip surface writes")
}

func TestSeedIncludesCurrentOfficialStoreSurfacePack(t *testing.T) {
	store := NewStore(freshDB(t))
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))
	listed, err := store.ListSurfaces(ctx)
	require.NoError(t, err)
	listedIDs := make(map[string]bool, len(listed))
	storeCount := 0
	for _, surface := range listed {
		listedIDs[surface.ID] = true
		if surface.Kind == "store" {
			storeCount++
		}
	}
	require.Equal(t, 9, storeCount, "surface listing must expose the full declared store pack")

	cases := []struct {
		id, authority, confirmedOn string
		width, height              int
	}{
		{"play.feature-graphic", "support.google.com/googleplay/android-developer/answer/9866151", "2026-11-24", 1024, 500},
		{"play.phone-screenshot", "support.google.com/googleplay/android-developer/answer/9866151", "2026-11-24", 1080, 1920},
		{"play.tablet-screenshot", "support.google.com/googleplay/android-developer/answer/9866151", "2026-11-24", 1920, 1080},
		{"app-store-iphone-dynamic-island-medium", "developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications", "2026-11-24", 1206, 2622},
		{"app-store-ipad-13-inch", "developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications", "2026-11-24", 2064, 2752},
		{"app-store-6.7-screenshot", "developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications", "2026-11-24", 1290, 2796},
		{"app-store-6.5-screenshot", "developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications", "2026-11-24", 1284, 2778},
		{"app-store-12.9-screenshot", "developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications", "2026-11-24", 2048, 2732},
		{"app-store-6.9-screenshot", "developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications", "2026-12-11", 1320, 2868},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			require.True(t, listedIDs[tc.id], "surface listing omitted seeded store record")
			surface, err := store.GetSurface(ctx, tc.id)
			require.NoError(t, err)
			require.Equal(t, "store", surface.Kind)
			require.Equal(t, tc.width, surface.Width)
			require.Equal(t, tc.height, surface.Height)
			require.Contains(t, surface.Authority, tc.authority)
			require.Equal(t, tc.confirmedOn, surface.ConfirmedOn)
			require.NotEmpty(t, surface.Placements)
		})
	}
}

func TestSeededSocialAndPosterSurfacesHaveCurrentGeometryAndFormats(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))

	cases := []struct {
		id, authority string
		width, height int
	}{
		{"social.instagram-square", "business.facebook.com/business/ads-guide", 1080, 1080},
		{"social.linkedin-single-image", "linkedin.com/help/linkedin/answer/a426534", 1200, 628},
		{"social.x-image", "business.x.com", 1200, 675},
		{"social.tiktok-in-feed", "ads.tiktok.com", 1080, 1920},
		{"poster.cover", "L13.110", 1080, 1440},
		{"poster.tall", "L13.110", 1214, 2048},
		{"poster.feed", "L13.110", 1080, 1350},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			surface, err := store.GetSurface(ctx, tc.id)
			require.NoError(t, err)
			require.Equal(t, tc.width, surface.Width)
			require.Equal(t, tc.height, surface.Height)
			require.Contains(t, surface.Authority, tc.authority)
			require.Equal(t, "2026-12-11", surface.ConfirmedOn)
			require.NotEmpty(t, surface.Formats)
			require.Greater(t, surface.DPI, 0)
		})
	}

	tiktok, err := store.GetSurface(ctx, "social.tiktok-in-feed")
	require.NoError(t, err)
	require.Len(t, tiktok.SafeZones, 2)
	require.NoError(t, ValidateTextBox(tiktok, Region{X: .2, Y: .2, Width: .3, Height: .1, Kind: "headline"}))
	require.ErrorContains(t, ValidateTextBox(tiktok, Region{X: .8, Y: .5, Width: .12, Height: .1, Kind: "headline"}), "safe_zone")
}

// TestSeedUpgradesAnOlderInstall is the defect this phase exists to close.
// `Seed` used to guard on "is the styles table empty?", so an install
// bootstrapped with four styles could never receive a fifth — the catalog, which
// this scenario's own documentation calls "the product", was frozen at whatever
// version first created the database.
func TestSeedUpgradesAnOlderInstall(t *testing.T) {
	db := freshDB(t)
	store := NewStore(db)
	ctx := context.Background()

	// An install from before seed versioning: some seed rows, no recorded
	// version, and no idea that more exist.
	require.NoError(t, store.migrate(ctx))
	require.NoError(t, store.insertStyle(ctx, Style{
		ID: "cyanotype-arcade", Name: "Old Cyanotype Arcade", Version: 1, Role: "ambient",
		Subject: "statuary_architecture", Lineage: "cyanotype", Strategy: "procedural-treated",
		Treatments: []string{"duotone"}, Placements: []string{"full_bleed"}, ContrastThreshold: 4.5,
	}, OriginSeed, 0, ""))

	require.NoError(t, store.Seed(ctx))

	styles, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)
	require.Len(t, styles, seededStyleCount(t), "an older install must receive the current catalog")

	upgraded, err := store.GetStyle(ctx, "cyanotype-arcade")
	require.NoError(t, err)
	require.Equal(t, "Cyanotype Arcade", upgraded.Name, "a seed row must be upgraded in place")
	require.NotEmpty(t, upgraded.Inks, "the upgrade must carry the new ink defaults")

	surfaces, err := store.ListSurfaces(ctx)
	require.NoError(t, err)
	require.Len(t, surfaces, seededSurfaceCount(t))

	applied, err := store.AppliedSeedVersion(ctx)
	require.NoError(t, err)
	shipped, err := SeedVersion()
	require.NoError(t, err)
	require.Equal(t, shipped, applied)
}

// TestSeedNeverOverwritesOperatorRows is the other half of upgradeability. An
// upgrade that silently discarded an operator's authored art direction would be
// a worse failure than never upgrading at all, so origin is load-bearing.
func TestSeedNeverOverwritesOperatorRows(t *testing.T) {
	db := freshDB(t)
	store := NewStore(db)
	ctx := context.Background()
	require.NoError(t, store.migrate(ctx))

	// The operator claims an id the shipped seed also uses.
	operatorStyle := Style{
		ID: "cyanotype-arcade", Name: "My Own Arcade", Version: 4, Role: "ambient",
		Subject: "statuary_architecture", Lineage: "bauhaus", Strategy: "procedural-treated",
		Treatments: []string{"posterize"}, Placements: []string{"split_panel"}, ContrastThreshold: 3.2,
		Inks:            map[string]string{"$brand.primary": "#123456"},
		TreatmentParams: map[string]string{"posterize": `{"levels":3,"dark":"$brand.primary"}`},
	}
	require.NoError(t, store.CreateStyle(ctx, operatorStyle))
	require.NoError(t, store.PutSurface(ctx, Surface{
		ID: "web.hero", Name: "My Own Hero", Kind: "product", Width: 1600, Height: 900,
		Placements: []string{"full_bleed"}, Authority: "operator", ConfirmedOn: "2026-08-12",
		Formats: []string{"image/png"}, AlphaAllowed: true, DPI: 72,
	}))

	require.NoError(t, store.Seed(ctx))

	got, err := store.GetStyle(ctx, "cyanotype-arcade")
	require.NoError(t, err)
	require.Equal(t, "My Own Arcade", got.Name, "seeding must not overwrite an operator-authored style")
	require.Equal(t, "bauhaus", got.Lineage)
	require.Equal(t, OriginOperator, got.Origin)

	surface, err := store.GetSurface(ctx, "web.hero")
	require.NoError(t, err)
	require.Equal(t, "My Own Hero", surface.Name, "seeding must not overwrite an operator-authored surface")

	// Everything else still arrives.
	styles, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)
	require.Len(t, styles, seededStyleCount(t))
}

func TestSeedUpgradesV14DatabaseAndPreservesOperatorStyle(t *testing.T) {
	db := freshDB(t)
	store := NewStore(db)
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))
	operator := Style{ID: "operator-v14-style", Name: "My v14 style", Version: 1,
		Role: "ambient", Subject: "statuary_architecture", Lineage: "bauhaus", Strategy: "procedural",
		Treatments: []string{"duotone"}, Placements: []string{"split_panel"}, ContrastThreshold: 4.5}
	require.NoError(t, store.CreateStyle(ctx, operator))

	// Reproduce the v14 install marker, row metadata and schema. v14 had no
	// content hashes, so migration must add them and reconcile each shipped id.
	_, err := db.Exec(`UPDATE backdrop_styles SET content_hash='', seed_version=14;
		UPDATE backdrop_surfaces SET content_hash='', seed_version=14;
		DELETE FROM backdrop_seed_versions;
		INSERT INTO backdrop_seed_versions(version, applied_on) VALUES(14, 'v14');
		UPDATE backdrop_styles SET name='v14 arcade' WHERE id='cyanotype-arcade';
		ALTER TABLE backdrop_styles DROP COLUMN content_hash;
		ALTER TABLE backdrop_surfaces DROP COLUMN content_hash`)
	require.NoError(t, err)

	require.NoError(t, store.Seed(ctx))
	upgraded, err := store.GetStyle(ctx, "cyanotype-arcade")
	require.NoError(t, err)
	require.Equal(t, "Cyanotype Arcade", upgraded.Name)
	gotOperator, err := store.GetStyle(ctx, operator.ID)
	require.NoError(t, err)
	require.Equal(t, operator.Name, gotOperator.Name)
	require.Equal(t, OriginOperator, gotOperator.Origin)
	applied, err := store.AppliedSeedVersion(ctx)
	require.NoError(t, err)
	require.Equal(t, 16, applied)
	styles, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)
	require.Len(t, styles, 45)
}

// TestEverySeededStyleRendersWithoutABrand is the cold-install contract stated
// as a test. It is deliberately separate from the wire-contract test: that one
// asks "will image-tools accept these bytes", this one asks "can this style
// produce bytes at all with nothing bound".
func TestEverySeededStyleRendersWithoutABrand(t *testing.T) {
	store := NewStore(freshDB(t))
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx))
	styles, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)

	for _, style := range styles {
		palette := style.EffectivePalette(nil)
		for _, op := range style.Treatments {
			params := style.TreatmentParams[op]
			for _, slot := range BrandSlots {
				if !strings.Contains(params, slot) {
					continue
				}
				require.NotEmptyf(t, palette[slot],
					"style %q op %q references %s but the effective palette cannot bind it without a brand", style.ID, op, slot)
			}
		}
	}
}

// prePlanSchema is the schema an install created before this plan actually has.
// It is reproduced verbatim rather than derived from Schema(), because the whole
// point is to migrate from what old installs hold, not from what new ones get.
//
// The `payload` column is the load-bearing detail: NOT NULL with no default. A
// migration test that starts from the current schema cannot see it, and one that
// starts from here fails immediately without the drop.
const prePlanSchema = `
CREATE TABLE IF NOT EXISTS backdrop_surfaces (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL,
  width INTEGER NOT NULL, height INTEGER NOT NULL, placements TEXT NOT NULL,
  authority TEXT NOT NULL, confirmed_on TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS backdrop_styles (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, version INTEGER NOT NULL,
  role TEXT NOT NULL, subject TEXT NOT NULL, lineage TEXT NOT NULL,
  strategy TEXT NOT NULL, treatments TEXT NOT NULL, placements TEXT NOT NULL,
  regions TEXT NOT NULL, contrast_threshold REAL NOT NULL,
  scaffold TEXT NOT NULL DEFAULT 'null', generation TEXT NOT NULL DEFAULT 'null',
  parent_id TEXT NOT NULL DEFAULT '', treatment_params TEXT NOT NULL DEFAULT '{}',
  released INTEGER NOT NULL, payload TEXT NOT NULL
);`

// TestSeedMigratesAPrePlanInstall is the test the unit suite was missing. The
// first live upgrade attempt failed with
// `NOT NULL constraint failed: backdrop_styles.payload` while every unit test
// passed, because the tests built their database from the *current* schema —
// the one shape no real upgrade starts from.
func TestSeedMigratesAPrePlanInstall(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(prePlanSchema)
	require.NoError(t, err)

	// Four styles and five surfaces: the shape the 2026-08-12 audit found on a
	// real install, frozen there because Seed() guarded on an empty table.
	for i, id := range []string{"cyanotype-arcade", "riso-horizon", "stipple-massif", "technical-field"} {
		_, err = db.Exec(`INSERT INTO backdrop_styles(id,name,version,role,subject,lineage,strategy,treatments,placements,regions,contrast_threshold,released,payload) VALUES(?,?,1,'ambient','non_representational','bauhaus','procedural-treated','["grain"]','["full_bleed"]','[]',4.5,0,'{}')`, id, "Old "+id)
		require.NoErrorf(t, err, "seeding pre-plan style %d", i)
	}
	_, err = db.Exec(`INSERT INTO backdrop_styles(id,name,version,role,subject,lineage,strategy,treatments,placements,regions,contrast_threshold,released,payload) VALUES('my-operator-style','My Operator Style',3,'ambient','non_representational','bauhaus','procedural-treated','["grain"]','["full_bleed"]','[]',4.5,0,'{}')`)
	require.NoError(t, err)

	store := NewStore(db)
	ctx := context.Background()
	require.NoError(t, store.Seed(ctx), "a pre-plan install must upgrade")

	styles, err := store.ListStyles(ctx, "", "", "", "", "")
	require.NoError(t, err)
	require.Len(t, styles, seededStyleCount(t)+1, "every seeded style plus the operator's own")

	surfaces, err := store.ListSurfaces(ctx)
	require.NoError(t, err)
	require.Len(t, surfaces, seededSurfaceCount(t), "a 5-surface install must reach the full shipped set")

	// Ambiguous legacy rows are operator-owned by default, even when their id
	// collides with a shipped seed. Migration must not infer authorship from ID.
	upgraded, err := store.GetStyle(ctx, "cyanotype-arcade")
	require.NoError(t, err)
	require.Equal(t, "Old cyanotype-arcade", upgraded.Name)
	require.Equal(t, OriginOperator, upgraded.Origin)

	// The operator's row is untouched even though it also defaulted to 'seed':
	// the current seed does not contain that id, and no row is ever deleted.
	survived, err := store.GetStyle(ctx, "my-operator-style")
	require.NoError(t, err)
	require.Equal(t, "My Operator Style", survived.Name)
	require.Equal(t, 3, survived.Version)
}

func TestSeedUpgradesUnmodifiedLegacySeedRow(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(prePlanSchema)
	require.NoError(t, err)

	catalog, err := loadCatalog()
	require.NoError(t, err)
	var legacy Style
	var operatorSurfaceID string
	var seedSurfaceID string
	for _, style := range catalog.Styles {
		if style.ID == "cyanotype-arcade" {
			legacy = style
		}
	}
	require.GreaterOrEqual(t, len(catalog.Surfaces), 2)
	operatorSurface := catalog.Surfaces[0]
	operatorSurface.Name = "Operator-authored surface"
	operatorSurfaceID = operatorSurface.ID
	_, err = db.Exec(`INSERT INTO backdrop_surfaces(id,name,kind,width,height,placements,authority,confirmed_on) VALUES(?,?,?,?,?,?,?,?)`,
		operatorSurface.ID, operatorSurface.Name, operatorSurface.Kind, operatorSurface.Width, operatorSurface.Height, mustJSON(operatorSurface.Placements), operatorSurface.Authority, operatorSurface.ConfirmedOn)
	require.NoError(t, err)
	seedSurface := catalog.Surfaces[1]
	seedSurfaceID = seedSurface.ID
	_, err = db.Exec(`INSERT INTO backdrop_surfaces(id,name,kind,width,height,placements,authority,confirmed_on) VALUES(?,?,?,?,?,?,?,?)`,
		seedSurface.ID, seedSurface.Name, seedSurface.Kind, seedSurface.Width, seedSurface.Height, mustJSON(seedSurface.Placements), seedSurface.Authority, seedSurface.ConfirmedOn)
	require.NoError(t, err)
	require.NotEmpty(t, legacy.ID)
	_, err = db.Exec(`INSERT INTO backdrop_styles(id,name,version,role,subject,lineage,strategy,treatments,placements,regions,contrast_threshold,scaffold,generation,parent_id,treatment_params,released,payload) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		legacy.ID, legacy.Name, legacy.Version, legacy.Role, legacy.Subject, legacy.Lineage, legacy.Strategy,
		mustJSON(legacy.Treatments), mustJSON(legacy.Placements), mustJSON(legacy.Regions), legacy.ContrastThreshold,
		mustJSON(legacy.Scaffold), mustJSON(legacy.Generation), legacy.ParentID, mustJSON(legacy.TreatmentParams), 1, `{}`)
	require.NoError(t, err)

	store := NewStore(db)
	require.NoError(t, store.Seed(context.Background()))
	got, err := store.GetStyle(context.Background(), legacy.ID)
	require.NoError(t, err)
	require.Equal(t, OriginSeed, got.Origin)
	require.Equal(t, "Cyanotype Arcade", got.Name)
	require.NotEmpty(t, got.Inks)
	var surfaceName string
	require.NoError(t, db.QueryRow(`SELECT name FROM backdrop_surfaces WHERE id=?`, operatorSurfaceID).Scan(&surfaceName))
	require.Equal(t, "Operator-authored surface", surfaceName)
	var origin string
	require.NoError(t, db.QueryRow(`SELECT origin FROM backdrop_surfaces WHERE id=?`, operatorSurfaceID).Scan(&origin))
	require.Equal(t, OriginOperator, origin)
	require.NoError(t, db.QueryRow(`SELECT origin FROM backdrop_surfaces WHERE id=?`, seedSurfaceID).Scan(&origin))
	require.Equal(t, OriginSeed, origin)
}

func TestSeedMigrationPreservesLegacyOperatorStyleWithSeedID(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(prePlanSchema)
	require.NoError(t, err)

	// Before origin tracking, an operator could edit a shipped style in place.
	// The legacy schema cannot distinguish that row from its shipped seed row.
	_, err = db.Exec(`INSERT INTO backdrop_styles(id,name,version,role,subject,lineage,strategy,treatments,placements,regions,contrast_threshold,released,payload) VALUES('cyanotype-arcade','Operator Cyanotype',9,'ambient','statuary_architecture','operator-edited','procedural-treated','["duotone"]','["full_bleed"]','[]',4.1,1,'{}')`)
	require.NoError(t, err)

	store := NewStore(db)
	require.NoError(t, store.Seed(context.Background()))
	got, err := store.GetStyle(context.Background(), "cyanotype-arcade")
	require.NoError(t, err)
	require.Equal(t, "Operator Cyanotype", got.Name, "migration must not replace an operator-authored legacy row")
	require.Equal(t, 9, got.Version)
	require.Equal(t, "operator-edited", got.Lineage)
}

// seededStyleCount derives the shipped style count from catalog data.
func seededStyleCount(t *testing.T) int {
	t.Helper()
	catalog, err := loadCatalog()
	require.NoError(t, err)
	return len(catalog.Styles)
}

// seededSurfaceCount derives the shipped surface count from catalog data.
func seededSurfaceCount(t *testing.T) int {
	t.Helper()
	catalog, err := loadCatalog()
	require.NoError(t, err)
	return len(catalog.Surfaces)
}
