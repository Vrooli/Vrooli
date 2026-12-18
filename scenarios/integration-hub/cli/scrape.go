package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/cli-core/urlpolicy"
)

const scrapeHelp = `integration-hub scrape --id CONNECTION_ID --url https://example.org/page

Scrape one HTTPS page through the owner's explicitly bound Firecrawl connection.
The target URL is sent to Firecrawl. The request asks for main-content Markdown
and may consume provider credits. Bind the connection with context page-fetch
first. The owner's Cloudflare Access assertion is read from the environment.`

func printScrapeHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, scrapeHelp)
	return err
}

func scrapeCommand(ctx context.Context, client *http.Client, base, assertion string, args []string) (any, error) {
	fs := flag.NewFlagSet("scrape", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	id := fs.String("id", "", "saved Firecrawl connection id")
	target := fs.String("url", "", "HTTPS page URL to scrape")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" || len(*id) > 128 || !validScrapeTarget(*target) {
		return nil, errors.New("scrape requires --id and one HTTPS --url")
	}
	endpoint := strings.TrimRight(base, "/") + "/api/v1/integrations/bound-scrape"
	return hubJSON(ctx, client, http.MethodPost, endpoint, assertion, map[string]string{"id": strings.TrimSpace(*id), "url": strings.TrimSpace(*target)})
}

func validScrapeTarget(raw string) bool {
	return utf8.ValidString(raw) && urlpolicy.IsPublicHTTPSPage(raw, 2048)
}
