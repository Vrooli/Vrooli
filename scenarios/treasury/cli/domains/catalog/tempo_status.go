package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

type samplePrice struct {
	Provider string `json:"provider"`
	Amount   string `json:"ousd,omitempty"`
	State    string `json:"state"`
}
type trialCharge struct {
	Provider string `json:"provider"`
	Amount   string `json:"ousd"`
	Hash     string `json:"hash"`
	Status   string `json:"chain_status"`
}
type trialReport struct {
	Service    tempoService  `json:"treasury_service"`
	Run        runAccess     `json:"treasury_run"`
	Account    string        `json:"account,omitempty"`
	Balance    string        `json:"balance_ousd,omitempty"`
	Remaining  string        `json:"remaining_ousd,omitempty"`
	Expires    string        `json:"expires_at,omitempty"`
	Registered bool          `json:"registered"`
	Samples    []samplePrice `json:"samples"`
	History    string        `json:"history"`
	Charges    []trialCharge `json:"recent_charges"`
}

func sampleState(quote uint64, account, balance string, available uint64, trial trialState) string {
	switch {
	case quote == 0:
		return "quote_unavailable"
	case account == "":
		return "wallet_unavailable"
	case trial.ExpiresAt == "":
		return "trial_unverified"
	case trial.Units < quote:
		return "allowance_low"
	case balance == "":
		return "balance_unverified"
	case available < quote:
		return "balance_low"
	case !trial.Published:
		return "registration_pending"
	default:
		return "quote_covered"
	}
}

type walletReader func(...string) []byte

var txPattern = regexp.MustCompile("^0x[0-9a-fA-F]{64}$")

// Only report trial service charges. Never include raw wallet output or provider headers.
func (r *trialReport) recent(read walletReader) {
	r.History = "unavailable"
	r.Charges = []trialCharge{}
	if r.Account == "" {
		return
	}
	var history struct {
		Network, Account string
		More             bool
		Items            []struct{ Type, Key, Direction, Token, Hash, Service, Amount string }
	}
	if json.Unmarshal(read("activity", "--token", tempoOUSD, "--limit", "20"), &history) != nil || history.Network != "mainnet" || !strings.EqualFold(history.Account, r.Account) || history.Items == nil {
		return
	}
	r.History = "checked"
	if history.More {
		r.History = "partial"
	}
	seen := map[string]bool{}
	for _, item := range history.Items {
		if item.Key != "vrooli-api-trial" || item.Direction != "out" || item.Type != "transfer" || !strings.EqualFold(item.Token, tempoOUSD) {
			continue
		}
		for _, o := range trialOffers {
			if !strings.EqualFold(item.Service, o.Name) {
				continue
			}
			amount, valid := ousdUnits(item.Amount)
			if !valid || amount == 0 || !txPattern.MatchString(item.Hash) || seen[item.Hash] || len(r.Charges) >= 5 {
				r.History = "partial"
				continue
			}
			seen[item.Hash] = true
			var tx struct{ Hash, Network, From, Status string }
			status := "unknown"
			if json.Unmarshal(read("tx", "status", item.Hash), &tx) == nil && tx.Network == "mainnet" && strings.EqualFold(tx.From, r.Account) && strings.EqualFold(tx.Hash, item.Hash) && (tx.Status == "success" || tx.Status == "failed") {
				status = tx.Status
			}
			r.Charges = append(r.Charges, trialCharge{o.Name, item.Amount, item.Hash, status})
		}
	}
}

func tempoStatus(args []string) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "--json" {
		return errors.New("usage: treasury rail tempo-status [--json]")
	}
	r := readTrialReport()
	if len(args) == 1 {
		return json.NewEncoder(os.Stdout).Encode(r)
	}
	fmt.Println("Tempo mainnet · read only · OUSD", r.Account)
	fmt.Println("Treasury adapters · direct MPP", r.Service.Direct, "· OpenRouter reload", r.Service.Reload)
	if r.Service.Next != "" {
		fmt.Println(r.Service.Next)
	}
	fmt.Println("Treasury run", r.Run.RunID, r.Run.State, "·", r.Run.Next)
	if r.Balance != "" {
		fmt.Println("Wallet balance", r.Balance)
	}
	if r.Expires != "" {
		fmt.Println("Trial allowance", r.Remaining, "until", r.Expires)
	}
	for _, s := range r.Samples {
		fmt.Println(s.Provider, s.Amount, s.State)
		switch s.State {
		case "trial_unverified", "allowance_low":
			fmt.Println("Check tempo wallet keys list --network mainnet. For an expired or depleted trial, run treasury rail tempo-setup " + s.Provider + " --renew on swarminator.")
		case "wallet_unavailable", "balance_low":
			fmt.Println("Run treasury rail tempo-setup", s.Provider)
		case "registration_pending":
			fmt.Println("First use may require registration. See Treasury's openrouter-tempo guide before paying.")
		}
	}
	fmt.Println("Recent trial charges", r.History)
	for _, c := range r.Charges {
		fmt.Println(c.Provider, c.Amount, c.Status, c.Hash)
	}
	return nil
}

func readTrialReport() trialReport {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	read := func(params ...string) []byte {
		c, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		b, err := tempoRead(c, append(append([]string{"wallet"}, params...), "--network", "mainnet", "--format", "json")...)
		if err != nil {
			return nil
		}
		return b
	}
	quotes := make([]chan uint64, len(trialOffers))
	for i, o := range trialOffers {
		quotes[i] = make(chan uint64, 1)
		go func() { n, _ := o.preview(ctx); quotes[i] <- n }()
	}
	r := trialReport{Service: liveTempoService(ctx), Run: currentRunAccess(), Account: walletAddress(read("address"))}
	var trial trialState
	var available uint64
	if r.Account != "" {
		r.Balance, available, _ = walletBalance(read("balance", "--token", tempoOUSD), r.Account)
		trial, _ = readTrial(read("keys", "list"), time.Now())
		r.Remaining, r.Expires, r.Registered = trial.Remaining, trial.ExpiresAt, trial.Published
	}
	r.recent(read)
	for i, o := range trialOffers {
		n := <-quotes[i]
		s := samplePrice{Provider: o.Name, State: sampleState(n, r.Account, r.Balance, available, trial)}
		if n > 0 {
			s.Amount = fmt.Sprintf("0.%06d", n)
		}
		r.Samples = append(r.Samples, s)
	}
	return r
}
