package office

import (
	"context"
	"deployment-manager/internal/listing"
	"fmt"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"slices"
	"time"
)

type Paper struct {
	EstimateDays int      `json:"estimate_days"`
	Requested    string   `json:"requested,omitempty"`
	FollowUp     string   `json:"follow_up,omitempty"`
	Due          bool     `json:"due,omitempty"`
	After        string   `json:"after,omitempty"`
	BlockedBy    string   `json:"blocked_by,omitempty"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Shops        []string `json:"shops"`
	State        string   `json:"state"`
	Days         int      `json:"days"`
	Ends         string   `json:"ends"`
}
type requirement struct {
	id, name string
	shops    []string
}

func (s *Service) papers(d State) []Paper {
	requirements := s.requirements(d)
	now := s.now().UTC().Truncate(24 * time.Hour)
	result := []Paper{}
	for _, req := range requirements {
		r := d.Records[req.id]
		p := Paper{ID: req.id, Name: req.name, Shops: req.shops, State: r.Status, Ends: r.Ends}
		p.EstimateDays = max(1, policy.Papers[req.id].Days)
		if r.Status == "waiting" {
			p.Requested = r.Requested
			// An undated legacy request needs a human check now.
			p.Due = true
			if start, err := time.Parse(time.DateOnly, r.Requested); err == nil {
				p.FollowUp = date(start.AddDate(0, 0, p.EstimateDays))
				p.Due = date(now) >= p.FollowUp
			}
		}
		if r.Status == "" {
			p.State = "missing"
		}
		if r.Status == "ok" && r.Ends != "" {
			exp, err := time.Parse(time.DateOnly, r.Ends)
			p.Days = int(exp.Sub(now) / (24 * time.Hour))
			if err != nil || p.Days <= 0 {
				p.State = "expired"
			} else if p.Days <= 30 {
				p.State = "soon"
			}
		}
		result = append(result, p)
	}

	linkDependencies(result)
	return result
}

func linkDependencies(result []Paper) {
	for i, p := range result {
		for after := policy.Papers[p.ID].After; after != ""; after = policy.Papers[after].After {
			j := slices.IndexFunc(result, func(r Paper) bool { return r.ID == after })
			if j < 0 {
				break
			}
			if result[i].After == "" {
				result[i].After = result[j].Name
			}
			if result[j].State != "ok" && result[j].State != "soon" {
				result[i].BlockedBy = result[j].Name
			}
		}
	}

}

func (s *Service) requirements(d State) []requirement {
	requirements := []requirement{
		{"site", "Web address", []string{"website", "linux"}},
		{"bank", "Bank and tax", []string{"website", "linux", "vrooli", "chrome"}},
		{"applepay", "Getting paid by Apple", []string{"ios"}},
		{"googlepay", "Getting paid by Google", []string{"play"}},
		{"signature", "Windows signature", []string{"website"}},
	}
	if d.Seller.Kind != "me" {
		requirements = append(requirements, requirement{"biz", "Business number", []string{"ios", "play", "win", "mac"}})
	}
	// Provider names are shared across shops. An unknown shop's paperwork
	// appears without a UI change or a second registry of store IDs.
	names := map[string]string{"Google Play Console": "Google Play account", "Partner Center": "Microsoft Store account", "Chrome Web Store developer": "Chrome account", "Developer ID": "Mac certificate", "Apple Developer Program": "Apple membership"}
	for _, shop := range s.catalog {
		for _, id := range shop.Papers {
			name := names[id]
			if name == "" {
				name = id
			}
			pos := slices.IndexFunc(requirements, func(r requirement) bool { return r.id == id })
			if pos < 0 {
				requirements = append(requirements, requirement{id, name, []string{shop.ID}})
			} else {
				requirements[pos].shops = append(requirements[pos].shops, shop.ID)
			}
		}
	}
	for i, r := range requirements {
		if r.id == "Apple Developer Program" && !slices.Contains(r.shops, "mac") {
			requirements[i].shops = append(r.shops, "mac")
		}
	}

	return requirements
}

func (s *Service) Parts(ctx context.Context, shop, platform string, paid bool) ([]ramp.Part, error) {
	d, err := s.Load(ctx)
	if err != nil {
		return nil, err
	}
	return RequiredParts(d.Seller, s.papers(d), shop, platform, paid), nil
}

func RequiredParts(seller Seller, papers []Paper, shop, platform string, paid bool) []ramp.Part {
	var out []ramp.Part
	if seller.Kind == "" {
		out = append(out, ramp.Part{What: "Choose who’s selling", Who: "you", OfficeID: "seller", Proof: "Seller in Office", Minutes: 2})
	}
	for _, p := range papers {
		if p.State == "ok" || p.State == "soon" || !applies(p, shop, platform, paid) {
			continue
		}
		who, minutes := "you", 3
		if p.State == "waiting" && !p.Due {
			who, minutes = "provider", 0
		}
		if p.BlockedBy != "" {
			who, minutes = "waiting", 0
		}
		out = append(out, ramp.Part{What: fmt.Sprintf("%s · %s", p.Name, p.State), Who: who, OfficeID: "paper:" + p.ID, WaitsFor: p.BlockedBy, Minutes: minutes, Proof: "Confirm in Office after checking with the provider"})
	}
	return out
}

// Requirements takes one consistent snapshot for the whole catalog.
func (s *Service) Requirements(ctx context.Context) (State, []Paper, error) {
	d, err := s.Load(ctx)
	if err != nil {
		return State{}, nil, err
	}
	return d, s.papers(d), nil
}

// ReleaseParts is shared by the initial action and the queued release.
// The worker must see edits and newly effective shop rules before it acts.
func (s *Service) ReleaseParts(ctx context.Context, id, platform string, draft *ramp.Listing) ([]ramp.Part, error) {
	if draft == nil || draft.App == "" {
		return nil, ErrInvalid
	}
	for _, raw := range s.catalog {
		if raw.ID != id || !slices.Contains(raw.Accepts, platform) {
			continue
		}
		settings, papers, err := s.Requirements(ctx)
		if err != nil {
			return nil, err
		}
		now := s.now()
		shop, _ := ApplyChanges(raw, now)
		paid := draft.Price.MonthlyCents > 0
		parts := RequiredParts(settings.Seller, papers, id, platform, paid)
		opening := Estimate(settings, papers, id, draft.App, platform, paid, now)
		parts = append(parts, opening.TestParts()...)
		return append(parts, listing.Parts(draft, shop)...), nil
	}
	return nil, ErrInvalid
}

// StoreSetup identifies the Office records the operator can edit for a
// distribution channel. Direct Mac downloads use Developer ID separately.
type StoreSetup struct {
	Account  string   `json:"account"`
	Business []string `json:"business"`
}

func SetupFor(papers []Paper, shop, platform string, paid bool) *StoreSetup {
	account := map[string]string{
		"ios":   "Apple Developer Program",
		"mac":   "Apple Developer Program",
		"win":   "Partner Center",
		"play":  "Google Play Console",
		"linux": "site",
	}[shop]
	if account == "" {
		return nil
	}
	setup := &StoreSetup{Account: account, Business: []string{}}
	for _, p := range papers {
		if p.ID == account || p.ID == "Developer ID" {
			continue
		}
		// Mac App Store earnings share the Apple agreement with iOS.
		channel := shop
		if shop == "mac" && p.ID == "applepay" {
			channel = "ios"
		}
		if applies(p, channel, platform, paid) {
			setup.Business = append(setup.Business, p.ID)
		}
	}
	return setup
}
