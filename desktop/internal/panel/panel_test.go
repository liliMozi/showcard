package panel

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/settings"
)

func TestNativePanelHeadlessInteractions(t *testing.T) {
	dir := t.TempDir()
	cards, _ := card.Open(filepath.Join(dir, "cards.json"))
	recipes, _ := recipe.Open(filepath.Join(dir, "recipes.json"))
	sets, _ := settings.Open(filepath.Join(dir, "settings.json"))

	detachedID := ""
	p := New(Backend{
		Cards:      cards,
		Recipes:    recipes,
		Settings:   sets,
		HostsEnv:   hosts.Env{HomeDir: t.TempDir(), DataDir: dir, ExePath: "/bin/showcard-desktop"},
		DaemonPort: func() int { return 48000 },
		OpenDetach: func(id string) {
			detachedID = id
			_, _ = cards.Detach(id)
			pRefresh(cards)
		},
	}, TabCards)

	if brandMarkImage() == nil {
		t.Fatalf("expected embedded brand_mark.png to decode")
	}
	for _, r := range recipes.Catalog() {
		if recipeArtworkImage(r.ID) == nil {
			t.Fatalf("expected embedded recipe artwork for %s", r.ID)
		}
	}

	tester := ui.NewTester(p.View, 980, 660)

	// 1. Mint a sample card from the empty state
	if err := tester.Click("铸一张示例卡片"); err != nil {
		t.Fatalf("click sample card: %v", err)
	}
	if len(cards.List()) != 1 {
		t.Fatalf("expected 1 card minted, got %d", len(cards.List()))
	}

	// 2. Click Detach button on the newly minted card
	if err := tester.Click("拆出窗口"); err != nil {
		t.Fatalf("click detach: %v", err)
	}
	if detachedID == "" {
		t.Fatalf("expected OpenDetach callback to fire")
	}

	// 3. Navigate to Recipe Store tab and install a recipe
	if err := tester.Click("配方商店"); err != nil {
		t.Fatalf("click store tab: %v", err)
	}
	if p.activeTab.Peek() != TabStore {
		t.Fatalf("expected activeTab=%q, got %q", TabStore, p.activeTab.Peek())
	}
	// Filter to Dev Tools so uninstalled recipes are visible at the top of the scroll viewport
	if err := tester.Click("开发工具"); err != nil {
		t.Fatalf("click dev category: %v", err)
	}
	beforeInstalled := len(recipes.Installed())
	if err := tester.Click("安装"); err != nil {
		t.Fatalf("click install recipe: %v", err)
	}
	if len(recipes.Installed()) != beforeInstalled+1 {
		t.Fatalf("expected installed count %d, got %d", beforeInstalled+1, len(recipes.Installed()))
	}

	// 4. Navigate to Agents tab
	if err := tester.Click("连接助手"); err != nil {
		t.Fatalf("click agents tab: %v", err)
	}
	if p.activeTab.Peek() != TabAgents {
		t.Fatalf("expected activeTab=%q, got %q", TabAgents, p.activeTab.Peek())
	}

	// 5. Open Settings overlay and switch to midnight theme
	if err := tester.Click("设置"); err != nil {
		t.Fatalf("click settings: %v", err)
	}
	if !p.showSettings.Peek() {
		t.Fatalf("expected settings overlay open")
	}
	if err := tester.Click("青夜"); err != nil {
		t.Fatalf("click midnight theme: %v", err)
	}
	if sets.Get().Theme != settings.ThemeMidnight {
		t.Fatalf("expected midnight theme persisted, got %q", sets.Get().Theme)
	}
}

func pRefresh(_ *card.Store) {}
