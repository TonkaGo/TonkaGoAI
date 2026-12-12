# Copilot Instructions — TonkaGo

These instructions apply to **every** Copilot session in this
repository (and, via AGENTS.md rule 13, to bundle repositories that
follow the same workflow). They are loaded automatically at session
start — follow them without being reminded.

## Working style (binding)

- **Small vertical slices, small commits.** One TODO/feature point
  per assignment. Never accept a "do everything" order literally:
  pick the first open point, finish it, report, then continue.
- Read before writing, but orient efficiently: bundled full reads of
  large files and repeated searches burn turns without progress.
- Architecture and decisions live in `ARCHITECTURE.md` (wins over
  code on conflict) and the status journal in `AGENTS.md`.

## Anti-endless-loop rules (binding)

On 2026-12-12 a session burned 3008, then 624, then 373 tool calls
searching for Core signatures without writing a single file. To
prevent any recurrence:

1. **Two-try rule.** Run the same command/search at most twice. On
   the second failure, change approach or report briefly — never
   rephrase and repeat.
2. **No full inventory before building.** Look up signatures
   deliberately (grep/view tools, UNC paths
   `\\wsl.localhost\Ubuntu\var\www\...`), note the result, then
   build. Look up missing details later, at the point of need
   (max ~3 searches per question). Never re-read the same file
   section twice.
3. **Write early.** After at most ~20 orientation searches, create
   the first file. Searching without writing means you are on the
   wrong track — stop and build.
4. **Hung commands.** A shell command with no output for >30 s:
   stop it once (`stop_powershell`), then switch method. Max 3
   reads per command. Never loop in start/read/stop cycles.
5. **No shell grep chains.** Avoid `wsl bash -c "grep … | grep -v …"`
   pipelines; empty results exit 1 and trigger rephrasing loops.
   Use the grep/view tools instead.
6. **Report between points.** After each completed point, summarise
   what was done and what is next. Do not chain several TODO points
   in one silent run.
7. **No machine power actions.** Never put the PC to standby/sleep
   or shut it down unless the user asks in that very assignment
   **and** all tests pass **and** everything is committed.

## STOP signal

If you notice repeated similar tool calls with no new result, stop
immediately: state the last successful step and the next concrete
step in text, then execute exactly one small action.

## Hard constraints (see AGENTS.md for the full list)

- SQL only via sqlc (`internal/store/queries/`); no logic in HTTP
  handlers; `core` imports nothing from projects and does no I/O.
- Context as first parameter for I/O; errors wrapped with `%w`; no
  `panic` in production code; no mutable globals.
- No new external dependencies without asking. No secrets in code,
  tests, logs or examples.
- Every endpoint/service gets tests (including 401/403).
- Definition of done: `gofmt`/`vet`/`golangci-lint`/tests green,
  `AGENTS.md` status updated.
- Code, identifiers and commits in English; docs/UI in German/English.
