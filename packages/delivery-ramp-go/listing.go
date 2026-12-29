package deliveryramp

// Listing is the editable source. It never confers permission to publish or change a subscription.
type Listing struct {
	App      string `json:"app"`
	Revision int64  `json:"revision"`
	Brand    string `json:"brand"`
	Name     string `json:"name"`
	ListingWords
	Category     string                  `json:"category"`
	Help         string                  `json:"help"`
	Privacy      string                  `json:"privacy"`
	Terms        string                  `json:"terms"`
	Leaving      string                  `json:"leaving"`
	Papers       []string                `json:"papers"`
	Facts        map[string]ListingFact  `json:"facts"`
	Overrides    map[string]string       `json:"overrides"`
	Translations map[string]ListingWords `json:"translations"`
	Pictures     []ListingPicture        `json:"pictures"`
	Look         string                  `json:"look"`
	Price        ListingPrice            `json:"price"`
}
type ListingWords struct {
	Short       string `json:"short"`
	Description string `json:"description"`
	Keywords    string `json:"keywords"`
}
type ListingFact struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}
type ListingPicture struct {
	ID       string            `json:"id"`
	Shape    string            `json:"shape"`
	Version  string            `json:"version"`
	Image    string            `json:"image"`
	Captions map[string]string `json:"captions"`
	Hidden   bool              `json:"hidden"`
}
type ListingPrice struct {
	MonthlyCents int    `json:"monthly_cents"`
	TrialDays    int    `json:"trial_days"`
	Tax          bool   `json:"tax"`
	Audience     string `json:"audience"`
}

// ListingFrame associates a redacted app screenshot with one stable page.
// The bytes travel only from an admitted device session to the private draft.
type ListingFrame struct {
	Page      string
	CaptureID string
	PNG       []byte
}

// ValidDraft allows an undecided audience until the seller sets a price.
func (p ListingPrice) ValidDraft() bool {
	return p.MonthlyCents >= 0 && p.MonthlyCents <= 100000000 &&
		(p.TrialDays == 0 || p.TrialDays == 7 || p.TrialDays == 14) &&
		(p.Audience == "" || p.Audience == "new" || p.Audience == "all")
}

// Offer excludes the seller's tax estimate from the customer-facing terms.
func (p ListingPrice) Offer() ObservedOffer {
	return ObservedOffer{Currency: "USD", AmountMinor: p.MonthlyCents, Interval: "month", TrialDays: p.TrialDays, Audience: p.Audience}
}
