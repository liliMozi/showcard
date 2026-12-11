<div align="center">

<img src="./docs/assets/readme/icon.png" width="88" alt="Showcard" />

# showcard

**给 Claude Code、Codex、Antigravity、DeepSeek Harness 与 Hana 装上更有质感、可保存、且能跨 Agent 共同操作的生成式 UI。**

*不再只啃滚动的纯文本——对话里即刻长出精致的活界面，一键留到桌面，再让不同的 Agent 一起操作同一张 UI。*

[English](./README.md) · [下载桌面端 (`v0.1.1-beta`)](https://github.com/liliMozi/showcard/releases) · [桌面端说明](./desktop/README.md) · [showcard.org](https://showcard.org) · [规范 1.0](./spec/1.0.md)

<p><sub>规范：CC BY 4.0 · 代码：Apache-2.0 · 跨 Agent MCP Apps 伴侣应用</sub></p>

<p><img src="./docs/assets/readme/hero.jpg" width="100%" alt="Showcard — 从对话流破框而出的生成式 UI 落向暖光书桌" /></p>

</div>

| 更高质量的生成式 UI | 保存下来，随时复用 | 多个 Agent 共同操作 |
| --- | --- | --- |
| 内置 10 套精雕配方（决策矩阵、时间轴、幻灯片、API 调试台、双八度钢琴等），让 Claude Code、Codex 等 Agent 直接交出纸感、克制、拿得出手的活界面。 | 聊天会刷走，好用的界面不必消失。一键从聊天流拆成悬浮窗，或收进常驻桌面的**无限黑板（Infinity Chalkboard）**与收藏纸堆。 | 把同一张活界面放上共享黑板，Claude Code 刚搭好的工具，Codex、Antigravity 或 Hana 就能直接看见控件并接着动手操作，甚至与你同台合奏。 |

### 30 秒用起来

1. **下载桌面伴侣**：从 [GitHub Releases](https://github.com/liliMozi/showcard/releases) 安装 **Showcard Desktop**（macOS Apple Silicon 已签名公证，Windows 提供免管理员图形安装器）。
2. **一键接入 Agent**：点击菜单栏 / 托盘里的「接入与外观」，自动为 Claude Code、Codex、Antigravity、DeepSeek Harness 或任意 MCP 宿主写入配置。
3. **开口召唤，放上黑板**：在对话里说“帮我做一张决策矩阵 / API 调试台 / 钢琴卡”——点右上角拆出悬浮窗，或收到**无限黑板**，换另一个 Agent 也能接着操作它。

---

## 一、当对话不再困在窄窄的聊天框里

<p align="center">
  <img src="./docs/assets/readme/chalkboard.jpg" width="100%" alt="破框而出 — 从瞬逝的聊天流落到常驻桌面的暖纸无限黑板" />
</p>

对话式 AI 让我们第一次能用自然语言指挥计算机——代价却是，整个图形世界被重新塞回了窄窄的纯文本聊天框。问一个架构方案，它吐出三页 Markdown；想试一个交互工具，它贴给你一段还要自己跑的代码。

**直到界面破框而出。** 你要的生成式 UI 直接在对话里长出来，而且不必随聊天记录沉底：轻轻一点，它就悬浮到桌面上，或落进你的**无限黑板**与收藏纸堆，像手边趁手的小器物一样随时取用。流内生成的界面默认只对发起它的 Agent 私密，只有你亲手放到黑板上的那张，才会向其他 Agent 敞开。

---

## 二、当另一双手也落在了琴键上

<p align="center">
  <img src="./docs/assets/readme/four-hands.jpg" width="100%" alt="四手联弹 — 人类与多个 Agent 在同一张钢琴界面上协同演奏，泛起不同色彩的涟漪" />
</p>

一张只能被人点按的界面，还只是故事的一半。当你把生成出来的 UI 放上共享黑板，第一次，**你和多个彼此独立的 Agent 拥有了同一块活台面。**

Claude Code 刚在黑板上搭出决策矩阵，Codex 就能走过来读取当前选项、切开新分支与你实时对照；甚至在一架双八度钢琴上，你和多个 Agent 可以按统一节拍（`startAtUnixMs`）四手联弹——每一次落键都在真实界面上泛起各自专属颜色的涟漪与轻巧署名。那一刻，AI 不再隔着玻璃递纸条，而是真的坐到了你身旁。

<p align="center">
  <img src="./docs/assets/readme/live-surfaces.jpg" width="100%" alt="Showcard Desktop 真实界面 — 多 Agent 涟漪合奏钢琴、决策矩阵与内置开放配方库" />
</p>

---

## 三、通往最终生成式 UI 的路

<p align="center">
  <img src="./docs/assets/readme/horizon.jpg" width="100%" alt="摊开的纸本配方册放出万千微光卡片飞向晴空 — 通往最终生成式 UI 的道路" />
</p>

软件的终局，既不是一个吞噬一切的聊天框，也不该是成百上千个永不互通的封闭应用。它会是一张张按需生发、用完可留、跨 Agent 流转的活界面——由开放契约与可复用的**配方（Recipe）**编织而成。今天你和某个 Agent 打磨出的一套高质感界面配方，明天就能在所有兼容的 Agent 里重新生长。

---

## 下载 Showcard Desktop（`v0.1.1-beta`）

前往 **[GitHub Releases](https://github.com/liliMozi/showcard/releases)** 获取单文件轻量伴侣应用（Go + `mygo`，内置 MCP Apps 服务、无限黑板、收藏陈列、独立悬浮拆窗与 10 套官方配方）：

| 平台 | 安装包 | 说明 |
| --- | --- | --- |
| **macOS (Apple Silicon)** | `Showcard-0.1.1-beta-macOS-arm64.dmg` / `.zip` | Developer ID 签名并通过 Apple 公证 |
| **Windows (x64 安装版)** | `Showcard-0.1.1-beta-Setup-x64.exe` | 免管理员权限图形化安装器，支持托盘自启与保留数据卸载（未签名） |
| **Windows (x64 便携版)** | `Showcard-0.1.1-beta-Windows-x64.zip` | 解压后直接运行 `Showcard.exe`（未签名） |

---

## 规范、制作指南与开发入口

| 你的目标 | 入口 |
| --- | --- |
| 制作一张交互卡片 | [卡片制作指南](guides/card-authoring.zh.md) |
| 让自己的 Agent 支持 Showcard | [宿主接入指南](guides/host-integration.zh.md) |
| 验证自己的实现 | [测试与适配器指南](guides/testing.zh.md) |
| 教 Agent 重复制作某类界面 | [Recipe Creator](creator/README.zh.md) |
| 阅读规范性契约 | [规范 1.0](spec/1.0.md) |
| 桌面端 MCP 与源码构建 | [Showcard Desktop](desktop/README.md) · [Releases](https://github.com/liliMozi/showcard/releases) |

### 运行完整示例

规范与一致性工具开发需要 Node.js 22.13+ 或 24+。

```sh
git clone https://github.com/liliMozi/showcard.git
cd showcard
npm ci
npm run demo
```

打开服务打印的本地地址。修改便笺后刷新，确认状态保留；调用已声明的时间工具，查看返回值。

```sh
npm run check:examples
npm run cli -- validate examples/host/card
npm run cli -- conformance --adapter ./examples/host/adapter.mjs
npm test
```

参考实现与参考适配器覆盖 L1。生产授权（L2）、实体生命周期与导出（L3）以及可选扩展，仍需要宿主进一步接入和验证；L1 通过不代表这些能力也已通过验证。源码命令和适配器用法见 [CLI 文档](packages/showcard/README.md)。

### 仓库结构

| 路径 | 装了什么 |
| --- | --- |
| `desktop/` | 跨 Agent Showcard 桌面伴侣应用（单二进制 MCP Apps 服务、无限黑板、收藏陈列、独立拆窗、内置配方商店与 Windows 图形化安装器） |
| `spec/` | 中英文规范正文 |
| `reference/` | 纯 ES 模块的最小 L1 宿主垫层 |
| `conformance/` | 第 9 章的测试：静态检查、L0 无害性运行、注入层的糖等价矩阵，以及一套宿主探针 |
| `creator/` | 配方创建器：一份卡片技能（第 8 章），访谈用户并把答案做成一个配方包 |

## 许可

- 规范：[CC BY 4.0](LICENSE-SPEC)
- 代码：[Apache-2.0](LICENSE-CODE)
- 示例与素材：[署名与许可](docs/credits.html)
