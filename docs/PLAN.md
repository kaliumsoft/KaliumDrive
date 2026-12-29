# Project-wide idiomatic Go refactor and system tray

Start from the package layout merged in PR #8. Establish a test baseline before
refactoring. Keep each subsystem change reviewable and the tray feature separate.

## 1. Apply `ecc:golang-patterns` across the project

- Review every Go source and test file in `client`, `storage`, `filelock`,
  `exclusions` and the application entry point.
- Simplify complex functions, reduce nesting and remove duplication.
- Replace unnecessary mutable globals with explicit dependencies and owned state.
- Keep interfaces small and define them where consumed.
- Improve naming, receiver consistency and zero-value usability.
- Preserve existing behavior, configuration compatibility, database formats and CLI contracts.
- Record the Go conventions in the repository's `AGENTS.md` for future development.

## 2. Error handling and resource management

- Audit ignored errors in database operations, file writes, cleanup and HTTP responses.
- Wrap errors with meaningful context using `%w`. Use `errors.Is` and `errors.As` consistently.
- Preserve actionable errors for desktop and CLI users.
- Verify resource cleanup on every return path, including cancellation and partial failures.

## 3. Concurrency and performance

- Review goroutine ownership, cancellation and graceful shutdown across sync
  queues, background watchers, retries, transfers and browser authentication.
- Reduce lock contention and avoid blocking operations while holding mutexes.
- Check for goroutine leaks, races and unbounded concurrency.
- Reduce unnecessary allocations and repeated work where measurable.
- Preserve synchronization safeguards, conflict detection and data-loss protections.

## 4. System tray

Use MyGo's native tray support and the existing application icon on Linux,
Windows and macOS. Keep synchronization running while the window is hidden.

- Minimize and Close both hide the window to the tray by default.
- Add a persistent **Minimize and close to system tray** checkbox under
  **Settings → Appearance**. Disabling it immediately restores normal
  minimization and makes Close quit. Keep the tray menu available.
- Exit and operating system shutdown bypass hiding. Fall back to normal window
  behavior when no usable tray is available.

| Menu item | Action |
|---|---|
| Current status | Show a read-only live sync summary. |
| Open | Restore and focus the existing window. |
| Settings | Restore the window and open the Settings tab. |
| Pause All | Pause all folders and cancel active and queued transfers. |
| Resume All | Resume every paused folder, including manually paused folders, matching the CLI. Restart watchers and trigger synchronization for resumed folders. |
| Exit | Quit gracefully. |

Show the same status in the hover tooltip and menu. Include active and waiting
folder counts, scanning, file progress and transfer speed when available.
Distinguish up to date, paused, offline or retrying, errors and no configured
folders. Refresh progress at most once per second and state changes immediately.

Keep tray logic in a small desktop controller tied to application shutdown.
Read queue snapshots under the existing mutex and release it before UI updates.
Run bulk actions asynchronously, prevent overlapping operations and report
individual failures while continuing with the remaining folders.

## 5. Verification and delivery

- Add regression tests for identified defects and concurrency behavior.
- Test status formatting, mixed folder states, preference persistence, manually
  paused folders, partial failures and concurrent sync updates.
- Verify minimizing, closing, restoring, opening Settings and exiting with and
  without a tray host.
- Run formatting checks, vet, static analysis, coverage and race tests.
- Verify Linux, Windows and macOS builds.
- Exercise sync-engine changes against a real local server, including
  interrupted transfers and data-loss scenarios.
- Refresh Graphify and update the Ubuntu test VM binary after code changes.

Exclude unrelated feature changes, dependency upgrades, releases and automatic merges.
