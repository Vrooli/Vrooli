package content

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"slices"
	"strings"
	"testing"

	"landing-page-business-suite-api/internal/contracts"
)

type fakeSEOStore struct {
	branding SEOBranding
	variants map[string]SEOVariant
}

func (s fakeSEOStore) Branding() SEOBranding { return s.branding }

func (s fakeSEOStore) Variant(slug string) (SEOVariant, error) {
	variant, ok := s.variants[slug]
	if !ok {
		return SEOVariant{}, errors.New("variant not found")
	}
	return variant, nil
}

func (s fakeSEOStore) Variants() []SEOVariant {
	result := make([]SEOVariant, 0, len(s.variants))
	for _, variant := range s.variants {
		result = append(result, variant)
	}
	return result
}

func (s fakeSEOStore) UpdateVariantSEO(slug string, config contracts.VariantSEOConfig) error {
	variant, ok := s.variants[slug]
	if !ok {
		return errors.New("variant not found")
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return err
	}
	variant.SEOConfig = encoded
	s.variants[slug] = variant
	return nil
}

func TestSEOServiceAppliesBrandingAndVariantOverrides(t *testing.T) {
	canonical := "https://example.test/"
	defaultTitle := "Default title"
	config, err := json.Marshal(contracts.VariantSEOConfig{Title: "Variant title", CanonicalPath: "/variant"})
	if err != nil {
		t.Fatal(err)
	}
	service := NewSEOService(fakeSEOStore{
		branding: SEOBranding{SiteName: "Example", DefaultTitle: &defaultTitle, CanonicalBaseURL: &canonical},
		variants: map[string]SEOVariant{"variant": {Slug: "variant", SEOConfig: config}},
	}, nil)

	response, err := service.VariantSEO("variant")
	if err != nil {
		t.Fatal(err)
	}
	if response.Title != "Variant title" || response.CanonicalURL != "https://example.test/variant" {
		t.Fatalf("unexpected SEO response: %#v", response)
	}
}

func TestSEOServiceUpdatesVariantSEOThroughStoreSeam(t *testing.T) {
	store := fakeSEOStore{variants: map[string]SEOVariant{"variant": {Slug: "variant"}}}
	service := NewSEOService(store, nil)
	if err := service.UpdateVariantSEO("variant", contracts.VariantSEOConfig{Title: "Updated title"}); err != nil {
		t.Fatal(err)
	}
	if got := string(store.variants["variant"].SEOConfig); !strings.Contains(got, "Updated title") {
		t.Fatalf("stored SEO config = %s, want updated title", got)
	}
}

func TestSEOServiceSitemapExcludesNoIndexVariants(t *testing.T) {
	visible, _ := json.Marshal(contracts.VariantSEOConfig{CanonicalPath: "/visible"})
	hidden, _ := json.Marshal(contracts.VariantSEOConfig{CanonicalPath: "/hidden", NoIndex: true})
	canonical := "https://example.test"
	service := NewSEOService(fakeSEOStore{
		branding: SEOBranding{CanonicalBaseURL: &canonical},
		variants: map[string]SEOVariant{
			"visible": {Slug: "visible", SEOConfig: visible},
			"hidden":  {Slug: "hidden", SEOConfig: hidden},
		},
	}, nil)

	sitemap, err := service.SitemapXML("https://attacker.test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sitemap, "https://example.test/visible") || strings.Contains(sitemap, "https://example.test/hidden") || strings.Contains(sitemap, "attacker.test") {
		t.Fatalf("sitemap visibility mismatch: %s", sitemap)
	}
}

func TestSEOServiceSitemapIsWellFormedAndEscapesLocations(t *testing.T) {
	canonical := "https://example.test"
	visible, _ := json.Marshal(contracts.VariantSEOConfig{CanonicalPath: "/offers/a&b"})
	service := NewSEOService(fakeSEOStore{branding: SEOBranding{CanonicalBaseURL: &canonical}, variants: map[string]SEOVariant{
		"offers": {Slug: "offers", SEOConfig: visible},
	}}, nil)

	sitemap, err := service.SitemapXML("")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		URLs []struct {
			Location string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(sitemap), &document); err != nil {
		t.Fatalf("sitemap is not valid XML: %v\n%s", err, sitemap)
	}
	locations := make([]string, 0, len(document.URLs))
	for _, entry := range document.URLs {
		locations = append(locations, entry.Location)
	}
	want := []string{"https://example.test/", "https://example.test/contact", "https://example.test/offers/a&b", "https://example.test/privacy", "https://example.test/services/website-verification/", "https://example.test/services/website-verification/agents/", "https://example.test/terms"}
	if !slices.Equal(locations, want) {
		t.Fatalf("decoded sitemap URLs = %#v, want %#v", locations, want)
	}
	if !strings.Contains(sitemap, "<loc>https://example.test/privacy</loc>\n    <changefreq>weekly</changefreq>\n    <priority>0.3</priority>") {
		t.Fatalf("site pages must be listed below product routes in priority:\n%s", sitemap)
	}
	if strings.Contains(sitemap, `\\n`) || strings.Contains(sitemap, `\\\"`) {
		t.Fatalf("sitemap retained literal escapes: %q", sitemap)
	}
}

