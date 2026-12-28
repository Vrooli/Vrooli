package profileshandler

import (
	"context"
	"errors"
	"strings"

	profilesdomain "deployment-manager/profiles"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	profilesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/profiles"
)

func (h *ConnectHandler) CreateProfile(ctx context.Context, req *connect.Request[profilesv1.CreateProfileRequest]) (*connect.Response[profilesv1.CreateProfileResponse], error) {
	if err := h.requireAuthorization(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	if strings.TrimSpace(req.Msg.GetName()) == "" || strings.TrimSpace(req.Msg.GetScenario()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name and scenario are required"))
	}
	if req.Msg.Preset != "" {
		return h.createFromPreset(ctx, req.Msg)
	}
	return h.createCustom(ctx, req.Msg)
}

func (h *ConnectHandler) createFromPreset(ctx context.Context, msg *profilesv1.CreateProfileRequest) (*connect.Response[profilesv1.CreateProfileResponse], error) {
	if msg.Swaps != nil || msg.Secrets != nil || len(msg.Tiers) > 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose a preset or custom profile settings"))
	}
	profile, err := profilesdomain.StartProfile(msg.Scenario, strings.TrimSpace(msg.Name), msg.Preset)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if msg.Settings != nil {
		if err := initialPlan(profile, msg); err != nil {
			return nil, err
		}
	}
	return h.openPreset(ctx, profile)
}

func initialPlan(profile *profilesdomain.Profile, msg *profilesv1.CreateProfileRequest) error {

	fields := msg.Settings.Fields
	if msg.Preset != "desktop" || len(fields) != 1 || fields["opening_shops"].GetListValue() == nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("only the initial desktop opening plan can accompany a preset"))
	}
	var ids []string
	for _, entry := range fields["opening_shops"].GetListValue().Values {
		ids = append(ids, entry.GetStringValue())
	}
	if err := validateOpeningShops(ids); err != nil {
		return err
	}
	profile.Settings = map[string]any{"delivery_target": "desktop", "opening_shops": ids}
	return nil
}

func (h *ConnectHandler) createCustom(ctx context.Context, msg *profilesv1.CreateProfileRequest) (*connect.Response[profilesv1.CreateProfileResponse], error) {
	profile := &profilesdomain.Profile{
		ID:       "profile-" + uuid.NewString(),
		Name:     strings.TrimSpace(msg.GetName()),
		Scenario: strings.TrimSpace(msg.GetScenario()),
		Tiers:    int32SliceToJSON(msg.GetTiers()),
		Swaps:    jsonObjectToValue(msg.GetSwaps()),
		Secrets:  jsonObjectToValue(msg.GetSecrets()),
		Settings: profilesdomain.PlainSettings(msg.GetSettings()),
	}
	profilesdomain.ApplyDefaults(profile)
	profile.Version = 1
	profileID, err := h.repo.Create(ctx, profile)
	if err != nil {
		return nil, internalError("create profile", err)
	}
	if strings.TrimSpace(profileID) != "" {
		profile.ID = profileID
	}
	created, err := h.repo.Get(ctx, profile.ID)
	if err != nil {
		return nil, internalError("read created profile", err)
	}
	if created == nil {
		created = profile
	}
	return connect.NewResponse(&profilesv1.CreateProfileResponse{Profile: profileToProto(*created)}), nil
}

// The unique primary key arbitrates simultaneous requests. Always re-read
// the winning row, including when an earlier response was lost.
func (h *ConnectHandler) openPreset(ctx context.Context, profile *profilesdomain.Profile) (*connect.Response[profilesv1.CreateProfileResponse], error) {
	saved, err := h.repo.Get(ctx, profile.ID)
	if err != nil {
		return nil, profileError("read profile", err)
	}
	if saved == nil || saved.ID != profile.ID {
		_, createErr := h.repo.Create(ctx, profile)
		saved, err = h.repo.Get(ctx, profile.ID)
		if err != nil {
			return nil, profileError("confirm profile", err)
		}
		if saved == nil || saved.ID != profile.ID {
			if createErr != nil {
				return nil, profileError("create profile", createErr)
			}
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("could not confirm setup. Reopen this destination to check it"))
		}
	}
	if saved.Scenario != profile.Scenario {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this destination already belongs to another app"))
	}
	return connect.NewResponse(&profilesv1.CreateProfileResponse{Profile: profileToProto(*saved)}), nil
}
