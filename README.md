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
- **Nothing leaves without you**: she reads your mail, files and documents herself; what she
  reads marks her, and anything that would carry something out is stopped and shown to you
  whole, made only on your click, unless every destination is one you approved. The open web is
  read by web runs, on your words or a brief you clicked, which write to you, never to her. Her rules (skills, lists, settings) change only on your click, and Claude Code's sandbox
  holds every run ([architecture](docs/architecture.md), [security](docs/security.md)).

Nothing specific to anyone is written in the project: everything she knows, she learned from you,
and it lives in your own folder. She speaks your language; the project's code, prompts and docs
are in English.

## Getting started

You need Claude Code 2.1.322 or later (signed in to your account; she starts nothing on an older one), git, `bwrap` and `socat` (the Linux sandbox),
ripgrep (it reads the folders you give her for files that hold a secret), and `notify-send`. On Debian or Ubuntu (amd64), install the package of the
[latest release](https://github.com/mattboll/hocus-ada/releases): the engine, the Slack door and
the desktop window, in `/usr/bin`. Elsewhere, or to follow `main`, [build it from
source](#build-from-source).

```sh
sudo apt install ./assistant_0.1.0_amd64.deb
assistant install ~/assistant          # her folder, empty
assistant chat ~/assistant             # talk to her
assistant clock install ~/assistant    # let her run on her own
```

The clock is a systemd timer in your session, every minute: reminders, the watch (7:30), the
dream (3:00), imagining when you give it a schedule, the missions, and a digest after each
conversation. Times, language and the daily budget are in `~/assistant/config.json` (`"daily_budget_usd": 0` is no limit).

You talk with her in threads, one per topic, each one picking up where you left it:
`assistant chat ~/assistant` opens the general thread, `assistant chat <thread> ~/assistant`
another one, and `assistant threads ~/assistant` lists them. How it works:
[talking to her](docs/conversations.md).

What waits for your click (an approval, a call of hers to send, change or delete, a change to
her rules) also waits on the command line, for a door without buttons such as desktop
notifications or the terminal: `assistant approve`, `assistant exits`, `assistant deposits` and
`assistant rights` list it (`assistant rights show <id>` gives a proposal's exact difference to
its file), and `assistant approve yes|no <id>`, `assistant exits do|always|drop <id>`,
`assistant deposits deposit|drop <id>`, `assistant rights yes|no <id>` answer it, as a click
would.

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

To let her read your files, list their folders in `config.json`, `"files": ["~/Documents"]`:
she reads them, never writes there; your keys, her folder and the engine's are refused.

To let her reach your data through an MCP server (your mail, your drive), add it to
`~/assistant/mcp.json`, then `assistant tools propose <server> ~/assistant`: the engine asks the
server for its tools and shows you, through your door, which ones read and which ones write; your
click records it in `settings/tools.json`. A tool you have not classified, or that appeared since,
is never allowed. `assistant tools ~/assistant` shows where each tool stands. The connectors of
your Claude account go in `connectors.json`; `assistant tools connectors ~/assistant` learns their
tools from Claude Code.

To hand her a mail or a file with a gesture of yours (a label, say), ask her for a designation:
which server, which read tool, and where the identifiers are in its answer. The engine looks every
few minutes and gives her the identifiers only; she then reads what she needs herself.

To let her send (a mail, a quote request), classify your server's sending tool `exit`: she calls
it herself, the engine stops the call and shows it to you whole as a card, and makes exactly that
call on your click. A sender (`kind: sender`) tells the engine which of the tool's arguments are
the recipients: an address or a domain you approve (on her proposal, or with "don't ask again" on
a card) then receives without a click, and you are told in one line.

For a mission behind a login (a customer area, a statement to download), she has a browser of her
own, apart from yours: by default Playwright MCP, run with `npx` (install its browser once with
`npx playwright install chromium`); another one can be set in `config.json` under `"browser"`
(its command, with `{profile}`, `{downloads}` and `{proxy}`, the command to log in, the tools
she may use, and those refused by name). You log in for her, once per site: `assistant browser
login <the site's address> ~/assistant` opens it on her profile; `assistant browser ~/assistant`
shows where it stands, and `assistant browser check ~/assistant` lists the tools of its server. A
skill with `browser: yes` reaches only the domains it reads, through a proxy of the engine; what
she downloads lands in her `inbox/`. She never pays, orders or signs.

You may give her an MCP server that drives your own browser instead, knowing what you give up:
`"without": ["proxy", "profile"]` says it (architecture § 3.8, security § 6). Without the proxy,
the domains are only asked of her, not held; without her profile, she works with your sessions.
Such a browser is described whole in `config.json`:

```json
"browser": {
  "command": ["node", "/path/to/your-browser-mcp/index.js"],
  "tools": ["navigate", "click", "type", "get-page", "scroll", "go-back"],
  "deny": ["evaluate", "get-console", "get-tabs", "switch-tab"],
  "without": ["proxy", "profile"],
  "downloads": "~/Downloads"
}
```

To have a mission's file put away (in a folder of your drive), ask her for a resource that names
the tool that writes it, and a skill that says `deposits: <resource>`. With `"write": "free"` the
engine deposits each file and tells you; with `"write": "click"` it asks you first. A file is
deposited once.

To update, install the new package as the first one. The doors' service starts again on the new
engine once no exchange is under way, the window once you have put it in the tray, and the clock
runs the new engine at its next tick. `assistant version`, and the line above "Quit the window" in
the window's tray menu, give the version installed. After an upgrade that changes the services,
`assistant clock install --replace ~/assistant` and `assistant door install --replace ~/assistant`
write them again.

To let her start agents in a project of yours (a git repository: fix a test, open a pull request),
ask her for a project: its folder, its default branch, its domains, the commands it may run
without asking (its tests), its limits, and what goes out without asking you (pushing a branch,
opening a pull request; never merging unless you say so). Then create a token for that repository
only and save it with `assistant project token <project> ~/assistant`; `assistant projects
~/assistant` shows them. The agent works in the background, in the project's folder, with that
token and none of your credentials; what the policy does not allow asks you through your door. Its
last message comes to you in the thread, and your answer under it goes back to it.

After her dream, now and then (every day at first, then less often), she looks for how she could
do better: a web run that receives only public material (the categories of what went wrong,
her prompts, the engine's code) writes you proposals, each with its source. Nothing applies
itself: if you like one, tell her. Each proposal comes with **Kept** and **Not for me**, or
`assistant improve keep|refuse <id>` where your door has no buttons, so that she never proposes
the same thing twice. With `"improve": {"engine_proposals": "issue"}` in
`config.json`, proposals about the engine are kept as draft issues on your computer;
`assistant improve` lists them with the `gh issue create` line to run yourself.

`assistant status` shows what she cost today; `assistant journal [--outside]` prints a journal.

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

- `cmd/assistant/`: the command line, the doors' service and the hooks. `internal/`: the engine:
  runs and their floor (`run`), her turn (`turn`, `operator`), the mark (`mark`), exits and keep
  rules (`exit`, `keep`, `destination`, `send`), web runs and forms (`reader`, `form`), rights, the
  journals, the registry, memory, the clock, the dream, the missions, the desktop in her run (`desk`),
  projects and agents (`project`, `agent`), improving (`improve`); her prompts are embedded
  (`internal/prompt/`).
- `doors/slack/`, `cmd/assistant-door-slack/`: the Slack door.
- `doors/desktop/`: the desktop app's door; its window (Fyne) is a module of its own,
  `doors/desktop/assistant-door-desktop/`.
- `docs/`: the design. [Architecture](docs/architecture.md), [security](docs/security.md),
  [memory](docs/memory.md), [talking to her](docs/conversations.md), [the desktop app](docs/desktop.md), [autonomy](docs/autonomy.md).
- `packaging/`: the Debian package (`deb.sh`, `nfpm.yaml`, the window's desktop entry).
- `internal/anticheat`: what the engine may not hold. Its words are kept outside the repository,
  which would publish them: a file named by `HOCUS_ADA_FORBIDDEN_WORDS`, a secret in CI.

## License

MIT.
