package surfaces

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	instance "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	setup "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup/setup_v1connect"
)

const manager = "compute-manager"

type computeSource struct {
	auth authn.Config
	port func(context.Context, string, string) (int, error)
}

func newComputeSource(auth authn.Config) computeSource {
	return computeSource{auth, discovery.ResolveScenarioPort}
}

type computeView struct {
	ManagerURL string         `json:"manager_url,omitempty"`
	Online     bool           `json:"online"`
	Offers     []computeOffer `json:"offers"`
	CanQuote   bool           `json:"can_quote,omitempty"`
	// nil means terms could not be verified. Only the owner can report an empty inventory.
	Rentals *[]rental `json:"rentals,omitempty"`
}

type computeOffer struct {
	Provider     string   `json:"provider"`
	Name         string   `json:"name"`
	Size         string   `json:"size"`
	Label        string   `json:"label"`
	Regions      []string `json:"regions"`
	CPUs         uint32   `json:"cpus"`
	MemoryGB     uint32   `json:"memory_gb"`
	Slots        uint32   `json:"slots"`
	Seconds      uint32   `json:"seconds"`
	LeaseSeconds uint32   `json:"lease_seconds"`
	ReviewPath   string   `json:"review_path"`
	image        string
}

type rental struct {
	ID       string     `json:"id"`
	Provider string     `json:"provider"`
	Region   string     `json:"region,omitempty"`
	Size     string     `json:"size,omitempty"`
	State    string     `json:"state"`
	Cleanup  *time.Time `json:"cleanup,omitempty"`
	Estimate *estimate  `json:"estimate,omitempty"`
}

type estimate struct {
	Currency string    `json:"currency"`
	Monthly  int64     `json:"monthly_minor"`
	Tax      string    `json:"tax"`
	Observed time.Time `json:"observed"`
}

type priceView struct {
	Estimate  *estimate  `json:"estimate,omitempty"`
	Expires   *time.Time `json:"expires,omitempty"`
	Cap       int64      `json:"cap_minor,omitempty"`
	WithinCap bool       `json:"within_cap"`
	Ready     bool       `json:"ready"`
}

// Only the public catalogue is available to an ordinary local workspace.
// A verified caller's own proof can accompany one specific read on loopback.
// Neither the public catalogue nor a price check grants the ability to order.
func (c computeSource) reader(r *http.Request, procedure string) (rpc.InstanceServiceClient, error) {
	local, err := c.auth.LocalReadClient(r, manager, procedure, c.origin)
	if err != nil {
		return nil, err
	}
	return rpc.NewInstanceServiceClient(local, local.BaseURL()), nil
}

func (c computeSource) origin(ctx context.Context, _ string) (string, error) {
	port, err := c.port(ctx, manager, "API_PORT")
	if err != nil {
		return "", err
	}
	return "http://127.0.0.1:" + strconv.Itoa(port), nil
}

func (c computeSource) offers(ctx context.Context) ([]computeOffer, error) {
	origin, err := c.origin(ctx, manager)
	if err != nil {
		return nil, err
	}
	client := catalog.NewSetupServiceClient(&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}, origin, connect.WithReadMaxBytes(256<<10))
	list, err := client.ListProviders(ctx, connect.NewRequest(&setup.ListProvidersRequest{}))
	if err != nil {
		return nil, err
	}
	offers := []computeOffer{}
	for _, provider := range list.Msg.Providers {
		for _, offer := range provider.Offers {
			// A general VPS is not an interactive desktop or a browser. Present
			// only workloads for which the owner publishes a matching review.
			for _, w := range offer.Workloads {
				if w.Scenario != "device-control" || w.OfferId != "website-verification" ||
					!strings.HasPrefix(w.ComputeManagerReviewPath, "/request#job?") ||
					provider.Id == "" || offer.Id == "" || len(offer.Regions) == 0 || w.Image == "" ||
					w.BrowserSlots == 0 || w.ExecutionSeconds == 0 || w.LeaseSeconds == 0 {
					continue
				}
				offers = append(offers, computeOffer{
					Provider: provider.Id, Name: provider.Name, Size: offer.Id, Label: offer.Label, Regions: offer.Regions,
					CPUs: offer.VcpuCount, MemoryGB: offer.MemoryGb, Slots: w.BrowserSlots, Seconds: w.ExecutionSeconds,
					LeaseSeconds: w.LeaseSeconds, ReviewPath: w.ComputeManagerReviewPath, image: w.Image,
				})
			}
		}
	}
	return offers, nil
}

func (s *service) computeOptions(_ http.ResponseWriter, q request) (any, error) {
	if q.ContentLength != 0 || q.token != "" || (q.URL.RawQuery != "" && q.URL.RawQuery != "manage=1") {
		return nil, errInvalid
	}
	ctx, cancel := context.WithTimeout(q.Context(), 3*time.Second)
	defer cancel()
	view := computeView{Offers: []computeOffer{}}
	c := s.compute
	if c.port == nil || coredb.IsTestMode(ctx) {
		return view, nil
	}
	if port, err := c.port(ctx, manager, discovery.UIPortKey); err == nil {
		view.ManagerURL = discovery.BrowserURLForHost(discovery.ExternalHost(q.Request), manager, port)
	}
	offers, err := c.offers(ctx)
	if err == nil {
		view.Online, view.Offers = true, offers
	}
	if q.URL.RawQuery == "manage=1" {
		r := q.WithContext(ctx)
		principal, _ := identity.PrincipalFromContext(ctx)
		if principal.Source == identity.SourcePersonalLocal && view.Online {
			_, err := c.reader(r, rpc.InstanceServicePreviewInstanceProcedure)
			view.CanQuote = err == nil
		}
		view.Rentals = c.rentals(r)
	}
	return view, nil
}

