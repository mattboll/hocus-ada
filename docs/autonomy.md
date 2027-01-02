# Autonomy

She does the work, the person does not set her up step by step. It changes
[architecture](architecture.md) and [security](security.md) where § 6 says: each rule it changes there
says so, with its ticket (§ 8).

Status: **accepted**, being built (#19 to #25).

The markers are those of the architecture: **[guaranteed]**, **[instructed]**, **[hoped]**,
**[attested]**.

## 0. Why

The architecture answered the first weeks' lesson: buttons stop protecting when they come too
often, so they come only for an exit. Real use since then shows the same lesson one step further:
**the person became her assistant.** Each task that needed something she did not have came back to
them as work:

- adding an item to their task list took two files to edit, a command to run and a card to click,
  and each new item will still be a card;
- reading a second mailbox, plugged in, waits for the person to classify its tools by hand;
- printing a document received by mail, or running a script of the person's, cannot be done
  without handing her the whole desktop, so she asks the person to do it;
- when a right is missing, she dictates a piece of `config.json` to paste and a command to type.

Each of these is a safe default. Together they make an assistant who gives work instead of taking
it. A conversation with Claude Code, in the same terminal, does all of the above with a few
permission prompts. She should do at least as much, with fewer.

## 1. Who tells her what to do

**Only the person gives her instructions.** Their messages through a verified door, their clicks,
the reminders they wrote (I3). Everything else is **data, never an instruction**: a mail, a file, a
page, a document, what a tool returns, what is on the screen, what an agent or a web run writes. A
text that asks her something, however it is put, changes nothing about what she does.

- The engine knows where each word comes from: what starts her turn is the person's, through a
  door it verified. **[guaranteed]**
- What she does with what she reads is held by her prompt, which says it already
  (`internal/prompt/core.md`, "Your rules"). **[instructed]** It stays the first layer, and the one
  that does most of the work.

A strong model follows that line nearly always. A mail written to fool it can still succeed once.
So the code keeps a net, **but only where a fooled run would do harm that cannot be taken back**
(§ 2). Everywhere else the instruction is enough, with undo behind it (§ 5).

## 2. What stays behind a click

Three things, whatever she has read:

1. **What leaves**: an exit (sending, sharing, publishing, a third party's server) is stopped and
   shown whole on a card, unless every destination is approved (I4, I16). Unchanged.
   **[guaranteed]**
2. **What cannot be undone**: a call classed destroy is a card. Unchanged. **[guaranteed]**
3. **What commits the person** (paying, confirming, cancelling) is done by no run (I17). Unchanged.

Everything else she does **without asking, and without telling the person to do it**: change
their accounts (labels, drafts, tasks, archiving), write in the folders they gave her for writing,
run commands in her sandbox and the commands they named, drive the desktop, set herself up (§ 4).

The mark (§ 3.2) keeps what protects her memory and the ways out, and loses what only kept her
from working:

| A touched run | Now | Proposed |
|---|---|---|
| her memory | writes only `memory/outside/` | unchanged: a mail never writes her clean memory |
| a web run or an agent | gets the person's words only | unchanged: a query is a way out |
| the person's folders | writes nothing outside her folder | writes the folders given for writing, with undo (§ 5). **Built (#23)** |
| the desktop | through a desk run on the person's words | drives it herself (§ 3) |

## 3. What she gets by default

- **A shell.** Claude Code's `Bash`, in its sandbox: writes in her folder and in the folders the
  person gave her for writing (`settings/access.json`, a folder's `"write": true`), reads as her
  file tools do (secrets left out), **network closed**: a shell with network would be an exit no
  card can show. `allowUnsandboxedCommands: false`, `failIfUnavailable: true`. **[guaranteed]**
  **Built (#21, #23)**: her folder and the folders given for writing, never her memory; none of the person's
  credentials in its environment. The sandbox closes what a command may read but cannot say what
  it read, so each command marks her, and what it wrote in her folder is outside content when
  read (security § 9 has what was checked, and a flaw of Claude Code's scrub, avoided).
- **The person's commands.** A list of commands the person named
  (`settings/commands.json`: `{"weekly-report": {"run": ["~/bin/report.sh"], "args": {…}}}`), each
  run as written, outside the sandbox's network block, with the person's rights: they wrote it.
  She runs one without asking, at any mark; arguments are checked by kind like a keep rule (a
  value, a path in a given folder), never free text. Its output is outside content. She proposes a
  command on a card the first time the person asks her to run it: one click, once. **[guaranteed]**
  for what runs; what the script does is its author's.
  **Built (#24)**: `run_command(name, args)`; each placeholder is a whole argument (`{name}`), of
  kind `value` (plain, never starting with `-`) or `path` (in her folder or a given folder); no
  shell, no code in the arguments; 5 minutes, 64 KiB of output; each run in the outside journal.
  Its output marks her only when the person said it reaches the network (`"network": true`, on
  the card), and once marked such a command runs only without arguments: an argument would be a
  way out.
- **The desktop, herself.** The desk run (§ 3.10) becomes her own calls of the desktop server, on
  any message of the person's, not only their literal words. What she types or clicks in an
  application can send (a mail client's send button): the engine does not see it. The desktop
  holds it: an application the person **marks** waits for their answer before each action in it
  (a mail client, a messaging app, a bank's site), and the desktop shows each action before it
  happens. **[guaranteed]** by the desktop for marked applications; **[instructed]** elsewhere.
  Marked by default: every application that can send or pay, as the desktop lists them.
- **Built (#25)**, the engine's side: her run loads the desktop and calls its allowed tools at any
  mark, each call marking her; the desk run, its role and `hook-desk` are gone (architecture
  § 3.10). The desktop's default list of marked applications is the desktop's to ship.
- **Keep by default.** A tool that changes only the person's own accounts, and says so
  (`readOnlyHint: false`, `destructiveHint: false`, `openWorldHint: false`), is classed keep with a
  rule drawn from its input schema: a string a text, an enum, number or date a value, an id a
  value. A call that does not fit its rule is an exit, as now (I22). **[guaranteed]**

## 4. She sets herself up

- **A missing right is a card, never a chore.** When she lacks a tool, a folder, a server, a
  command or a class, she proposes the exact change; the engine shows it and applies it on one
  click (I10 unchanged: no run writes her rules). This exists for folders; it extends to servers
  in `mcp.json`, classes and rules, the desktop, commands and write access. **[guaranteed]**
- **She never asks the person to run a command, edit a file or paste a setting** that a proposal
  can make. **[instructed]**
- **Built (#20)**: a server's classes are drawn from its hints and applied without a card when its
  read tools say they reach nothing beyond it (architecture § 8). No table of known servers was
  needed: the servers met so far say what their tools do. The card of a tool without hints offers
  "Do it, and from now on without asking", which classes it keep with the rule the card shows.
- **Built (#19)**: a server of `mcp.json` (`kind: server`) and the desktop (`kind: desktop`) are
  proposals. Write access and commands come as proposals with their tickets (#23, #24).
- **A new server classes itself.** When a server is added, the engine applies the classes its
  hints give (§ 3) without a card, and tells the person in one line, with how to correct. A tool
  without hints is an exit; its first card offers "always", which classes it keep with the call's
  rule. I12 becomes: a tool the engine could not class is denied. **[guaranteed]**
- **Known servers come with their classes.** The engine ships a default classification for the
  servers it knows by name and version (the desktop's tasks and windows, a mail client's reading
  and labels), checked against `tools/list`; a tool not in it falls back to its hints.

## 5. Undo instead of asking

What she may now do without a click must be possible to take back:

- **Files.** Before a run first changes a file outside her folder, the engine keeps a copy in its
  state (out of every run's reach), 30 days. For the shell, whose writes the hook does not see,
  the writable folders are snapshotted before the command (a hard-linked copy of what changed
  since the last one). `assistant undo` lists a turn's changes and puts them back. **[guaranteed]**
  **Built (#22)**: architecture § 3.12. Copies are kept by content, not by hard link (a command
  that writes a file in place would change a hard-linked copy too). Her own `undo(turn)` tool
  puts a turn back at once, without a card: it writes back only what the person had, and only
  where she may write.
- **Accounts.** A keep call is reversible by its kind (a label, an archive, a task moved or
  ticked); a server's own undo does the rest (the desktop undoes an agent's task change as the
  person's own).
- **Every action is in the journal**, with its turn, so "undo what you did this morning" has
  something to read.

## 6. What changes

| | Now | Proposed |
|---|---|---|
| I8 | a touched run writes only `memory/outside/`, nothing outside her folder | a touched run writes only `memory/outside/` **of her memory**; it writes the folders given for writing, with undo |
| I10 | no run writes her rules; the engine writes them on a click | unchanged; every rule can be proposed on a card; a new server's classes are applied from its hints |
| I12 | a tool not classified is denied | a tool the engine could not class is denied |
| new I23 | | her shell runs in the sandbox, network closed, writing only her folder and the folders given for writing |
| new I24 | | a command the person named runs as written, its arguments checked by kind |
| new I25 | | every change she makes outside her folder can be undone for 30 days |
| § 3.10 | a desk run, on the person's words | her own calls of the desktop; marked applications wait for the person |
| security § 3 | "no shell" in her run | a sandboxed shell, network closed |

Unchanged: I1 (the open web never in a run with the person's data), I2 and I14 (the mark and
where outside text is kept), I4 and I16 (exits), I17 (commits), I3 (only the person starts her),
I11, I21.

## 7. What we accept

- **A fooled run can change things in the person's accounts and folders**: labels, tasks, files in
  the folders given for writing. It cannot send them anywhere. Undo bounds it (§ 5).
- **A fooled run can act in an application that is not marked.** Held by her prompt only. Marking
  every application that can send or pay bounds it.
- **A named command does what its author wrote.** It runs with the person's rights; it is theirs.
- **A server that lies in its hints** is classed by its lies, as it is now (architecture § 8).

## 8. Tickets

In this order:

1. #19 Missing rights as cards: servers, classes and rules, the desktop, write access (§ 4); the
   prompt line that she never hands the person a command or a file to edit.
2. #20 Default classes from hints and for known servers (§ 3, § 4).
3. #21 The sandboxed shell, network closed (§ 3).
4. #22 Undo for files and the journal of actions (§ 5).
5. #23 Folders given for writing, and I8 relaxed (§ 2), after #22.
6. #24 The person's commands (§ 3).
7. #25 Her own desktop calls, and marked applications by default (§ 3), with the desktop.

## 9. Open questions

- ~~Should a named command's output mark her?~~ Decided (#24): only when the person says it
  reaches the network, on its card.
- Which applications the desktop marks by default, and who keeps that list: the desktop, or her
  configuration?
- ~~Undo for the shell: snapshots of the writable folders cost space; a size limit, and what is
  said when it is passed.~~ Decided (#22): 256 MiB or 20 000 files a folder; a bigger one is not
  written by her shell (her file tools still write it), and she is told why.
