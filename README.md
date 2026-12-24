<h1 align="center">Jimo · 即墨</h1>

<p align="center">
  <strong>English</strong> |
  <a href="docs/readme/README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/nsgo-dev/jimo/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/nsgo-dev/jimo"></a>
  <a href="https://jimo.nsgo.dev/"><img alt="Website" src="https://img.shields.io/badge/Website-jimo.nsgo.dev-0969da"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev"><img alt="Website" src="https://img.shields.io/badge/Website-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="Sponsors" src="https://img.shields.io/badge/Sponsors-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  A native Markdown editor and command-line tool built with Go and <a href="https://github.com/nsgo-dev/nsgo">NSGo</a>. Your documents stay in local files.
</p>

<p align="center">
  <img src="apps/web/public/writing.png" alt="Jimo in writing mode with a document outline, a task list and a table">
</p>

## Features

- Write Markdown with inline formatting, or switch to the source with **⌘ /**.
- Hide the toolbar and outline for focus mode with **⇧ ⌘ F**.
- Edit UTF-8 text and LaTeX source, read and annotate PDFs locally and review Word documents.
- Collect excerpts into Clips, add notes and copy a reviewed Markdown handoff.
- Compare a draft with another file or the clipboard and apply selected changes.
- Export HTML or PDF, and script documents with the built-in `jimo` CLI.
- Use the interface in dozens of languages, including right-to-left scripts.

The [desktop guide](apps/desktop/README.md) describes formats, review, recovery, export and Mac updates in detail. The website has a [guide with shortcuts](https://jimo.nsgo.dev/guide/) and a [CLI command builder](https://jimo.nsgo.dev/cli/).

## Install

Download the file for your platform from [Releases](https://github.com/nsgo-dev/jimo/releases/latest) and compare its SHA-256 digest with the same filename in `SHA256SUMS`. Use `shasum -a 256 <file>` on macOS, `sha256sum <file>` on Linux and `Get-FileHash <file> -Algorithm SHA256` in PowerShell.

| Platform | Package |
| --- | --- |
| macOS | Signed, notarized Universal DMG for Intel and Apple Silicon. Drag Jimo.app to Applications, then eject the disk image in Finder. |
| Windows | x64 or ARM64 setup executable. Windows installers are currently unsigned. |
| Linux | x64 or ARM64 Debian package, or a tarball. Run `Jimo` in the extracted directory. |
| Android | Signed ARM64 APK. |
| iOS | TestFlight builds, by tester invitation. |

## Getting started

1. Press **⌘ N** to create a document, or drop a Markdown, text, LaTeX, PDF or Word file onto the window.
2. Press **⌘ /** to switch between the rendered document and its Markdown source.
3. Press **⌘ S** to save to a local file.
4. To use the CLI from a shell on macOS, link it onto your `PATH`:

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

Use `-` as the input for `open`, `outline`, `stats` or `export` to read from a pipe. Run `jimo --help` for all commands.

## Development

The Go module lives at the repository root and needs Go 1.27.5. The editor builds and tests without Node.js.

```sh
go test ./...
go vet ./...
go build -o dist/jimo ./apps/desktop
```

With the [NSGo CLI](https://github.com/nsgo-dev/nsgo) at the version in `go.mod`, run the native tests in a graphical macOS session and package the universal app:

```sh
nsgo test -target macos ./apps/desktop
nsgo build -target macos_universal -output "$PWD/dist" ./apps/desktop
```

The website needs Node.js 26 and pnpm 12.3.4. Run `pnpm install --frozen-lockfile` at the root, then `pnpm dev` to serve it, `pnpm test` to run all Go and website checks and `pnpm build` to build both apps.

Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) for how we work. Releases are described in [Releases and updates](docs/architecture/releases.md).

## Sponsors

<a href="https://blacksmith.sh"><img src=".github/sponsors/blacksmith-powered-wob.png" alt="CI powered by Blacksmith" width="300"></a>

## License

This repository does not yet include a license file for Jimo itself. Bundled third-party components keep their own licenses: [Open Sans](apps/desktop/assets/fonts/OFL.txt) under the SIL Open Font License, and [KaTeX](apps/desktop/assets/renderer/katex.LICENSE) and [Mermaid](apps/desktop/assets/renderer/mermaid.LICENSE) under MIT with [Mermaid's notices](apps/desktop/assets/renderer/mermaid.NOTICES).
