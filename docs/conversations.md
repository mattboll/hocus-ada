# Talking to her

> **Being rewritten** (sprint 14, [architecture](architecture.md) § 8): what this note says of
> the mark, `memory/outside/`, the outside journal, cards before a call, web runs and rights
> proposals no longer holds; the architecture wins where they disagree.

How you talk to the assistant, and how she talks to you: conversations that last, one per topic,
that you find where you left them, on your computer as on your phone.

The examples (topics, channel names) are **illustrations**, never content of the engine. The
markers **[guaranteed]**, **[instructed]** and **[hoped]** have the meaning given in
[architecture](architecture.md); so do the roles (her, web runs, agents, the engine) and the
invariants (I1 to I25, [architecture](architecture.md), § 2).

## 0. What is wrong today

- **She starts from zero at each conversation.** `assistant chat` opens a new Claude Code
  session: she has her memory (her notes, the card, the last few days), but not the thread of
  what you were saying to each other. It feels like talking to someone new.
- **What she writes to you gets lost.** Her messages go to a desktop notification, too long to be
  read in full, which disappears. A click opens a new conversation, which does not know which
  message you came from.
- **Everything gets mixed up.** The bills, a purchase in progress and some paperwork end up in
  the same conversation, or in none.
- **Away from the computer, she no longer exists.**

We want the opposite: to talk to her as to someone who follows several matters with you, to read
what she says in full, to answer her where you read it, including from your phone.

## 1. The principles

1. **One thread per topic, which lasts.** Each topic has its conversation, which the next
   exchange picks up. The engine holds the threads, not the messaging app. **[guaranteed]**
2. **The engine knows no messaging app.** The terminal, desktop notifications, a desktop widget,
   Slack or another messaging app are **doors** to the same threads, plugged into the same
   contract (§ 4). The project is published for everyone: nobody has to have Slack, or any
   particular desktop. **[guaranteed]**
3. **The journal is the record, not the messaging app.** Everything said between you and her
   through a door is written word for word, by the engine: what you and she say in your journal
   (her answers in a session that read outside content marked as such); what a web run or an agent
   writes to you in the outside journal, out of every run's reach ([memory](memory.md)). A messaging app can forget (Slack's free plan shows only 90 days), delete
   or close: the journals do not. **[guaranteed]**
4. **Nothing listens on the network.** A door connects out to its messaging app, like a client;
   none accepts connections ([security](security.md)). **[guaranteed]**
5. **No one but you talks to her**, whatever the door. **[guaranteed]** (§ 9)

## 2. Threads

A **thread** is a topic of conversation: "bike", "bills", "a trip". There is always a
**general** thread, where whatever has no topic yet arrives.

### What a thread keeps

- **Its session**: her Claude Code session, resumed at each exchange (`--resume`): she remembers
  what you said to each other in this thread, word for word, on top of her lasting memory. A session
  is **clean** or **touched**: touched from its first read of outside content (a mail, a file, a
  document others edit), until it ends; every session ends after the dream, so each thread starts
  the day clean ([architecture](architecture.md) § 3.2). **[guaranteed]**
- **Its summary** (`memory/threads/<thread>.md`): where things stand, what was decided, what is
  waiting. She keeps it up to date, like her notes, in a clean session; a touched one writes what it
  learned in `memory/outside/` instead. **[instructed]** for keeping it up to date;
  **[guaranteed]** that a touched session does not write it (I8).
- **Its state**: open, dormant (nothing for three weeks), put away. **[guaranteed]**
- **Where it lives in each door**: the Slack channel that matches it, for example. Written by the
  code. **[guaranteed]**

### A conversation that does not grow forever

A resumed session reads again everything it holds at each message. It costs more and more, and
Claude Code deletes its sessions after a while (30 days by default). So when her
session becomes long or old, the code closes it: she updates the thread's summary, and the next
message opens a new session that starts from that summary and the last exchanges. A marked
exchange is left out of that handover, which says so without its text and names the day of the
journal that holds it: she reads it when your message comes back to it, and her new session is
marked from then on. For you,
nothing changes: the thread goes on. **[guaranteed]** for the handover; **[instructed]** for the
quality of the summary.

