package profile

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrStaleRevision = errors.New("profile changed; reload it before saving")
var ErrInvalidTemporaryPriorities = errors.New("invalid temporary priorities")

type (
	Profile struct {
		WorkspaceID                                                         string
		Revision, PresetVersion                                             int64
		Preset                                                              string
		ActiveRules, ExcludedGroups, Allergies, Appliances, Cookware, Tools []string
		KitchenDevices                                                      []KitchenDevice
		CostWeight, EffortWeight, VarietyWeight                             float64
		TemporaryPriorities                                                 *TemporaryPriorities
		DraftJSON                                                           string
		HouseholdServings                                                   int32
	}
	Snapshot struct {
		Profile
		UpdatedAt time.Time
	}
	KitchenDevice struct {
		ID, Type, Capacity string
		Count              int32
		Capabilities       []string
	}
	ApplyInput struct {
		WorkspaceID, Preset                                    string
		ExpectedRevision                                       *int64
		HouseholdServings                                      *int32
		CompleteSetup                                          bool
		UseNeutralRanking                                      bool
		SetupDraftJSON                                         *string
		ExcludedGroups, Allergies, Appliances, Cookware, Tools []string
		KitchenDevices                                         []KitchenDevice
		CostWeight, EffortWeight, VarietyWeight                float64
	}
	Repository interface {
		Get(context.Context, string) (Profile, error)
		GetSnapshot(context.Context, string) (Snapshot, error)
		SaveDraft(context.Context, string, string, *int64) (Profile, error)
		Apply(context.Context, ApplyInput) (Profile, error)
		SetTemporaryPriorities(context.Context, string, int64, *TemporaryPriorities) (Profile, error)
	}
	ErrNotFound struct{ WorkspaceID string }
)

func (e ErrNotFound) Error() string {
	return fmt.Sprintf("profile for workspace %q not found", e.WorkspaceID)
}

func (d KitchenDevice) Validate() error {
	if d.ID == "" || d.Type == "" || d.Count < 1 || d.Capacity == "" {
		return errors.New("each kitchen device needs an identity, type, positive count, and capacity")
	}
	return nil
}
