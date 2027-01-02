package placement

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const testLink = "https://vrooli.com/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=original&utm_content=pl_G8MumkG3LARfD_rvhou7yA#web"

func TestCanonicalDestination(t *testing.T) {
	published := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	l, err := FromURL(testLink, published)
	if err != nil || l.Block != "web" || l.Path != "/apps/aquila" || l.Source != "youtube" {
		t.Fatal(l, err)
	}
	for _, u := range []string{
		strings.Replace(testLink, "youtube", "youtube&utm_source=x", 1),
		strings.Replace(testLink, "#web", "&utm_content=pl_G8MumkG3LARfD_rvhou7yA#web", 1),
		strings.Replace(testLink, "#web", "&customer=something#web", 1),
		strings.Replace(testLink, "organic_social", "cm-1", 1), strings.Replace(testLink, "https:", "http:", 1),
		strings.Replace(testLink, "vrooli.com", "vrooli.com.example", 1), strings.Replace(testLink, "vrooli.com", "evil@vrooli.com", 1),
		strings.Replace(testLink, "/apps/", "/arbitrary/", 1), strings.Replace(testLink, "pl_G8MumkG3LARfD_rvhou7yA", "pl_bad", 1),
		strings.Replace(testLink, "/aquila", "/%61quila", 1),
	} {
		if _, err := FromURL(u, published); err == nil {
			t.Fatalf("unexpected accepted destination %s", u)
		}
	}
	q := Query{Version: Version, Links: []Link{l, l}}
	if _, _, err := q.Range(published.Add(time.Hour)); err == nil {
		t.Fatal("duplicate placement")
	}
	q.Links = q.Links[:1]
	if _, _, err := q.Range(published); err == nil {
		t.Fatal("zero interval")
	}
	next := l
	next.Key = "pl_jf_p2PhRlg36FCJW10UiqA"
	next.Published = published.AddDate(0, 0, 100)
	q.Links = append(q.Links, next)
	if _, _, err := q.Range(published.AddDate(0, 0, 140)); err == nil {
		t.Fatal("overlong interval")
	}
}

func privateReport(t *testing.T) (Query, Report) {
	t.Helper()
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	l, err := FromURL(testLink, now.AddDate(0, 0, -16))
	if err != nil {
		t.Fatal(err)
	}
	q := Query{Version: Version, Links: []Link{l}}
	fee, tax, sales, initial := int64(175), int64(0), int64(4000), int64(3675)
	settlement := Settlement{Through: now, Initial: Adjustment{Refunded: 1000, Fees: 325}, Renewals: Adjustment{Fees: 120},
		RenewalGross: 3000, Tax: &tax, NetSales: &sales, InitialNet: &initial, ProcessorNet: 6555}
	m := Money{Currency: "usd", Orders: 1, Gross: 5000, Fees: &fee, Settlement: &settlement}
	w := Window{Days: 7, Elapsed: true, Sessions: 10, Starters: 3, Buyers: 1, Orders: 1, Amounts: []Money{m}}
	month := w
	month.Days = 30
	month.Elapsed = false
	r := Report{Version: Version, Selection: q.Digest(), From: l.Published, Through: now, Observed: now, Bundle: []Money{m}, Unlinked: []Money{},
		Releases: []Release{{Key: l.Key, Week: w, Month: month, Cohort: w, Revisions: []string{strings.Repeat("a", 64)}}}}
	for _, stage := range []string{"visits", "checkout", "payments", "product", "settlement"} {
		r.Coverage = append(r.Coverage, Coverage{Stage: stage, State: "observed"})
	}
	r.Digest = r.DigestOfContents()
	if err := r.Check(q, now); err != nil {
		t.Fatal(err)
	}
	return q, r
}

func TestSnapshotCannotOverstateScope(t *testing.T) {
	q, good := privateReport(t)
	raw, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	for name, alter := range map[string]func(*Report){
		"week exceeds cohort": func(r *Report) { r.Releases[0].Week.Starters++ },
		"unseen late buyer":   func(r *Report) { r.Releases[0].LateBuyers = 1 },
		"impossible revenue":  func(r *Report) { r.Releases[0].Week.Buyers = 0 },
		"wrong weekly gross": func(r *Report) {
			m := &r.Releases[0].Week.Amounts[0]
			m.Gross++
			m.Settlement.ProcessorNet++
			*m.Settlement.NetSales++
			*m.Settlement.InitialNet++
		},
		"cross campaign":      func(r *Report) { r.Selection = "other" },
		"empty coverage":      func(r *Report) { r.Coverage = nil },
		"false watermark":     func(r *Report) { r.Coverage[3].State = "complete" },
		"stale":               func(r *Report) { r.Observed = r.Observed.Add(-3 * time.Minute) },
		"future":              func(r *Report) { r.Observed = r.Observed.Add(3 * time.Minute) },
		"volume":              func(r *Report) { r.Releases[0].Week.Starters = 11 },
		"channel":             func(r *Report) { r.Releases[0].Key = "unknown" },
		"unknown offer":       func(r *Report) { r.Releases[0].Week.MatchedOffer = new(int64) },
		"missing revision":    func(r *Report) { r.Releases[0].Revisions = nil },
		"missing fee":         func(r *Report) { r.Bundle[0].Fees = nil },
		"funds mismatch":      func(r *Report) { r.Bundle[0].Settlement.ProcessorNet++ },
		"wrong source":        func(r *Report) { r.Coverage[4].State = "unknown" },
		"exposure":            func(r *Report) { r.Bundle[0].Settlement.Initial.Pending = 25 },
		"unlinked twice":      func(r *Report) { r.Unlinked = r.Bundle },
		"renewals overstated": func(r *Report) { r.Bundle[0].Settlement.RenewalGross++; r.Bundle[0].Settlement.ProcessorNet++ },
		"fee mismatch":        func(r *Report) { *r.Bundle[0].Fees++ },
	} {
		t.Run(name, func(t *testing.T) {
			var r Report
			if err := json.Unmarshal(raw, &r); err != nil {
				t.Fatal(err)
			}
			alter(&r)
			r.Digest = r.DigestOfContents()
			if err := r.Check(q, good.Observed); err == nil {
				t.Fatal("unexpected success")
			}
		})
	}
}
