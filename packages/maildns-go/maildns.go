// Package maildns verifies provider-specific mail authorization without
// writing DNS. It is deliberately independent of any scenario or provider SDK
// so deployment preflight and runtime health use the same verdicts.
package maildns

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Resolver interface {
	LookupTXT(context.Context, string) ([]string, error)
	LookupCNAME(context.Context, string) (string, error)
}

type DKIMRequirement struct {
	Selector string
	Type     string // TXT or CNAME
	Expected string // provider-owned key or target suffix
}

type ProviderRequirement struct {
	Name              string
	SPFMechanism      string
	SPFHost           string
	DKIM              []DKIMRequirement
	RequireSenderAuth bool // Require both SPF and configured DKIM selectors for delivery routes.
}

type Status string

const (
	Pass Status = "pass"
	Warn Status = "warn"
	Fail Status = "fail"
)

type Verdict struct {
	Provider string
	Status   Status
	Detail   string
	Record   string
	Cost     int
}

type Report struct {
	Domain    string
	Providers []Verdict
	DMARC     Verdict
	CheckedAt time.Time
}

type Service struct {
	resolver Resolver
	now      func() time.Time
	ttl      time.Duration
	mu       sync.Mutex
	cache    map[string]cachedReport
}

type cachedReport struct {
	report Report
	at     time.Time
}

func New(resolver Resolver) *Service {
	return &Service{resolver: resolver, now: time.Now, ttl: 3 * time.Minute, cache: make(map[string]cachedReport)}
}

func (s *Service) UseClock(now func() time.Time) { s.now = now }

func (s *Service) Verify(ctx context.Context, domain string, requirements []ProviderRequirement) Report {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	key := domain + "|"
	for _, req := range requirements {
		key += req.Name + ":" + req.SPFMechanism + ":" + req.SPFHost + ":" + strconv.FormatBool(req.RequireSenderAuth) + ";"
		for _, d := range req.DKIM {
			key += d.Selector + ":" + d.Type + ":" + d.Expected + ","
		}
	}
	now := s.now().UTC()
	s.mu.Lock()
	if item, ok := s.cache[key]; ok && now.Sub(item.at) < s.ttl {
		s.mu.Unlock()
		return item.report
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	spf, cost := s.verifySPF(ctx, domain)
	report := Report{Domain: domain, CheckedAt: now, DMARC: s.verifyDMARC(ctx, domain)}
	for _, req := range requirements {
		v := spf
		v.Provider = req.Name
		v.Cost = cost
		if req.RequireSenderAuth && (req.SPFMechanism == "" || len(req.DKIM) == 0) {
			v.Status, v.Detail, v.Record = Fail, "provider requires an SPF mechanism and provisioned DKIM selectors", "provider DNS requirements"
		}
		if v.Status == Pass && req.SPFMechanism != "" && !containsMechanism(spf.Detail, req.SPFMechanism) {
			v.Status, v.Detail, v.Record = Fail, "SPF does not authorize the required provider mechanism", "TXT "+domain+" = v=spf1 "+req.SPFMechanism+" ..."
		}
		if v.Status == Pass {
			for _, dkim := range req.DKIM {
				dv := s.verifyDKIM(ctx, domain, dkim)
				if dv.Status != Pass {
					v.Status, v.Detail, v.Record = dv.Status, dv.Detail, dv.Record
					break
				}
			}
		}
		report.Providers = append(report.Providers, v)
	}
	s.mu.Lock()
	s.cache[key] = cachedReport{report: report, at: now}
	s.mu.Unlock()
	return report
}

func (s *Service) verifySPF(ctx context.Context, domain string) (Verdict, int) {
	if s.resolver == nil {
		return Verdict{Status: Fail, Detail: "DNS resolver unavailable"}, 0
	}
	records, err := s.resolver.LookupTXT(ctx, domain)
	if err != nil {
		return Verdict{Status: Fail, Detail: "SPF record lookup failed: " + err.Error(), Record: "TXT " + domain + " = v=spf1 ..."}, 0
	}
	spf, err := singleSPF(records)
	if err != nil {
		return Verdict{Status: Fail, Detail: err.Error(), Record: "TXT " + domain + " = v=spf1 ..."}, 0
	}
	cost, err := s.spfCost(ctx, spf, map[string]bool{domain: true}, 0)
	v := Verdict{Status: Pass, Detail: spf, Record: "TXT " + domain + " = " + spf}
	if err != nil {
		v.Status, v.Detail = Fail, err.Error()
	}
	return v, cost
}

func singleSPF(records []string) (string, error) {
	var spf string
	count := 0
	for _, record := range records {
		fields := strings.Fields(record)
		if len(fields) > 0 && strings.EqualFold(fields[0], "v=spf1") {
			spf = record
			count++
		}
	}
	if count != 1 {
		return "", fmt.Errorf("expected exactly one SPF record, found %d", count)
	}
	return spf, nil
}

// Track the current recursion path separately from the cumulative lookup budget.
func (s *Service) spfCost(ctx context.Context, record string, path map[string]bool, cost int) (int, error) {
	for _, term := range strings.Fields(record)[1:] {
		name := strings.TrimLeft(strings.ToLower(term), "+-~?")
		kind, _, _ := strings.Cut(name, ":")
		kind, _, _ = strings.Cut(kind, "/")
		kind, _, _ = strings.Cut(kind, "=")
		switch kind {
		case "a", "mx", "ptr", "exists", "include", "redirect":
			cost++
			if cost > 10 {
				return cost, fmt.Errorf("SPF lookup cost exceeds 10 (cost %d)", cost)
			}
		default:
			continue
		}
		host, include := strings.CutPrefix(name, "include:")
		if !include {
			var redirect bool
			host, redirect = strings.CutPrefix(name, "redirect=")
			if !redirect {
				continue
			}
		}
		host = strings.TrimSuffix(host, ".")
		if path[host] {
			return cost, fmt.Errorf("SPF include loop at %s", host)
		}
		records, err := s.resolver.LookupTXT(ctx, host)
		if err != nil {
			return cost, fmt.Errorf("SPF include %s lookup failed: %w", host, err)
		}
		nested, err := singleSPF(records)
		if err != nil {
			return cost, fmt.Errorf("SPF include %s: %w", host, err)
		}
		path[host] = true
		cost, err = s.spfCost(ctx, nested, path, cost)
		delete(path, host)
		if err != nil {
			return cost, err
		}
	}
	return cost, nil
}

func (s *Service) verifyDKIM(ctx context.Context, domain string, req DKIMRequirement) Verdict {
	if strings.TrimSpace(req.Selector) == "" {
		return Verdict{Status: Fail, Detail: "DKIM selector is missing", Record: "provider DKIM selector"}
	}
	host := req.Selector + "._domainkey." + domain
	if s.resolver == nil {
		return Verdict{Status: Fail, Detail: "DNS resolver unavailable", Record: "TXT " + host + " = " + req.Expected}
	}
	switch strings.ToUpper(req.Type) {
	case "TXT":
		records, err := s.resolver.LookupTXT(ctx, host)
		if err != nil {
			return Verdict{Status: Fail, Detail: "DKIM TXT lookup failed", Record: "TXT " + host + " = " + req.Expected}
		}
		if len(records) == 1 && matchesDKIMKey(records[0], req.Expected) {
			return Verdict{Status: Pass, Detail: "DKIM TXT selector is published"}
		}
		return Verdict{Status: Fail, Detail: "DKIM TXT selector is missing or belongs to another provider", Record: "TXT " + host + " = " + req.Expected}
	case "CNAME":
		value, err := s.resolver.LookupCNAME(ctx, host)
		target := strings.TrimSuffix(strings.ToLower(value), ".")
		suffix := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(req.Expected)), ".")
		if err == nil && suffix != "" && target != strings.ToLower(host) && (target == suffix || strings.HasSuffix(target, "."+suffix)) {
			return Verdict{Status: Pass, Detail: "DKIM CNAME selector is published"}
		}
		return Verdict{Status: Fail, Detail: "DKIM CNAME selector is missing or belongs to another provider", Record: "CNAME " + host + " = " + req.Expected}
	default:
		return Verdict{Status: Fail, Detail: "unsupported DKIM record type " + req.Type, Record: "TXT " + host + " = " + req.Expected}
	}
}

