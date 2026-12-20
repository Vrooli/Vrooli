package catalog

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const mppSource = "https://mpp.dev/api/services"

type mppService struct {
	ID, Name, ServiceURL, Description string
	Categories, Tags                  []string
	Endpoints                         []struct {
		Method, Path, Description string
		Payment                   struct {
			Intent, Method, Currency, Amount string
			Decimals                         *int
		}
	}
}
type mppRow struct{ ID, Host, Operation, Price string }

func runMPP(args []string) error {
	asJSON := len(args) > 0 && args[len(args)-1] == "--json"
	if asJSON {
		args = args[:len(args)-1]
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(mppSource)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("MPP directory HTTP %d", res.StatusCode)
	}
	rows, err := searchMPP(res.Body, strings.Join(args, " "))
	if err != nil {
		return err
	}
	const trust = "Unreviewed listings · advertised prices only · no payment made"
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"source": mppSource, "trust": trust, "results": rows})
	}
	fmt.Printf("%d endpoints · %s\nSource %s\n", len(rows), trust, mppSource)
	for _, row := range rows {
		fmt.Printf("%s · %s · %s · %s\n", row.ID, row.Host, row.Operation, row.Price)
	}
	return nil
}

var mppID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,100}$")
var mppPath = regexp.MustCompile("^/[a-zA-Z0-9/_.:{}*+-]{0,240}$")
var atomicAmount = regexp.MustCompile("^[0-9]{1,36}$")
var mppToken = regexp.MustCompile("^0x[0-9A-Fa-f]{40}$")

func searchMPP(r io.Reader, query string) ([]mppRow, error) {
	var directory struct {
		Version  int
		Services []mppService
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, &directory) != nil || directory.Version != 1 || len(directory.Services) == 0 {
		return nil, fmt.Errorf("invalid MPP directory")
	}
	terms := strings.Fields(strings.ToLower(query))
	exact := false
	for _, s := range directory.Services {
		if strings.EqualFold(s.ID, strings.TrimSpace(query)) {
			exact = true
			break
		}
	}
	rows := []mppRow{}
	for _, s := range directory.Services {
		if exact && !strings.EqualFold(s.ID, strings.TrimSpace(query)) {
			continue
		}
		u, err := url.Parse(s.ServiceURL)
		if err != nil || u.Scheme != "https" || u.User != nil || !mppID.MatchString(u.Host) || !mppID.MatchString(s.ID) {
			continue
		}
		base := strings.Join([]string{s.ID, s.Name, s.Description, strings.Join(s.Categories, " "), strings.Join(s.Tags, " ")}, " ")
		for _, e := range s.Endpoints {
			if !mppID.MatchString(e.Method) || !mppPath.MatchString(e.Path) {
				continue
			}
			text := strings.ToLower(base + " " + e.Path + " " + e.Description)
			match := true
			for _, term := range terms {
				if !strings.Contains(text, term) {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			p := e.Payment
			price := "check live quote"
			if p.Intent == "charge" && p.Method == "tempo" && mppToken.MatchString(p.Currency) && atomicAmount.MatchString(p.Amount) && p.Decimals != nil && *p.Decimals >= 0 && *p.Decimals <= 18 {
				digits := p.Amount
				if n := *p.Decimals; n > 0 {
					if len(digits) <= n {
						digits = strings.Repeat("0", n+1-len(digits)) + digits
					}
					i := len(digits) - n
					digits = digits[:i] + "." + digits[i:]
				}
				price = fmt.Sprintf("%s Tempo token …%s", digits, p.Currency[36:])
			}
			rows = append(rows, mppRow{s.ID, u.Host, e.Method + " " + e.Path, price})
		}
	}
	return rows, nil
}
