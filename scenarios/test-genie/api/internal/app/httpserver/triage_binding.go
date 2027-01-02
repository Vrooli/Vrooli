package httpserver

import (
	"context"
	"fmt"
	"strings"

	"test-genie/agentmanager"
	"test-genie/internal/remediation"

	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
)

type triageBindingCatalog interface {
	ListProfiles(context.Context) (*apipb.ListProfilesResponse, error)
	GetRoleCatalog(context.Context) (*apipb.GetRolePolicyCatalogResponse, error)
}

type agentManagerTriageBindingCatalog struct{ service *agentmanager.AgentService }

func (c agentManagerTriageBindingCatalog) ListProfiles(ctx context.Context) (*apipb.ListProfilesResponse, error) {
	return c.service.ListProfiles(ctx)
}

func (c agentManagerTriageBindingCatalog) GetRoleCatalog(ctx context.Context) (*apipb.GetRolePolicyCatalogResponse, error) {
	return c.service.GetRoleCatalog(ctx)
}

// needsTriageCatalog is false when another owner must resolve the declaration.
func needsTriageCatalog(owner *remediation.TriageOwner) bool {
	return owner != nil && strings.TrimSpace(owner.SkillID) != "" &&
		strings.TrimSpace(owner.ProfileKey) != "" && strings.TrimSpace(owner.RoleRef) != "" &&
		strings.TrimSpace(owner.MemberRef) == ""
}

// resolveTriageOwner validates only against Agent Manager's source-owned
// profile and role catalogs. Prompt Manager member identity is a separate
// authority and remains unknown when a memberRef is declared.
func resolveTriageOwner(ctx context.Context, catalog triageBindingCatalog, scenario string, owner *remediation.TriageOwner) *remediation.TriageValidation {
	if owner == nil || strings.TrimSpace(owner.SkillID) == "" || strings.TrimSpace(owner.ProfileKey) == "" || strings.TrimSpace(owner.RoleRef) == "" {
		return triageUnknown("binding requires explicit skillId, profileKey, and roleRef references")
	}
	if strings.TrimSpace(owner.MemberRef) != "" {
		return triageUnknown("Prompt Manager member identity has no validated profile link")
	}
	return loadTriageBindingSnapshot(ctx, catalog).resolve(scenario, owner)
}

type triageBindingSnapshot struct {
	profiles map[string][]agentmanagerProfile
	roles    map[string]struct{}
	source   string
	error    string
}

func loadTriageBindingSnapshot(ctx context.Context, catalog triageBindingCatalog) *triageBindingSnapshot {
	snapshot := &triageBindingSnapshot{profiles: make(map[string][]agentmanagerProfile), roles: make(map[string]struct{})}
	if catalog == nil {
		snapshot.error = "Agent Manager owner catalogs are unavailable"
		return snapshot
	}
	profiles, err := catalog.ListProfiles(ctx)
	if err != nil || profiles == nil {
		snapshot.error = "Agent Manager profile catalog is unavailable"
		return snapshot
	}
	if profiles.GetHasMore() || int(profiles.GetTotal()) != len(profiles.GetProfiles()) {
		snapshot.error = "Agent Manager profile catalog read is partial"
		return snapshot
	}
	roleResponse, err := catalog.GetRoleCatalog(ctx)
	if err != nil || roleResponse == nil || roleResponse.GetCatalog() == nil {
		snapshot.error = "Agent Manager role policy catalog is unavailable"
		return snapshot
	}
	roleCatalog := roleResponse.GetCatalog()
	metadata := roleCatalog.GetMetadata()
	if metadata == nil || strings.TrimSpace(metadata.GetCatalogId()) == "" || strings.TrimSpace(metadata.GetUpdatedAt()) == "" {
		snapshot.error = "Agent Manager role catalog provenance is incomplete"
		return snapshot
	}
	snapshot.source = fmt.Sprintf("role-catalog:%s:%s", metadata.GetCatalogId(), metadata.GetUpdatedAt())
	for _, role := range roleCatalog.GetRoles() {
		if role != nil && strings.TrimSpace(role.GetRoleRef()) != "" {
			snapshot.roles[role.GetRoleRef()] = struct{}{}
		}
	}
	for _, profile := range profiles.GetProfiles() {
		if profile == nil || strings.TrimSpace(profile.GetProfileKey()) == "" {
			continue
		}
		key := profile.GetProfileKey()
		snapshot.profiles[key] = append(snapshot.profiles[key], agentmanagerProfile{
			id: profile.GetId(), key: key, ownerScenario: profile.GetOwnerScenario(),
			roleRef: profile.GetRoleRef(), skillPack: append([]string(nil), profile.GetSkillPack()...),
			sourcePath: profile.GetSourcePath(), sourceHash: profile.GetSourceHash(),
			appliedHash: profile.GetLastAppliedHash(), localOverride: profile.GetLocalOverride(),
		})
	}
	return snapshot
}

