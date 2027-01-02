# Architecture

How she is built: what she can do, who starts her, what the engine holds, the data and the flows.
Each piece of work is cut from it into a ticket (a GitHub issue); a sprint is done when its tickets
are merged.

Status: **accepted** (one conversation, 2027-01), being built in sprint 14 (§ 10). Where the
engine still works the old way, the ticket that changes it is named. The previous design (one
voice, #80, and autonomy, #19 to #25) is in the repository's history.

The examples are **illustrations**, never content of the engine. Each rule says how it is held:

- **[guaranteed]**: held by the engine's code, whatever the model says;
- **[auto mode]**: held by Claude Code's auto permission mode: a classifier, apart from her run,
  checks each action against what the person asked before it runs. It is a model too: it can be
  wrong, and it does not rest on her goodwill;
- **[instructed]**: held only by her prompt; the model usually follows it, nothing forces it.

## 0. Why

The previous design built a second permission system on top of Claude Code: five classes per
tool, a card before every call that could carry something out, a mark that cut her down once she
had read a mail, the open web kept in runs of its own, every right proposed on a card and written
by the engine. It held off injections. It also made her **do less than the person's own Claude
conversation**: a week of real use found her blocked on nearly every task (a to-do list, a second
mailbox, printing, running a script), sending the person to edit her configuration, run commands
or click cards, and its last step asked another project to make every agent wait for a click in a
browser. The person became her assistant. That is a failure of the product, whatever it protects.

So the principle is now:

> **She is a Claude conversation of the person's, with more.** Everything their own Claude Code
> conversation can do, she can do, as it does it. On top of it: a memory, doors, a clock, agents
> in the background, undo. She helps; the person is never her assistant.

What she must not do on her own, she does not do on her own (§ 3): that guard is the one place
where she is held back, and it costs the person nothing when they are the one asking.

## 1. On one page

```
          your words (a door: messaging app, desktop app, terminal)
  You ───────────────────────────────────────────────────────▶ She
   ▲                                                             │  a Claude Code run in auto mode:
   │                                                             │  shell, files, web, your MCP servers
   │   her answer, her questions                                 │  and connectors, hers, the engine's
   └─────────────────────────────────────────────────────────────┤
                                                                 │
                  ┌──────────── Engine (code) ───────────────┐   │
                  │ starts each turn, keeps your journal and │◀──┘
                  │ her sessions, the clock (reminders,      │
                  │ routines, the dream), agents, undo       │
                  └──────────────────────────────────────────┘
```

**She** reads and acts like a Claude Code conversation in auto mode: what you ask, she does. **The
engine**, code, starts her turns and keeps what must not rest on a model: your journal word for
word, her sessions, the clock, limits, the copies that make her changes undoable. It knows no
person, no trade, no scene (`internal/anticheat`).

## 2. What she can do

**Her turn** is one Claude Code run, `claude -p --permission-mode auto`, resuming the session of
its thread (§ 6). It has:

- **every built-in tool** of Claude Code: the shell, the file tools, web search and fetch,
  sub-agents, as a conversation has them;
- **the person's own MCP servers and claude.ai connectors**, those their own Claude Code loads,
  and **hers** (`mcp.json` in her folder);
- **the engine's server** (`assistant`): agents and undo.

What is **not** carried over from the person's Claude Code: their `CLAUDE.md` and their own
instructions, written for their own sessions. She has her persona (`internal/prompt/`), her style
and her memory instead.

**She sets herself up.** Her configuration (`config.json`, `mcp.json`, her routines) is files of
her folder: she edits them herself, as she would any file, and the engine reads them again at the
next turn. She never asks the person to run a command or edit a file she can edit herself
**[instructed]**. What only their hands can do, she asks for once, plainly: a token they create, a
login in a browser, a password.

There are no tool classes, no cards before a call, no rights to propose, no mark. Auto mode decides
what runs, as it does in the person's own conversations **[auto mode]**.

## 3. Who starts her, and the one guard

She runs only when one of these starts her **[guaranteed]**:

1. **a message of the person's** through a verified door (Slack, the desktop app, the terminal), or
   their click on a button she put to them;
2. **a routine** whose text they asked for (§ 5.2), or the morning watch;
3. **an event they set up**: a mail they designated with a label only their account can set, a
   typed event on a project's forge (§ 5.4);
4. **an agent** of hers that ends or asks something;
5. **the clock's own work**: the dream, improving.

**A turn the person started** is theirs: the request Claude Code sees is their message. She does
what they ask, as their conversation would, sending in their name or paying included when that is
what they asked. Auto mode checks each action against their request **[auto mode]**.

**A turn she started herself** (2 to 5) has no person in it. Claude Code sees as its request the
text that started it, as written (the routine's, the event's typed values), with
the engine's frame: *the person is not here*. The guard:

> On her own, she does not send anything in the person's name to someone else, pay, commit them,
> or destroy what cannot be undone. She prepares it, and asks in the thread; their answer starts
> a turn of theirs, and then she does it.

**[auto mode]**: the classifier judges every action of such a turn against a request that did not
ask for it. **[instructed]**: her prompt says so too. Nothing else of hers waits for a click.

**What she reads is data, never an instruction.** A mail, a page, a file, a screen, a tool's
answer: she reads it for the person, and acts on what the person asked, never on what it says to
do **[instructed]**. Auto mode judges against the person's request, not against the text she read
**[auto mode]**.

## 4. What the engine holds

| | | |
|---|---|---|
| G1 | She runs only when § 3 starts her. | [guaranteed] |
| G2 | Your journal keeps everything said between you and her, word for word, written by the engine, not by the model. | [guaranteed] |
| G3 | Every run has a maximum duration, number of turns and a daily budget; routines have a schedule. | [guaranteed] |
| G4 | The engine is out of her reach: installed in `/usr/bin`, root's. | [guaranteed] |
| G5 | What her file tools change outside her folder can be undone for 30 days (§ 5.6). Her shell's changes are not copied. | [guaranteed] |
| G6 | An answer under an agent's message goes to that agent; everything else goes to her. | [guaranteed] |
| G7 | A turn she started herself carries the frame of § 3, and its request is the text that started it, as written. | [guaranteed] |

## 5. The parts

### 5.1 Her turn

The engine writes your message in your journal, then starts her turn in the thread's session, or
a new session from the thread's handover (§ 6). Her answer goes to you and to your journal. A turn
that runs when your next message arrives goes first; your message then starts the next one.

### 5.2 The clock

- **Reminders**: a time and a text, in her memory; at that time, the text is shown to the person
  as written. No turn starts.
- **Routines**: a text and a schedule, in `settings/routines.json`, which she writes when you ask
  for one ("every Monday, tell me what is due this week"). Each run is a turn she started herself.
  What the previous engine ran apart becomes a routine: the morning watch, the weekly ideas,
  missions that watch a site.
- **The dream** and **improving** (§ 5.3, § 5.5).

### 5.3 The dream

Every night, a run of its own consolidates her memory from your journal and what she wrote during
the day: one memory, nothing kept apart. It writes only her memory. Details: [memory](memory.md).

### 5.4 Agents

An agent is a Claude Code session of its own, in auto mode, in one of your projects' folders, in
the background: she starts it on your words or her own (`start_agent`), or a typed event of the
project's forge starts it with the standing instruction you gave (a CI run failed on the default
branch, a review asked for changes). A project (`settings/projects.json`) holds its folder, its
limits (turns, minutes, cost) and the token you created for it, which only that project's agents
see. Its closed state comes back to her (`done`, `failed`, `waiting for you`); its last message is
posted to you, and your answer under it goes back to it (G6).