func TestSEOServiceRequiresConfiguredCanonicalBase(t *testing.T) {
	service := NewSEOService(fakeSEOStore{}, nil)
	if _, err := service.SitemapXML("https://attacker.test"); !errors.Is(err, ErrCanonicalBaseURL) {
		t.Fatalf("SitemapXML error = %v, want configured canonical error", err)
	}
	robots, err := service.RobotsTXT("https://attacker.test")
	if err != nil || strings.Contains(robots, "attacker.test") || strings.Contains(robots, "Sitemap:") {
		t.Fatalf("unconfigured robots = %q, error=%v", robots, err)
	}
	if strings.Contains(robots, `\\n`) || strings.Contains(robots, "Allow: /") {
		t.Fatalf("robots is not fail-closed/decoded: %q", robots)
	}
	admin := "User-agent: Googlebot\\nDisallow: /private/\\n"
	custom := NewSEOService(fakeSEOStore{branding: SEOBranding{RobotsTxt: &admin}}, nil)
	customRobots, err := custom.RobotsTXT("https://attacker.test")
	if err != nil || customRobots != "User-agent: Googlebot\nDisallow: /private/\n" || strings.Contains(customRobots, "attacker.test") {
		t.Fatalf("custom robots was not preserved safely: %q, error=%v", customRobots, err)
	}
}

func TestSEOServiceAdvertisesCurrentSitemapWithCustomRobots(t *testing.T) {
	base := "https://vrooli.com"
	const current = "https://vrooli.com/sitemap.xml"
	custom := "User-agent: *\nDisallow: /private/\n# Sitemap: " + current + "\nSitemap: https://old.example/sitemap.xml\n"
	store := fakeSEOStore{branding: SEOBranding{CanonicalBaseURL: &base, RobotsTxt: &custom}}
	robots, err := NewSEOService(store, nil).RobotsTXT("")
	if err != nil || !hasSitemapDirective(robots, current) || !strings.HasPrefix(robots, custom) {
		t.Fatalf("robots = %q, error = %v", robots, err)
	}
	custom = "User-agent: *\nDisallow: /private/\nsitemap: " + current + " # current\n"
	robots, err = NewSEOService(store, nil).RobotsTXT("")
	if err != nil || robots != custom {
		t.Fatalf("existing canonical directive should be preserved once, got %q, error = %v", robots, err)
	}
}

func TestSEOServiceVariantCanonicalRequiresTrustedBaseAndPublicPath(t *testing.T) {
	for _, test := range []struct{ base, path, want string }{
		{" https://vrooli.com/ ", "/apps/aquila", "https://vrooli.com/apps/aquila"},
		{"https://vrooli.com", "/guides/what%3F", "https://vrooli.com/guides/what%3F"},
		{"javascript:alert(1)", "/", ""},
		{"https://vrooli.com", "//other.example/page", ""},
		{"https://vrooli.com", "/admin/branding", ""},
	} {
		config, err := json.Marshal(contracts.VariantSEOConfig{CanonicalPath: test.path})
		if err != nil {
			t.Fatal(err)
		}
		store := fakeSEOStore{
			branding: SEOBranding{CanonicalBaseURL: &test.base},
			variants: map[string]SEOVariant{"control": {Slug: "control", SEOConfig: config}},
		}
		result, err := NewSEOService(store, nil).VariantSEO("control")
		if err != nil || result.CanonicalURL != test.want {
			t.Fatalf("base %q path %q: result = %#v, error = %v", test.base, test.path, result, err)
		}
	}
}

func TestReservedCanonicalDoesNotAdvertisePlaceholder(t *testing.T) {
	for _, base := range []string{"https://example.com", "https://WWW.Example.ORG.:443/app", "http://example.net/"} {
		store := fakeSEOStore{
			branding: SEOBranding{CanonicalBaseURL: &base},
			variants: map[string]SEOVariant{"control": {Slug: "control"}},
		}
		service := NewSEOService(store, nil)
		if _, err := service.SitemapXML("https://untrusted.test"); !errors.Is(err, ErrCanonicalBaseURL) {
			t.Fatalf("sitemap for %q should require a configured canonical URL, got %v", base, err)
		}
		robots, err := service.RobotsTXT("https://untrusted.test")
		if err != nil || !strings.Contains(robots, "Disallow: /admin/") || strings.Contains(robots, "Sitemap:") {
			t.Fatalf("robots for %q = %q, error = %v", base, robots, err)
		}
		result, err := service.VariantSEO("control")
		if err != nil || result.CanonicalURL != "" {
			t.Fatalf("canonical for %q = %#v, error = %v", base, result, err)
		}
	}
}
