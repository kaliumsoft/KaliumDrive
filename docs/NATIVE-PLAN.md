# Plan: native sync endpoints for goFileServer and its client

Status: draft for review, 2026-12-25. Nothing in this file is implemented yet.

## The rule that comes first

**Nextcloud and ownCloud client/server compatibility is a must.**

- Nextcloud and ownCloud clients keep working against goFileServer.
- Our client keeps working against Nextcloud and ownCloud servers, and against older goFileServers.
- Every native feature is an extra. When it is missing or fails, the client does the same work over WebDAV, with the same result.
- `/remote.php/…`, `/ocs/…` and `/status.php` keep their behavior. The one planned change there is an extra key in the capabilities answer.

## Design

**Keep WebDAV for the files, and add native endpoints only for what WebDAV does badly.**
GET, PUT, MOVE and DELETE of single files keep their present URLs. A second, native file path would double the code that can lose data and gain almost nothing.

This also keeps the sync history: `mappings.remote` holds the full WebDAV URL, so existing folders need no move and no migration.

**How the client recognizes the server.** The server adds one key to `GET /ocs/v2.php/cloud/capabilities`:

    "gofileserver": {"sync": {"version": 1, "path": "/api/sync/v1", "features": ["tree", "events"]}}

- No key: a Nextcloud, an ownCloud or an older goFileServer. The client uses WebDAV only.
- The client uses only the features listed. A new feature is a new name; `version` changes only when the meaning of an existing one does.
- `status.php` keeps the product name "Nextcloud", because clients depend on it.
- The client asks once per server and start, and again after a native call answers 404 or 501.

**Same rules as WebDAV.** Native endpoints use the same app passwords, and go through `vfs.Service`. Permissions, shares, locks, quota, versions, trash and SLM then apply without a second implementation.

## What is slow today

| Case | Today | Cause |
|---|---|---|
| Change made on another device | noticed after up to 1 hour | `client/background.go` checks the server every hour, or when something changes locally |
| Full list | one PROPFIND per folder, 4 at a time | WebDAV lists are one level deep |
| Rename or move a folder locally | every file is uploaded again, then the old ones are deleted | the client never sends MOVE |
| Large upload interrupted | starts again from zero | the client sends one PUT |
| Many small files | one request per file; uploads one at a time | one PUT per file |
| Files present on both sides, no stored hash | downloaded to be compared | server has no SHA-256 for files copied into its storage |

## Steps

### Step 0: gains that need no native endpoint

These use standard WebDAV, so they also help against Nextcloud.

- **0a. Hashes in lists, parallel compare, `OC-Checksum` on upload.** In progress on `feature/list-sha256` (server) and `refactor/golang-patterns` (client).
- **0b. MOVE for local renames.** A missing file whose hash equals a new local file is a move. Send MOVE with `If-Match` and `Overwrite: F`. When there is more than one candidate, or the server refuses, upload as today.
- **0c. Resumable large uploads** with the chunked upload that Nextcloud defines. goFileServer has it (`internal/dav/uploads.go`). Use it only when the capabilities announce it. ownCloud differs, so it keeps the single PUT until tested.
- **0d. Client name and version in `User-Agent`**, and in the server's access log. Needed to see which client causes a problem.

### Step 1: capability key and test safety net

- Server: the key above, with an empty feature list and a config switch to turn native endpoints off.
- Server: recorded answers of the WebDAV and OCS paths as tests, so an accidental change fails the build.
- Client: read, store and re-read the capabilities. A client switch "use WebDAV only" helps to find faults.

### Step 2: `tree`, the whole list in one request

`POST /api/sync/v1/tree` with the folder and, optionally, the folder ETags the client already has.

