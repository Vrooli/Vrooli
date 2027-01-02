// Package clifreshness keeps a development checkout's root CLI aligned with
// the exact compiler inputs used by governed builds. It uses buildinfo's
// versioned compiler-context receipt, so command contracts and lifecycle
// implementation changes follow the same freshness rule. The legacy .fp
// source digest remains for older readers and bundle compatibility. Managed
// runtime images remain owned by root activation.
package clifreshness
