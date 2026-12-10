package webui

import "embed"

// FS holds the bundled WebView frontend (dist/*) and illustrated assets (assets/*).
//
//go:embed dist/* assets/* assets/recipe_icons/* assets/agent_avatars/*
var FS embed.FS