- The answer is one JSON object per line, compressed: path, type, size, mtime, ETag, SHA-256.
- A folder whose ETag the client already has is answered with "unchanged" and is not descended into.
- **The last line is an end mark with the number of entries.** Without it the client rejects the whole list. A cut-off list must never look like deleted files.
- A folder that cannot be read gives an error line for that folder. The client then deletes nothing below it, as today.
- Paths, excluded names and shares follow the same code as PROPFIND.
- Open point: PROPFIND compares each folder with the disk before it answers. `tree` must do the same, or changes made directly on the disk stay hidden. Measure what that costs on a slow disk before setting limits.

### Step 3: `events`, changes within seconds

`GET /api/sync/v1/events`, a server-sent event stream that stays open.

- An event says only that something changed below one of the user's top folders. The client then runs its normal quick sync, so a lost or repeated event does no harm.
- The hourly check stays. It also covers changes made directly on the server's disk.
- `vfs.note` cannot be the source as it is: it reaches only the person who made the change and the owner of the storage, not the other people in a share, and it can be turned off (`activity: false`).
- Limits: connections per user, and a heartbeat that passes proxies. A revoked app password or a disabled user ends the stream.
- Clients wait a random few seconds before they sync, so that one change does not make all of them ask at once.

### Step 4: `hash`, no download for files without a SHA-256

`POST /api/sync/v1/hash` with a list of paths and ETags. The server reads the files locally, stores the SHA-256 and returns it.

- Useful after a server move done by copying files into the storage.
- Bounded: few files at once per user, and it stops when the client disconnects.
- Files whose content is only on a slow tier are refused, not recalled. The client then decides.

### Step 5: `batch`, many small files in one request

`POST /api/sync/v1/batch` for uploads up to a size limit, with one result per file.

- Each file has its own `If-Match` or `If-None-Match`, mtime and SHA-256. One failure does not affect the others.
- The server confirms a file only after it is stored as safely as with PUT.
- The client keeps its own per-file history. After a lost answer it compares, as today.
- Nextcloud has its own bulk upload. As far as I know it has no per-file condition, so it could overwrite a newer file. Check that before choosing between the two.
- Do this step only if measurements after steps 0 to 2 still show a problem. Parallel PUTs may be enough.

## Not planned

- **Partial transfer of changed files.** The main content is raw photos, which rarely change in part.
- **"The server already has this hash, skip the upload"** across users. It would reveal which files other people have.
- **A separate native path for file contents.** See Design.

## Safety rules for every step

- The client deletes nothing because of a native answer unless that answer is complete.
- "Equal" needs a SHA-256 or SHA-1 from the server for the current ETag. Size and date are not enough.
- A native error falls back to WebDAV for that run. It is not shown as a sync problem unless WebDAV fails too.
- Never answer 5xx for a problem with one file: clients take it as an outage of the whole server.
- Request bodies outside `/remote.php/` are limited to 1 MiB and one minute (`limitBodies` in `cmd/ncclone/main.go`). `tree` and `batch` need their own limits, not an open exception.

## Tests before each merge

| Client | Server |
|---|---|
| ours, native on and off | new goFileServer: both must end with identical files and history |
| ours | older goFileServer, Nextcloud, ownCloud |
| Nextcloud (`nextcloudcmd` and desktop) | new goFileServer |
| ownCloud desktop | new goFileServer |

- Random edits on both sides, with a proxy that cuts one request per run. That found bugs the unit tests missed.
- For `tree`: cut the answer at every line. No local file may be deleted.
- Time each case before and after, with 100,000 small files and with network delay added.

ownCloud has not been tested with either program so far. Its sign-in differs from Nextcloud's, so check that first.

## Order

0a, 0b, 1, 3, 2, then 0c, 4, and 5 only if measured. 0d fits in at any point.
`events` comes before `tree`: waiting an hour for a change is the slowest case of all, and it is the smaller change.

## Decisions to make

1. Is an open connection per client acceptable for `events`? The alternative is a short check every 60 seconds, which is simpler but slower and asks constantly.
2. Should goFileServer also offer Nextcloud's own push interface later, so that Nextcloud clients get fast updates too?
3. Which ownCloud versions count: the classic server 10, Infinite Scale, or both?
