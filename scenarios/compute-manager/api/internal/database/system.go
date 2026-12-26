package database

import _ "embed"

//go:embed system.sql
var systemSchemaSQL string

// SystemSchema returns the cross-cutting SQL that doesn't belong to any
// one domain, such as views across domains.
//
// This app is on SQLite and needs none, so system.sql is empty and EnsureSchemas
// skips it.
//
// Tables owned by a single domain do NOT belong here. They live in
// internal/<dom>/schema.sql. If you find yourself adding a CREATE TABLE
// here, ask whether you actually want a `system` domain instead.
func SystemSchema() string { return systemSchemaSQL }