### Who receives your answer

Her messages while you are away (a reminder, a mission's report, something the watch found) come
from runs in the background, not from the thread's session. A reminder's text is yours: you wrote
it, and it is in your journal. What a mission, the watch or another of the engine's web runs
writes goes to you, quoted as coming from outside, and to the outside journal; what an agent writes
too. Never to her. A web run she started herself, in a conversation, gives its text to her instead
(#5): she answers you with it, in a session marked from then on.

The engine routes what you write:

- **An answer to an agent goes back to that agent**: written under its message. Its session is
  resumed with your answer, as your words. **[guaranteed]** (I9)
- **Everything else goes to her**: a message in the thread, a new topic, an answer to her own
  questions, an answer under a web run's or a mission's message, or under a card. **[guaranteed]**

She does not see what a mission or the watch told you at 9:00. When your answer refers to something
she has not seen ("yes, do that"), she asks you what you mean instead of guessing.
**[instructed]**

**A click is not a message.** A card's buttons (Do, Drop, and for new destinations "don't ask
again") go to the engine, which makes the call or drops it, then tells her the outcome in a turn of
her own ([architecture](architecture.md) § 3.5). A written "yes" under a card goes to her, like any
message, and makes nothing: the card waits for its click. **[guaranteed]**

Each message prepared in the background still says **which thread** it goes to: the mission's,
the one where the reminder was set, or the general thread. **[guaranteed]** (the engine refuses a
message without a thread and sends it to the general one)

### Opening a thread

She proposes, you decide:

> **She** (in the general thread): We have been talking about the bike for three days. Shall I
> open a "bike" thread so it does not get mixed with the rest? **[Yes] [No]**

- She proposes a thread when a topic keeps coming back. **[instructed]** She never opens one
  without your agreement. **[guaranteed]** (opening a thread is an action of the code, triggered
  by your "yes")
- You can also open a thread yourself, in any door.
- A thread with no news for three weeks becomes dormant; she offers to put it away when the topic
  is closed. A thread put away opens again if the topic comes back. **[instructed]**

### One exchange at a time

Threads share one memory, and the memory has one writer at a time: her
([memory](memory.md)). Messages for her that arrive while she is answering wait their turn; if
several arrive in the same thread, she receives them together. **[guaranteed]**

## 3. Doors

| Door | Reading her messages | Answering her | On the phone | What you need |
|---|---|---|---|---|
| **The terminal** | by resuming the thread | yes | no | nothing |
| **Desktop notifications** | the first line | no: a click opens the thread | no | `notify-send` |
| **A desktop widget** (hocus-panda) | in its drawer | yes | no | that desktop |
| **A desktop app** (being tried, § 8) | in full | yes, under her message | no | nothing |
| **A messaging app** (Slack first) | in full | yes, under her message | yes | an account, an app to create |

- **The terminal** is always there: `assistant chat` resumes the general thread, `assistant chat
  bike` the "bike" thread, `assistant threads` lists them. When you resume a thread, you first
  see what she wrote there since last time: shown to you, before her session starts, not given
  to her again. **[guaranteed]**
- **Desktop notifications** are now only for alerting: a short line, and a click that opens
  **that thread** in a terminal, not a new conversation. **[guaranteed]**
- **A desktop widget** gives her a place in the bar (her face, her briefing) and notifications
  that know how to wait until a screen share ends. Its door is designed in the desktop, on the
  same contract; it is not part of this step.
- **A messaging app** brings what no other door has: the phone, and a conversation you read in
  full and answer on the spot. Slack is the first (§ 7); others can follow (§ 8).

Several doors can be connected at the same time. She writes in **one** door at a time: in a thread
where you wrote or clicked from a door in the last 30 minutes, that door, as long as it runs (#1);
otherwise your main door (the messaging app if you have one, otherwise desktop notifications). Her
answer comes back where you asked, with the cards of that exchange; you can answer her from any
door. **[guaranteed]**

**One conversation, kept whole where it can be** (#1, decided on 2026-12-15):

- **A door that keeps the whole conversation** (the desktop app) says so when it is ready, and gets
  a copy of what is said in the other doors: her posts there, cards included (with their buttons:
  the first click, in either door, decides), your messages written there, your clicks. A copy is
  marked: shown with the door it was said in, it does not ring and does not count as unread.
  What the terminal says goes there too. A copy whose door is not running is lost: it shows what
  was said while it ran. **[guaranteed]**
- **A messaging app gets nothing copied**: no unread mark for what you already read elsewhere.
  **[guaranteed]**
- **Coming back to it**: when you write from a door that does not keep everything, in a thread
  whose last exchange was held in another door, the engine tells her where it was held, until
  when, and since when this door has not seen it, names the other threads held elsewhere since,
  and posts again there, with their ids, the cards of that exchange still waiting for your click.
  **[guaranteed]** She starts with a short summary when your message is a greeting or asks
  where things are, and otherwise answers and says in one line what waits on you; she judges it,
  no list of words decides. **[instructed]**
- **A fixed-time reminder also rings on the desktop**, even with a messaging app connected. The
  rest (reports, ideas, questions) goes only through the main door. **[guaranteed]**

## 4. A door's contract

A door is a **separate program**, which the engine starts and watches. They talk through JSON
lines on the program's standard input and output. Anyone can write a door, in any language,
without touching the engine. **[guaranteed]**

The engine starts `door run <config folder>` and restarts it if it stops; `door setup <config
folder>` connects it, once.

What the door tells the engine:

- `ready`: it is connected (`copies`: it keeps the whole conversation and takes the copies, § 3);
- `message`: you wrote (`thread`, or nothing if the place is not a thread: the engine puts it in
  the general one; `place` and `ref`, where and which message, for the "she is answering"
  indicator; `when`, `text`, `files`, the paths of attached files). When you write under one of
  her messages, the door also says which one (`reply_to`: that post's `id`), so the engine can
  route your answer (§ 2);
- `answer`: you clicked a button (`ask`, `choice`);
- `thread`: you created, renamed or put away a thread on your side (`action`, `thread`, `title`);
- `stranger`: someone else wrote (`who`, `text`): nothing is passed on;
- `log`: a line for her journal.

What the engine tells the door:

- `hello`: her threads, and where to put received files (`inbox`);
- `post`: a message, in a thread (`thread`, `title`), with its `id` (sent back as `reply_to` or
  `ask`; the door keeps the link between its own message and this id, across its restarts), its
  first line (`headline`), the rest
  (`text`), a label above it (`label`: "You, in the terminal", or which web run, mission or agent
  wrote it, quoted as coming from outside) and buttons (`buttons`, `ask`); to a door that keeps
  the whole conversation, a post said in another door comes with `copy` and `from`, that door, and
  `yours` when it is your message; a post whose `id` the door already shows is not shown twice;
- `chosen`: to a door that keeps the whole conversation, you clicked `choice` on the post `ask`
  in the door `from`;
- `typing`: she is answering, or has finished (`place`, `ref`, `on`);
- `open` / `close` / `rename`: open, put away, rename a thread's place.

Catching up (§ 6) is the door's business: it remembers how far it has passed messages on, and
reads again what is missing when it reconnects.

What the door guarantees:

- it passes on only **your** messages (§ 9);
- it keeps its access tokens outside the assistant's folder;
- it interprets nothing: it carries. The thread, the routing, the journals, the approvals and the
  cost belong to the engine.

## 5. Her messages: one line, then the rest

What you see first, on the lock screen or in a notification, is one line. It must be enough to
know whether it can wait. **[instructed]**

> **The bike you are looking at is 20% off until Sunday, below your threshold.**
> The size M model goes from 1,490 to 1,190, assembly included. The offer also holds in store. I
> found no end-of-stock date. Shall I tell you if it drops further before Sunday?
> **[Yes] [No]**

- The first line is a separate field of the message, which each door shows its own way: the title
  of a notification, the preview text on the phone, the first line in bold in a messaging app.
  **[guaranteed]**
- The rest is not cut: in a messaging app, you read it in full. **[guaranteed]**
- A decision comes with its buttons, and a written answer counts too ("yes, but Saturday").
  **[guaranteed]** for the buttons; **[instructed]** for understanding the written answer.
- **Not every door has buttons.** Each door shows them its own way; desktop notifications and the
  terminal have none. What only your click may decide (an approval, a call of hers to send, change
  or delete, a change to her rules, an improving proposal) says so in one line under it, and the
  command line answers it whatever the door: `assistant approve`, `assistant exits`, `assistant
  rights`, `assistant improve` list what waits; `… yes|no <id>`, `do|drop <id>`, `keep|refuse <id>` answer, through
  the same code as a click, once. A written "yes" is not one of these: it goes to her.
  **[guaranteed]**
- She read the shop's page through a web run, which wrote it to you; she tells you the closed
  values (the price, the date) and asks. Your answer goes to her (§ 2). **[guaranteed]**

## 6. When the computer sleeps

She lives on your computer: her folder, her memory, her browser. Computer off or asleep, she does
not answer, and that is accepted (an always-on machine is another project).

- What you write to her meanwhile waits in your messaging app. When the computer wakes, the door
  catches up on everything you wrote since last time, and she answers saying so ("I see your
  message from last night at 10 pm"). **[guaranteed]** for catching up; **[instructed]** for
  saying it.
- Her reminders that came due leave when the computer wakes, marked "late", as today.
  **[guaranteed]**
- A door that cannot catch up (desktop notifications) has nothing to catch up on: you do not write
  there.

## 7. Slack, the first messaging app

### What it looks like

- **One channel per thread**, and `#general` for the general thread. She proposes a new channel
  when a topic keeps coming back; at your "yes", the door creates it and invites you. A thread put
  away is an archived channel.
- Her messages: the first line in bold, the rest below, the block's buttons. You answer in the
  channel; replies under one of her messages (Slack's own threads) count as the channel, except
  under an agent's message: they go back to that agent (§ 2).
- You can send her a photo or a PDF: the door puts it in her inbox, and she receives its path. It
  is what it is: a piece that is not from you (§ 9).
- Your phone rings with the Slack app, as for any message.

### How it is made

- **Socket Mode**: the door opens a connection to Slack, and Slack sends it your messages and your
  clicks through it. No public address, no server. **[guaranteed]**
- A Slack app to create in your workspace, from a **template provided in the repository** (its
  name, its rights, its events). The template is the reference; in substance: read and write in
  the channels she is in, create and archive channels, receive your clicks.
- Two tokens: the connection's and the bot's. The door keeps them in a `0600` file outside the
  assistant's folder (`~/.config/assistant/slack.json`), which the sandbox forbids every run to
  read. **[guaranteed]**

### What you do, once

1. `assistant door slack setup`: it gives you the template to paste and tells you where.
2. In Slack: create the app from the template, install it in your workspace.
3. Paste the two tokens it asks for. It checks that they work, remembers who you are (your Slack
   identifier), creates `#general` and writes you a first message there.
4. Install Slack on your phone, if it is not done yet.

### What you should know

- **The free plan's history**: 90 days visible, deleted after a year. It does not matter to her:
  the journals keep everything (§ 1).
- **What goes through Slack is stored by Slack.** What she tells you (your purchases, your
  bills, your family) is stored by Slack, under its terms and those of your workspace. In a
  shared workspace, its administrators can export what is said there. A workspace of your own is
  the simplest.

## 8. Other possible doors

Not in this step; the contract (§ 4) is made for them.

| Door | For | Against |
|---|---|---|
| **A desktop widget** (hocus-panda) | in the desktop itself; knows how to stay quiet during a screen share | not on the phone |
| **Matrix** (Element) | open, can be self-hosted | end-to-end encryption is complicated for a bot |
| **Telegram** | set up from the phone, in two minutes | a bot's messages are not end-to-end encrypted |
| **Discord** | close to Slack | the same reservations as Slack, without a business plan |
| **ntfy** | notifications on the phone, self-hostable | one way only: you cannot answer |
| **Mail** | everyone has one | slow; a sender can be forged: proving it is you is hard (§ 9) |

### A desktop app, being tried

A window like a messaging app's, on your computer, with no account and nothing to create: the
first door for someone who has no messaging app, or does not want one. Built in Go with
[Fyne](https://fyne.io), it is also a way to see whether an app in Go fits a desktop such as
hocus-panda. It is tried on a branch of its own, and may be dropped.

**What it looks like** (the screens and their states: [desktop](desktop.md))

- Her threads on the left, as Slack's channels (a mark on those with something new), `General`
  first; a thread put away disappears. `+` opens a thread of yours.
- In a thread, her messages as in § 5: the label above, the first line in bold, the rest in full,
  the buttons; your messages beside them. You write at the bottom (Enter sends, Shift+Enter goes
  to the line). **Reply** on one of her messages says which one you answer (`reply_to`), as a
  reply under it does in Slack.
- A file dropped on the window, or chosen with the paper clip, is copied to her inbox and given
  with your message (§ 9: a received piece, not an instruction).
- "She is answering" under the thread while she does.
- Closed, the window stays in the tray; a message of hers rings as a notification whose title is
  its first line, unless you are reading that thread.

**How it is made**

- **One program, two halves.** `assistant-door-desktop run <config folder>` is the door the doors'
  service starts (§ 4): it says `ready` at once, carries the contract, and keeps the conversation
  as it saw it in `<config folder>/desktop/` (her posts, your messages, the link between a post
  and its id, the clicks, the threads), which is how the window shows a thread's past.
  `assistant-door-desktop` alone is the window, in your graphical session: it connects to the
  door, receives the conversation, then each new thing, and sends your messages and clicks. It
  keeps nothing of its own.
- **Between the two, a socket only you can reach**: `$XDG_RUNTIME_DIR/assistant/desktop.sock`, in
  a `0700` folder, `0600`, and the door accepts only a process of your own user (it asks the
  kernel who is on the other end). **[guaranteed]**
- `assistant door desktop setup` writes a launcher and starts the window at login
  (`~/.config/autostart/`), unless the package already does (in `/usr/share/applications` and
  `/etc/xdg/autostart`, under the same name). No token, no account, nothing leaves the computer.
  **[guaranteed]**
- It keeps the whole conversation (§ 3): what is said in another door arrives as a copy, "on
  Slack" beside its hour, without ringing nor counting as unread ([desktop](desktop.md) § 2.2).
- Her answers in a thread you just used from a door go to that door; the rest goes to your main
  door, the first one of `doors` that is ready: put `desktop` first to have her write there.
- **The engine stays without dependency**: the door's half is in the main module, tested with it;
  the window, which needs Fyne (and a C compiler, and the system's graphics libraries), is a
  module of its own, `doors/desktop/assistant-door-desktop`. **[guaranteed]**
- It shows text: no link is opened or fetched for a preview. **[guaranteed]**

**Not in this step**: her guided first setup (questions you only validate), the phone, packages
for systems other than Debian and Ubuntu.

## 9. Security

What this adds to [security](security.md):

- **Only you.** At setup, the door remembers your identifier in the messaging app. A message from
  another account (a guest in the workspace, a bot, a shared channel) is never passed on: it is
  noted in the journal, and you are told. **[guaranteed]**
- **Approvals at a distance.** When an agent needs your approval (Claude Code's `ask` rule: her
  own runs ask none, what is not decided in advance is refused), when she proposes a right ([architecture](architecture.md), § 6.6), or when a call of hers waits on a card
  (§ 3.5 there), the question reaches you through the door, with its buttons and the exact call. The
  code asks, not the model (for Claude Code's own questions, the tool made for it,
  `--permission-prompt-tool`); only your click counts; no answer means no. **[guaranteed]**
- **The card is the engine's.** What you approve is written by the engine from the exact call,
  every destination first, every argument in full and readable; your click makes that call, once,
  and nothing else ([architecture](architecture.md) § 3.5). **[guaranteed]**
- **Nothing from a web run reaches her through a door.** The text of a web run she started comes
  to her from the engine, in a session it marks first (#5); a mission's goes to you, quoted as
  coming from outside. Both go to the outside journal. Your answer under a mission's goes to her,
  who never saw it. **[guaranteed]**
- **No leak through previews.** A messaging app that "unfurls" a link fetches the page: an address
  built by a trap (`…?data=…`) would leave without anyone clicking. The Slack door posts without
  link or image previews. **[guaranteed]**
- **Files you send** are put in her inbox and marked as received pieces: a document's PDF is not
  an instruction from you, even if it passes through your hands. Designating is not declaring
  safe: what she reads of it is outside content, and marks her conversation
  ([architecture](architecture.md), § 3.2, § 6.5). **[guaranteed]**
- **A door is not one of her tools.** She does not write in the messaging app: she answers, and
  the engine passes it on, to you only, in your threads. She cannot write to someone else this
  way. **[guaranteed]**
- **What we accept**: what goes through a hosted messaging app is stored there (§ 7). Whoever wants
  to avoid that keeps the terminal and a desktop widget, or a self-hosted door.

## 10. Cost

- Each message you write starts a run on your Claude subscription, counted per thread: hers, or
  an agent's when you answer it. **[guaranteed]**
- **An answer to you is never refused for budget reasons.** The daily cap (in `config.json`)
  remains the one for background runs; conversations have their own counter, shown by
  `assistant status`, and an alert threshold that warns you without cutting. Each run still has
  its own maximum duration, number of turns and budget (I19). **[guaranteed]**
- A conversation resumed after a long pause reads its session again without cache: one more reason
  to close long sessions (§ 2). To be measured.

## 11. Scenes

### In the evening, away from the computer

You closed your computer at 6 pm. At 9 pm, on your phone, in `#trip`:

> **You**: In the end we leave on Thursday, not Friday.

Nothing answers: the computer is asleep. The next morning at 8:50, you open it.

> **She**: I see your message from last night at 9 pm. **Thursday departure, noted: the hotel is
> booked from Friday.** You are missing a night. Shall I look for a room for Thursday night in the
> same area?

- Catching up, the answer in the right channel, the thread that knows what "the hotel" is.
  **[guaranteed]**
- Seeing the missing night. **[hoped]** (very likely: the booking is in the thread's summary,
  from your own words)
- If you say yes, she starts a web run ("yes" is not a search: she writes the brief when her
  conversation has read nothing from outside, and the engine writes it from your own messages
  otherwise); she answers you with the rooms it finds. **[guaranteed]**

### A card, from the phone

In `#trip`, from your phone:

> **You**: Write to the hotel that we arrive on Thursday, not Friday.

She finds the hotel's address in her notes, writes the mail and calls the send. The engine stops
the call and posts its card:

> **Send through mail?**
> To: reception@hotel.example (new)
> Subject: Arrival on Thursday
> Hello, we will arrive on Thursday instead of Friday, for the same booking. …
> **[Send] [Send, and don't ask again for them] [Drop]**

> **She**: The mail to the hotel waits for your click.

You tap Send.

> **She**: Sent to the hotel.

- The card is written by the engine from her exact call: the address first, marked new, then
  every argument in full. **[guaranteed]**
- Your tap makes that call, once, with those arguments; she learns the outcome at once and tells
  you. **[guaranteed]** (I4, I16)
- The middle button would also approve that address: a later mail to it goes without a card, with
  one line ([architecture](architecture.md), § 3.5). **[guaranteed]**
- Had you answered in writing ("make it Friday morning"), your answer would go to her: she writes
  the mail again, and a new card replaces nothing until you click. **[guaranteed]**

### Without a messaging app

Someone installs the project without Slack or a desktop widget. Her messages arrive as short
notifications; a click opens the right thread in a terminal, with what she wrote at the top. The
threads, the memory and the approvals are the same. **[guaranteed]**

## 12. What to check before believing it

- That a session resumed with `claude -p --resume` keeps its permissions, its sandbox and the
  journal's hooks, like a conversation in the terminal.
- That `--permission-prompt-tool` receives every `ask` request, and that a refusal or a timeout
  lets nothing through.
- How much a message costs in a thread resumed after an hour, after a day.
- How long Claude Code keeps a session, and whether that delay can be set for her folder alone.
- That Slack in Socket Mode gives back, on reconnection, what was written during the absence
  (otherwise the door reads the channels' history again).
- That an agent's session, resumed when you answer it, starts again with its project's floor, and
  that nothing it wrote reaches her session (I9, I18).

**Results (2026-11-20, Claude Code 2.1.329):**

- A resumed session (`--resume`) keeps what was said in it, in `-p` as in the terminal; the hooks
  keep the journal there, each entry marked with its thread. ✔
- `--permission-prompt-tool`: a write to `memory/threads.md` (an `ask` rule) reaches the door with
  two buttons; "yes" lets it through, "no" and no answer refuse it. ✔ (with a fake door and the
  real Claude Code)
- A session file's size says nothing about its length: Claude Code stores a copy of its own prompt
  in it at each start (335 KB after two messages). The engine measures instead what the last
  answer read again (in tokens): a new session beyond 120,000. ✔
- Socket Mode does not replay what was written during the absence: the door reads the channels'
  history again at each connection, from the last message passed on.
- A Unix socket's path is limited (108 characters): the doors' service listens in
  `XDG_RUNTIME_DIR`, not in her folder.
- To measure in use: the cost of a message in a thread resumed after an hour, a day.

## 13. Steps

1. **Threads, in the terminal**: threads and resumed sessions, summaries, messages filed by
   thread, short notifications that open the right thread. Useful without any messaging app.
   *Done.*
2. **The doors' contract and the Slack door**: Socket Mode, channels, buttons, approvals at a
   distance, catching up, app template and `door slack setup`. *Done*, except buttons on her own
   questions ("shall I look on Monday?"): you answer them in writing for now; buttons serve only
   approval requests.
3. **Doors and threads in the new engine**: one session per run, the routing (I9), nothing from
   web runs fed back to her; the doors and their contract kept ([architecture](architecture.md),
   § 13). *Done.* Since one voice (#80), a thread has one session of hers, clean or touched, and
   cards carry her calls that would leave.
4. **Other doors**, starting with a desktop widget, by whoever needs them.

## 14. Decisions

Settled on 2026-11-20:

- **One main door** for her messages, not all doors at once; an exchange stays in the door you
  wrote from (§ 3, #1).
- ~~**What is said in the terminal is copied** to the thread's channel (§ 3).~~ Replaced on
  2026-12-15 (#1): copies go only to a door that keeps the whole conversation, the desktop app;
  the messaging app gets none, and she catches you up when you come back to it.
- **A thread becomes dormant after three weeks** without a message (§ 2).
- **Fixed-time reminders also ring on the desktop** when a messaging app is connected (§ 3).
- **One digest for all threads**, as today: when nothing has been said for a while, one pass goes
  over what was said in all threads, from your journal ([memory](memory.md)).
