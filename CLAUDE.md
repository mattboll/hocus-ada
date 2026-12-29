# CLAUDE.md

Guidance for AI agents working in this repository.

## Project

hocus-ada: a personal assistant who starts from nothing and learns everything from the person she
works for. She runs on their Claude subscription through Claude Code (an engine in Go, prompts
embedded in it, in `internal/prompt/`), talks through doors (Slack for now, a direct conversation, a desktop widget
later), and keeps her memory in her own folder (`~/assistant`), never in this repository. MIT.

It started as `~/github/secretaire` (its history is kept here). It is a project of its own,
separate from hocus-panda (the desktop) and hocus-owl (the mail client), which it uses through
their MCP servers.

Read, in this order: [README.md](README.md), [docs/architecture.md](docs/architecture.md) (the
roles, the invariants, the data and the flows), [docs/security.md](docs/security.md), then the
note of what you work on ([memory](docs/memory.md), [conversations](docs/conversations.md),
[the desktop app](docs/desktop.md), [autonomy](docs/autonomy.md)). Her
persona is `internal/prompt/core.md`, with a part per role beside it.

## How we work

- **Nothing is built before its design is accepted** by the maintainer: docs/architecture.md,
  then a ticket (a GitHub issue) with its spec for each piece of work.
- **Security is held by code or by Claude Code, never by the model's goodwill**
  (docs/security.md). A rule that only a prompt holds is written as such (`[instructed]`), not
  claimed as a guarantee (`[guaranteed]`).
- **Nothing leaves without the person, and what a run has read decides what it may do**
  (docs/architecture.md § 1): every exit is stopped, shown whole on a card and made by code on their
  click, unless every destination is approved; a run that read outside content writes only
  `memory/outside/`, nothing outside her folder, and gives no words of its own to an agent or to
  the web.
- **The anti-cheat rule**: nothing specific to a person or a scene enters the engine
  (`cmd/`, `internal/`, `doors/`), nor, the repository being public, anything it tracks (the
  license names its author). The words are kept outside the repository, which would publish
  them: the file named by `HOCUS_ADA_FORBIDDEN_WORDS` (the `FORBIDDEN_WORDS` secret in CI), checked
  by `internal/anticheat`; add words to it, never remove one. Without it the test is skipped:
  set it before you commit.
- Ask when a product or design choice is unclear; do not guess.

## Hard rules

- **Never touch the live assistant.** Her folder (`~/assistant`), her services
  (`assistant-clock`, `assistant-doors`), her Slack app and tokens (`~/.config/assistant/`) are
  the maintainer's. Tests run on a temporary folder with a fake `claude` and a fake door.
- Never read the maintainer's real memory, mail or documents to test something.
- Stop processes by exact PID, never by pattern; delete files by explicit path.

## Language and commits

- Everything in the repository is in English and generic: code, prompts, commits, the README and
  the design notes in `docs/`. Examples are illustrations that fit anyone, never the maintainer's
  own case.
- Commit messages: `area: what changes`. No attribution trailers (`Co-Authored-By`,
  `Claude-Session`, "Generated with…") in commits or pull requests.

## Commands

```sh
go test -race ./...               # the Go engine: fake claude, temporary folders
                                  # with HOCUS_ADA_FORBIDDEN_WORDS set, the anti-cheat test runs
gofmt -l . && go vet ./...
go test -tags realclaude -run Real -v ./internal/run/   # the real Claude Code, a few cents; by hand
```
