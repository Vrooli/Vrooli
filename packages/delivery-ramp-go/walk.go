package deliveryramp

// WalkEvidence extends a build journey with customer-facing identity and
// observations. DownloadSHA256 is measured in the guest, never prefilled.
type WalkEvidence struct {
	// Planned inputs are separate from the observations returned by the guest.
	PreviousVersion string         `json:"previous_version,omitempty"`
	ExpectedOffer   *ObservedOffer `json:"expected_offer,omitempty"`
	ID              string         `json:"id"`
	Shop            string         `json:"shop"`
	Version         string         `json:"version"`
	CandidateSHA256 string         `json:"candidate_sha256"`
	DownloadSHA256  string         `json:"download_sha256,omitempty"`
	Device          string         `json:"device,omitempty"`
	SystemVersion   string         `json:"system_version,omitempty"`
	ImageSHA256     string         `json:"image_sha256,omitempty"`
	BootID          string         `json:"boot_id,omitempty"`
	// AppHosts are attributed to the downloaded app during its useful action.
	// Destinations also includes browser, checkout and updater traffic.
	AppHosts     []string `json:"app_hosts,omitempty"`
	Destinations []string `json:"destinations,omitempty"`
	// Retain evidence loss after invalid entries are removed. Re-reading a
	// sanitized record cannot make the original log complete.
	DestinationsIncomplete bool   `json:"destinations_incomplete,omitempty"`
	Destroyed              bool   `json:"destroyed"`
	Reason                 string `json:"reason,omitempty"`
	ListingNote            string `json:"listing_note,omitempty"`
}

// ObservedOffer is measured independently on the public page and at
// checkout. AmountMinor is the recurring amount after any free trial.
type ObservedOffer struct {
	Currency    string `json:"currency"`
	AmountMinor int    `json:"amount_minor"`
	Interval    string `json:"interval"`
	TrialDays   int    `json:"trial_days"`
	Audience    string `json:"audience"`
}

// WalkMeasurements records only observations relevant to the step. No
// payment IDs, order contents, saved documents or device commands belong here.
type WalkMeasurements struct {
	Warning         bool   `json:"warning,omitempty"`
	Found           bool   `json:"found,omitempty"`
	PriceLink       bool   `json:"price_link,omitempty"`
	CardField       bool   `json:"card_field,omitempty"`
	Opened          bool   `json:"opened,omitempty"`
	ActionMatched   bool   `json:"action_matched,omitempty"`
	TestOrder       bool   `json:"test_order,omitempty"`
	Unlocked        bool   `json:"unlocked,omitempty"`
	Receipt         bool   `json:"receipt,omitempty"`
	PreviousVersion string `json:"previous_version,omitempty"`
	CurrentVersion  string `json:"current_version,omitempty"`
	Automatic       bool   `json:"automatic,omitempty"`
	SavedDataKept   bool   `json:"saved_data_kept,omitempty"`
	Cancelled       bool   `json:"cancelled,omitempty"`
	Refunded        bool   `json:"refunded,omitempty"`
	Removed         bool   `json:"removed,omitempty"`
}

// WalkDecision preserves distinctions lost in the shared step disposition.
// A manual observation names the person who made it.
type WalkDecision struct {
	Measurements *WalkMeasurements `json:"measurements,omitempty"`
	Offer        *ObservedOffer    `json:"offer,omitempty"`
	Verdict      string            `json:"verdict"`
	Judge        string            `json:"judge"`
	Person       string            `json:"person,omitempty"`
	Money        string            `json:"money"`
	Reason       string            `json:"reason,omitempty"`
}
