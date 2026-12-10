package recipe

// BuiltinCatalog returns the curated starter Recipe Store catalog shipped with Showcard Desktop.
// Two core recipes are pre-installed by default; the rest can be previewed live and installed in 1 click.
func BuiltinCatalog() []Recipe {
	return []Recipe{
		{
			ID:        "editorial-ladder",
			Name:      "阅读摘录与倍数阶梯",
			Summary:   "暖纸衬线标题 + 精炼多列对比表，适合文章摘录与框架拆解",
			Category:  CategoryReading,
			Author:    "Showcard Official",
			Version:   "1.0.0",
			Icon:      "book-open",
			Builtin:   true,
			DefaultOn: true,
			Tags:      []string{"阅读", "对比表", "摘录"},
			Instructions: `Use .sc-doc with .sc-eyebrow (source attribution), .sc-title (concise editorial thesis in --font-serif), .sc-sub (one-line framing), and .sc-table for structured multi-column comparisons. Keep cells short and scannable.`,
			SampleState: map[string]any{"checked": false},
			TemplateHTML: `<div class="sc-doc">
  <div class="sc-eyebrow">Addy Osmani · Your Ambition is your Agent's Bottleneck</div>
  <h1 class="sc-title">每加一个零，瓶颈就换一个地方</h1>
  <p class="sc-sub">合并自原文两张表：倍数阶梯，以及升到每一级的前提。</p>
  <table class="sc-table">
    <thead>
      <tr><th>比较维度</th><th>2x</th><th>5x</th><th>10x</th><th>100x</th></tr>
    </thead>
    <tbody>
      <tr><td>你在做什么</td><td>同样的事，更快</td><td>换做法，多线程</td><td>做不同的事</td><td>问不同的问题</td></tr>
      <tr><td>要改变的</td><td>工具</td><td>流程</td><td>验证</td><td>决策</td></tr>
      <tr><td>核心杠杆</td><td>单步提速</td><td>并行编排</td><td>自动验收</td><td>重新定义目标</td></tr>
    </tbody>
  </table>
  <div style="margin-top:14px;display:flex;align-items:center;gap:8px;font-size:13px;color:var(--text-muted)">
    <label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer">
      <input id="read-done" type="checkbox" style="accent-color:var(--accent)" /> 已读完并归档
    </label>
  </div>
</div>
<script>
(async () => {
  const el = document.getElementById('read-done');
  if (!el || !window.card) return;
  const r = await window.card.state.get('checked');
  if (r.ok) el.checked = Boolean(r.result.value);
  el.addEventListener('change', () => window.card.state.set('checked', el.checked));
})();
</script>`,
		},
		{
			ID:        "interactive-checklist",
			Name:      "可勾选行动清单",
			Summary:   "带进度统计与持久状态的待办清单，拆窗与聊天流实时同步",
			Category:  CategoryInteractive,
			Author:    "Showcard Official",
			Version:   "1.0.0",
			Icon:      "check",
			Builtin:   true,
			DefaultOn: true,
			Tags:      []string{"清单", "进度", "交互"},
			Instructions: `Render a clean warm-paper checklist with a thin progress bar using var(--accent), checkboxes bound to window.card.state.set('done', map), and a compact completion counter.`,
			SampleState: map[string]any{"done": map[string]any{"t1": true, "t2": false, "t3": false}},
			TemplateHTML: `<div class="sc-doc">
  <div class="sc-eyebrow">Action Checklist</div>
  <h1 class="sc-title">发版前核对清单</h1>
  <p class="sc-sub" id="chk-summary">已完成 1 / 3</p>
  <div style="height:5px;background:var(--sidebar-bg);border-radius:999px;overflow:hidden;margin-bottom:16px">
    <div id="chk-bar" style="height:100%;width:33%;background:var(--accent);transition:width 180ms ease"></div>
  </div>
  <div id="chk-list" style="display:flex;flex-direction:column;gap:8px"></div>
</div>
<script>
(async () => {
  const items = [
    { id: 't1', label: '核对隐私扫描与版本号' },
    { id: 't2', label: '运行全量单元测试与交叉编译' },
    { id: 't3', label: '确认远程发布授权与变更说明' }
  ];
  const listEl = document.getElementById('chk-list');
  const sumEl = document.getElementById('chk-summary');
  const barEl = document.getElementById('chk-bar');
  let done = { t1: true };
  if (window.card) {
    const res = await window.card.state.get('done');
    if (res.ok && res.result.value && typeof res.result.value === 'object') done = res.result.value;
  }
  function render() {
    listEl.innerHTML = '';
    let n = 0;
    for (const it of items) {
      if (done[it.id]) n++;
      const row = document.createElement('label');
      row.style.cssText = 'display:flex;align-items:center;gap:10px;padding:10px 12px;border:1px solid var(--border);border-radius:8px;background:var(--bg);cursor:pointer';
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = Boolean(done[it.id]);
      cb.style.accentColor = 'var(--accent)';
      cb.onchange = () => {
        done = Object.assign({}, done, { [it.id]: cb.checked });
        render();
        if (window.card) window.card.state.set('done', done);
      };
      const span = document.createElement('span');
      span.textContent = it.label;
      if (cb.checked) span.style.textDecoration = 'line-through';
      row.append(cb, span);
      listEl.appendChild(row);
    }
    sumEl.textContent = '已完成 ' + n + ' / ' + items.length;
    barEl.style.width = Math.round((n / items.length) * 100) + '%';
  }
  render();
})();
</script>`,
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
			Tags:      []string{"架构", "评审", "权重"},
			Instructions: `Build a compact decision matrix comparing 2-4 options across weighted criteria. Provide range sliders that persist weights in window.card.state and recompute total scores live.`,
			SampleState: map[string]any{"wPerf": 4, "wSpeed": 3},
			TemplateHTML: `<div class="sc-doc">
  <div class="sc-eyebrow">Architecture Tradeoff</div>
  <h1 class="sc-title">原生壳 vs WebView 主面板</h1>
  <p class="sc-sub">拖动权重滑块查看不同偏好下的综合得分。</p>
  <div style="display:flex;gap:16px;margin-bottom:14px;flex-wrap:wrap;font-size:13px">
    <label>性能与轻量化 <input id="w-perf" type="range" min="1" max="5" value="4" style="accent-color:var(--accent)" /> <span id="v-perf">4</span></label>
    <label>原型速度 <input id="w-speed" type="range" min="1" max="5" value="3" style="accent-color:var(--accent)" /> <span id="v-speed">3</span></label>
  </div>
  <table class="sc-table">
    <thead><tr><th>方案</th><th>性能</th><th>原型速度</th><th>加权总分</th></tr></thead>
    <tbody>
      <tr><td>全原生 mygo/ui + 嵌 WebView</td><td>5</td><td>3</td><td id="s-a" style="font-weight:700;color:var(--accent)">-</td></tr>
      <tr><td>托盘原生 + 主面板 WebView</td><td>3</td><td>5</td><td id="s-b" style="font-weight:700">-</td></tr>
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
			ID:        "focus-pomodoro",
			Name:      "纸感专注番茄钟",
			Summary:   "拆出置顶在屏幕角落的轻巧番茄钟，自动记录今日完成轮数",
			Category:  CategoryInteractive,
			Author:    "Showcard Official",
			Version:   "1.0.0",
			Icon:      "sparkles",
			Builtin:   true,
			DefaultOn: false,
			Tags:      []string{"计时", "专注", "桌面小窗"},
			Instructions: `Provide a minimalist warm-paper Pomodoro timer with Start/Pause/Reset controls and a persistent completed-sessions counter stored in window.card.state.`,
			SampleState: map[string]any{"sessions": 2},
			TemplateHTML: `<div class="sc-doc" style="text-align:center;padding:8px 0">
  <div class="sc-eyebrow">Focus Session</div>
  <div id="clock" style="font-family:var(--font-serif);font-size:48px;font-weight:700;letter-spacing:0.04em;margin:8px 0">25:00</div>
  <p class="sc-sub" id="sess">今日已完成 2 轮专注</p>
  <div style="display:flex;gap:8px;justify-content:center">
    <button id="toggle" class="sc-btn" type="button">开始专注</button>
    <button id="reset" class="sc-btn" type="button">重置</button>
    <button id="done" class="sc-btn" type="button">+1 完成</button>
  </div>
</div>
<script>
(async () => {
  let left = 25 * 60, timer = null, sessions = 2;
  const clk = document.getElementById('clock');
  const sess = document.getElementById('sess');
  const tgl = document.getElementById('toggle');
  if (window.card) {
    const r = await window.card.state.get('sessions');
    if (r.ok && typeof r.result.value === 'number') sessions = r.result.value;
  }
  function paint() {
    const m = String(Math.floor(left / 60)).padStart(2, '0');
    const s = String(left % 60).padStart(2, '0');
    clk.textContent = m + ':' + s;
    sess.textContent = '今日已完成 ' + sessions + ' 轮专注';
  }
  tgl.onclick = () => {
    if (timer) { clearInterval(timer); timer = null; tgl.textContent = '继续专注'; return; }
    tgl.textContent = '暂停';
    timer = setInterval(() => { if (left > 0) { left--; paint(); } }, 1000);
  };
  document.getElementById('reset').onclick = () => { if (timer) { clearInterval(timer); timer = null; } left = 25 * 60; tgl.textContent = '开始专注'; paint(); };
  document.getElementById('done').onclick = () => { sessions++; paint(); if (window.card) window.card.state.set('sessions', sessions); };
  paint();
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
