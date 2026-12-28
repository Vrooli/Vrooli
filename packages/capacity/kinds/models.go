package kinds

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	capacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
)

// Choice is one value of a choice input.
type Choice struct {
	ID   string
	Name string
	// Value fills the command: a model's own file, a job's id.
	Value string
	Need  capacity.Demand
}

// Models lists the choices this computer has.
type Models interface {
	List(from string) ([]Choice, error)
	Find(from, id string) (Choice, error)
}

// ModelForge reads Model Forge's records on this computer: the catalogue of
// promoted models and the ledger of prepared jobs. It only reads.
type ModelForge struct {
	// Root is Model Forge's data folder. Empty is where Model Forge keeps it.
	Root string
}

func (m ModelForge) root() (string, error) {
	if m.Root != "" {
		return m.Root, nil
	}
	if root := strings.TrimSpace(os.Getenv("MODEL_FORGE_DATA_DIR")); root != "" {
		return root, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "vrooli", "resources", "model-forge"), nil
}

// List returns the choices of one source, by name. A computer without Model
// Forge has none.
func (m ModelForge) List(from string) ([]Choice, error) {
	root, err := m.root()
	if err != nil {
		return nil, err
	}
	var out []Choice
	switch from {
	case FromModels:
		out, err = servableModels(root)
	case FromJobs:
		out, err = preparedJobs(root)
	default:
		return nil, fmt.Errorf("unknown choices %q", from)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	slices.SortFunc(out, func(a, b Choice) int { return cmp.Compare(a.Name, b.Name) })
	return out, err
}

// Find returns one choice by id.
func (m ModelForge) Find(from, id string) (Choice, error) {
	choices, err := m.List(from)
	if err != nil {
		return Choice{}, err
	}
	for _, choice := range choices {
		if choice.ID == id {
			return choice, nil
		}
	}
	return Choice{}, fmt.Errorf("%w: Model Forge on this computer has no %q", ErrInput, id)
}

// servableModels are the promoted models in the one-file format the chat
// server loads.
func servableModels(root string) ([]Choice, error) {
	store, err := variantcatalog.NewStore(filepath.Join(root, "catalog", "variants.json"))
	if err != nil {
		return nil, err
	}
	variants, err := store.List()
	if err != nil {
		return nil, err
	}
	var out []Choice
	for _, variant := range variants {
		for _, file := range variant.Artifact.Files {
			if !strings.EqualFold(filepath.Ext(file.Path), ".gguf") || file.Bytes <= 0 {
				continue
			}
			out = append(out, Choice{ID: variant.ID, Name: variant.ID, Value: file.Path, Need: NeedForModel(file.Bytes)})
			break
		}
	}
	return out, nil
}

// preparedJobs are the Model Forge jobs that can still run, with the room
// their own plans declare.
func preparedJobs(root string) ([]Choice, error) {
	store, err := modelvariant.NewFileStore(filepath.Join(root, "ledger"))
	if err != nil {
		return nil, err
	}
	records, _, err := store.ListForInspection(context.Background())
	if err != nil {
		return nil, err
	}
	var out []Choice
	for _, record := range records {
		switch record.State {
		case modelvariant.StatePlanned, modelvariant.StateAdmitted, modelvariant.StateInterrupted:
		default:
			continue
		}
		need := record.Plan.Capacity
		out = append(out, Choice{ID: record.JobID, Name: record.JobID, Value: record.JobID,
			Need: capacity.Demand{RAMBytes: need.RAMPeakBytes, VRAMBytes: need.VRAMPeakBytes, CPUMilli: need.CPUMilli}})
	}
	return out, nil
}

// NeedForModel is the room a chat model needs, from its file's size: its
// weights, a tenth more for the work around them, and a conversation's memory.
// The weights go to the graphics card; the computer's own memory holds what
// the server itself needs.
func NeedForModel(bytes int64) capacity.Demand {
	const conversation = 1 << 30
	return capacity.Demand{VRAMBytes: bytes + bytes/10 + conversation, RAMBytes: 2 << 30, CPUMilli: 2000}
}
