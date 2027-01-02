// Package fetch acquires and verifies model and adapter artifacts under the
// managed root. Catalogs own the lifecycle and durable installation receipt.
// Downloads, snapshots, local references and readback share the artifact and
// checksum checks. Untrusted image URLs use a separate public-only transport.
package fetch
