package ui

import (
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// backend is what the UI needs from client.Service.
type backend interface {
	Accounts() ([]client.Account, error)
	Mappings() ([]client.Mapping, error)
	Conflicts() ([]client.Conflict, error)
	Queue() client.QueueState
	SetParallel(enabled bool) error
	SyncNow() ([]client.SyncResult, error)
	SyncFolder(id string) ([]client.SyncResult, error)
	StopSync(id string) error
	SetPaused(mappingID string, paused bool) error
	ResolveMissing(id, action string) error
	ResolveConflicts(mappingID string, paths []string, action string) error
	PendingResolutions(mappingID string) map[string]string
	AcknowledgeProblems(mappingID string, paths []string, reason string) error
	FileManagerEntries() (client.FileManagerStatus, error)
	SetFileManagerEntries(enabled bool) error
	OpenLocalFolder(id string) error
	SaveExclusions(id, text string) error
	AddAccount(server, username, password, alias string) error
	EditAccount(id, server, username, password, alias string) error
	RemoveAccount(id string, trashLocal bool) error
	SignIn(id, server, alias string) error
	SignInCancel()
	AddMapping(accountID, remote, local string) error
	RemoveMapping(id string, trashLocal bool) error
	RemoteFolders(accountID, relative string) ([]string, error)
	PickFolder(current string) (string, error)
	Search(accountID, term string, cursor int) (client.SearchPage, error)
	StartAtLogin() bool
	SetStartAtLogin(enabled bool) error
	AccountProxySettings(id string) (proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool, err error)
	SetAccountProxySettings(id, proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool) error
	SSLPendingCerts(accountID string) ([]string, error)
	ApproveSSLCert(accountID string, certIndex int) error
	RenameFile(mappingID, newRelativePath string) error
	StartPush(accountID string) error
	StopPush(accountID string) error
	LoadCredential(accountID string) ([]byte, error)
	OnOpenSettings(fn func())
	BuildInfo() client.BuildInfo
	License() string
	CheckForUpdate()
	EditMapping(id, accountID, remote, local string) error
	MoveSync(id string, delta int) error
	RemoteSubfolders(mappingID, rel string) ([]client.FolderNode, error)
	SaveFolderSelection(mappingID string, nodes []client.FolderNode) ([]string, error)
	TrashExcludedFolders(mappingID string, rels []string) error
	GlobalExclusions() (string, error)
	SetCPULevel(level string) error
	TrayHideEnabled() (bool, error)
	SetTrayHide(enabled bool) error
	TrayAvailable() bool
	ServerVersions() ([]client.ServerVersion, error)
	ShowLocalFile(file string) error
	Stats() client.AppStats
	Theme() (string, error)
	SetTheme(name string) error
	Palette() (string, error)
	SetPalette(name string) error
}

// service is a variable so that tests can replace it.
var service backend = client.Service{}

// async runs work off the main thread and then done on it. Call it on the main thread;
// work must not read or write signals.
func async[T any](work func() T, done func(T)) {
	ctx := mygoui.Current()
	go func() {
		v := work()
		ctx.Post(func() { done(v) })
	}()
}

// lockWhile disables el while busy is true and says why in its tooltip.
func lockWhile(el mygoui.Element, busy *mygoui.Signal[bool], why string) mygoui.Element {
	return el.Disabled(busy).Tooltip(func() string {
		if busy.Get() {
			return why
		}
		return ""
	})
}
