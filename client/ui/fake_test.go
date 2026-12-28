package ui

import (
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

func (f *fake) Stats() client.AppStats { return client.AppStats{CPU: 1, MemMB: 20} }
func (f *fake) BuildInfo() client.BuildInfo {
	return client.BuildInfo{Commit: "abcdef0123", Date: "today"}
}
func (f *fake) TrayHideEnabled() (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.trayOff, nil
}
func (f *fake) TrayAvailable() bool { return !f.noTray }
func (f *fake) ServerVersions() ([]client.ServerVersion, error) {
	f.called("serverVersions")
	return f.versions, nil
}

// extra is what the fake has for the settings and dialogs.
type extra struct {
	trayOff, noTray bool
	versions        []client.ServerVersion
	subfolders      map[string][]client.FolderNode
	saved           []client.FolderNode
	localExcluded   []string
	rules, cpu      string
	waiting         []string
	theme, palette  string
	note, download  string
	noteBad         bool
}

// typeIn gives the focus to the text field name.
func typeIn(t *testing.T, tt *mygoui.Tester, name string) {
	t.Helper()
	info, ok := tt.AccessByRole(mygoui.RoleTextField, name)
	if !ok {
		t.Fatalf("no text field %q; shown %q", name, tt.Texts())
	}
	tt.ClickAt(info.Bounds.Center())
}

func (f *fake) Theme() (string, error)   { f.mu.Lock(); defer f.mu.Unlock(); return f.theme, nil }
func (f *fake) Palette() (string, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.palette, nil }
func (f *fake) SetTheme(name string) error {
	f.called("setTheme", name)
	f.set(func() { f.theme = name })
	return nil
}
func (f *fake) SetPalette(name string) error {
	f.called("setPalette", name)
	f.set(func() { f.palette = name })
	return nil
}
