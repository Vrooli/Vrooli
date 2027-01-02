package capacity

import (
	"encoding/hex"
	"fmt"
	"path"
	"slices"

	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const WhisperModelTunable = "whisper_model"

// WhisperModelSpec projects a validated artifact choice into both launch path
// and capacity policy. Never mutate a shared manifest or a previous selection.
func WhisperModelSpec(spec ResourceClaimSpec, artifacts []deployment.ManagedServiceDataArtifact, name string) (ResourceClaimSpec, string, error) {
	fail := func() (ResourceClaimSpec, string, error) {
		return ResourceClaimSpec{}, "", fmt.Errorf("invalid Whisper model pin or capacity profile for %q", name)
	}
	if spec.Profile == nil || !spec.Profile.Model.Complete() || len(spec.Profile.Steps) == 0 || spec.Profile.Steps[0].Label != "vulkan" {
		return fail()
	}
	var selected *deployment.ManagedServiceDataArtifact
	for i := range artifacts {
		if artifacts[i].Name != name {
			continue
		}
		if selected != nil {
			return fail()
		}
		selected = &artifacts[i]
	}
	if selected == nil || selected.Acquisition == nil || len(selected.Acquisition.Targets) != 1 || path.Dir(selected.Path) != "models" || path.Clean(selected.Path) != selected.Path || path.Ext(selected.Path) != ".bin" {
		return fail()
	}
	pin := selected.Acquisition.Targets[0]
	digest, err := hex.DecodeString(pin.SHA256)
	if err != nil || len(digest) != 32 || pin.Channel != "" || pin.Unsupported != "" || selected.Acquisition.EffectiveKind(pin) != "url" || (pin.ArtifactSHA256 != "" && pin.ArtifactSHA256 != pin.SHA256) || pin.Layout != "file" || pin.Archive != "" || len(pin.When) != 0 || pin.DownloadBytes <= 0 || pin.DownloadBytes > 1<<40 {
		return fail()
	}
	profile := *spec.Profile
	model := ModelIdentity{Name: path.Base(selected.Path), Digest: pin.SHA256}
	if model != profile.Model {
		// Budget whole MiB of weights plus 1 GiB for the Vulkan workspace.
		const mib = 1 << 20
		spec.PreferredBytes = max(spec.PreferredBytes, ((pin.DownloadBytes+mib-1)/mib)*mib+(1<<30))
		profile.Model = model
		profile.Steps = slices.Clone(profile.Steps)
		profile.Steps[0].AmountBytes = spec.PreferredBytes
		spec.Profile = &profile
	}
	return spec, selected.Path, nil
}

func (s Sizer) selectedSpec(name string, spec ResourceClaimSpec) (ResourceClaimSpec, error) {
	if name != "whisper" {
		return spec, nil
	}
	value, ok := s.Choices[name].Tunables[WhisperModelTunable]
	if !ok {
		return spec, nil
	}
	m, _ := s.declaration(name)
	for _, t := range m.Tunables {
		if t.Name != WhisperModelTunable {
			continue
		}
		if err := validateDeclaredTunable(t, value); err != nil {
			return ResourceClaimSpec{}, err
		}
		choice, _ := value.(string)
		selected, _, err := WhisperModelSpec(spec, m.DataArtifacts, choice)
		return selected, err
	}
	return ResourceClaimSpec{}, fmt.Errorf("Whisper model selection requires a declared tunable")
}
