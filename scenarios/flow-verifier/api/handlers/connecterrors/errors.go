// Package connecterrors owns transport-boundary error mapping and reporting.
package connecterrors

import (
	"log"

	"connectrpc.com/connect"
)

// Map maps a domain error to its Connect representation and reports internal
// failures once at the handler boundary. Domain packages retain ownership of
// the mapping rules; this helper owns the repeated transport decision.
func Map(err error, mapError func(error) error, logger *log.Logger, context string) error {
	mapped := mapError(err)
	if err != nil && connect.CodeOf(mapped) == connect.CodeInternal && logger != nil {
		logger.Printf("%s: %v", context, err)
	}
	return mapped
}
