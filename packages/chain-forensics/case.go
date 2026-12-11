// Package chainforensics contains transport-independent evidence contracts and
// deterministic validation for cross-chain case work. It intentionally does
// not perform identity resolution or network access.
package chainforensics

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
)

//go:embed examples/cases/us-v-1hq3/**
var exampleFS embed.FS

// ExampleCase returns the curated public-case fixture used by offline
// acceptance and demonstrations. It does not make a network request.
func ExampleCase() (Case, error) {
	b, err := exampleFS.ReadFile("examples/cases/us-v-1hq3/case.json")
	if err != nil {
		return Case{}, err
	}
	return DecodeCase(bytes.NewReader(b))
}

// DecodeCase decodes a single typed case document and rejects trailing JSON.
func DecodeCase(r io.Reader) (Case, error) {
	var c Case
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return Case{}, fmt.Errorf("decode case: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return Case{}, errors.New("decode case: expected exactly one JSON document")
	}
	if err := Validate(c); err != nil {
		return Case{}, err
	}
	return c, nil
}

// PrivatePacket is the reusable package representation of a case export.
// The owner may persist Bytes as an immutable packet receipt. It must not
// transmit the bytes implicitly.
type PrivatePacket struct {
	SchemaVersion string `json:"schema_version"`
	Case          Case   `json:"case"`
	SHA256        string `json:"sha256"`
	Bytes         []byte `json:"-"`
}

// BuildPrivatePacket returns a versioned JSON packet only for cases marked
// private. The owning application decides whether to retain or explicitly
// export the bytes.
func BuildPrivatePacket(c Case) (PrivatePacket, error) {
	if !c.Private {
		return PrivatePacket{}, errors.New("refusing packet export for a case not marked private")
	}
	if err := Validate(c); err != nil {
		return PrivatePacket{}, fmt.Errorf("refusing packet export: %w", err)
	}
	const version = "chain-forensics.packet/v1"
	b, err := json.MarshalIndent(struct {
		SchemaVersion string `json:"schema_version"`
		Case          Case   `json:"case"`
	}{SchemaVersion: version, Case: c}, "", "  ")
	if err != nil {
		return PrivatePacket{}, err
	}
	digest := sha256.Sum256(b)
	return PrivatePacket{SchemaVersion: version, Case: c, SHA256: hex.EncodeToString(digest[:]), Bytes: b}, nil
}

// MarshalPrivatePacket preserves the byte-oriented API for existing callers.
func MarshalPrivatePacket(c Case) ([]byte, error) {
	packet, err := BuildPrivatePacket(c)
	if err != nil {
		return nil, err
	}
	return packet.Bytes, nil
}

type Chain string

const (
	ChainBitcoin  Chain = "bitcoin"
	ChainEthereum Chain = "ethereum"
	ChainBase     Chain = "base"
	ChainArbitrum Chain = "arbitrum"
	ChainSolana   Chain = "solana"
	ChainTron     Chain = "tron"
)

type EvidenceKind string

const (
	EvidenceObservation EvidenceKind = "observation"
	EvidenceLegalClaim  EvidenceKind = "legal_claim"
	EvidenceLabel       EvidenceKind = "public_label"
	EvidenceDerivation  EvidenceKind = "derivation"
)

// Grade describes support for an edge, not the likelihood that a person
// controls an address.
type Grade string

const (
	GradeObserved           Grade = "observed"
	GradeProtocolCorrelated Grade = "protocol_correlated"
	GradeSourceCorroborated Grade = "source_corroborated"
	GradeHypothesis         Grade = "hypothesis"
	GradeUnresolved         Grade = "unresolved"
)

type Source struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Retrieved   string `json:"retrieved_at"`
	SHA256      string `json:"sha256"`
	Citation    string `json:"citation,omitempty"`
	Limitations string `json:"limitations,omitempty"`
	ResultBody  []byte `json:"result_body,omitempty"`
	// RawResponseBody preserves the exact successful HTTP response envelope.
	// ResultBody remains the provider's JSON-RPC result object, which keeps
	// existing normalization and content identity stable.
	RawResponseBody    []byte `json:"raw_response_body,omitempty"`
	RawResponseSHA256  string `json:"raw_response_sha256,omitempty"`
	SelectedBySourceID string `json:"selected_by_source_id,omitempty"`
}

