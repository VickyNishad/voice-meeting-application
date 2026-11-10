// Package migrations embeds the versioned SQL schema migrations so the binary
// can apply them without access to the source tree.
package migrations

import "embed"

// FS contains every *.up.sql / *.down.sql migration file.
//
//go:embed *.sql
var FS embed.FS
