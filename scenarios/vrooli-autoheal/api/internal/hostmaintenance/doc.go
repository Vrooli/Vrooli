// Package hostmaintenance observes unreclaimable kernel memory (Linux slab)
// and asks the operator what to do when it stops clearing on its own.
//
// The package is deliberately split in two. Evaluate is a pure reading of one
// memory snapshot against a persisted per-boot baseline; it classifies a large
// but flat slab as maintenance_required because nothing running on the host can
// release it, and a fast-growing slab as critical. Service turns that verdict
// into one durable operator decision per (fingerprint, boot id, generation) and
// records the operator's answer as either a grant for a later executor or a
// suppression of the ask.
//
// It never reboots, never calls the privilege broker, and never shells out. A
// grant is only an authorisation shaped for a later executor, which must
// re-validate the same boot, fingerprint, generation and expiry before acting.
package hostmaintenance
