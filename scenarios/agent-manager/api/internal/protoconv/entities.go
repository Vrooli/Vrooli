package protoconv

import (
	"encoding/json"
	"io"
	"slices"
	"strings"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	"agent-manager/internal/inferencecapability"
	"github.com/google/uuid"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

// validUTF8 protects the protobuf boundary from historical/imported data that
// may contain arbitrary bytes. Protobuf string fields must contain UTF-8;
// replacing malformed sequences keeps read surfaces available without
// discarding otherwise valid content.
func validUTF8(value string) string {
	return strings.ToValidUTF8(value, "\uFFFD")
}

func validUTF8Slice(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	result := make([]string, len(values))
	for i, value := range values {
		result[i] = validUTF8(value)
	}
	return result
}

// =============================================================================
// AGENT PROFILE
// =============================================================================

// AgentProfileToProto converts a domain AgentProfile to proto AgentProfile.
func AgentProfileToProto(p *domain.AgentProfile) *pb.AgentProfile {
	if p == nil {
		return nil
	}
	return &pb.AgentProfile{
		Id:                    UUIDToString(p.ID),
		Revision:              domain.ProfileRevision(p),
		Name:                  p.Name,
		ProfileKey:            p.ProfileKey,
		Description:           p.Description,
		RoleRef:               p.RoleRef,
		MaxTurns:              int32(p.MaxTurns),
		Timeout:               DurationToProto(p.Timeout),
		Effort:                string(p.Effort),
		MaxWeightedTokens:     p.MaxWeightedTokens,
		AllowedTools:          slices.Clone(p.AllowedTools),
		DeniedTools:           slices.Clone(p.DeniedTools),
		ToolRestrictionPolicy: string(p.ToolRestrictionPolicy.Effective()),
		SkipPermissionPrompt:  p.SkipPermissionPrompt,
		Features:              FeatureFlagsToProto(p.Features),
		ExtraFlags:            RunnerExtraFlagsToProto(p.ExtraFlags),
		NetworkAccess:         NetworkAccessToProto(p.NetworkAccess),
		OwnerScenario:         p.OwnerScenario,
		SourcePath:            p.SourcePath,
		SourceHash:            p.SourceHash,
		LastAppliedHash:       p.LastAppliedHash,
		SourceUpdatedAt:       TimestampToProto(p.SourceUpdatedAt),
		LocalOverride:         p.LocalOverride,
		SandboxConfig:         SandboxConfigToProto(p.SandboxConfig),
		AllowedPaths:          slices.Clone(p.AllowedPaths),
		DeniedPaths:           slices.Clone(p.DeniedPaths),
		DeclaredScopes:        slices.Clone(p.DeclaredScopes),
		CreatedBy:             p.CreatedBy,
		CreatedAt:             TimestampToProto(p.CreatedAt),
		UpdatedAt:             TimestampToProto(p.UpdatedAt),
		SkillPack:             slices.Clone(p.SkillPack),
	}
}

// AgentProfileFromProto converts a proto AgentProfile to domain AgentProfile.
func AgentProfileFromProto(p *pb.AgentProfile) *domain.AgentProfile {
	if p == nil {
		return nil
	}
	return &domain.AgentProfile{
		ID:                    UUIDFromString(p.Id),
		Name:                  p.Name,
		ProfileKey:            p.ProfileKey,
		Description:           p.Description,
		RoleRef:               p.RoleRef,
		MaxTurns:              int(p.MaxTurns),
		Timeout:               DurationFromProto(p.Timeout),
		Effort:                domain.Effort(p.Effort),
		MaxWeightedTokens:     p.MaxWeightedTokens,
		AllowedTools:          slices.Clone(p.AllowedTools),
		DeniedTools:           slices.Clone(p.DeniedTools),
		ToolRestrictionPolicy: domain.ToolRestrictionPolicy(p.ToolRestrictionPolicy),
		SkipPermissionPrompt:  p.SkipPermissionPrompt,
		Features:              FeatureFlagsFromProto(p.Features),
		ExtraFlags:            RunnerExtraFlagsFromProto(p.ExtraFlags),
		NetworkAccess:         NetworkAccessFromProto(p.NetworkAccess),
		OwnerScenario:         p.OwnerScenario,
		SourcePath:            p.SourcePath,
		SourceHash:            p.SourceHash,
		LastAppliedHash:       p.LastAppliedHash,
		SourceUpdatedAt:       TimestampFromProto(p.SourceUpdatedAt),
		LocalOverride:         p.LocalOverride,
		SandboxConfig:         SandboxConfigFromProto(p.SandboxConfig),
		AllowedPaths:          slices.Clone(p.AllowedPaths),
		DeniedPaths:           slices.Clone(p.DeniedPaths),
		DeclaredScopes:        slices.Clone(p.DeclaredScopes),
		CreatedBy:             p.CreatedBy,
		CreatedAt:             TimestampFromProto(p.CreatedAt),
		UpdatedAt:             TimestampFromProto(p.UpdatedAt),
		SkillPack:             slices.Clone(p.SkillPack),
	}
}

// AgentProfilesToProto converts a slice of domain AgentProfile to proto.
func AgentProfilesToProto(profiles []*domain.AgentProfile) []*pb.AgentProfile {
	result := make([]*pb.AgentProfile, len(profiles))
	for i, p := range profiles {
		result[i] = AgentProfileToProto(p)
	}
	return result
}

// =============================================================================
// TASK
// =============================================================================

// TaskToProto converts a domain Task to proto Task.
func TaskToProto(t *domain.Task) *pb.Task {
	if t == nil {
		return nil
	}

	phasePromptIDs := make([]string, len(t.PhasePromptIDs))
	for i, id := range t.PhasePromptIDs {
		phasePromptIDs[i] = id.String()
	}

	attachments := make([]*pb.ContextAttachment, len(t.ContextAttachments))
	for i, a := range t.ContextAttachments {
		attachments[i] = &pb.ContextAttachment{
			Type:         a.Type,
			Key:          a.Key,
			Tags:         a.Tags,
			Path:         a.Path,
			Url:          a.URL,
			Content:      a.Content,
			Label:        a.Label,
			Summary:      a.Summary,
			Format:       a.Format,
			Priority:     a.Priority,
			AttachmentId: a.AttachmentID,
		}
	}

	return &pb.Task{
		Id:                 UUIDToString(t.ID),
		Title:              t.Title,
		Description:        t.Description,
		ScopePath:          t.ScopePath,
		ProjectRoot:        t.ProjectRoot,
		PhasePromptIds:     phasePromptIDs,
		ContextAttachments: attachments,
		Status:             TaskStatusToProto(t.Status),
		CurrentRunId:       UUIDToString(optionalUUIDValue(t.CurrentRunID)),
		CreatedBy:          t.CreatedBy,
		CreatedAt:          TimestampToProto(t.CreatedAt),
		UpdatedAt:          TimestampToProto(t.UpdatedAt),
	}
}

// TaskFromProto converts a proto Task to domain Task.
func TaskFromProto(t *pb.Task) *domain.Task {
	if t == nil {
		return nil
	}

	phasePromptIDs := make([]uuid.UUID, len(t.PhasePromptIds))
	for i, id := range t.PhasePromptIds {
		phasePromptIDs[i] = UUIDFromString(id)
	}

	attachments := make([]domain.ContextAttachment, len(t.ContextAttachments))
	for i, a := range t.ContextAttachments {
		attachments[i] = domain.ContextAttachment{
			Type:         a.Type,
			Key:          a.Key,
			Tags:         a.Tags,
			Path:         a.Path,
			URL:          a.Url,
			Content:      a.Content,
			Label:        a.Label,
			Summary:      a.Summary,
			Format:       a.Format,
			Priority:     a.Priority,
			AttachmentID: a.AttachmentId,
		}
	}

	return &domain.Task{
		ID:                 UUIDFromString(t.Id),
		Title:              t.Title,
		Description:        t.Description,
		ScopePath:          t.ScopePath,
		ProjectRoot:        t.ProjectRoot,
		PhasePromptIDs:     phasePromptIDs,
		ContextAttachments: attachments,
		Status:             TaskStatusFromProto(t.Status),
		CurrentRunID:       optionalUUIDFromString(t.CurrentRunId),
		CreatedBy:          t.CreatedBy,
		CreatedAt:          TimestampFromProto(t.CreatedAt),
		UpdatedAt:          TimestampFromProto(t.UpdatedAt),
	}
}

func optionalUUIDValue(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func optionalUUIDFromString(value string) *uuid.UUID {
	if value == "" {
		return nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return nil
	}
	return &id
}

// TasksToProto converts a slice of domain Task to proto.
func TasksToProto(tasks []*domain.Task) []*pb.Task {
	result := make([]*pb.Task, len(tasks))
	for i, t := range tasks {
		result[i] = TaskToProto(t)
	}
	return result
}

// =============================================================================
// RUN
// =============================================================================

// FeatureFlagsToProto converts domain FeatureFlags to proto FeatureFlags.
func FeatureFlagsToProto(f domain.FeatureFlags) *pb.FeatureFlags {
	if f.IsZero() {
		return nil
	}
	encoded := ""
	if f.BrowserCapability != nil {
		// The executor and verified browser context endpoint deliver grant receipts.
		// Generic run and profile reads only describe what the browser can do.
		capability := *f.BrowserCapability
		capability.GrantReceipt = ""
		if data, err := json.Marshal(capability); err == nil {
			encoded = string(data)
		}
	}
	var inference *pb.InferenceCapabilityRequest
	if f.InferenceCapability != nil {
		request := f.InferenceCapability.Canonicalize()
		inference = &pb.InferenceCapabilityRequest{
			Source: string(request.Source), ProviderAccountRef: request.ProviderAccountRef,
			Roles: request.Roles, ConsentRef: request.ConsentRef, MaxSpendMicros: request.MaxSpendMicros,
		}
		for _, class := range request.PrivacyClasses {
			inference.PrivacyClasses = append(inference.PrivacyClasses, string(class))
		}
	}
	return &pb.FeatureFlags{EnableBrowser: f.EnableBrowser, BrowserCapabilityJson: encoded, InferenceCapability: inference}
}

// ValidateProfileFeatureCapabilities validates all requested capability
// policies at the profile API boundary. Requests are not run grants.
func ValidateProfileFeatureCapabilities(flags *pb.FeatureFlags) error {
	if err := ValidateProfileBrowserCapability(flags); err != nil {
		return err
	}
	if flags == nil || flags.GetInferenceCapability() == nil {
		return nil
	}
	message := flags.GetInferenceCapability()
	request := inferencecapability.Request{
		Source: inferencecapability.Source(message.GetSource()), ProviderAccountRef: message.GetProviderAccountRef(),
		Roles: append([]string(nil), message.GetRoles()...), ConsentRef: message.GetConsentRef(),
		MaxSpendMicros: message.GetMaxSpendMicros(),
	}
	for _, class := range message.GetPrivacyClasses() {
		request.PrivacyClasses = append(request.PrivacyClasses, inferencecapability.PrivacyClass(class))
	}
	if err := request.Validate(); err != nil {
		return domain.NewValidationErrorWithHint("features.inferenceCapability", err.Error(), "configure an exact, source-scoped bounded request; run authority is issued separately")
	}
	return nil
}

// ValidateProfileBrowserCapability validates the serialized browser capability
// at the profile API boundary before the compatibility conversion can discard
// malformed input. Run grants are issued later from trusted run context and may
// never be supplied or persisted by a profile caller.
func ValidateProfileBrowserCapability(flags *pb.FeatureFlags) error {
	if flags == nil || strings.TrimSpace(flags.GetBrowserCapabilityJson()) == "" {
		return nil
	}
	decoder := json.NewDecoder(strings.NewReader(flags.GetBrowserCapabilityJson()))
	decoder.DisallowUnknownFields()
	var capability browsercapability.Capability
	if err := decoder.Decode(&capability); err != nil {
		return domain.NewValidationError("features.browserCapability", err.Error())
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return domain.NewValidationError("features.browserCapability", "browser capability must contain exactly one JSON value")
		}
		return domain.NewValidationError("features.browserCapability", err.Error())
	}
	if strings.TrimSpace(capability.GrantReceipt) != "" {
		return domain.NewValidationError("features.browserCapability.grantReceipt", "browser grants are minted per run and cannot be stored in an agent profile")
	}
	if err := browsercapability.Validate(capability); err != nil {
		return domain.NewValidationErrorWithHint("features.browserCapability", err.Error(), "choose an eligible browser mode, permission profile and bounded budget")
	}
	return nil
}

// FeatureFlagsFromProto converts proto FeatureFlags to domain FeatureFlags.
func FeatureFlagsFromProto(f *pb.FeatureFlags) domain.FeatureFlags {
	if f == nil {
		return domain.FeatureFlags{}
	}
	result := domain.FeatureFlags{EnableBrowser: f.EnableBrowser}
	if raw := strings.TrimSpace(f.GetBrowserCapabilityJson()); raw != "" {
		var capability browsercapability.Capability
		if json.Unmarshal([]byte(raw), &capability) == nil {
			result.BrowserCapability = &capability
		}
	}
	if message := f.GetInferenceCapability(); message != nil {
		request := inferencecapability.Request{
			Source: inferencecapability.Source(message.GetSource()), ProviderAccountRef: message.GetProviderAccountRef(),
			Roles: append([]string(nil), message.GetRoles()...), ConsentRef: message.GetConsentRef(),
			MaxSpendMicros: message.GetMaxSpendMicros(),
		}
		for _, class := range message.GetPrivacyClasses() {
			request.PrivacyClasses = append(request.PrivacyClasses, inferencecapability.PrivacyClass(class))
		}
		result.InferenceCapability = &request
	}
	return result
}

// RunnerExtraFlagsToProto converts domain RunnerExtraFlags to proto map.
func RunnerExtraFlagsToProto(flags domain.RunnerExtraFlags) map[string]*pb.ExtraFlagList {
	if len(flags) == 0 {
		return nil
	}
	result := make(map[string]*pb.ExtraFlagList, len(flags))
	for rt, flagList := range flags {
		result[string(rt)] = &pb.ExtraFlagList{Flags: flagList}
	}
	return result
}

// RunnerExtraFlagsFromProto converts proto map to domain RunnerExtraFlags.
func RunnerExtraFlagsFromProto(flags map[string]*pb.ExtraFlagList) domain.RunnerExtraFlags {
	if len(flags) == 0 {
		return nil
	}
	result := make(domain.RunnerExtraFlags, len(flags))
	for rt, flagList := range flags {
		if flagList != nil && len(flagList.Flags) > 0 {
			result[domain.RunnerType(rt)] = flagList.Flags
		}
	}
	return result
}

// =============================================================================
// RUN EVENT
// =============================================================================