func (s *triageBindingSnapshot) resolve(scenario string, owner *remediation.TriageOwner) *remediation.TriageValidation {
	if owner == nil || strings.TrimSpace(owner.SkillID) == "" || strings.TrimSpace(owner.ProfileKey) == "" || strings.TrimSpace(owner.RoleRef) == "" {
		return triageUnknown("binding requires explicit skillId, profileKey, and roleRef references")
	}
	if strings.TrimSpace(owner.MemberRef) != "" {
		return triageUnknown("Prompt Manager member identity has no validated profile link")
	}
	if strings.TrimSpace(scenario) == "" {
		return triageUnknown("finding scenario identity is unavailable")
	}
	if s == nil || s.error != "" {
		if s == nil {
			return triageUnknown("Agent Manager owner catalogs are unavailable")
		}
		return triageUnknown(s.error)
	}
	profiles := s.profiles[strings.TrimSpace(owner.ProfileKey)]
	if len(profiles) == 0 {
		return triageUnbound("declared Agent Manager profile does not exist")
	}
	if len(profiles) != 1 {
		return triageUnknown("Agent Manager profile key is not unique")
	}
	profile := profiles[0]
	if strings.TrimSpace(profile.sourcePath) == "" || strings.TrimSpace(profile.sourceHash) == "" ||
		profile.sourceHash != profile.appliedHash || profile.localOverride {
		return triageUnknown(fmt.Sprintf("profile %q source declaration is missing, stale, or locally overridden", profile.key))
	}
	if profile.ownerScenario != strings.TrimSpace(scenario) {
		return triageUnbound(fmt.Sprintf("profile %q belongs to scenario %q, not finding scenario %q", profile.key, profile.ownerScenario, scenario))
	}
	if profile.roleRef != strings.TrimSpace(owner.RoleRef) {
		return triageUnbound(fmt.Sprintf("profile %q declares role %q, not %q", profile.key, profile.roleRef, owner.RoleRef))
	}
	if _, ok := s.roles[strings.TrimSpace(owner.RoleRef)]; !ok {
		return triageUnbound(fmt.Sprintf("declared role %q is absent from the Agent Manager role catalog", owner.RoleRef))
	}
	if !containsString(profile.skillPack, owner.SkillID) {
		return triageUnbound(fmt.Sprintf("profile %q does not allow skill %q", profile.key, owner.SkillID))
	}
	return &remediation.TriageValidation{
		Status: remediation.TriageStatusBound,
		Source: fmt.Sprintf("agent-manager-profile:%s:%s:%s:%s;%s",
			profile.key, profile.id, profile.sourceHash, profile.appliedHash, s.source),
		Reason: "scenario-owned profile validates the declared skill and portable role",
	}
}

func triageUnknown(reason string) *remediation.TriageValidation {
	return &remediation.TriageValidation{Status: remediation.TriageStatusUnknown, Source: "agent-manager-profile-and-role-catalog", Reason: reason}
}

func triageUnbound(reason string) *remediation.TriageValidation {
	return &remediation.TriageValidation{Status: remediation.TriageStatusUnbound, Source: "agent-manager-profile-and-role-catalog", Reason: reason}
}

type agentmanagerProfile struct {
	id, key, ownerScenario, roleRef     string
	skillPack                           []string
	sourcePath, sourceHash, appliedHash string
	localOverride                       bool
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == strings.TrimSpace(expected) {
			return true
		}
	}
	return false
}
