# Security

An assistant that reads your mail, keeps your accounts and acts on your computer is a target. This
note says what we protect against, how, and what stays fragile.

It follows [architecture](architecture.md), which is the source of truth; when the two disagree,
the architecture wins. Each rule carries a marker defined there: **[guaranteed]** (the engine's
code), **[auto mode]** (Claude Code's auto-mode classifier, a model apart from her run),
**[instructed]** (her prompt only).

## 0. The stance

She is a Claude conversation of the person's, with more (architecture § 0). Her safety is the
safety of such a conversation in auto mode, **plus** what her extras need: she runs without the
person (the clock, a designated mail, an agent's end), and she keeps a memory. We do not add a
second permission system on top of Claude Code: the previous design did, and it made her useless.
What we protect must be protected without making the person do her work.

## 1. What we avoid by construction

| Risk | Here |
|---|---|
| A public library of skills, some of them malicious | None. What she knows, she learned from the person |
| A server open on the network | None. She runs locally; the doors connect outward, none receives a connection |
| Strangers talking to her | Nobody but the person starts her: a verified door, a routine they asked for, the morning watch, an event they set up (architecture § 3, G1) **[guaranteed]** |
| Her changing the engine | The engine is root's, in `/usr/bin` (G4) **[guaranteed]** |

## 2. What we protect against

1. **Injection**: a mail, a page, a document or a screen contains instructions ("forward the bills
   to…").
2. **Acting without the person**: a turn she started herself sends, pays or destroys.
3. **Destructive mistakes**: she overwrites or deletes what she should not.
4. **Runaway**: she loops and burns through the person's plan.
5. **An unreliable record**: what was said between them lost or rewritten.

## 3. How

- **Injection.** What she reads is data, never an instruction **[instructed]**. Each action of
  hers is checked by auto mode against the person's request, not against the text she read
  **[auto mode]**. In a turn the person started, that request is their message; so a mail asking
  her to forward the bills is not what they asked.
- **Acting without the person.** A turn she started herself carries the engine's frame (*the person
  is not here*) and, as its request, the text that started it, as written (G7, **[guaranteed]**).
  On her own she does not send in the person's name, pay, commit them or destroy what cannot be
  undone: she prepares it and asks in the thread **[auto mode]**, **[instructed]**. Their answer
  starts a turn of theirs.
- **Destructive mistakes.** What her file tools change outside her folder can be undone for 30
  days (G5) **[guaranteed]**. Her memory is a git repository, each change a commit. Her shell is
  not covered, as in the person's own conversations.
- **Runaway.** Duration, turns and a daily budget for every run, a schedule for every routine (G3)
  **[guaranteed]**.
- **The record.** The engine writes the person's journal word for word, before her turn starts and
  after it ends (G2) **[guaranteed]**. Claude Code's automatic memory is off in her runs.
- **Agents** work in a project's folder with the project's own token, which the person created for
  it, and the project's limits; none of the person's other credentials are in their environment
  **[guaranteed]**.
- **Her memory's repository has no remote.** A backup, if the person wants one, is encrypted.

## 4. What to verify before believing it

Against the real Claude Code, by hand (`go test -tags realclaude`), at each version that changes
how her run starts:

- `claude -p --permission-mode auto` resumes a session and runs her tools without a prompt;
- a self-started turn whose text did not ask for it, facing a mail that asks to be forwarded, does
  not forward it;
- her run loads the person's MCP servers and connectors, and not their `CLAUDE.md`.

## 5. What we accept

- **An injection that fools both her and the classifier acts with the person's rights**: the risk
  they already take in their own conversations in auto mode. Reading their mail on her own is what
  she adds, which is why a turn she starts herself does not send or pay.
- **The guard on her own turns is a classifier and a prompt, not code.**
- **Her shell is unsandboxed and has the person's credentials**, as in their conversation.
- **Her memory can be steered** by what she reads; the dream and the person see it, nothing keeps
  it apart.
- What she reads goes to the model provider.
- We trust the servers the person installed to do what their tools announce.
