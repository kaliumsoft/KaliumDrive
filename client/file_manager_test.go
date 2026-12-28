package client

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
)

// fileManagerRig isolates the profile and turns the setting off again, which removes what a test added.
func fileManagerRig(t *testing.T) {
	t.Helper()
	if !fileManagerSupported {
		t.Skip("no file manager integration on this system")
	}
	isolateConfig(t)
	t.Cleanup(func() {
		if err := (Service{}).SetFileManagerEntries(false); err != nil {
			t.Error(err)
		}
	})
}

func fileManagerAccount(t *testing.T, server string) string {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	if err := changeAccount(context.Background(), "", &Account{ID: id, Server: server, Username: "alice"}, "secret", false); err != nil {
		t.Fatal(err)
	}
	return id
}

func fileManagerFolder(t *testing.T, account, remote, local string) string {
	t.Helper()
	id, err := saveMapping(context.Background(), "", account, remote, local)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func recordedNames(t *testing.T) []string {
	t.Helper()
	value, ok, err := getSetting(context.Background(), fileManagerRecord)
	if err != nil {
		t.Fatal(err)
	}
	var entries []fileManagerEntry
	if ok {
		if err := json.Unmarshal([]byte(value), &entries); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	slices.Sort(names)
	return names
}

func wantNames(t *testing.T, want ...string) {
	t.Helper()
	if got := recordedNames(t); !slices.Equal(got, want) {
		t.Fatalf("entries = %q, want %q", got, want)
	}
}

func setFileManager(t *testing.T, on bool) {
	t.Helper()
	if err := (Service{}).SetFileManagerEntries(on); err != nil {
		t.Fatal(err)
	}
}

func TestFileManagerEntries(t *testing.T) {
	fileManagerRig(t)
	local := t.TempDir()
	first := fileManagerAccount(t, "https://files.example.org")
	assets := fileManagerFolder(t, first, "Photography/Çatalogs 2024", filepath.Join(local, "assets"))

	status, err := Service{}.FileManagerEntries()
	if err != nil || status.Enabled || !status.Supported {
		t.Fatal("not off by default:", status, err)
	}
	if _, ok, err := getSetting(context.Background(), fileManagerRecord); err != nil || ok {
		t.Fatal("recorded entries while off:", err)
	}

	setFileManager(t, true)
	wantNames(t, "Photography/Çatalogs 2024")

	// The same server written differently is still one server.
	fileManagerAccount(t, "https://FILES.example.org:443/")
	wantNames(t, "Photography/Çatalogs 2024")

	// A second server adds the server to every name, at once.
	second := fileManagerAccount(t, "http://other.example.org:8080")
	wantNames(t, "Photography/Çatalogs 2024 - files.example.org")
	docs := fileManagerFolder(t, second, "docs", filepath.Join(local, "docs"))
	// The account root keeps the local name.
	whole := fileManagerFolder(t, second, "", filepath.Join(local, "everything"))
	wantNames(t, "Photography/Çatalogs 2024 - files.example.org", "docs - other.example.org:8080", "everything - other.example.org:8080")

	if _, err := saveMapping(context.Background(), assets, first, "Photography/pictures", filepath.Join(local, "pictures")); err != nil {
		t.Fatal(err)
	}
	wantNames(t, "Photography/pictures - files.example.org", "docs - other.example.org:8080", "everything - other.example.org:8080")

	if err := (Service{}).RemoveMapping(docs, false); err != nil {
		t.Fatal(err)
	}
	if err := (Service{}).RemoveMapping(whole, false); err != nil {
		t.Fatal(err)
	}
	wantNames(t, "Photography/pictures - files.example.org")

	if err := (Service{}).RemoveAccount(second, false); err != nil {
		t.Fatal(err)
	}
	wantNames(t, "Photography/pictures")

	setFileManager(t, false)
	wantNames(t)
}
