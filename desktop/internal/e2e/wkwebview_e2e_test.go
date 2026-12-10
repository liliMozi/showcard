//go:build darwin && !ios

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/webui"
)

func TestMain(m *testing.M) {
	if os.Getenv("SHOWCARD_WKWEBVIEW_E2E") != "1" {
		os.Exit(0)
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyProhibited)
	mygo.App.OnWindowAllClosed(func() {})
	code := 1
	mygo.App.WhenReady(func() {
		go func() {
			code = m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func evalJSON[T any](t *testing.T, w *mygo.Window, expr string) T {
	t.Helper()
	raw, err := w.Page().Eval(expr)
	if err != nil {
		t.Fatalf("eval failed: %v\nexpr: %s", err, expr)
	}
	s, ok := raw.(string)
	if !ok {
		b, _ := json.Marshal(raw)
		s = string(b)
	}
	var out T
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatalf("unmarshal eval result %q: %v", s, err)
	}
	return out
}

func waitEvalTrue(t *testing.T, w *mygo.Window, expr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		v, err := w.Page().Eval(expr)
		if err == nil {
			if b, ok := v.(bool); ok && b {
				return
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", expr)
}

func saveSnap(t *testing.T, w *mygo.Window, name string) ([]byte, image.Image) {
	t.Helper()
	data, err := w.CapturePage()
	if err != nil {
		t.Fatalf("CapturePage(%s): %v", name, err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode PNG(%s): %v", name, err)
	}
	if dir := os.Getenv("SHOWCARD_WKWEBVIEW_SNAP_DIR"); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
		dst := filepath.Join(dir, name)
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		t.Logf("wrote %s (%dx%d)", dst, img.Bounds().Dx(), img.Bounds().Dy())
	}
	return data, img
}

func countDifferingPixels(a, b image.Image) int {
	ba, bb := a.Bounds(), b.Bounds()
	w := min(ba.Dx(), bb.Dx())
	h := min(ba.Dy(), bb.Dy())
	diff := 0
	for y := 0; y < h; y += 2 {
		for x := 0; x < w; x += 2 {
			r1, g1, b1, _ := a.At(ba.Min.X+x, ba.Min.Y+y).RGBA()
			r2, g2, b2, _ := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if absDiff(r1, r2) > 1200 || absDiff(g1, g2) > 1200 || absDiff(b1, b2) > 1200 {
				diff++
			}
		}
	}
	return diff
}

func absDiff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func isBlankImage(img image.Image) bool {
	b := img.Bounds()
	if b.Dx() < 10 || b.Dy() < 10 {
		return true
	}
	r0, g0, b0, a0 := img.At(b.Min.X+10, b.Min.Y+10).RGBA()
	for y := b.Min.Y; y < b.Max.Y; y += 17 {
		for x := b.Min.X; x < b.Max.X; x += 17 {
			r, g, bl, a := img.At(x, y).RGBA()
			if r != r0 || g != g0 || bl != b0 || a != a0 {
				return false
			}
		}
	}
	return true
}

func TestOffscreenWKWebViewDragAndSelection(t *testing.T) {
	tmp := t.TempDir()
	cards, err := card.Open(filepath.Join(tmp, "cards.json"))
	if err != nil {
		t.Fatalf("open cards: %v", err)
	}
	brd, err := board.Open(filepath.Join(tmp, "board.json"))
	if err != nil {
		t.Fatalf("open board: %v", err)
	}
	recipes, err := recipe.Open(filepath.Join(tmp, "recipes.json"))
	if err != nil {
		t.Fatalf("open recipes: %v", err)
	}
	sets, err := settings.Open(filepath.Join(tmp, "settings.json"))
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}

	c1, err := cards.Mint(card.MintInput{
		Title: "卡片甲 · 左侧测试",
		HTML:  `<!doctype html><html><body style="margin:0;padding:20px;background:#FCFAF5;font-family:-apple-system,sans-serif;color:#3B3D3F"><h2 style="margin:0 0 8px;color:#537D96">卡片甲</h2><p>这是左侧的展示卡片，拖动顶部标题栏应实时跟手。</p></body></html>`,
	})
	if err != nil {
		t.Fatalf("mint c1: %v", err)
	}
	c2, err := cards.Mint(card.MintInput{
		Title: "卡片乙 · 右侧避让",
		HTML:  `<!doctype html><html><body style="margin:0;padding:20px;background:#F4F0EA;font-family:-apple-system,sans-serif;color:#3B3D3F"><h2 style="margin:0 0 8px;color:#3F7D58">卡片乙</h2><p>当卡片甲拖过来时，右侧卡片应向左避让让出空位。</p></body></html>`,
	})
	if err != nil {
		t.Fatalf("mint c2: %v", err)
	}
	if _, err := cards.Mint(card.MintInput{
		Title: "卡片丙 · 收藏备用",
		HTML:  `<!doctype html><html><body style="margin:0;padding:20px;background:#FCFAF5;font-family:-apple-system,sans-serif;color:#3B3D3F"><h2>卡片丙</h2><p>收藏陈列测试卡。</p></body></html>`,
	}); err != nil {
		t.Fatalf("mint c3: %v", err)
	}

	if _, _, err := brd.CreatePage("第 2 页"); err != nil {
		t.Fatalf("create page: %v", err)
	}
	if _, err := brd.SetActivePage("home"); err != nil {
		t.Fatalf("set active home: %v", err)
	}
	if _, err := brd.AddCardToPage("home", c1.ID); err != nil {
		t.Fatalf("add c1: %v", err)
	}
	if _, err := brd.AddCardToPage("home", c2.ID); err != nil {
		t.Fatalf("add c2: %v", err)
	}

	srv, err := server.Start(server.Options{
		DataDir:    tmp,
		Mode:       "gui",
		Cards:      cards,
		Board:      brd,
		Recipes:    recipes,
		Settings:   sets,
		HostsEnv:   hosts.Env{HomeDir: tmp, DataDir: tmp},
		UIFS:       webui.FS,
		SystemDark: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	pageURL := srv.UIURL("/ui/board.html") + "?theme=warm-paper"

	// Start with Hidden: true; if macOS throttles rAF or returns blank snapshot on Hidden,
	// fall back to off-monitor ShowInactive() (zero focus theft, off-screen).
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:  "Showcard Offscreen E2E",
		URL:    pageURL,
		Width:  1000,
		Height: 680,
		Hidden: true,
		Page:   mygo.PageOptions{DevTools: mygo.DevToolsDisabled},
	})
	w.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) {
		if !e.Editable {
			e.PreventDefault()
		}
	})
	defer w.Destroy()

	waitEvalTrue(t, w, `document.querySelectorAll('.cb-card-shell[data-card-id]').length === 2`, 8*time.Second)

	// Verify rAF runs and CapturePage produces non-blank pixels.
	rafRan := false
	if v, err := w.Page().Eval(`new Promise(r => { let ok = false; requestAnimationFrame(() => { ok = true; r(true); }); setTimeout(() => { if (!ok) r(false); }, 300); })`); err == nil {
		if b, ok := v.(bool); ok {
			rafRan = b
		}
	}
	_, probeImg := saveSnap(t, w, "wk_00_probe.png")
	if !rafRan || isBlankImage(probeImg) {
		t.Logf("Hidden window rAF=%v blank=%v; moving off-monitor with ShowInactive()", rafRan, isBlankImage(probeImg))
		w.SetPosition(-4000, -4000)
		w.ShowInactive()
		time.Sleep(250 * time.Millisecond)
	}

	// 1. Verify text selection lockdown + Edge-to-Edge Chalkboard card geometry in real WKWebView.
	type selAndEdgeReport struct {
		BodyUserSelect  string  `json:"bodyUserSelect"`
		DotUserSelect   string  `json:"dotUserSelect"`
		GrabUserSelect  string  `json:"grabUserSelect"`
		SelectedAfter   string  `json:"selectedAfter"`
		HeadPosition    string  `json:"headPosition"`
		HeadBorderBot   string  `json:"headBorderBot"`
		BodyTopDelta    float64 `json:"bodyTopDelta"`
		BodyHeightDelta float64 `json:"bodyHeightDelta"`
		BodyWidthDelta  float64 `json:"bodyWidthDelta"`
	}
	sel := evalJSON[selAndEdgeReport](t, w, `(() => {
		const bodyUS = getComputedStyle(document.body).webkitUserSelect || getComputedStyle(document.body).userSelect;
		const dot = document.querySelector('.page-dot');
		const shell = document.querySelector('.cb-card-shell[data-card-id]');
		const head = shell ? shell.querySelector('.cb-card-head') : null;
		const grab = shell ? shell.querySelector('.cb-grabber-hit') : null;
		const body = shell ? shell.querySelector('.cb-card-body') : null;
		const dotUS = dot ? (getComputedStyle(dot).webkitUserSelect || getComputedStyle(dot).userSelect) : '';
		const grabUS = grab ? (getComputedStyle(grab).webkitUserSelect || getComputedStyle(grab).userSelect) : '';
		if (dot) {
			const range = document.createRange();
			range.selectNodeContents(dot);
			const s = window.getSelection();
			s?.removeAllRanges();
			const ev = new Event('selectstart', { bubbles: true, cancelable: true });
			const allowed = dot.dispatchEvent(ev);
			if (allowed) s?.addRange(range);
		}
		const sr = shell.getBoundingClientRect();
		const br = body.getBoundingClientRect();
		const hs = getComputedStyle(head);
		return JSON.stringify({
			bodyUserSelect: bodyUS,
			dotUserSelect: dotUS,
			grabUserSelect: grabUS,
			selectedAfter: window.getSelection()?.toString() || '',
			headPosition: hs.position,
			headBorderBot: hs.borderBottomWidth,
			bodyTopDelta: Math.abs(br.top - sr.top),
			bodyHeightDelta: Math.abs(br.height - sr.height),
			bodyWidthDelta: Math.abs(br.width - sr.width),
		});
	})()`)
	if sel.BodyUserSelect != "none" || sel.DotUserSelect != "none" || sel.GrabUserSelect != "none" {
		t.Fatalf("expected webkitUserSelect='none' across chrome, got %+v", sel)
	}
	if sel.SelectedAfter != "" {
		t.Fatalf("expected empty selection after selectstart on chrome, got %q", sel.SelectedAfter)
	}
	if sel.HeadPosition != "absolute" || sel.HeadBorderBot != "0px" || sel.BodyTopDelta > 2.5 || sel.BodyHeightDelta > 2.5 || sel.BodyWidthDelta > 2.5 {
		t.Fatalf("expected edge-to-edge Chalkboard card body & transparent overlay head, got %+v", sel)
	}

	// 1b. Verify custom Hana context menu opens on right-click (and closes on Escape).
	type menuReport struct {
		Open      bool     `json:"open"`
		ItemCount int      `json:"itemCount"`
		Labels    []string `json:"labels"`
	}
	menu := evalJSON[menuReport](t, w, `(() => new Promise((resolve) => {
		const grab = document.querySelector('.cb-grabber-hit');
		const r = grab.getBoundingClientRect();
		grab.dispatchEvent(new MouseEvent('contextmenu', {
			bubbles: true, cancelable: true, button: 2,
			clientX: r.left + r.width / 2, clientY: r.top + 10,
		}));
		setTimeout(() => {
			const m = document.querySelector('.hana-menu');
			const items = m ? Array.from(m.querySelectorAll('.hana-menu-item')).map(el => el.textContent.trim()) : [];
			resolve(JSON.stringify({ open: Boolean(m), itemCount: items.length, labels: items }));
		}, 120);
	}))()`)
	t.Logf("Custom Hana context menu report: %+v", menu)
	if !menu.Open || menu.ItemCount < 4 {
		t.Fatalf("expected custom .hana-menu with >=4 items, got %+v", menu)
	}
	_, _ = saveSnap(t, w, "wk_06_edge_to_edge_and_context_menu.png")
	_, _ = w.Page().Eval(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))`)
	time.Sleep(80 * time.Millisecond)

	// 2. Capture initial 2-column Chalkboard state.
	_, imgInitial := saveSnap(t, w, "wk_01_initial.png")
	if isBlankImage(imgInitial) {
		t.Fatalf("wk_01_initial.png is blank")
	}

	// 2b. Multi-drag regression on the SAME Card A DOM node:
	// Drag #1 (returns to origin via WAAPI) -> wait finish -> Drag #2 (must move visibly, NOT frozen by fill:forwards!)
	// -> Drag #3 (grabbed 80ms mid-return, held past old return duration -> must NOT be wiped out by stale onfinish!).
	type multiDragReport struct {
		InitLeft      float64 `json:"initLeft"`
		Drag2MidLeft  float64 `json:"drag2MidLeft"`
		Drag2Lifted   string  `json:"drag2Lifted"`
		Drag2AnimCnt  int     `json:"drag2AnimCnt"`
	}
	drag2 := evalJSON[multiDragReport](t, w, `(() => new Promise((resolve) => {
		const a = document.querySelectorAll('.cb-card-shell[data-card-id]')[0];
		const headA = a.querySelector('.cb-grabber-hit');
		const r0 = a.getBoundingClientRect();
		const hA = headA.getBoundingClientRect();
		const sx = hA.left + hA.width / 2, sy = hA.top + 10;

		// Drag #1: small drag within own slot -> release -> returnLiftToOrigin
		headA.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 1, pointerId: 11, clientX: sx, clientY: sy }));
		for (let i = 1; i <= 5; i++) {
			window.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, cancelable: true, pointerType: 'mouse', buttons: 1, pointerId: 11, clientX: sx + 14 * i, clientY: sy + 20 * i }));
		}
		window.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 0, pointerId: 11, clientX: sx + 70, clientY: sy + 100 }));

		// Wait for Drag #1 return animation to complete (~520ms)
		setTimeout(() => {
			const hA2 = headA.getBoundingClientRect();
			const sx2 = hA2.left + hA2.width / 2, sy2 = hA2.top + 10;
			headA.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 1, pointerId: 12, clientX: sx2, clientY: sy2 }));
			for (let i = 1; i <= 8; i++) {
				window.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, cancelable: true, pointerType: 'mouse', buttons: 1, pointerId: 12, clientX: sx2 + 25 * i, clientY: sy2 + 12 * i }));
			}
			window.__e2eDrag2 = { tx: sx2 + 200, ty: sy2 + 96 };
			setTimeout(() => {
				const rMid2 = a.getBoundingClientRect();
				resolve(JSON.stringify({
					initLeft: r0.left,
					drag2MidLeft: rMid2.left,
					drag2Lifted: a.getAttribute('data-lifted') || '',
					drag2AnimCnt: typeof a.getAnimations === 'function' ? a.getAnimations().length : -1,
				}));
			}, 160);
		}, 560);
	}))()`)
	t.Logf("Chalkboard 2nd-drag report: %+v", drag2)
	if drag2.Drag2Lifted != "true" || drag2.Drag2MidLeft-drag2.InitLeft < 150 {
		t.Fatalf("2nd drag after returnLiftToOrigin failed to move visually: %+v", drag2)
	}
	_, imgSecondMid := saveSnap(t, w, "wk_01b_second_drag_mid.png")
	diff2 := countDifferingPixels(imgInitial, imgSecondMid)
	t.Logf("Pixel diff (initial vs 2nd mid-drag): %d sampled pixels changed", diff2)
	if diff2 < 500 {
		t.Fatalf("2nd drag WKWebView pixels barely changed mid-drag (%d)", diff2)
	}

	// Drag #3: release Drag #2 (starts return animation), wait only 80ms (MID-RETURN!),
	// grab again and hold for 480ms (past when Drag #2's return animation would finish).
	type drag3Report struct {
		InitLeft     float64 `json:"initLeft"`
		Drag3MidLeft float64 `json:"drag3MidLeft"`
		Drag3Lifted  string  `json:"drag3Lifted"`
	}
	drag3 := evalJSON[drag3Report](t, w, `(() => new Promise((resolve) => {
		const a = document.querySelectorAll('.cb-card-shell[data-card-id]')[0];
		const headA = a.querySelector('.cb-grabber-hit');
		const d2 = window.__e2eDrag2;
		window.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 0, pointerId: 12, clientX: d2.tx, clientY: d2.ty }));

		setTimeout(() => {
			// Grab mid-return!
			const hA3 = headA.getBoundingClientRect();
			const sx3 = hA3.left + hA3.width / 2, sy3 = hA3.top + 10;
			headA.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 1, pointerId: 13, clientX: sx3, clientY: sy3 }));
			for (let i = 1; i <= 8; i++) {
				window.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, cancelable: true, pointerType: 'mouse', buttons: 1, pointerId: 13, clientX: sx3 + 22 * i, clientY: sy3 + 10 * i }));
			}
			setTimeout(() => {
				const rMid3 = a.getBoundingClientRect();
				const lifted = a.getAttribute('data-lifted') || '';
				window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
				resolve(JSON.stringify({
					initLeft: 10,
					drag3MidLeft: rMid3.left,
					drag3Lifted: lifted,
				}));
			}, 480);
		}, 80);
	}))()`)
	t.Logf("Chalkboard 3rd-drag (mid-return re-grab) report: %+v", drag3)
	if drag3.Drag3Lifted != "true" || drag3.Drag3MidLeft-drag3.InitLeft < 130 {
		t.Fatalf("3rd drag (mid-return re-grab) failed: %+v", drag3)
	}
	time.Sleep(550 * time.Millisecond)

	// 3. Chalkboard MID-DRAG (HOLD without releasing!) and verify real WKWebView movement + sibling dodge.
	type midDragReport struct {
		CardAInitLeft float64 `json:"cardAInitLeft"`
		CardAMidLeft  float64 `json:"cardAMidLeft"`
		CardALifted   string  `json:"cardALifted"`
		CardBInitLeft float64 `json:"cardBInitLeft"`
		CardBMidLeft  float64 `json:"cardBMidLeft"`
		CardBTrans    string  `json:"cardBTrans"`
		OrderBefore   []string `json:"orderBefore"`
	}
	mid := evalJSON[midDragReport](t, w, `(() => new Promise((resolve) => {
		const shells = Array.from(document.querySelectorAll('.cb-card-shell[data-card-id]'));
		const a = shells[0], b = shells[1];
		const headA = a.querySelector('.cb-grabber-hit');
		const rA0 = a.getBoundingClientRect();
		const rB0 = b.getBoundingClientRect();
		const childB = b.closest('[data-layout-panel-child-id]');
		const hA = headA.getBoundingClientRect();
		const sx = hA.left + hA.width / 2, sy = hA.top + 10;
		const tx = rB0.left + rB0.width * 0.82, ty = rB0.top + 95;
		window.__e2eDrag = { tx, ty, headA, aId: a.dataset.cardId, bId: b.dataset.cardId };

		headA.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0, buttons: 1, pointerId: 1, clientX: sx, clientY: sy }));
		const steps = 10;
		for (let i = 1; i <= steps; i++) {
			const cx = sx + ((tx - sx) * i) / steps;
			const cy = sy + ((ty - sy) * i) / steps;
			window.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, cancelable: true, buttons: 1, pointerId: 1, clientX: cx, clientY: cy }));
		}
		setTimeout(() => {
			const rA1 = a.getBoundingClientRect();
			const rB1 = b.getBoundingClientRect();
			resolve(JSON.stringify({
				cardAInitLeft: rA0.left,
				cardAMidLeft: rA1.left,
				cardALifted: a.getAttribute('data-lifted') || '',
				cardBInitLeft: rB0.left,
				cardBMidLeft: rB1.left,
				cardBTrans: childB ? childB.style.transform : '',
				orderBefore: shells.map(el => el.dataset.cardId),
			}));
		}, 180);
	}))()`)

	t.Logf("Chalkboard mid-drag report: %+v", mid)
	if mid.CardALifted != "true" {
		t.Fatalf("Card A was not lifted mid-drag: %+v", mid)
	}
	if mid.CardAMidLeft-mid.CardAInitLeft < 200 {
		t.Fatalf("Card A did not visually move mid-drag: init=%.1f mid=%.1f", mid.CardAInitLeft, mid.CardAMidLeft)
	}
	if mid.CardBTrans == "" || mid.CardBInitLeft-mid.CardBMidLeft < 50 {
		t.Fatalf("Sibling Card B did not dodge leftward mid-drag: init=%.1f mid=%.1f transform=%q", mid.CardBInitLeft, mid.CardBMidLeft, mid.CardBTrans)
	}

	_, imgMid := saveSnap(t, w, "wk_02_chalkboard_mid_drag.png")
	diffPx := countDifferingPixels(imgInitial, imgMid)
	t.Logf("Pixel diff (initial vs mid-drag): %d sampled pixels changed", diffPx)
	if diffPx < 500 {
		t.Fatalf("WKWebView rendered pixels barely changed mid-drag (%d pixels)", diffPx)
	}

	// 4. Release pointerup and verify cards swapped order.
	_, err = w.Page().Eval(`(() => {
		const d = window.__e2eDrag;
		window.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, cancelable: true, button: 0, buttons: 0, pointerId: 1, clientX: d.tx, clientY: d.ty }));
		return true;
	})()`)
	if err != nil {
		t.Fatalf("pointerup eval: %v", err)
	}
	waitEvalTrue(t, w, `(() => {
		const shells = Array.from(document.querySelectorAll('.cb-card-shell[data-card-id]'));
		return shells.length === 2 && shells[0].dataset.cardId === window.__e2eDrag.bId && shells[1].dataset.cardId === window.__e2eDrag.aId;
	})()`, 4*time.Second)
	time.Sleep(450 * time.Millisecond)
	saveSnap(t, w, "wk_03_chalkboard_after_drop.png")

	// 5. Switch to Collection view, first do a no-target drag + return (verifying 2nd drag is NOT frozen),
	// then drag onto Card 2 and verify mid-drag lifting follows pointer & groups into messy-stack pile!
	_, err = w.Page().Eval(`document.getElementById('btn-collection').click()`)
	if err != nil {
		t.Fatalf("click collection: %v", err)
	}
	waitEvalTrue(t, w, `document.querySelectorAll('.card-tile-wrap[data-card-id]').length >= 2`, 4*time.Second)
	time.Sleep(150 * time.Millisecond)

	// Collection Drag #1: drag into empty space -> release -> wait for 240ms return animation to finish.
	_, err = w.Page().Eval(`(() => new Promise((resolve) => {
		const w0 = document.querySelectorAll('.card-tile-wrap[data-card-id]')[0];
		const r0 = w0.querySelector('.card-tile').getBoundingClientRect();
		const sx = r0.left + r0.width / 2, sy = r0.top + r0.height / 2;
		w0.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 1, pointerId: 21, clientX: sx, clientY: sy }));
		for (let i = 1; i <= 6; i++) {
			window.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, cancelable: true, pointerType: 'mouse', buttons: 1, pointerId: 21, clientX: sx, clientY: sy + 42 * i }));
		}
		window.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, buttons: 0, pointerId: 21, clientX: sx, clientY: sy + 252 }));
		setTimeout(() => resolve(true), 340);
	}))()`)
	if err != nil {
		t.Fatalf("collection 1st drag-return eval: %v", err)
	}

	type colMidReport struct {
		TileInitLeft   float64 `json:"tileInitLeft"`
		TileMidLeft    float64 `json:"tileMidLeft"`
		TileLifted     string  `json:"tileLifted"`
		TargetHasHover bool    `json:"targetHasHover"`
	}
	colMid := evalJSON[colMidReport](t, w, `(() => new Promise((resolve) => {
		const wraps = Array.from(document.querySelectorAll('.card-tile-wrap[data-card-id]'));
		const w0 = wraps[0], w1 = wraps[1];
		const tile0 = w0.querySelector('.card-tile');
		const r0 = tile0.getBoundingClientRect();
		const r1 = w1.getBoundingClientRect();
		const sx = r0.left + r0.width / 2, sy = r0.top + r0.height / 2;
		const tx = r1.left + r1.width / 2, ty = r1.top + r1.height / 2;
		window.__e2eColDrag = { tx, ty };

		w0.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0, buttons: 1, pointerId: 2, clientX: sx, clientY: sy }));
		for (let i = 1; i <= 8; i++) {
			const cx = sx + ((tx - sx) * i) / 8;
			const cy = sy + ((ty - sy) * i) / 8;
			window.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, cancelable: true, buttons: 1, pointerId: 2, clientX: cx, clientY: cy }));
		}
		setTimeout(() => {
			const r0Now = tile0.getBoundingClientRect();
			resolve(JSON.stringify({
				tileInitLeft: r0.left,
				tileMidLeft: r0Now.left,
				tileLifted: tile0.getAttribute('data-collection-lifted') || '',
				targetHasHover: w1.classList.contains('is-drop-target'),
			}));
		}, 120);
	}))()`)

	t.Logf("Collection mid-drag report: %+v", colMid)
	if colMid.TileLifted != "true" || colMid.TileMidLeft-colMid.TileInitLeft < 100 || !colMid.TargetHasHover {
		t.Fatalf("Collection card did not lift/follow/highlight mid-drag: %+v", colMid)
	}
	saveSnap(t, w, "wk_04_collection_mid_drag.png")

	// Drop to group into a messy-stack pile.
	_, err = w.Page().Eval(`(() => {
		const d = window.__e2eColDrag;
		window.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, cancelable: true, button: 0, buttons: 0, pointerId: 2, clientX: d.tx, clientY: d.ty }));
		return true;
	})()`)
	if err != nil {
		t.Fatalf("collection pointerup eval: %v", err)
	}
	waitEvalTrue(t, w, `document.querySelectorAll('.pile-wrap').length >= 1 && document.querySelectorAll('.pile-card').length >= 2`, 4*time.Second)
	time.Sleep(250 * time.Millisecond)
	saveSnap(t, w, "wk_05_collection_pile.png")
}
