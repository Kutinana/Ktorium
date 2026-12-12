<p align="center">
  <img src="cmd/ktorium/about_logo.png" alt="Ktorium logo" width="96" />
</p>

<h1 align="center">Ktorium</h1>

<p align="center">
  <i>A native desktop script editor built for <a href="https://github.com/Kutinana/Ktory" target="_blank">Ktory</a></i>
</p>

<p align="center">
  <a href="https://ktory.ink/en/">Website</a> ·
  <a href="https://github.com/Kutinana/Ktorium/releases">Releases</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/writing-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/writing-light.png" />
    <img src="docs/screenshots/writing-light.png" alt="Ktorium Writing view alongside a live preview" width="100%" />
  </picture>
</p>

[Ktory](https://github.com/Kutinana/Ktory) is a script language for visual novels and narrative-oriented games. Ktorium keeps code noise out of your way, by giving you a refined space to focus on the story while previewing how it truly plays on stage.

---

## A Quiet, Structured Workflow

Drafting, staging, localization, and reviewing branches all ask for a different kind of focus. Ktorium brings them together in a single `.ktr` file and one editor:

| View | When to use it |
| --- | --- |
| **Writing** | Hides everything outside the script so you can stay immersed in a tactile, distraction-free manuscript. |
| **Performance** | Shows the full staged script with visual cue tags—edit directly and see the results right away. |
| **Translation** | Places any pair of languages side by side, with one-click jumps to the next untranslated line. |
| **Script** | Plain-text source with syntax highlighting and line numbers for fine-grained edits and batch work. |
| **Structure** | Automatically maps sections, choices, jumps, and calls so you can read your story's shape at a glance. |

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/performance-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/performance-light.png" />
    <img src="docs/screenshots/performance-light.png" alt="Ktorium Performance view with stage preview" width="100%" />
  </picture>
</p>

## Built for Real Writing

- **Live Preview & Stage**: Powered by the built-in Ktory engine, previewing your script just as it runs in-game. Automatically loads backgrounds, portraits, music, and sound effects, with adjustable text speed and auto-advance hold time.
- **Multi-File Project Workspaces**: Open an entire script folder to switch chapters from the sidebar, share speaker declarations across files, resolve cross-file section jumps, and catch naming conflicts in real time.
- **Ready-to-Hand Script Inspectors**: Speaker management, language settings, full-file static diagnostics, an asset browser, per-section word and dialogue statistics, and custom tag manifests—keeping your script clean as you write.
- **Peace of Mind While Drafting**: Auto-save, crash draft recovery, backups on save, and manual snapshots with line-by-line diffs, partial restore, and full rollback.
- **Native App, Effortless Feel**: Built with Go and a native graphics backend. Measured at **0.2 ms** per keystroke on a 10,000-line script.

## Download

Alpha builds for **Apple silicon Macs (macOS 13 or later)** and **Windows x64** are available on [GitHub Releases](https://github.com/Kutinana/Ktorium/releases).

On Windows 10 or later, the setup EXE is recommended: it installs for the current user without administrator rights and registers `.ktr` files. Alternatively, extract the portable ZIP and launch `Ktorium.exe` directly, without installing or registering file associations.

Experimental **Ubuntu 24.04 x86-64** builds are distributed on GitHub Releases as a `.deb` installer and a `.tar.gz` archive. Install the `.deb` with `sudo apt install ./Ktorium-*-linux-amd64.deb`. The archive can be extracted and run directly on a system with GTK 3 installed.

## License

Ktorium is licensed under [AGPL-3.0-only](LICENSE). **Scripts you write with Ktorium are entirely yours; the AGPL does not apply to them.**

- Third-party license texts are in [data/licenses](data/licenses).
- The sample story is included for demonstration only. Its script text, portraits, and music are © its author; each background image is © its own author.
- Contributions are welcome—please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.
