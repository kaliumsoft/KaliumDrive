# TEMPORARY CONTEXT FILE - KaliumDrive Single-Instance Dialog Issue

## Status: Windows fix confirmed by the user (2026-12-29)

### Problem (now resolved)
When starting a second KaliumDrive instance while one is already running, the "already running" dialog did NOT appear. The second instance simply exited silently without showing any message to the user.

### Root Cause
The v0.7.0 dialog lifecycle fix was insufficient. On Windows, `LockFileEx` received flag `2` (exclusive) instead of `3` (exclusive plus fail immediately). The second process blocked acquiring the lock and never reached the warning. Also, explicit `--config` launches skipped the lock entirely, even when both used the same directory.

### Confirmed Follow-up Fix
- Use flag `3` so Windows lock contention returns immediately.
- Acquire the lock for every desktop launch, including explicit `--config` directories.
- Keep the existing warning with its single OK button, then exit the second process.
- User tested `dist/kaliumdrive-windows-fix.exe` on Windows and confirmed it works on 2026-12-29.
- Follow-up fixes are local and have not been released. Automated tests were skipped at the user's request; the Windows build succeeded.

### Fix Applied
In `client/app.go`, the single-instance lock failure path now follows the same pattern as `failStart()`:
1. Wrap `mygo.Dialog.Message()` in `mygo.App.WhenReady()` so it runs after the UI event loop starts
2. Call `mygo.App.Exit(1)` after showing the dialog to terminate the app
3. Call `mygo.App.Run()` to start the event loop (blocks until `Exit(1)`)
4. Call `os.Exit(1)` after `Run()` returns to ensure process termination

### Earlier Verification (v0.7.0)
- `go vet ./client/...` — passes
- `go build ./...` — passes
- Pre-existing `single_instance_test.go` failures are unrelated (fail identically on unmodified code)

### Files Changed
- `client/app.go` — lock-failure dialog now uses `WhenReady` + `App.Run()` + `os.Exit(1)`
- `client/single_instance_windows.go` — fixed gofmt alignment (pre-existing, was blocking CI)

### Earlier Release Status (v0.7.0)
- PR #22 (fix/single-instance-dialog) squash-merged into master, all CI checks green
- Tag `v0.7.0` pushed to origin — triggers the CI release pipeline
- Release pipeline **queued** (waiting for GitHub Actions hosted runner). When it runs, it builds linux amd64/arm64, windows, macos, then creates the GitHub release with SHA256SUMS.
- Check progress: https://github.com/kaliumsoft/KaliumDrive/actions
