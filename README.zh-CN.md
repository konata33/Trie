<div align="center">
  <img src="apps/mygo/resources/icon.png" width="96" height="96" alt="Trie 应用图标">
  <h1>Trie</h1>
  <p><b>为设计而做的 Mac RSS 阅读器</b></p>
  <p>
    <img alt="平台：Apple Silicon 的 macOS" src="https://img.shields.io/badge/macOS-Apple%20Silicon-222?style=flat-square&logo=apple&logoColor=white">
    <a href="LICENSE"><img alt="许可：MIT" src="https://img.shields.io/badge/license-MIT-222?style=flat-square"></a>
    <img alt="用 Go 1.27.3 或更高版本构建" src="https://img.shields.io/badge/Go-1.27.3%2B-222?style=flat-square&logo=go&logoColor=white">
  </p>
  <p><a href="#特性">特性</a> · <a href="#安装">安装</a> · <a href="#隐私">隐私</a> · <a href="#参与开发">参与开发</a></p>
  <p><a href="README.md">English</a> · 简体中文</p>
</div>

Trie 是一款开源的 Mac RSS 阅读器，专为设计而做。内置精选的设计博客与作品画廊，完整呈现文章和作品，并把收藏交给 agent 直接取用。

![Trie，为设计而做的 Mac RSS 阅读器：阅读器叠在首页和方向页前面](docs/images/hero-zh.jpg)

## 特性

### 精选来源

50 余个中英文设计博客、作者与作品画廊，均经实测可读全文。

![五十多个设计来源，篇篇可读全文：探索页的画廊新作与五个设计分类](docs/images/explore-zh.jpg)

### 首页

今日画廊精选、读到一半的文章、Hacker News 等聚合站的热门，以及订阅作者的更新，汇于一页。

![今日精选，和读到一半的那篇：首页顶部铺满今日画廊精选](docs/images/home-zh.jpg)

### 收藏

作品按类型、文章按作者自动归类，一张地图总览全部收藏。

![所有收藏，一张地图看全：收藏页的作品按类型分块，文章按作者归集](docs/images/favorites-zh.jpg)

### 阅读器

只保留正文，代码、表格与图片原样呈现；字号、栏宽可调，自动记住阅读位置。

![只留正文，排成好读的样子：阅读器里一篇讲美术馆新标识的文章](docs/images/reader-zh.jpg)

### 交给 AI

连接一次 agent，即可在项目中完整取用收藏：正文、原图、录屏关键帧与配色。Trie 在 agent 取用时当场准备，不另存副本，使用期间请保持 Trie 打开。Trie 不自带 AI，只与你连接的 agent 协作。

![收藏，直接交给 agent：设置 › 集成里检测到 Claude Code 与 Codex，一键连接](docs/images/agents-zh.jpg)

Claude Code 与 Codex 可在「设置 › 集成」一键连接。其他支持 MCP 的程序，添加以下配置：

```json
{
  "mcpServers": {
    "trie": {
      "command": "/Applications/Trie.app/Contents/MacOS/Trie",
      "args": ["mcp"]
    }
  }
}
```

### 方向

以收藏为参考，让 agent 在 Trie 内的画板上把设计画出来；定稿的方向可直接交给其他项目使用。

![从收藏，到定稿：方向页和选中方向的画板](docs/images/directions-zh.jpg)

## 安装

目前仅支持源码构建，需要 Apple Silicon Mac 与 Go 1.27.3 及以上版本。

```sh
git clone https://github.com/konata33/Trie.git
cd Trie/apps/mygo
go tool mygo build -skip-dmg
```

构建产物位于 `apps/mygo/build/darwin-arm64/Trie.app`，移入「应用程序」即可。

## 隐私

- 数据仅存于本机（`~/Library/Application Support/Trie`），无需账号，不收集使用数据。
- 仅在获取订阅源、文章与图片时联网，且只访问公网地址。
- 「方向」在本机运行你的 agent 与画板，二者自行联网，不经过 Trie。
- 探索页优先读取 Trie 官网每 3 小时更新的汇总，不可用时直接访问各站点。
- 阅读器只渲染提取后的正文，不执行网页脚本。

## 开发状态

Trie 处于早期阶段（0.1），暂无签名安装包，暂不支持 Intel Mac。更新记录见 [CHANGELOG.md](CHANGELOG.md)。

## 参与开发

开发流程见 [CONTRIBUTING.md](CONTRIBUTING.md)。设计规范见 [docs/DESIGN.md](docs/DESIGN.md) 与 [docs/PAGES.md](docs/PAGES.md)，正文提取与显示见 [docs/READER_ENGINE.md](docs/READER_ENGINE.md)，agent 协作约定见 [AGENTS.md](AGENTS.md)。

## 许可

代码以 [MIT 许可](LICENSE) 发布。`apps/mygo/resources/explore` 中的站点图标、名称与文章摘要归各站点所有，仅用于在应用内标明来源，不适用 MIT 许可。
