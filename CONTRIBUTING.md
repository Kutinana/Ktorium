# Contributing

Bug reports, ideas and pull requests are welcome. Report bugs in [Issues](https://github.com/Kutinana/Ktorium/issues).

Problems with the Ktory language itself (syntax, what a script does when it runs) belong in the [Ktory repository](https://github.com/Kutinana/Ktory).

## Licenses

| Part | License |
| --- | --- |
| Ktorium (everything not listed below) | [AGPL-3.0-only](LICENSE) |
| Third-party data in `data/` | Its own licenses, collected in [data/licenses](data/licenses) |
| MyGo Vorbis test tone in `testdata/stage/tone.ogg` | [MIT](data/licenses/mygo.txt) |
| Sample story *Phosphorescence* in `samples/phosphorescence` | For demonstration only. Script text, portraits and music © its author; background images © their respective authors |

Scripts you write with Ktorium are yours. The AGPL does not apply to them.

## Contributor agreement

By opening a pull request you agree to the following for your contribution:

1. You wrote it, or have the right to submit it.
2. It is licensed under the license of the part it changes, as listed above.
3. You also grant the Ktorium maintainer a perpetual, worldwide, royalty-free and irrevocable license to use, modify and relicense it under other terms, including commercial licenses. You keep your copyright.

Point 3 lets the project change licenses later, or offer a separate commercial license, without asking every past contributor.

## Before you open a pull request

- Run `go vet ./...` and `go test ./...`.
- If you changed `core/`, also run `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings` and `cargo test` there, then rebuild the embedded core (see [core/README.md](core/README.md)).
