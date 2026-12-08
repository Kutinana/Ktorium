# Ktorium

A desktop editor for [Ktory](https://github.com/Kutinana/Ktory) scripts. Ktory is a plain-text language for dialogue-driven games and visual novels; Ktorium is where you write in it.

Ktorium shows a script as a manuscript page, not as code. A preview beside it plays the story up to the line you are editing.

## What it does

- **Writing** hides tags and translations so you see speakers and lines. Speaker names autocomplete, including by pinyin and romaji.
- **Performance** shows the full script with tags drawn as labels. Edits go straight into the source.
- **Translation** puts each line next to its translation, for any language pair in the script.
- **Script** shows the plain source with syntax colors and line numbers.
- **Structure** draws sections, choices, jumps and calls as a map.
- **Projects** open a folder of scripts with a file sidebar, shared speaker declarations and chapter links.
- **Preview** follows the caret. Stage mode loads backgrounds, portraits and music from the project root or, for a standalone script, its folder.
- **History** keeps backups and snapshots you can compare line by line and restore.

Saving changes only the text you edited. Line endings, blank lines and spacing stay as you wrote them.

## Download

The first Alpha will support Apple silicon Macs running macOS 13 or later and Windows x64. Builds will be published on [ktory.ink](https://ktory.ink), with copies on GitHub Releases.

On Windows 10 or later, the setup EXE is recommended: it installs for the current user without administrator rights and registers `.ktr` files. Alternatively, extract the portable ZIP and launch `Ktorium.exe` directly, without installing or registering file associations.

## Build from source

You need Go 1.27.3 or later. No C toolchain is needed.

Windows:

```powershell
.\run.ps1
.\run.ps1 -Path .\samples\phosphorescence\phosphorescence.ktr
```

macOS:

```sh
sh ./run.sh
sh ./run.sh samples/phosphorescence/phosphorescence.ktr
```

Run the checks from the repository root:

```sh
go vet ./...
go test ./...
```

Normal builds use the embedded WebAssembly preview core and need no Rust toolchain. The macOS release includes a signed native preview helper built from the same Rust core. See [core/README.md](core/README.md).

A detailed handbook in Chinese is in [docs/guide.zh-CN.md](docs/guide.zh-CN.md). The design spec is in [docs/spec.md](docs/spec.md).

## License

Ktorium is licensed under [AGPL-3.0-only](LICENSE). Scripts you write with Ktorium are yours; the AGPL does not apply to them.

Third-party license texts are in [data/licenses](data/licenses). The sample story *Phosphorescence* in `samples/phosphorescence` is included for demonstration only. Its script text, portraits and music are © its author; each background image is © its own author.

See [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.
