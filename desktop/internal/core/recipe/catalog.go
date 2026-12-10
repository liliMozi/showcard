package recipe

import (
	_ "embed"
)

//go:embed hana_templates/overview.card.html
var hanaFolioOverviewHTML string

//go:embed hana_templates/comparison.card.html
var hanaFolioComparisonHTML string

//go:embed hana_templates/timeline.card.html
var hanaFolioTimelineHTML string

//go:embed hana_templates/slides.card.html
var hanaFolioSlidesHTML string

//go:embed hana_templates/todo.card.html
var hanaMagicTodoHTML string

//go:embed hana_templates/pomodoro.card.html
var hanaMagicPomodoroHTML string

//go:embed hana_templates/piano.card.html
var hanaMagicPianoHTML string

//go:embed hana_templates/note.card.html
var hanaMagicNoteHTML string

//go:embed hana_templates/hana-card-style.css
var hanaCardStyleCSS string

// BuiltinCatalog returns the curated Recipe Store catalog shipped with Showcard Desktop.
// All 9 official Hana card recipes (Hana Folio, Hana Magic Cards, Hana Card Style) are enabled by default;
// additional dev and creator recipes can be previewed live and installed in 1 click.
func BuiltinCatalog() []Recipe {
	return []Recipe{
		{
			ID:        "hana-folio-comparison",
			Name:      "花笺 · 对比卡",
			Summary:   "Hana Official多维对比卡片：暖纸衬线标题 + 清晰对比表 + 结论收束，适合文章摘录与方案比较",
			Category:  CategoryReading,
			Author:    "Hana Folio",
			Version:   "1.0.0",
			Icon:      "book-open",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "花笺", "对比表", "阅读"},
			Instructions: `Official Hana Folio Comparison card. Cast directly with show_card({ title, recipeId: "hana-folio-comparison", state }) — do NOT pass html.
Required state fields:
- uiLanguage: "zh" | "zh-TW" | "en" | "ja" | "ko"
- title: string (concise thesis heading)
- comparison: { columns: string[] (>=2), rows: [{ label: string, cells: string[] }] } (each row's cells must match columns.length; the row label column is separate and auto-headed)
Optional state fields:
- subtitle: string (small accent eyebrow above title)
- lead: string (concise subtitle below title)
- sections: [{ kind: "text", title?, body } | { kind: "bullets", title?, items: string[] } | { kind: "table", title?, columns: string[], rows: string[][] }]
- sources: [{ label: string, url: "https://..." }]
- conclusion: { label?: string, text: string }
Do not include unknown fields; the card validator strictly checks every key.`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
				"subtitle":   "Addy Osmani · Your Ambition is your Agent's Bottleneck",
				"title":      "每加一个零，瓶颈就换一个地方",
				"lead":       "合并自原文两张表：倍数阶梯，以及升到每一级的前提。",
				"comparison": map[string]any{
					"columns": []string{"2x", "5x", "10x", "100x"},
					"rows": []map[string]any{
						{"label": "你在做什么", "cells": []string{"同样的事，更快", "换做法，多线程", "做不同的事", "问不同的问题"}},
						{"label": "要改变的", "cells": []string{"工具", "流程", "验证", "决策"}},
						{"label": "核心杠杆", "cells": []string{"单步提速", "并行编排", "自动验收", "重新定义目标"}},
					},
				},
				"conclusion": map[string]any{
					"label": "关键洞察",
					"text":  "每一级跃迁都不是把上一级做得更快，而是把上一级的人工瓶颈换成新的系统前提。",
				},
			},
			TemplateHTML: hanaFolioComparisonHTML,
		},
		{
			ID:        "hana-folio-overview",
			Name:      "花笺 · 概览卡",
			Summary:   "Hana Official结构化概览卡片：导语、分节正文、要点列表、表格与来源引用一体成篇",
			Category:  CategoryReading,
			Author:    "Hana Folio",
			Version:   "1.0.0",
			Icon:      "book-open",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "花笺", "摘要", "阅读"},
			Instructions: `Official Hana Folio Overview card. Cast directly with show_card({ title, recipeId: "hana-folio-overview", state }) — do NOT pass html.
Required state fields:
- uiLanguage: "zh" | "zh-TW" | "en" | "ja" | "ko"
- title: string
Optional state fields:
- subtitle: string (small accent eyebrow)
- lead: string (intro paragraph)
- sections: ordered array of blocks:
  - { kind: "text", title?: string, body: string }
  - { kind: "bullets", title?: string, items: string[] }
  - { kind: "table", title?: string, columns: string[], rows: string[][] }
- sources: [{ label: string, url: "https://..." }]
- conclusion: { label?: string, text: string }
Do not include unknown fields.`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
				"subtitle":   "Hana Folio · 信息概览",
				"title":      "为什么Hana卡片在聊天流里读起来像纸页",
				"lead":       "克制的暖纸底色、衬线标题与清晰的信息层级，把长回复变成一眼扫完的阅读卡片。",
				"sections": []map[string]any{
					{
						"kind":  "bullets",
						"title": "三条核心原则",
						"items": []string{
							"信息按用途分层：衬线用于标题与阅读，无衬线用于表格与密度高的标签",
							"状态归卡片实体：无论在聊天流还是拆出独立桌面窗，勾选与翻页实时同步",
							"单文件可携带：脱离宿主也能在浏览器独立打开并保留内容与状态",
						},
					},
					{
						"kind":    "table",
						"title":   "常见场景与对应花笺",
						"columns": []string{"你想展示什么", "推荐配方"},
						"rows": [][]string{
							{"主题拆解与阅读摘录", "hana-folio-overview"},
							{"多方案横评与指标对照", "hana-folio-comparison"},
							{"阶段路线与事件演进", "hana-folio-timeline"},
							{"多页汇报与图表演示", "hana-folio-slides"},
						},
					},
				},
				"conclusion": map[string]any{
					"text": "好卡片不是堆砌特效，而是让读者少扫三遍就能抓住重点。",
				},
			},
			TemplateHTML: hanaFolioOverviewHTML,
		},
		{
			ID:        "hana-folio-timeline",
			Name:      "花笺 · 时间线卡",
			Summary:   "Hana Official阶段与事件脉络卡片：清晰串联里程碑、发布路线或复盘时间轴",
			Category:  CategoryReading,
			Author:    "Hana Folio",
			Version:   "1.0.0",
			Icon:      "layers",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "花笺", "时间线", "路线图"},
			Instructions: `Official Hana Folio Timeline card. Cast directly with show_card({ title, recipeId: "hana-folio-timeline", state }) — do NOT pass html.
Required state fields:
- uiLanguage: "zh" | "zh-TW" | "en" | "ja" | "ko"
- title: string
- events: non-empty array of { label: string, title: string, body: string }
Optional state fields:
- subtitle, lead, sections, sources, conclusion (same schema as hana-folio-overview).
Do not include unknown fields.`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
				"subtitle":   "Showcard Companion · 演进脉络",
				"title":      "一张卡片从聊天流走到桌面的四步",
				"lead":       "同一张卡片实体在聊天、拆窗与导出之间无缝流转。",
				"events": []map[string]any{
					{"label": "第一步", "title": "加载Hana配方", "body": "Coding Agent 通过 MCP 读取已安装的花笺或魔法卡片规范。"},
					{"label": "第二步", "title": "聊天流内联渲染", "body": "直接在对话中呈现暖纸衬线卡片，支持折叠展开与即时交互。"},
					{"label": "第三步", "title": "同体拆出桌面窗", "body": "点击右上角拆出按钮生成原生小窗，状态经本地守护进程双向同步。"},
					{"label": "第四步", "title": "随时归档与导出", "body": "导出为自包含 .card.zip，脱离宿主也能离线打开查看。"},
				},
				"conclusion": map[string]any{
					"text": "一次铸卡，多处呈现，不丢状态。",
				},
			},
			TemplateHTML: hanaFolioTimelineHTML,
		},
		{
			ID:        "hana-folio-slides",
			Name:      "花笺 · 幻灯片 PPT",
			Summary:   "Hana Official多页演示卡（12 种版式 + 7 种 SVG 图表 + 键盘翻页），适合汇报、讲演与数据复盘",
			Category:  CategoryReading,
			Author:    "Hana Folio",
			Version:   "1.0.0",
			Icon:      "sparkles",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "花笺", "PPT", "幻灯片", "图表"},
			Instructions: `Official Hana Folio Slides deck (PPT). Cast directly with show_card({ title, recipeId: "hana-folio-slides", state }) — do NOT pass html.
Required state fields:
- uiLanguage: "zh" | "zh-TW" | "en" | "ja" | "ko"
- title: string (<=60 wide chars)
- pages: array of 1..20 typed page objects
Optional deck fields: subtitle, presenter, date, aspect ("16:9" | "4:3"), theme ("warm-paper" | "soft-parchment" | "midnight" | ...), page (0-based start index).
Supported page types (each except quote may carry optional eyebrow):
- cover: { type: "cover" }
- agenda: { type: "agenda", title, items: [{ title, desc?, page }] (1..6) }
- section: { type: "section", title, index?: 1..99, lead?, chapters?: string[] (2..6) }
- bullets: { type: "bullets", title, bullets: [{ text, detail? }] (1..5), aside?: { label, text } }
- quote: { type: "quote", text, source? }
- metrics: { type: "metrics", title, metrics: [{ value (string), unit?, label, note? }] (1..4), takeaway?: { label, text } }
- chart: { type: "chart", title, kind: "line"|"area"|"column"|"stacked"|"bar"|"pie"|"donut", labels: string[], series: [{ id, label, values: number[] }], unit?, note? }
- table: { type: "table", title, rowHeader?, columns: (string | { title, badge?, picked? })[] (2..5), rows: [{ label, cells: string[] }] (1..7) }
- timeline: { type: "timeline", title, steps: [{ when, title, text?, tag?, current? }] (2..6) }
- closing: { type: "closing", title, lead?, prompts?: string[] (<=4) }
Keep text concise so nothing overflows page character budgets.`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
				"title":      "Hana卡片 · 跨助手视觉汇报",
				"subtitle":   "一份在聊天流里就能左右翻页的暖纸演示文稿",
				"presenter":  "Showcard Companion",
				"date":       "2026",
				"aspect":     "16:9",
				"pages": []map[string]any{
					{"type": "cover"},
					{
						"type":    "metrics",
						"eyebrow": "核心指标",
						"title":   "一套卡片，四家助手共用",
						"metrics": []map[string]any{
							{"value": "4", "unit": "家", "label": "主流助手", "note": "Codex / Antigravity / Claude Code / DeepSeek Harness"},
							{"value": "9", "unit": "套", "label": "Hana Official配方", "note": "花笺 + 魔法卡片 + 视觉套件"},
							{"value": "12", "unit": "种", "label": "幻灯片版式", "note": "内置 7 种 SVG 图表"},
						},
						"takeaway": map[string]any{
							"label": "体验一致",
							"text":  "一次安装配方，在所有接入的 Coding Agent 中立即可用。",
						},
					},
					{
						"type":    "chart",
						"eyebrow": "数据趋势",
						"title":   "交互卡片阅读效率对比",
						"kind":    "column",
						"labels":  []string{"纯文本", "Markdown表", "花笺卡片", "拆窗同步"},
						"series": []map[string]any{
							{"id": "score", "label": "信息扫读速度指数", "values": []int{35, 58, 86, 95}},
						},
						"unit": "分",
						"note": "支持折线、柱状、堆叠、条形与环形图",
					},
					{
						"type":    "table",
						"eyebrow": "方案对比",
						"title":   "不同卡片形态的适用边界",
						"columns": []any{
							map[string]any{"title": "花笺 Folio", "badge": "展示", "picked": true},
							map[string]any{"title": "魔法卡片", "badge": "工具"},
							map[string]any{"title": "自定义 HTML", "badge": "自由"},
						},
						"rows": []map[string]any{
							{"label": "上手速度", "cells": []string{"填 JSON 直铸", "填 JSON 直铸", "按规范手写"}},
							{"label": "典型用途", "cells": []string{"对比/PPT/时间线", "清单/番茄钟/钢琴", "专属交互工具"}},
							{"label": "拆窗同步", "cells": []string{"原生支持", "原生支持", "原生支持"}},
						},
					},
					{
						"type":    "closing",
						"title":   "现在就可以在 Codex 里试试",
						"lead":    "试着说：用花笺帮我做一份 6 页技术评审 PPT，或给我一张对比卡片。",
						"prompts": []string{"用花笺对比两个方案", "做一份 5 页项目复盘 PPT", "给我一张今日待办清单"},
					},
				},
			},
			TemplateHTML: hanaFolioSlidesHTML,
		},
		{
			ID:        "hana-magic-todo",
			Name:      "魔法卡片 · 待办清单",
			Summary:   "Hana原版暖纸待办清单：支持勾选、新增与删除条目，聊天流与独立小窗双向实时同步",
			Category:  CategoryInteractive,
			Author:    "Hana Magic Cards",
			Version:   "1.0.0",
			Icon:      "check",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "魔法卡片", "清单", "待办"},
			Instructions: `Official Hana Magic Cards To-do list. Cast directly with show_card({ title, recipeId: "hana-magic-todo", state }) — do NOT pass html.
State fields:
- uiLanguage: "zh" | "zh-TW" | "en" | "ja" | "ko"
- title: string (list heading, editable by user)
- items: [{ text: string, done: boolean }]`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
				"title":      "今日待办",
				"items": []map[string]any{
					{"text": "在 Codex 里试铸一张花笺对比卡", "done": true},
					{"text": "点右上角拆出为独立桌面小窗", "done": false},
					{"text": "体验双向实时状态同步", "done": false},
				},
			},
			TemplateHTML: hanaMagicTodoHTML,
		},
		{
			ID:        "hana-magic-pomodoro",
			Name:      "魔法卡片 · 专注番茄钟",
			Summary:   "Hana原版纸感番茄钟：25 分钟专注与 5 分钟小憩，拆出置顶在桌面角落刚刚好",
			Category:  CategoryInteractive,
			Author:    "Hana Magic Cards",
			Version:   "1.0.0",
			Icon:      "sparkles",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "魔法卡片", "番茄钟", "专注"},
			Instructions: `Official Hana Magic Cards Pomodoro timer (25 min focus / 5 min break). Cast directly with show_card({ title, recipeId: "hana-magic-pomodoro", state: { uiLanguage: "zh" } }) — do NOT pass html.`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
			},
			TemplateHTML: hanaMagicPomodoroHTML,
		},
		{
			ID:        "hana-magic-piano",
			Name:      "魔法卡片 · 双八度钢琴",
			Summary:   "Hana原版可弹奏双八度钢琴（C4–C6）：支持点击、滑动与电脑键盘弹奏，内置 Web Audio 音色",
			Category:  CategoryInteractive,
			Author:    "Hana Magic Cards",
			Version:   "1.0.0",
			Icon:      "sparkles",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "魔法卡片", "钢琴", "声音"},
			Instructions: `Official Hana Magic Cards playable two-octave piano (C4 to C6). Cast directly with show_card({ title, recipeId: "hana-magic-piano", state: { uiLanguage: "zh" } }) — do NOT pass html.`,
			SampleState: map[string]any{
				"uiLanguage": "zh",
			},
			TemplateHTML: hanaMagicPianoHTML,
		},
		{
			ID:        "hana-magic-note",
			Name:      "魔法卡片 · 纸感便签",
			Summary:   "Hana风格可编辑暖纸便签：衬线标题、安静正文区与时间戳印记，自动持久保存",
			Category:  CategoryInteractive,
			Author:    "Hana Magic Cards",
			Version:   "1.0.0",
			Icon:      "book-open",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "state",
			Tags:      []string{"Hana", "魔法卡片", "便签", "写作"},
			Instructions: `Official Hana Magic Cards warm-paper Note. Cast directly with show_card({ title, recipeId: "hana-magic-note", state }) — do NOT pass html.
State fields:
- title: string (editable serif heading)
- body: string (editable multi-line note body)`,
			SampleState: map[string]any{
				"title": "读书随记",
				"body":  "把值得反复回看的摘录和灵感留在一张安静的暖纸便签上。\n点击下方「盖时间戳」记录此刻。",
			},
			TemplateHTML: hanaMagicNoteHTML,
		},
		{
			ID:        "hana-card-style",
			Name:      "Hana视觉设计套件",
			Summary:   "Hana Official KAMI 暖纸色板、衬线排版与 6 色数据色规范，手写自定义 HTML 卡片时的标准参考",
			Category:  CategoryTemplate,
			Author:    "Hana Official",
			Version:   "1.0.0",
			Icon:      "sliders",
			Builtin:   true,
			DefaultOn: true,
			CastMode:  "html",
			Tags:      []string{"Hana", "设计系统", "KAMI", "色板"},
			Instructions: `Hana Card Style & KAMI Design Kit for hand-authored custom HTML cards (when none of the hana-folio-* or hana-magic-* templates fit):
1. Always consume host CSS variables (--bg-card, --bg, --sidebar-bg, --text, --text-light, --text-muted, --border, --accent, --accent-light, --green, --danger, --font-serif, --font-ui, --font-mono) so light/midnight themes adapt automatically.
2. KAMI extended ink-dyed chart & accent palette (max 2-3 per card):
   - Distant mountain blue: #537D96 (primary accent)
   - Ink blue: #1B365D (deep emphasis / secondary series)
   - Seal ochre: #9D5F4D (warm stamp accent, sparingly)
   - Ink green: #4A6B4A (success / positive data)
   - Warm gray: #8F867B (neutral baseline)
   - Deep vermilion: #8B2C1F (error / negative only)
3. Typography: serif h1 (1.35rem–1.7rem, weight 500–700), sans-serif body/tables/labels (12–14px, never below 11px), no left accent bar on section headings, restrained 5–8px radii.
4. Keep HTML self-contained (zero external CDNs/fonts/secrets) and persist interactive state via window.card.state.set(key, val).`,
			SampleState: map[string]any{},
			TemplateHTML: `<style>` + hanaCardStyleCSS + `</style>
<div class="hs-page" style="padding:20px 22px">
  <p class="hs-eyebrow" style="color:var(--accent);font-size:12px;letter-spacing:0.12em;margin:0 0 8px">HANA CARD STYLE · KAMI PALETTE</p>
  <h1 style="font-family:var(--font-serif);font-size:26px;font-weight:600;margin:0 0 8px;color:var(--text)">Hana卡片视觉与数据色板</h1>
  <p style="color:var(--text-muted);font-size:13.5px;margin:0 0 18px">手写自定义 Showcard 时，沿用这套暖纸层次与六色墨染数据色板即可保持与Hana一致的阅读质感。</p>
  <div style="display:grid;grid-template-columns:repeat(3,1fr);gap:10px;margin-bottom:18px">
    <div style="padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg)"><div style="height:22px;border-radius:5px;background:#537D96;margin-bottom:6px"></div><div style="font-size:12.5px;font-weight:600">远山蓝</div><div style="font-size:11px;color:var(--text-muted);font-family:var(--font-mono)">#537D96</div></div>
    <div style="padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg)"><div style="height:22px;border-radius:5px;background:#1B365D;margin-bottom:6px"></div><div style="font-size:12.5px;font-weight:600">墨蓝</div><div style="font-size:11px;color:var(--text-muted);font-family:var(--font-mono)">#1B365D</div></div>
    <div style="padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg)"><div style="height:22px;border-radius:5px;background:#9D5F4D;margin-bottom:6px"></div><div style="font-size:12.5px;font-weight:600">印泥赭</div><div style="font-size:11px;color:var(--text-muted);font-family:var(--font-mono)">#9D5F4D</div></div>
    <div style="padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg)"><div style="height:22px;border-radius:5px;background:#4A6B4A;margin-bottom:6px"></div><div style="font-size:12.5px;font-weight:600">墨绿</div><div style="font-size:11px;color:var(--text-muted);font-family:var(--font-mono)">#4A6B4A</div></div>
    <div style="padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg)"><div style="height:22px;border-radius:5px;background:#8F867B;margin-bottom:6px"></div><div style="font-size:12.5px;font-weight:600">暖灰</div><div style="font-size:11px;color:var(--text-muted);font-family:var(--font-mono)">#8F867B</div></div>
    <div style="padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg)"><div style="height:22px;border-radius:5px;background:#8B2C1F;margin-bottom:6px"></div><div style="font-size:12.5px;font-weight:600">深朱砂</div><div style="font-size:11px;color:var(--text-muted);font-family:var(--font-mono)">#8B2C1F</div></div>
  </div>
</div>`,
		},
		{
			ID:        "decision-matrix",
			Name:      "方案权衡决策表",
			Summary:   "多维度架构对比 + 权重滑块实时算分，适合技术评审与拍板",
			Category:  CategoryDev,
			Author:    "Showcard Official",
			Version:   "1.0.0",
			Icon:      "sliders",
			Builtin:   true,
			DefaultOn: false,
			CastMode:  "html",
			Tags:      []string{"架构", "评审", "权重"},
			Instructions: `Build a compact decision matrix comparing 2-4 options across weighted criteria. Provide range sliders that persist weights in window.card.state and recompute total scores live.`,
			SampleState: map[string]any{"wPerf": 4, "wSpeed": 3},
			TemplateHTML: `<div class="sc-doc">
  <div class="sc-eyebrow">Architecture Tradeoff</div>
  <h1 class="sc-title">SQLite 本地存储 vs 云端数据库</h1>
  <p class="sc-sub">拖动权重滑块查看不同偏好下的综合得分。</p>
  <div style="display:flex;gap:16px;margin-bottom:14px;flex-wrap:wrap;font-size:13px">
    <label>性能与轻量化 <input id="w-perf" type="range" min="1" max="5" value="4" style="accent-color:var(--accent)" /> <span id="v-perf">4</span></label>
    <label>原型速度 <input id="w-speed" type="range" min="1" max="5" value="3" style="accent-color:var(--accent)" /> <span id="v-speed">3</span></label>
  </div>
  <table class="sc-table">
    <thead><tr><th>方案</th><th>性能</th><th>原型速度</th><th>加权总分</th></tr></thead>
    <tbody>
      <tr><td>本地嵌入式 SQLite（离线优先）</td><td>5</td><td>4</td><td id="s-a" style="font-weight:700;color:var(--accent)">-</td></tr>
      <tr><td>托管云端 Postgres（多端直连）</td><td>3</td><td>5</td><td id="s-b" style="font-weight:700">-</td></tr>
    </tbody>
  </table>
</div>
<script>
(async () => {
  const wp = document.getElementById('w-perf');
  const ws = document.getElementById('w-speed');
  if (window.card) {
    const r = await window.card.state.get();
    if (r.ok && r.result.state) {
      if (r.result.state.wPerf) wp.value = r.result.state.wPerf;
      if (r.result.state.wSpeed) ws.value = r.result.state.wSpeed;
    }
  }
  function calc() {
    const a = Number(wp.value), b = Number(ws.value);
    document.getElementById('v-perf').textContent = a;
    document.getElementById('v-speed').textContent = b;
    document.getElementById('s-a').textContent = (5 * a + 3 * b);
    document.getElementById('s-b').textContent = (3 * a + 5 * b);
  }
  wp.oninput = () => { calc(); if (window.card) window.card.state.set('wPerf', Number(wp.value)); };
  ws.oninput = () => { calc(); if (window.card) window.card.state.set('wSpeed', Number(ws.value)); };
  calc();
})();
</script>`,
		},
		{
			ID:        "api-inspector",
			Name:      "接口与 JSON 探查卡",
			Summary:   "折叠式请求/响应摘要与字段筛选，排查接口返回一目了然",
			Category:  CategoryDev,
			Author:    "Showcard Official",
			Version:   "1.0.0",
			Icon:      "terminal",
			Builtin:   true,
			DefaultOn: false,
			CastMode:  "html",
			Tags:      []string{"API", "JSON", "调试"},
			Instructions: `Display HTTP method/status pill, endpoint path in var(--font-mono), filterable key-value fields, and collapsible JSON payload with copy button.`,
			SampleState: map[string]any{"filter": ""},
			TemplateHTML: `<div class="sc-doc">
  <div class="sc-eyebrow">HTTP Response · 200 OK · 42ms</div>
  <h1 class="sc-title">GET /api/cards/card-9f2a</h1>
  <input id="q" placeholder="筛选字段名…" style="width:100%;padding:7px 10px;border:1px solid var(--border);border-radius:6px;background:var(--bg);color:var(--text);margin-bottom:12px;font-family:var(--font-ui)" />
  <table class="sc-table">
    <thead><tr><th>字段</th><th>值</th></tr></thead>
    <tbody id="rows"></tbody>
  </table>
</div>
<script>
(() => {
  const data = [
    ['cardId', 'card-9f2a'],
    ['stateRevision', '4'],
    ['detached', 'true'],
    ['sourceClient', 'codex-mcp-client']
  ];
  const q = document.getElementById('q');
  const rows = document.getElementById('rows');
  function draw() {
    const kw = (q.value || '').toLowerCase();
    rows.innerHTML = data.filter(([k, v]) => !kw || k.toLowerCase().includes(kw) || v.toLowerCase().includes(kw))
      .map(([k, v]) => '<tr><td style="font-family:var(--font-mono)">' + k + '</td><td style="font-family:var(--font-mono)">' + v + '</td></tr>').join('');
  }
  q.oninput = draw;
  draw();
})();
</script>`,
		},
		{
			ID:        "recipe-creator",
			Name:      "配方创建向导",
			Summary:   "教任意 Coding Agent 访谈用户需求并产出标准 Showcard 配方包",
			Category:  CategoryTemplate,
			Author:    "Showcard Official",
			Version:   "1.0.0",
			Icon:      "puzzle",
			Builtin:   true,
			DefaultOn: false,
			CastMode:  "html",
			Tags:      []string{"配方", "元技能", "创作者"},
			Instructions: `Interview the user in 3 quick questions (purpose, recurring data fields, interactive state vs read-only), then draft a reusable Showcard HTML template using CSS variables and window.card.state, validating zero secrets and L0 degradation.`,
			SampleState: map[string]any{},
			TemplateHTML: `<div class="sc-doc">
  <div class="sc-eyebrow">Recipe Creator · Showcard 1.0</div>
  <h1 class="sc-title">三步造一张可复用配方</h1>
  <p class="sc-sub">把一次好用的卡片沉淀为配方，所有已接入的 Coding Agent 都能复用。</p>
  <table class="sc-table">
    <thead><tr><th>步骤</th><th>要定清的事</th></tr></thead>
    <tbody>
      <tr><td>1. 场景与结构</td><td>每次重复出现哪些字段，主视觉是表格、时间线还是控件</td></tr>
      <tr><td>2. 持久状态</td><td>哪些用户操作需要通过 window.card.state 跨端同步</td></tr>
      <tr><td>3. 优雅降级</td><td>在裸浏览器与聊天流内联模式下同样清晰可读</td></tr>
    </tbody>
  </table>
</div>`,
		},
	}
}
