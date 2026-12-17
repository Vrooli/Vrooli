package maildns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
)

type fakeResolver struct {
	txt   map[string][]string
	cname map[string]string
}

func (f fakeResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	v, ok := f.txt[name]
	if !ok {
		return nil, errors.New("not found")
	}
	return v, nil
}
func (f fakeResolver) LookupCNAME(_ context.Context, name string) (string, error) {
	v, ok := f.cname[name]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}

func TestVerifyProviderWithTXTAndCNAMEDKIM(t *testing.T) {
	f := fakeResolver{txt: map[string][]string{"vrooli.com": {"v=spf1 include:mailgun.org ~all"}, "mailgun.org": {"v=spf1 include:_spf.eu.mailgun.org ~all"}, "_spf.eu.mailgun.org": {"v=spf1 include:_spf.mailgun-edge.org ~all"}, "_spf.mailgun-edge.org": {"v=spf1 a ~all"}, "k1._domainkey.vrooli.com": {"v=DKIM1; k=rsa; p=mailgun-key"}, "_dmarc.vrooli.com": {"v=DMARC1; p=reject; aspf=s"}}, cname: map[string]string{"s1._domainkey.vrooli.com": "s1.provider.example."}}
	s := New(f)
	r := s.Verify(context.Background(), "vrooli.com", []ProviderRequirement{{Name: "Mailgun", SPFMechanism: "include:mailgun.org", DKIM: []DKIMRequirement{{Selector: "k1", Type: "TXT", Expected: "mailgun-key"}}}, {Name: "Other", SPFMechanism: "include:other.example", DKIM: []DKIMRequirement{{Selector: "s1", Type: "CNAME", Expected: "provider.example"}}}})
	if r.Providers[0].Status != Pass || r.Providers[0].Cost != 4 {
		t.Fatalf("mailgun = %#v", r.Providers[0])
	}
	if r.Providers[1].Status != Fail || r.Providers[1].Record == "" {
		t.Fatalf("other = %#v", r.Providers[1])
	}
	if r.DMARC.Status != Pass || r.DMARC.Detail == "" {
		t.Fatalf("dmarc = %#v", r.DMARC)
	}
}

func TestVerifyCacheIncludesDomainAndRequirements(t *testing.T) {
	f := fakeResolver{txt: map[string][]string{"a.example": {"v=spf1 include:a.example ~all"}, "_dmarc.a.example": {"v=DMARC1; p=reject"}, "b.example": {"v=spf1 include:b.example ~all"}, "_dmarc.b.example": {"v=DMARC1; p=reject"}}}
	s := New(f)
	if got := s.Verify(context.Background(), "a.example", nil).Domain; got != "a.example" {
		t.Fatal(got)
	}
	if got := s.Verify(context.Background(), "b.example", nil).Domain; got != "b.example" {
		t.Fatal(got)
	}
}

func TestVerifyRejectsDuplicateSPFAndMissingMechanism(t *testing.T) {
	f := fakeResolver{txt: map[string][]string{
		"duplicate.example":        {"v=spf1 include:mailgun.org ~all", "v=spf1 -all"},
		"missing.example":          {"v=spf1 include:other.example ~all"},
		"other.example":            {"v=spf1 a ~all"},
		"_dmarc.duplicate.example": {"v=DMARC1; p=reject"},
		"_dmarc.missing.example":   {"v=DMARC1; p=reject"},
	}}
	s := New(f)
	for _, tc := range []struct{ domain, mechanism, want string }{{"duplicate.example", "include:mailgun.org", "exactly one SPF"}, {"missing.example", "include:mailgun.org", "does not authorize"}} {
		r := s.Verify(context.Background(), tc.domain, []ProviderRequirement{{Name: "Mailgun", SPFMechanism: tc.mechanism}})
		if r.Providers[0].Status != Fail || !strings.Contains(r.Providers[0].Detail, tc.want) {
			t.Fatalf("%s verdict = %#v", tc.domain, r.Providers[0])
		}
	}
}

func TestVerifyRejectsSPFOverLookupBudget(t *testing.T) {
	txt := map[string][]string{"budget.example": {"v=spf1 include:spf-0.example ~all"}, "_dmarc.budget.example": {"v=DMARC1; p=reject"}}
	for i := 0; i < 11; i++ {
		host := fmt.Sprintf("spf-%d.example", i)
		if i == 10 {
			txt[host] = []string{"v=spf1 a ~all"}
		} else {
			txt[host] = []string{fmt.Sprintf("v=spf1 include:spf-%d.example ~all", i+1)}
		}
	}
	r := New(fakeResolver{txt: txt}).Verify(context.Background(), "budget.example", []ProviderRequirement{{Name: "Mailgun", SPFMechanism: "include:spf-0.example"}})
	if r.Providers[0].Status != Fail || !strings.Contains(r.Providers[0].Detail, "cost 11") {
		t.Fatalf("budget verdict = %#v", r.Providers[0])
	}
}

