# hocus-ada

A personal assistant who starts from nothing and learns everything from you. She runs on your
Claude subscription, through Claude Code: no API key.

- **She remembers everything**: a word-for-word journal, kept by the code; linked notes (people,
  projects, things, topics) that she keeps up to date.
- **She dreams**: every night, she tidies her memory, checks it against the journal,
  cross-references, and prepares leads.
- **She keeps watch**: every morning, she asks herself what you would want to know today, and
  tells you at the right time, by a notification. Most days: nothing.
- **She keeps the missions** you give her, and sets reminders.
- **She imagines**: once a week, ideas on the topics you approved for it.
- **She does what a Claude conversation does, and more**: her turns are Claude Code in auto
  mode, with the shell, the web, your MCP servers and connectors, and hers. On her own (a
  reminder, a routine, a mail you labelled) she prepares, and asks before sending anything in your
  name or paying ([architecture](docs/architecture.md), [security](docs/security.md)).

Nothing specific to anyone is written in the project: everything she knows, she learned from you,
and it lives in your own folder. She speaks your language; the project's code, prompts and docs
are in English.

## Getting started

You need Claude Code 2.1.322 or later (signed in to your account; she starts nothing on an older
one), git, `bwrap` and `socat` (the Linux sandbox of her background runs: the dream, improving),
and `notify-send`. On Debian or Ubuntu (amd64), install the package of the
[latest release](https://github.com/mattboll/hocus-ada/releases): the engine, the Slack door and
the desktop window, in `/usr/bin`. Elsewhere, or to follow `main`, [build it from
source](#build-from-source).

```sh
sudo apt install ./assistant_0.1.0_amd64.deb
assistant install ~/assistant          # her folder, empty
assistant chat ~/assistant             # talk to her
assistant clock install ~/assistant    # let her run on her own
```

She is a Claude Code conversation in auto mode, with more: whatever your own Claude conversation
can do (the terminal, your files, the web, your MCP servers and your account's connectors), she
does, plus her memory, her doors, a clock and agents. When you ask, she does it; she asks you only
for what needs your hands (a token to create, a sign-in in a browser). In a turn she starts
herself (a routine, the morning watch), she sends nothing in your name, pays nothing and destroys
nothing: she prepares it and asks you in the thread. What her file tools change outside her folder
can be taken back for 30 days (`assistant undo`, or ask her).

The clock is a systemd timer in your session, every minute: reminders, the watch (7:30), the
dream (3:00), imagining when you give it a schedule, her routines (ask her for one: a text and a
schedule), and a digest after each conversation. Times, language and the daily budget are in
`~/assistant/config.json` (`"daily_budget_usd": 0` is no limit).

You talk with her in threads, one per topic, each one picking up where you left it:
`assistant chat ~/assistant` opens the general thread, `assistant chat <thread> ~/assistant`
another one, and `assistant threads ~/assistant` lists them. How it works:
[talking to her](docs/conversations.md).

To talk with her from a messaging app, on your phone too, connect a door: Slack, for now. Create a
Slack app from `doors/slack/manifest.json` (api.slack.com/apps, "From a manifest"), install it in
your space, then `assistant door slack setup ~/assistant`: it asks for the app's two tokens (kept
in `~/.config/assistant/`, out of her reach) and starts the doors' service. Each thread gets its
channel; she writes there, and you answer there.

Without a messaging app, a desktop app is being tried: a window with her threads, her messages
and their buttons, on your computer only, with no account (docs/conversations.md § 8). The package
puts it among your applications and starts it at login; to make it her door:

```sh
assistant door desktop setup ~/assistant
```

She writes in the first door of `doors` in `config.json` that is ready: put `desktop` first to
have her write there.

She has the MCP servers of your own Claude Code (`~/.claude.json`), your account's connectors,
and hers, in `~/assistant/mcp.json`, which she may edit herself; hers win on a name both have.

To hand her a mail or a file with a gesture of yours (a label, say), ask her for a designation:
which server, which read tool, and where the identifiers are in its answer. The engine looks every
few minutes and gives her the identifiers; she then reads what she needs herself.

To let her start agents in a project of yours (a git repository: fix a test, open a pull request),
ask her for a project: she writes it (its folder, its default branch, its limits). Then create a
token for that repository only and save it with `assistant project token <project> ~/assistant`;
`assistant projects ~/assistant` shows them. An agent is a Claude Code session in auto mode, in
the background, in the project's folder, with that token and none of your other credentials. Its
last message comes to you in the thread, and your answer under it goes back to it.

After her dream, now and then (every day at first, then less often), she looks for how she could
do better: a web run that receives only public material (the categories of what went wrong,
her prompts, the engine's code) writes you proposals, each with its source. Nothing applies
itself: if you like one, tell her. Each proposal comes with **Kept** and **Not for me**, or
`assistant improve keep|refuse <id>` where your door has no buttons, so that she never proposes
the same thing twice. With `"improve": {"engine_proposals": "issue"}` in
`config.json`, proposals about the engine are kept as draft issues on your computer;
`assistant improve` lists them with the `gh issue create` line to run yourself.

To update, install the new package as the first one. The doors' service starts again on the new
engine once no exchange is under way, the window once you have put it in the tray, and the clock
runs the new engine at its next tick. `assistant version`, and the line above "Quit the window" in
the window's tray menu, give the version installed. After an upgrade that changes the services,
`assistant clock install --replace ~/assistant` and `assistant door install --replace ~/assistant`
write them again. A folder from an older version keeps working: what it no longer uses stays where
it is, and she tells you once (architecture § 8).

`assistant status` shows what she cost today; `assistant journal` prints your journal.

### Build from source

You need Go. The window is built with Fyne, which needs a C compiler and your system's graphics
libraries (on Debian or Ubuntu, `libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev`):

```sh
go install github.com/mattboll/hocus-ada/cmd/...@latest   # assistant, and the Slack door
cd doors/desktop/assistant-door-desktop && go install .   # the window, next to assistant
assistant-door-desktop setup ~/.config/assistant         # among your applications, at login
```

`packaging/deb.sh 0.1.0` builds the package from a clone, in `dist/`; a tag `v0.1.0` builds it
and attaches it to its release.

To move from a build from source to the package, once it is installed: remove what `go install`
and the window's setup wrote (`~/go/bin/assistant`, `~/go/bin/assistant-door-slack`,
`~/go/bin/assistant-door-desktop`, `~/.local/share/applications/assistant-desktop.desktop`,
`~/.config/autostart/assistant-desktop.desktop`,
`~/.local/share/icons/hicolor/scalable/apps/assistant-desktop.svg`), write the services again on
the new engine (`assistant clock install --replace ~/assistant`,
`assistant door install --replace ~/assistant`), then quit the window and open it again from your
applications.

## What is here

- `cmd/assistant/`: the command line, the doors' service and the undo hooks. `internal/`: the
  engine: runs (`run`), her turn (`turn`) and the engine's server in it (`operator`), the journal,
  the registry, memory, the clock and her routines (`clock`, `routine`), the dream, designations,
  projects and agents (`project`, `agent`), undo, improving (`improve`); her prompts are embedded
  (`internal/prompt/`).
- `doors/slack/`, `cmd/assistant-door-slack/`: the Slack door.
- `doors/desktop/`: the desktop app's door; its window (Fyne) is a module of its own,
  `doors/desktop/assistant-door-desktop/`.
- `docs/`: the design. [Architecture](docs/architecture.md), [security](docs/security.md),
  [memory](docs/memory.md), [talking to her](docs/conversations.md), [the desktop app](docs/desktop.md).
- `packaging/`: the Debian package (`deb.sh`, `nfpm.yaml`, the window's desktop entry).
- `internal/anticheat`: what the engine may not hold. Its words are kept outside the repository,
  which would publish them: a file named by `HOCUS_ADA_FORBIDDEN_WORDS`, a secret in CI.

## License

MIT.
