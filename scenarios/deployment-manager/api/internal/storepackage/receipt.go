// Package storepackage records local desktop package reports. A report is
// supplied metadata, never a release decision, store receipt or shopper pass.
package storepackage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"deployment-manager/shared"
)

type Receipt struct {
	Schema       string    `json:"schema"`
	App          string    `json:"app"`
	Shop         string    `json:"shop"`
	Version      string    `json:"version"`
	File         string    `json:"file"`
	Bytes        int64     `json:"bytes"`
	SHA256       string    `json:"sha256"`
	Identity     string    `json:"identity"`
	Architecture string    `json:"architecture"`
	Checks       []string  `json:"checks"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

var (
	appPattern     = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,127}$")
	versionPattern = regexp.MustCompile("^(0|[1-9][0-9]{0,4})([.](0|[1-9][0-9]{0,4})){2}$")
	digestPattern  = regexp.MustCompile("^[a-f0-9]{64}$")
	windowsID      = regexp.MustCompile("^[A-Za-z0-9.-]{3,50}$")
	macID          = regexp.MustCompile("^[A-Za-z0-9-]+([.][A-Za-z0-9-]+)+$")
	ErrInvalid     = errors.New("invalid local package report")
	ErrConflict    = errors.New("different report already recorded for this package")
)

func validTarget(app, shop, version string) bool {
	if !appPattern.MatchString(app) || (shop != "win" && shop != "mac") || !versionPattern.MatchString(version) {
		return false
	}
	for _, n := range strings.Split(version, ".") {
		v, _ := strconv.Atoi(n)
		if v > 65535 {
			return false
		}
	}
	return true
}

func (r Receipt) valid() bool {
	if r.Schema != "vrooli.desktop-package.v1" || !validTarget(r.App, r.Shop, r.Version) ||
		r.CreatedAt.IsZero() || r.CreatedAt.After(time.Now().Add(5*time.Minute)) || r.Bytes <= 0 || !digestPattern.MatchString(r.SHA256) {
		return false
	}

	return r.validPackage()
}

func (r Receipt) validPackage() bool {
	if r.Status == "gatekeeper_refused" {
		// The blocked packer has no ZIP. The identity here belongs to the staged executable.
		prefix := []string{"bundle_identity", "arm64", "developer_id", "hardened_runtime"}
		return r.Shop == "mac" && r.Architecture == "arm64" && r.File == "main-executable" && len(r.Identity) <= 255 && macID.MatchString(r.Identity) &&
			(slices.Equal(r.Checks, prefix) || slices.Equal(r.Checks, append(prefix, "stapled")))
	}
	if r.Status != "local_only" {
		return false
	}
	if r.Shop == "win" {
		return r.Architecture == "x64" && r.File == "package.msix" && windowsID.MatchString(r.Identity) &&
			slices.Equal(r.Checks, []string{"pe_x64", "store_assets", "makeappx"})
	}
	return r.Architecture == "arm64" && r.File == "package.zip" && len(r.Identity) <= 255 && macID.MatchString(r.Identity) &&
		slices.Equal(r.Checks, []string{"bundle_identity", "arm64", "developer_id", "hardened_runtime", "stapled", "gatekeeper"})
}

type Store struct{ DB shared.DBTX }

func (s Store) Import(ctx context.Context, app, shop, version string, r Receipt) error {
	if !r.valid() || app != r.App || shop != r.Shop || version != r.Version {
		return ErrInvalid
	}
	data, err := json.Marshal(r)
	if err != nil {
		return ErrInvalid
	}
	// Replaying identical bytes is harmless. Keep conflicting metadata out of
	// the history, even when two imports arrive at the same time.
	// A repeated Gatekeeper assessment may see a new staple on the same
	// executable. Retain the most recent denial for those bytes. Successful
	// archive receipts remain immutable.
	result, err := s.DB.ExecContext(ctx, `INSERT INTO shop_packages(app,shop,version,sha256,receipt) VALUES(?,?,?,?,?)
 ON CONFLICT(app,shop,version,sha256) DO UPDATE SET receipt=excluded.receipt
 WHERE shop_packages.receipt=excluded.receipt OR (
 json_extract(shop_packages.receipt,'$.status')='gatekeeper_refused'
 AND json_extract(excluded.receipt,'$.status')='gatekeeper_refused'
 AND json_extract(shop_packages.receipt,'$.identity')=json_extract(excluded.receipt,'$.identity')
 AND json_extract(shop_packages.receipt,'$.bytes')=json_extract(excluded.receipt,'$.bytes')
 AND julianday(json_extract(excluded.receipt,'$.created_at'))>julianday(json_extract(shop_packages.receipt,'$.created_at'))
 )`, app, shop, version, r.SHA256, string(data))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

func (s Store) Latest(ctx context.Context, app, shop, version string) (*Receipt, error) {
	if !appPattern.MatchString(app) || (shop != "win" && shop != "mac") || (version != "" && !validTarget(app, shop, version)) {
		return nil, ErrInvalid
	}
	var data string
	err := s.DB.QueryRowContext(ctx, `SELECT receipt FROM shop_packages
 WHERE app=? AND shop=? AND (?='' OR version=?)
 ORDER BY julianday(json_extract(receipt,'$.created_at')) DESC,
 json_extract(receipt,'$.status')='gatekeeper_refused' DESC, seq DESC LIMIT 1`, app, shop, version, version).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return parseReceipt(data, app, shop, version)
}

func parseReceipt(data string, app, shop, version string) (*Receipt, error) {
	var r Receipt
	if json.Unmarshal([]byte(data), &r) != nil || !r.valid() || app != r.App || shop != r.Shop || (version != "" && version != r.Version) {
		return nil, errors.New("inconsistent local package report")
	}
	return &r, nil
}
