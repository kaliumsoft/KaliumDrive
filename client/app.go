package client

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

type Service struct{}

func (Service) Accounts() ([]Account, error)   { return accounts(context.Background()) }
func (Service) Mappings() ([]Mapping, error)   { return mappings(context.Background()) }
func (Service) Conflicts() ([]Conflict, error) { return conflicts(context.Background()) }
func (Service) AddAccount(server, username, password, alias string) error {
	return saveAccount(context.Background(), "", server, username, password, &alias)
}
func (Service) EditAccount(id, server, username, password, alias string) error {
	if id == "" {
		return fmt.Errorf("account ID required")
	}
	return saveAccount(context.Background(), id, server, username, password, &alias)
}

// SignIn adds an account, or renews the password of account id, in the browser. It returns when that ends.
func (Service) SignIn(id, server, alias string) error {
	ctx, cancel := startSignIn()
	defer cancel()
	return browserSignIn(ctx, id, server, &alias)
}
func (Service) SignInCancel() { cancelSignIn() }
func (Service) SyncFolder(id string) ([]SyncResult, error) {
	if id == "" {
		return nil, fmt.Errorf("mapping ID required")
	}
	return desktop.enqueue(context.Background(), id)
}
func (Service) AddMapping(accountID, remote, local string) error {
	id, err := saveMapping(context.Background(), "", accountID, remote, local)
	if err != nil {
		return err
	}
	// Only the new folder: the others keep their state.
	watchMappingByID(id)
	syncMappingByID(id)
	return nil
}
func (Service) EditMapping(id, accountID, remote, local string) error {
	if id == "" {
		return fmt.Errorf("mapping ID required")
	}
	_, err := saveMapping(context.Background(), id, accountID, remote, local)
	return err
}
func (Service) SetPaused(mappingID string, paused bool) error {
	if err := setPaused(context.Background(), mappingID, paused); err != nil {
		return err
	}
	state := "idle"
	message := "Sync resumed"
	if paused {
		stopRunning(mappingID)
		state = "paused"
		message = "Sync paused"
	}
	update := SyncUpdate{mappingID, state, message}
	desktop.Lock()
	desktop.status[mappingID] = update // keeps the folder listed in Sync activity
	desktop.Unlock()
	emitSyncUpdate(update)
	if !paused {
		watchMappingByID(mappingID)
		syncMappingByID(mappingID)
	}
	return nil
}
func (Service) SyncNow() ([]SyncResult, error) { return desktop.enqueue(context.Background(), "") }
func (Service) OpenLocalFolder(id string) error {
	if id == "" {
		return fmt.Errorf("mapping ID required")
	}
	ms, err := readMappings(context.Background(), id)
	if err != nil {
		return err
	}
	if len(ms) != 1 {
		return fmt.Errorf("sync folder not found")
	}
	path := ms[0].Local
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a local directory: %s", path)
	}
	return mygo.Shell.OpenPath(path)
}

