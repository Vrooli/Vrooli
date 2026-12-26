package catalog

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

const paymentSpec = "https://openrouter.ai/openapi.json"

func paymentOffers(args []string) error {
	if len(args) != 1 || args[0] != "openrouter" {
		return fmt.Errorf("usage: api-library catalog payments openrouter")
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(paymentSpec)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("OpenRouter specification returned HTTP %d", res.StatusCode)
	}
	tokens, err := tempoOffers(res.Body)
	if err != nil {
		return err
	}
	fmt.Println("OpenRouter · MPP on Tempo · advertised token contracts only")
	for _, token := range tokens {
		fmt.Printf("Contract %s…%s\n", token[:8], token[len(token)-6:])
	}
	fmt.Println("Source", paymentSpec)
	fmt.Println("Treasury's Base USDC rail is incompatible. These contracts are never deposit addresses.")
	fmt.Println("Setup and billing permissions https://openrouter.ai/api/v1/credits/purchases/setup")
	return nil
}

func tempoOffers(r io.Reader) ([]string, error) {
	var spec struct {
		Paths map[string]struct {
			Post struct {
				Payment struct {
					Offers []struct{ Method, Intent, Currency string }
				} `json:"x-payment-info"`
			}
		}
	}
	const limit = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, fmt.Errorf("oversized OpenRouter specification")
	}
	if err = json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	var tokens []string
	address := regexp.MustCompile("^0x[0-9a-fA-F]{40}$")
	for _, offer := range spec.Paths["/credits/purchases"].Post.Payment.Offers {
		if offer.Method == "tempo" && offer.Intent == "charge" && address.MatchString(offer.Currency) {
			tokens = append(tokens, offer.Currency)
		}
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("no supported Tempo charge offers confirmed")
	}
	return tokens, nil
}
