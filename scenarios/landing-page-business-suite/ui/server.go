package main

import (
	"context"
	"encoding/json"
	"fmt"
	htmlstd "html"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	buildIdentityEnv             = "VROOLI_BUILD_IDENTITY"
	runtimeReleaseIDEnv          = "VROOLI_RUNTIME_RELEASE_ID"
	runtimeReleaseOperationIDEnv = "VROOLI_RUNTIME_RELEASE_OPERATION_ID"
	startOperationIDEnv          = "VROOLI_START_OPERATION_ID"
)

// writeUIHealth serves the Vrooli health response schema the control plane
// recognizes. A process that answers 200 with a non-conforming body is reported
// degraded ("invalid health response schema"), so the UI must speak the same
// envelope as the API: service, timestamp, and a known status.
func writeUIHealth(w http.ResponseWriter) {
	writeUIHealthStatus(w, nil)
}

func writeUIHealthStatus(w http.ResponseWriter, presentationCheck func() error) {
	response := map[string]any{
		"status":    "healthy",
		"service":   "landing-page-business-suite-ui",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"readiness": true,
	}
	if presentationCheck != nil {
		if err := presentationCheck(); err != nil {
			response["status"] = "degraded"
			response["readiness"] = false
			response["detail"] = "published presentation unavailable"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(response)
			return
		}
	}
	if identity := strings.TrimSpace(os.Getenv(buildIdentityEnv)); identity != "" {
		response["build_identity"] = identity
	}
	for key, env := range map[string]string{
		"runtime_release_id":           runtimeReleaseIDEnv,
		"runtime_release_operation_id": runtimeReleaseOperationIDEnv,
		"start_operation_id":           startOperationIDEnv,
	} {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			response[key] = value
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

func isConnectProcedurePath(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || !strings.Contains(parts[0], ".") {
		return false
	}
	for _, part := range parts {
		for _, character := range part {
			if !(character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || character == '_' || character == '.') {
				return false
			}
		}
	}
	first := parts[1][0]
	return first >= 'A' && first <= 'Z'
}

func isPublicSPARoute(path string) bool {
	switch path {
	case "/download", "/pricing", "/contact", "/privacy", "/terms", "/thank-you", "/account", "/account/security", "/account/credits":
		return true
	}
	if path == "/" || path == "/checkout" || path == "/feedback" || path == "/services/company-market-scan" || strings.HasPrefix(path, "/auth/") || strings.HasPrefix(path, "/admin") {
		return true
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return len(parts) == 2 && parts[0] == "apps" && parts[1] != "" || len(parts) == 3 && parts[0] == "apps" && parts[1] != "" && parts[2] == "download"
}

// isPageLikePath reports whether a path names a page rather than a static file.
func isPageLikePath(path string) bool {
	last := path[strings.LastIndex(path, "/")+1:]
	return !strings.Contains(last, ".")
}

// socialImageAttr matches same-origin social preview image tags in the entry document.
var socialImageAttr = regexp.MustCompile(`(<meta (?:property="og:image"|name="twitter:image") content=")\.?(/[^"]*)(")`)

func isVerificationDocument(path string) bool {
	return path == "/services/website-verification/" || path == "/services/website-verification/agents/"
}

var publicDocument = regexp.MustCompile(`^/(?:apps/[a-z0-9][a-z0-9-]*|download|contact|privacy|terms)?$`)
var placeholderHost = regexp.MustCompile(`(?i)(^|[.])example[.](com|net|org)[.]?$`)

// Never construct crawler URLs from the request host or a template placeholder.
func canonicalOrigin(base string) string {
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || placeholderHost.MatchString(parsed.Hostname()) {
		return ""
	}
	return strings.TrimRight(parsed.String(), "/")
}

type publicPage struct {
	Title, Description, Locale string
	Blocks                     []json.RawMessage
}

func loadPublicPage(ctx context.Context, base, route, visitor string) (publicPage, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	input, err := json.Marshal(map[string]string{"route": route, "visitorId": visitor})
	if err != nil {
		return publicPage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/landing_page_business_suite.v1.LandingConfigService/GetLandingConfig", strings.NewReader(string(input)))
	if err != nil {
		return publicPage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return publicPage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return publicPage{}, fmt.Errorf("presentation RPC returned %s", resp.Status)
	}
	var result struct {
		Fallback     bool
		Presentation struct {
			Mode        string
			Page        publicPage
			Diagnostics struct {
				RequestedRoute, ResolvedRoute, ResolvedRevision, ResolvedVariant, RequestedVariant, BlockDigest, Locale string
				Preview, Noindex                                                                                        bool
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&result); err != nil {
		return publicPage{}, err
	}
	p := result.Presentation
	d := p.Diagnostics
	if len(p.Page.Blocks) == 0 {
		return publicPage{}, fmt.Errorf("presentation has no blocks")
	}
	// Health checks need a readable presentation, independent of indexing policy.
	if visitor == "health" {
		return p.Page, nil
	}
	if result.Fallback || d.Preview || d.Noindex || d.RequestedVariant != "" ||
		d.RequestedRoute != route || d.ResolvedRoute != route || d.ResolvedRevision == "" || d.ResolvedVariant == "" || d.BlockDigest == "" ||
		d.Locale == "" || d.Locale != p.Page.Locale || (route != "/" && p.Mode != "app_detail") || p.Page.Title == "" || p.Page.Description == "" {
		return publicPage{}, fmt.Errorf("no published metadata for %s", route)
	}
	return p.Page, nil
}

var pageTitle = regexp.MustCompile("(?is)<title>.*?</title>")
var pageMeta = regexp.MustCompile(`(?i)<meta (?:property|name)="(?:og:|twitter:)?(title|description)" content="([^"]*)"[^>]*>`)

func applyPublicPage(document string, page publicPage) string {
	title, description := htmlstd.EscapeString(page.Title), htmlstd.EscapeString(page.Description)
	document = pageMeta.ReplaceAllStringFunc(document, func(tag string) string {
		value := title
		parts := pageMeta.FindStringSubmatchIndex(tag)
		if strings.EqualFold(tag[parts[2]:parts[3]], "description") {
			value = description
		}
		start, end := parts[4], parts[5]
		return tag[:start] + value + tag[end:]
	})
	return pageTitle.ReplaceAllStringFunc(document, func(string) string { return "<title>" + title + "</title>" })
}

func serveSPAIndex(w http.ResponseWriter, r *http.Request, root string, status int, canonicalBase, apiBase string) {
	indexPath := filepath.Join(root, "index.html")
	verification := isVerificationDocument(r.URL.Path)
	if verification {
		indexPath = filepath.Join(root, r.URL.Path, "index.html")
	}
	indexable := verification || publicDocument.MatchString(r.URL.Path)
	data, err := os.ReadFile(indexPath)
	if err != nil {
		http.Error(w, "Application not built. Run build command first.", http.StatusNotFound)
		return
	}
	html := string(data)
	if apiBase != "" && status == http.StatusOK && indexable && (r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/apps/")) && r.URL.Query().Get("variant") == "" && r.URL.Query().Get("variant_slug") == "" && r.Header.Get("X-Vrooli-Test-Mode") != "1" {
		if page, err := loadPublicPage(r.Context(), apiBase, r.URL.Path, "public-document"); err == nil {
			html = applyPublicPage(html, page)
		}
	}
	if !verification && !strings.Contains(strings.ToLower(html), "<base ") {
		html = strings.Replace(html, "<head>", "<head><base href=\"/\">", 1)
	}
	origin := canonicalOrigin(canonicalBase)
	if origin != "" {
		html = socialImageAttr.ReplaceAllString(html, "${1}"+strings.ReplaceAll(htmlstd.EscapeString(origin), "$", "$$")+"${2}${3}")
		if status == http.StatusOK && indexable {
			canonical := htmlstd.EscapeString(origin + r.URL.Path)
			tags := `<meta name="presentation-canonical-base" content="` + htmlstd.EscapeString(origin) + `"><link rel="canonical" href="` + canonical + `"><meta property="og:url" content="` + canonical + `">`
			html = strings.Replace(html, "</head>", tags+"</head>", 1)
		}
	}
	privatePreview := verification && (origin == "" || r.Header.Get("X-Vrooli-Test-Mode") == "1")
	if privatePreview || status != http.StatusOK || r.URL.Query().Get("variant") != "" || r.URL.Query().Get("variant_slug") != "" || (!indexable && r.URL.Path != "/services/company-market-scan") {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The document names hashed files, so a stale copy would ask for ones that are gone.
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, html)
}

func main() {
	port := os.Getenv("UI_PORT")
	if port == "" {
		port = "3000"
	}
	root := filepath.Join(filepath.Dir(os.Args[0]), "dist")
	if _, err := os.Stat(root); err != nil {
		root = "dist"
	}
	apiPort := os.Getenv("API_PORT")
	if apiPort == "" {
		apiPort = "8080"
	}
	apiURL, err := url.Parse("http://127.0.0.1:" + apiPort)
	if err != nil {
		log.Fatal(err)
	}
	h := newUIHandlerWithDocuments(root, httputil.NewSingleHostReverseProxy(apiURL), func() error {
		_, err := loadPublicPage(context.Background(), apiURL.String(), "/", "health")
		return err
	}, cachedCanonicalBase(apiURL.String()), apiURL.String())
	log.Printf("landing-page-business-suite UI listening on %s", port)
	log.Fatal(http.ListenAndServe(":"+port, h))
}

// cachedCanonicalBase reads the public canonical base from branding, caching it
// briefly so an entry-document request never waits on the API for long.
func cachedCanonicalBase(apiBase string) func() string {
	var (
		mu      sync.Mutex
		value   string
		fetched time.Time
	)
	client := &http.Client{Timeout: 2 * time.Second}
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if !fetched.IsZero() && time.Since(fetched) < time.Minute {
			return value
		}
		fetched = time.Now()
		request, err := http.NewRequest(http.MethodPost, apiBase+"/landing_page_business_suite.v1.BrandingService/GetPublicBranding", strings.NewReader("{}"))
		if err != nil {
			return value
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return value
		}
		defer response.Body.Close()
		var payload struct {
			Branding struct {
				CanonicalBaseURL string `json:"canonicalBaseUrl"`
			} `json:"branding"`
		}
		if response.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload) == nil {
			value = payload.Branding.CanonicalBaseURL
		}
		return value
	}
}

func newUIHandler(root string, apiProxy http.Handler) http.Handler {
	return newUIHandlerWithHealth(root, apiProxy, nil)
}

func newUIHandlerWithHealth(root string, apiProxy http.Handler, presentationCheck func() error) http.Handler {
	return newUIHandlerWithOptions(root, apiProxy, presentationCheck, nil)
}

// newUIHandlerWithOptions serves the UI. canonicalBase, when set, returns the
// operator-configured public origin used to make social preview URLs absolute.
func newUIHandlerWithOptions(root string, apiProxy http.Handler, presentationCheck func() error, canonicalBase func() string) http.Handler {
	return newUIHandlerWithDocuments(root, apiProxy, presentationCheck, canonicalBase, "")
}

func newUIHandlerWithDocuments(root string, apiProxy http.Handler, presentationCheck func() error, canonicalBase func() string, apiBase string) http.Handler {
	files := newStaticFiles(root)
	serveIndex := func(w http.ResponseWriter, r *http.Request, status int) {
		base := ""
		if canonicalBase != nil {
			base = canonicalBase()
		}
		serveSPAIndex(w, r, root, status, base, apiBase)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			writeUIHealthStatus(w, presentationCheck)
			return
		}
		// Connect procedures are mounted at the UI origin by the shared
		// scenario client. Forward only the exact Connect URL shape so SPA
		// routes and static assets remain owned by the UI server.
		// Crawler documents are owned by the API's SEO service, which renders
		// them from the configured canonical base and published routes.
		// The consumer key set is owned by the API: bundled consumers (Aquila)
		// fetch it at the public origin to verify signed leases, so the exact
		// JWKS path must reach the API or lease verification fails online.
		if isConnectProcedurePath(r.URL.Path) || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/robots.txt" || r.URL.Path == "/sitemap.xml" || r.URL.Path == "/.well-known/jwks.json" {
			apiProxy.ServeHTTP(w, r)
			return
		}
		// The UI is a client-routed application. Serve its entry document for
		// known public routes so a direct download/detail link can be opened or
		// refreshed instead of being mistaken for a missing static file.
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (r.URL.Path == "/" || isVerificationDocument(r.URL.Path)) {
			serveIndex(w, r, http.StatusOK)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if _, err := os.Stat(filepath.Join(root, filepath.Clean(r.URL.Path))); os.IsNotExist(err) {
				if isPublicSPARoute(r.URL.Path) {
					serveIndex(w, r, http.StatusOK)
					return
				}
				// An unknown page still gets the branded not-found experience,
				// but with a real 404 so crawlers never index it. Missing static
				// assets keep the plain file-server 404.
				if isPageLikePath(r.URL.Path) {
					serveIndex(w, r, http.StatusNotFound)
					return
				}
			}
		}
		if strings.HasPrefix(r.URL.Path, "/services/website-verification/sample/") {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
		files.ServeHTTP(w, r)
	})
	return h
}