func (c computeSource) rentals(r *http.Request) *[]rental {
	client, err := c.reader(r, rpc.InstanceServiceListInstancesProcedure)
	if err != nil {
		return nil
	}
	list, err := client.ListInstances(r.Context(), connect.NewRequest(&instance.ListInstancesRequest{}))
	if err != nil {
		return nil
	}
	out := []rental{}
	receipts, _ := c.reader(r, rpc.InstanceServiceGetSpendReceiptProcedure)
	for _, host := range list.Msg.Instances {
		if host.State == instance.InstanceState_INSTANCE_STATE_DESTROYED || host.Id == "" {
			continue
		}
		item := rental{ID: host.Id, Provider: host.Provider, Region: host.Region, Size: host.Size,
			State: strings.ToLower(strings.TrimPrefix(host.State.String(), "INSTANCE_STATE_"))}
		if host.ExpiresAt.IsValid() && host.ExpiresAt.Seconds > 0 {
			cleanup := host.ExpiresAt.AsTime()
			item.Cleanup = &cleanup
		}
		if receipts != nil && host.SpendIdempotencyKey != "" {
			response, err := receipts.GetSpendReceipt(r.Context(), connect.NewRequest(&instance.GetSpendReceiptRequest{IdempotencyKey: host.SpendIdempotencyKey}))
			if err == nil {
				p := response.Msg.Receipt
				if p != nil && p.IdempotencyKey == host.SpendIdempotencyKey && p.Provider == host.Provider &&
					p.InstanceId != "" && p.InstanceId == host.ProviderInstanceId && p.Region == host.Region && p.Size == host.Size && p.ObservedAt.IsValid() {
					item.Estimate = monthly(p.Currency, p.TaxBasis, p.TotalMinorPerMonth, p.ServerMinorPerMonth, p.Ipv4MinorPerMonth, p.ObservedAt.AsTime())
				}
			}
		}
		out = append(out, item)
	}
	return &out
}

// Keep exact provider units. A monthly estimate can't be divided by the
// cleanup timer to infer a session price or a final bill.
func monthly(currency, tax string, total, server, network int64, observed time.Time) *estimate {
	if len(currency) != 3 || strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" ||
		(tax != "pre-tax" && tax != "tax-inclusive") || total < 0 || total > 1<<53-1 ||
		server < 0 || network < 0 || total-server != network || observed.Unix() <= 0 || observed.After(time.Now()) {
		return nil
	}
	return &estimate{currency, total, tax, observed}
}

func (s *service) computePrice(_ http.ResponseWriter, q request) (any, error) {
	ctx, cancel := context.WithTimeout(q.Context(), 5*time.Second)
	defer cancel()
	c := s.compute
	principal, _ := identity.PrincipalFromContext(ctx)
	if c.port == nil || coredb.IsTestMode(ctx) || principal.Source != identity.SourcePersonalLocal {
		return nil, errUnsupported
	}
	query := q.URL.Query()
	if q.ContentLength != 0 || q.token != "" || len(query) != 3 || len(query["provider"]) != 1 || len(query["size"]) != 1 || len(query["region"]) != 1 {
		return nil, errInvalid
	}
	client, err := c.reader(q.WithContext(ctx), rpc.InstanceServicePreviewInstanceProcedure)
	if err != nil {
		return nil, errUnsupported
	}
	offers, err := c.offers(ctx)
	if err != nil {
		return priceView{}, nil
	}
	region := query.Get("region")
	for _, o := range offers {
		if query.Get("provider") != o.Provider || query.Get("size") != o.Size || !slices.Contains(o.Regions, region) {
			continue
		}
		selection := &instance.RequestInstanceRequest{IdempotencyKey: "device-control-preview-" + uuid.NewString(), Provider: o.Provider, Region: region, Size: o.Size, Image: o.image, LifetimeSeconds: int64(o.LeaseSeconds)}
		result, err := client.PreviewInstance(ctx, connect.NewRequest(&instance.PreviewInstanceRequest{Selection: selection}))
		if err != nil {
			return priceView{}, nil
		}
		p := result.Msg
		if p.Provider != selection.Provider || p.Size != selection.Size || p.Image != selection.Image || p.Region != selection.Region || p.LifetimeSeconds != selection.LifetimeSeconds ||
			p.OfferId == "" || p.SourceVersion == "" || !strings.HasPrefix(p.SourceUrl, "https://") || !p.ObservedAt.IsValid() || !p.ExpiresAt.IsValid() {
			return priceView{}, nil
		}
		expires := p.ExpiresAt.AsTime()
		bill := monthly(p.Currency, p.TaxBasis, p.TotalMinorPerMonth, p.ServerMinorPerMonth, p.Ipv4MinorPerMonth, p.ObservedAt.AsTime())
		if bill == nil || !expires.After(time.Now()) {
			return priceView{}, nil
		}
		within := p.WithinCap && p.CapMonthlyMinor > 0 && p.TotalMinorPerMonth <= p.CapMonthlyMinor
		return priceView{bill, &expires, p.CapMonthlyMinor, within, within && p.PurchaseReady && p.ReviewDigest != ""}, nil
	}
	return nil, errInvalid
}
