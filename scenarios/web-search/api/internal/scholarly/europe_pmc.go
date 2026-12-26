package scholarly

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

const europePMCEndpoint = "https://www.ebi.ac.uk/europepmc/webservices/rest/search"

type europePMCRecord struct {
	ID               string `json:"id"`
	Source           string `json:"source"`
	DOI              string `json:"doi"`
	Title            string `json:"title"`
	AuthorString     string `json:"authorString"`
	FirstPublication string `json:"firstPublicationDate"`
	Abstract         string `json:"abstractText"`
	AuthorList       struct {
		Authors []struct {
			FullName string `json:"fullName"`
		} `json:"author"`
	} `json:"authorList"`
}

func (s *Service) europePMCPapers(ctx context.Context, query, doi string, limit int, dates dateRange) ([]*pb.PaperCandidate, error) {
	release, err := s.europePMCPace.acquire(ctx, s.now())
	if err != nil {
		return nil, err
	}
	defer release()

	search := query
	if doi != "" {
		search = "DOI:" + doi
	}
	if dates.from != "" || dates.to != "" {
		from, to := dates.from, dates.to
		if from == "" {
			from = "*"
		}
		if to == "" {
			to = "*"
		}
		search = "(" + search + ") AND FIRST_PDATE:[" + from + " TO " + to + "]"
	}
	params := url.Values{
		"query":      {search},
		"format":     {"json"},
		"resultType": {"core"},
		"pageSize":   {strconv.Itoa(limit)},
	}
	raw, err := s.request(ctx, europePMCEndpoint, params, nil, doi != "")
	if err != nil || raw == nil {
		return nil, err
	}
	var response struct {
		HitCount   *int `json:"hitCount"`
		ResultList struct {
			Results *[]europePMCRecord `json:"result"`
		} `json:"resultList"`
	}
	if err := decodeJSON(raw, &response); err != nil {
		return nil, err
	}
	if response.ResultList.Results == nil || response.HitCount == nil {
		return nil, providerFailure{statusUnavailable, "Europe PMC response omitted result metadata"}
	}
	works := *response.ResultList.Results
	rows := make([]*pb.PaperCandidate, 0, min(len(works), limit))
	for i, work := range works {
		nativeID := strings.TrimSpace(work.ID)
		source := strings.TrimSpace(work.Source)
		if !validEuropePMCIdentity(source, nativeID) {
			continue
		}
		workDOI := normalizeDOI(work.DOI)
		if doi != "" && workDOI != doi {
			continue
		}
		published := sourceTime(work.FirstPublication)
		if !dates.contains(published) {
			continue
		}
		canonical := "https://europepmc.org/article/" + url.PathEscape(source) + "/" + url.PathEscape(nativeID)
		paper := paperCandidate(europePMC, source+"/"+nativeID, "paper", europePMCText(cleanAbstract(work.Title), 512), canonical, i+1)
		paper.Doi = workDOI
		paper.Abstract, paper.PublishedAt = europePMCText(cleanAbstract(work.Abstract), 8000), published
		for _, author := range work.AuthorList.Authors {
			if name := europePMCText(author.FullName, 256); name != "" {
				paper.Authors = append(paper.Authors, name)
			}
		}
		if len(paper.Authors) == 0 && work.AuthorString != "" {
			paper.Authors = []string{europePMCText(work.AuthorString, 1024)}
		}
		pickPaperIdentity(paper)
		rows = addPaper(rows, paper)
		if len(rows) == limit {
			break
		}
	}
	if doi != "" && *response.HitCount > 0 && len(rows) == 0 {
		return nil, providerFailure{statusUnavailable, "Europe PMC did not return the requested DOI"}
	}
	return validRows(rows, len(works), europePMC)
}

func validEuropePMCIdentity(source, id string) bool {
	return europePMCIdentifier(source, 8) && europePMCIdentifier(id, 128)
}

func europePMCIdentifier(value string, max int) bool {
	if len(value) == 0 || len(value) > max {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
			return false
		}
	}
	return true
}

func europePMCText(raw string, maxRunes int) string {
	safe := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, raw)
	return textField(safe, maxRunes)
}