type Occurrence struct {
	ID            string `json:"id"`
	Chain         Chain  `json:"chain"`
	Transaction   string `json:"transaction_id"`
	Block         uint64 `json:"block_height"`
	Timestamp     string `json:"timestamp"`
	EventIndex    uint32 `json:"event_index"`
	Direction     string `json:"direction,omitempty"`
	PreviousTx    string `json:"previous_transaction_id,omitempty"`
	PreviousIndex uint32 `json:"previous_output_index"`
	From          string `json:"from,omitempty"`
	To            string `json:"to,omitempty"`
	Asset         string `json:"asset"`
	Atomic        string `json:"atomic_quantity"`
	Scale         uint32 `json:"scale"`
	// Measurement distinguishes exact transfer observations from net account
	// balance deltas, which can combine fees, rent, and program effects.
	Measurement string       `json:"measurement,omitempty"`
	Account     string       `json:"account,omitempty"`
	Kind        EvidenceKind `json:"kind"`
	SourceID    string       `json:"source_id"`
}

const MeasurementNetBalanceDelta = "net_account_balance_delta"

type Edge struct {
	ID          string   `json:"id"`
	From        string   `json:"from_occurrence"`
	To          string   `json:"to_occurrence"`
	Grade       Grade    `json:"grade"`
	Rule        string   `json:"rule"`
	EvidenceIDs []string `json:"evidence_ids"`
	Caveats     []string `json:"caveats,omitempty"`
}

// Claim stores an external source's statement independently from chain
// observations. The caller supplies a concise excerpt or paraphrase and a
// page/paragraph locator; it is never upgraded into an observed occurrence.
type Claim struct {
	ID       string       `json:"id"`
	Text     string       `json:"text"`
	SourceID string       `json:"source_id"`
	Kind     EvidenceKind `json:"kind"`
}

// SolanaTokenAccountSnapshot is one finalized, owner-filtered inventory for
// one SPL token program at the RPC context slot. Token account addresses are
// distinct from their owner addresses; this record keeps both explicit.
type SolanaTokenAccountSnapshot struct {
	ID          string               `json:"id"`
	Owner       string               `json:"owner"`
	ProgramID   string               `json:"program_id"`
	ContextSlot uint64               `json:"context_slot"`
	SourceID    string               `json:"source_id"`
	Accounts    []SolanaTokenAccount `json:"accounts"`
}

type SolanaTokenAccount struct {
	Address        string `json:"address"`
	Mint           string `json:"mint"`
	Owner          string `json:"owner"`
	ProgramID      string `json:"program_id"`
	AtomicQuantity string `json:"atomic_quantity"`
	Scale          uint32 `json:"scale"`
	ScaleKnown     bool   `json:"scale_known"`
}

type Case struct {
	ID                          string                       `json:"id"`
	Title                       string                       `json:"title"`
	Summary                     string                       `json:"summary"`
	Private                     bool                         `json:"private"`
	Sources                     []Source                     `json:"sources"`
	Claims                      []Claim                      `json:"claims,omitempty"`
	Occurrences                 []Occurrence                 `json:"occurrences"`
	Edges                       []Edge                       `json:"edges"`
	Gaps                        []string                     `json:"gaps"`
	Counterexamples             []string                     `json:"counterexamples,omitempty"`
	Disagreements               []string                     `json:"source_disagreements,omitempty"`
	WalletSnapshots             []EVMWalletSnapshot          `json:"wallet_snapshots,omitempty"`
	SolanaTokenAccountSnapshots []SolanaTokenAccountSnapshot `json:"solana_token_account_snapshots,omitempty"`
	PumpInstructions            []PumpInstruction            `json:"pump_instructions,omitempty"`
	UnresolvedPumpInstructions  []UnresolvedPumpInstruction  `json:"unresolved_pump_instructions,omitempty"`
}

// CaptureAdditions groups optional, independently typed records emitted by a
// source reader so repositories can merge them atomically with source bytes.
type CaptureAdditions struct {
	WalletSnapshots             []EVMWalletSnapshot
	SolanaTokenAccountSnapshots []SolanaTokenAccountSnapshot
	PumpInstructions            []PumpInstruction
	UnresolvedPumpInstructions  []UnresolvedPumpInstruction
}

var (
	sha256Pattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
)

