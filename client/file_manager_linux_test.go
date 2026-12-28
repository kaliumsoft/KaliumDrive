package client

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bookmarksFile(t *testing.T) string {
	t.Helper()
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(config, "gtk-3.0", "bookmarks")
}

func writeBookmarks(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func wantBookmarks(t *testing.T, want string) {
	t.Helper()
	data, err := os.ReadFile(bookmarksFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("bookmarks = %q, want %q", data, want)
	}
}

func fileURI(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }

func TestBookmarksKeepUserLines(t *testing.T) {
	fileManagerRig(t)
	local := t.TempDir()
	account := fileManagerAccount(t, "https://files.example.org")
	odd := filepath.Join(local, "my 100% füles")
	fileManagerFolder(t, account, filepath.Base(odd), odd)
	own := filepath.Join(local, "own")
	fileManagerFolder(t, account, filepath.Base(own), own)

	// Off by default: no file is created.
	if _, err := os.Lstat(bookmarksFile(t)); !os.IsNotExist(err) {
		t.Fatal("bookmarks written while off:", err)
	}
	// No final newline, a CRLF line, a line that is no URI, and the user's own bookmark of a sync folder.
	user := "file:///home/x/Music\r\nnot a uri %zz\n" + fileURI(own) + " Mine\nsftp://host/ Host"
	writeBookmarks(t, bookmarksFile(t), user)

	setFileManager(t, true)
	want := user + "\n" + fileURI(odd) + " my 100% füles"
	wantBookmarks(t, want)
	if !strings.Contains(want, "my%20100%25%20f%C3%BCles") {
		t.Fatal("path not escaped:", want)
	}
	before, err := os.Stat(bookmarksFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := refreshFileManager(context.Background()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(bookmarksFile(t))
	if err != nil || !os.SameFile(before, after) || after.Mode().Perm() != 0644 {
		t.Fatal("second refresh wrote the file, or the permissions changed:", err)
	}
	setFileManager(t, false)
	wantBookmarks(t, user)
}

func TestBookmarksRespectUserChanges(t *testing.T) {
	fileManagerRig(t)
	local := t.TempDir()
	account := fileManagerAccount(t, "https://files.example.org")
	kept := filepath.Join(local, "kept")
	fileManagerFolder(t, account, filepath.Base(kept), kept)
	gone := filepath.Join(local, "gone")
	fileManagerFolder(t, account, filepath.Base(gone), gone)
	renamed := filepath.Join(local, "renamed")
	fileManagerFolder(t, account, filepath.Base(renamed), renamed)
	setFileManager(t, true)
	wantNames(t, "gone", "kept", "renamed")

	// The user removes one line and renames another.
	writeBookmarks(t, bookmarksFile(t), fileURI(kept)+" kept\n"+fileURI(renamed)+" My name\n")
	if err := refreshFileManager(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantBookmarks(t, fileURI(kept)+" kept\n"+fileURI(renamed)+" My name\n")

	// A second server changes the names: only the line that still has ours follows.
	fileManagerAccount(t, "https://other.example.org")
	wantBookmarks(t, fileURI(kept)+" kept - files.example.org\n"+fileURI(renamed)+" My name\n")

	setFileManager(t, false)
	wantBookmarks(t, "")
}

// Entries of an earlier version were named after the local folder.
func TestBookmarksRenameOldNames(t *testing.T) {
	fileManagerRig(t)
	local := t.TempDir()
	account := fileManagerAccount(t, "https://files.example.org")
	catalogs := filepath.Join(local, "catalogs")
	id := fileManagerFolder(t, account, "Photography/catalogs", catalogs)
	gone := filepath.Join(local, "gone")
	goneID := fileManagerFolder(t, account, "Photography/gone", gone)
	setFileManager(t, true)

	old, err := json.Marshal([]fileManagerEntry{{ID: id, Name: "catalogs", Path: catalogs}, {ID: goneID, Name: "gone", Path: gone}})
	if err != nil {
		t.Fatal(err)
	}
	if err := setSetting(context.Background(), fileManagerRecord, string(old)); err != nil {
		t.Fatal(err)
	}
	writeBookmarks(t, bookmarksFile(t), "file:///before\n"+fileURI(catalogs)+" catalogs\nfile:///after\n")
	if err := refreshFileManager(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantBookmarks(t, "file:///before\n"+fileURI(catalogs)+" Photography/catalogs\nfile:///after\n")
	wantNames(t, "Photography/catalogs", "Photography/gone")
}

func TestBookmarksSymlinkAndUnreadable(t *testing.T) {
	fileManagerRig(t)
	local := filepath.Join(t.TempDir(), "assets")
	account := fileManagerAccount(t, "https://files.example.org")
	fileManagerFolder(t, account, filepath.Base(local), local)
	name := bookmarksFile(t)
	target := filepath.Join(t.TempDir(), "dotfiles", "bookmarks")
	writeBookmarks(t, target, "file:///tmp\n")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
	setFileManager(t, true)
	wantBookmarks(t, "file:///tmp\n"+fileURI(local)+" assets\n")
	if info, err := os.Lstat(name); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symbolic link replaced:", err)
	}
	setFileManager(t, false)
	wantBookmarks(t, "file:///tmp\n")

	// A folder in place of the file cannot be read, whoever runs the test.
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	if err := (Service{}).SetFileManagerEntries(true); err == nil {
		t.Fatal("no error for an unreadable bookmarks file")
	}
	if status, err := (Service{}).FileManagerEntries(); err != nil || status.Enabled {
		t.Fatal("setting stayed on:", status, err)
	}
	if info, err := os.Stat(name); err != nil || !info.IsDir() {
		t.Fatal("unreadable bookmarks overwritten:", err)
	}
	wantNames(t)
}
