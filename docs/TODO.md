# Move KaliumDrive UI to MyGO NativeUI — foundation done, port incomplete

Goal: replace the webview UI with a Go-native UI drawn by mygo/ui, reducing client dependencies and making it lighter.

## What changed
- `main.go`: no longer embeds `ui/*`; only `LICENSE` embedded; calls `client.Run(license, mygoui.View(ui.Root))`
- `client/app.go Run(license, mygo.Content)`: removed `protocol.FileServer`, webview `LoadURL`, `mygo.Bind`; opens a native `WindowOptions{Content: ...}`; `licenseText` set from param
- `client/ui/`: new package — `app.go` shell (tabs and polling), `backend.go` (test seam), `activity.go`, `settings.go`, `conflicts.go`, `folders.go` (server-path folder names), `search.go`, `about.go`, headless tests in `ui_test.go`
- `ui/` deleted (index.html, main.js, style.css ≈ 93 KB)
- `client/` sync, storage, exclusions, login and background sync unchanged by the UI move; the tray's Settings item now calls a callback the UI registers (`Service.OnOpenSettings`)
- WebKitGTK is still a runtime dependency
- No new external deps (`mygo/ui` is part of the already-imported mygo module)

## Verification
- `go build ./...` OK
- `go vet ./...` OK (Linux)
- `GOOS=windows go vet ./...` OK
- `go test ./...` OK
- `go test -race ./client/ui` OK (headless, with a fake backend)

## Fixed after the first port
- Remote folder browser: no panic on short names; Open, Up and Select work; errors and "Loading…" show
- Sync progress, state buttons, new conflicts, accounts and sync folders update by themselves; load errors show at the top
- Removing an account asks first (keep or trash the local folders)
- "Start at sign-in" saves the new value and shows errors; pause errors show
- Missing local files: Review dialog (download again, ignore, remove from server after a second step)
- App password is masked; "Open on server" opens the browser; a new search replaces the old results
- Network and waiting actions run in the background; browser sign-in can be cancelled
- Tray "Settings" selects the Settings tab again

## Ported on 2026-12-28
- Paths that are not synced offer only Acknowledge and Acknowledge all, never Keep local/remote/both
- Conflicts: grouped by sync folder and reason with a count, queued decisions shown, virtualised list, count on the tab
- "N paths not synced" with a Show button in Activity and Settings
- Sync folders are named by their path on the server; About tab at the right
- Settings: "Show sync folders in the file manager"
- Activity: "Resume all" next to "Stop all"; "Stop all" pauses every sync folder
- Settings: "Sync several folders at the same time" (was "Parallel" on Activity); folders of one server now sync together too, 3 at most, never overlapping ones
- Settings: each account is one bordered block with its sync folders and "Add sync folder" inside
- Remote folder browser: double click or Enter opens, Select takes the selected or current folder
- Large files continue after a stop or a lost connection: downloads by Range, uploads in chunks (`client/resume.go`, `client/chunked.go`). Not yet tried against a real goFileServer or Nextcloud

## Functional state (core flows work)
- Activity: folder list, state message, Sync now / Stop / Resume, Sync now all, Stop all, Resume all, Exclusions edit dialog, Remove mapping (keep/trash local)
- Settings: accounts list, Add/Edit/Remove account, Start at sign-in toggle
- Conflicts: groups per folder and reason, Keep local/remote/both, Acknowledge
- Search: term + search across accounts, Open on server (URL), Local path shown
- About: version/commit/built/MyGo/runtime, License dialog, Check for update
- Sync queue polled every 500 ms so progress/waiting jobs stay fresh

## Ported from the web page (2026-12-28, second round)
- Settings: edit sync folder (with remove), CPU use, global exclusions, minimize to tray, sign-in tooltip; account dialog: browser sign-in first, renew by browser, cancel sign-in, question before a changed server or user
- Sync folders: choose folders (tree, keep or trash), folder exclusions with the inherited rules, pause, retry, move up and down
- Activity: state badges, queue position and summary, watcher line, "Waiting for your input", missing files dialog opens by itself, tab marks, live stats and build at the bottom
- Conflicts: keep for a whole group, hide files; Search: per account, show more, show local file; About: server versions
- Theme and Palette (new keys `theme` and `palette`), the last sync message under Activity, the update download in About
- Choose folders: a folder loaded below an unsaved tick follows it (the web page showed the saved one)

## Open
- `ResolveConflicts` accepts a path that is not synced (`client/sync.go` `problem()` writes its `conflict_versions` row). The window no longer offers it; the backend could also refuse it.
- Acknowledge does nothing for the entry "the list of conflicts cannot be read" (path `.`): it has no row to acknowledge.

Cannot run the window here (no display server: "cannot open display"), so visual behavior is unverified — the flows are tested headless only.
