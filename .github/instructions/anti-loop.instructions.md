---
applyTo: "**"
---

# Anti-endless-loop (all files, all sessions)

Before any search/read loop, keep these limits — they override the
urge to "verify everything first":

- Same command/search: **max 2 tries**, then switch approach or report.
- Orientation budget: **~20 searches max**, then write the first file.
- Missing signature? Search **at the point of need**, max ~3 searches
  per question, then build with what you have.
- Shell command silent >30 s: stop once, switch method; max 3 reads.
- No `wsl bash -c "grep … | grep -v …"` chains (empty result = exit 1
  = rephrasing loop). Use the grep/view tools with UNC paths.
- Never re-read the same file section twice in one task.
- One TODO point per assignment; report after each point.
- Never standby/sleep/shutdown the PC unless explicitly ordered in
  the current assignment **and** tests are green **and** committed.

If calls repeat without new results: STOP, state last success and
next step in text, execute exactly one small action.
