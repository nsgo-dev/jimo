# Releases and updates

Jimo ships one desktop version to five targets from the `Release` workflow. This subject explains how a version becomes a release, which credentials each target needs and how installed Mac apps learn about new versions.

## Versioning

`version` in `apps/desktop/nsgo.yaml` and the CLI `version` in `apps/desktop/cli.go` must change together. Use `MAJOR.MINOR.PATCH` without a leading `v`; release tags add the `v`. Packaging checks that the bundle version and `Jimo --version` both match.

## Release workflow

Pull requests that touch the app, its scripts or the module build every target without signing credentials and never receive release secrets.

On a push to `main`, the workflow publishes only when the desktop version is greater than the highest stable tag, so an unchanged version is a no-op and an existing version is never rebuilt. It tests on Windows, macOS and Linux, packages macOS, Windows, Linux and Android, and checks every public file against the checksums its build job recorded before writing `SHA256SUMS`. It tags the tested commit only if `main` has not moved, and refuses to attach files to an existing tag. Run the workflow on `main` to retry a failed build before publication.

After GitHub publication, a separate job signs the iOS build and uploads it to TestFlight. A failed upload can be retried with **Re-run failed jobs** on the original run; each attempt uses a new build number. Tester invitations and external beta review remain manual.

The `Website` workflow deploys the site after `Release` completes on `main`, including when only TestFlight failed, and can be run manually to redeploy. Its build reads the latest stable release and fails if an expected installer or `SHA256SUMS` is missing, so the prerendered download links stay valid without the GitHub API.

## Credentials

| Target | Secrets | Constraint |
| --- | --- | --- |
| macOS | `MACOS_CERTIFICATE`, `MACOS_CERTIFICATE_PASSWORD`, `APPSTORE_API_KEY_P8`, `APPSTORE_API_KEY_ID`, `APPSTORE_API_ISSUER_ID` | Developer ID signing and notarization |
| Android | `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD` | PKCS#12 keystore with alias `jimo`; one password for key and store. Keep the original key so updates install. |
| iOS | `IOS_DISTRIBUTION_P12`, `IOS_DISTRIBUTION_P12_PASSWORD` and the App Store Connect key | App record for `dev.nsgo.jimo` |
| Mac updates | `NSGO_UPDATES_KEY` | Only when a public update key is pinned |

Windows installers are unsigned.

## Mac updates

Every Mac build offers **Check for Updates…** and an automatic daily check. Which component answers depends on whether `updates.key` in `nsgo.yaml` holds a public key.

Without a key, the app itself polls the latest stable GitHub release and shows a notice that opens the release page. It never downloads an installer and sends no document data.

With a key, the release maintainer stores the matching secret as `NSGO_UPDATES_KEY` (create the pair with `nsgo keygen`), and packaging selects the `direct` channel. NSGo's built-in updater then owns the schedule, notes, download, installation and restart, and the page checker stays off. The build writes a signed `nsgo-update.yaml` manifest for the DMG, with recent commit subjects as its notes, and `nsgo publish preflight updates` verifies it against the final notarized DMG before it joins the release.

A configured release fails if the key or manifest is missing or invalid. No Jimo release shipped Sparkle, so the release writes no legacy appcasts.

Keep the secret out of the working tree, keep the same key across releases so installed apps can verify their successors, and keep it separate from the Apple signing identity.

Upgrading from a build without the direct updater needs one manual installation.
