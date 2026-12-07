# Working in a ViDE project

ViDE is a 2D game platform: ViDE Studio edits a project, `vide-run` plays it.
A project is a folder. Its main scene is `project.vide.json`; other files:

- `*.vide.json` — documents: scenes (`"type": "scene"`), objects (reusable
  building blocks under `game/objects/`), maps (under `game/maps/`), UI themes
  (under `game/themes/`).
- `*.tdsl` — TrueDSL scripts (usually under `scripts/`), attached to nodes by
  their `script` field.
- `*.vimg` — Vimg pictures (palette pixels, frames, layers, animations); `.png`
  works too. Nodes show them through `texture`.
- `*.vtune` — Vtune songs (channels of simple waves, patterns of notes);
  `*.wav/.ogg/.mp3` — sounds.

## How to work

1. Look first: `list_files`, `scene_tree`, `read_file` of the scripts involved.
   Read an example script of the project before writing a new one: follow its
   style.
2. Change with the narrowest tool: `edit_file` for a few lines of a script,
   the `node_*` tools for scenes (never rewrite a whole scene with
   `write_file`), `image_*` for pictures, `song_*` for music.
3. Check: `check_project` after every change; then `playtest` to see that the
   game really does what was asked (hold keys, wait, look at shared variables,
   objects and screenshots). A change is done when the playtest shows it.
4. Every write is saved in the autosave history (branch `vide/autosave`); the
   person reviews and accepts the changes into their own branch. Never accept
   for them unless asked.

## Scene documents

JSON, written canonically by the tools. Top level: `version`, `type`,
`image_mode` (`pixel` or `normal`), `tile_size`, `view` `{"w","h"}` (the world
size the camera shows), `tick_rate` (60, 90 or 120 steps a second),
`ui_scale`, `true_pixel`, `project` `{"true_pixel"}` (main scene only), `map`,
and `scene` — the root node.

A node: `name`, `kind`, `x`, `y` (whole pixels, relative to the parent), `w`,
`h`, `color` (`#rrggbb`), `texture` (project path), `tag` (group name for
scripts: `touch "coin"`, `count("coin")`), `script`, `text`, `font_size`,
`template` (a prototype for `spawn`, not in the running scene), `ref` (Instance:
the object document it places), `body` / `shape` (physics), `ui` (UI props),
`children`.

Kinds: `Node` (a group), `Sprite` (a rectangle: color or texture), `Text`,
`Instance` (a copy of an object document), `Body` (a solid group: things
collide with it; `move and slide` stops on it), `Collider` (a shape of a Body),
`Chunk` (maps). UI kinds live under a `Canvas`: `Panel`, `Label`, `Button`,
and more; a UI node is placed by `ui.anchors` `[left, top, right, bottom]`
(fractions of the parent, 0..1) and `ui.offsets` (pixels from those anchors),
so a HUD label pinned to the top left has anchors `[0,0,0,0]`.

## TrueDSL in short

Indentation is one Tab per level (never spaces). `#` starts a comment.

```
shared score = 0          # one variable for the whole game
var speed = 90            # this object's variable

when start                # once, when the object appears
	print "hello {name}"

when update               # every step
	if key right is held
		move right by speed per second
	if touching("enemy")
		restart scene

when key space pressed
	jump()

when touch "coin"         # began touching an object with this tag
	destroy other
	score += 1
	play sound "coin.wav"

when message "win"
	show

to jump()                 # a command of your own
	vy = -270
```

- `per second` divides by the tick rate, and it applies to the whole
  expression before it: write `vy += gravity per second`, not
  `vy = vy + gravity per second` (that divides `vy` too).
- Properties of the object are plain names (`x`, `y`, `width`, `visible`,
  `text`, `flip`, `angle`...); of others through a dot: `other.x`,
  `find("hero").visible = no`. Booleans are `yes` / `no`; `nothing` is empty.
- Text inserts values with braces: `"Coins: {coins}"`.
- Movement: `move left by 3`, `move to 10, 20`, `slide to x, y in 0.5 seconds`,
  `move and slide by dx, dy` (for bodies: stops on solids, sets `on_floor`,
  `on_wall`, `on_ceiling`).
- Objects: `spawn "Bullet" at x, y`, `destroy`, `find("name")`, `all("tag")`,
  `count("tag")`, `distance(a, b)`.
- Flow: `if / else if / else`, `repeat 3 times`, `while`, `for each i in 1 to 10`,
  `wait 2 seconds`, `send "msg" with value`, `go to scene "level2"`,
  `restart scene`, `remember "best" as score` / `recall("best", 0)` (0 when nothing was remembered).
- Camera and light: `camera_to(x, y)`, `camera_follow(obj)`,
  `set_darkness(0.8)` and the `light` property of objects.
- Names of builtins (`distance`, `count`, `random`...) cannot be variable names.

Call `vide_docs` with topic `reference` for the complete, current list of
words, functions and properties.
