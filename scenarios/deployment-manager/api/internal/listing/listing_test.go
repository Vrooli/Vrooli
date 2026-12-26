package listing

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
)

func TestRevisionAndScope(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	s := New(db)
	ctx := t.Context()
	_, err = s.Get(ctx, "../../bad")
	require.ErrorIs(t, err, ErrInvalid)
	d, err := s.Get(ctx, "nutrition-planner")
	require.NoError(t, err)
	require.Equal(t, "Nooch", d.Name)
	require.Len(t, d.Pictures, 10)
	d.Pictures[0].Captions["de"] = "Mein Plan"
	d.Pictures[1].Hidden = true
	d.Overrides = map[string]string{"ios.short": "Dinner"}
	saved, err := s.Save(ctx, *d)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	_, err = s.Save(ctx, *d)
	require.ErrorIs(t, err, ErrConflict)
	read, err := s.Get(ctx, d.App)
	require.NoError(t, err)
	require.Equal(t, saved, read)
	read.Description = "Revised"
	updated, err := s.Save(ctx, *read)
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Revision)
	_, err = s.Save(ctx, *read)
	require.ErrorIs(t, err, ErrConflict)
	other, err := s.Get(ctx, "web-console")
	require.NoError(t, err)
	require.Equal(t, "Aquila", other.Name)
	require.Empty(t, other.Overrides)
}
func TestListingValidation(t *testing.T) {
	d := ramp.Listing{App: "example"}
	d.Keywords = strings.Repeat("é", 50)
	require.NoError(t, validate(d))
	d.Keywords += "a"
	require.ErrorIs(t, validate(d), ErrInvalid)
	d.Keywords = ""
	d.Privacy = "javascript:alert(1)"
	require.ErrorIs(t, validate(d), ErrInvalid)
	d.Privacy = "https://example.org/privacy"
	d.Facts = map[string]ramp.ListingFact{"ai": {Value: "no", Source: "shopper"}}
	require.ErrorIs(t, validate(d), ErrInvalid)
	d.Facts = nil
	d.Pictures = []ramp.ListingPicture{{ID: "one", Shape: "tall", Image: "data:image/png;base64,AAAA"}}
	require.ErrorIs(t, validate(d), ErrInvalid)
}
func TestDeclaredDraftsFitStoreCopyLimitsAndDoNotClaimReleasePictures(t *testing.T) {
	shops, err := ramp.Shops()
	require.NoError(t, err)
	for _, app := range []string{"web-console", "nutrition-planner"} {
		d, err := initial(app)
		require.NoError(t, err)
		require.NoError(t, validate(*d))
		for _, shop := range shops {
			missingPics := false
			for _, p := range Parts(d, shop) {
				require.NotContains(t, p.What, "Shorten")
				require.NotContains(t, p.What, "Add search words")
				if strings.Contains(p.What, "versioned pictures") {
					missingPics = true
				}
			}
			require.Equal(t, shop.Limits["pictures_min"] > 0, missingPics, shop.ID)
		}
	}
}

func TestShortLine(t *testing.T) {
	require.Equal(t, "Plans every meal around your", ShortLine("Plans every meal around your real week", 30))
	require.Equal(t, "🍱分", ShortLine("🍱分ける", 2))
	require.Equal(t, "full words", ShortLine("full words", 0))
}

func TestPublicPagesRequireFactsAndExcludePrivateFields(t *testing.T) {
	d := &ramp.Listing{App: "test", Revision: 3, Facts: map[string]ramp.ListingFact{"reviewer": {Value: "private", Source: "operator"}}}
	_, err := PublicPages(d)
	require.ErrorIs(t, err, ErrInvalid)
	for _, k := range []string{"collect", "sharing", "ai", "age", "deletion", "conditions", "support"} {
		d.Facts[k] = ramp.ListingFact{Value: k, Source: "operator"}
	}
	pages, err := PublicPages(d)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"listing_pages": map[string]any{"app": "test", "revision": int64(3), "collect": "collect", "sharing": "sharing", "ai": "ai", "age": "age", "deletion": "deletion", "conditions": "conditions", "support": "support"}}, pages)
}

func TestDelegatedEditUsesReviewedRevision(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	s := New(db)
	ctx := t.Context()
	proposal := ramp.Listing{App: "hidden-fixture", ListingWords: ramp.ListingWords{Short: "New copy"}}
	proposal.Price.MonthlyCents = 900
	_, err = s.SaveDelegated(ctx, proposal, nil)
	require.ErrorIs(t, err, ErrRulesUnavailable)
	_, err = s.SaveDelegated(ctx, proposal, func(_ context.Context, actions ...string) error {
		require.Equal(t, []string{"price", "words"}, actions)
		_, saveErr := s.Save(ctx, ramp.Listing{App: proposal.App, ListingWords: ramp.ListingWords{Short: "Concurrent edit"}})
		require.NoError(t, saveErr)
		return nil
	})
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.SaveDelegated(ctx, proposal, func(context.Context, ...string) error { t.Fatal("stale proposal reached permission check"); return nil })
	require.ErrorIs(t, err, ErrConflict)
	current, err := s.Get(ctx, proposal.App)
	require.NoError(t, err)
	require.Equal(t, "Concurrent edit", current.Short)
	require.Zero(t, current.Price.MonthlyCents)
}

