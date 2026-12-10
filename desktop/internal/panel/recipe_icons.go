package panel

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed brand_mark.png
var brandMarkPNG []byte

//go:embed recipe_icons/*.png
var recipeIconsFS embed.FS

var (
	brandMarkOnce sync.Once
	brandMarkImg  ui.ImageSource

	recipeImgOnce sync.Once
	recipeImgMap  map[string]ui.ImageSource
)

func brandMarkImage() ui.ImageSource {
	brandMarkOnce.Do(func() {
		if len(brandMarkPNG) == 0 {
			return
		}
		if img, err := ui.DecodeImage(brandMarkPNG); err == nil {
			brandMarkImg = img
		}
	})
	return brandMarkImg
}

func recipeArtworkImage(recipeID string) ui.ImageSource {
	recipeImgOnce.Do(func() {
		recipeImgMap = map[string]ui.ImageSource{}
		entries, err := recipeIconsFS.ReadDir("recipe_icons")
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if len(name) <= 4 || name[len(name)-4:] != ".png" {
				continue
			}
			data, err := recipeIconsFS.ReadFile("recipe_icons/" + name)
			if err != nil || len(data) == 0 {
				continue
			}
			if img, err := ui.DecodeImage(data); err == nil {
				recipeImgMap[name[:len(name)-4]] = img
			}
		}
	})
	return recipeImgMap[recipeID]
}