func (s *Service) verifyDMARC(ctx context.Context, domain string) Verdict {
	if s.resolver == nil {
		return Verdict{Status: Fail, Detail: "DNS resolver unavailable", Record: "TXT _dmarc." + domain + " = v=DMARC1; p=reject"}
	}
	host := "_dmarc." + domain
	records, err := s.resolver.LookupTXT(ctx, host)
	if err != nil {
		return Verdict{Status: Fail, Detail: "DMARC record is missing", Record: "TXT " + host + " = v=DMARC1; p=reject"}
	}
	for _, record := range records {
		lower := strings.ToLower(record)
		if strings.HasPrefix(strings.TrimSpace(lower), "v=dmarc1") {
			status := Pass
			if strings.Contains(lower, "p=none") {
				status = Warn
			}
			return Verdict{Status: status, Detail: record}
		}
	}
	return Verdict{Status: Fail, Detail: "DMARC record is missing", Record: "TXT " + host + " = v=DMARC1; p=reject"}
}

func containsMechanism(spf, mechanism string) bool {
	for _, term := range strings.Fields(spf)[1:] {
		if strings.EqualFold(strings.TrimLeft(term, "+-~?"), "all") {
			return false
		}
		if strings.EqualFold(strings.TrimPrefix(term, "+"), strings.TrimPrefix(mechanism, "+")) {
			return true
		}
	}
	return false
}

func matchesDKIMKey(record, expected string) bool {
	var key string
	for _, field := range strings.Split(record, ";") {
		name, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "v":
			if strings.TrimSpace(value) != "DKIM1" {
				return false
			}
		case "p":
			if key != "" {
				return false
			}
			key = strings.Join(strings.Fields(value), "")
			if key == "" {
				return false
			}
		}
	}
	return key != "" && (expected == "" || key == expected || record == expected)
}

// NetResolver adapts net.Resolver to the verifier seam.
type NetResolver struct{ Resolver *net.Resolver }

func (r NetResolver) LookupTXT(ctx context.Context, host string) ([]string, error) {
	return r.Resolver.LookupTXT(ctx, host)
}
func (r NetResolver) LookupCNAME(ctx context.Context, host string) (string, error) {
	return r.Resolver.LookupCNAME(ctx, host)
}
