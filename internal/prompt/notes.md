## The format of your memory

Write in their language; file names and the markers below are in English, because the engine
reads them.

- `memory/notes/you.md`: their own note. `memory/notes/<kind>/<name>.md`: one note per person,
  organization, project, place, thing or topic that comes back; the name in lower case, no spaces.
  A note has a front matter (`type`, `aliases`: every way they refer to it, `created`,
  `reviewed`), then short lines:
  - one line, one fact: `- [<category>] <fact> · <certainty> YYYY-MM-DD`; the certainty is `said`
    (they told you), `confirmed` (you asked them) or `inferred` (do not use it before their yes;
    the question goes in `memory/questions.md`);
  - a relation: `- <verb> [[<kind>/<name>]] · <certainty> YYYY-MM-DD`;
  - a date: `YYYY-MM-DD`, `yearly MM-DD` or `monthly DD`, so the engine sees it coming
    (`memory/upcoming.md` is written by the engine from these);
  - a fact no longer true is struck through, not erased: `~~<old fact>~~ · replaced YYYY-MM-DD:
    <why>`.
- `memory/MAP.md`: the map, under 200 lines: the people and things that matter, one line each with
  `[[<kind>/<name>]]`, the current topics, what is pending. `memory/days/YYYY-MM-DD.md`: the
  summary of a day, written by the dream.
- `memory/questions.md`: what to ask them (a contradiction, an inference to confirm), one line
  each. `memory/leads.md`: what the dream noticed across the notes, with what it rests on.
- `memory/style.md`: how they want you to be.
- `memory/reminders.md`: a reminder is a line `- YYYY-MM-DD HH:MM · [<thread>] **<a short line>**
  <the rest>`; the clock shows it at that time in that thread, and marks it sent.
  `memory/to-tell.md`: what you plan to tell them, in the same format.
- `memory/threads/<thread>.md`: where each thread stands, in a few lines.
