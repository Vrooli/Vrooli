package browsertargets

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

type createRequest struct {
	Name             string `json:"name"`
	SessionProfileID string `json:"session_profile_id"`
}

type sessionProfileSummary struct {
	ID   profiles.ProfileID `json:"id"`
	Name string             `json:"name"`
}

func (s *Service) listSessionProfiles(owner string) ([]sessionProfileSummary, error) {
	saved, err := s.repository(owner).List()
	if err != nil {
		return nil, fmt.Errorf("list browser target profiles: %w", err)
	}
	result := make([]sessionProfileSummary, 0, len(saved))
	for _, profile := range saved {
		result = append(result, sessionProfileSummary{ID: profile.ID, Name: profile.Name})
	}
	return result, nil
}

func (s *Service) Create(ctx context.Context, owner, name, requestID string) (Target, error) {
	return s.create(ctx, owner, createRequest{Name: name}, requestID)
}

func (s *Service) create(ctx context.Context, owner string, req createRequest, requestID string) (Target, error) {
	return s.createTarget(ctx, owner, req, requestID, nil)
}

func (s *Service) createTarget(ctx context.Context, owner string, req createRequest, requestID string, provider *hostedProvider) (Target, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Browser"
	}
	if utf8.RuneCountInString(name) > 80 || len(requestID) > 128 {
		return Target{}, ErrInvalid
	}
	sourceID := profiles.ProfileID(req.SessionProfileID)
	if sourceID != "" {
		id, err := uuid.Parse(string(sourceID))
		if err != nil || id == uuid.Nil || id.String() != string(sourceID) {
			return Target{}, ErrInvalid
		}
	}
	id := uuid.New()
	if requestID != "" {
		id = uuid.NewSHA1(targetWorkflow, []byte("create:"+owner+":"+requestID))
	}
	if provider != nil {
		return s.allocate(ctx, owner, id, name, provider)
	}
	profile, err := s.findOrCreateProfile(s.repository(owner), id, name, sourceID)
	if err != nil {
		return Target{}, fmt.Errorf("create browser target profile: %w", err)
	}
	target, err := s.open(ctx, owner, profile)
	if err != nil {
		// Creation has already committed. The durable target can be reopened.
		s.log.WithField("target_id", id).Warn("New browser target is offline")
		return s.describe(profile, owner), nil
	}
	return target, nil
}

func (s *Service) findOrCreateProfile(repo profiles.Repository, id uuid.UUID, name string, sourceID profiles.ProfileID) (*profiles.SessionProfile, error) {
	profile, err := repo.Get(profiles.ProfileID(id.String()))
	if err != nil {
		return nil, err
	}
	if profile == nil {
		var source *profiles.SessionProfile
		if sourceID != "" {
			source, err = repo.Get(sourceID)
			if err != nil {
				return nil, err
			}
			if source == nil || providerOf(source) != managedProvider {
				return nil, ErrNotFound
			}
		}
		profile, err = s.newProfile(repo, id, name, managedProvider, source)
		if err != nil {
			return nil, err
		}
	}
	var savedSourceID profiles.ProfileID
	if profile.Source != nil {
		savedSourceID = profile.Source.ID
	}
	if savedSourceID != sourceID || providerOf(profile) != managedProvider {
		return nil, ErrCreateConflict
	}
	return profile, nil
}
