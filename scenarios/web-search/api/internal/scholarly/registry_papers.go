package scholarly

import (
	"context"
	"html"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	crossrefEndpoint = "https://api.crossref.org/works"
	dataCiteEndpoint = "https://api.datacite.org/dois"
	registryInterval = time.Second
)

// requestPace spaces request starts across concurrent callers of a registry.
type requestPace struct {
	mu   sync.Mutex
	next time.Time
}

func (p *requestPace) acquire(ctx context.Context, now time.Time) (func(), error) {
	p.mu.Lock()
	start := now
	if p.next.After(start) {
		start = p.next
	}
	if delay := start.Sub(now); delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			p.mu.Unlock()
			return nil, transportFailure(ctx.Err())
		case <-timer.C:
		}
	}
	p.next = start.Add(registryInterval)
	return p.mu.Unlock, nil
}

type crossrefDate struct {
	DateParts [][]int `json:"date-parts"`
}

type crossrefAuthor struct {
	Given  string `json:"given"`
	Family string `json:"family"`
	Name   string `json:"name"`
}

type crossrefWork struct {
	DOI       string           `json:"DOI"`
	Title     []string         `json:"title"`
	Author    []crossrefAuthor `json:"author"`
	Published *crossrefDate    `json:"published"`
	Deposited *crossrefDate    `json:"deposited"`
	URL       string           `json:"URL"`
	Abstract  string           `json:"abstract"`
}

func datePartsTimestamp(value *crossrefDate) *timestamppb.Timestamp {
	if value == nil || len(value.DateParts) == 0 || len(value.DateParts[0]) == 0 {
		return nil
	}
	parts := value.DateParts[0]
	if len(parts) > 3 || parts[0] < 1 || parts[0] > 9999 {
		return nil
	}
	month, day := 1, 1
	if len(parts) > 1 {
		month = parts[1]
	}
	if len(parts) > 2 {
		day = parts[2]
	}
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return nil
	}
	date := time.Date(parts[0], time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if date.Day() != day {
		return nil
	}
	return timestamppb.New(date)
}

func cleanAbstract(raw string) string {
	var out strings.Builder
	inTag := false
	for _, r := range raw {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				out.WriteRune(r)
			}
		}
	}
	return textField(html.UnescapeString(out.String()), 8000)
}

func (s *Service) crossrefPapers(ctx context.Context, query, doi string, limit int, dates dateRange) ([]*pb.PaperCandidate, error) {
	release, err := s.crossrefPace.acquire(ctx, s.now())
	if err != nil {
		return nil, err
	}
	defer release()
	endpoint := crossrefEndpoint
	params := url.Values{}
	if doi == "" {
		params.Set("query.bibliographic", query)
		params.Set("rows", strconv.Itoa(limit))
		params.Set("select", "DOI,title,author,published,deposited,URL,abstract")
		var filters []string
		if dates.from != "" {
			filters = append(filters, "from-pub-date:"+dates.from)
		}
		if dates.to != "" {
			filters = append(filters, "until-pub-date:"+dates.to)
		}
		if len(filters) > 0 {
			params.Set("filter", strings.Join(filters, ","))
		}
	} else {
		endpoint += "/" + url.PathEscape(doi)
	}
	raw, err := s.request(ctx, endpoint, params, nil, doi != "")
	if err != nil || raw == nil {
		return nil, err
	}
	var works []crossrefWork
	if doi == "" {
		var response struct {
			Message struct {
				Items *[]crossrefWork `json:"items"`
			} `json:"message"`
		}
		if err := decodeJSON(raw, &response); err != nil {
			return nil, err
		}
		if response.Message.Items == nil {
			return nil, providerFailure{statusUnavailable, "Crossref response omitted items"}
		}
		works = *response.Message.Items
	} else {
		var response struct {
			Message crossrefWork `json:"message"`
		}
		if err := decodeJSON(raw, &response); err != nil {
			return nil, err
		}
		if normalizeDOI(response.Message.DOI) != doi {
			return nil, providerFailure{statusUnavailable, "Crossref returned a different DOI"}
		}
		works = []crossrefWork{response.Message}
	}
	rows := make([]*pb.PaperCandidate, 0, limit)
	for i, work := range works {
		id := normalizeDOI(work.DOI)
		if id == "" {
			continue
		}
		var title string
		if len(work.Title) > 0 {
			title = cleanAbstract(work.Title[0])
		}
		published := datePartsTimestamp(work.Published)
		if !dates.contains(published) {
			continue
		}
		canonical := publicLink(work.URL)
		if canonical == "" {
			canonical = doiURL(id)
		}
		paper := paperCandidate(crossref, id, "paper", title, canonical, i+1)
		paper.Doi, paper.Abstract = id, cleanAbstract(work.Abstract)
		paper.PublishedAt, paper.UpdatedAt = published, datePartsTimestamp(work.Deposited)
		for _, author := range work.Author {
			name := strings.TrimSpace(author.Name)
			if name == "" {
				name = strings.TrimSpace(author.Given + " " + author.Family)
			}
			if name != "" {
				paper.Authors = append(paper.Authors, textField(name, 256))
			}
		}
		pickPaperIdentity(paper)
		rows = addPaper(rows, paper)
		if len(rows) == limit {
			break
		}
	}
	return validRows(rows, len(works), crossref)
}

