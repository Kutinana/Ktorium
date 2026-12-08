# Ktorium releases

Pushing a tag such as `v0.1.0-alpha.1` starts the [Release workflow](../.github/workflows/release.yml). It verifies the checked-in preview core, embeds newly built WASM, tests the editor on macOS and Windows, and builds both packages with the exact tag displayed in About. GitHub publishes after both packages succeed. Tags with a prerelease suffix become GitHub prereleases.

| Platform | GitHub Release asset |
| --- | --- |
| macOS 13 or later on Apple silicon | `Ktorium-v0.1.0-alpha.1-macos-arm64.dmg` |
| Windows x64 | `Ktorium-v0.1.0-alpha.1-windows-amd64.zip` |

## Apple signing setup

Set the following Actions secrets on `Kutinana/Ktorium`. The runner imports the signing certificate into a temporary keychain and verifies the signing identity. The packaging step signs the native helper and app with Hardened Runtime, then signs, notarizes and staples the final DMG before upload. Apple generates tickets for the signed app and its helper as part of notarizing the DMG. [GitHub keychain setup](https://docs.github.com/en/actions/how-tos/deploy/deploy-to-third-party-platforms/sign-xcode-applications) · [Apple packaging guidance](https://developer.apple.com/documentation/xcode/packaging-mac-software-for-distribution)

| Secret | Value |
| --- | --- |
| `MACOS_DEVELOPER_ID_P12` | Base64 of a password-protected `.p12` that includes the Developer ID Application certificate and its private key |
| `MACOS_DEVELOPER_ID_PASSWORD` | Export password for that `.p12` |
| `MACOS_NOTARY_KEY` | Base64 of an App Store Connect Team API key (`.p8`) that can submit to the notary service |
| `MACOS_NOTARY_KEY_ID` | App Store Connect API key ID |
| `MACOS_NOTARY_ISSUER_ID` | App Store Connect API issuer ID |

Use a Team API key from App Store Connect for notarization. Once the five secrets are set, use **Run workflow** on **Release** with a version such as `v0.1.0-alpha.1` to check signing, notarization and stapling. A manual run uploads the macOS DMG as a workflow artifact. Tag pushes publish the release after both platform jobs succeed. [App Store Connect API keys](https://developer.apple.com/documentation/appstoreconnectapi/creating-api-keys-for-app-store-connect-api)

The packaging log prints Apple's submission UUID as soon as the upload succeeds. The runner waits up to two hours for a result. If that wait times out, Apple continues processing. Use **Run workflow** with the submission UUID to check its status without uploading another package.

The bundle identifier is `ink.ktory.ktorium`. This Developer ID build uses the identifier in `Info.plist` and has no provisioning-profile dependency. The macOS package includes the arm64 `ktory-core-host` preview helper and signs it inside `Contents/Helpers` before signing the app. If the helper fails to start, the editor uses the embedded WASM interpreter. [Apple nested code signing](https://developer.apple.com/library/archive/technotes/tn2206/)

For local packaging, run these commands from a native shell on an Apple silicon Mac. The installed app needs neither Go nor Rust.

```sh
(cd core && rustup toolchain install)
sh scripts/package-macos.sh v0.1.0-alpha.1 dist/release
```

## Update feed

The Release workflow attaches `beta.json` for a prerelease or `stable.json` for a stable tag. The JSON points to the tagged GitHub Release. After publication, put the matching file in the separate `Kutinana/Ktory` repository at `website/public/editor/<channel>.json`. The `ktory-home` Vercel production project deploys that site from Ktory `main`.

Check the website after its deployment and confirm the JSON carries the published release version and download URL.

```sh
curl --fail --silent --show-error --location https://ktory.ink/editor/beta.json
```

## Install check

1. On a clean Apple silicon Mac, download the DMG, move `Ktorium.app` to Applications and double-click it. Verify Gatekeeper accepts the notarized download and the app launches without Go or Rust.
2. Download the tag's source archive and extract `samples/phosphorescence` with its assets. Drag `phosphorescence.ktr` into Ktorium and verify that it opens, accepts an edit and previews on stage. Also open a `.ktr` through Finder to check the file association.
3. Open About. Confirm the displayed tag and, roughly five seconds after the window begins its startup tasks, a successful Beta update check. The current version should report up to date when the feed lists the same version.
4. On Windows x64, extract the ZIP and open `Ktorium.exe`. Confirm a GUI window opens, the sample can be edited and previewed, and About shows the release tag.
