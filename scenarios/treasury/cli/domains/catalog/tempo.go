package catalog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	tempoOUSD    = "0x20c0000000000000000000006a37da5c996874be"
	tempoChat    = "https://openrouter.mpp.tempo.xyz/v1/chat/completions"
	tempoPayload = `{"model":"openai/gpt-4o-mini","messages":[{"role":"user","content":"Reply OK"}],"max_tokens":256}`
)

var regexpAddress = regexp.MustCompile("^0x[0-9a-fA-F]{40}$")

func validatePreview(data []byte) (uint64, error) {
	var q struct {
		ChainID                                  int
		Method, Intent, Token, RawAmount         string
		PaymentRequired, WithinBudget, Recurring bool
	}
	err := json.Unmarshal(data, &q)
	atoms, e := strconv.ParseUint(q.RawAmount, 10, 64)
	if err != nil || e != nil || atoms == 0 || atoms > 10000 || q.ChainID != 4217 || q.Method != "tempo" || q.Intent != "charge" || !strings.EqualFold(q.Token, tempoOUSD) || !q.PaymentRequired || !q.WithinBudget || q.Recurring {
		return 0, errors.New("no confirmed one-time Tempo OUSD offer within 0.01 OUSD")
	}
	return atoms, nil
}

type trialOffer struct{ Name, URL, Payload string }

var trialOffers = []trialOffer{
	{"openrouter", tempoChat, tempoPayload},
	{"firecrawl", "https://firecrawl.mpp.tempo.xyz/v2/scrape", `{"url":"https://example.com","formats":["markdown"]}`},
}

func tempoRead(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "tempo", args...)
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH")}
	return cmd.Output()
}

func (o trialOffer) preview(ctx context.Context) (uint64, error) {
	data, err := tempoRead(ctx, "request", "--dry-run", "--funding", "off", "--payment-network", "tempo", "--payment-token", tempoOUSD, "--payment-intent", "charge", "--max-spend", "0.01", "--json", o.Payload, o.URL, "--format", "json")
	if err != nil {
		return 0, errors.New("Tempo preview failed. Check tempo request --version and network access")
	}
	return validatePreview(data)
}

