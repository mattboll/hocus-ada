# The desktop app — screens and states

> **Being rewritten** (sprint 14, [architecture](architecture.md) § 8): what this note says of
> the mark, `memory/outside/`, the outside journal, cards before a call, web runs and rights
> proposals no longer holds; the architecture wins where they disagree.

Status: built after its mockups (direction A), being tried (branch `desktop-door`). It replaced
the v0 window, built without a spec. The door's half and its contract
([conversations](conversations.md) § 4, § 8) do not change, except where § 8 below says so.

## 1. Principles (each one can be checked on a screen)

1. **Who speaks is clear at a glance.** Her, you, and outside content a web run, a mission or an
   agent brought back never look alike: outside content is framed in its own colour, with its
   label, written by the engine, above it (never her own words).
2. **What waits for you shows from anywhere.** A decision (a post with buttons, not yet answered)
   is counted in the sidebar's "To validate", marked on its thread, and counted on the tray icon.
   Messages are counted per thread; only decisions reach the tray's number.
3. **A decision stays readable after.** Once clicked, the buttons give way to what was chosen, by
   whom and when ("Yes · you, 20:14"); a decision taken at another door shows the same.
4. **Calm.** Nothing moves or rings unless it means something: no bubble for the thread you are
   reading, one bubble for several messages in a row, a "do not disturb" that holds.
5. **Text only.** Nothing in a message is fetched, previewed or opened by itself. **[guaranteed]**
6. **The keyboard does everything** the pointer does.

## 2. The window

One window, two columns: the sidebar (272 px, resizable 220–360) and the thread. Minimum
760 × 520; under 900 px wide, the sidebar folds to its icons and badges.

### 2.1 The sidebar

- **Her header**: her initial in a square, her name, and her state under it: connected (a green
  dot), reconnecting (amber), not reachable (grey, see § 3.1). `+` opens a new thread (§ 2.4).
- **To validate** (only when there is one): every decision waiting, all threads together, with
  its count; it opens the list of § 2.5.
- **Threads**, General first, then by their last message, newest first. Each row: its title, the
  time of its last message (today: the hour; this week: the day; else the date), and one line:
  the last message's first line, "You: …" when it is yours. An unread thread is in bold with its
  count; a thread with a decision waiting carries an amber dot instead of (or beside) the count.
- **Put away (n)**, folded, at the bottom; a thread put away opens read-only, with "Bring it back".

### 2.2 A thread

