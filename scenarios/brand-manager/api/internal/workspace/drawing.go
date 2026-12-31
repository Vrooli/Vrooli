package workspace

import (
	"brand-manager/internal/generation"

	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Hold the whole per-image ceiling before submitting a metered job. Only
// Image Tools' recorded charge can release it, including a confirmed zero.
const DrawingCents = 25

type DrawingBudget struct {
	Month          string `json:"month"`
	LimitCents     int    `json:"limitCents"`
	PerImageCents  int    `json:"perImageCents"`
	CommittedCents int    `json:"committedCents"`
	SpentMicros    int64  `json:"spentMicros"`
}
type charge struct {
	Operation string `json:"operation"`
	Job       string `json:"job,omitempty"`
	Micros    *int64 `json:"micros,omitempty"`
}
type DrawingHold struct {
	path    string
	receipt charge
}

func (s *store) drawing(w http.ResponseWriter, r *http.Request) error {
	summary, _, err := drawingSummary(s.root, time.Now())
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(summary)
}

func drawingSummary(root string, now time.Time) (DrawingBudget, int, error) {
	summary := DrawingBudget{Month: now.UTC().Format("2006-01"), PerImageCents: DrawingCents, LimitCents: 1000}
	if err := summary.configure(root); err != nil {
		return summary, 0, err
	}
	dir := filepath.Join(root, "drawing", summary.Month)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return summary, 0, err
	}
	number := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		slot, err := summary.addReceipt(dir, entry.Name())
		if err != nil {
			return summary, 0, err
		}
		number = max(number, slot)
	}
	return summary, number, nil
}

func HoldDrawing(operation string) (*DrawingHold, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	return holdDrawing(root, operation, time.Now())
}

func holdDrawing(root, operation string, now time.Time) (*DrawingHold, error) {
	// A concurrent process can only append. Competing requests race for the
	// same next slot and the loser must re-read all commitments.
	for {
		b, n, err := drawingSummary(root, now)
		if err != nil {
			return nil, err
		}
		if int64(b.CommittedCents+DrawingCents)*10000+b.SpentMicros > int64(b.LimitCents)*10000 {
			return nil, generation.ErrDrawingBudget
		}
		hold := &DrawingHold{path: filepath.Join(root, "drawing", b.Month, fmt.Sprintf("%08d.json", n+1)), receipt: charge{Operation: operation}}
		err = save(hold.path, hold.receipt, true)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return hold, err
	}
}

func (h *DrawingHold) Record(jobID, cost string) error {
	if h == nil {
		return nil
	}
	h.receipt.Job = jobID
	if cost != "" {
		n, err := strconv.ParseFloat(cost, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1000 {
			return errors.New("invalid Image Tools billing receipt")
		}
		micros := int64(math.Round(n * 1e6))
		h.receipt.Micros = &micros
	}
	return save(h.path, h.receipt, false)
}

func (summary *DrawingBudget) configure(root string) error {
	settings, err := read(filepath.Join(root, "settings.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return summary.applySettings(settings)
}

func (summary *DrawingBudget) applySettings(settings doc) error {
	if value, ok := settings["limit"]; ok {
		n, err := strconv.Atoi(fmt.Sprint(value))
		if err != nil || n < 0 || n > 50 {
			return errors.New("invalid monthly drawing limit")
		}
		summary.LimitCents = n * 100
	}
	if settings["maker"] == "only" {
		summary.LimitCents = 0
	}
	return nil
}

func (summary *DrawingBudget) addReceipt(dir, name string) (int, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return 0, err
	}
	var receipt charge
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return 0, err
	}
	if receipt.Micros == nil {
		summary.CommittedCents += DrawingCents
	} else {
		if *receipt.Micros < 0 || *receipt.Micros > 1_000_000_000 {
			return 0, errors.New("invalid recorded drawing cost")
		}
		summary.SpentMicros += *receipt.Micros
	}
	slot, err := strconv.Atoi(strings.TrimSuffix(name, ".json"))
	if err != nil || slot < 1 || slot > 99999999 {
		return 0, errors.New("invalid drawing receipt number")
	}
	return slot, nil
}
