// Package migrations embeds round-service's SQL migrations, which the service
// applies to the rounds schema when it starts.
package migrations

import "embed"

// Files holds the NNNN_name.up.sql files.
//
//go:embed *.up.sql
var Files embed.FS
