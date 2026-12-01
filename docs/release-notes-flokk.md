meshtastik is now **flokk**. The old name was too close to the Meshtastic trademark (#17). The tool works the same way.

- **Homebrew:** run `brew update && brew upgrade`. The `meshtastik` cask moves to `flokk`. New installs use `brew install --cask fiskeben/tap/flokk`.
- **Before upgrading:** run `meshtastik daemon stop`. Otherwise the old daemon keeps the node until it has been idle for a while.
- **Environment variables:** rename `MESHTASTIK_*` to `FLOKK_*` (`FLOKK_DEVICE`, `FLOKK_HOST`, `FLOKK_IRC_PASSWORD` and so on). The old names are no longer read.
- **Saved devices** move to the new config folder automatically on first run.
