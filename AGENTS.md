# Jimo

Jimo is a native Markdown editor and CLI built with Go and NSGo, with a static website. Read [ARCHITECTURE.md](ARCHITECTURE.md) before coding, then the relevant subjects.

## Principles

- Documents belong to the user. Never write a file without an explicit save, and never send document text, filenames or paths over the network.
- Keep the boundaries in ARCHITECTURE.md: format providers stay window-independent, readers never change the file they opened, and export stays inside a sandboxed local browser.
- Every user-facing string goes through `apps/desktop/locales`; keep RTL layouts working.
- Prefer NSGo's own components and APIs over local workarounds, and remove workarounds once the pinned NSGo version fixes them.

## Working with the user

- Confirm before changing the update key or the Android signing key; installed apps need the same keys to accept updates.
- A request to publish a named version covers bumping both version fields, the release commit and the push to `main`. Requests to prepare a release, edit documents or record release rules do not.
- Keep the NSGo version in `go.mod` the single pin; CI installs the CLI from it.

## Verification

Run the commands in the README's Development section. For UI changes on macOS, also run `nsgo test -target macos ./apps/desktop` in a graphical session. ARCHITECTURE.md lists the optional PDF export tests.

## Documentation

- Update a document only when a fact its reader needs changes, and repair documents you touch instead of only appending.
- Write only what code and comments cannot show: purpose, boundaries and reasons, not names, fields, defaults or step-by-step behavior. Avoid labels that restate a heading or value.
- Keep each document within its budget (README 16 KiB, ARCHITECTURE.md 12 KiB, subjects 16 KiB, this file 4 KiB); check sizes after editing.
- Record user-visible outcomes in a kebab-case fragment under `changelog.d/`, never directly in `CHANGELOG.md`, as [its README](changelog.d/README.md) describes. Group related work into one fragment.
- At release time, rewrite `CHANGELOG.md` from the fragments as one flat, scannable section and delete them.
- Do not keep roadmap files; track planned work in GitHub Issues.
- Keep `README.md` and `docs/readme/README.zh-CN.md` equivalent. Everything else, including code comments, is English.
- `apps/desktop/README.md` is the user guide for the desktop app; keep contributor material in ARCHITECTURE.md.
- Keep documentation on the code branch and reconcile it during merges.
