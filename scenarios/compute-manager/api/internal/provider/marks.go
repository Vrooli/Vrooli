package provider

import (
	"errors"
	"fmt"
	"strconv"
)

// The mark a server carries at its provider. Names there are visible outside
// this computer, so the owner and the request appear only inside the binding.
const (
	MarkManaged = "vrooli-managed"
	MarkIntent  = "vrooli-intent-id"
	MarkBinding = "vrooli-binding"
	managedBy   = "compute-manager"
)

// ErrStillAttached means a disk or address is in use by a server, so ending it
// now would break that server.
var ErrStillAttached = errors.New("provider resource is still attached to a server")

// Marks are the labels for one new server. A spec with no recorded intent gets
// none, so nothing can later be taken for a rental this app wrote down.
func Marks(tags map[string]string) map[string]string {
	id := tags[MarkIntent]
	if id == "" {
		return nil
	}
	return map[string]string{MarkManaged: managedBy, MarkIntent: id, MarkBinding: RentalBinding(id, tags["vrooli-tenant"], tags["vrooli-request"])}
}

// MarkOf reads the binding back from a server's labels.
func MarkOf(tags map[string]string) (string, error) {
	if tags[MarkManaged] != managedBy || tags[MarkBinding] == "" {
		return "", ErrNotOurs
	}
	return tags[MarkBinding], nil
}

// Foreign lists the servers in reach of a key that carry no mark of ours.
func Foreign(servers []Instance) []Resource {
	var out []Resource
	for _, server := range servers {
		if server.Tags[MarkManaged] != managedBy {
			out = append(out, Resource{Kind: ResourceServer, ID: server.ID})
		}
	}
	return out
}

// NumericID accepts only a canonical positive number, so no caller can steer a
// delete to another path.
func NumericID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 63)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == id
}

// Ended is the outcome of asking a provider to delete something. A resource
// that went between the look and the delete is what was asked for.
func Ended(err error) error {
	if errors.Is(err, ErrInstanceNotFound) {
		return nil
	}
	return err
}

// GoneFrom turns the answer to an exact read into the answer to "is it gone".
// Only the provider saying it has no such thing counts.
func GoneFrom(r Resource, readErr error) error {
	if errors.Is(readErr, ErrInstanceNotFound) {
		return nil
	}
	if readErr == nil {
		return fmt.Errorf("%s %s is still at the provider", r.Kind, r.ID)
	}
	return readErr
}
