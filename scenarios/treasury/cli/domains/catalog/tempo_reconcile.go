package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	transferEvent = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
	feeManager    = "0xfeec000000000000000000000000000000000000"
)

type activityItem struct{ Type, Key, Direction, Token, Hash, Service, Amount, Counterparty string }
type tokenHistory struct {
	Network, Account string
	More             *bool
	Items            []activityItem
}
type tokenLog struct {
	Address, Data, LogIndex, TransactionHash string
	Topics                                   []string
	Removed                                  *bool
}
type tokenReceipt struct {
	TransactionHash, Status, FeePayer, FeeToken string
	Logs                                        []tokenLog
}
type statementLine struct {
	Hash     string `json:"hash"`
	Kind     string `json:"kind"`
	Provider string `json:"provider,omitempty"`
	Units    uint64 `json:"transfer_micro_ousd"`
	Fee      uint64 `json:"wallet_fee_micro_ousd"`
}
type tokenStatement struct {
	Account  string          `json:"account"`
	Incoming uint64          `json:"incoming_micro_ousd"`
	Outgoing uint64          `json:"outgoing_micro_ousd"`
	Fees     uint64          `json:"wallet_fees_micro_ousd"`
	Balance  uint64          `json:"balance_micro_ousd"`
	Lines    []statementLine `json:"transactions"`
}

var errReceipt = errors.New("OUSD receipt does not match wallet activity")

func paddedTopic(address string) string {
	return "0x" + strings.Repeat("0", 24) + strings.ToLower(address[2:])
}

// This adapter accepts one principal movement plus a separate fee. Ignore
// TransferWithMemo, which duplicates the standard Transfer for MPP payments.
func receiptLine(account string, item activityItem, tx tokenReceipt) (statementLine, error) {
	var line statementLine
	units, ok := ousdUnits(item.Amount)
	if !ok || units == 0 || !regexpAddress.MatchString(account) || !regexpAddress.MatchString(item.Counterparty) || !txPattern.MatchString(item.Hash) || !strings.EqualFold(tx.TransactionHash, item.Hash) || tx.Status != "0x1" || !regexpAddress.MatchString(tx.FeePayer) || !strings.EqualFold(tx.FeeToken, tempoOUSD) || item.Type != "transfer" || !strings.EqualFold(item.Token, tempoOUSD) {
		return line, errReceipt
	}
	wallet, peer := paddedTopic(account), paddedTopic(item.Counterparty)
	from, to := wallet, peer
	switch item.Direction {
	case "out":
		line.Kind = "outgoing"
	case "in":
		line.Kind = "incoming"
		from, to = peer, wallet
	default:
		return line, errReceipt
	}
	if peer == wallet {
		line.Kind = "self"
	}
	if line.Kind == "outgoing" && item.Key == "vrooli-api-trial" {
		for _, offer := range trialOffers {
			if strings.EqualFold(item.Service, offer.Name) {
				line.Provider = offer.Name
			}
		}
	}
	line.Hash = strings.ToLower(item.Hash)
	var moved, feeSeen bool
	for _, event := range tx.Logs {
		if !strings.EqualFold(event.Address, tempoOUSD) || len(event.Topics) == 0 || !strings.EqualFold(event.Topics[0], transferEvent) {
			continue
		}
		if event.Removed == nil || *event.Removed || !strings.EqualFold(event.TransactionHash, line.Hash) || len(event.Topics) != 3 || !txPattern.MatchString(event.Data) {
			return line, errReceipt
		}
		value, err := strconv.ParseUint(event.Data[2:], 16, 64)
		if err != nil {
			return line, errReceipt
		}
		src, dst := strings.ToLower(event.Topics[1]), strings.ToLower(event.Topics[2])
		if dst == paddedTopic(feeManager) {
			if feeSeen || src != paddedTopic(tx.FeePayer) {
				return line, errReceipt
			}
			feeSeen = true
			if src == wallet {
				line.Fee = value
			}
			continue
		}
		if src != wallet && dst != wallet {
			continue
		}
		if moved || src != from || dst != to || value != units {
			return line, errReceipt
		}
		moved = true
		line.Units = value
	}
	if !moved || !feeSeen {
		return line, errReceipt
	}
	return line, nil
}

