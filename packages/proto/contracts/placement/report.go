// Package placement defines the aggregate-only REST contract between a
// publisher and the website. Raw URLs, people and provider IDs stay local.
package placement

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"time"
)

const (
	Version  = "placement-v1"
	MaxLinks = 64
	// Exact integers passed on to a browser.
	MaxAmount = 1<<53 - 1
)

var (
	keyPattern = regexp.MustCompile(`^pl_[A-Za-z0-9_-]{16,64}$`)
	tag        = regexp.MustCompile(`^[A-Za-z0-9_.~-]{1,128}$`)
	route      = regexp.MustCompile(`^/(apps/[a-z0-9][a-z0-9-]*)?$`)
	revision   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	currency   = regexp.MustCompile(`^[a-z]{3}$`)
	ErrInvalid = errors.New("invalid or ambiguous placement evidence")
)

func ValidKey(key string) bool { return keyPattern.MatchString(key) }

type Link struct {
	Key       string    `json:"key"`
	Source    string    `json:"source"`
	Medium    string    `json:"medium"`
	Campaign  string    `json:"campaign"`
	Path      string    `json:"path"`
	Block     string    `json:"block"`
	Published time.Time `json:"published"`
	Revision  string    `json:"revision,omitempty"`
	Price     string    `json:"price,omitempty"`
}

type Query struct {
	Version string `json:"version"`
	Links   []Link `json:"links"`
}

func (l Link) valid() bool {
	return ValidKey(l.Key) && tag.MatchString(l.Source) && tag.MatchString(l.Medium) &&
		!strings.HasPrefix(l.Medium, "cm-") && tag.MatchString(l.Campaign) && route.MatchString(l.Path) &&
		(l.Block == "" || tag.MatchString(l.Block)) && (l.Revision == "" || revision.MatchString(l.Revision)) &&
		(l.Price == "" || tag.MatchString(l.Price)) && !l.Published.IsZero()
}

