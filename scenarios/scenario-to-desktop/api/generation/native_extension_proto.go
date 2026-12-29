package generation

import (
	"slices"

	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

// ToProto returns the native extension shared by ConfigService and
// PipelineService. A caller can edit the response without changing the
// generator's settings.
func (e *NativeExtension) ToProto() *domainv1.NativeExtension {
	if e == nil {
		return nil
	}
	out := &domainv1.NativeExtension{
		Version: e.Version, Module: e.Module, ActivationShortcut: e.ActivationShortcut,
		Permissions: slices.Clone(e.Permissions), Platforms: slices.Clone(e.Platforms),
	}
	for _, provider := range e.HelperProviders {
		out.HelperProviders = append(out.HelperProviders, &domainv1.HelperProvider{Owner: provider.Owner, Capability: provider.Capability})
	}
	return out
}

// NativeExtensionFromProto admits a selection against the same registry
// used to generate the Electron application for these targets.
func NativeExtensionFromProto(in *domainv1.NativeExtension, platforms []string) (*NativeExtension, error) {
	if in == nil {
		return nil, nil
	}
	ext := &NativeExtension{
		Version: in.Version, Module: in.Module, ActivationShortcut: in.ActivationShortcut,
		Permissions: slices.Clone(in.Permissions), Platforms: slices.Clone(in.Platforms),
	}
	for _, provider := range in.HelperProviders {
		if provider != nil {
			ext.HelperProviders = append(ext.HelperProviders, HelperProvider{Owner: provider.Owner, Capability: provider.Capability})
		}
	}
	config := DesktopConfig{Framework: "electron", Platforms: platforms, NativeExtension: ext}
	if err := config.ValidateNativeExtension(); err != nil {
		return nil, err
	}
	return ext, nil
}
