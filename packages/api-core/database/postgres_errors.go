package database

import "errors"

// postgresErrorFields is the small driver-neutral portion of a PostgreSQL
// server error needed by callers that map one named constraint to a domain
// conflict. Keeping the protocol inspection here prevents scenario code from
// importing a concrete database driver just to inspect persistence errors.
type postgresErrorFields interface {
	SQLState() string
	Get(byte) string
}

// IsPostgresConstraintViolation reports whether err, including a wrapped
// error, is a PostgreSQL error with the requested SQLSTATE and constraint.
func IsPostgresConstraintViolation(err error, sqlState, constraint string) bool {
	var fields postgresErrorFields
	return errors.As(err, &fields) && fields.SQLState() == sqlState && fields.Get('n') == constraint
}
