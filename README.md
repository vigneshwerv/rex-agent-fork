# agent-fork

Finds the coding agent running in a [Rex](https://www.superlogical.com/rex) pane and prints the command that forks its conversation. Supports Claude Code and Codex.

## Install

```sh
brew install vigneshwerv/tap/agent-fork
```

Or with Go: `go install github.com/vigneshwerv/agent-fork@latest`.

## Usage

```sh
agent-fork detect --block "$REX_BLOCK"
```

```json
{"agent":"codex","session":"01a25688-943e-73c2-a52f-ad18d3ed1413","cwd":"/Users/me/project","args":["fork","01a25688-943e-73c2-a52f-ad18d3ed1413"]}
```

Run `<agent> <args...> [prompt]` to start the fork. When the pane runs no supported agent, `detect` exits 1 and prints the reason on stderr.

## How it finds the session

1. The resume record the agent reports to Rex (`rex block call program_resume_records`), when its process is the pane's foreground program. Claude Code reports one.
2. Claude Code: `~/.claude/sessions/<pid>.json`.
3. Codex: Codex reports no resume record, and its shared app-server runs its hooks, so nothing ties the pane's process to a thread. `detect` takes the newest user thread in `~/.codex/state_<n>.sqlite` whose folder is the pane's folder. It prefers the thread named in the pane title, which Codex sets to `<thread name> | <folder>`.

Two Codex panes in the same folder with the same thread name are told apart only by recency.

## Requirements

`rex` on `PATH` or in `~/.local/bin`, and `sqlite3` for Codex (macOS ships it).
