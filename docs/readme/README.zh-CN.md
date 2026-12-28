<h1 align="center">Jimo · 即墨</h1>

<p align="center">
  <a href="../../README.md">English</a> |
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://github.com/nsgo-dev/jimo/releases/latest"><img alt="版本" src="https://img.shields.io/github/v/release/nsgo-dev/jimo"></a>
  <a href="https://jimo.nsgo.dev/"><img alt="网站" src="https://img.shields.io/badge/%E7%BD%91%E7%AB%99-jimo.nsgo.dev-0969da"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev"><img alt="官网" src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="赞助" src="https://img.shields.io/badge/%E8%B5%9E%E5%8A%A9-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  用 Go 和 <a href="https://github.com/nsgo-dev/nsgo">NSGo</a> 构建的原生 Markdown 编辑器与命令行工具。文档始终保存在本地文件中。
</p>

<p align="center">
  <img src="../../apps/web/public/writing.png" alt="即墨的写作模式，带文档大纲、任务列表和表格">
</p>

## 功能

- 以行内格式编写 Markdown，或用 **⌘ /** 切换到源码。
- 用 **⇧ ⌘ F** 隐藏工具栏和大纲，进入专注模式。
- 编辑 UTF-8 文本和 LaTeX 源码，在本地阅读 PDF，审阅 Word 文档。
- 把摘录收进摘录本，添加批注，复制审阅过的 Markdown 交付稿。
- 将草稿与另一个文件或剪贴板对比，只应用选中的改动。
- 导出 HTML 或 PDF，并用内置的 `jimo` 命令行处理文档。
- 界面支持数十种语言，包括从右到左书写的文字。

[桌面版指南](../../apps/desktop/README.md)详细介绍格式、审阅、恢复、导出和 Mac 更新。网站上有[指南与快捷键](https://jimo.nsgo.dev/guide/)和[命令行生成器](https://jimo.nsgo.dev/cli/)。

## 安装

从 [Releases](https://github.com/nsgo-dev/jimo/releases/latest) 下载对应平台的文件，并与 `SHA256SUMS` 中同名文件的 SHA-256 摘要比对。macOS 用 `shasum -a 256 <file>`，Linux 用 `sha256sum <file>`，PowerShell 用 `Get-FileHash <file> -Algorithm SHA256`。

| 平台 | 安装包 |
| --- | --- |
| macOS | 已签名并公证的通用 DMG，支持 Intel 和 Apple 芯片。把 Jimo.app 拖到“应用程序”，再在访达中推出磁盘映像。 |
| Windows | x64 或 ARM64 安装程序。Windows 安装程序目前没有签名。 |
| Linux | x64 或 ARM64 的 Debian 软件包或压缩包。在解压目录中运行 `Jimo`。 |
| Android | 已签名的 ARM64 APK。 |
| iOS | 通过 TestFlight 分发，需要测试邀请。 |

## 快速开始

1. 按 **⌘ N** 新建文档，或把 Markdown、文本、LaTeX、PDF 或 Word 文件拖到窗口上。
2. 按 **⌘ /** 在渲染文档和 Markdown 源码之间切换。
3. 按 **⌘ S** 保存到本地文件。
4. 在 macOS 上要从终端使用命令行，把它链接到 `PATH` 中：

```sh
mkdir -p "$HOME/.local/bin"
ln -s /Applications/Jimo.app/Contents/MacOS/Jimo "$HOME/.local/bin/jimo"
export PATH="$HOME/.local/bin:$PATH"
```

```sh
printf '# Notes\n' | jimo new --stdin notes.md
printf '\nFirst draft.\n' | jimo append notes.md
jimo outline notes.md --json
jimo export notes.md -o notes.html
jimo open --source --line 3 notes.md
```

`open`、`outline`、`stats` 和 `export` 以 `-` 作为输入时从管道读取。运行 `jimo --help` 查看全部命令。

## 开发

Go 模块位于存储库根目录，需要 Go 1.27.5。构建和测试编辑器不需要 Node.js。

```sh
go test ./...
go vet ./...
go build -o dist/jimo ./apps/desktop
```

安装与 `go.mod` 版本一致的 [NSGo 命令行](https://github.com/nsgo-dev/nsgo)后，在有图形界面的 macOS 会话中运行原生测试并打包通用版应用：

```sh
nsgo test -target macos ./apps/desktop
nsgo build -target macos_universal -sign - -output "$PWD/dist" ./apps/desktop
```

网站需要 Node.js 26 和 pnpm 12.3.4。在根目录运行 `pnpm install --frozen-lockfile`，然后用 `pnpm dev` 启动网站，`pnpm test` 运行全部 Go 和网站检查，`pnpm build` 构建两个应用。

修改代码前先读 [ARCHITECTURE.md](../../ARCHITECTURE.md)，协作方式见 [AGENTS.md](../../AGENTS.md)。发布流程见[发布与更新](../../docs/architecture/releases.md)。

## 赞助

<a href="https://blacksmith.sh"><img src="../../.github/sponsors/blacksmith-powered-wob.png" alt="CI powered by Blacksmith" width="300"></a>

## 许可证

本存储库尚未为即墨本身提供许可证文件。随附的第三方组件保留各自的许可证：[Open Sans](../../apps/desktop/assets/fonts/OFL.txt) 采用 SIL Open Font License，[KaTeX](../../apps/desktop/assets/renderer/katex.LICENSE) 和 [Mermaid](../../apps/desktop/assets/renderer/mermaid.LICENSE) 采用 MIT 许可证，另见 [Mermaid 的声明](../../apps/desktop/assets/renderer/mermaid.NOTICES)。