func checkedAdd(total *uint64, n uint64) bool {
	if ^uint64(0)-*total < n {
		return false
	}
	*total += n
	return true
}
func reconcileOUSD(account string, balance uint64, h tokenHistory, lookup func(string) (tokenReceipt, error)) (tokenStatement, error) {
	var empty tokenStatement
	if !regexpAddress.MatchString(account) || h.Network != "mainnet" || !strings.EqualFold(h.Account, account) || h.More == nil || *h.More || h.Items == nil || len(h.Items) > 100 {
		return empty, errors.New("need complete mainnet OUSD history for this account (up to 100 entries)")
	}
	s := tokenStatement{Account: account, Balance: balance, Lines: []statementLine{}}
	seen := map[string]bool{}
	for _, item := range h.Items {
		hash := strings.ToLower(item.Hash)
		if !txPattern.MatchString(hash) || seen[hash] {
			return empty, errReceipt
		}
		seen[hash] = true
		receipt, err := lookup(hash)
		if err != nil {
			return empty, err
		}
		line, err := receiptLine(account, item, receipt)
		if err != nil {
			return empty, err
		}
		if !checkedAdd(&s.Fees, line.Fee) || line.Kind == "incoming" && !checkedAdd(&s.Incoming, line.Units) || line.Kind == "outgoing" && !checkedAdd(&s.Outgoing, line.Units) {
			return empty, errors.New("OUSD statement overflow")
		}
		s.Lines = append(s.Lines, line)
	}
	if s.Incoming < s.Outgoing || s.Incoming-s.Outgoing < s.Fees || s.Incoming-s.Outgoing-s.Fees != balance {
		return empty, errors.New("receipt totals differ from the wallet balance. Check account activity before any further payment")
	}
	return s, nil
}

func readChain(ctx context.Context, method string, params []string, target any) error {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://rpc.tempo.xyz", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Tempo RPC unavailable")
	}
	defer res.Body.Close()
	var reply struct {
		JSONRPC       string
		ID            int
		Result, Error json.RawMessage
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil || res.StatusCode != 200 || json.Unmarshal(data, &reply) != nil || reply.ID != 1 || reply.JSONRPC != "2.0" || len(reply.Error) != 0 || string(reply.Result) == "null" || json.Unmarshal(reply.Result, target) != nil {
		return errors.New("unconfirmed Tempo RPC response")
	}
	return nil
}
func tempoReconcile(args []string) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "--json" {
		return errors.New("usage: treasury rail tempo-reconcile [--json]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	read := func(params ...string) []byte {
		data, err := tempoRead(ctx, append(append([]string{"wallet"}, params...), "--network", "mainnet", "--format", "json")...)
		if err != nil {
			return nil
		}
		return data
	}
	account := walletAddress(read("address"))
	_, balance, ok := walletBalance(read("balance", "--token", tempoOUSD), account)
	if !ok {
		return errors.New("cannot verify wallet balance")
	}
	var h tokenHistory
	if json.Unmarshal(read("activity", "--token", tempoOUSD, "--limit", "100"), &h) != nil {
		return errors.New("cannot verify wallet history")
	}
	var chain string
	if readChain(ctx, "eth_chainId", []string{}, &chain) != nil || chain != "0x1079" {
		return errors.New("cannot verify Tempo mainnet")
	}
	s, err := reconcileOUSD(account, balance, h, func(hash string) (tokenReceipt, error) {
		var receipt tokenReceipt
		err := readChain(ctx, "eth_getTransactionReceipt", []string{hash}, &receipt)
		return receipt, err
	})
	if err != nil {
		return err
	}
	if len(args) == 1 {
		return json.NewEncoder(os.Stdout).Encode(s)
	}
	fmt.Println("Tempo mainnet · reconciled OUSD · read only")
	format := func(n uint64) string { return fmt.Sprintf("%d.%06d", n/1000000, n%1000000) }
	for _, line := range s.Lines {
		fmt.Println(line.Kind, line.Provider, format(line.Units), "wallet fee", format(line.Fee), line.Hash)
	}
	fmt.Printf("Received %s · sent %s · wallet fees %s · balance %s OUSD\n", format(s.Incoming), format(s.Outgoing), format(s.Fees), format(s.Balance))
	return nil
}