// FromURL reads a frozen destination. Retagging an edited post or deriving a
// campaign from its current display name would change historical results.
func FromURL(raw string, published time.Time) (Link, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "vrooli.com" || u.User != nil || u.RawPath != "" || u.RawFragment != "" {
		return Link{}, ErrInvalid
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 4 {
		return Link{}, ErrInvalid
	}
	for _, values := range q {
		if len(values) != 1 {
			return Link{}, ErrInvalid
		}
	}
	l := Link{Key: q.Get("utm_content"), Source: q.Get("utm_source"), Medium: q.Get("utm_medium"),
		Campaign: q.Get("utm_campaign"), Path: u.Path, Block: u.Fragment, Published: published.UTC()}
	if !l.valid() {
		return Link{}, ErrInvalid
	}
	return l, nil
}

// Range returns one bundle coverage interval for all requested releases.
// Each placement has its own shorter, publication-relative windows.
func (q Query) Range(now time.Time) (time.Time, time.Time, error) {
	if q.Version != Version || len(q.Links) == 0 || len(q.Links) > MaxLinks {
		return time.Time{}, time.Time{}, ErrInvalid
	}
	seen := map[string]bool{}
	start, end := now.UTC(), time.Time{}
	for _, l := range q.Links {
		if seen[l.Key] || !l.valid() || !l.Published.Before(now) || l.Published.Year() < 2000 {
			return time.Time{}, time.Time{}, ErrInvalid
		}
		seen[l.Key] = true
		if l.Published.Before(start) {
			start = l.Published.UTC()
		}
		if until := l.Published.UTC().AddDate(0, 0, 30); until.After(end) {
			end = until
		}
	}
	if end.After(now) {
		end = now.UTC()
	}
	if end.Sub(start) > 120*24*time.Hour {
		return time.Time{}, time.Time{}, ErrInvalid
	}
	return start, end, nil
}

// Fees cover the initial charge only. A verified fee does not imply that
// refunds, taxes, renewals or settlement are complete.
type Money struct {
	Currency   string      `json:"currency"`
	Orders     int64       `json:"orders"`
	Gross      int64       `json:"gross"`
	Fees       *int64      `json:"fees"`
	Settlement *Settlement `json:"settlement"`
}

// Sessions, starters and buyers count distinct visit pairs. Several orders
// from one visit increase gross but cannot increase the conversion rate.
type Window struct {
	Days         int     `json:"days"`
	Elapsed      bool    `json:"elapsed"`
	Sessions     int64   `json:"sessions"`
	Samples      int64   `json:"samples"`
	Starters     int64   `json:"starters"`
	Buyers       int64   `json:"buyers"`
	Orders       int64   `json:"orders"`
	MatchedOffer *int64  `json:"matchedOffer"`
	Amounts      []Money `json:"amounts"`
}

type Release struct {
	Key       string   `json:"key"`
	Revisions []string `json:"revisions"`
	Week      Window   `json:"week"`
	Month     Window   `json:"month"`
	// First seven days of visits, each followed for seven days. Never
	// combined with the cumulative windows.
	Cohort     Window `json:"cohort"`
	LateBuyers int64  `json:"lateBuyers"`
}

type Coverage struct {
	Stage   string     `json:"stage"`
	State   string     `json:"state"`
	Through *time.Time `json:"through"`
}

type Report struct {
	Version          string     `json:"version"`
	Selection        string     `json:"selection"`
	Observed         time.Time  `json:"observed"`
	From             time.Time  `json:"from"`
	Through          time.Time  `json:"through"`
	Releases         []Release  `json:"releases"`
	Bundle           []Money    `json:"bundle"`
	Unlinked         []Money    `json:"unlinked"`
	PaymentConflicts int64      `json:"paymentConflicts"`
	TouchConflicts   int64      `json:"touchConflicts"`
	Coverage         []Coverage `json:"coverage"`
	Digest           string     `json:"digest"`
}

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (q Query) Digest() string            { return digest(q) }
func (r Report) DigestOfContents() string { r.Digest = ""; return digest(r) }

func totals(money []Money) (map[string]Money, int64, error) {
	out := map[string]Money{}
	var orders int64
	if money == nil || len(money) > 128 {
		return nil, 0, ErrInvalid
	}
	for _, m := range money {
		if !currency.MatchString(m.Currency) || out[m.Currency].Orders != 0 || m.Orders <= 0 || m.Orders > 5000 ||
			m.Gross < m.Orders || m.Gross > MaxAmount || (m.Fees != nil && (*m.Fees < 0 || *m.Fees > m.Gross)) ||
			(m.Settlement != nil && (m.Fees == nil || !m.Settlement.Valid(m.Gross))) {
			return nil, 0, ErrInvalid
		}
		out[m.Currency] = m
		orders += m.Orders
	}
	return out, orders, nil
}

func (w Window) valid(days int, elapsed, offer bool) bool {
	_, orders, err := totals(w.Amounts)
	return err == nil && w.Days == days && w.Elapsed == elapsed && w.Sessions >= 0 && w.Sessions <= 5000 &&
		w.Samples >= 0 && w.Samples <= w.Sessions && w.Starters >= 0 && w.Starters <= w.Sessions &&
		w.Buyers >= 0 && w.Buyers <= w.Starters && w.Buyers <= w.Orders && (w.Buyers == 0) == (w.Orders == 0) && w.Orders == orders && orders <= 5000 &&
		(w.MatchedOffer != nil) == offer && (!offer || (*w.MatchedOffer >= 0 && *w.MatchedOffer <= w.Orders))
}

// A first-week visit can buy through the end of its own seven-day
// follow-up. Thus every order in week is in cohort and every cohort order
// is in month. Refunds are attached as of the same observation everywhere.
func (w Window) includes(short Window) bool {
	if w.Sessions < short.Sessions || w.Starters < short.Starters || w.Buyers < short.Buyers || w.Samples < short.Samples ||
		w.Orders < short.Orders || (w.MatchedOffer != nil && (*w.MatchedOffer < *short.MatchedOffer ||
		*w.MatchedOffer-*short.MatchedOffer > w.Orders-short.Orders)) {
		return false
	}
	for _, a := range short.Amounts {
		found := false
		for _, b := range w.Amounts {
			if b.Currency != a.Currency {
				continue
			}
			if b.Orders < a.Orders || b.Gross-a.Gross < b.Orders-a.Orders ||
				b.Orders == a.Orders && !reflect.DeepEqual(a, b) || a.Fees == nil && b.Fees != nil ||
				a.Settlement == nil && b.Settlement != nil {
				return false
			}
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}

// Check rejects a truncated, stale, mismatched or economically inconsistent
// response before it can enter the publisher's history.
func (r Report) Check(q Query, now time.Time) error {
	start, end, err := q.Range(r.Observed)
	if err != nil || r.Version != Version || r.Selection != q.Digest() || r.Digest == "" || r.Digest != r.DigestOfContents() ||
		r.Observed.Before(now.Add(-2*time.Minute)) || r.Observed.After(now.Add(2*time.Minute)) ||
		!r.From.Equal(start) || !r.Through.Equal(end) || len(r.Releases) != len(q.Links) ||
		r.TouchConflicts < 0 || r.PaymentConflicts < 0 || len(r.Coverage) != 5 {
		return ErrInvalid
	}
	for i, stage := range []string{"visits", "checkout", "payments", "product", "settlement"} {
		c := r.Coverage[i]
		if c.Stage != stage || (c.State != "observed" && c.State != "unknown" && c.State != "complete") ||
			(c.State == "complete") != (c.Through != nil) || c.Through != nil && (c.Through.Before(end) || c.Through.After(r.Observed)) {
			return ErrInvalid
		}
	}
	bundle, orders, err := totals(r.Bundle)
	if err != nil || orders > 5000 || r.TouchConflicts > 5000 || r.PaymentConflicts > 5000 {
		return ErrInvalid
	}
	summed, _, err := totals(r.Unlinked)
	if err != nil {
		return err
	}
	for i, x := range r.Releases {
		l := q.Links[i]
		elapsed := func(days int) bool { return !l.Published.Add(time.Duration(days) * 24 * time.Hour).After(r.Observed) }
		if x.Key != l.Key || !x.Week.valid(7, elapsed(7), l.Price != "") || !x.Month.valid(30, elapsed(30), l.Price != "") ||
			!x.Cohort.valid(7, elapsed(14), l.Price != "") || x.Cohort.Sessions != x.Week.Sessions ||
			!x.Cohort.includes(x.Week) || !x.Month.includes(x.Cohort) || x.LateBuyers < 0 ||
			x.LateBuyers > x.Month.Buyers-x.Cohort.Buyers ||
			x.LateBuyers+x.Cohort.Buyers > x.Cohort.Sessions || x.Revisions == nil ||
			x.Month.Sessions > 0 && len(x.Revisions) == 0 {
			return ErrInvalid
		}
		for _, id := range x.Revisions {
			if !revision.MatchString(id) || l.Revision != "" && id != l.Revision {
				return ErrInvalid
			}
		}
		for _, w := range []Window{x.Week, x.Cohort, x.Month} {
			for _, m := range w.Amounts {
				if m.Settlement != nil && m.Settlement.Through.After(r.Observed) {
					return ErrInvalid
				}
			}
		}
		for _, m := range x.Month.Amounts {
			a := summed[m.Currency]
			if a.Orders == 0 {
				summed[m.Currency] = m
				continue
			}
			if a.Gross > MaxAmount-m.Gross {
				return ErrInvalid
			}
			a.Settlement = a.Settlement.Plus(m.Settlement)
			a.Fees = sum(a.Fees, m.Fees)
			a.Gross += m.Gross
			a.Orders += m.Orders
			summed[m.Currency] = a
		}
	}
	if len(bundle) != len(summed) {
		return ErrInvalid
	}
	for k, m := range bundle {
		if !reflect.DeepEqual(m, summed[k]) ||
			m.Settlement != nil && (m.Settlement.Through.After(r.Observed) || r.Coverage[4].State == "unknown") ||
			r.Coverage[4].State == "complete" && (m.Settlement == nil || m.Settlement.Through.Before(*r.Coverage[4].Through)) {
			return fmt.Errorf("%w: order residual", ErrInvalid)
		}
	}
	return nil
}