// Validate rejects incomplete provenance, ambiguous occurrence identities,
// and edges that refer to missing evidence. Amounts remain decimal strings so
// EVM uint256 values cannot overflow machine integers or lose precision.
func Validate(c Case) error {
	if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Title) == "" {
		return errors.New("case id and title are required")
	}
	sourceIDs := make(map[string]struct{}, len(c.Sources))
	for _, s := range c.Sources {
		if s.ID == "" || s.Name == "" || s.Retrieved == "" || !sha256Pattern.MatchString(s.SHA256) {
			return fmt.Errorf("source %q has incomplete identity or capture provenance", s.ID)
		}
		u, err := url.ParseRequestURI(s.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("source %q has invalid URL", s.ID)
		}
		if _, exists := sourceIDs[s.ID]; exists {
			return fmt.Errorf("duplicate source id %q", s.ID)
		}
		if len(s.ResultBody) > 4<<20 {
			return fmt.Errorf("source %q retained result body exceeds 4 MiB", s.ID)
		}
		if len(s.RawResponseBody) > 4<<20 {
			return fmt.Errorf("source %q retained raw HTTP response exceeds 4 MiB", s.ID)
		}
		if len(s.ResultBody) > 0 {
			h := sha256.Sum256(s.ResultBody)
			if hex.EncodeToString(h[:]) != s.SHA256 {
				return fmt.Errorf("source %q retained result body does not match its SHA-256", s.ID)
			}
		}
		if len(s.RawResponseBody) > 0 {
			h := sha256.Sum256(s.RawResponseBody)
			if hex.EncodeToString(h[:]) != s.RawResponseSHA256 {
				return fmt.Errorf("source %q retained raw HTTP response does not match its SHA-256", s.ID)
			}
		} else if s.RawResponseSHA256 != "" {
			return fmt.Errorf("source %q has a raw-response digest without retained bytes", s.ID)
		}
		sourceIDs[s.ID] = struct{}{}
	}
	occurrences := make(map[string]Occurrence, len(c.Occurrences))
	claimIDs := make(map[string]struct{}, len(c.Claims))
	for _, claim := range c.Claims {
		if claim.ID == "" || claim.Text == "" || claim.Kind != EvidenceLegalClaim {
			return fmt.Errorf("claim %q must contain text and use legal_claim kind", claim.ID)
		}
		if _, ok := sourceIDs[claim.SourceID]; !ok {
			return fmt.Errorf("claim %q references unknown source %q", claim.ID, claim.SourceID)
		}
		if _, exists := claimIDs[claim.ID]; exists {
			return fmt.Errorf("duplicate claim id %q", claim.ID)
		}
		claimIDs[claim.ID] = struct{}{}
	}
	snapshotIDs := make(map[string]struct{}, len(c.WalletSnapshots))
	for _, snapshot := range c.WalletSnapshots {
		if _, err := time.Parse(time.RFC3339, snapshot.Timestamp); snapshot.ID == "" || (snapshot.Chain != ChainEthereum && snapshot.Chain != ChainBase) || !evmAddressPattern.MatchString(snapshot.Address) || snapshot.Block == 0 || !evmHashPattern.MatchString(snapshot.BlockHash) || err != nil || snapshot.NativeAsset != "ETH" || snapshot.NativeScale != 18 || !decimalPattern.MatchString(snapshot.NativeAtomic) {
			return fmt.Errorf("wallet snapshot %q has incomplete identity or invalid native balance", snapshot.ID)
		}
		if _, exists := snapshotIDs[snapshot.ID]; exists {
			return fmt.Errorf("duplicate wallet snapshot id %q", snapshot.ID)
		}
		snapshotIDs[snapshot.ID] = struct{}{}
		if len(snapshot.SourceIDs) < 2 {
			return fmt.Errorf("wallet snapshot %q must reference its block and native-balance sources", snapshot.ID)
		}
		for _, sourceID := range snapshot.SourceIDs {
			if _, ok := sourceIDs[sourceID]; !ok {
				return fmt.Errorf("wallet snapshot %q references unknown source %q", snapshot.ID, sourceID)
			}
		}
		contracts := make(map[string]struct{}, len(snapshot.Tokens))
		for _, token := range snapshot.Tokens {
			if !evmAddressPattern.MatchString(token.Contract) || !decimalPattern.MatchString(token.Atomic) || (token.ScaleKnown && token.Scale > 255) || (!token.ScaleKnown && token.Scale != 0) {
				return fmt.Errorf("wallet snapshot %q has invalid token balance for %q", snapshot.ID, token.Contract)
			}
			contract := strings.ToLower(token.Contract)
			if _, exists := contracts[contract]; exists {
				return fmt.Errorf("wallet snapshot %q has duplicate token contract %q", snapshot.ID, token.Contract)
			}
			contracts[contract] = struct{}{}
		}
	}
	solanaSnapshotIDs := make(map[string]struct{}, len(c.SolanaTokenAccountSnapshots))
	for _, snapshot := range c.SolanaTokenAccountSnapshots {
		if snapshot.ID == "" || !validSolanaPubkey(snapshot.Owner) || !knownSolanaTokenProgram(snapshot.ProgramID) || snapshot.ContextSlot == 0 || snapshot.SourceID == "" {
			return fmt.Errorf("Solana token account snapshot %q has incomplete owner, program, slot, or source identity", snapshot.ID)
		}
		if _, exists := solanaSnapshotIDs[snapshot.ID]; exists {
			return fmt.Errorf("duplicate Solana token account snapshot id %q", snapshot.ID)
		}
		solanaSnapshotIDs[snapshot.ID] = struct{}{}
		if _, ok := sourceIDs[snapshot.SourceID]; !ok {
			return fmt.Errorf("Solana token account snapshot %q references unknown source %q", snapshot.ID, snapshot.SourceID)
		}
		accountIDs := make(map[string]struct{}, len(snapshot.Accounts))
		for _, account := range snapshot.Accounts {
			if !validSolanaPubkey(account.Address) || !validSolanaPubkey(account.Mint) || account.Owner != snapshot.Owner || account.ProgramID != snapshot.ProgramID || !decimalPattern.MatchString(account.AtomicQuantity) || (account.ScaleKnown && account.Scale > 255) || (!account.ScaleKnown && account.Scale != 0) {
				return fmt.Errorf("Solana token account snapshot %q has invalid token account %q", snapshot.ID, account.Address)
			}
			if _, exists := accountIDs[account.Address]; exists {
				return fmt.Errorf("Solana token account snapshot %q repeats token account %q", snapshot.ID, account.Address)
			}
			accountIDs[account.Address] = struct{}{}
		}
	}
	pumpIDs := make(map[string]struct{}, len(c.PumpInstructions)+len(c.UnresolvedPumpInstructions))
	for _, instruction := range c.PumpInstructions {
		if instruction.ID == "" || instruction.Transaction == "" || instruction.Slot == 0 || instruction.ProgramID != pumpProgramID || instruction.SourceID == "" || instruction.Kind != "create_v2" || instruction.DecoderVersion != pumpCreateV2DecoderVersion || !validSolanaPubkey(instruction.Mint) || !validSolanaPubkey(instruction.User) || !validSolanaPubkey(instruction.Creator) {
			return fmt.Errorf("Pump instruction %q has incomplete identity, source, or unsupported decoder", instruction.ID)
		}
		if _, ok := sourceIDs[instruction.SourceID]; !ok {
			return fmt.Errorf("Pump instruction %q references unknown source %q", instruction.ID, instruction.SourceID)
		}
		if _, exists := pumpIDs[instruction.ID]; exists {
			return fmt.Errorf("duplicate Pump instruction id %q", instruction.ID)
		}
		pumpIDs[instruction.ID] = struct{}{}
	}
	for _, instruction := range c.UnresolvedPumpInstructions {
		if instruction.ID == "" || instruction.Transaction == "" || instruction.Slot == 0 || instruction.ProgramID != pumpProgramID || instruction.SourceID == "" || strings.TrimSpace(instruction.Reason) == "" {
			return fmt.Errorf("unresolved Pump instruction %q has incomplete identity, source, or reason", instruction.ID)
		}
		if _, ok := sourceIDs[instruction.SourceID]; !ok {
			return fmt.Errorf("unresolved Pump instruction %q references unknown source %q", instruction.ID, instruction.SourceID)
		}
		if instruction.CandidateKind != "" {
			if instruction.CandidateKind != "buy_exact_quote_in_v2" || instruction.DecoderVersion != pumpBuyExactQuoteInV2DecoderVersion || instruction.ExpectedDataLength != 25 || instruction.ObservedDataLength == 0 || instruction.ObservedDataLength == instruction.ExpectedDataLength {
				return fmt.Errorf("unresolved Pump instruction %q has unsupported or inconsistent IDL candidate metadata", instruction.ID)
			}
		}
		if _, exists := pumpIDs[instruction.ID]; exists {
			return fmt.Errorf("duplicate Pump instruction id %q", instruction.ID)
		}
		pumpIDs[instruction.ID] = struct{}{}
	}
	for _, note := range append(append([]string{}, c.Counterexamples...), c.Disagreements...) {
		if strings.TrimSpace(note) == "" {
			return errors.New("counterexamples and source disagreements must not be blank")
		}
	}
	for _, o := range c.Occurrences {
		if o.ID == "" || o.Transaction == "" || o.Asset == "" || !decimalPattern.MatchString(o.Atomic) {
			return fmt.Errorf("occurrence %q has incomplete identity or invalid atomic quantity", o.ID)
		}
		if o.Chain != ChainBitcoin && o.Chain != ChainEthereum && o.Chain != ChainBase && o.Chain != ChainArbitrum && o.Chain != ChainSolana && o.Chain != ChainTron {
			return fmt.Errorf("occurrence %q has unsupported chain %q", o.ID, o.Chain)
		}
		if o.Kind != EvidenceObservation && o.Kind != EvidenceLegalClaim && o.Kind != EvidenceLabel && o.Kind != EvidenceDerivation {
			return fmt.Errorf("occurrence %q has unknown evidence kind %q", o.ID, o.Kind)
		}
		if o.Measurement != "" && o.Measurement != MeasurementNetBalanceDelta && o.Measurement != MeasurementInstructionTransfer {
			return fmt.Errorf("occurrence %q has unknown measurement %q", o.ID, o.Measurement)
		}
		if o.Measurement == MeasurementNetBalanceDelta && (o.Chain != ChainSolana || !validSolanaPubkey(o.Account)) {
			return fmt.Errorf("occurrence %q net balance delta must identify a Solana account", o.ID)
		}
		if o.Measurement == MeasurementInstructionTransfer {
			validAsset := o.Asset == "SOL" && o.Scale == 9
			if strings.HasPrefix(o.Asset, "SPL:") {
				validAsset = validSolanaPubkey(strings.TrimPrefix(o.Asset, "SPL:")) && o.Scale <= 255
			}
			if o.Chain != ChainSolana || o.Direction != "transfer" || !validSolanaPubkey(o.From) || !validSolanaPubkey(o.To) || o.Account != o.From || o.Atomic == "0" || !validAsset {
				return fmt.Errorf("occurrence %q instruction transfer must identify a Solana source, destination, asset, positive amount, and scale", o.ID)
			}
		}
		if _, ok := sourceIDs[o.SourceID]; !ok {
			return fmt.Errorf("occurrence %q references unknown source %q", o.ID, o.SourceID)
		}
		if _, exists := occurrences[o.ID]; exists {
			return fmt.Errorf("duplicate occurrence id %q", o.ID)
		}
		if o.Chain == ChainBitcoin && o.Direction != "input" && o.Direction != "output" {
			return fmt.Errorf("bitcoin occurrence %q must declare input or output direction", o.ID)
		}
		if o.Chain == ChainBitcoin && o.Direction == "input" && o.PreviousTx == "" {
			return fmt.Errorf("bitcoin input occurrence %q must identify its previous outpoint", o.ID)
		}
		occurrences[o.ID] = o
	}
	for _, e := range c.Edges {
		if e.ID == "" || e.Rule == "" || len(e.EvidenceIDs) == 0 {
			return fmt.Errorf("edge %q must name a rule and evidence", e.ID)
		}
		if _, ok := occurrences[e.From]; !ok {
			return fmt.Errorf("edge %q references unknown source occurrence %q", e.ID, e.From)
		}
		if _, ok := occurrences[e.To]; !ok {
			return fmt.Errorf("edge %q references unknown destination occurrence %q", e.ID, e.To)
		}
		switch e.Grade {
		case GradeObserved, GradeProtocolCorrelated, GradeSourceCorroborated, GradeHypothesis, GradeUnresolved:
		default:
			return fmt.Errorf("edge %q has unknown grade %q", e.ID, e.Grade)
		}
		chains := make(map[Chain]struct{})
		for _, id := range e.EvidenceIDs {
			if _, ok := occurrences[id]; !ok {
				if _, claimOK := claimIDs[id]; claimOK {
					if e.Grade == GradeObserved || e.Grade == GradeProtocolCorrelated {
						return fmt.Errorf("edge %q cannot use a legal claim as %s evidence", e.ID, e.Grade)
					}
					continue
				}
				return fmt.Errorf("edge %q references unknown evidence %q", e.ID, id)
			}
			chains[occurrences[id].Chain] = struct{}{}
		}
		if e.Grade == GradeProtocolCorrelated && len(chains) < 2 {
			return fmt.Errorf("edge %q is protocol_correlated but has no evidence on two distinct chains", e.ID)
		}
	}
	return nil
}
