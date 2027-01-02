package repocontract

import (
	"encoding/base64"
	"errors"
	"sync"
)

// A packaged scenario imports repo-contract-go through api-core. It does not
// link the native CLI's buildinfo package or consult a checkout on startup.
var appRuntimeHomeBase64 string

// AppRuntimeHomeBuildFlag pins the same runtime-home authority as native
// entrypoints, for a self-contained scenario API.
func AppRuntimeHomeBuildFlag(root string) (string, error) {
	c, err := LoadDefault(root)
	if err != nil {
		return "", err
	}
	return c.AppRuntimeHomeFlag()
}

// AppRuntimeHomeFlag encodes a validated source contract, without host paths.
func (c *Contract) AppRuntimeHomeFlag() (string, error) {
	data, err := c.RuntimeHomeSnapshot()
	if err != nil {
		return "", err
	}
	return "-X github.com/vrooli/repo-contract-go.appRuntimeHomeBase64=" + base64.StdEncoding.EncodeToString(data), nil
}

var pinAppRuntimeHome = sync.OnceValue(func() error {
	if len(appRuntimeHomeBase64) > base64.StdEncoding.EncodedLen(maxRuntimeHomeSnapshotBytes) {
		return errors.New("compiled app runtime-home snapshot exceeds its bound")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(appRuntimeHomeBase64)
	if err != nil {
		return errors.New("invalid compiled app runtime-home encoding")
	}
	return PinRuntimeHomeSnapshot(data)
})
