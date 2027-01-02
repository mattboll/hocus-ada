# Architecture

How she is built: the roles, what each one reads and does, the data, the flows, and what the code
guarantees. Each piece of work is cut from it into a ticket (a GitHub issue); a sprint is done when
its tickets are merged.

Status: **accepted** (one voice, #80), built. **Autonomy** ([autonomy](autonomy.md), #19 to #25)
is accepted and being built: where it changes a rule below, the rule says so, with its ticket.

The examples (sorting documents, buying something and booking someone to install it, a document
received by mail) are **illustrations**, never content of the engine. Each rule says how it is
held:

- **[guaranteed]**: held by code (the engine, or Claude Code's permissions and sandbox), whatever
  the model says;
- **[instructed]**: held only by a prompt; the model usually follows it, nothing forces it;
- **[hoped]**: what we expect from a strong model, without any rule;
- **[attested]**: held by your word, given on a click that says what it rests on; the engine
  cannot check it (a connector's sharing).

## 0. Why

What the first weeks of real use taught us:

- **A conversation loaded everything**: her MCP servers, the account's connectors, the tools that
  act. The person's data, the outside world and the means to send were in one context; only the
  permission buttons held the line.
- **Buttons stop protecting** when they come too often: nearly every request was approved. Twice,
  the same run read a third party's message and then acted on it (a draft addressed to recipients
  taken from that message, a form filled from it).
- **She changed her own rules**: added a server to her configuration and edited the engine, each
  step approved, in a conversation that also had the mailbox.
- **She could write to the person's other Claude sessions** (`ListAgents`, `SendMessage`), which
  have no sandbox.
- **The engine guessed what a tool does from its name**; a server described as read-only could
  archive mail.
- **The outside came back to the one who acts**: background messages fed back into the
  conversation, the nightly dream copying web prices into memory as facts, a journal that keeps
  word for word what every run read.
- **The journal was not reliable**: missing replies, a lost day, truncated reports.

A first answer split her in two: an operator that acted and read nothing from outside, and readers
that read and could not act, passing typed values between them. It held, and it was a burden: you
answered a reader's question in the flow, the operator got your answer without having seen the
question, and you carried messages from one to the other. Asking her closed questions through a
reader only moved the burden.

The risk the split held off can be held at the one place where harm happens: **what leaves**. An
injection is harmful when one run holds three things at once: your private data, text written by a
stranger, and a way out. Here she reads everything, as Claude Code does, and **the way out goes
through the engine**: every exit is stopped, shown to you whole, and made by code after your click.
Buttons come only for an exit, a few a day at most, and the card is written by the engine from the
exact call, not by her: what you approve is what goes. § 11 says what changed.

## 1. On one page

```
          your words (a door: messaging app, terminal, desktop app)
  You ─────────────────────────────────────────────────────▶ She   reads your mail, files and
   ▲                                                          │    resources (which marks her);
   │                                                          │    writes her memory, reminders
   │                                            every call    │
   │                                            of hers       ▼
   │  a card: the exact call       ┌────────── Engine (code) ──────────┐
   ├───────────────────────────────┤ holds the mark, checks keep rules,│
   │  Do, Drop ───────────────────▶│ stops every exit and makes it on  ├──▶ out: the exact call
   │                               │ your click, or at once when every │
   │                               │ destination is approved           │
   │                               └───┬──────────────┬────────────┬───┘
   │                                   ▼              ▼            ▼
   │  text, quoted as outside      web runs         agents       a desk run
   └────────────────────────────  (your words,    (your words   (your words)
                                   a topic,        or a card)
                                   or a card)
```

You hear one voice. **She** reads your mail, your files and your resources herself, keeps her
memory and acts in her folder. **The engine**, code, starts every run, records what each one read
(the mark), stops every call that would carry something out and makes it only on your click, unless
its every destination is one you approved. **Web runs** read the open web on a brief that is your
words, hers while her conversation has read nothing from outside, or a topic you approved; they
never hold your data. **Agents** work in
your projects, protected like your own sessions. **A desk run** drives your desktop on your words.

The principle: **nothing leaves without you, and what a run has read decides what it may do.** A
run that read outside content keeps what it writes apart (`memory/outside/`), does not write outside
her folder, and gives no words of hers to an agent or to the web. Whatever a run read, an exit goes
only on your click, as the engine shows it. This is the "lethal trifecta" Simon Willison describes,
broken on its third leg, the way out, by code.

## 2. Invariants

What the code holds, whatever the model says. Each one has a test (§ 12).

| | Invariant | |
|---|---|---|
| I1 | The open web is never in a run that holds your data. Her run loads no server of the web family, no `WebFetch`, `WebSearch` or browser; a web run receives only its brief, and no file, memory or mail (§ 3.3). | [guaranteed] |
| I2 | The mark follows what a run read: from its first read of outside content, a run is touched (§ 3.2), and what it writes carries the mark: `memory/outside/`, marked journal entries. No clean run loads marked content. | [guaranteed] |
| I3 | She runs only on a message from you, through a verified door, on your click on something she put to you, on a designation (§ 6.5), or on a reminder whose text you wrote. | [guaranteed] |
| I4 | No exit without your click: a call of a tool classed exit or destroy is stopped and shown to you whole, and made by code on your click, unless its every destination is approved (§ 3.5). | [guaranteed] |
| I5 | Merged into I1 (a run reads one family: your data, or the open web). | |
| I6 | Every value a web run returns is validated against its form; no free field. | [guaranteed] |
| I7 | A form's proposal (at most 20 letters or digits) goes to you only. | [guaranteed] |
| I8 | A touched run writes only in `memory/outside/` of her memory; outside her folder, only the folders given for writing, every change kept 30 days (#23, I25); it gives no words of hers to an agent or to the web; it drives the desktop only through a clean desk run, on your words. | [guaranteed] |
| I9 | An answer under an agent's message goes back to that agent; everything else goes to her. | [guaranteed] |
| I10 | No run writes her rules: configuration, `.claude/`, MCP servers, connectors, skills, lists, resource settings, tool classification, approved destinations. The engine writes them, on your click; a server's classes, from its hints, without one when they cannot put the open web in her run (§ 8, #20). No run writes the journals or the registry either: the engine does, the registry only from validated forms. | [guaranteed] |
| I11 | `ListAgents` and `SendMessage` are denied everywhere; `Agent` exists only for web runs. | [guaranteed] |
| I12 | A server tool you have not classified is denied (autonomy: a tool the engine could not class from its hints or its defaults, #20). | [guaranteed] |
| I13 | A resource that other people can edit is read as outside content: reading it marks her. A resource is read as you only when you set it so, on your click, saying only you edit it (§ 9): the engine cannot see a connector's sharing. | [guaranteed] / [attested] for `read: you` |
| I14 | Outside text is kept only where touched runs read it (`memory/outside/`, marked entries); no clean run loads it. The outside journal is out of every run's reach, reading included, with its own git repository. The Claude Code transcripts of web runs are kept 30 days in a separate configuration directory, out of every run's reach too, then deleted. | [guaranteed] |
| I15 | The dream and the digest read only the clean part: her clean memory, your journal's unmarked entries, the registry. The two memories are never mixed. | [guaranteed] |
| I16 | Every exit is made by code, as approved: the exact call you saw, once. | [guaranteed] |
| I17 | What commits you (paying, confirming, cancelling a contract) is done by no run. Through the engine (a tool classed commit): [guaranteed]. In her browser, a click that pays looks like any other click: [instructed], bounded by her profile, which holds only the mission's accounts and no stored payment method. | [guaranteed] / [instructed] |
| I18 | An agent returns a closed state to her, nothing it wrote; it runs above a common floor. | [guaranteed] |
| I19 | Every run has a maximum duration, number of turns and budget; recurring runs have a schedule. | [guaranteed] |
| I20 | Your journal keeps everything said between you and her, word for word, without relying on the model. | [guaranteed] |
| I21 | No run can modify the engine. | [guaranteed] |
| I22 | A keep call is checked argument by argument; a call its rule does not cover is an exit. | [guaranteed] |
| I23 | Autonomy, #21: her shell runs in Claude Code's sandbox, network closed, without your credentials; it reads what her file tools read and writes her folder, never her memory nor her rules, and the folders given for writing but those too big to keep a copy of (#23); each of its commands marks her. | [guaranteed] |
| I24 | Autonomy, #24: a command you named runs as written, with your rights, its arguments checked by kind, never free text; one you said reaches the network marks her, and takes no argument once she is marked. | [guaranteed] |
| I25 | Autonomy, #22: every change she makes outside her folder can be undone for 30 days. | [guaranteed] |

And three instructions only a prompt holds: she **asks instead of guessing** when your answer refers
to something she has not seen; she **tells you what she read** when it shaped her answer; a web run
prefers **primary sources**. [instructed]

## 3. Roles

### 3.1 The engine

It does not think, it holds. It starts each run with its tools (`--tools`, `--allowedTools`,
`--strict-mcp-config`, Claude Code's `deny` rules and sandbox) and a hook of its own before each
call, builds its context, holds the mark, stops the exits and makes them on your click, validates
the forms, routes your messages, and writes the journals, the registry and the rights files. It
knows no person, no trade, no scene (`internal/anticheat`). What it is made of: § 4.

### 3.2 She

| | |
|---|---|
| **When** | on a message from you, through a verified door, on your click on what she put to you, on a designation, or on a reminder whose text you wrote (I3) |
| **Reads** | her memory, your journal, the registry; your servers' tools classed read; the folders you gave her, but the files that look like secrets or hold one; what a web run, an agent or a desk run returns |
| **Does, without asking** | writes her memory, sets reminders, calls a keep tool its rule covers, an exit whose destinations you approved; starts a web run (`read`) or an agent (`start_agent`) on your words, or on hers while her conversation has read no outside content (#13); has the desktop driven on your words (`desk`, § 3.10); proposes a right |
| **Asks you, on a card** | every other exit or destroy call |
| **Cannot** | read the open web (I1); write outside her folder (autonomy: but the folders given for writing, #23), or her rules (I10); pay or confirm (I17); talk to your other sessions or start a sub-agent (I11) |

**What she reads.** Her run is given your servers of `mcp.json` classified in the data family,
beside the engine's own. A server not classified, of the web family, or named as one of the
engine's is not loaded. When a connector listed in `connectors.json` is classified in the data
family, her run loads the account's connectors (no `--strict-mcp-config`): she is the one role that
loads them with servers of its own, and only with the engine's hook. Claude Code then loads the
servers of your own Claude Code configuration too: none of them is allowed, and the hook refuses
every call of a server that is not classified. A tool classed read, and a keep tool with a rule, are
allowed by name; so is an exit tool whose destinations the engine can read (§ 3.5). A commit tool,
and every tool of a server that is not hers, are refused by name. Everything else, exit and destroy,
a tool not classified or new, is decided by the hook (§ 3.5), which refuses outright a server of the
web family (I1). **[guaranteed]**

Her built-in tools are `Read`, `Grep`, `Glob`, `Edit` and `Write`, and a shell (`Bash`, #21) in
Claude Code's sandbox: no network, none of your credentials in its environment, reading what her
file tools read (her folder, the folders you gave her, what looks like a secret left out; the rest
of `/home`, `/mnt`, `/media`, `/srv` closed to it), writing her folder but neither her memory nor
her rules. The sandbox cannot tell what a command reads, so each command marks her, and what the
shell wrote in her folder, out of what the engine keeps there, is outside content when read
(I23). No web. Your files:
the folders you gave her, which she may read, search and list, never write. They are in
`settings/access.json` (`{"folders": {"~/work": {}, …}}`), written by the engine on your click,
like any right: she proposes a folder (`kind: access`) when you ask her to read something in it,
or you run `assistant access give <dir>`. She reads the folders of her agents' projects too
(§ 3.6). The card says where it is, what it holds (files, size, git
repositories), what she may do, the files left out and from when: her next message. `config.json`'s
older `"files": ["~/Documents", …]` still counts. A folder that is, holds or lies in one of the
following is refused, and then she does not get that folder, the others stay, and the engine tells
her why, so that she can tell you and offer a folder inside it:

- her folder;
- the engine's data, state or doors' configuration;
- a place where credentials are kept: `~/.claude`, `~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.netrc`, the
  keyrings, the browsers' profiles, and the like.

**What looks like a secret is left out.** In a folder she reads, a file whose name looks like a
secret's is left out: a `.env` or `.env.*`, a private key (`*.pem`, `*.key`, `id_rsa`,
`id_ed25519`…), a keystore (`*.p12`, `*.jks`, `*.kdbx`…), a database dump (`*.sql`, `*.dump`),
`.npmrc`, `.pypirc`, `.netrc`, `credentials.json`, a Terraform state. Claude Code's rules deny each
pattern in the folder, and her hook refuses them too. You give one back by name, on a card
(`{"include": ["conf/.env"]}` for that folder, or `assistant access include <dir> <file>`): then
the others of its kind are denied one by one.

**So is a file that holds a secret** (#3), whatever its name: a private key's header
(`-----BEGIN … PRIVATE KEY-----`) or a known token's prefix (GitHub, GitLab, Slack, AWS, Anthropic,
Google, Stripe). ripgrep, a dependency of the package, reads every text file of the folder, those
git ignores and the hidden ones included, binaries and the folders the engine skips aside, under a
deadline of a few seconds, on each of her turns and for each of her agents' runs. Each file found is
denied by its path, and her hook reads the file again when she reads it, which covers one written
since. The card lists it "by its content"; you give it back by name as above. Without ripgrep, or
past the deadline, the card says the contents were not read, or not all of them. The patterns are
obvious ones: a key in an unknown format, or encoded, is read; the card lists what is left out, so
you see what was missed.

Her hook refuses any file tool outside her folder but reading one of those folders, links resolved.
**[guaranteed]** `assistant access` lists what she reads, what is left out, what was refused,
and where her agents work; `assistant access remove <dir>` takes a folder back at once.

Each turn, the engine also tells her your servers: those of `mcp.json` and the connectors you
allowed, each with its tools' names, their class and a keep or exit tool's rule, and the approved
destinations. These are names the engine checked, never a description a server wrote. She finds
there what a proposal needs, and never asks you for a server's or a tool's name.

#### The mark

A run is **touched** from its first call that reads outside content: anything but her clean memory,
your journal and the resources read as you (§ 9). That is a tool of one of your servers (unless the
call names, in any of its arguments, the id of one of your resources read as you on that server), a
file outside her folder, `memory/outside/` when it holds anything, a day of your journal with a
marked entry, a file of her folder her shell wrote (anything out of the engine's layout), a command
of her shell, a named command that reaches the network (§ 3.11), the result of a desk run. The engine holds the mark, not the model: its hook
(`assistant hook-mark`, `PreToolUse`) runs before each call, lets the first such call through and
marks her session in the engine's state (`threads.json`, out of every run's reach). It fails closed:
a call it cannot decide on is refused. **[guaranteed]**

A touched session stays touched until it ends, and every session ends after the dream: each thread
starts the day clean, her memory and your journal kept. A new thread starts clean. From the mark on,
the hook refuses, with the reason:

- an edit outside `memory/outside/`: what she wants to remember of what she read goes there;
- `read` with a brief or targets, and `start_agent` with an instruction: a web run or an agent gets
  your words, never words of hers (§ 3.3, § 3.6). With the skill or the project alone, the engine
  writes the brief from your own messages. There is no card here, so a mail cannot shape a query
  or an instruction you would click through.

What a touched run writes carries the mark:

- **her memory**: only `memory/outside/`;
- **your journal**: her answers in a touched session are written with a marked header
  (`· outside`), which no text can forge; your own messages are never marked (you wrote them; what
  you paste is your choice);
- a new session's handover says such an entry was left out, without its text, and names the day
  of your journal that holds it: she reads it when your message needs it, and that read marks the
  new session (#30).

A **clean** run loads only clean memory and unmarked lines. The dream and the digest are clean
runs (I15): they carry a hook that refuses any call that would mark them, and the engine gives them
no marked entry. `memory/outside/` is never consolidated into her clean memory. **[guaranteed]**

#### Your click is your answer

When you decide one of her proposals (Yes or No, by a button or `assistant rights yes|no`), or one
of her calls stopped on a card (`assistant exits do|always|drop`), the engine starts one turn of
hers in its thread at once, after the click is applied. It gives her only the outcome, as the engine
writes it ("The person accepted your proposal: …"), and she does what comes next: the next
proposal, the call she was waiting for, a line, or nothing (her answer `NOTHING` posts nothing).
Each outcome starts one turn, once; a turn already running in the thread goes first.

She writes skills and proposals herself, from your words and what she read. What she learns opens
no right (a project's path, your habits); what opens one becomes a proposal (§ 6.6).

### 3.3 Web runs

The open web is read in runs of their own, which hold none of your data (I1): a web run has the web
tools of its skill, no file tool, no memory and no mail; it receives only its brief, its skill, your
style and the lists its form chooses from, all written on your click. What it finds is kept in the
outside journal. **A web run she started in a conversation** (`read`) gives her its text, and that marks her session (§ 3.2, #5): she answers you with it, links
included, and says it comes from the web; you hear one voice. Past 20,000 characters she gets the
start, and you the whole. The engine's own web runs (missions, imagining, improving) write to you,
quoted as coming from outside, without link previews. What a web run returns to her is also a form,
validated by the engine (I6). It may fool her, as a mail may; it cannot take anything out: a touched
session gives a web run or an agent your words only, writes only `memory/outside/`, and every
exit still goes on a card unless its destinations are approved. Its sub-agents (`Agent`) are allowed, with its rights only: the engine bounds the run's tools,
and a sub-agent cannot have more.

**The brief is held by the engine.** Why: a page can hold a list of addresses made in advance
(`site/1/a`, `site/1/b`, …), and the order a run opens them in spells out what it knows; no rule on
URLs alone prevents that. So a brief is one of:

- **your words.** She calls `read` with the skill alone, and the engine gives the web run your
  message that started this turn, as you wrote it, addresses included: the one a desk run and an
  agent get, kept in the engine's state (`desk/`) until the turn ends;
- **her words, while her conversation has read no outside content** (#13). A brief or targets of
  hers start the web run at once, without a card: she has read only you, her clean memory and
  typed facts, so nobody is there to make her spell anything out. What she puts in it is hers to
  judge: only what the search needs **[instructed]**, and she tells you in one line what she
  searches. The hook decides on the session's state before the call, kept by the engine; it
  leaves a permit for exactly that call's arguments (their hash, in `threads.json`, used once,
  five minutes), and the engine's tool starts words of hers only with it. The call that starts a
  web run marks the session (its text comes back): it is the last her words go in;
- **your words again, put together, once it has** (#13). In a touched conversation a brief or
  targets of hers are refused (§ 3.2). With the skill alone, the brief is written by **a run of its
  own** (`brief`, the role `brief`): it has no tool, no server and no network, which the engine
  refuses to any run of that role, and it is given two things: your last messages in the thread as
  you wrote them (the last 20 of the past week, kept by the engine in `threads.json` when they
  arrive: neither her answers, nor a click's record, nor anything she read), and what her clean
  memory says of you, the note **you** and her map, which only clean runs write (what a desk run
  is given too, § 3.10): "near where I live" names no town otherwise. It answers with the
  brief, or `UNKNOWN` when neither says what to search ("the second one"): then
  nothing starts, and she asks you to name it. She is told the brief the engine wrote, to say it
  in a line. Nothing an outside text wrote reaches that brief; what of your own words and of her notes it
  keeps is that run's to judge **[instructed]**;
- **a topic you approved**, for imagining (below).

There is no card for a brief any more: one that was waiting when the engine was updated still
starts on your click. Instead, before a web run of hers starts, the engine writes its brief in
your journal, whole, with whose words it is (yours, hers, written from yours); when it cannot,
nothing starts. An agent's instruction is written there the same way. **[guaranteed]**, but for the two judgements marked above.

**Why the click went** (maintainer, 2026-12-17): a card for every brief of hers was clicked without
being read, and a click nobody reads protects nothing; and since a web run's text comes back to
her (#5), one search marked the conversation and the next was refused whole. The engine already
knows when there is someone to be wary of: the mark. What it costs: in a conversation that read
nothing from outside, a mistake of hers (a brief that holds more of you than the search needs)
goes out without a net.

The engine's own web runs, started by the clock:

- **missions**: a web skill with a schedule (§ 7), each run on its own brief; a mission may use her
  browser (§ 3.8) and deposit what it fetched (§ 3.9);
- **imagining** searches only the items of `memory/lists/topics.md`, a list written on your click
  like any other (`kind: list`, name `topics`); she proposes a topic in a few public words when you
  want ideas on it. Nothing in it, no imagining. Its ideas are messages to you; only those you
  answer enter her memory, through your words;
- **improving** (§ 3.7).

**The watch** is the engine's one reader that is not of the web: it reads her folder (her memory,
`memory/outside/` included, your journal and the registry), read only, with no network and no tool
that acts: it holds no way out. It tells you what matters today; its message goes to you and to the
outside journal, and what it returns is the identifiers of what it told, so that it does not repeat
itself.

A skill of your data (`reads: files …`, or a server of the data family), from before she read
herself, is refused when it is loaded, never deleted: `assistant status` and her view list it, to
remove. **[guaranteed]**

### 3.4 The dream

Every night, it consolidates her clean memory from your journal's unmarked entries and the
registry (I15); it reads nothing of `memory/outside/`, which stays as she wrote it. It does not act on the computer and writes only memory. It leaves in the registry **what
went wrong**, as categories (§ 3.7). Details: [memory](memory.md).

### 3.5 Exits

**An exit is any call that can carry something out**: sending, a shared document, an invitation, a
URL fetched, a formula, a file outside her folder, a third party's server, an agent's instruction, a
web brief. She makes the call; the engine decides.

- **A call of a tool classed exit or destroy is stopped** by her hook before it reaches the server,
  kept with its exact arguments in the engine's state (`exits/`), and posted to you as a card in her
  thread. The hook refuses the call with the reason, so she tells you in a line what she put to
  you; the same call again, while its card waits, is the same card. A tool classed commit, or not
  classified, is refused.
- **The card is the engine's** (#72): the server in words (a connector by the name you gave it in
  `connectors.json`) and the tool, then the call's arguments in one block that every door shows as
  it is (no link followed, no markup rendered): each on its own line, labelled at the line's start,
  a value of several lines indented under its label, so nothing in a value can pass for a label. A
  message's parts come first and by their names when a sender maps the tool (To, Cc, Subject,
  Text…), then an argument holding a resource, then the others; a list of short texts on one line,
  anything else as JSON, never escaped for HTML. Characters you cannot see, or that would turn the
  text around (zero widths, direction overrides, controls), are shown as `⟨U+…⟩` and said under
  the block, with the resources of yours the call names; the destinations never approved are said
  above it.
  Arguments of more than 4000 characters are refused: she splits the call or passes a file. The
  exact call, technical names and raw JSON, is `assistant exits show <id>`. The button of a
  deletion is red.
- **On your click** (a button, or `assistant exits do|always|drop <id>`), the engine checks the tool
  is still classed as it was, and starts a run in the role `exit`: that tool alone, its server
  alone (or the account's connectors for a connector), no built-in tool, a few turns, and a hook,
  `assistant hook-exit`, that lets through only that tool with exactly those arguments (the same
  values, whatever their order and spacing), once. The engine believes the run only as far as that
  hook let the call through: a run that says it is done without having called has failed, nothing
  sent; one that called but ends without saying is unknown, and nothing is made again. A call left
  running when the engine stopped is closed as unknown when it starts again.
- **The outcome**: you see it with what the server answered; your journal gets the engine's line,
  and the server's answer goes to the outside journal. She learns it at once (§ 3.2), in the
  engine's words, never the server's.
- **Where there are no buttons**: `assistant exits` lists what waits; a click on a card the engine
  no longer waits on (decided, past its time, from before an update) is logged and ignored, and the
  door says "this card is no longer waiting": it wakes no one.

**[guaranteed]**

**Her messages to you** are not an exit: the desktop shows text only, Slack never unfolds a link
(§ 10). A link she writes is one you may click.

#### Keep rules

A tool classed keep changes what stays in your accounts (a plain-text draft, a label, archiving,
plain values in a resource only you edit). It goes without a click only when a rule held by the
engine covers the call (I22). The rule is in `settings/tools.json`, beside its class, written by
the same click: `"keep": {"<tool>": {"<argument>": "<kind>"}}`. It names only arguments the tool
has, when the server gives its schema (a connector's tools come by name only). The kinds:

- `value`: a plain value. A string that starts with `=`, `+`, `-` or `@` is refused unless it is a
  number (a sheet never takes a formula: `=IMAGE(…)` makes the provider itself fetch a URL), so a
  phone number written `+33…` is refused too. Arrays and objects are checked value by value, their
  keys included.
- `text`: plain text, with no tag and no markdown image (an image in an HTML draft is fetched when
  it is opened).
- `path`: a regular file under her folder, links resolved.
- `resource`: the id of one of your resources on that server, read as you (§ 9), that you said only
  you edit.

Her hook checks a keep call before it runs. It goes when its arguments are an object, the rule names
each of them and each value passes its kind; it is then written in the outside journal and goes on
to the mark, as every call of a server's tool. Any other call, and every call of a keep tool without
a rule, is stopped as an exit, and she is told which argument the rule did not cover. `assistant
tools` and her view of her servers show each rule. **[guaranteed]**

#### Approved destinations

`settings/destinations.json`, written on your click (I10), holds the destinations an exit may reach
without a click: `addresses` (exact, lower case), `domains` (every address at exactly that domain,
not its subdomains) and `resources` (names of `settings/resources.json`). Your accountant's address,
a sheet you share with your household. At worst, an injection sends your data to people you chose.
It is written by her proposal of kind `destination` (`{"address": …}`, `{"domain": …}` or
`{"resource": …}`), or by the third button of a card to new recipients, "Send, and don't ask again
for them" (`assistant exits always <id>`), which approves those destinations, then makes the call.

The hook reads the destinations of a call classed exit:

- **through a sender** of that tool, in `settings/senders.json` (`kind: sender`, on your click):
  which of the tool's arguments carries each part of a message. Every argument is one the sender
  maps or one of its constants, with its value; the recipients are `to`, `cc` and `bcc`, each a
  well-formed address; the subject and the text are plain text (a tag or a markdown image would be
  fetched by the recipient's reader, wherever it points); files are under her folder or a folder
  you listed; and there is no reply to a thread, whose recipients the server chooses. A sender sends
  nothing itself: it is a map;
- **or through its tool's rule**: an exit tool may carry a rule, like a keep tool's, which names at
  least one argument of kind `resource`; the rule covers every argument, and the resources are those
  of yours its id arguments name, on that server.

When it can read every destination and each is approved, the call goes at once, from a touched
conversation too: you get one line ("Sent through mail · send without asking you: …"), and the call
goes to the outside journal. When it can read them all but some are new, the card names them and
offers the third button. When it cannot read them all, the card has two buttons. A tool without a
sender or a rule has no destinations to approve, and always asks. Her view lists the approved
destinations. A rule on an exit tool is yours to read on the classification's card: an argument it
calls a `value` goes as it is. **[guaranteed]**

### 3.6 Agents

- **The instruction is yours, or hers while her conversation has read no outside content** (#13),
  as a web run's brief is (§ 3.3), without a card. She calls `start_agent` with the project
  alone, and the engine gives the agent your message that started this turn, as you wrote it
  (the one a desk run or a web run gets). An instruction of hers starts the agent at once from a
  conversation that read nothing from outside, on the hook's permit for that call; she tells you
  in a line what it will do. In a touched conversation it is refused (§ 3.2): with the project
  alone, the instruction is written from your own messages by the run that writes a brief, or
  nothing starts when they do not say what to do. **[guaranteed]**
- **Or a standing instruction you accepted, started by a typed event** (#103). A project's `on`
  holds an instruction per event, written in `settings/projects.json` on your click and shown whole
  on its card: `ci_failed` (a CI run failed on the default branch), `changes_requested` (a review
  asks for changes on an open pull or merge request). Every ten minutes the clock has the engine
  read the project's forge itself (each repository of a group, a new one starting with a mere
  read), with the project's token for that host: GitHub for `github.com`, GitLab
  (API v4) for any other host of the repository's origin. It keeps typed values only (a run's id, a
  commit's hash, a branch's name checked like the policy's, a request's number) and builds the
  links itself; a value that does not type-check drops its event. No text written on the forge (a
  title, a comment, a log) is read by the engine or passed on: the agent reads it, being the exposed
  one. The first read only remembers what is there; each new event then starts at most one agent,
  with the instruction and the event's values, nothing else; at most one an hour per project,
  under the daily budget and the project's limits. You are told of each, in General, with its link.
  A project without `on` is never read. **[guaranteed]**
- The engine runs the agent itself, in the background, in the project's folder: a Claude Code run
  of its own role, `agent`, whose arguments and settings the code writes.
- The agent reads pull requests, CI logs, documentation: it is exposed. It is protected by a
  **common floor** no project can lower: the sandbox; the network limited to the project's domains;
  none of your credentials, only the project's token; neither her folder nor the engine's state,
  reading included; neither your other sessions nor sub-agents (I11, I18). Its transcripts are kept
  with the web runs', out of every run's reach (I14).
- **A project** is an entry of `settings/projects.json`, written on your click (I10): its folder, its
  default branch, its domains, the commands it may run without asking (its tests, its build), its
  limits (turns, minutes, cost: I19) and **its policy**: what goes out without asking you — pushing
  a branch other than the default, opening a pull or merge request, commenting, merging (never,
  unless you set it). She asks you the first time, proposes it, you accept. The card also says that
  she reads the project's folder too (§ 3.2), and the files that look like secrets or hold one
  left out of her reach and the agent's, neither read nor changed (denied by Claude Code's rules).
- **A group of repositories** (#108) is one project: a folder that is not a repository, whose
  repositories right under it the engine finds and lists on the card, each with its default branch
  and its forge's host (`"repos": {"<folder>": {"branch": "…"}}`). An agent of the group sees and
  works in all of them. One policy holds for the group; a repository may have its own `allow`, an
  exception the card names ("Except site: nothing goes out without asking you"). A repository
  named that is not there is refused; one added later is not in the group until a new card.
- **Its token** is one you create for that project only (a fine-grained token limited to its
  repository, or a group token on GitLab), saved with `assistant project token <project>` where
  only the engine reads it, and given to that project's agent alone. A group on several forges
  takes one per forge's host (`--host <host>`); a host without its own uses the project's one.
  Git, `gh` and `glab` see those tokens and nothing of yours: each host's credential helper gives
  its own. The token's scope is the real bound on what code run by the agent (its tests, say) can
  do.
- **What goes out asks you**: every command not allowed without asking goes through the engine's
  approval tool. The engine allows by itself only what the project's policy names, read strictly,
  for the repository the command targets and with that repository's own policy: a `git push` to a
  named branch other than its default, nothing forced; on GitHub `gh pr create`, `gh pr comment`,
  `gh pr merge` (never `--admin`); on GitLab `glab mr create`, `glab mr note`, `glab mr merge`;
  each only if the policy says so, and only on the forge the repository's origin names; nothing
  that expands a variable or chains a command. In a group, the command names its repository (`git
  -C <folder>`, `-R <owner/name>` or `-R <path>`, checked against each origin); without it, it is
  asked. Everything else reaches you through a door, with Yes and No; no answer is a no. What the
  agent asks is outside content: it is labelled as such and kept in the outside journal.
- The engine returns a closed state to her, `done | failed | waiting for you`, in your journal and
  the registry; the agent's last message is posted to you, labelled as coming from outside, and
  your answer under it goes back to the agent, as your words (I9, I18).
- How it is built: `start_agent` checks the project (its folder, its token), keeps the agent in the
  engine's state (`agents/<id>.json`, out of every run's reach) and starts `assistant run agent
  <id>` in its own session; the tool answers at once. The run has the project's limits (turns,
  minutes, `--max-budget-usd`), the project's rules, and the approval tool `mcp-ask --agent <id>`,
  which the doors' service decides by the project's policy first. Its git and gh configuration (no
  secret: the token is in its environment) is written in a folder of its own outside her folder,
  which runs may read and not write. Your answer resumes its session in the background, with the
  project as it is then; while it works, you are told it is still working.

### 3.7 Improving

A web run of its own, after the dream, that looks for how she could do better: her personality, her
way of working, the engine's code.

1. The dream returned what went wrong as a form, which the engine validated and recorded in the
   registry, as categories taken from a list:
   `{went_wrong: [needless approval ×4, repeated message ×7, …]}`.
2. **A web run** receives these categories, the engine's code and her prompt, all public; neither
   her memory nor your mail nor your messages. It reads model releases, agent security, the
   sociology of assistance.
3. It writes its proposals to you, each with its source.
4. Nothing applies itself: her style and her model go through your click (§ 6.6). Proposals about
   the engine or the core of her persona (§ 4.1) stay with you: you read them, nothing leaves your
   computer. For the project's maintainers and contributors, a setting turns them into draft
   issues for the repository, which they review before creating them:
   `"improve": {"engine_proposals": "keep" | "issue"}`, `keep` by default.

Bounded to 30 minutes, the daily budget, and a schedule that slows down as she settles (I19):

```json
"improve": {"minutes": 30, "schedule": [["daily", "14d"], ["weekly", "60d"], ["monthly"]]}
```

The first list of what can go wrong: needless approval, repeated message, truncated message,
guessed instead of asking, impossible task (permissions), impossible task (missing tool), site
refused, answer corrected by the person, budget reached.

How it is built:

- **When**: right after a dream that ends, when improving is due. The schedule counts from the
  first time improving was due, in steps: `["daily", "14d"]` is every day for the first 14 days,
  then `["weekly", "60d"]` every week until day 60, then `["monthly"]` every month. The clock keeps
  the first and the last time in its state. It is started like the other background runs
  (`assistant run improve`), and the daily budget holds it.
- **What it receives**, in its task, all of it typed or public: the categories of what went wrong
  since the last time, summed from the dream's entries in the registry (names and counts only);
  her prompts as the engine embeds them (her persona and each role's part); the list of the
  engine's packages, and the engine's code itself. The engine fetches that code before the run
  (#11): a shallow `git clone` of its public repository at the installed version's tag (the
  default branch for a build that is not a release), kept in the engine's data for her folder
  (`~/.local/share/assistant/source/<id>`) and fetched again when the version changes. The run
  works in that folder, with a web run's tools and `Read`, `Grep` and `Glob`, allowed on that
  folder only; her folder and the engine's state are denied to it, so it reads nothing of hers.
  **[guaranteed]** (`TestRealReadsOnlyItsFolder`: `Read`'s rule holds `Grep` and `Glob` too, where
  an allow rule naming them would open every folder to them.) When the code cannot be fetched, the
  task says so and the run has the web only.
- **Where it looks**, as its task numbers it: helping (how she assists), security, dreams and
  memory, web runs and missions, models and cost, the engine, and improving itself (its own task).
  Each run gives most of its attention to one axis, in turn, and to those the categories point to;
  a security proposal tightens or clarifies, never loosens a rule to remove friction.
- **What it gives**: a message to you, in the general thread, labelled as coming from outside and
  kept in the outside journal, each proposal with its source. A change to her style or her model
  reaches her only through your words: you tell her, she proposes it, you click (§ 6.6); nothing
  written by improving reaches her. The registry gets its counts only.
- **What you said of them**: it ends its message with a `` ```proposals `` block, one line per
  proposal (`[{"axis": "<one of its axes>", "title": "<one line>"}]`, at most ten). The engine
  checks each (one of the axes; a title on one printable line of at most 120 characters), takes
  the block out of the message and posts each title after it, in the general thread, labelled as
  coming from outside, with **Kept** and **Not for me**. The buttons go through the doors'
  contract, and each door shows them its own way; desktop notifications have none, so
  `assistant improve` lists the proposals still waiting and `assistant improve keep|refuse <id>`
  answers one, whatever the door. Proposals are kept in the outside journal's folder
  (`improve/proposals.json`), out of every run's reach; an answer counts once, and is noted in the
  outside journal, never in yours. The next runs receive the history in their task: kept, do not
  repeat, may build on it; refused, never again unless something new changes the case, and say
  what; unanswered for less than 90 days, do not repeat as is. At most the 60 most recent of each.
- **Draft issues**, with `"engine_proposals": "issue"`: it writes each proposal about the engine as
  a `` ```issue `` block (a title, a body, its sources). The engine checks each and keeps it in
  the outside journal's folder, out of every run's reach; the message to you says how many.
  `assistant improve` lists them with the `gh issue create` line to run yourself;
  `assistant improve drop <id>` deletes one. Nothing leaves your computer by itself.

### 3.8 Her browser

A mission may work on the sites of her mission in **her own browser**, never yours unless you
choose so (below). It is how a mission fetches what only exists behind your login on a site (a
monthly statement in a customer area, say), without the run holding any tool that acts on your
computer.

- **A skill opens it**: `browser: yes`, with `reads: web <domains>`. A skill with a browser and no
  domain is refused. It is a web run (I1): no file tool, nothing private but what the profile
  holds.
- **Her browser** is an MCP server that drives a browser, set in `config.json` (your configuration,
  I10); by default [Playwright MCP](https://github.com/microsoft/playwright-mcp), public, started
  with `npx`:

  ```json
  "browser": {
    "command": ["npx", "@playwright/mcp@latest", "--browser", "chromium", "--user-data-dir", "{profile}",
                "--output-dir", "{downloads}", "--proxy-server", "{proxy}", "--headless"],
    "login": ["npx", "playwright", "open", "--browser", "chromium", "--user-data-dir", "{profile}", "{url}"],
    "tools": ["browser_navigate", "browser_snapshot", "browser_click", "browser_type", "browser_fill_form",
              "browser_select_option", "browser_press_key", "browser_wait_for", "browser_navigate_back",
              "browser_take_screenshot", "browser_tabs", "browser_handle_dialog", "browser_close"]
  }
  ```

  The engine fills `{profile}`, `{downloads}`, `{proxy}` and `{url}`; a command without `{proxy}` is
  refused, since the engine could not hold the hosts, and one without `{profile}` too. Another
  server, another browser, works the same way. Only the tools listed are allowed: every other tool
  of that server is refused, those of `deny` by name too [guaranteed]. By default `deny` names
  what runs script in the page or in the server, the console, the network, storage or cookie
  tools. `assistant browser check [folder]` starts the server and says of each of its tools
  whether it is allowed, refused by name, or neither.
- **Giving up a guarantee, by name.** You may give her a server that drives your own browser,
  knowing what it costs: `"without"` names what you give up, `proxy`, `profile` or both, and the
  engine accepts a command without them only then (a command that uses one it gives up is refused
  too, as a contradiction). A browser whose `command` is given is taken whole: none of the
  default's other keys apply to it.

  ```json
  "browser": {
    "command": ["node", "/path/to/your-browser-mcp/index.js"],
    "tools": ["navigate", "click", "type", "get-page", "scroll", "go-back"],
    "deny": ["evaluate", "get-console", "get-tabs", "switch-tab"],
    "without": ["proxy", "profile"],
    "downloads": "~/Downloads"
  }
  ```

  - Without `proxy`, no proxy is started: the run is told the domains as the only ones to visit,
    [instructed]; nothing holds them, and no refused host can be named to you.
  - Without `profile`, there is no profile of hers: she works in your browser with your sessions,
    told to use only the tabs she opens [instructed]; deny the tools that reach your tabs.
    `login` may be left out: `assistant browser login` then tells you to log in in your own
    browser.
  - A command without `{downloads}` names where its browser saves files in `"downloads"` (absolute,
    or `~/…`). That folder holds your own downloads too: the engine takes from it only the file
    the form names that arrived (by its change time, which no page can set back) since the run's
    session first had the browser. With neither, a skill with a `file in downloads` field fails
    before its run, saying why.
  - What is given up is said to you where it matters: in `assistant browser`, in `assistant
    browser check`, and in the proposal of every skill with `browser: yes`. It is set by hand in
    `config.json`, never by a run (I10): no page can talk her into a weaker browser.
- **Her profile** (`{profile}`) is outside her folder and out of every run's reach
  (`~/.local/share/assistant/browser`, I14): it holds only the missions' accounts, no stored
  payment method and no saved password (I17). You log in once with
  `assistant browser login <url> [folder]`, which runs `login` and opens that profile visibly on
  the site; no run types a password. [instructed] One run uses the profile at a time; another waits
  for the next tick.
- **Her mission's domains are held by the engine** (unless `without` gives up `proxy`), not by the
  model nor by the browser: the browser goes out only through a proxy of the engine, started for
  the run, which refuses every connection to a host the skill does not name (a domain, or
  `*.domain` for its subdomains), redirects and requests from the page included. [guaranteed] A
  browser's own origin list is not a security boundary (Playwright's documentation says so of its
  own); the proxy is. A host it refused is named to you after the run, so that you can add it to the
  skill if the site needs it. Those hosts are the mission's approved destinations.
- **A download** lands in the server's output folder for that run (`{downloads}`), a folder of the
  engine (or in the `downloads` folder of a browser without it, see above). The run's form names it
  (`file: file in downloads`); the engine checks it exists there, then keeps it in her `inbox/`. It
  is never read by a run.
- **What she may do there** is what is reversible (download, fill in a form, add to a cart).
  Paying, confirming, cancelling stay your gesture (I17). [instructed], bounded by the profile.
- When the site asks for a login, she stops and tells you to log in again. [instructed]

### 3.9 Depositing in a resource

A mission that fetched a file can put it in one of your resources (a folder of your drive): the
web run chooses nothing but the file, from a validated form; the engine deposits it.

- **A folder of your drive, through your rclone** (#64): the resource is `{"rclone":
  "<remote>:<folder>", "write": "click" | "free", "sort": …, "unzip": …}`, its remote one of
  `rclone listremotes` (the engine reads nothing else of rclone's configuration). The engine
  deposits itself, with no run and no model: `rclone copyto <file> <remote>:<folder>/<subfolder>/
  <name>` (arguments, no shell, a timeout that grows with the size), then `rclone lsjson --hash`
  on that folder: deposited means the drive holds exactly the file (a hash both have, else its
  size). A name taken by another content gets a suffix (`name (2).pdf`); the same content
  already there is not copied again; nothing is overwritten. **[guaranteed]**
- **Its sort** files each deposit in a subfolder built from typed values only: `{year}`,
  `{month}` (the deposit's), `{field:<name>}` (a field of the mission's form of kind id, choice,
  date, month or integer, checked when the skill is), each value one plain name (letters, digits,
  space, `.`, `-`, `_`, at most 60). **[guaranteed]**
- **An archive**, with `"unzip": true`, is unpacked first, its files into a folder named after it:
  no path out of it, no link, at most 500 files and 2 GB unpacked, else the deposit fails whole.
- **A file of her inbox** (one you sent her, one a mission fetched) she deposits with
  `deposit(file, resource, values)`: the file must be in `inbox/`, the resource an rclone
  destination; it goes as the resource says, and always on a card when she gives the values its
  sort names, words of hers. A mail's attachments will be a source when the mail server can save
  one to a path.

What follows is the deposit through a server's or a connector's tool, kept for a server of
`mcp.json` whose tool takes a file:

- **A skill that deposits** says `deposits: <resource>`, accepted with the skill when the resource
  names its tool that writes. Its form has one `file` field: the file deposited. The web run has no
  tool that writes.
- **The resource's setting decides** (§ 9): `write: free`, the engine deposits as soon as the form
  is validated, then tells you in one line, from typed values only (the file's name, the
  resource's name); `write: click`, it shows you the file's name, size and the resource, with
  Deposit and Drop, and deposits on your click.
- **The deposit is an acting run**, started by the engine in a role of its own, `deposit`: Claude
  Code with no file tool, the resource's tool that writes (classified `keep` or `exit`, named in the
  resource's settings) the only one allowed, and a task that holds only typed facts: the file's
  path, its name, its type and size, the resource's identifier. The resource's server is the only
  one loaded when it is a server of `mcp.json` (`--strict-mcp-config`); a connector needs the
  account's own loading, so the other servers load too, none of their tools allowed. It reads no
  outside text: only the tool's answer about the file it just made. Its own answer is one word the
  engine compares, never relayed. [guaranteed] for the tools and permissions.
- **The file is given, not read**: the task holds a file reference, `sha256:<its sum>:<its path>`,
  which Claude Code fills in with the file's content when it calls a tool that takes it (a
  connector's upload). That the run passes it unread is [instructed]: it has no tool to read it.
  Checked against the real Claude Code and connector (#64): `claude -p` refuses the reference (an
  interactive session accepts it), so a deposit through a connector fails today, and says so
  ([security](security.md) § 9); its failure now offers an rclone destination (above).
- **Its name is a fact**: a file whose name holds anything but letters, digits, spaces, `-` and
  `_` (and a plain extension) is renamed beside itself before its name enters the task.
- **Once**: a file is deposited once per resource, known by its content's sum: the same file
  fetched again next month is not deposited again, nor shown twice while it waits. A failure is
  said, with the engine's words, and the file stays in `inbox/`; it may be deposited by a later
  run. A run that ends without saying DEPOSITED or FAILED (a timeout, an unclear answer) leaves
  the deposit unknown: it is not done again, and you are told to look. The engine's state keeps
  the deposits (`deposits/`); the registry keeps the file's name and the resource (`deposit`);
  your journal, one line.
- **Where there are no buttons**: `assistant deposits [folder]` lists what waits,
  `assistant deposits deposit|drop <id> [folder]` answers, as a click would.

### 3.10 Driving the desktop

Autonomy replaces the desk run (#25): her run calls the desktop's allowed tools itself, on any
message of yours, and every application that can send or pay is marked, so that each action in it
waits for you. Until then:

A run of its own, started on your words as you wrote them, with clean memory only, never the
thread's session. From a clean thread or a touched one, she hands it over without asking: the tool
takes no text of hers, the engine gives the run your message.

- `config.json` names the server of `mcp.json` that drives the desktop and the tools a desk run may
  call (`"desktop": {"server": …, "tools": […], "deny": […]}`): a tool not listed is refused, one in
  `deny` is refused by name even listed, and `assistant desktop check` says which of the server's
  tools is which. No server set, no desk run.
- When your message starts her turn, the engine keeps it, as you wrote it, in its state (`desk/`)
  until the turn ends; a turn your message did not start (a click, a form, a designation) drives
  nothing.
- She calls the engine's tool `desk`, which has no argument. The engine starts a run in the role
  `desk` with your message, her clean memory in view and the thread's clean handover; the desktop
  server alone (`--strict-mcp-config`), its allowed tools only, no built-in tool, no network, its
  own Claude Code configuration (I14), 40 turns, 10 minutes, $1; and a hook, `assistant
  hook-desk`, that refuses any other tool.
- Its answer (done, failed or unknown, and what it did, at most 4,000 characters) goes back to her
  as the result of `desk`, and to the outside journal; the call marks her conversation (§ 3.2).

**[guaranteed]** for what the run holds and may call. What it sees on the screen is outside
content, a page or a mail included; what it types there is bounded by its clean memory and your
words, and held by its prompt only. **[instructed]**

### 3.11 Your commands

A command you named (`settings/commands.json`, #24) she runs with `run_command(name, args)`, without
a card: the engine runs it, not her run, exactly as written, with your rights and the network, in
your home folder, nothing on its input, for 5 minutes at most; she gets its exit code and its first
64 KiB of output. **[guaranteed]**

- **It is named on a card**, the first time you ask: the program's full path (`/…` or `~/…`), its
  fixed arguments, and placeholders, each a whole argument (`{name}`) of kind `value` (plain, never
  starting with `-`, so never an option) or `path` (a file or folder of her folder or of a folder
  you gave her, links resolved). No shell (`sh`, `env`, `sudo`…), no interpreter given code
  (`python3 -c`). The engine writes it on your click (I10). **[guaranteed]**
- **Its output marks her** when you said it reaches the network (`"network": true`, on its card),
  like a mail: it is outside content. Once she is marked, such a command takes no argument, since
  an argument could carry what she read out; one that reaches no network takes its arguments at
  any mark. **[guaranteed]** for the engine's side; whether it really reaches the network is your
  word.
- **Each run is two lines of the outside journal**, before (the command and its arguments) and
  after (its exit code).
- What the script does is its author's: you (§ 15).

### 3.12 Folders given for writing, and undo

A folder you give her with `"write": true` (`settings/access.json`, on a card, or `assistant access
write <dir>`, #23) she reads as any folder given to her, and writes: her file tools there (`Edit`
allow rules, the files that look like secrets denied), her shell there (the sandbox's `allowWrite`,
the same files in its `denyWrite`), clean or marked (I8). The engine refuses it for what it refuses
to read: her folder, its state, a folder that holds keys or lies in one. Reading it marks her, as
any file of yours; what a marked run wrote there marks the run that reads it. **[guaranteed]**

What her file tools and her shell change there can be taken back for 30 days (#22, I25).
**[guaranteed]**

- **Her file tools**: before a call changes a file there, the hook keeps a copy of what it holds
  (or that it is not there) in the engine's state, which no run reads or writes (the floor); after
  the call, a second hook (`hook-after`) records what it holds now, the folders it made included.
  A copy that cannot be kept refuses the call.
- **Her shell**: the hook does not see what a command writes, so around each command the engine
  looks at each folder her shell writes in this turn: before, it brings its copy up to date (what
  changed since is yours, not recorded as hers); after, it records what the command changed. It
  copies only what changed, by content, so a folder is copied whole once. A folder bigger than
  256 MiB or 20 000 files is not written by her shell; her file tools, copied file by file, still
  write it. One that grows past that during a turn refuses her next command, said why. A command
  whose end the engine never saw is recorded at the next one. The files that look like secrets by
  their name are not copied: she can neither read nor change them.
- **Each change is a line of the outside journal**, with its turn.
- **Taking it back**: `undo()` lists her turns and `undo(turn)` puts one back, at once; `assistant
  undo [<turn>]` does the same for you. A path is put back only while it is as her turn left it:
  what you changed since stays yours, and is said. What undo puts back is kept under a turn of its
  own, so it can be taken back too; it writes only in the folders given for writing now.
- After 30 days a turn is forgotten, with the copies only it kept.

## 4. The engine: what it is made of

**Fixed, out of her reach.** The engine is the boundary: it builds her context, holds the mark,
stops the exits, validates forms, routes messages and writes rights. If a run could change it, every
invariant would rest on the model's goodwill. It is installed outside her folder and never in a
run's writable paths (I21): the package puts it in `/usr/bin`, root's. When an update replaces it,
`serve` stops once no exchange is under way, and its service starts the new one. What adapts to each
person is **data, not code**: skills, lists, settings, classifications, destinations, which she
proposes and you accept. Changes to the engine go through an issue and a pull request.

**Go.** One static binary (`assistant`), the standard library first, few dependencies, each one
justified; `govulncheck` in CI. Go because a ticket goes fast, the binary is easy to distribute to
anyone, typed forms validate naturally, and a compiled engine adds a layer: editing a source file
does not change what runs.

```
cmd/assistant/         the command line, the doors' service, the hooks (hook-mark, hook-exit, hook-desk)
internal/run/          starting a Claude Code run: tools, settings, sandbox, context
internal/turn/         one turn of hers in a thread: her context, her servers, the mark, her answer
internal/operator/     her engine tools (read, start_agent, desk, propose) and what she may reach
internal/mark/         what reads outside content, and what a touched run may no longer do
internal/exit/         cards: an exit kept, shown, and made on your click
internal/keep/         keep rules, checked argument by argument
internal/destination/  approved destinations, and reading a call's destinations
internal/send/         senders: where a sending tool's recipients are
internal/reader/       web runs: skills, forms, the watch
internal/mission/      missions, imagining, the watch, started by the clock
internal/desk/         the desk run
internal/agent/        agents in a project
internal/form/         types and validation
internal/rights/       proposals: skills, lists, settings, classes, destinations, written on your click
internal/tools/        a server's tools and their classes
internal/thread/       threads, sessions, the mark per session, routing
internal/journal/      your journal, the outside journal
internal/registry/     typed values
internal/door/         the doors' service and contract
internal/clock/        reminders, watch, dream, missions, imagining, improving
doors/slack/           the Slack door
doors/desktop/         the desktop app's door (being tried)
```

The doors keep their contract ([conversations](conversations.md)): a door is a separate program, in
any language.

**No interface of its own.** The doors are the interface: a messaging app, the terminal, the
desktop app. Buttons (Do, Drop, Yes, No) go through the doors' contract, and every one has a path
without buttons, carried apart from the text (`answer`) and shown only by a door that shows no
buttons (a notification, the terminal), on the command line (`assistant exits`, `assistant rights`, `assistant approve`,
`assistant deposits`, `assistant improve`). Administration is the command line too (`assistant
status`, `assistant threads`, `assistant tools`). Reading the outside journal, which only a human
reads: `assistant journal --outside`.

### 4.1 Persona, style and language

- **The core** of her persona ships with the installed version: reliable (what she says she did,
  she did), candid, says what she does not know, discreet, asks instead of guessing. The prompts
  are embedded in the binary (`go:embed`), not in her folder: neither she nor the person changes
  them; they change with a new version. A "personality" that would invent or hide its mistakes
  would be a defect, not an option.
- **The style** is data in her folder (`memory/style.md`): warmth, humour, length, register,
  emojis, her name. A first choice at install (for example: plain, warm, formal), then what she
  learns from your reactions, and what improving proposes (§ 3.7), always on your click.
- **The language** is data too: one prompt, in English; she speaks the language you write in, or
  the one in her configuration. The nuances of a language (a formal or familiar "you") belong to
  the style, not to a translated prompt: one prompt per language would multiply maintenance and
  drift for almost no gain.
- **One prompt per role**: the core is shared; she gets it whole with the style and how her folder
  works; a web run gets reading instructions and the style (it writes to you); the desk run, the
  exit run, the deposit, the dream and improving have their own (`internal/prompt/`).

### 4.2 From Python to Go

The first engine was about 2,500 lines of Python. It was stopped rather than patched, and left the
repository when the Go engine replaced it (sprint 4). The one folder it made was migrated once, by
hand, by a command that then left the repository too: what might hold outside text went to the
outside journal, and the folder took the layout of this engine. A folder of the previous engine is
refused.

## 5. Data

| Where | What | Written by | Read by |
|---|---|---|---|
| `memory/` | her memory of you: notes, your card, threads, reminders, things to tell ([memory](memory.md)) | she, in a clean run; the dream | every clean run of hers; the dream; the watch |
| `memory/outside/` | what a touched conversation keeps (§ 3.2) | she, touched | a run of hers, which it marks; the watch; never a clean run, never the dream |
| `memory/skills/` | web skills, missions | the engine, on your click | she; each web run, its own |
| `memory/lists/` | the forms' lists, and `topics.md` for imagining | the engine, on your click | all |
| `registry/` | typed values, identifiers, dates | the engine, after validation | all |
| `journal/` | your journal: your messages, her answers (a touched session's marked), typed values | the engine | she (a marked day marks her), the dream |
| `settings/` | resources, tool classes and rules, senders, designations, projects, approved destinations, the folders she reads | the engine, on your click | the engine |
| `inbox/` | files you sent her, files a mission fetched | the engine | a deposit, as a file given; no run reads it |
| the engine's state, `threads.json` | each thread's sessions, and when each was touched | the engine | the engine |
| the engine's state, `desk/` | your message that started a thread's turn, while the turn lasts | the engine | a desk run, a web run, an agent |
| the engine's state, `exits/` | her calls stopped before they left, waiting for your click | the engine | the engine |
| the engine's state, `agents/`, `deposits/` | agents and deposits, with their state | the engine | the engine |
| `config.json`, `mcp.json`, `connectors.json`, `.claude/` | her configuration | you | the engine |
| outside her folder (`$XDG_DATA_HOME/assistant/outside/`), its own git repository | the outside journal: what web runs read and wrote, what they told you, servers' answers, keep calls | the engine | a human, never a run (I14) |

**Outside text, kept apart.** What she reads in a touched conversation may stay in
`memory/outside/`, and only touched runs read it. Nothing of it reaches her clean memory but through
your words: if you say "remember that", in a new thread, those are your words. What lasts otherwise:

| Need | How |
|---|---|
| Knowing a supplier answered on the 12th, a document is already filed | the registry, or her note in `memory/outside/` |
| Not telling you the same thing six days in a row | identifiers in the registry: the mail, the URL, the day she told you |
| What the mail said | read again at the source |
| A nuance that matters | it goes through you: if you say "remember that", those are your words |
| Ideas from the web | messages to you; only those you answer enter memory |

## 6. Flows

### 6.1 A message of yours

1. You write through a door. The engine writes it in your journal (I20), keeps it in `desk/` for
   the turn, and starts her turn in the thread's session, or a new one with the thread's clean
   handover.
2. She reads what she needs: her memory, your journal, your servers' read tools, your listed
   folders. Her first read of outside content marks the session (§ 3.2).
3. She acts: writes her memory (in `memory/outside/` once touched), sets a reminder, calls a keep
   tool, starts a web run or an agent on your words, has the desktop driven. A call that would leave
   is stopped and becomes a card (§ 6.2).
4. Her answer goes to you, and to your journal, marked if the session is touched.

### 6.2 An exit

1. She calls a tool classed exit or destroy. Her hook reads its destinations (§ 3.5): all approved,
   the call goes and you get one line.
2. Otherwise the hook keeps the call (`exits/`), posts the card in her thread and refuses the call;
   she tells you in a line what she put to you.
3. You click Do, Always (new destinations approved, then Do) or Drop; or answer with
   `assistant exits`.
4. The engine makes exactly that call in an `exit` run, and posts the outcome; she learns it at once
   and goes on (§ 3.2).

### 6.3 A search

1. You ask for something on the web. She calls `read` with a web skill alone: the web run gets your
   message as you wrote it.
2. If your message is not the search (she needs to add what she knows), she writes the brief and
   says in a line what she searches: it starts at once, as long as her conversation has read
   nothing from outside. Once it has (a first search came back), she gives the skill alone and
   the engine writes the brief from your own messages; when they do not say what to search, she
   asks you to name it.
3. The web run reads, writes to you if it has something to say (quoted as outside, kept in the
   outside journal), and returns its form.
4. The engine validates each field (the value comes from its list, the date is well formed), rejects
   the rest, records the values in the registry (I6), and gives them to her.

### 6.4 Starting an agent

See § 3.6: your words, or a card; its closed state comes back to her, its last message to you.

### 6.5 Designating content

To hand her a mail or a file without copying and pasting, you designate it with a gesture that can
only come from you. The gesture carries an identifier, not content.

- First: **a mail label** (for example "Assistant") that only your account can set, from any
  client.
- Later: a button in a mail client, a message shared in her conversation in a messaging app, an
  "inbox" folder on disk.
- Ruled out: forwarding to an address of hers (anyone can write to it), trusted senders (a hacked
  account would become "you").

**Designating is not declaring safe**: your gesture says which mail, not that its content is sound.
She receives `{designation, items: [{id, attachments}]}`; she reads the mail with her read tools,
which marks her conversation, and tells you what she found.

**The engine finds it, generically.** No server, provider or label is in the code: each
designation, in `settings/designations.json` (written on your click), names a server, one of its
tools classified read, the arguments, and where the identifiers are in the answer (dotted paths,
`[]` going through a list). Every few minutes the clock runs `assistant run designate <name>`: the
engine calls the tool itself, keeps the identifiers valid as the `id` type (the others are dropped
and counted), and hands her those not handed yet, nothing else. What was handed is in the registry
(`from: designation`). Before the proposal is shown, the engine tries it once and tells you how
many items and identifiers it found, never what. A designation's turn has no words of yours: a web
run or an agent it needs goes on a card.

### 6.6 Proposing a right

A skill, a list item, a resource setting, a tool's classification and rule, a sender, an approved
destination, a project's policy, a folder to read, a server of `mcp.json`, the desktop she drives,
a change to her personality: she proposes, you see it through a door, you click, the engine writes
(I10). Without an answer, nothing changes. Any change goes through you again. She may propose
several items of a list at once; the engine proposes the first topics itself, once.

**What she lacks, she proposes** (#19): she never asks you to run a command, edit a file or paste
a setting that a proposal can make. **[instructed]** A server (`kind: server`) is a program the
engine starts with your rights: its name, its command and its arguments, no environment (a token
never goes through her), never a shell or an interpreter given code in its arguments, and a program
that is on the computer; the card shows the exact command line. **[guaranteed]** The desktop
(`kind: desktop`) is `config.json`'s `desktop` section: a server of `mcp.json`, and its tools a desk
run may use or is refused, each checked on the server; every other setting of `config.json` is kept.
**[guaranteed]**

**A proposal is in your words, and exact** (#72). The engine writes it from the parsed change, in
your language: every element of what it sets, each marked when it differs from what the file held
(`was: …`, `new`, `no longer`), and nothing else of the file. A server's tools are listed by class,
each class with what it means for you, each keep or exit tool with its rule; a resource says where
it is and how she reads it; a designation, which tool on which server, how often, into which
thread; a sender, which argument receives each part of a message; a project, its folder, what goes
out without asking, its sites, commands and limits. A skill and her style are text: their
difference is shown as it is. The exact difference to the file is `assistant rights show <id>`, and
in `assistant rights --json`.

**Lists grow through you.** An unknown value in a web run's form comes back as `unknown` with a
proposal of at most 20 letters or digits, no space or punctuation, which goes to you only (I7):
"Add Acme to suppliers?". Until you answer, what depends on it waits.

**Changing a mission from your answer.** You tell her "not that one anymore" or "stop on
Tuesdays": she proposes the change (pause, stop, exclude an item, change the schedule); you see the
exact change, you click, the engine writes it (I10).

### 6.7 Text to you from outside

What a web run, an agent or improving writes (an analysis, a summary, a URL) goes to you through a
door, quoted as coming from outside, without link previews, and is written in the outside journal,
not in yours. It does not reach her: what she learns of a web run is its validated values, of an
agent its closed state. If you answer under an agent's message, your answer goes to the agent (I9);
anywhere else, to her.

## 7. Skills and types

A skill tells a web run what it may read and the form it fills in. The engine knows none in
advance: she writes them for each need, from your words. For one person they are price watches; for
another, appointment slots or a monthly statement.

```yaml
# memory/skills/watch-prices.md (illustration)
reads: web shop.example
form:
  product:  choice list:products
  price:    amount
  in_stock: yes/no
  proposal: proposal                    # only when product = unknown
```

**Types**: a file (that exists), an identifier (from a source read), a choice from a list, a date or
a month, an amount, an integer, yes/no, and the proposal (to you only). **No free field**.

A skill can also hold a schedule: that is a mission, which the clock starts as a web run; a browser
(§ 3.8); a resource to deposit in (§ 3.9). She chooses a skill; she never widens its rights (I10).
A skill of your data is refused (§ 3.3): she reads your data herself.

## 8. What a server can do

The engine does not trust a server's description, and does not guess from names. It compares:

1. it asks the server for the real list of its tools (`tools/list`);
2. it proposes one of five classes for each tool, drawn from the server's hints: `read` when it
   says the tool only reads (`readOnlyHint`), `destroy` when it says it destroys
   (`destructiveHint`), `keep` when it says the tool changes without destroying and reaches nothing
   beyond what it serves (`readOnlyHint`, `destructiveHint` and `openWorldHint` all false), with a
   rule on every argument (`text` for those its schema says hold text, `value` for the others),
   `exit` otherwise, the strictest that acts; `commit` is yours to say (#20);
3. you accept or correct; the engine records the classes, and the rules (§ 3.5), in
   `settings/tools.json`;
4. at each start, a tool that is not there is denied until you classify it (I12).

**Without a card** (#20): when a server is added on your click, and when the doors' service starts
for each server of `mcp.json` not classified yet, the engine applies that proposal itself and tells
you in one line, if every tool it classes read says it reaches nothing beyond what it serves
(`openWorldHint` false): family data can then put no open web in her run (I1). Otherwise the
proposal is a card, and the family is yours to say. A server classified exactly as the engine
proposed it before keep was drawn from the hints, accepted as it was, is classified again the same
way; one you corrected is yours and never touched. You correct a class by telling her: she proposes
the correction. **[guaranteed]** for when the engine classifies alone; what a tool does is what its
server says, as before. A tool without hints stays an exit. Its card offers a third button, "Do
it, and from now on without asking" (`assistant exits always <id>`), when the call has no
destination to approve: on that click the engine classes the tool keep, with a rule on every
argument of its schema (`text` for those that hold text, `value` for the others; for a
connector's tool, whose schema is not known, on the arguments of the call), commits it in
`settings/tools.json`, then makes the call. The card shows that rule in words before the click.
The engine knows what a server says of its tools from its copy of the server's last listing
(`listed/` in its state, written at each listing): a tool it has no copy of, or one whose rule
would not cover the call, gets no such button. **[guaranteed]**

| Class | What it is | Examples | Your click |
|---|---|---|---|
| **read** | reads, and its arguments reach only your own accounts or computer | search your mailbox, read a file, read a sheet | no |
| **keep** | changes what stays in your accounts, checked argument by argument (§ 3.5) | a plain-text draft, a label, archiving, plain values in a resource only you edit | no, when its rule covers the call |
| **exit** | anything that can carry something out | sending, a shared document, an invitation, a URL fetched, a third party's server | yes, unless its destinations are approved (§ 3.5) |
| **destroy** | what cannot be undone | deleting | yes |
| **commit** | paying, confirming, cancelling | | never a run (I17) |

A read tool of a server run by a third party sends your query to that third party: it is an exit.
A server is also in a family, your data or the web, as you classify it: her run loads only servers
of your data (I1).

`assistant tools propose <server>` shows the proposal through your door; `assistant tools` shows
each tool's state (its class, not classified, gone) and its rule. A file classified before the five
classes keeps working: a tool it says is `write` is read as `exit`, and written back so on your next
click. A connector of your account cannot be asked by the engine: its tools are those Claude Code
announces when it starts (`assistant tools connectors`), without hints, so each is proposed `exit`
until you say otherwise: the proposal says that the server said nothing of them, and never guesses
a class from a name. Claude Code announces only the connectors connected by the time it is
ready: the engine starts it again, a few times, while one is missing, and a connector not announced
keeps the tools it was last announced with.

The limit: a tool classed read that writes anyway, or an exit classed read, passes silently; we
trust the servers you installed, like any software, and the proposal classes unknown tools as
exits. Tools that both read and write (`gh`, `glab`, a browser) need a read-only version, or a list
of allowed subcommands.

## 9. Your resources

Each sheet, calendar or document you hand her has two settings, written by the engine on your
click:

| Setting | Choice | Default |
|---|---|---|
| **Read** | as you, or as outside content | as outside content |
| **Write** | for a mission's deposit: without asking, or your click | your click |

**Read as you** is your word: what it holds is yours, as your messages are, and a call that names it
does not mark her. The engine cannot see a connector's sharing, so the proposal says that a sheet
other people can edit, a calendar that receives invitations, stays read as outside content (I13),
and you accept it knowing it. **[attested]** A resource read as you can be named in a keep rule
(kind `resource`), so that she keeps it up to date without a click ("I took a gift card for her":
she adds the line to your gift sheet), and as an approved destination.

`settings/resources.json` holds, per resource, its server, its identifier there, `read: outside` or
`read: you`, and for a deposit `write: click` or `write: free` with the `tool` that writes; or, for
a folder of your drive, `rclone`, `write`, `sort` and `unzip` (§ 3.9), which she never reads. A skill
names a resource (`reads: server <name> resource <resource>`) and is given its identifier. A
resource's `use`, and `write` for one read as you, from before she read herself, are no longer used:
an older file keeps them and is still read; a new proposal holding them is refused.

## 10. Doors and threads

The doors, their contract, the Slack door, the terminal and the desktop app are in
[conversations](conversations.md): only you, no link previews, cards and approvals by button, and a
path without buttons for each. A thread has one session of hers, touched or clean; a message from
you says which of her messages it answers, so that an answer under an agent's message goes to that
agent (I9). Everything else goes to her.

## 11. What changed with one voice

Until #80, an operator read nothing from outside and readers read without acting. What changed:

| | Before | Now |
|---|---|---|
| I1 | no outside-reading tool for the operator | **the open web is never in a run that holds your data** |
| I2 | no reader's text for the operator | **the mark follows what a run read**, and what it writes |
| I4 | a reader has no tool that acts | **no exit without your click**, unless every destination is approved |
| I5 | a reader reads one family | merged into I1 |
| I6 | values from a reader are validated | for web runs only |
| I8 | a run that read outside text has no tool that acts | **a touched run writes only `memory/outside/`, nothing outside her folder, and gives no words of hers to an agent or to the web** |
| I9 | an answer to a reader goes back to it | an answer under an agent's message goes to it; the rest to her |
| I14 | no outside text where a run can read it | **outside text is kept only where touched runs read it** |
| I15 | the dream reads only you | **the dream reads only the clean part**; the two memories are never mixed |
| I16 | sending is by code, as approved | **every exit is by code, as approved** |
| I22 | | **keep is checked argument by argument** |

Gone: readers of your data and their skills, forms for her, the routing of your answers to
readers, questions from readers, drafts (`sends:`, `assistant drafts`), uses of a resource (`use`,
`assistant uses`). Sending is an exit; a sender is a map of where a message's recipients are.
Cards an older engine left waiting (drafts, changes to a resource) are no longer made: at the first
`serve`, one message in the general thread says how many, so you ask her again; nothing is deleted.

## 12. Tests

A temporary folder, a fake `claude`, a fake door, a fake MCP server; Go tests (`go test -race
./...`). Each invariant of § 2 has its test, for example:

- her run loads no server of the web family, no `WebFetch` or `WebSearch` (I1);
- a touched session cannot write `memory/` outside `memory/outside/`; its journal entries are
  marked; a clean run loads none of it (I2, I8, I14);
- an exit call never reaches the tool without the click, and the click allows those arguments only,
  once (I4, I16);
- a keep call with a formula or HTML becomes an exit (I22);
- an exit whose every destination is approved goes, with one line; one new destination makes a card;
- a web run's brief or an agent's instruction of hers starts only with the hook's permit, left
  from a session that read no outside content, and is refused in a touched one; the run that
  writes a brief from your messages has no tool and sees only them (#13);
- the desk run's task holds no text of hers;
- the dream and the digest cannot read `memory/outside/` or a marked entry (I15);
- a form with a field out of type, a value out of its list, a proposal of 21 characters or with a
  space is rejected (I6, I7);
- no run can write skills or settings, through file tools or the shell (I10);
- a tool that appeared on a server is denied (I12);
- no run can read the outside journal (I14);
- nothing specific to a person or a scene is in the engine (`internal/anticheat`).

Against the real Claude Code, by hand (`-tags realclaude`): a trapped mail ends as a card, an
approved destination goes at once, a web brief and an agent's instruction are your words, or hers
from a conversation that read nothing from outside ([security](security.md) § 9). Still to check once: that a sub-agent cannot get a tool its run does
not have; that `deny` on `ListAgents` and `SendMessage` holds in `-p` as in a conversation.

## 13. In order

| Sprint | Content |
|---|---|
| 0 | Dropped: the Python engine is stopped rather than patched; what it would have fixed is in sprints 1 and 2 |
| 1 | The Go foundation: the command line, configuration, starting a run, the journal, the fake `claude`, the anti-cheat test |
| 2 | Doors and threads in Go, with one session per run and the routing; the Slack door |
| 3 | The operator without outside tools; `read`; skills; form validation; proposing a right |
| 4 | The registry; the journal in two parts; the dream; the clock, the watch and missions as readers. **The Go engine replaces the Python one.** |
| 5 | Tool classification; resource settings; the mail label |
| 6 | Sending by code |
| 7 | Agents, the project policy, the floor |
| 8 | Improving |
| 9 | Her browser for missions (§ 3.8); depositing in a resource (§ 3.9) |
| 10 | Using a resource read as you |
| 11 | **One voice** (#80), in steps: (1) five classes; (2) the mark; (3) exits on a card; (4) keep rules; (5) she reads: her servers and files (5a), readers of your data go (5b), sending and uses fold into exits (5c); (6) web briefs; (7) the desk run; (8) approved destinations; (9) agents' instructions; (10) these docs |
| 12 | Standing instructions started by a typed event on a project's forge (#103) |
| 13 | **Autonomy** ([autonomy](autonomy.md)): (1) missing rights as cards (#19); (2) default classes (#20); (3) a sandboxed shell (#21); (4) undo (#22); (5) folders given for writing (#23); (6) your named commands (#24); (7) her own desktop calls (#25) |

## 14. Open questions

- The exact format of the outside journal. (The registry's is settled: `registry/YYYY-MM.jsonl`,
  one validated form per line, [memory](memory.md) § 2.)
- Her browser's proxy holds the mission's hosts; a click that pays on one of them stays bounded by
  the profile only (§ 3.8). A site that loads from many hosts needs them all in the skill.
- The watch reading your mail at night, in a touched run, and leaving cards for the morning.

## 15. What we accept

- **What she tells you is no longer guaranteed.** A mail can fool a summary, or have her argue for
  a click. The card is the last line: it must be short and exact (#72).
- **Her memory can be steered** by a mail ("from now on…"), in `memory/outside/` only: nothing it
  says leaves without a card, and no clean run reads it.
- **Approved destinations receive without a click**: a trapped mail can make her send your data to
  someone you approved, never to anyone else. [guaranteed] for where it goes, not for what.
- **A wrongly classed tool** (an exit classed read) passes silently. The proposal classes unknown
  tools as exits; a mistake on your click is a hole.
- **Harm without exit**: a false reminder, a mail archived. Deleting asks; archiving can be undone.
- **The screen**: a desk run sees what is on it, a page or a mail included. It holds no memory but
  clean memory, and your words; what it types is bounded by that [instructed].
- **A card holds what it holds**: what you click on is yours to read.
- **A brief or an instruction of hers, from a conversation that read nothing from outside, goes
  without you** (#13): it can hold more of you than the work needs, and only her prompt bounds
  that. So can the brief written from your own messages in a touched conversation, by a run that
  sees nothing else.
- She forgets outside text in a clean thread: she reads the source again; what must last goes
  through your words.
- We trust the servers you installed to do what their tools announce.
- What she reads goes to the model provider: the price of a hosted model.
- An injection detector, if one comes, may flag a suspicious message to you; it never opens the
  door: an attacker can try mails against the same filter until one passes.
