# rex-agent-fork

Finds the coding agent running in a [Rex](https://www.superlogical.com/rex) pane and prints the command that forks its conversation. Supports Claude Code and Codex.

## Install

```sh
brew install vigneshwerv/tap/rex-agent-fork
```

## Usage

```sh
rex-agent-fork detect --block "$REX_BLOCK"
```

```json
{
  "agent": "codex",
  "session": "01a25688-943e-73c2-a52f-ad18d3ed1413",
  "cwd": "/Users/me/project",
  "args": ["fork", "01a25688-943e-73c2-a52f-ad18d3ed1413"]
}
```

Run `<agent> <args...> [prompt]` to start the fork.

## How it finds the session

| Agent | Source | Fork command |
| --- | --- | --- |
| Claude Code | The resume record Claude Code reports to Rex (`rex block call program_resume_records`) for the pane's foreground process. When there is none, `~/.claude/sessions/<pid>.json`. | `claude --resume <id> --fork-session` |
| Codex | The newest user thread in `~/.codex/state_<n>.sqlite` whose folder is the pane's folder. Threads named in the pane title, which Codex sets to `<thread name> \| <folder>`, come first. Codex reports no resume record, and its shared app-server runs its hooks, so nothing else ties the pane's process to a thread. Two Codex panes in the same folder with the same thread name are told apart only by recency. | `codex fork <id>` |

## Requirements

`rex` on `PATH` or in `~/.local/bin`, and `sqlite3` for Codex (macOS ships it).
