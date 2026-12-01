package resources

import "strings"

const (
	openRGBDevicePolicySchemaVersion       = 1
	openRGBNativeDevicePolicySchemaVersion = 2
	openRGBNativeOwnerVersion              = 2
	openRGBNativeCapsuleVersion            = 1
	managedUpdateCredentialSchemaVersion   = 1
	managedUpdateExecFenceSchemaVersion    = 1
	managedUpdateInputCleanupSchemaVersion = 1
)

const sampleResource = "sample"

func credentialSnapshotMACSample() string {
	first, second := strings.Repeat("a", 64), strings.Repeat("b", 64)
	values := map[string][]byte{first: []byte("value"), second: []byte("v")}
	snapshot := ManagedUpdateCredentialSnapshot{SchemaVersion: managedUpdateCredentialSchemaVersion, Resource: sampleResource, Items: []ManagedUpdateCredentialItem{{LogicalID: "a", Field: "f", FileKey: first}, {LogicalID: "b", Field: "f", FileKey: second}}}
	digest, err := credentialSnapshotDigest(make([]byte, 32), snapshot, func(key string) ([]byte, error) { return values[key], nil })
	if err != nil {
		return "error: " + err.Error()
	}
	return digest
}
