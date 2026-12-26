// Package probes embeds the same observations that the managed driver bundles.
package probes

import _ "embed"

// Axe is a self-contained CommonJS module for the browser worker.
//
//go:embed axe.cjs
var Axe string
