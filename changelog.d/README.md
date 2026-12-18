# Changelog fragments

Each pull request with a user-visible change adds a kebab-case Markdown file here, such as `keep-caret-after-paste.md`, instead of editing `CHANGELOG.md`.

```markdown
### Fixed

- Keep the caret after a paste on Linux. (#12 by @alice)
```

- Use only the Keep a Changelog headings `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` and `### Security`.
- Write one sentence per bullet, at most 120 characters before the references, describing what users notice.
- End each bullet with its issue and pull request numbers and their authors.

Releasing rewrites `CHANGELOG.md` from these files and deletes them.
