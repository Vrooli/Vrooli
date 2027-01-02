package naming_test

import (
	"context"
	"testing"

	"compute-manager/internal/naming"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/rentable"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/proto"
)

const gb = 1 << 30

// Every provider's own answers, read by its own adapter, give a name and a
// place a person can read.
func TestEveryProvidersOffersReadAsWhatTheyAre(t *testing.T) {
	want := map[string]string{
		"hetzner/nbg1/cx23":                         "2 cores, 4 GB · Nuremberg, Germany",
		"hetzner/ash/ccx23":                         "4 cores, 16 GB · Ashburn, United States",
		"digitalocean/nyc3/s-2vcpu-4gb":             "2 cores, 4 GB · New York 3, United States",
		"digitalocean/nyc3/gpu-4000adax1-20gb":      "8 cores, 32 GB, RTX4000 Ada 20 GB · New York 3, United States",
		"runpod/EU-RO-1/NVIDIA GeForce RTX 4090":    "16 cores, 64 GB, RTX 4090 24 GB · Romania",
		"runpod/US-KS-2/2x NVIDIA GeForce RTX 4090": "32 cores, 128 GB, 2× RTX 4090 24 GB · Kansas 2, United States",
		"runpod/CA-MTL-1/NVIDIA A40":                "9 cores, 50 GB, A40 48 GB · Montreal, Canada",
		"shadeform/canada-1/hyperstack:A6000":       "16 cores, 64 GB, A6000 48 GB · Canada",
		"shadeform/us-east-1/lambdalabs:H100":       "26 cores, 200 GB, H100 80 GB · United States",
	}
	seen := map[string]string{}
	for _, row := range rentable.All() {
		cloud, base, stop := pretend.Serve(row.ID, nil)
		t.Cleanup(stop)
		cloud.SetKey(pretend.FullKey, pretend.Key{Look: true, Create: true, Delete: true, Account: "account-1"})
		adapter := row.New(rentable.Parts{BaseURL: base, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }, Now: cloud.Now})
		offers, err := adapter.(provider.OfferSource).Offers(context.Background())
		require.NoError(t, err, row.ID)
		require.NotEmpty(t, offers, row.ID)
		for _, o := range offers {
			offer := &rentalv1.Offer{Region: o.Region, RegionName: o.RegionName, Size: o.Size, Name: o.Name, Hardware: &computersv1.Hardware{Cores: o.Cores, MemoryBytes: o.MemoryBytes, GpuName: o.GPUName, GpuMemoryBytes: o.GPUMemoryBytes}}
			naming.English.Offer(offer)
			assert.Equal(t, o.Size, offer.GetSize(), "the provider's own name stays")
			assert.NotEqual(t, o.Name, offer.GetName(), row.ID)
			assert.NotEqual(t, o.Region, offer.GetRegionName(), row.ID)
			seen[row.ID+"/"+o.Region+"/"+o.Size] = offer.GetName() + " · " + offer.GetRegionName()
		}
	}
	for id, said := range want {
		assert.Equal(t, said, seen[id], id)
	}
}

func TestThreeLanguagesAndTheReadersDigits(t *testing.T) {
	m := naming.Machine{Cores: 8, MemoryBytes: 32 * gb, GPUName: "RTX 4090", GPUMemoryBytes: 24 * gb}
	for header, want := range map[string]string{
		"":                "8 cores, 32 GB, RTX 4090 24 GB",
		"de-DE":           "8 cores, 32 GB, RTX 4090 24 GB",
		"ja-JP,en;q=0.5":  "8コア、32 GB、RTX 4090 24 GB",
		"ar":              "8 أنوية، 32 غ.ب، \u2068RTX 4090\u2069 24 غ.ب",
		"ar-EG-u-nu-arab": "٨ أنوية، ٣٢ غ.ب، \u2068RTX 4090\u2069 ٢٤ غ.ب",
	} {
		assert.Equal(t, want, naming.LanguageOf(header).Hardware(m), header)
		assert.True(t, naming.Given(want, m), header)
	}
	assert.False(t, naming.Given("Voice model", m))
	assert.Equal(t, "ニュルンベルク、ドイツ", naming.LanguageOf("ja").Place("nbg1", "Nuremberg, DE"))
	assert.Equal(t, "نورنبرغ، ألمانيا", naming.LanguageOf("ar").Place("nbg1", "Nuremberg, DE"))
	assert.Equal(t, "1 core, 0.5 GB", naming.English.Hardware(naming.Machine{Cores: 1, MemoryBytes: gb / 2}))
	assert.Equal(t, "20 cores, 1.5 TB, A100 80 GB", naming.English.Hardware(naming.Machine{Cores: 20, MemoryBytes: 1536 * gb, GPUName: "A100_80G", GPUMemoryBytes: 80 * gb}))
}

func TestWhatIsNotKnownKeepsTheProvidersName(t *testing.T) {
	offer := &rentalv1.Offer{Region: "xx-9", RegionName: "Somewhere new", Size: "mystery", Name: "mystery"}
	naming.English.Offer(offer)
	assert.Equal(t, "mystery", offer.GetName())
	assert.Equal(t, "Somewhere new", offer.GetRegionName())
	assert.Equal(t, "xx-9", naming.English.Place("xx-9", ""))
}

func TestAnAnswerIsNamedWhereverItHoldsAnOffer(t *testing.T) {
	ask := func(message proto.Message) { naming.Name(naming.English, message) }
	offer := func() *rentalv1.Offer {
		return &rentalv1.Offer{Region: "fsn1", Name: "cx23", Hardware: &computersv1.Hardware{Cores: 2, MemoryBytes: 4 * gb}}
	}
	list := &rentalv1.ListOffersResponse{Offers: []*rentalv1.Offer{offer()}}
	one := &rentalv1.GetOperationResponse{Operation: &rentalv1.Operation{NextBest: offer()}}
	account := &accountsv1.SetRegionResponse{Account: &accountsv1.Account{Regions: []*accountsv1.Region{{Id: "fsn1", Name: "Falkenstein, DE"}}}}
	ask(list)
	ask(one)
	ask(account)
	assert.Equal(t, "2 cores, 4 GB", list.GetOffers()[0].GetName())
	assert.Equal(t, "Falkenstein, Germany", one.GetOperation().GetNextBest().GetRegionName())
	assert.Equal(t, "Falkenstein, Germany", account.GetAccount().GetRegions()[0].GetName())
}

func TestAReceiptIsNamedForItsReaderUnlessSomebodyChoseTheName(t *testing.T) {
	hardware := &computersv1.Hardware{Cores: 2, MemoryBytes: 4 * gb}
	for stored, want := range map[string]string{
		"2 cores, 4 GB":   "2コア、4 GB",
		"2 cores, 4 GB 3": "2コア、4 GB 3",
		"Tests":           "Tests",
		"Tests 2":         "Tests 2",
		"8 cores, 4 GB":   "8 cores, 4 GB",
	} {
		receipt := &rentalv1.Receipt{ComputerName: stored, Hardware: hardware}
		naming.Name(naming.LanguageOf("ja"), &rentalv1.ListEndedResponse{Receipts: []*rentalv1.Receipt{receipt}})
		assert.Equal(t, want, receipt.GetComputerName(), stored)
	}
}
