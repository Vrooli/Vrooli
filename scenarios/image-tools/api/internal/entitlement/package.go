package entitlement

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
)

//go:embed desktop.json
var desktop []byte

// A regular local build has no commercial policy. An opt-in desktop release
// includes its timestamp, public verification keys and an optional shop origin.
func ParsePackage(raw []byte) (*Store, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("{}")) {
		return nil, nil
	}
	var cfg struct {
		Release    time.Time             `json:"release"`
		JWKS       consumeridentity.JWKS `json:"jwks"`
		ShopOrigin string                `json:"shop_origin"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	invalid := errors.New("desktop package needs a release time and trusted public signing keys")
	if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF || cfg.Release.Unix() <= 0 {
		return nil, invalid
	}
	if cfg.ShopOrigin != "" && !shopOriginOK(cfg.ShopOrigin) {
		return nil, errors.New("shop_origin must be a bare HTTPS origin")
	}
	keys, _ := json.Marshal(cfg.JWKS)
	set, err := consumeridentity.ParseJWKS(keys)
	if err != nil || len(set.Keys) != len(cfg.JWKS.Keys) {
		return nil, invalid
	}
	for _, key := range cfg.JWKS.Keys {
		if key.Use != "" && key.Use != "sig" {
			return nil, invalid
		}
	}
	return &Store{Keys: set, Release: cfg.Release.UTC(), shopOrigin: cfg.ShopOrigin}, nil
}

func Packaged(stateDir string) (*Store, error) {
	s, err := ParsePackage(desktop)
	if err != nil || s == nil {
		return nil, err
	}
	if !filepath.IsAbs(stateDir) {
		return nil, errors.New("missing desktop state directory")
	}
	s.Path = filepath.Join(stateDir, "household-license")
	return s, nil
}
