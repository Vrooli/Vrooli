// Package listing owns unpublished, revisioned shop windows. A saved draft is never approval.
package listing

import (
	"context"
	"database/sql"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"fmt"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Service struct{ db shared.RoutedDBTX }

func New(db shared.RoutedDBTX) *Service { return &Service{db} }

var ErrConflict = errors.New("This listing changed elsewhere. Reload it before saving.")
var ErrInvalid = errors.New("invalid listing")
var slug = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,99}$")

func (s *Service) Get(ctx context.Context, app string) (*ramp.Listing, error) {
	if !slug.MatchString(app) {
		return nil, ErrInvalid
	}
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT body FROM shop_listings WHERE app=?", app).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return initial(app)
	}
	if err != nil {
		return nil, err
	}
	var draft ramp.Listing
	if err = json.Unmarshal([]byte(raw), &draft); err != nil {
		return nil, err
	}
	return &draft, nil
}

func validate(d ramp.Listing) error {
	for _, check := range []func(ramp.Listing) error{checkSettings, checkPublicPages, checkPictures, checkTranslations} {
		if err := check(d); err != nil {
			return err
		}
	}
	return checkWords(d.ListingWords)
}

func checkSettings(d ramp.Listing) error {
	if !slug.MatchString(d.App) || d.Revision < 0 || !d.Price.ValidDraft() || !slices.Contains([]string{"", "bold", "calm", "night", "plain"}, d.Look) {
		return ErrInvalid
	}
	return nil
}

func checkPublicPages(d ramp.Listing) error {
	for _, link := range []string{d.Privacy, d.Terms, d.Help, d.Leaving} {
		if link == "" {
			continue
		}
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("%w: use an HTTPS address for public pages", ErrInvalid)
		}
	}
	for _, fact := range d.Facts {
		if fact.Source != "operator" {
			return fmt.Errorf("%w: only operator answers can be edited", ErrInvalid)
		}
	}
	return nil
}

func checkPictures(d ramp.Listing) error {
	ids := map[string]bool{}
	for _, p := range d.Pictures {
		if !slug.MatchString(p.ID) || ids[p.ID] || (p.Shape != "tall" && p.Shape != "wide") || !validImage(p.Image) {
			return fmt.Errorf("%w: check picture IDs, sizes and formats", ErrInvalid)
		}
		ids[p.ID] = true
		for _, caption := range p.Captions {
			if utf8.RuneCountInString(caption) > 44 {
				return fmt.Errorf("%w: picture captions allow 44 characters", ErrInvalid)
			}
		}
	}
	return nil
}

func checkTranslations(d ramp.Listing) error {
	for lang, words := range d.Translations {
		if lang == "en" || !slug.MatchString(lang) {
			return ErrInvalid
		}
		if err := checkWords(words); err != nil {
			return err
		}
	}
	return nil
}

func checkWords(w ramp.ListingWords) error {
	if len(w.Keywords) > 100 || utf8.RuneCountInString(w.Short) > 80 || utf8.RuneCountInString(w.Description) > 4000 {
		return fmt.Errorf("%w: allow 80 characters for one line, 4000 for the story and 100 bytes for search words", ErrInvalid)
	}
	return nil
}

func (s *Service) Save(ctx context.Context, d ramp.Listing) (*ramp.Listing, error) {
	return save(ctx, s.db, d)
}

func save(ctx context.Context, db shared.DBTX, d ramp.Listing) (*ramp.Listing, error) {
	if err := validate(d); err != nil {
		return nil, err
	}
	prev := d.Revision
	d.Revision++
	body, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if len(body) > 12<<20 {
		return nil, fmt.Errorf("%w: draft exceeds 12 MiB", ErrInvalid)
	}
	var result sql.Result
	if prev == 0 {
		result, err = db.ExecContext(ctx, "INSERT INTO shop_listings(app,revision,body) VALUES(?,?,?) ON CONFLICT(app) DO NOTHING", d.App, d.Revision, string(body))
	} else {
		result, err = db.ExecContext(ctx, "UPDATE shop_listings SET revision=?,body=? WHERE app=? AND revision=?", d.Revision, string(body), d.App, prev)
	}
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, ErrConflict
	}
	return &d, nil
}

// ShortLine uses the last whole word that fits, falling back to Unicode characters for unbroken text.
func ShortLine(text string, limit int) string {
	chars := []rune(text)
	if limit <= 0 || len(chars) <= limit {
		return text
	}
	for i := limit; i > 0; i-- {
		if unicode.IsSpace(chars[i]) {
			return strings.TrimSpace(string(chars[:i]))
		}
	}
	return string(chars[:limit])
}

