package ui

import (
	"strconv"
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
func (f *fake) LoadCredential(accountID string) ([]byte, error) {
	f.called("loadCredential", accountID)
	return []byte("test-password"), nil
}
func (f *fake) StartPush(accountID string) error {
	return nil
}
func (f *fake) StopPush(accountID string) error {
	f.called("stopPush", accountID)
	return nil
}
func (f *fake) SSLPendingCerts(accountID string) ([]string, error) {
	return nil, nil
}
func (f *fake) ApproveSSLCert(accountID string, certIndex int) error {
	f.called("approveSSLCert", accountID, strconv.Itoa(certIndex))
	return nil
}
func (f *fake) AccountProxySettings(id string) (proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool, err error) {
	return "none", "", 0, "", "", false, nil
}
func (f *fake) SetAccountProxySettings(id, proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool) error {
	return nil
}
func (f *fake) RenameFile(mappingID, newRelativePath string) error {
	f.called("renameFile", mappingID, newRelativePath)
	return nil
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