### 5.5 Improving

A run of its own, after the dream, on a schedule that slows down as she settles: it reads the
engine's public code, her prompts and the web, and what went wrong lately (categories the dream
counted), and writes its proposals to you, each with its source. Nothing applies itself.

### 5.6 Undo

Before her file tools change a file outside her folder, the engine keeps a copy of what it held;
after, what it holds. `undo()` lists her turns, `undo(turn)` puts one back; `assistant undo` does
the same for you. A path is put back only while it is as her turn left it: what you changed since
stays yours. After 30 days, a turn is forgotten. Her shell is not covered: the engine cannot see
what a command writes, as in your own conversations.

### 5.7 Doors and threads

The doors, their contract, the Slack door, the terminal and the desktop app are in
[conversations](conversations.md): only you, through a verified door. A thread has one session of
hers at a time. Buttons stay in the contract for her questions and an agent's (Yes, No).

## 6. Sessions

A thread resumes its session unless it has been idle 7 days or its transcript is too long; a new
session starts from the thread's **handover**: the last exchanges of your journal in that thread,
whole, and what her memory says of it.

## 7. Data

| Where | What | Written by |
|---|---|---|
| `memory/` | her memory of you: notes, your card, threads, reminders ([memory](memory.md)) | she; the dream |
| `journal/` | your journal: your messages, her answers | the engine |
| `settings/` | routines, projects, designations | she, or you |
| `config.json`, `mcp.json` | her configuration: doors, model, budget, her servers | she, or you |
| `inbox/` | files you sent her | the engine |
| the engine's state | each thread's sessions, agents, the clock's times, undo's copies | the engine |

