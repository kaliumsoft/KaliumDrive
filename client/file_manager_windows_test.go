package client

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The registry is not isolated, so the test removes what it creates.
func TestFileManagerRegistry(t *testing.T) {
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	guid, err := entryGUID(id)
	if err != nil {
		t.Fatal(err)
	}
	e := fileManagerEntry{ID: id, Name: "KaliumDrive test", Path: t.TempDir(), Icon: fileManagerIcon()}
	t.Cleanup(func() { _ = removeFileManagerEntry(e) })
	if _, err := setFileManagerEntry(nil, e); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, clsidKey+guid+`\Instance\InitPropertyBag`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	target, _, err := k.GetStringValue("TargetFolderPath")
	k.Close()
	if err != nil || target != e.Path {
		t.Fatal(target, err)
	}
	if err := removeFileManagerEntry(e); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{clsidKey + guid, namespaceKey + guid} {
		if k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE); err == nil {
			k.Close()
			t.Error("not removed:", path)
		}
	}
}
