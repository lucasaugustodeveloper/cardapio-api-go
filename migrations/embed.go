package migrations

import "embed"

// Files contains versioned SQL migration files shipped with the API binary.
//
//go:embed *
var Files embed.FS
