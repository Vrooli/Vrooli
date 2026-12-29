package homedevices

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/storage/storagetest"
)

// operatorState writes the state where the storage contract keeps it. Portal
// runs in a storage namespace of its own, and the state is not in that one.
func operatorState(t *testing.T, content string) {
	t.Helper()
	storagetest.IsolateStorage(t)
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "portal")
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	require.NoError(t, err)
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(paths.StateDir, 0o700))
	if content != "" {
		require.NoError(t, os.WriteFile(filepath.Join(paths.StateDir, "operator-state.json"), []byte(content), 0o600))
	}
}

const (
	tv     = `{"id":"living-room-tv","scenario":"portal","listener":"ui","source_ip":"192.168.10.42","host_ip":"192.168.10.2","interface":"eth0"}`
	tablet = `{"id":"tablet","scenario":"notes","listener":"ui","source_ip":"192.168.10.43","host_ip":"192.168.10.2","interface":"eth0"}`
)

func choice(on, bindings string) string {
	return `{"schema":"x","host_safeguards":{"local_service_admission":{"opted_in":` + on + `,"config":{"bindings":[` + bindings + `]}}}}`
}

func TestTheChosenTVIsFound(t *testing.T) {
	operatorState(t, choice("true", tv+","+tablet))
	devices, err := Chosen()
	require.NoError(t, err)
	require.Equal(t, []Device{{ID: "living-room-tv", Address: "192.168.10.42"}}, devices, "a device chosen for another app is not chosen for Portal")
}

func TestNobodyIsChosen(t *testing.T) {
	for name, content := range map[string]string{
		"no state yet":    "",
		"nothing chosen":  `{"host_safeguards":{}}`,
		"empty list":      choice("true", ""),
		"turned off":      choice("false", tv),
		"for another app": choice("true", tablet),
	} {
		t.Run(name, func(t *testing.T) {
			operatorState(t, content)
			devices, err := Chosen()
			require.NoError(t, err)
			require.Empty(t, devices)
		})
	}
}

func TestAnUnreadableChoiceNamesNobody(t *testing.T) {
	for name, content := range map[string]string{
		"broken file":     `{"host_safeguards":`,
		"other shape":     `{"host_safeguards":{"local_service_admission":{"opted_in":true,"config":{"bindings":"all"}}}}`,
		"a whole network": choice("true", `{"id":"tv","scenario":"portal","listener":"ui","source_ip":"192.168.10.0/24"}`),
		"a public one":    choice("true", `{"id":"tv","scenario":"portal","listener":"ui","source_ip":"8.8.8.8"}`),
		"one bad of two":  choice("true", tv+`,{"id":"x","scenario":"portal","listener":"ui","source_ip":""}`),
	} {
		t.Run(name, func(t *testing.T) {
			operatorState(t, content)
			devices, err := Chosen()
			require.Error(t, err)
			require.Empty(t, devices)
		})
	}
}