// Parts compares supplied fields with this destination's rules. No draft can attest
// to the existence of a live page, a shipped picture or a completed shopper walk.
func Parts(d *ramp.Listing, shop ramp.Shop) []ramp.Part {
	parts, _ := Check(d, shop)
	return parts
}

// Check returns outstanding work and the required fields that passed all
// destination rules. A translated line can still fail after the main line fits.
func Check(d *ramp.Listing, shop ramp.Shop) ([]ramp.Part, []string) {
	if d == nil {
		d = &ramp.Listing{}
	}

	fields := shopFields(d, shop)
	parts := []ramp.Part{}
	failed := make(map[string]bool)
	need := func(key, what string) {
		failed[key] = true
		parts = append(parts, ramp.Part{Field: key, What: what, Who: "you", Minutes: 2})
	}
	for _, key := range shop.Required {
		if key == "pictures" {
			count := pictureCount(d, shop)
			if count < shop.Limits["pictures_min"] || count > shop.Limits["pictures_max"] {
				need(key, fmt.Sprintf("Choose %d to %d versioned pictures", shop.Limits["pictures_min"], shop.Limits["pictures_max"]))
			}
			continue
		}
		if strings.TrimSpace(fields[key]) == "" {
			need(key, "Add "+key)
		}
	}

	// Shops with a keyword byte limit also require search words.
	required := shop.Required
	if shop.Limits["keyword_bytes"] > 0 && !slices.Contains(required, "keywords") {
		required = append(slices.Clip(required), "keywords")
	}
	checkLimits(fields, shop, need)
	checkTranslatedLines(d, shop, need)
	completed := []string{}
	for _, key := range required {
		if !failed[key] {
			completed = append(completed, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(shop.Questions)) {
		if strings.TrimSpace(d.Facts[key].Value) != "" {
			completed = append(completed, "question:"+key)
			continue
		}
		parts = append(parts, ramp.Part{QuestionID: key, What: shop.Questions[key], Who: "you", Minutes: 2})
	}
	return parts, completed
}

func shopFields(d *ramp.Listing, shop ramp.Shop) map[string]string {
	fields := map[string]string{"name": d.Name, "short": d.Short, "description": d.Description, "category": d.Category, "brand": d.Brand, "help": d.Help, "privacy": d.Privacy, "terms": d.Terms, "leaving": d.Leaving, "keywords": d.Keywords}
	fields["short"] = destinationLine(d, shop, "en", d.Short)
	if name := d.Overrides[shop.ID+".name"]; name != "" {
		fields["name"] = name
	}
	return fields
}

// A custom line only applies while the original exceeds this shop's limit.
// Clearing the edit restores the same suggestion shown in the preview.
func destinationLine(d *ramp.Listing, shop ramp.Shop, lang, original string) string {
	suggestion := ShortLine(original, shop.Limits["short"])
	if suggestion == original {
		return original
	}
	key := shop.ID + ".short"
	if lang != "en" {
		key += "." + lang
	}
	if value := strings.TrimSpace(d.Overrides[key]); value != "" {
		return value
	}
	return suggestion
}

func checkTranslatedLines(d *ramp.Listing, shop ramp.Shop, need func(string, string)) {
	limit := shop.Limits["short"]
	if limit <= 0 {
		return
	}
	for _, lang := range slices.Sorted(maps.Keys(d.Translations)) {
		line := destinationLine(d, shop, lang, d.Translations[lang].Short)
		if utf8.RuneCountInString(line) > limit {
			need("short", fmt.Sprintf("Shorten the %s line to %d characters", lang, limit))
		}
	}
}

func pictureCount(d *ramp.Listing, shop ramp.Shop) int {
	count := 0
	for _, pic := range d.Pictures {
		if !pic.Hidden && pic.Version != "" && pic.Image != "" && !strings.HasPrefix(pic.Image, "preview:") && ((pic.Shape == "tall") == (slices.Contains(shop.Accepts, "android") || slices.Contains(shop.Accepts, "ios"))) {
			count++
		}
	}

	return count
}

func checkLimits(fields map[string]string, shop ramp.Shop, need func(string, string)) {
	for _, key := range []string{"name", "short", "description"} {
		if limit := shop.Limits[key]; limit > 0 && utf8.RuneCountInString(fields[key]) > limit {
			need(key, fmt.Sprintf("Shorten %s to %d characters", key, limit))
		}
	}
	if maxBytes := shop.Limits["keyword_bytes"]; maxBytes > 0 {
		if len(fields["keywords"]) == 0 || len(fields["keywords"]) > maxBytes {
			need("keywords", fmt.Sprintf("Add search words within %d bytes", maxBytes))
		}
		if utf8.RuneCountInString(fields["name"]) == 1 {
			need("name", "Use at least two characters for the name")
		}
	}

}
