# Ktorium releases

Pushing a tag such as `v0.1.0-alpha.3` starts the [Release workflow](../.github/workflows/release.yml). It verifies the checked-in preview core, embeds newly built WASM, tests the editor, and builds the release packages with the exact tag displayed in About. GitHub publishes the release as soon as the Windows packages succeed. The notarized macOS DMG and experimental Linux packages are uploaded to the same release as their respective checks finish. Tags with a prerelease suffix become GitHub prereleases.

| Platform | GitHub Release asset |
| --- | --- |
| macOS 13 or later on Apple silicon | `Ktorium-v0.1.0-alpha.3-macos-arm64.dmg` |
| Windows 10 or later, x64 (installer, recommended) | `Ktorium-v0.1.0-alpha.3-windows-amd64-setup.exe` |
| Windows 10 or later, x64 (portable ZIP) | `Ktorium-v0.1.0-alpha.3-windows-amd64.zip` |
| Ubuntu 24.04, x86-64 (experimental installer) | `Ktorium-v0.1.0-alpha.3-linux-amd64.deb` |
| Linux x86-64 with GTK 3 (experimental archive) | `Ktorium-v0.1.0-alpha.3-linux-amd64.tar.gz` |

## Apple signing setup

Set the following Actions secrets on `Kutinana/Ktorium`. The runner imports the signing certificate into a temporary keychain and verifies the signing identity. The packaging step signs the native helper and app with Hardened Runtime, then signs the DMG. The release workflow staples and validates the DMG after Apple accepts the submission. Apple generates tickets for the signed app and its helper as part of notarizing the DMG. [GitHub keychain setup](https://docs.github.com/en/actions/how-tos/deploy/deploy-to-third-party-platforms/sign-xcode-applications) · [Apple packaging guidance](https://developer.apple.com/documentation/xcode/packaging-mac-software-for-distribution)

| Secret | Value |
| --- | --- |
| `MACOS_DEVELOPER_ID_P12` | Base64 of a password-protected `.p12` that includes the Developer ID Application certificate and its private key |
| `MACOS_DEVELOPER_ID_PASSWORD` | Export password for that `.p12` |
| `MACOS_NOTARY_KEY` | Base64 of an App Store Connect Team API key (`.p8`) that can submit to the notary service |
| `MACOS_NOTARY_KEY_ID` | App Store Connect API key ID |
| `MACOS_NOTARY_ISSUER_ID` | App Store Connect API issuer ID |

Use a Team API key from App Store Connect for notarization. Once the five secrets are set, use **Run workflow** on **Release** with a version such as `v0.1.0-alpha.1` to check signing, notarization and stapling. A manual run uploads the macOS DMG as a workflow artifact. Tag pushes publish the release with the Windows packages and add the DMG once notarization succeeds. [App Store Connect API keys](https://developer.apple.com/documentation/appstoreconnectapi/creating-api-keys-for-app-store-connect-api)

For a tag release, Actions stores the signed DMG before submitting it to Apple. It saves the submission UUID, originating run, commit and DMG checksum in a separate artifact. Both artifacts expire after 30 days. Once the GitHub Release exists, the notarization workflow checks Apple for up to 15 minutes. If Apple is still processing, a scheduled run checks again at minutes 9, 24, 39 and 54 of each hour (UTC). If GitHub misses a scheduled run, open **Finalize macOS notarization** in Actions and select **Run workflow**. Set `source_run_id` to check a single Release run, or leave it blank to scan all pending submissions. The workflow also scans once when its definition changes on `main`.

A check with no ready submissions succeeds. When Apple accepts a DMG, a macOS job verifies the original checksum, staples and validates it, and uploads it to the original tag. It deletes the temporary artifacts after verifying the uploaded attachment. When Apple rejects a submission, the workflow records the notarization log and clears the pending artifacts before reporting the failure.

For local builds and manual test packages, the packaging script waits up to two hours. Use **Run workflow** with an existing submission UUID to read its status.

The bundle identifier is `ink.ktory.ktorium`. This Developer ID build uses the identifier in `Info.plist` and has no provisioning-profile dependency. The macOS package includes the arm64 `ktory-core-host` preview helper and signs it inside `Contents/Helpers` before signing the app. If the helper fails to start, the editor uses the embedded WASM interpreter. [Apple nested code signing](https://developer.apple.com/library/archive/technotes/tn2206/)

For local packaging, use a native shell on an Apple silicon Mac running macOS 14 or later with Python 3.12. The build tools are only needed on the packaging machine. Ktorium still runs on macOS 13 or later.

```sh
(cd core && rustup toolchain install)
python3.12 -m venv dist/dmg-tools
source dist/dmg-tools/bin/activate
python -m pip install --require-hashes -r packaging/macos/requirements.txt
sh scripts/package-macos.sh v0.1.0-alpha.1 dist/release
```

By default the script saves only the DMG. It leaves any existing `Ktorium.app` in the output directory untouched. To keep one local copy across builds, quit it and pass the same path each time.

```sh
sh scripts/package-macos.sh --update-app "$HOME/Applications/Ktorium.app" v0.1.0-alpha.4 dist/release
```

After saving the verified DMG, the script installs the app at that path or swaps in the new build. It refuses to replace a running copy, a different application or a symbolic link. If the local update fails, the DMG remains available for manual installation. Use a separate destination for local builds if you also use the notarized release.

The app and volume icons share `packaging/macos/ktorium_logo.png`. Keep the arrow in `background.svg` aligned with the icon centers in `dmg-settings.py`. Open the DMG in Finder to check that the app appears on the left and the Applications link on the right.

## Windows packaging

Local Windows packaging requires Go and Inno Setup 6 (`winget install JRSoftware.InnoSetup`). The packaging script locates ISCC automatically; set the `ISCC` environment variable to its executable path for a custom installation.

```powershell
.\scripts\package-windows.ps1 -Tag v0.1.0-alpha.1 -OutputDirectory dist/release
```

The script builds both the per-user installer and the portable ZIP. Neither requires Go or Rust on the user's machine.

### Microsoft Store

Every release tag, including a prerelease such as `v0.1.0-alpha.4`, builds a separate unsigned x64 MSIX as the workflow artifact `release-windows-msix`. Pushing a prerelease tag **also sends an update to the regular Store listing**. The GitHub release remains a prerelease.

About, the Windows executable and the download names keep the Git tag. The [MSIX identity](../scripts/msix/version.ps1) maps `alpha.N` to `0.1.N.0` and `beta.N` to `0.2.N.0`. For example, `v0.1.0-alpha.4` produces `0.1.4.0` and `v0.1.0-beta.1` produces `0.2.1.0`. Keep N increasing within each series, up to 65535. Retries, manual runs and build metadata leave these versions unchanged.

Other tags keep the [Release workflow run number](https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#github-context) split across the middle components of `1.x.y.0`. The [Store revision](https://learn.microsoft.com/en-us/windows/apps/publish/publish-your-app/package-version-numbering) stays zero. Once a higher series ships, the Store cannot update users to a lower series.

For a local packaging check, install the Windows SDK with MakeAppx and MakePri. Set `MAKEAPPX_DIR` if you need to specify the SDK's x64 tools directory.

```powershell
.\scripts\package-msix.ps1 -Tag v0.1.0-alpha.4 -ReleaseRunNumber 6 -OutputDirectory dist/release
```

`scripts/msix/identity.json` holds the Partner Center identity of the Store product (ID `9P0THN36MFJ7`); keep it in sync with **Product identity** there. Microsoft Store signs and distributes the package. Store builds deliver updates through Microsoft Store, as shown in About.

After the first listing is published, add the Entra application to **Partner Center → Account settings → User management → Microsoft Entra applications** and assign it the **Manager** role. Set `MICROSOFT_AZURE_AD_TENANT_ID`, `MICROSOFT_AZURE_AD_APPLICATION_CLIENT_ID`, and `MICROSOFT_AZURE_AD_APPLICATION_SECRET` in GitHub Actions. The secret must contain the client secret value. The MSIX submission API uses those three credentials. The connection check can also report whether `MICROSOFT_PUBLISHER_ID` contains the numeric Seller ID needed by Microsoft's CLI.

Run **Microsoft Store** manually in Actions to check access, list published package versions, and see whether a submission is pending. Only the tag workflow passes the MSIX for certification. The workflow skips a build already published or sent to certification, including when the Store has set the fourth version component. A different pending submission, an unfinished draft, or a lower MSIX version stops the Store job. If Microsoft creates a draft and a later step fails, use the logged submission ID to inspect it in Partner Center before retrying. The Windows, macOS, and Linux assets on GitHub Release can publish while Store packaging or submission is pending or has failed.

## Linux packaging (experimental)

The [Linux workflow](../.github/workflows/linux-package.yml) uses the MyGo version pinned in `go.mod` to build both packages on Ubuntu 24.04 x86-64. It checks the SHA-256 sums, installs the `.deb` through APT, checks the desktop entry and `.ktr` MIME type, and launches both packaged executables under Xvfb. Each must open the test script and paint its background in Stage. The Test workflow runs these checks ahead of the next tag and retains both packages as a workflow artifact. The Linux downloads are experimental. Wayland, input methods, and audio still require a desktop test.

Install the `.deb` on Ubuntu 24.04 with `sudo apt install ./Ktorium-*-linux-amd64.deb`, or extract the archive into a new directory and run `./ktorium` from there. The archive needs GTK 3 and a PulseAudio or ALSA client library for audio. Users can install a newer `.deb` over the old version and verify downloads against `Ktorium-<tag>-linux-amd64-SHA256SUMS.txt`.

## Update feed

The Release workflow attaches `beta.json` for a prerelease or `stable.json` for a stable tag. The JSON points to the tagged GitHub Release. The `ktory-home` site in `Kutinana/Ktory` reads public releases at `/editor/<channel>.json`. It offers an update to each desktop platform once the matching download is available. No cross-repository write token or per-release website commit is required.

Check the website after its deployment and confirm the JSON carries the published release version and download URL.

```sh
curl --fail --silent --show-error --location -A 'Ktorium/v0.1.0-alpha.3 (darwin)' https://ktory.ink/editor/beta.json
```

## Install check

1. On a clean Apple silicon Mac, download the DMG, move `Ktorium.app` to Applications and double-click it. Verify Gatekeeper accepts the notarized download and the app launches without Go or Rust.
2. Download the tag's source archive and extract `samples/phosphorescence` with its assets. Drag `phosphorescence.ktr` into Ktorium and verify that it opens, accepts an edit and previews on stage. Also open a `.ktr` through Finder to check the file association.
3. Open About. Confirm the displayed tag and, roughly five seconds after the window begins its startup tasks, a successful Beta update check. The current version should report up to date when the feed lists the same version.
4. On Windows x64, run the setup EXE. Confirm it installs without an administrator prompt and adds Ktorium to the Start menu. Double-click a sample `.ktr` file: check that it opens in Ktorium and displays the document icon in Explorer. Confirm the sample can be edited and previewed, and About shows the release tag.
5. With the installed Ktorium running, install a newer build over it. Leave an unsaved edit open. Confirm Setup closes the running editor, upgrades in place and preserves user settings, and that reopening the script offers the unsaved edit as a recovery draft. Uninstall Ktorium from Settings › Apps and confirm the program, shortcuts and its file association are removed, while user settings and scripts remain.
6. Also extract the portable ZIP and launch `Ktorium.exe` directly; it does not register shortcuts or file associations.
