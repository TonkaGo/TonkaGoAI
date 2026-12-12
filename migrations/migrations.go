package migrations

import "embed"

// FS carries the bundle migrations (goose format). The core applies
// them after its own set, sharing the version space.
//
//go:embed *.sql
var FS embed.FS