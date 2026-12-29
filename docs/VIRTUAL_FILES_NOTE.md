# Virtual File Support (Files on Demand) - Future Enhancement Note

**Status**: Planned enhancement - not implemented yet
**Trigger**: Add when users request it (enough interest)

## Overview

Virtual file support (a.k.a. "Files on Demand" or "Online Only") allows files to appear in the file manager without occupying local disk space. Files show placeholders/cloud icons and download on access.

This is analogous to Nextcloud desktop client's virtual files feature, available on Windows since v3.2, macOS via File Provider, and experimental on Linux.

## Why Add It

- **Save local disk space** - only download files when opened
- **Better for large libraries** - browse entire cloud without syncing everything
- **Modern expectation** - users expect this from desktop sync clients

## What Would Need Changing

### 1. Data Model (`client/folder_selection.go`)
- Add `Online bool` field to `FolderNode` struct ✅ (already done)
- Track online status per file/folder

### 2. Server Query (`client/dav.go`)
- Update PROPFIND to request `oc:online` property from Nextcloud/goFileServer
- Current: includes `oc:checksums` but not `oc:online`

### 3. Response Parsing
- Extract `oc:online` from PROPFIND XML response
- Set `FolderNode.Online = true` when server indicates online-only

### 4. UI Indicators (`client/ui/`)
- Display cloud icon 🌥 for online-only files
- Show local marker ● for files available locally
- Handle click/double-click to download online files

### 5. Download-on-Access Logic
- When user tries to read an online-only file, initiate download
- Update status from online → local after download
- Handle caching/eviction policy

### 6. Configuration
- Per-folder toggle: "Online Only / Classic Sync / Always Local"
- Default behavior preference

## OS Support Matrix

| OS | Status | Notes |
|----|--------|-------|
| **Windows** | ✅ Mature | Default since client v3.2 |
| **macOS** | ⚠️ Experimental | Needs macOS 14+ (Sonoma), File Provider |
| **Linux** | ❌ Limited | No standard VFS API; experimental only |

## Current State

✅ **Done**: Added `Online` field to `FolderNode` (backward compatible, defaults to `false`)
✅ **Done**: Updated PROPFIND to request `oc:online` from server
❌ TODO: Parse server response to populate the `Online` field
❌ TODO: Add UI indicators in the client
❌ TODO: Implement download-on-access logic
❌ TODO: Add configuration options

## How to Activate (When Ready)

1. Ensure server supports `oc:online` property (Nextcloud 21+ / goFileServer with support)
2. Update PROPFIND response parsing
3. Add UI cloud icons
4. Release with "Virtual Files" opt-in per sync folder

## Trigger Condition

Implement when there's sufficient user demand (e.g., multiple users requesting it, or it becomes critical for a use case).

**Currently**: KaliumDrive uses classic sync only. Virtual files would be an opt-in enhancement added when users express enough interest.

---
*This note documents the planned feature. Implementation will proceed when user interest warrants the effort.*