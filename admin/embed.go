package admin

import (
	"embed"
)

// Files embeds the admin templates and static assets.
//
//go:embed templates static
var Files embed.FS
