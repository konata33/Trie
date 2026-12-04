<div align="center">
  <img src="apps/mygo/resources/icon.png" width="96" height="96" alt="Trie app icon">
  <h1>Trie</h1>
  <p><b>An RSS reader for design, made for the Mac.</b></p>
  <p>
    <img alt="Platform: macOS on Apple Silicon" src="https://img.shields.io/badge/macOS-Apple%20Silicon-222?style=flat-square&logo=apple&logoColor=white">
    <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-222?style=flat-square"></a>
    <img alt="Built with Go 1.27.3 or later" src="https://img.shields.io/badge/Go-1.27.3%2B-222?style=flat-square&logo=go&logoColor=white">
  </p>
  <p><a href="#features">Features</a> · <a href="#install">Install</a> · <a href="#privacy">Privacy</a> · <a href="#contributing">Contributing</a></p>
  <p>English · <a href="README.zh-CN.md">简体中文</a></p>
</div>

Trie is an open-source RSS reader for the Mac, built for design. It ships with hand-picked design blogs and galleries, shows articles and work in full, and hands your favorites to your coding agent to build from.

![Trie, the RSS reader for the Mac, built for design: the reader in front of Home and Directions](docs/images/hero-en.jpg)

## Features

### Curated sources

50+ design blogs, writers and galleries in English and Chinese, each tested to open in full.

![Fifty design sources, open in full: Explore with the newest gallery picks and five design categories](docs/images/explore-en.jpg)

### Home

Today's gallery pick, articles left halfway, top stories from Hacker News and other aggregators, and new posts from followed writers, on one page.

![Today's pick, and where you left off: Home with the day's gallery pick across the top](docs/images/home-en.jpg)

### Favorites

Work sorted by type and articles by writer, on one map of everything you keep.

![Everything you kept, on one map: Favorites with work in blocks by type and articles grouped by writer](docs/images/favorites-en.jpg)

### Reader

Just the text, with code, tables and images intact. Adjustable size and width, with your place remembered.

![Just the words, set for reading: an article on a new gallery identity in the reader](docs/images/reader-en.jpg)

### Agents

Connect your coding agent once, and it uses your favorites in full: text, original images, film stills and palettes. Trie prepares each favorite when your agent asks for it and keeps no copy, so leave Trie open while you work. Trie has no AI of its own; it works with the agent you connect.

![Your favorites, in your agent's hands: Settings › Integrations with Claude Code and Codex detected, ready to connect](docs/images/agents-en.jpg)

Claude Code and Codex connect in one click from Settings › Integrations. For other MCP clients, add Trie as a server:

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

### Directions

Ask your agent for a design with favorites as references, and watch it take shape on a board inside Trie. Finalized directions are ready for other projects to use.

![From favorites to a finished design: Directions with the board of the one selected](docs/images/directions-en.jpg)

## Install

Trie is currently built from source and requires an Apple Silicon Mac with Go 1.27.3 or later.

```sh
git clone https://github.com/konata33/Trie.git
cd Trie/apps/mygo
go tool mygo build -skip-dmg
```

The app is built to `apps/mygo/build/darwin-arm64/Trie.app`. Move it to Applications.

## Privacy

- All data stays on your Mac, in `~/Library/Application Support/Trie`. No account, no analytics.
- Network access is limited to feeds, articles and images, and to public addresses only.
- Directions runs your agent and its drawing board on your Mac; they go online on their own, not through Trie.
- Explore loads a digest from Trie's website, refreshed every three hours, and falls back to the sites themselves.
- The reader renders extracted text only and never runs page scripts.

## Project status

Trie is in early development (0.1). Signed builds and Intel Macs are not yet supported. See the [changelog](CHANGELOG.md) (in Chinese).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow. Design rules live in [docs/DESIGN.md](docs/DESIGN.md) and [docs/PAGES.md](docs/PAGES.md), the reader engine in [docs/READER_ENGINE.md](docs/READER_ENGINE.md), and agent guidelines in [AGENTS.md](AGENTS.md). Project docs are in Chinese.

## License

The code is released under the [MIT License](LICENSE). Site icons, names and article excerpts in `apps/mygo/resources/explore` belong to their sites, are used only to identify sources in the app, and are not covered by the MIT License.
