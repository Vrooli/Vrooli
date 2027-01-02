package catalog

import (
	"fmt"
	"strings"
	"testing"
)

func trialActivity() (string, tokenHistory, map[string]tokenReceipt) {
	owner := "0x" + strings.Repeat("a", 40)
	peer := "0x" + strings.Repeat("b", 40)
	no := false
	history := tokenHistory{Network: "mainnet", Account: owner, More: &no}
	transactions := map[string]tokenReceipt{}
	add := func(direction, service, party, payer string, units, fee int) {
		hash := fmt.Sprintf("0x%064x", len(history.Items)+1)
		history.Items = append(history.Items, activityItem{Type: "transfer", Key: "vrooli-api-trial", Token: tempoOUSD, Hash: hash, Service: service, Amount: fmt.Sprintf("%d.%06d", units/1000000, units%1000000), Direction: direction, Counterparty: party})
		event := func(from, to string, amount int) tokenLog {
			return tokenLog{Address: tempoOUSD, TransactionHash: hash, Removed: &no, Data: fmt.Sprintf("0x%064x", amount), Topics: []string{transferEvent, paddedTopic(from), paddedTopic(to)}}
		}
		from, to := owner, party
		if direction == "in" {
			from, to = to, from
		}
		principal := event(from, to, units)
		memo := event(from, to, units)
		memo.Topics[0] = "memo"
		transactions[hash] = tokenReceipt{TransactionHash: hash, Status: "0x1", FeeToken: tempoOUSD, FeePayer: payer, Logs: []tokenLog{principal, memo, event(payer, feeManager, fee)}}
	}
	add("in", "", peer, peer, 1000000, 62)
	add("in", "", owner, owner, 1, 3821)
	add("out", "Firecrawl", peer, peer, 2000, 51)
	add("out", "OpenRouter", peer, peer, 750, 51)
	return owner, history, transactions
}

func TestReconcileTrial(t *testing.T) {
	owner, h, tx := trialActivity()
	s, err := reconcileOUSD(owner, 993429, h, func(hash string) (tokenReceipt, error) { return tx[hash], nil })
	if err != nil || s.Incoming != 1000000 || s.Outgoing != 2750 || s.Fees != 3821 || len(s.Lines) != 4 || s.Lines[1].Kind != "self" || s.Lines[2].Provider != "firecrawl" || s.Lines[3].Provider != "openrouter" || s.Lines[3].Fee != 0 {
		t.Fatal(s, err)
	}
}
func TestReconcileRefusals(t *testing.T) {
	for _, mode := range []string{"incomplete", "missing-more", "other-account", "wrong-chain", "balance", "duplicate", "amount", "bad-hash", "hash-mismatch", "reverted", "wrong-token", "removed", "wrong-recipient", "extra-movement", "no-fee", "wrong-fee-payer", "overflow", "rpc-failed", "missing-receipt"} {
		t.Run(mode, func(t *testing.T) {
			owner, h, tx := trialActivity()
			balance := uint64(993429)
			yes := true
			key := h.Items[2].Hash
			r := tx[key]
			switch mode {
			case "incomplete":
				h.More = &yes
			case "missing-more":
				h.More = nil
			case "other-account":
				h.Account = h.Items[0].Counterparty
			case "wrong-chain":
				h.Network = "testnet"
			case "balance":
				balance++
			case "duplicate":
				h.Items = append(h.Items, h.Items[1])
			case "amount":
				h.Items[2].Amount = "0.002001"
			case "bad-hash":
				h.Items[2].Hash = "wrong"
			case "hash-mismatch":
				r.TransactionHash = h.Items[0].Hash
			case "reverted":
				r.Status = "0x0"
			case "wrong-token":
				r.Logs[0].Address = owner
			case "removed":
				r.Logs[0].Removed = &yes
			case "wrong-recipient":
				r.Logs[0].Topics[2] = paddedTopic(owner)
			case "extra-movement":
				r.Logs = append(r.Logs, r.Logs[0])
			case "no-fee":
				r.Logs = r.Logs[:2]
			case "wrong-fee-payer":
				r.FeePayer = owner
			case "overflow":
				r.Logs[0].Data = "0x" + strings.Repeat("f", 64)
			case "missing-receipt":
				r = tokenReceipt{}
			}
			tx[key] = r
			s, err := reconcileOUSD(owner, balance, h, func(hash string) (tokenReceipt, error) {
				if mode == "rpc-failed" {
					return tokenReceipt{}, errReceipt
				}
				return tx[hash], nil
			})
			if err == nil || s.Account != "" || len(s.Lines) != 0 {
				t.Fatal(s, err)
			}
		})
	}
}
