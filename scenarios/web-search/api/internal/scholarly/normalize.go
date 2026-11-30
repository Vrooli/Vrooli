package scholarly

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
	"google.golang.org/protobuf/types/known/timestamppb"

	"web-search/internal/httpc"
)

var (
	arxivPattern    = regexp.MustCompile(`^((?:[0-9]{4}\.[0-9]{4,5}|[a-z][a-z0-9.-]*/[0-9]{7}))(?:v([1-9][0-9]{0,7}))?$`)
	doiPattern      = regexp.MustCompile(`^10\.[0-9]{4,9}/[^\s\x00-\x1f\x7f]+$`)
	openAlexPattern = regexp.MustCompile(`^W[0-9]+$`)
	arxivWord       = regexp.MustCompile(`"[^"]+"|[\p{L}\p{N}][\p{L}\p{N}.-]*`)
)

func normalizeArxiv(raw string) string {
	id := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(id), "arxiv:") {
		id = strings.TrimSpace(id[len("arxiv:"):])
	}
	if u, err := url.Parse(id); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if !strings.EqualFold(u.Hostname(), "arxiv.org") && !strings.EqualFold(u.Hostname(), "export.arxiv.org") {
			return ""
		}
		section, rest, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		switch section {
		case "abs", "html":
			id = rest
		case "pdf":
			id = strings.TrimSuffix(rest, ".pdf")
		default:
			return ""
		}
	}
	id = strings.ToLower(id)
	if len(id) > 64 || !arxivPattern.MatchString(id) {
		return ""
	}
	// Legacy subject classes use uppercase suffixes, e.g. math.GT/0309136.
	if dot := strings.IndexByte(id, '.'); dot >= 0 {
		if slash := strings.IndexByte(id, '/'); slash > dot {
			id = id[:dot+1] + strings.ToUpper(id[dot+1:slash]) + id[slash:]
		}
	}
	return id
}

func arxivParts(raw string) (string, int32) {
	id := normalizeArxiv(raw)
	if id == "" {
		return "", 0
	}
	groups := arxivPattern.FindStringSubmatch(strings.ToLower(id))
	version, _ := strconv.ParseInt(groups[2], 10, 32)
	return id[:len(groups[1])], int32(version)
}

func arxivURL(id string, version int32) string {
	if version > 0 {
		id += "v" + strconv.FormatInt(int64(version), 10)
	}
	return "https://arxiv.org/abs/" + id
}

func normalizeDOI(raw string) string {
	id := strings.TrimSpace(raw)
	lower := strings.ToLower(id)
	if strings.HasPrefix(lower, "doi:") {
		id = strings.TrimSpace(id[len("doi:"):])
	} else if strings.HasPrefix(lower, "doi.org/") {
		id = id[len("doi.org/"):]
	} else if u, err := url.Parse(id); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if !strings.EqualFold(u.Hostname(), "doi.org") && !strings.EqualFold(u.Hostname(), "dx.doi.org") {
			return ""
		}
		id = strings.TrimPrefix(u.Path, "/")
	}
	if len(id) > 512 || !doiPattern.MatchString(id) {
		return ""
	}
	return strings.ToLower(id)
}

func doiURL(id string) string {
	return (&url.URL{Scheme: "https", Host: "doi.org", Path: "/" + id}).String()
}

func publicLink(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Hostname() == "" ||
		(u.Scheme != "https" && u.Scheme != "http") || (u.Port() != "" && u.Port() != "443") {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(host); ip != nil && httpc.PrivateAddress(ip) {
		return ""
	}
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

func sourceTime(raw string) *timestamppb.Timestamp {
	for _, format := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", time.DateOnly} {
		if parsed, err := time.Parse(format, raw); err == nil {
			return timestamppb.New(parsed)
		}
	}
	return nil
}

func textField(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	i := 0
	for offset := range trimmed {
		if i == maxRunes {
			return trimmed[:offset]
		}
		i++
	}
	return trimmed
}

func paperCandidate(provider, native, kind, title, canonical string, rank int) *pb.PaperCandidate {
	return &pb.PaperCandidate{
		Id: provider + ":" + native, Provider: provider, ProviderId: native,
		CanonicalUrl: canonical, Kind: kind, Source: provider, Title: textField(title, 512),
		Rank: int32(rank), Score: 1 / float64(rank),
	}
}

func addPaper(rows []*pb.PaperCandidate, candidate *pb.PaperCandidate) []*pb.PaperCandidate {
	if candidate.ProviderId == "" || candidate.Title == "" || candidate.CanonicalUrl == "" {
		return rows
	}
	for _, previous := range rows {
		if samePaper(previous, candidate) {
			return rows
		}
	}
	return append(rows, candidate)
}

func pickPaperIdentity(paper *pb.PaperCandidate) {
	switch {
	case paper.ArxivId != "":
		paper.Id = "arxiv:" + paper.ArxivId
		if paper.Version > 0 {
			paper.Id += "v" + strconv.FormatInt(int64(paper.Version), 10)
		}
	case paper.Doi != "":
		paper.Id = "doi:" + paper.Doi
	}
}

type dateRange struct {
	from string
	to   string
}

func parseDates(from, to string) (dateRange, error) {
	for _, day := range []string{from, to} {
		if day == "" {
			continue
		}
		if parsed, err := time.Parse(time.DateOnly, day); err != nil || parsed.Year() < 1 {
			return dateRange{}, fmt.Errorf("%w: publication dates must use YYYY-MM-DD", ErrInvalidInput)
		}
	}
	if to != "" && from > to {
		return dateRange{}, fmt.Errorf("%w: published_from is later than published_to", ErrInvalidInput)
	}
	return dateRange{from: from, to: to}, nil
}

// contains checks a provider honored its date bounds before admitting rows.
func (d dateRange) contains(published *timestamppb.Timestamp) bool {
	if d.from == "" && d.to == "" {
		return true
	}
	if published == nil {
		return false
	}
	day := published.AsTime().Format(time.DateOnly)
	return (d.from == "" || d.from <= day) && (d.to == "" || day <= d.to)
}

// arxivSearchTerms preserves explicit phrases while searching other terms
// across fields. Quoting each field value keeps input out of Atom query syntax.
func arxivSearchTerms(query string) []string {
	words := arxivWord.FindAllString(query, -1)
	var terms []string
	seen := make(map[string]bool, len(words))
	for _, word := range words {
		word = strings.Trim(strings.ReplaceAll(strings.Trim(word, `"`), `\`, " "), ".- ")
		key := strings.ToLower(word)
		switch key {
		case "", "a", "an", "the", "and", "of", "from", "for", "in", "to", "by", "with":
			continue
		}
		if !seen[key] {
			terms = append(terms, `all:"`+word+`"`)
			seen[key] = true
		}
		if len(terms) == 12 {
			break
		}
	}
	if len(terms) == 0 && len(words) > 0 {
		// A stop-word-only query still gets an honest upstream observation.
		terms = append(terms, `all:"`+strings.Trim(strings.ReplaceAll(words[0], `\`, " "), `"`)+`"`)
	}
	return terms
}
