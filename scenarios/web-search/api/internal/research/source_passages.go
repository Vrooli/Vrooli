package research

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"web-search/internal/evidence"
)

const (
	DefaultSourcePassageBytes = 4096
	MaxSourcePassageBytes     = 16384
)

type SourceAccessStatus string

const (
	SourceReadable           SourceAccessStatus = "readable"
	SourcePDFOnly            SourceAccessStatus = "pdf_only"
	SourceAccessRestricted   SourceAccessStatus = "access_restricted"
	SourceUnreachable        SourceAccessStatus = "unreachable"
	SourceDestinationBlocked SourceAccessStatus = "destination_blocked"
	SourceUnsupportedContent SourceAccessStatus = "unsupported_content"
	SourceContentTooLarge    SourceAccessStatus = "content_too_large"
	SourceLocatorUnavailable SourceAccessStatus = "locator_unavailable"
	SourceEmptyContent       SourceAccessStatus = "empty_content"
)

var ErrSourceEvidenceUnavailable = errors.New("exact source evidence is unavailable")

// ExactSourceFetcher performs a single HTTP observation of a selected source.
// The span, when readable, is measured in bytes of Observation.Content.
type ExactSourceFetcher interface {
	FetchExactSource(ctx context.Context, fetchURL, locator string) ExactSourceObservation
}

type ExactSourceObservation struct {
	Observation evidence.NewObservation
	Access      SourceAccessStatus
	HTTPStatus  int
	StartByte   int
	EndByte     int
}

type PinnedSource struct {
	Access           SourceAccessStatus
	RequestedURL     string
	FetchedURL       string
	Locator          string
	Receipt          evidence.Receipt
	Passage          *evidence.Passage
	PassageTruncated bool
	HTTPStatus       int
}

// PinSourcePassages retains the selected observation and pins a bounded
// passage backed by its exact extracted bytes. The caller supplies source
// identity and version in the URL.
func (s *Service) PinSourcePassages(ctx context.Context, rawURL string, maxBytes int) (PinnedSource, error) {
	rawURL = strings.TrimSpace(rawURL)
	parsed, err := url.Parse(rawURL)
	if err != nil || len(rawURL) > evidence.MaxURLBytes || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return PinnedSource{}, fmt.Errorf("%w: source must be a public http(s) URL without userinfo, within %d bytes", ErrInvalidInput, evidence.MaxURLBytes)
	}
	if maxBytes < 0 || maxBytes > MaxSourcePassageBytes {
		return PinnedSource{}, fmt.Errorf("%w: max passage bytes must be between 0 and %d", ErrInvalidInput, MaxSourcePassageBytes)
	}
	if maxBytes == 0 {
		maxBytes = DefaultSourcePassageBytes
	}
	fetcher, ok := s.fetcher.(ExactSourceFetcher)
	if !ok || s.receiptStore == nil {
		return PinnedSource{}, ErrSourceEvidenceUnavailable
	}
	locator := parsed.Fragment
	parsed.Fragment, parsed.RawFragment = "", ""
	observed := fetcher.FetchExactSource(ctx, parsed.String(), locator)
	if err := ctx.Err(); err != nil {
		return PinnedSource{}, err
	}
	if observed.Access == "" {
		return PinnedSource{}, ErrSourceEvidenceUnavailable
	}
	obs := observed.Observation
	obs.URL = rawURL
	if observed.Access != SourceReadable {
		obs.FailureCode = string(observed.Access)
	}
	var excerpt string
	if observed.Access == SourceReadable {
		if observed.StartByte < 0 || observed.EndByte <= observed.StartByte || observed.EndByte > len(obs.Content) {
			return PinnedSource{}, errors.New("exact source observation contains an invalid passage span")
		}
		excerpt = boundedUTF8Prefix(string(obs.Content[observed.StartByte:observed.EndByte]), maxBytes)
		if excerpt == "" {
			return PinnedSource{}, fmt.Errorf("%w: max passage bytes cannot fit the opening UTF-8 character", ErrInvalidInput)
		}
	}
	receipt, err := s.receiptStore.CreateReceipt(ctx, obs)
	if err != nil {
		return PinnedSource{}, fmt.Errorf("persist exact source receipt: %w", err)
	}
	out := PinnedSource{
		Access: observed.Access, RequestedURL: rawURL, FetchedURL: obs.FinalURL,
		Locator: locator, Receipt: receipt, HTTPStatus: observed.HTTPStatus,
	}
	if observed.Access == SourceReadable {
		end := observed.StartByte + len(excerpt)
		passage, err := s.receiptStore.CreatePassage(ctx, receipt.ReceiptID, observed.StartByte, end)
		if err != nil {
			return PinnedSource{}, fmt.Errorf("pin exact source passage: %w", err)
		}
		out.Passage = &passage
		out.PassageTruncated = end < observed.EndByte
	}
	return out, nil
}
