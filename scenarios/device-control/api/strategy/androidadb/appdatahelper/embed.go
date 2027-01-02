// Package appdatahelper embeds the pinned, source-built Android SQLite helper
// dex executed inside an application's own sandbox through run-as and
// app_process.
//
// The SQL source of record is SqliteHelper.java beside classes.dex. Rebuild the
// dex with ./build.sh (JDK javac + Android SDK build-tools d8), then update
// DexSHA256 and run the package tests. The adapter verifies the embedded digest
// before staging the helper on a device, so an unreviewed replacement fails
// closed.
package appdatahelper

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
)

// Dex is the compiled Android dex executed on the device.
//
//go:embed classes.dex
var Dex []byte

// DexSHA256 is the reviewed SHA-256 digest pin of Dex.
const DexSHA256 = "518355f558a84a377cf1a5788314f922ab103e7c26a34ea4979d08eb633ef247"

// Digest returns the SHA-256 hex digest of the embedded dex.
func Digest() string {
	sum := sha256.Sum256(Dex)
	return hex.EncodeToString(sum[:])
}
