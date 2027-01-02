package bahmnilite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestComposeReferencesUseLockedTagsAndDigests(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	resourceRoot := filepath.Clean(filepath.Join(filepath.Dir(source), "../../../resources/bahmni-lite"))
	lockBytes, err := os.ReadFile(filepath.Join(resourceRoot, "images.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lock Images
	if err := json.Unmarshal(lockBytes, &lock); err != nil {
		t.Fatal(err)
	}
	if selected := lock.selectedImages(); len(selected) != 15 || len(lock.Images)-len(selected) != 6 {
		t.Fatalf("default profile image set has %d selected and %d optional images; want 15 and 6", len(selected), len(lock.Images)-len(selected))
	}
	compose, err := os.ReadFile(filepath.Join(resourceRoot, "upstream", "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	template, err := os.ReadFile(filepath.Join(resourceRoot, "upstream", "env.template"))
	if err != nil {
		t.Fatal(err)
	}
	composeText := string(compose)
	templateText := string(template)
	seenBindings := map[string]bool{}
	for _, image := range lock.Images {
		composeRef := image.Reference
		for key, binding := range imageEnvNames {
			lockedTag, matched, valueErr := binding.value(image)
			if valueErr != nil {
				t.Fatalf("resolve %s from %q: %v", key, image.Reference, valueErr)
			}
			if !matched {
				continue
			}
			seenBindings[key] = true
			_, digest, ok := strings.Cut(image.Reference, "@")
			if !ok {
				t.Fatalf("locked image %q has no digest", image.Reference)
			}
			composeRef = binding.repository + ":${" + key + ":?}@" + digest
			if !strings.Contains(templateText, key+"="+lockedTag+"\n") &&
				!strings.Contains(templateText, key+"="+binding.repository+":"+lockedTag+"\n") {
				t.Errorf("upstream env template does not preserve locked version %s=%s", key, lockedTag)
			}
			break
		}
		if !strings.Contains(composeText, composeRef) {
			t.Errorf("Compose is missing locked image reference %q", composeRef)
		}
	}
	for key := range imageEnvNames {
		if !seenBindings[key] {
			t.Errorf("images.json has no locked reference for environment binding %s", key)
		}
	}
}

func TestImageEnvironmentBindingRejectsMalformedLockedReference(t *testing.T) {
	binding := imageEnvNames["PROXY_IMAGE_TAG"]
	if _, matched, err := binding.value(Image{Service: "proxy", Reference: "bahmni/proxy:1.0.0"}); matched || err == nil {
		t.Fatalf("malformed lock was accepted: matched=%t err=%v", matched, err)
	}
}

func TestOptionalImagesAreNotAcquiredForDefaultProfile(t *testing.T) {
	images := Images{
		Profile: "bahmni-lite",
		Images: []Image{
			{Service: "openmrs", Reference: "bahmni/openmrs:1.0.0@sha256:deadbeef"},
			{Service: "metabase", Reference: "bahmni/bahmni-metabase:1.0.0@sha256:deadbeef", Profiles: []string{"metabase", "bahmni-mart"}},
		},
	}
	selected := images.selectedImages()
	if len(selected) != 1 || selected[0].Service != "openmrs" {
		t.Fatalf("default image acquisition selected %+v, want only the active profile image", selected)
	}
}
