// Package migrations embeds the goose SQL files so tests can apply exactly the
// same migrations the goose command line applies, without depending on the
// working directory.
package migrations

import "embed"

// FS holds every migration file in this directory.
//
//go:embed *.sql
var FS embed.FS
