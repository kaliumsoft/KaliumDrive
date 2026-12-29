# TEMPORARY CONTEXT FILE - KaliumDrive Single-Instance Dialog Issue

## Status: FIXED

### Problem (now resolved)
When starting a second KaliumDrive instance while one is already running, the "already running" dialog did NOT appear. The second instance simply exited silently without showing any message to the user.

### Root Cause
`mygo.Dialog.Message()` was called in `client/app.go` **before** `mygo.App.Run()` had started the UI event loop. Dialogs only render after `App.Run()` is running — the same pattern already used by `failStart()`.

### Fix Applied
In `client/app.go`, the single-instance lock failure path now follows the same pattern as `failStart()`:
1. Wrap `mygo.Dialog.Message()` in `mygo.App.WhenReady()` so it runs after the UI event loop starts
2. Call `mygo.App.Exit(1)` after showing the dialog to terminate the app
3. Call `mygo.App.Run()` to start the event loop (blocks until `Exit(1)`)
4. Call `os.Exit(1)` after `Run()` returns to ensure process termination

### Verification
- `go vet ./client/...` — passes
- `go build ./...` — passes
- Pre-existing `single_instance_test.go` failures are unrelated (fail identically on unmodified code)

### Files Changed
- `client/app.go` — lock-failure dialog now uses `WhenReady` + `App.Run()` + `os.Exit(1)`