func TestTranslatedLineRespectsDestinationLimit(t *testing.T) {
	shop := ramp.Shop{ID: "test", Limits: map[string]int{"short": 5}}
	d := &ramp.Listing{ListingWords: ramp.ListingWords{Short: "Easy meals"}, Translations: map[string]ramp.ListingWords{"es": {Short: "Una cena"}}, Overrides: map[string]string{"test.short": "Meals", "test.short.es": "🍱🍱🍱🍱🍱🍱"}}
	require.Equal(t, "Meals", shopFields(d, shop)["short"])
	parts := Parts(d, shop)
	require.Len(t, parts, 1)
	require.Equal(t, "Shorten the es line to 5 characters", parts[0].What)
	d.Overrides["test.short.es"] = "  "
	require.Equal(t, "Una", destinationLine(d, shop, "es", "Una cena"))
	require.Empty(t, Parts(d, shop))
	d.Overrides["test.short.es"] = "Old suggestion"
	d.Translations["es"] = ramp.ListingWords{Short: "Cena"}
	require.Equal(t, "Cena", destinationLine(d, shop, "es", "Cena"))
	require.Empty(t, Parts(d, shop))
}

func TestSharedAnswerUsesKeyAcrossDifferentStoreWording(t *testing.T) {
	draft := &ramp.Listing{}
	for _, question := range []string{"What do you collect?", "What data does this app use?"} {
		shop := ramp.Shop{Questions: map[string]string{"collect": question}}
		parts := Parts(draft, shop)
		require.Len(t, parts, 1)
		require.Equal(t, "collect", parts[0].QuestionID)
		require.Equal(t, question, parts[0].What)
		answered := &ramp.Listing{Facts: map[string]ramp.ListingFact{"collect": {Source: "operator", Value: "Nothing"}}}
		require.Empty(t, Parts(answered, shop))
		shop.Questions["different"] = question
		remaining := Parts(answered, shop)
		require.Len(t, remaining, 1)
		require.Equal(t, "different", remaining[0].QuestionID)
	}
}

func TestCheckCreditsOnlyPassingDestinationFields(t *testing.T) {
	shop := ramp.Shop{ID: "ios", Accepts: []string{"ios"},
		Required:  []string{"name", "short", "help", "pictures", "privacy"},
		Limits:    map[string]int{"short": 4, "name": 3, "keyword_bytes": 4, "pictures_min": 1, "pictures_max": 2},
		Questions: map[string]string{"age": "Who?", "sharing": "Share?"}}
	d := &ramp.Listing{Name: "Long", Help: " ", Privacy: "Provided",
		ListingWords: ramp.ListingWords{Short: "Fits", Keywords: "猫猫"},
		Translations: map[string]ramp.ListingWords{"de": {Short: "Länger"}},
		Overrides:    map[string]string{"ios.short.de": "Länger"},
		Facts:        map[string]ramp.ListingFact{"age": {Value: " "}, "sharing": {Value: "No"}, "other": {Value: "Yes"}},
		Pictures:     []ramp.ListingPicture{{Shape: "tall", Version: "1", Image: "preview:one"}}}
	parts, completed := Check(d, shop)
	require.Equal(t, []string{"privacy", "question:sharing"}, completed)
	var fields []string
	for _, part := range parts {
		if part.QuestionID != "" {
			require.Equal(t, "age", part.QuestionID)
			continue
		}
		fields = append(fields, part.Field)
	}
	require.Len(t, parts, 6)
	require.ElementsMatch(t, []string{"name", "short", "keywords", "help", "pictures"}, fields)
	d.Overrides["ios.name"] = "猫猫"
	delete(d.Overrides, "ios.short.de")
	d.Keywords = "猫"
	d.Help = "Provided"
	d.Facts["age"] = ramp.ListingFact{Value: "Adults"}
	d.Pictures[0].Image = "versioned.png"
	parts, completed = Check(d, shop)
	require.Empty(t, parts)
	require.Equal(t, []string{"name", "short", "help", "pictures", "privacy", "keywords", "question:age", "question:sharing"}, completed)
}

func TestPlayPageUsesOnlyCheckedDestinationText(t *testing.T) {
	shop := ramp.Shop{ID: "play", Required: []string{"name", "description"}, Limits: map[string]int{"description": 4}, Questions: map[string]string{"sharing": "Recipients?", "collect": "Collected?"}}
	d := &ramp.Listing{Name: "Original", Revision: 7, Overrides: map[string]string{"play.name": "For Play"}, Facts: map[string]ramp.ListingFact{"collect": {Value: "Email"}, "reviewer": {Value: "Private notes"}}}
	d.Description = "Too long"
	_, passed := Check(d, shop)
	page := PlayPage(d, shop, passed)
	require.EqualValues(t, 7, page.Revision)
	require.Equal(t, []PageField{{"Name", "For Play"}, {"Full description", ""}}, page.Fields)
	require.Equal(t, []PageField{{"Collected?", "Email"}, {"Recipients?", ""}}, page.Answers)
	shop.ID = "ios"
	require.Nil(t, PlayPage(d, shop, passed))
}
