package client

import "testing"

func TestAppearanceSettings(t *testing.T) {
	isolateConfig(t)
	for _, c := range []struct {
		get    func() (string, error)
		set    func(string) error
		first  string
		second string
	}{
		{Service{}.Theme, Service{}.SetTheme, "system", "dark"},
		{Service{}.Palette, Service{}.SetPalette, "mint", "kalium"},
	} {
		if got, err := c.get(); err != nil || got != c.first {
			t.Fatalf("default %q, %v", got, err)
		}
		if err := c.set(c.second); err != nil {
			t.Fatal(err)
		}
		if err := c.set("pink"); err == nil {
			t.Fatal("an unknown value was saved")
		}
		if got, err := c.get(); err != nil || got != c.second {
			t.Fatalf("saved %q, %v", got, err)
		}
	}
}

func TestLastSyncMessage(t *testing.T) {
	old := SyncUpdates
	SyncUpdates = &syncEvents{}
	defer func() { SyncUpdates = old }()
	emitSyncUpdate(SyncUpdate{State: "offline", Message: "Offline"})
	emitSyncUpdate(SyncUpdate{State: "queue"})
	emitSyncUpdate(SyncUpdate{MappingID: "m1", State: "progress", Message: "file"})
	if q := (Service{}).Queue(); q.Note != "Offline" || q.NoteBad {
		t.Fatalf("%q %v", q.Note, q.NoteBad)
	}
	emitSyncUpdate(SyncUpdate{MappingID: "m1", State: "watch-error", Message: "watcher stopped"})
	if q := (Service{}).Queue(); q.Note != "watcher stopped" || !q.NoteBad {
		t.Fatalf("%q %v", q.Note, q.NoteBad)
	}
}