func (Service) PickFolder(current string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose local sync folder", DefaultPath: current, Directory: true, CreateDirectories: true})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// StartAtLogin says whether the system starts the app at sign-in. The system keeps this, not settings.db.
func (Service) StartAtLogin() bool { return mygo.App.OpenAtLogin() }

func (Service) SetStartAtLogin(enabled bool) error {
	if err := mygo.App.SetOpenAtLogin(enabled); err != nil {
		return fmt.Errorf("change start at sign-in: %w", err)
	}
	return nil
}

func (Service) AccountProxySettings(id string) (proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool, err error) {
	return AccountProxySettings(context.Background(), id)
}

func (Service) SetAccountProxySettings(id, proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool) error {
	return SetAccountProxySettings(context.Background(), id, proxyType, proxyHost, proxyPort, proxyUser, proxyPassword, proxyNeedsAuth)
}

func (Service) SSLPendingCerts(accountID string) ([]string, error) {
	return loadPendingSSLCerts(context.Background(), accountID)
}

func (Service) ApproveSSLCert(accountID string, certIndex int) error {
	return approvePendingSSLCert(context.Background(), accountID, certIndex)
}

func (Service) RenameFile(mappingID, newRelativePath string) error {
	return renameFile(context.Background(), mappingID, newRelativePath)
}

// reloadSoon is set by the UI to trigger a settings/data reload when push signals a change.
var reloadSoon func()

// SetReloadSoon lets the UI register a callback that push can invoke to refresh the UI.
func SetReloadSoon(fn func()) {
	reloadSoon = fn
}

func (Service) StartPush(accountID string) error {
	// Find the account and its password, then start the push client.
	accs, err := accounts(context.Background())
	if err != nil {
		return err
	}
	var a *Account
	for i := range accs {
		if accs[i].ID == accountID {
			a = &accs[i]
			break
		}
	}
	if a == nil {
		return errors.New("account not found")
	}
	pwd, err := loadCredential(accountID)
	if err != nil {
		return err
	}
	StartPush(context.Background(), *a, pwd, func() {
		// Push notified a change: reload the UI.
		// The sync loop already polls; push just makes it more responsive.
		if reloadSoon != nil {
			reloadSoon()
		}
	})
	return nil
}

func (Service) StopPush(accountID string) error {
	StopPush(accountID)
	return nil
}

func (Service) LoadCredential(accountID string) ([]byte, error) {
	return loadCredential(accountID)
}

// appConfigName is the config folder name, fixed for every build name.
const appConfigName = "kaliumdrive"

// Run starts the command line when arguments are given, else the desktop app, showing content in a native window.
func Run(license string, content mygo.Content) {
	args, dir := takeConfigFlag(os.Args[1:])
	separate := dir != "" // --config starts its own instance on purpose
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		dir = filepath.Join(base, appConfigName)
		if err := migrateProfile(base); err != nil {
			if len(args) > 0 {
				log.Fatal(err)
			}
			failStart(dir, err)
			return
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		log.Fatal(err)
	}
	mygo.App.SetPath(mygo.PathUserData, dir)
	if len(args) > 0 {
		if err := runCLI(args); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	// Two instances would sync the same folders. The lock is per config directory,
	// not per executable name, so even two different .exe filenames conflict.
	if !separate {
		lock, err := acquireSingleInstanceLock(dir)
		if err != nil {
			// A dialog only works after App.Run has started, so show it inside
			// WhenReady and exit once the run loop stops (same pattern as failStart).
			mygo.App.WhenReady(func() {
				mygo.Dialog.Message(mygo.MessageOptions{
					Title:   "KaliumDrive is already running",
					Message: "KaliumDrive is already running. Please close the existing instance before starting a new one.",
					Buttons: []string{"OK"},
				})
				mygo.App.Exit(1)
			})
			if err := mygo.App.Run(); err != nil {
				log.Print(err)
			}
			os.Exit(1)
			return
		}
		defer lock.release()
	}
	parallel, err := loadParallel()
	if err != nil {
		failStart(dir, err)
	}
	desktop.parallel = parallel
	cpuLevel, err := loadCPULevel()
	if err != nil {
		failStart(dir, err)
	}
	desktop.cpuLevel = cpuLevel
	cpuPercent.Store(int64(cpuLevels[cpuLevel]))
	licenseText = license
	mygo.App.WhenReady(func() {
		// A start at sign-in stays in the tray. startTray shows the window if it gets no icon.
		on, err := Service{}.TrayHideEnabled()
		hidden := mygo.App.WasOpenedAtLogin() && hideToTray(on && err == nil, true, trayHostAvailable(), false)
		win := mygo.NewWindow(mygo.WindowOptions{Title: "KaliumDrive", Width: 900, Height: 720, Hidden: hidden, Content: content})
		mygo.App.OnSecondInstance(func([]string, string) {
			win.Restore()
			win.Show() // also focuses
		})
		if !separate {
			if err := migrateLogin(); err != nil {
				mygo.Dialog.Error("Check start at sign-in", err.Error())
			}
		}
		go updateFileManager(context.Background())
		startTray(win)
		startBackgroundSync()
		if !separate && stableTag.MatchString(version) {
			go checkUpdate(context.Background(), false)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// failStart shows why the app cannot start and exits: started from an icon, nobody sees the log.
// A dialog works only after App.Run.
func failStart(dir string, err error) {
	text := fmt.Sprintf("%s\n\n%v", filepath.Join(dir, "settings.db"), err)
	log.Print("cannot read settings: ", text)
	mygo.App.WhenReady(func() {
		mygo.Dialog.Error("KaliumDrive cannot read its settings", text)
		mygo.App.Exit(1)
	})
	if err := mygo.App.Run(); err != nil {
		log.Print(err)
	}
	os.Exit(1)
}
