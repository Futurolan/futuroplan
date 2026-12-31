// Package migrations holds the versioned database schema.
//
// A migration that has been delivered must never change: add a new file.
package migrations

import "embed"

// FS contains the files, named NNNN_description.sql, numbered from 0001
// without gaps.
//
//go:embed *.sql
var FS embed.FS
