# Jimo architecture

Jimo is one Go binary that is both a native NSGo editor and a command-line tool, plus a static website. The editor opens one document per window, keeps all document data in local files and the app data directory, and delegates PDF reading, Word parsing and PDF export to isolated packages or external processes.

## Code map

| Path | Responsibility |
| --- | --- |
| `apps/desktop` | `package main`: CLI entry, editor window, document formats, commands, clips, review, recovery, export and Mac updates |
| `apps/desktop/internal/pages` | PDF snapshots and exact page selections: PDFKit on Apple platforms, PDFium in WebAssembly elsewhere. PDFium also writes annotations everywhere except iOS |
| `apps/desktop/internal/word` | DOCX reader that extracts visible body text and builds an unbound Markdown copy |
| `apps/desktop/locales` | Translation YAML files and the generated `catalog_gen.go` |
| `apps/desktop/assets` | App icon, embedded Open Sans and the compressed KaTeX and Mermaid renderers |
| `apps/web` | TanStack Start website, prerendered for GitHub Pages |
| `.github` | Release and website workflows and their packaging scripts |

## Boundaries

- `main` runs the CLI first; only a bare launch, `open` or `new` without a path starts the editor. Other commands never create recovery checkpoints.
- A format provider in `formats.go` decodes and, only when it can preserve the original, encodes a document. Decoding stays independent of the window.
- The host owns dialogs, destination checks, disk-change detection, recovery and the clips notebook. File associations live in `nsgo.yaml`, and `TestFormatAssociations` keeps them in sync.
- Format IDs are persisted in recovery drafts; never renumber them.
- `desk.go` owns what the process has only one of: file and quit events, update checks, the UI language and, on macOS, the menu bar. It outlives every window. A window must not register app-wide handlers or send the shared menu itself.
- NSGo shows the menu sent last, whichever macOS window is in use, so the desk follows the main window through AppKit. The headless tests cannot see this. Run `TestNativeWindowMenus` with `JIMO_TEST_ACTIVATE=1` after changing it; the test takes the focus.
- A path belongs to one window at a time. Ask the desk before opening, saving over or renaming to a path.
- `commands.go` owns command labels, shortcuts, visibility, target resolution and native menus. A stale callback must check that its window and document are still in front.
- PDF annotations are appended to the bytes that were opened, never to an earlier result, and read back before the file is replaced. PDFKit must not write: its rewrite drops reply threads, opacity, attachments and metadata, and adds the account name.
- The page image keeps showing a PDF's own marks until one is edited, so untouched marks look as their author left them. PDFKit reads and PDFium writes the same mark by its position among marks of its kind; the writer refuses when the two disagree.
- Annotations save into a copy until the user has written to that path. A signed PDF is never rewritten in place.
- `internal/word` has no way to save a document, and the Word and PDF readers never fetch external parts or follow external links.
- Positions cross three units: editors use UTF-16, Goldmark uses bytes, and recovery stores UTF-8 Markdown byte ranges so drafts survive editor changes. PDF drafts store annotation edits against the digest of the file on disk, never the PDF itself.
- Clip review edits a separate copy. It never changes the manuscript, notes or collected excerpts.
- PDF export, math and diagrams run in a local Chrome or Chromium with a temporary profile and restricted network. The exporter rejects remote images, raw HTML and unsupported destinations, and inspects the printed PDF before writing.
- Writes check the file on disk first and replace it through a temporary sibling.
- Clips, navigation history and recent files refer to documents by path. A rename updates them together, never replaces an existing file, and refuses a path that other clips cite.
- Sharing hands the saved file to the system's share sheet on an explicit command. Jimo itself never transmits documents.
- Format providers are trusted Go code shipped with the app. There is no plug-in loader or compiler service.

## Core flows

**Launch.** `runCLI` parses arguments. Opening a file hands its path to a running editor, which shows it in its own window; piped input, `--line`, `--wait`, `--format` and presentation flags start a separate instance instead because a file handoff cannot carry them. Files chosen or dropped together in one window queue until the user opens or dismisses each.

**Editing.** The rendered editor and source editor share one Markdown byte buffer and one undo history. Switching views maps the selection to the same occurrence or stays in the current view when it cannot.

**Export.** `typeset.go` renders HTML, `preflight.go` measures it at the printable width, Chrome prints it, and `glyphs.go` checks the PDF for missing glyphs before the file is written.

**Quit.** The desk settles one unfinished window, closes it and requests the quit again, so work started while another window was asking is not missed.

**Updates.** On macOS the app checks for new releases daily; [Releases and updates](docs/architecture/releases.md) explains the two update paths.

## Data and state

- Documents are the user's own files. Jimo writes them only on an explicit save.
- NSGo storage holds the language, layout, up to eight recent paths and update-check state.
- One private JSON checkpoint per window lives under `Drafts` in the app data directory. Normal saves clear it once nothing is outstanding.

## Verification

`go test ./...` covers formats, CLI, clips, review, recovery, selection mapping and the readers. `nsgo test -target macos ./apps/desktop` drives the native window and needs a graphical session. `JIMO_TEST_PDF=1 go test -count=1 ./...` adds PDF export when Chrome or Chromium is installed; `JIMO_CHROME` points at its executable. CI also runs the Go tests on Windows and the portable PDF reader on Linux. Pagination, fonts and RTL layout still need a manual look.

Translations live in `apps/desktop/locales`. Edit the YAML with `en.yaml` as the source, keep parameter names, Markdown, shortcuts and CLI flags intact, run `nsgo i18n` in `apps/desktop` with the NSGo CLI matching `go.mod`, and commit the regenerated `catalog_gen.go`. Package sections translate NSGo's shared controls for languages NSGo does not ship; drop them when NSGo adds its own.

To refresh the bundled renderers, run `go generate .` in `apps/desktop` with npm installed; the script checks pinned package hashes.

## Subjects

| Document | When to read |
| --- | --- |
| [Releases and updates](docs/architecture/releases.md) | Changing versions, release CI, signing or Mac update distribution |
