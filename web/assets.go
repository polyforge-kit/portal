package webassets

import "embed"

// Files contains the dependency-free dashboard served by the Gateway.
//
//go:embed index.html app.js styles.css
var Files embed.FS
