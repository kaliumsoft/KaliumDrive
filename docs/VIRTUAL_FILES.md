# Virtual File Support (Files on Demand)

This document describes how to add "virtual file" / "Files on Demand" support to KaliumDrive,
similar to the Nextcloud desktop client's "Online Only" files feature.

## Overview

Virtual file support allows files to appear in the UI without occupying local disk space.
Files show a "cloud" icon indicating they're online-only. When the user accesses/open them,
they're downloaded from the server on-demand.

## Implementation Approach

The implementation requires changes at multiple levels:

### 1. Server-Side (Nextcloud/goFileServer)

The server must support indicating file availability status. Nextcloud uses:

- **PROPFIND** with `oc:online` property or
- **OCS API** endpoints for file status

The current `dav.go` PROPFIND request includes:
```xml
<d:prop>
  <d:getetag/>
  <d:resourcetype/>
  <d:getcontentlength/>
  <oc:checksums/>
</d:prop>
```

Add `oc:online` or similar property to indicate if a file is available online-only.

### 2. Data Model Changes

Add availability tracking to the existing data structures:

**`client/folder_selection.go`** - `FolderNode` struct:

```go
type FolderNode struct {
    Rel     string `json:"rel"`      // relative path
    Name    string `json:"name"`     // display name
    Checked bool   `json:"checked"`  // selected for sync
    File    bool   `json:"file"`     // root-level file
    Online  bool   `json:"online"`   // online-only: available but not local
    // Could also use: Offline bool, Pinned bool, etc.
}
```

**`client/store.go`** - Add tracking tables if needed, or extend existing `baseline` table:

```sql
-- Could add online status to baseline entries
-- Or create a new table: online_status(mapping_id, path, is_online)
```

### 3. Listing & Remote Subfolders

Modify `RemoteSubfolders()` in `client/folder_selection.go` to request and parse the online status:

```go
// Update PROPFIND to include online status
body := `<?xml version="1.0"?><d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns"><d:prop>
  <d:getetag/><d:resourcetype/><d:getcontentlength/><oc:checksums/><oc:online/></d:prop></d:propfind>`
```

Parse the response to set `FolderNode.Online`.

### 4. Sync Logic

When syncing, respect the online-only status:

- **Online-only files**: Don't download to local cache unless user accesses them
- **Local files**: Keep as-is
- **Mixed**: Allow both modes per file

### 5. UI Changes

**`client/ui/`** - Add visual indicators:

- Add cloud icon next to online-only files
- Add checkmark/marker for locally available files
- Handle click/double-click to download online-only files

Example `folderdialog.go` list item rendering:

```go
// In the list rendering, check FolderNode.Online and display appropriate icon
mygoui.Row().Children(func() {
    // Show cloud icon if Online, otherwise local file icon
    if node.Online {
        mygoui.Image("cloud.png").Style(...)  // or mygoui.Text("🌥")
    } else {
        mygoui.Text("•")  // local file marker
    }
    mygoui.Text(node.Name)
})
```

### 6. Download-on-Access

When a user tries to read/open an online-only file:

1. Detect the online-only status
2. Initiate download from server
3. Update the file's status to "locally available"
4. Present the file to the user

This could be implemented in the transfer/download logic, checking the `Online` flag before deciding whether to skip or initiate download.

### 7. Configuration

Add user-configurable options:

- "Online-only by default" for new files
- "Always keep local copies of synced folders"
- Per-folder online-only mode toggle

### 8. Backward Compatibility

- Default `Online: false` for all existing files (maintains current behavior)
- Graceful fallback if server doesn't support the property
- Migration path for existing sync folders

## Minimal Implementation Steps

1. **Add `Online` field to `FolderNode`** in `client/folder_selection.go`
2. **Update PROPFIND** in `client/dav.go` to request online status
3. **Parse online status** from server response
4. **Display cloud icon** in UI list components
5. **Handle download** when user accesses online-only files

## Example: Minimal Change to `FolderNode`

```go
// client/folder_selection.go
type FolderNode struct {
    Rel     string `json:"rel"`
    Name    string `json:"name"`
    Checked bool   `json:"checked"`
    File    bool   `json:"file"`
    Online  bool   `json:"online"`  // NEW: online-only flag
}
```

## Example: Updated PROPFIND in `dav.go`

```go
// Add oc:online to the property request
body := `<?xml version="1.0"?><d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns"><d:prop>
  <d:getetag/><d:resourcetype/><d:getcontentlength/><oc:checksums/><oc:online/></d:prop></d:propfind>`
```

## UI Example: Displaying Online Status

In `client/ui/folderdialog.go` or wherever files are listed:

```go
// Check if node.Online and display appropriate indicator
if node.Online {
    mygoui.Text("🌥 ")  // cloud icon for online-only
} else {
    mygoui.Text("● ")  // dot for local file
}
mygoui.Text(node.Name)
```

## Risks & Considerations

- **Server compatibility**: Not all Nextcloud/goFileServer versions support the `oc:online` property
- **Performance**: Checking online status for every file on listing may add overhead
- **Storage**: Tracking online status requires additional data storage
- **User experience**: Need clear UI affordances for "download on access"
- **Conflict handling**: Online-only files may have different conflict resolution behavior

## Testing

Ensure tests cover:
1. Online files are listed with cloud indicator
2. Local files show local marker
3. Download initiates when accessing online-only files
4. Sync respects online-only status
5. Backward compatibility with servers not supporting the feature