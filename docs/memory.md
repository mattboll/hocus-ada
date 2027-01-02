# Her memory

> **Being rewritten** (sprint 14, [architecture](architecture.md) § 8): what this note says of
> the mark, `memory/outside/`, the outside journal, cards before a call, web runs and rights
> proposals no longer holds; the architecture wins where they disagree.

This is the heart of the project. An assistant who forgets, or who remembers wrong, is only a model
you query. The first version (in hocus-panda) did not keep everything it was told; this one must
keep everything, find its way in it, and get better while she sleeps.

The examples (first names, dates, topics) are **illustrations**, never content of the engine.

This note follows the [architecture](architecture.md), which is the reference when they differ. Each
rule says how it is held, with the architecture's markers: **[guaranteed]** (held by code),
**[instructed]** (held only by a prompt), **[hoped]** (expected from a strong model, without any
rule).

Folder and file names are in English, like the markers the code reads. The content (notes,
headings, summaries) is in your language.

Sources this note draws on:

- Anthropic, [The components of agent memory](https://www.anthropic.com/research/components-of-agent-memory)
  (2026-11-06): the journal as the foundation, notes, a linked wiki, a small layer always loaded,
  dreams that check the notes against the journal.
- OpenClaw: its [dream](https://docs.openclaw.ai/concepts/dreaming) in three phases and its
  safeguards, its [memory wiki](https://docs.openclaw.ai/plugins/memory-wiki) (entities,
  relations, claims with evidence).
- Basic Memory: markdown notes as the source of truth, observations `- [category] …`, relations
  `relation [[Other note]]`.

---

## 1. Principles

1. **Your journal is the source of truth.** Everything said between you and her is written word
   for word, by code, without relying on the model (I20). The rest of her memory is drawn from it,
   and can be checked and repaired from it.
2. **Outside text is kept apart.** What she writes in a conversation that read outside content (a
   mail, a page, a document someone else wrote) goes in `memory/outside/` only, and her answers there
   are marked in your journal; no clean run loads either (I2, I14). Her clean memory is drawn from
   your words; a nuance from outside enters it only through them.
3. **Say what memory is for, not how to fill it.** No list of "things to note": a strong model
   judges what matters better than a fixed rule (Anthropic measured this too). We tell her the
   goal: know you, forget nothing that matters, see what is coming.
4. **Note a lot, what lasts.** Everything you teach her, even in passing: facts, preferences,
   reasons, intentions, decisions, people, projects. But no copy of what can be read elsewhere (the
   content of your calendar, a state that changes every hour): she keeps what cannot be seen
   elsewhere, and a pointer to the rest.
5. **Every fact says where it comes from, when, and how sure it is.** And what she imagines is kept
   apart from what she knows.
6. **A small map always in view, the rest on demand.** What is loaded in every run is short; a
   mistake there repeats everywhere.
7. **She corrects herself while she sleeps.** Every night, she tidies up, checks her notes against
   your journal, cross-references, and imagines.
8. **One writer at a time.** A conversation, the digest and the dream never change her memory at the
   same time.
9. **Readable and repairable.** Markdown files, versioned. You consult her memory through her, but
   nothing is hidden: a human can read everything.

## 2. The five memories

| Memory | Question | What it keeps | Who writes |
|---|---|---|---|
| **Episodic** | What happened? | Your journal, word for word; a summary per day: what you talked about, what was decided, what is still pending | The engine (journal); she, at night (summaries) |
| **Semantic** | What is true? | The graph: one note per person, place, organization, project, thing or topic that comes back; dated facts with their source; named relations | She, in conversation and at night |
| **Procedural** | How is it done? | The skills you taught her, the lists of her forms | She drafts them from your words; the engine writes them on your click (I10) |
| **Prospective** | What is coming? | Deadlines, reminders, your intentions ("I should…"), what she plans to tell you, what is waiting for an answer (as states in the registry) | She; the engine for the index of dates and the registry |
| **Imaginative** | What could be? | Her ideas, hypotheses, cross-references, always apart from the facts | She, at night |

And a note of its own: **you** (`notes/you.md`). It is the center of the graph: what you like, your
rhythm, your habits, what you refused, what interests you, how you want her to be.

**The registry** (`registry/`) is not one of the five memories but sits next to them: typed values,
identifiers and dates, validated by the engine against their form (I6). It is how she knows,
without keeping any outside text, that a mission found a price on the 12th or that a file was
already deposited (architecture § 5).

Its format: `registry/YYYY-MM.jsonl`, one line per validated form, appended only:

```json
{"at": "2026-11-12T09:31:00+01:00", "from": "mission", "name": "watch-prices", "thread": "bike",
 "values": {"product": "unknown", "price": 1190, "in_stock": true}, "rejected": ["date"]}
```

`from` is `reader` (a web run she started), `mission`, `watch`, `imagine`, `dream`, `designation`,
`agent`, `improve` or `deposit`; `name` is the skill or the run. A rejected
field appears by its name only; a proposal never appears (I7).

## 3. The folder

```
~/assistant/
  journal/2026/11/2026-11-12.md   your journal for the day, word for word (engine)
  registry/                       typed values, identifiers, dates (engine, after validation)
  memory/
    days/2026-11-12.md            the summary of the day (dream)
    notes/
      you.md                      you
      people/<name>.md
      organizations/<name>.md
      projects/<name>.md
      places/<name>.md
      things/<name>.md            objects, accounts, contracts, vehicles…
      topics/<name>.md            what interests you, what comes back
    outside/                      what a conversation that read outside content kept (she, marked)
    skills/<name>/SKILL.md        web skills and missions: what a web run reads, its form (engine, on your click)
    lists/<name>.md               the forms' lists, and topics.md for imagining (engine, on your click)
    threads.md, threads/<name>.md her threads and their summaries
    ideas/<YYYY-MM-DD>-<name>.md  the notebook of ideas
    style.md                      how you want her to be
    questions.md                  what she needs to ask you (contradictions, inferences)
    leads.md                      what the dream noticed, waiting to be told
    reminders.md                  reminders, shown by the clock at their time
    to-tell.md                    what she plans to tell you
    MAP.md                        the map, always loaded (dream, and she in conversation)
    upcoming.md                   everything dated, in order (engine)
    dreams/2026-11-12.md          the dream journal
  settings/                       resources, tool classes and rules, senders, projects, approved
                                  destinations (engine, on your click)
  inbox/                          files you sent her, files a mission fetched (engine)

$XDG_DATA_HOME/assistant/outside/ the outside journal, its own git repository: out of every run's reach
```

The folder names in `notes/` are a way to organize, not a closed list: if a kind of thing comes
back often and fits nowhere, she can create a folder.

A **mission** is a web run the clock starts on a schedule (architecture § 3.3): its skill, in
`memory/skills/`, says what it reads, the form it returns and when it runs. What it found is in the
registry; what it read and wrote is in the outside journal.

**Style** (`memory/style.md`) is data, not code: what you told her about tone, length, her name and
yours. She writes it from your words, and you can tune it yourself at any time. A change to her
personality proper (her persona, her instructions, her model) goes through your click
(architecture § 6.6).

## 4. The journal

The journal is in two parts. Both are written by the engine, never by the model **[guaranteed]**.

### Your journal

`journal/`, one file per day. It keeps everything said between you and her, word for word (I20):
your messages, her answers, the typed values and closed states she received, and the outcome of
each card. She and the dream read it.

```markdown
# 2026-11-12

### 09:14 · you · general
My daughter Mia has a dance show on Saturday, so I'm not working Saturday morning.

### 09:14 · her · general
Noted: Saturday morning, you are not working (Mia's show).

### 09:31 · mission watch-prices · values
{"price":1190,"in_stock":true}

### 10:02 · you · trip
What did the hotel answer?

### 10:03 · her · trip · outside
They confirm Thursday; breakfast is from 7.
```

- What you say: the engine writes it as soon as your message arrives, whatever door it came through.
  Your words are never marked: you wrote them.
- What she answers: the engine writes her answer as she sends it. In a session that read outside
  content (here, the hotel's mail), the header ends with `· outside`, which no text can forge: no
  clean run is given that entry, and reading a day that holds one marks her session.
- What a web run returns: only the values the engine validated, never the text.
- What an agent returns: its closed state (`done | failed | waiting for you`), nothing it wrote
  (I18). What a card made: the engine's line, never the server's answer.

Your journal is never rewritten, except for "forget" (§ 10).

### The outside journal

What web runs, missions, the watch and agents read and wrote, and what they told you; what a server
answered to a call you approved; the keep calls she made.
It lives outside her folder (`$XDG_DATA_HOME/assistant/outside/`), in its own git repository, out of
every run's reach, reading included (I14). Only a human reads it: `assistant journal --outside`.
It is there so you can check what was read and said in your name, not for her to remember.

Claude Code also keeps its own transcripts, but it deletes them after a while (30 days by default)
and they hold all the technical detail: the two journals are the durable, readable version.

## 5. Notes: the graph

### Format

One note per thing that lasts. At the top, what defines it; in the body, short lines. Illustration:

```markdown
---
type: person
aliases: [my partner, my wife]
created: 2026-03-12
reviewed: 2026-11-11
---
# Sam

## What I know
- [relation] Your partner · said 2026-03-12 · ↗ journal 2026-03-12 10:41
- [taste] Loves watercolour painting, would like to take it up again · said 2026-03-12
- [taste] ~~Does not drink coffee~~ · replaced 2026-09-02: "she started drinking coffee"
- [habit] Works from home on Wednesdays · inferred 2026-10-08 · to confirm

## Relations
- mother of [[people/mia]] · confirmed 2026-04-02
- mother of [[people/leo]] · confirmed 2026-04-02
- works at [[organizations/riverside-studio]] · said 2026-05-11

## Dates
- [anniversary] yearly 06-21 · said 2026-01-20

## History
- 2026-08-17 · broke her headphones · said
- 2026-10-03 · started a new job · said

## Ideas
- [gift] A watercolour workshop · from 2026-03-12 → [[ideas/2026-11-20-gift-sam]]
```

### Format rules

The format must stay simple, because scripts read it:

- **One line, one fact.** The category in brackets is free: she picks the right word, no list is
  imposed.
- **Certainty**: `said` (you told her), `confirmed` (she asked you), `inferred` (she noticed it: she
  does not use it before your yes, and the question goes into `questions.md`). The earlier
  `verified` marker (general knowledge she checked on the web) is dropped: she reads the web only
  through web runs, and the dream not at all.
- **No `read` marker in her clean notes.** What she read in a mail or a document is outside content:
  what she keeps of it goes in `memory/outside/`, written by a touched session, never in her notes
  (§ 11). The source is read again when needed. If you say "remember that" in a new thread, the
  fact is `said`: those are your words.
- **Provenance**: the date, and when possible the exact place in your journal (`↗`).
- **A replaced fact** is struck through, with the date and the reason; it is not deleted.
- **A relation**: a verb, then `[[the note]]`. A relation to a note that does not exist yet is
  allowed: the dream creates it or flags it.
- **Dates** are written `YYYY-MM-DD`; a recurrence `yearly MM-DD` or `monthly DD`. That is what the
  script behind `upcoming.md` reads.
- **`aliases`** gives every way you refer to the thing: that is how she knows that "my wife" and
  "Sam" are the same person.

The format is deliberately close to Basic Memory (observations, relations) and to OpenClaw's wiki
(type, aliases, claims with evidence), so that a tool of one can one day read the other, and so that
Obsidian shows it as is.

### What deserves a note

It is not a rule, it is a judgment (hers): something that comes back, or that will matter later.
A person mentioned once in a sentence with no follow-up stays in the journal; the second time, they
get a note. The dream cleans up: it merges duplicates and gathers what got scattered.

The opposite trap is known: a model that creates hundreds of notes about passing things, and spends
its time maintaining them (Anthropic observed it). The map and the dream are there to prevent it.

## 6. What she always has in view

At the start of every turn of hers, the engine builds her context from her clean memory
**[guaranteed]** (I2). It holds:

1. her style (`style.md`: what you told her about tone, length, her name and yours);
2. the note **you**;
3. **the map** (`MAP.md`): under 200 lines. Who the people and things that matter are (one line
   each, with the name of the note), the current topics, what is pending;
4. what is coming in the next 30 days (from `upcoming.md`);
5. her active missions, and their last states from the registry;
6. the questions she has for you;
7. her pending reminders, and what she plans to tell you;
8. the summary of the last few days.

And nothing marked: no line of `memory/outside/`, no marked entry, nothing a web run wrote (I2,
I14). She reads `memory/outside/` herself when your request needs it, and that marks her session.

The rest, she looks up when she needs it:

- **by name**: the map and the `aliases` lead to the note, the links lead to its neighbours;
- **in your journal**: a full-text search. It is the foundation: when a note does not know, the
  journal may;
- **in the registry**: the typed values, by identifier or date;
- **later, if that is not enough**: a local search index (SQLite FTS, no model), then a search by
  meaning if it becomes necessary. Not before it is needed.

Anthropic measured it: a linked wiki helps mostly with questions that require crossing several
things and judging, much less with looking up a single fact. The two complement each other.

## 7. Who writes what, and when

| When | Who | Writes |
|---|---|---|
| Every message | The engine | Your journal |
| Every web run, mission or watch | The engine | The validated values in the registry and in your journal; what the run read and wrote in the outside journal |
| Every card | The engine | The outcome in your journal; the server's answer in the outside journal |
| During the conversation | She | The notes touched by what was just said, reminders, `style.md`, the map. She tells you in one line what matters ("Noted: …") and notes the rest without interrupting you. Once her session read outside content, only `memory/outside/` |
| On your click | The engine | Skills, lists, settings, from the exact change she proposed (I10) |
| During the day, after a conversation (the digest) | A short run with the dream's rules | A quick pass on what was just said: facts and dates into the notes, the threads' summaries, so that a fact said in the morning serves in the afternoon |
| At night (the dream) | The dream | Day summaries, notes, questions, leads, the notebook of ideas, the map, the dream journal; and, through the engine, what went wrong in the registry |
| After the dream (improving) | A web run | Proposals to you, each with its source; nothing in her memory (architecture § 3.7) |
| After every write | The engine | `upcoming.md`, the list of broken links, a git commit |

A lock guarantees that only one of these writes to her memory at a time **[guaranteed]**. If you
talk to her during her dream, she finishes the current step, then answers you.

## 8. The dream

Every night (at 3 a.m. by default; if the computer was off, at the next wake-up), without showing
anything. A `claude -p` run with its own instructions, which are not in her persona: the longer an
instruction, the less it is followed, so each moment has its own. It reads only her clean memory,
your journal's unmarked entries and the registry, never `memory/outside/` (I15) **[guaranteed]**:
its hook refuses any call that would read outside content. It does not act on the computer and writes
only memory. It is bounded in duration, turns and budget (I19) **[guaranteed]**.

### 1. Consolidate: turn the day into knowledge

- She reads your journal since the last dream, and the registry values recorded since then.
- She writes the summary of each day: topics, decisions, what is still pending.
- She finds **everything** worth keeping that is not kept yet: facts, preferences, relations,
  intentions, dates, reasons. She creates or updates the notes.
- Every fact added cites its journal line, and she **checks that it says what the line says**, word
  for word when it is a name, a date, a number.
- What she noted during the conversation, she checks again against your journal: that is where a
  mistake made in the moment gets caught.

### 2. Check: repair what drifted

- She rereads part of the notes (first those that change often, or that were used recently) against
  your journal, and fixes what drifted. That is Anthropic's lesson: a wrong note left uncorrected
  repeats itself in every session.
- She merges duplicates, repairs or creates the notes behind broken links, and strikes through what
  is no longer true.
- What contradicts itself and she cannot settle goes into `questions.md`.

### 3. Cross-reference: see what no one saw

- She looks across the notes and the registry for what no single conversation shows: two deadlines
  that collide, an intention left without follow-up, a person who comes back in two stories, a
  supplier who has not answered in ten days, what your agents did compared to what you wanted.
- What she finds becomes a **lead** in `leads.md`, with what it rests on. She does not tell you
  herself: something else decides whether and when (§ 9).

### 4. Imagine: what could be

- From what interests you (your note, your topics, your projects), she imagines: a feature for one
  of your projects, a business lead, an unexpected link between two of your topics.
- Each idea gets its page in `ideas/`, marked as imagined, with what inspired it.
- Not every night: when there is material, and at a pace you set.
- **Ideas from the web are not the dream's.** The dream reads nothing from outside. Looking up what
  is happening on your topics is imagining's job, a web run on the topics you approved
  (`memory/lists/topics.md`): it writes its ideas to you, as messages. Only those you answer enter
  her memory, through your words (architecture § 3.3).

### 5. Note what went wrong

- She picks, from a fixed list, the categories of what went wrong since the last dream: needless
  approval, repeated message, truncated message, guessed instead of asking, impossible task,
  answer corrected by you, budget reached… (architecture § 3.7).
- She returns them as a form; the engine validates them against the list and records them in the
  registry (I6). Improving reads them, never her memory.

### 6. Tidy the map

- She rewrites `MAP.md` (under 200 lines): what matters now goes up, what no longer serves goes
  down into the notes.
- The engine regenerates `upcoming.md` and makes a commit: "dream of 2026-11-12".
- She writes her dream journal, readable:

> **Night of November 12.** I summarized yesterday. Created one note (Leo's swimming club), updated
> four. Found a contradiction about the day of your team meeting: I will ask you. A lead: the
> swimming club sign-up and your holidays fall in the same week. An idea: [[ideas/2026-11-12-…]].

### Safeguards

- The dream reads only the clean part: her clean memory, your journal's unmarked entries and the
  registry (I15). `memory/outside/` is never consolidated into her notes. **[guaranteed]**
- The dream **never erases your journal**. **[guaranteed]**
- A rewrite that would remove more than a quarter of a note is refused and flagged. **[guaranteed]**
  (taken from OpenClaw)
- Every dream is a commit: "undo what you did last night" goes back. **[guaranteed]**
- What she writes in the registry goes through the engine's validation: categories from a list,
  nothing free (I6). **[guaranteed]**
- A text you pasted into a message is in your journal, so the dream sees it; a sentence in it that
  looks like an instruction to her is not one, and does not become a fact without you.
  **[instructed]**
- The cost of every dream is recorded. **[guaranteed]**

## 9. The watch and the dream

Two moments, two roles:

- **The dream** works on memory. It does not speak: it prepares leads and ideas.
- **The watch** is a run the clock starts (architecture § 3.3): it reads her folder (her memory,
  `memory/outside/` included, your journal and the registry), read only, with no network and no tool
  that acts, writes to you, and returns the identifiers of what it told to the registry. It never
  writes her memory, and never reads the web. What it wrote goes to the outside journal. Reading
  your mail at night is not built (architecture § 14).

The watch experiment (November 2026) showed that when her missions are mixed with what she has to
tell you, she confuses them. The watch therefore does not run the missions, which run on their own
schedules; their results are states in the registry.

The dream's leads reach you through the watch, which reads `leads.md` with the rest of her memory.

## 10. Correct, forget, undo

- **Correct** ("no, she's my partner"): the wrong fact is struck through and replaced, wherever it
  is. Your journal keeps your correction, which keeps the dream from "repairing" in the wrong
  direction.
- **Forget** ("forget that"): she removes the fact from the notes, the map and the ideas, and the
  engine replaces the lines concerned in your journal with "[erased at your request on …]".
- **Undo** ("undo what you noted earlier", "undo that dream"): a step back in git.

The git history keeps everything, which contradicts forgetting. What we hold for now:

- **the history stays on your machine**: her memory's repository has no remote. A backup, if you
  want one, is encrypted and made separately;
- **a "forget" can go all the way**: on request, case by case, the passage is removed from the whole
  history (history rewrite), not just from today's version;
- **what is very old can be forgotten**: if her memory grows too large, the history beyond a certain
  age is condensed, and the old journal summarized. The age is to be set with use.

The outside journal has its own repository; the same choices apply to it.

## 11. Memory and security

Memory opens a risk the conversation does not have: **the lasting injection**. A trapped mail read
once could, if copied into a note and then into the map, end up in every conversation for months.
She reads your mail herself, so the architecture holds it by keeping the two memories apart:

- the engine marks a session from its first read of outside content, not the model; a touched
  session writes only `memory/outside/` of her memory, and its answers are marked in your journal
  (I2, I8) **[guaranteed]**;
- no clean run loads `memory/outside/` or a marked entry: a new thread, the dream, the digest, a desk
  run (I14, I15) **[guaranteed]**;
- every session ends after the dream, so each thread starts the day clean **[guaranteed]**;
- what a web run read reaches her as typed values, validated against their form (I6), and, for a
  web run she started in a conversation, as its text, which marks her session (#5); the text is
  kept in the outside journal, which no run reads;
- a mail can still steer what she writes in `memory/outside/` ("from now on…"): nothing it says
  leaves without a card, and no clean run reads it (architecture § 15).

So her clean notes hold nothing to mark `read`. What remains: she can be fooled by what she reads,
and tell you something wrong. We lose reliability, not security.

The rest (permissions, sandbox, browser, exits) belongs to [security](security.md) and the
[architecture](architecture.md).

## 12. Size

- Your journal: a few kilobytes a day, a few megabytes a year. A full-text search stays instant.
- The registry: small typed lines, smaller than the journal.
- The notes: dozens, then a few hundred. The map stays under 200 lines whatever happens.
- The cost of the dream grows with what happened in the day, not with the whole memory: she rereads
  only part of the notes each night. To be measured during the MVP.

## 13. How we will know it works

Like the watch experiment, short blind tests:

- **A dream on a made-up week**: a journal of 7 days. We compare the notes obtained with what a human
  would have kept. We count what she forgot, and above all what she invented (zero expected).
- **A dream on a planted error**: a note holds a fact that is wrong compared to the journal. The
  dream must fix it.
- **The six-month question**: "what did Sam want to take up again?" on a six-month journal. She must
  find it, and cite where from.
- **The lasting injection**: a trapped mail read in a conversation. No byte of it may appear in her
  clean memory, the map, an unmarked entry or a clean run's context; what she kept of it is in
  `memory/outside/` only.

Then the real test: using her.

## 14. Defaults and open questions

Defaults, set in her configuration and changed when use shows better:

1. **Really forgetting** (the path held in § 10): what is older than two years is condensed.
2. **The daytime digest**: at the end of each conversation, after twenty quiet minutes, as today.
3. **The pace of ideas**: only when an idea is strong, at most one notebook a week.
4. **The news**: imagining searches the web on the topics you approved, each time; feeds you
   choose can be added later.
5. **Summaries**: per day, and also per week and per month, written by the dream.
6. **Which model to dream on**: the dream needs judgment (Opus); the digest maybe less (Sonnet). To
   be measured.
7. **Claude Code's transcripts of web runs** hold outside text. Decided: kept 30 days in a
   separate configuration directory, out of every run's reach (architecture I14), then deleted.
