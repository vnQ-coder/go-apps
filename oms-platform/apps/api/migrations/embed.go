// Package migrations embeds the SQL migration files into the binary so the
// service is self-contained: no migrations/ directory has to ship alongside the
// executable, and a wrong working directory can't silently skip migrations.
package migrations

import "embed"

// FS holds every .sql migration, applied in lexical order by the migrator.
//
//go:embed *.sql
var FS embed.FS