func tempoSetup(args []string) error {
	renew := len(args) > 0 && args[len(args)-1] == "--renew"
	preview := len(args) > 0 && args[len(args)-1] == "--preview"
	if preview || renew {
		args = args[:len(args)-1]
	}
	offer := trialOffers[0]
	if len(args) > 0 {
		found := false
		for _, o := range trialOffers {
			if o.Name == args[0] {
				offer = o
				found = true
			}
		}
		if !found || len(args) > 1 {
			return errors.New("usage: treasury rail tempo-setup [openrouter|firecrawl] [--preview|--renew]")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	atoms, err := offer.preview(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("%s via Tempo · sample request 0.%06d OUSD · no payment made\n", offer.Name, atoms)
	if preview {
		return nil
	}
	if renew {
		return renewTrial(atoms, runWallet)
	}
	return connectWallet(atoms, prepareTempoAccount, runWallet)
}

func runWallet(interactive bool, params ...string) ([]byte, error) {
	c := exec.Command("tempo", append([]string{"wallet"}, params...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TEMPO_") {
			c.Env = append(c.Env, v)
		}
	}
	if interactive {
		c.Stdin = os.Stdin
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		return nil, c.Run()
	}
	return c.Output()
}

const walletApps = "https://wallet.tempo.xyz/apps"

func prepareTempoAccount() error {
	fmt.Println("Do you already see your Tempo Wallet account? [y/N]")
	input := bufio.NewScanner(os.Stdin)
	if !input.Scan() {
		return errors.New("run setup in an interactive terminal")
	}
	if strings.EqualFold(strings.TrimSpace(input.Text()), "y") {
		return nil
	}
	fmt.Println("Sign in at", walletApps, "and finish wallet setup if offered. Verify recovery. Do not fund yet.")
	if err := exec.Command("xdg-open", walletApps).Run(); err != nil {
		fmt.Println("Open the link manually in your regular browser.")
	}
	fmt.Println("Once you see the wallet account, type ready to request approval with that same identity.")
	if !input.Scan() || !strings.EqualFold(strings.TrimSpace(input.Text()), "ready") {
		return errors.New("stopped before requesting access")
	}
	return nil
}

func connectWallet(atoms uint64, prepare func() error, run func(bool, ...string) ([]byte, error)) error {
	address := func() ([]byte, error) { return run(false, "address", "--network", "mainnet", "--format", "json") }
	data, err := address()
	if err != nil {
		var state struct{ Code string }
		if json.Unmarshal(data, &state) != nil || state.Code != "E_NOT_AUTHENTICATED" {
			return errors.New("wallet unavailable. Run tempo wallet doctor")
		}
		if err := prepare(); err != nil {
			return err
		}
		fmt.Println("Review the Tempo ID approval. This machine can spend up to 0.01 OUSD total over one day, including at other recipients. Decline if the displayed limit differs.")
		if _, err = run(true, "login", "--network", "mainnet", "--name", "vrooli-api-trial", "--limit", "0.01:OUSD", "--expiry", "1d"); err != nil {
			return errors.New("Tempo login incomplete. If no account can approve, deny the request and check " + walletApps + " with the same identity before retrying")
		}
		data, err = address()
	}
	if err != nil || !json.Valid(data) {
		return errors.New("unable to verify Tempo address")
	}
	account := walletAddress(data)
	if account == "" {
		return errors.New("could not confirm account address. Check tempo wallet address --network mainnet")
	}
	fmt.Println("Tempo mainnet account", account)
	keys, err := run(false, "keys", "list", "--network", "mainnet", "--format", "json")
	trial, ok := readTrial(keys, time.Now())
	if err != nil || !ok {
		return errors.New("unable to confirm the one-day 0.01 OUSD trial key. Funding paused. Check tempo wallet keys list --network mainnet")
	}
	balance, err := run(false, "balance", "--network", "mainnet", "--token", tempoOUSD, "--format", "json")
	amount, available, ok := walletBalance(balance, account)
	if err != nil || !ok {
		return errors.New("cannot verify OUSD balance for this wallet. Funding paused")
	}
	fmt.Printf("Trial key · %s OUSD remaining until %s · registered on-chain %t\n", trial.Remaining, trial.ExpiresAt, trial.Published)
	if trial.Units < atoms {
		return errors.New("trial allowance below quote. Adding funds will not increase it. Review treasury rail tempo-setup --renew")
	}
	fmt.Println("Balance", amount, "OUSD on Tempo mainnet")
	if available >= atoms {
		if !trial.Published {
			fmt.Println("First-use sponsorship can fail before key registration. A self-transfer registers this key and costs a network fee. Estimates can be low. No payment made.")
			return nil
		}
		fmt.Println("Balance covers the quoted request. No deposit needed. No payment made.")
		return nil
	}
	fmt.Println("Verify account recovery and match this address in Tempo Wallet. Use only the official deposit page for OUSD. Skip if the network or token differs.")
	_, err = run(true, "fund", "--network", "mainnet", "--amount", "1")
	return err
}

var decimalOUSD = regexp.MustCompile(`^[0-9]+([.][0-9]{1,6})?$`)

func ousdUnits(amount string) (uint64, bool) {
	if !decimalOUSD.MatchString(amount) {
		return 0, false
	}
	whole, frac, _ := strings.Cut(amount, ".")
	n, err := strconv.ParseUint(whole+frac+strings.Repeat("0", 6-len(frac)), 10, 64)
	return n, err == nil
}

type trialState struct {
	Remaining, ExpiresAt string
	Units                uint64
	Published            bool
}

func readTrial(data []byte, now time.Time) (trialState, bool) { return parseTrial(data, now, false) }
func parseTrial(data []byte, now time.Time, allowExpired bool) (trialState, bool) {
	var list struct {
		Network string
		Keys    []struct {
			Name, Kind, ExpiresAt string
			Expired               bool
			Published, Revoked    *bool
			Limits                []struct{ Token, Limit, Period, Remaining string }
		}
	}
	if json.Unmarshal(data, &list) != nil || list.Network != "mainnet" {
		return trialState{}, false
	}
	var selected trialState
	for _, k := range list.Keys {
		if k.Kind != "login" {
			continue
		}
		end, err := time.Parse(time.RFC3339, k.ExpiresAt)
		if err != nil || (!allowExpired && (!end.After(now) || k.Expired)) || end.After(now.Add(24*time.Hour)) || k.Revoked == nil || *k.Revoked || k.Published == nil || k.Name != "vrooli-api-trial" || len(k.Limits) != 1 {
			return trialState{}, false
		}
		l := k.Limits[0]
		cap, valid := ousdUnits(l.Limit)
		left, known := ousdUnits(l.Remaining)
		if !strings.EqualFold(l.Token, tempoOUSD) || !valid || cap != 10000 || l.Period != "" || !known || left > cap {
			return trialState{}, false
		}
		if selected.ExpiresAt != "" {
			return trialState{}, false
		}
		selected = trialState{l.Remaining, k.ExpiresAt, left, *k.Published}
	}
	return selected, selected.ExpiresAt != ""
}

func walletAddress(data []byte) string {
	var result struct{ Address, Network string }
	if json.Unmarshal(data, &result) != nil || result.Network != "mainnet" || !regexpAddress.MatchString(result.Address) || strings.EqualFold(result.Address, "0x"+strings.Repeat("0", 40)) {
		return ""
	}
	return result.Address
}
func walletBalance(balance []byte, account string) (string, uint64, bool) {
	var b struct {
		Account, Network string
		Balances         []struct{ Amount, Token string }
	}
	if account == "" || json.Unmarshal(balance, &b) != nil || b.Network != "mainnet" || !strings.EqualFold(b.Account, account) || len(b.Balances) != 1 || !strings.EqualFold(b.Balances[0].Token, tempoOUSD) {
		return "", 0, false
	}
	amount := b.Balances[0].Amount
	available, ok := ousdUnits(amount)
	return amount, available, ok
}

// Renewal is a separate, explicit owner approval. Never fund a replacement account.
func renewTrial(atoms uint64, run func(bool, ...string) ([]byte, error)) error {
	address := func() string {
		data, err := run(false, "address", "--network", "mainnet", "--format", "json")
		if err != nil {
			return ""
		}
		return walletAddress(data)
	}
	before := address()
	if before == "" {
		return errors.New("cannot confirm existing wallet. Use treasury rail tempo-setup for a fresh login")
	}
	keys, err := run(false, "keys", "list", "--network", "mainnet", "--format", "json")
	now := time.Now()
	if err != nil {
		return errors.New("cannot verify current key")
	}
	trial, ok := parseTrial(keys, now, true)
	if !ok {
		return errors.New("cannot establish trial key identity. Inspect tempo wallet keys list --network mainnet before changing login")
	}
	end, _ := time.Parse(time.RFC3339, trial.ExpiresAt)
	if end.After(now) && trial.Units >= atoms {
		return errors.New("existing trial still covers this quote. No new authorization requested")
	}
	fmt.Println("Approve only for", before, "on Tempo ID. A new 0.01 OUSD one-day key can pay any recipient. Previous approvals may remain active.")
	_, err = run(true, "login", "--force", "--network", "mainnet", "--name", "vrooli-api-trial", "--limit", "0.01:OUSD", "--expiry", "1d")
	if err != nil {
		return errors.New("renewal incomplete. Check treasury rail tempo-status")
	}
	if !strings.EqualFold(before, address()) {
		return errors.New("wallet changed or unavailable. Check Tempo ID approvals before continuing")
	}
	keys, err = run(false, "keys", "list", "--network", "mainnet", "--format", "json")
	fresh, ok := readTrial(keys, time.Now())
	if err != nil || !ok || fresh.Units < atoms {
		return errors.New("replacement allowance unverified. Check treasury rail tempo-status")
	}
	fmt.Println("Trial confirmed until", fresh.ExpiresAt, "· check treasury rail tempo-status before use. No payment made.")
	return nil
}
