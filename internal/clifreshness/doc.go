// Package clifreshness keeps a development checkout's root CLI aligned with
// the exact compiler inputs used by governed builds. It uses buildinfo's
// canonical source fingerprint and the local image's .fp receipt, so command
// contracts and lifecycle implementation changes follow the same freshness
// rule. Managed runtime images remain owned by root activation.
package clifreshness