- **Header**: the title, when it was opened, and `⋯` (rename, put away, mark as read).
- **Messages**, newest at the bottom, opened scrolled to the first unread one under a "New" rule
  (or to the bottom when none is unread). A rule with the day ("Today", "Yesterday", "Monday 2
  December") between days.
- **Her message**: her square, "Assistant · 18:40", her text in full (never cut; its headline, which
  is its first line, is not shown again: it serves the notification and the sidebar), its
  buttons. Two of hers within five minutes share one header.
- **Outside content** (a post with a label): a globe in amber instead of her square, the label
  (which web run, mission or agent wrote it) and the hour above, the whole message in a frame
  tinted amber.
  Its buttons are inside the frame.
- **Your message**: on the right, tinted with the accent, the hour under it; its files as chips;
  "In reply to <first line>" above it when it answered one.
- **Buttons**: the first one is the accent (primary), a danger one is outlined in red, the others
  outlined. Clicked: replaced by "✓ <label> · you, <time>". A click that cannot reach her (not
  connected) is not taken: the buttons stay, a line says why.
- **Said in another door** (#1, mockups: the "one conversation" canvas): a copy shows the door
  beside its hour, "12:41 · on Slack"; your message written there is outlined with the accent
  instead of tinted; a card keeps its buttons, and a click made in the other door shows as
  "✓ <label> · you, <time>, on Slack". Where the conversation moves from one door to the other, a
  rule says so ("Continued on Slack", "Continued here"); her messages are grouped only within one
  door. A copy does not ring and does not count as unread.
- **Reply** appears on hover or focus of her message (not on every message at rest), and with `R`
  on the focused message.
- **She is answering**: three dots in her place under the last message, while she does; they go
  when her message comes or after two minutes.

### 2.3 The composer

- One field that grows from one line to eight, then scrolls. Placeholder "Write to <her name>…".
  The paper clip on the left, Send on the right (the accent; dim while there is nothing to send).
- **Enter** sends, **Shift+Enter** goes to the line. Under the field, one line says so, until the
  person has sent ten messages.
- **Replying**: a strip above the field, "In reply to <first line>", with ✕ (and `Esc`).
- **Files**: each a chip (icon, name, size, ✕) above the field, from the paper clip, a drop or a
  paste of a file. Over the window while a file is dragged: § 3.3.
- **Sending**: your message shows at once, faded, until the door has carried it; if it cannot,
  it stays faded with "Not sent · Try again".
- **A draft is kept per thread** when you switch threads or the window closes.

### 2.4 A new thread

A small sheet over the sidebar: a title field, Open. The new thread opens, empty (§ 3.2).

### 2.5 To validate

The decisions waiting, oldest first, each as a card: its thread and time (and its label when it
is outside content), its first line, its buttons, "See in the thread". Under them, the
decisions taken today, one line each.

## 3. States

1. **Not reachable** (the door does not answer): a banner "Reconnecting… her messages will come
   when she is back"; after 30 s, in an empty thread, "I am not reachable" and the one command
   that restarts her doors' service. The composer keeps its draft; Send is dim.
2. **An empty thread**: her square, "Nothing here yet", one line on what a thread is for.
3. **A file dragged over the window**: the window dims, a dashed frame: "Drop to give it to her —
   copied to her inbox, read as a received piece, not as an instruction from you".
4. **First launch** (no thread but General, no message): General's empty state says how she
   writes here and what a thread is.
5. **A very long message**: in full; the thread scrolls.

## 4. The tray and notifications

- **The icon** carries the number of decisions waiting (amber), nothing for plain messages.
- **A left click** on the icon opens the window, or brings it forward, as other apps' icons do; the
  thread in front counts as seen. **A right click** opens its menu.
- **Its menu**: Open; To validate (n); "New" with the threads that have unread messages; Do not
  disturb for 1 hour; the version, greyed ("Assistant 0.1.0", as `assistant version` gives it);
  Quit the window. Closing the window puts it in the tray; quitting the window does not stop the
  door.
- **An update**: when a new package has replaced the window's program, the window starts again on
  it, its drafts kept, as soon as it is in the tray; it comes back in the tray. While it is open,
  it waits until it is put away.
- **A notification** for each message of hers, unless the window is in front on that thread:
  title = her first line, above it "Assistant · <thread>" (and its label, for outside content),
  under it "A decision is waiting · click to open" for a decision. A click opens that thread on that message.
  Buttons are never in the bubble.
- **Several in a row** in one thread within a minute: one bubble, "3 messages in <thread>".
- **A bubble goes away by itself** after ten seconds; the desktop's list of notifications keeps it.
- **Do not disturb**: nothing rings, the counts still grow. A fixed-time reminder still rings.
- On hocus-panda, the bubbles go through the desktop's own notifications (its bell, which waits
  for a screen share to end).

## 5. The keyboard

| Keys | Does |
|---|---|
| Enter / Shift+Enter | send / go to the line |
| Ctrl+K | go to a thread by typing its name |
| Ctrl+N | a new thread |
| Alt+↑ / Alt+↓ | the thread above / below |
| Ctrl+Shift+D | To validate |
| Ctrl+Shift+V | paste without style, as Ctrl+V: the composer takes text only |
| ↑ in an empty composer | focus the last message; then R replies, 1–4 click its buttons |
| Esc | cancel the reply, close a sheet |
| Ctrl+W | put the window in the tray |

## 6. The look

Direction A, chosen from the mockups: dark (`#141926` window, `#0E121B` sidebar, text `#EEF1F6`,
second text `#A9B2C2`, third `#8C96A8`), Manrope (embedded, under its Open Font License), outside
content in amber (`#E8A13A`), radii 8 (controls) and 12 (cards), her messages flat on the left and
yours as tinted bubbles on the right.

- **The accent is the desktop's.** The window reads `accent-color` from the desktop portal's
  settings (`org.freedesktop.appearance`) and follows its changes while it runs: change the
  accent in the desktop's settings, the buttons, the selection and the badges change with it.
  Without a portal or an accent, it is green (`#6CC287`). The text on the accent is dark or white,
  whichever reads on it.
- **Light or dark** follows the portal's `color-scheme`, as Fyne already does; the light variant
  keeps the same layout (`#FFFFFF` window, `#F3F5F8` sidebar, text `#1A1F2B`).

Either way: spacing on a 4 px grid (4, 8, 12, 16, 24), text 12 / 12.5 / 14 / 15 / 17, contrast
4.5:1 for every text (the third grey included), focus rings visible.

## 7. What Fyne must show (the trial's real question)

Each is a check on the build, not on the mockup. `go test` in the window's module builds every
screen on a sample conversation; with `ASSISTANT_DESKTOP_SHOTS=<folder>` it saves them as images.

Shown: a custom theme (colours, Manrope, radii, the desktop's accent, live); sidebar rows of two
lines with a time, a badge, an amber dot and bold for unread; a scroll that opens at the first
unread message, under "New", and follows the bottom only when it was there; messages left and
right, wrapped at a maximum width; Reply on hover; a composer that grows from one line to eight,
with its reply strip and file chips; a tray icon drawn with the number of decisions; one bubble
for messages in a row.

Not shown, and what it would take:

- **No overlay while a file is dragged** (§ 3.3): Fyne tells a drop, never a drag entering. It
  would take a change in Fyne's GLFW driver.
- **A notification's click does not open its thread**: Fyne's notifications have no click. It
  would take speaking to the desktop's notification service directly (D-Bus), outside Fyne.
- **A bubble cannot replace the one before**: the next ones of a minute wait a few seconds and
  come as one "3 new messages in …".
- **Pasting a file** does not attach it: Fyne's clipboard is text only.
- **Hover needs a helper**: Fyne gives the pointer to the deepest object, so a message's buttons
  tell it too, and Reply waits 150 ms before going.
- **Not done yet, for want of time, not of Fyne**: the sidebar folding under 900 px, its resizing,
  ↑ to the last message and R / 1–4 on it, a draft's files kept per thread.

## 8. What the door adds

- **Read marks** (done): the door keeps, per thread, the last item the person saw (the window
  tells it with `read`), so counts survive a restart and two windows agree. A conversation kept
  before read marks counts as seen.
- **Sent or not** (done): the window's message carries its own `ref`; the door gives it back on
  the item it carried. Not back within 10 s, or not sent, the message says "Not sent · Try again".
- **She is answering** (done) is in the state a window receives when it connects (`busy`).
- **When a choice was made** (done): the item keeps `chosen_at`.
- **Drafts** stay in the window, per thread, in its own preferences (not the door's).
- **Her name** (not done): `hello` does not carry it; the window says "Assistant".

What the contract lacks, for later tickets: a decision answered at another door does not reach
this one; "bring back" a thread put away has no command; a post does not say it is outside
content (the window frames every post with a label, which says where it comes from) nor that it
is a fixed-time reminder (which should ring even in "do not disturb").
