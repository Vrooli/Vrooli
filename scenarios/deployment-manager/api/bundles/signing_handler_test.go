package bundles

import (
	"context"
	"errors"
	"testing"

	"deployment-manager/codesigning"
	"deployment-manager/profiles"
)

type bundleSigningRepo struct {
	config *codesigning.SigningConfig
	err    error
}

func (r bundleSigningRepo) Get(context.Context, string) (*codesigning.SigningConfig, error) {
	return r.config, r.err
}

func (r bundleSigningRepo) Save(context.Context, string, *codesigning.SigningConfig) error {
	return nil
}
func (r bundleSigningRepo) Delete(context.Context, string) error { return nil }
func (r bundleSigningRepo) GetForPlatform(context.Context, string, string) (interface{}, error) {
	return nil, nil
}

func (r bundleSigningRepo) SaveForPlatform(context.Context, string, string, interface{}) error {
	return nil
}
func (r bundleSigningRepo) DeleteForPlatform(context.Context, string, string) error { return nil }

func TestBundleSigningHelpers(t *testing.T) {
	manifest := &Manifest{}
	h := NewHandlerWithSigning(nil, nil, bundleSigningRepo{config: &codesigning.SigningConfig{Enabled: true}}, func(string, map[string]interface{}) {})
	if err := h.loadSigningConfig(context.Background(), "p1", manifest); err != nil || manifest.CodeSigning == nil {
		t.Fatalf("load signing config = %#v, %v", manifest.CodeSigning, err)
	}
	if err := h.loadSigningConfig(context.Background(), "", manifest); err != nil {
		t.Fatal(err)
	}
	if err := NewHandlerWithSigning(nil, nil, bundleSigningRepo{err: errors.New("broken")}, nil).loadSigningConfig(context.Background(), "p1", manifest); err == nil {
		t.Fatal("signing repository error returned nil")
	}
	h.applySwapsToManifest(manifest, []profiles.Swap{{From: "postgres", To: "sqlite"}})
	if len(manifest.Swaps) != 1 || manifest.Swaps[0].Replacement != "sqlite" {
		t.Fatalf("manifest swaps = %#v", manifest.Swaps)
	}
}