func TestVrooliLiveRecordsAuthorizeMailgun(t *testing.T) {
	resolver := NetResolver{Resolver: net.DefaultResolver}
	r := New(resolver).Verify(context.Background(), "vrooli.com", []ProviderRequirement{{Name: "Mailgun", SPFMechanism: "include:mailgun.org", DKIM: []DKIMRequirement{{Selector: "k1", Type: "TXT"}}}})
	if len(r.Providers) != 1 || r.Providers[0].Status != Pass {
		t.Fatalf("live Mailgun verdict = %#v", r)
	}
	if r.Providers[0].Cost != 5 {
		t.Fatalf("live SPF lookup cost = %d, want 5 from the currently published nested includes", r.Providers[0].Cost)
	}
	if r.DMARC.Status != Pass || !strings.Contains(strings.ToLower(r.DMARC.Detail), "p=reject") {
		t.Fatalf("live DMARC verdict = %#v", r.DMARC)
	}
}

func TestVerifyProviderAuthorizationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, terms, target string
		keys                []string
		want                Status
	}{
		{"published", "+INCLUDE:Provider.Example", "s1.Provider.Example.", []string{"v=DKIM1; p=AbC="}, Pass},
		{"lookalike", "include:provider.example.invalid", "provider.example", []string{"p=AbC="}, Fail},
		{"negative", "-include:provider.example", "provider.example", []string{"p=AbC="}, Fail},
		{"unreachable", "-all include:provider.example", "provider.example", []string{"p=AbC="}, Fail},
		{"prefix", "include:provider.example", "otherprovider.example", []string{"p=AbC="}, Fail},
		{"suffix", "include:provider.example", "provider.example.invalid", []string{"p=AbC="}, Fail},
		{"unrelated", "include:provider.example", "provider.example", []string{"verification=1"}, Fail},
		{"revoked", "include:provider.example", "provider.example", []string{"v=DKIM1; p="}, Fail},
		{"ambiguous", "include:provider.example", "provider.example", []string{"p=AbC=", "p=XyZ="}, Fail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := fakeResolver{txt: map[string][]string{
				"sender.example":               {"v=spf1 " + tc.terms + " ~all"},
				"provider.example":             {"v=spf1 -all"},
				"provider.example.invalid":     {"v=spf1 -all"},
				"k1._domainkey.sender.example": tc.keys,
			}, cname: map[string]string{"s1._domainkey.sender.example": tc.target}}
			req := ProviderRequirement{Name: "provider", SPFMechanism: "include:provider.example", DKIM: []DKIMRequirement{{Selector: "s1", Type: "CNAME", Expected: "provider.example"}, {Selector: "k1", Type: "TXT"}}}
			got := New(resolver).Verify(context.Background(), "sender.example", []ProviderRequirement{req}).Providers[0]
			if got.Status != tc.want {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestVerifySenderRequiresProvisionedSelectors(t *testing.T) {
	s := New(fakeResolver{txt: map[string][]string{"sender.example": {"v=spf1 include:provider.example -all"}, "provider.example": {"v=spf1 -all"}}})
	req := ProviderRequirement{Name: "provider", SPFMechanism: "include:provider.example"}
	for _, want := range []Status{Pass, Fail} {
		got := s.Verify(context.Background(), "sender.example", []ProviderRequirement{req}).Providers[0]
		if got.Status != want {
			t.Fatalf("got %+v, want %s", got, want)
		}
		req.RequireSenderAuth = true
	}
}

func TestVerifyNestedSPFBudget(t *testing.T) {
	for _, tc := range []struct {
		name   string
		nested []string
		want   Status
		cost   int
	}{
		{"missing", []string{"v=spf10 -all"}, Fail, 1},
		{"duplicate", []string{"v=spf1 -all", "v=spf1 ~all"}, Fail, 1},
		{"cycle", []string{"v=spf1 include:Sender.Example. -all"}, Fail, 2},
		{"at limit", []string{"v=spf1 a mx ptr exists:one.example a/24 mx:two.example a a a ~all"}, Pass, 10},
		{"over limit", []string{"v=spf1 a mx ptr exists:one.example a/24 mx:two.example a a a a ~all"}, Fail, 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := fakeResolver{txt: map[string][]string{"sender.example": {"v=spf1 INCLUDE:Provider.Example -all"}, "provider.example": tc.nested}}
			v := New(resolver).Verify(context.Background(), "sender.example", []ProviderRequirement{{SPFMechanism: "include:provider.example"}}).Providers[0]
			if v.Status != tc.want || v.Cost != tc.cost {
				t.Fatalf("got %+v, want %s cost %d", v, tc.want, tc.cost)
			}
		})
	}
}
