package wininstaller

import "embed"

// Assets embeds the single-card installer HTML, CSS, subsetted wordmark font,
// paper textures, brand mark, and illustration assets.
//
//go:embed all:assets
var Assets embed.FS