type dataCiteCreator struct {
	Name   string `json:"name"`
	Given  string `json:"givenName"`
	Family string `json:"familyName"`
}

type dataCiteDate struct {
	Date string `json:"date"`
	Kind string `json:"dateType"`
}

type dataCiteDescription struct {
	Text string `json:"description"`
	Kind string `json:"descriptionType"`
}

type dataCiteTitle struct {
	Text string `json:"title"`
}

type dataCiteWork struct {
	DOI             string                `json:"doi"`
	PublicationYear int                   `json:"publicationYear"`
	Titles          []dataCiteTitle       `json:"titles"`
	Creators        []dataCiteCreator     `json:"creators"`
	Dates           []dataCiteDate        `json:"dates"`
	Descriptions    []dataCiteDescription `json:"descriptions"`
	URL             string                `json:"url"`
	Updated         string                `json:"updated"`
	Types           struct {
		ResourceTypeGeneral string `json:"resourceTypeGeneral"`
	} `json:"types"`
}

type dataCiteItem struct {
	Attributes dataCiteWork `json:"attributes"`
}

func dataCiteDateValue(work dataCiteWork) *timestamppb.Timestamp {
	for _, item := range work.Dates {
		if strings.EqualFold(item.Kind, "issued") {
			return sourceTime(item.Date)
		}
	}
	if work.PublicationYear >= 1 && work.PublicationYear <= 9999 {
		return timestamppb.New(time.Date(work.PublicationYear, time.January, 1, 0, 0, 0, 0, time.UTC))
	}
	return nil
}

func dataCiteKind(resourceType string) string {
	switch strings.ToLower(strings.TrimSpace(resourceType)) {
	case "dataset":
		return "dataset"
	case "software":
		return "software"
	default:
		return "paper"
	}
}

func (s *Service) dataCitePapers(ctx context.Context, query, doi string, limit int, dates dateRange) ([]*pb.PaperCandidate, error) {
	release, err := s.dataCitePace.acquire(ctx, s.now())
	if err != nil {
		return nil, err
	}
	defer release()
	endpoint := dataCiteEndpoint
	params := url.Values{}
	if doi == "" {
		params.Set("query", query)
		params.Set("page[size]", strconv.Itoa(limit))
		if years := dataCiteYears(dates); years != "" {
			params.Set("published", years)
		}
	} else {
		endpoint += "/" + url.PathEscape(doi)
	}
	raw, err := s.request(ctx, endpoint, params, nil, doi != "")
	if err != nil || raw == nil {
		return nil, err
	}
	var items []dataCiteItem
	if doi == "" {
		var response struct {
			Data *[]dataCiteItem `json:"data"`
		}
		if err := decodeJSON(raw, &response); err != nil {
			return nil, err
		}
		if response.Data == nil {
			return nil, providerFailure{statusUnavailable, "DataCite response omitted records"}
		}
		items = *response.Data
	} else {
		var response struct {
			Data dataCiteItem `json:"data"`
		}
		if err := decodeJSON(raw, &response); err != nil {
			return nil, err
		}
		if normalizeDOI(response.Data.Attributes.DOI) != doi {
			return nil, providerFailure{statusUnavailable, "DataCite returned a different DOI"}
		}
		items = []dataCiteItem{response.Data}
	}
	rows := make([]*pb.PaperCandidate, 0, limit)
	for i, item := range items {
		work := item.Attributes
		id := normalizeDOI(work.DOI)
		if id == "" {
			continue
		}
		published := dataCiteDateValue(work)
		if !dates.contains(published) {
			continue
		}
		var title string
		if len(work.Titles) > 0 {
			title = work.Titles[0].Text
		}
		canonical := publicLink(work.URL)
		if canonical == "" {
			canonical = doiURL(id)
		}
		paper := paperCandidate(dataCite, id, dataCiteKind(work.Types.ResourceTypeGeneral), title, canonical, i+1)
		paper.Doi, paper.PublishedAt, paper.UpdatedAt = id, published, sourceTime(work.Updated)
		for _, creator := range work.Creators {
			name := strings.TrimSpace(creator.Name)
			if creator.Given != "" || creator.Family != "" {
				name = strings.TrimSpace(creator.Given + " " + creator.Family)
			}
			if name != "" {
				paper.Authors = append(paper.Authors, textField(name, 256))
			}
		}
		for _, description := range work.Descriptions {
			if strings.EqualFold(description.Kind, "abstract") {
				paper.Abstract = cleanAbstract(description.Text)
				break
			}
		}
		pickPaperIdentity(paper)
		rows = addPaper(rows, paper)
		if len(rows) == limit {
			break
		}
	}
	return validRows(rows, len(items), dataCite)
}

// DataCite accepts at most ten publication years per list request. Exact day
// bounds remain locally enforced after retrieval.
func dataCiteYears(dates dateRange) string {
	if dates.from == "" || dates.to == "" {
		return ""
	}
	from, to := 1, 9999
	if dates.from != "" {
		from, _ = strconv.Atoi(dates.from[:4])
	}
	if dates.to != "" {
		to, _ = strconv.Atoi(dates.to[:4])
	}
	if to < from || to-from >= 10 {
		return ""
	}
	years := make([]string, 0, to-from+1)
	for year := from; year <= to; year++ {
		years = append(years, strconv.Itoa(year))
	}
	return strings.Join(years, ",")
}