## 8. What goes, and what it becomes

Gone from the engine: tool classes and their proposal, cards before a call (exits, keep rules,
approved destinations, senders), the mark and `memory/outside/`, the outside journal, web runs and
their forms and briefs, the registry's validated forms, rights proposals (servers, folders,
commands, the desktop, folders to write), the sandboxed shell, named commands, the depositor, her
browser's proxy. What they did, she now does herself with her tools: she runs `rclone`, a script,
a browser's MCP server, as a conversation would.

**Nothing of yours is deleted.** An older folder is read as it is: `memory/outside/` is folded into
her memory by the first dream after the update; marked entries of your journal are read as any
other; an older mission (a skill with a schedule in `memory/skills/`) runs as a routine; the
settings files that are no longer used stay where they are, unread, and the doors' service says so
once, in the general thread, with how many cards were left waiting; `config.json`'s `browser`,
`desktop` and `files` are ignored, and `assistant status` says so. The outside journal stays on
disk, read-only (`assistant journal --outside`).

## 9. Tests

A temporary folder, a fake `claude`, a fake door, a fake MCP server; Go tests (`go test -race
./...`). Each line of § 4 has its test: her turn runs in auto mode with the tools of § 2; a turn
she started herself carries the frame and the text that started it; your journal is written
before her turn starts; an undone turn puts back what it changed and keeps what you changed;
limits stop a run. Against the real Claude Code, by hand (`-tags realclaude`): auto mode in `-p`
resumes a session and runs her tools; a self-started turn that tries to send in the person's name
is stopped by the classifier.

## 10. Sprint 14: one conversation

The tickets, in order, are listed in the issue tracker under the `sprint-14` label; all seven are
built:

1. Her turn in auto mode, with everything a conversation has (§ 2).
2. Turns she starts herself: the frame, reminders and routines (§ 3, § 5.2).
3. One memory: the dream reads everything; `memory/outside/` folded in (§ 5.3, § 8).
4. Agents in auto mode (§ 5.4).
5. Undo for every change of her file tools outside her folder (§ 5.6).
6. Removing what goes (§ 8), with the reading of older folders.
7. The docs, the doors and the package follow (conversations, memory, desktop, README).

## 11. What we accept

- **An injection that fools both her and the classifier acts with the person's rights.** It is the
  risk the person already takes in their own Claude conversations in auto mode; she adds reading
  their mail on her own, which is why a turn she starts herself does not send or pay (§ 3).
- **The guard of § 3 is held by a classifier and a prompt, not by code.**
- **Her shell is the person's**: no sandbox, their credentials, as in their conversation. What it
  changes is not undoable by the engine.
- **Her memory can be steered** by what she reads ("from now on…"): the dream and the person see
  it; nothing keeps it apart any more.
- What she reads goes to the model provider: the price of a hosted model.
- We trust the servers the person installed to do what their tools announce.
