# The AI agent, videx and MCP

ViDE has an AI agent that works inside a game project, and the same set of
tools is open to any other agent through MCP. There are three ways in:

| Where | What |
|---|---|
| ViDE Studio, panel **AI** | chat with the agent; history of saves; review; MCP switch |
| `videx` (terminal) | the agent, the tools one by one, the history, an MCP server |
| MCP | Claude Code, Cursor, Codex or any MCP client uses the tools (and, from the studio, its window) |

## Setting up the model

Any service with an OpenAI-compatible chat API: OpenAI, OpenRouter, DeepSeek,
Mistral, a local Ollama / llama.cpp / LM Studio. In the studio: AI → Settings
(Test checks the connection). In the terminal: `videx setup`.

Ready presets (address, models, prices, how to switch thinking off for commit
messages):

| Preset | Address | Models |
|---|---|---|
| `deepseek` | https://api.deepseek.com | `deepseek-flash` (sees images), `deepseek-v4-pro` |
| `qwen` (Singapore) | https://dashscope-intl.aliyuncs.com/compatible-mode/v1 | `qwen3.7-plus`, `qwen4-max` (both see images), `qwen3.8-flash` |
| `qwen-us` (Virginia) | https://dashscope-us.aliyuncs.com/compatible-mode/v1 | the same |
| `qwen-cn` (Beijing) | https://dashscope.aliyuncs.com/compatible-mode/v1 | the same |

```
videx setup deepseek            # Flash
videx setup qwen qwen4-max
```

Without a key in the settings the preset reads `DEEPSEEK_API_KEY` or
`DASHSCOPE_API_KEY`; a key from the environment is never written to the file.
Qwen keys are per region. The thinking of DeepSeek (on by default) is kept in
the conversation and sent back, as its API requires when tools are used. The settings live in
`<config dir>/vide/agent.json` (readable only by you); the variables
`VIDE_AI_BASE_URL`, `VIDE_AI_MODEL` and `VIDE_AI_KEY` override them.

```json
{
  "base_url": "https://api.deepseek.com/v1",
  "api_key_env": "DEEPSEEK_API_KEY",
  "model": "deepseek-chat",
  "vision": false,
  "mode": "ask",
  "max_steps": 40,
  "budget_tokens": 2000000,
  "price_in": 0.27, "price_out": 1.1, "budget_money": 2
}
```

- `vision`: the model sees pictures (screenshots, Vimg images). Without it the
  agent looks at pictures as a grid of characters and at the game through the
  list of objects.
- `mode`: `ask` (default) — the agent changes files freely (every change can be
  undone through the history) and asks before deleting or accepting a review;
  `auto` — never asks; `read` — only looks.
- Limits: `max_steps` tool rounds per request, `budget_tokens` and
  `budget_money` for a whole session (prices are per million tokens).

## The tools

`videx tools` lists them. In short:

- files: `list_files`, `read_file`, `write_file`, `edit_file`, `search_text`,
  `delete_file`. Scripts are compiled after every write and the errors come
  back at once; a `.vide.json` that would not load is not written.
- scenes (structural editing, written in the canonical format): `scene_tree`,
  `node_get`, `node_set`, `node_add`, `node_remove`, `node_move`,
  `scene_settings`. Nodes are named by paths of names: `level/coin[2]`.
- Vimg: `image_info`, `image_view` (PNG and/or a text grid), `image_new`,
  `image_paint` (a grid of characters with a legend), `image_draw` (pixels,
  lines, rectangles, ellipses, flood fill, recolor), `image_edit` (frames,
  layers, animations, palette, size).
- Vtune: `song_view`, `song_new`, `song_pattern`, `song_set`. Notes are text,
  one token per sixteenth: `C4`, `F#3:60` (volume), `.` holds, `-` silence,
  `|` bar line.
- checking: `check_project` (all scripts compile, all scenes load and run);
  `playtest` (plays the game without a window, exactly and repeatably: hold
  keys, wait, look at objects and shared variables, take screenshots).
- history: `history_pending`, `save_checkpoint`, `history_log`,
  `history_show`, `history_restore`, `review_diff`, `review_accept`,
  `review_revert`.
- knowledge: `vide_docs` (`guide`: how a project is made; `reference`: every
  TrueDSL word, generated from the checker's own tables).
- the studio window (only when the studio serves MCP or runs the agent):
  `studio_screenshot`, `studio_click`, `studio_drag`, `studio_scroll`,
  `studio_type`, `studio_key`, `studio_open`.

Sandbox: the tools reach only the project folder (os.Root: no `..`, no
absolute paths, no links), run no programs (git aside) and reach no network.

## History of saves and review

Every save — Ctrl+S in the studio, a request done by the agent, `videx save`,
`videx watch` — becomes a commit on the branch `vide/autosave`. The commits are
made with a separate index: your branch, your index and your files are never
touched. If the project is inside a bigger repository (an engine checkout), only
the project's folder goes into the saves.

The message: the AI reads the diff and writes it. Without an AI the studio asks
you for a name in the AI panel ("Later" keeps the changes for the next save);
`videx save` asks in the terminal; an MCP client writes its own with
`save_checkpoint`.

Review: everything that differs from your branch (HEAD) waits for review. In
the studio, AI → Review lists the files (Open, Revert), and the lines of an open
script that changed are marked green in the gutter (deleted lines red). Accept
makes one ordinary commit on your current branch — with all files or the
ones you name — and nothing outside the project. In the terminal:

```
videx review                 # the diff
videx accept -m "Double jump"  [files...]
videx revert scripts/hero.tdsl
videx log
```

Nothing is lost: a revert or a restore first saves the present version.

## videx

```
videx                    # chat in the terminal (in the project folder or below it)
videx ask "add a double jump to the hero"
videx -C ~/games/forest check
videx playtest '{"actions":[{"op":"press","key":"right"},{"op":"wait","seconds":3},{"op":"shot"}]}'
videx tool image_view '{"path":"assets/coin.vimg","mode":"grid"}'
videx watch              # save to the history whenever files change
```

## MCP

stdio (the client starts it):

```json
{ "mcpServers": { "vide": { "command": "videx", "args": ["-C", "/path/to/game", "mcp"] } } }
```

`-read-only` offers only the tools that change nothing.

HTTP on this computer: `videx mcp -http 127.0.0.1:7801`, or in the studio
AI → MCP (or `vide-studio -mcp`) at `http://127.0.0.1:7802/mcp` — the studio's
server also has the window tools, so an outside agent can see and use the
editor. Every request needs `Authorization: Bearer <token>`; the token is in
`<config dir>/vide/mcp-token` (made on first use, readable only by you).
Requests from web pages of other sites are refused, and the server never
listens beyond 127.0.0.1.
