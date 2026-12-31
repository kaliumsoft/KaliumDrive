package ui

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

func TestMain(m *testing.M) {
	pollInterval = 5 * time.Millisecond
	os.Exit(apptest.Run(m))
}

// fake is the backend of a test. Its mutex guards everything: the UI calls it from goroutines.
type fake struct {
	backend // panics on a method a test does not expect

	mu          sync.Mutex
	accounts    []client.Account
	mappings    []client.Mapping
	conflicts   []client.Conflict
	jobs        map[string]client.SyncUpdate
	folders     map[string][]string
	searches    [][]client.SearchHit // one reply per search
	atLogin     bool
	loadErr     error
	pauseErr    error
	calls       []string
	openTray    func()
	signInEnded chan struct{}
	pending     map[string]map[string]string
	fileManager client.FileManagerStatus
	fileErr     error
	parallel    bool
	extra
}

func (f *fake) called(parts ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, strings.Join(parts, " "))
}

func (f *fake) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fake) job(id, state, message string) {
	f.set(func() { f.jobs[id] = client.SyncUpdate{MappingID: id, State: state, Message: message} })
}

func (f *fake) Accounts() ([]client.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.accounts), f.loadErr
}

func (f *fake) Mappings() ([]client.Mapping, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.mappings), nil
}

func (f *fake) Conflicts() ([]client.Conflict, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.conflicts), nil
}

func (f *fake) Queue() client.QueueState {
	f.mu.Lock()
	defer f.mu.Unlock()
	jobs := map[string]client.SyncUpdate{}
	for id, job := range f.jobs {
		jobs[id] = job
	}
	return client.QueueState{Jobs: jobs, Parallel: f.parallel, CPULevel: f.cpu, Waiting: slices.Clone(f.waiting), Note: f.note, NoteBad: f.noteBad, Download: f.download}
}

func (f *fake) RemoteFolders(_, dir string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	names, ok := f.folders[dir]
	if !ok {
		return nil, errors.New("no such folder")
	}
	return names, nil
}

func (f *fake) Search(string, string, int) (client.SearchPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	hits := f.searches[0]
	f.searches = f.searches[1:]
	return client.SearchPage{Hits: hits}, nil
}

func (f *fake) RemoveAccount(id string, trash bool) error {
	f.called("removeAccount", id, map[bool]string{true: "trash", false: "keep"}[trash])
	return nil
}

func (f *fake) StartAtLogin() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.atLogin
}

func (f *fake) SetStartAtLogin(on bool) error {
	f.called("setStartAtLogin", map[bool]string{true: "on", false: "off"}[on])
	f.set(func() { f.atLogin = on })
	return nil
}

func (f *fake) ResolveMissing(id, action string) error {
	f.called("resolveMissing", id, action)
	return nil
}

func (f *fake) ResolveConflicts(id string, paths []string, action string) error {
	f.called("resolveConflicts", id, strings.Join(paths, ","), action)
	return nil
}

func (f *fake) PendingResolutions(id string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.pending[id])
}

// AcknowledgeProblems hides the entries, as the Service does.
func (f *fake) AcknowledgeProblems(id string, paths []string, reason string) error {
	f.called("acknowledge", id, strconv.Itoa(len(paths)), reason)
	f.set(func() {
		f.conflicts = slices.DeleteFunc(f.conflicts, func(c client.Conflict) bool {
			return c.MappingID == id && c.Reason == reason && slices.Contains(paths, c.Path)
		})
	})
	return nil
}

func (f *fake) FileManagerEntries() (client.FileManagerStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fileManager, nil
}

func (f *fake) SetFileManagerEntries(on bool) error {
	f.called("setFileManager", map[bool]string{true: "on", false: "off"}[on])
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fileErr == nil {
		f.fileManager.Enabled = on
	}
	return f.fileErr
}

func (f *fake) SetParallel(on bool) error {
	f.called("setParallel", strconv.FormatBool(on))
	f.set(func() { f.parallel = on })
	return nil
}

func (f *fake) SetPaused(id string, paused bool) error {
	f.called("setPaused", id, strconv.FormatBool(paused))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pauseErr != nil {
		return f.pauseErr
	}
	for i := range f.mappings {
		if f.mappings[i].ID == id {
			f.mappings[i].Paused = paused
		}
	}
	return nil
}

// StopSync("") pauses every folder, as the Service does.
func (f *fake) StopSync(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.mappings {
		f.mappings[i].Paused = true
		if job, ok := f.jobs[f.mappings[i].ID]; ok {
			job.State, job.Message = "stopped", "Stopped"
			f.jobs[job.MappingID] = job
		}
	}
	return nil
}

func (f *fake) SignIn(string, string, string) error {
	<-f.signInEnded
	return errors.New("sign-in canceled")
}

func (f *fake) SignInCancel() {
	f.called("signInCancel")
	close(f.signInEnded)
}

func (f *fake) OnOpenSettings(fn func()) { f.set(func() { f.openTray = fn }) }

const davRoot = "https://cloud.example/remote.php/dav/files/ann"

// newFake is a fake with one account and one sync folder.
func newFake() *fake {
	return &fake{
		accounts:    []client.Account{{ID: "a1", Server: "https://cloud.example", Username: "ann", Alias: "Work"}},
		mappings:    []client.Mapping{{ID: "m1", AccountID: "a1", Local: "/home/ann/Docs", Remote: davRoot + "/Docs", RemoteLabel: "Work:Docs"}},
		fileManager: client.FileManagerStatus{Supported: true},
		jobs:        map[string]client.SyncUpdate{},
		signInEnded: make(chan struct{}),
		extra:       extra{theme: "system", palette: "mint"},
	}
}

func start(t *testing.T, f *fake) *mygoui.Tester {
	t.Helper()
	old := service
	service = f
	apptest.Reset()
	tt := mygoui.NewTester(Root, 1100, 900)
	t.Cleanup(func() {
		tt.Close()
		service = old
	})
	return tt
}

func waitFor(t *testing.T, tt *mygoui.Tester, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		tt.Frame()
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s; shown %q", what, tt.Texts())
		}
	}
}

func waitText(t *testing.T, tt *mygoui.Tester, text string) {
	t.Helper()
	waitFor(t, tt, text, func() bool { return tt.HasExactText(text) })
}

func click(t *testing.T, tt *mygoui.Tester, label string) {
	t.Helper()
	waitText(t, tt, label)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

// clickButton clicks a button whose name other things, as a tab, show too.
func clickButton(t *testing.T, tt *mygoui.Tester, name string) {
	t.Helper()
	info, ok := tt.AccessByRole(mygoui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q", name)
	}
	tt.ClickAt(info.Bounds.Center())
}

func wantCalls(t *testing.T, f *fake, want ...string) {
	t.Helper()
	if got := f.log(); !slices.Equal(got, want) {
		t.Fatalf("calls %q, want %q", got, want)
	}
}

func openBrowserDialog(t *testing.T, tt *mygoui.Tester) {
	t.Helper()
	click(t, tt, "Settings")
	click(t, tt, "Add sync folder")
	click(t, tt, "Browse…")
}

// A folder name shorter than "Error:" used to panic.
func TestBrowseRemoteFolders(t *testing.T) {
	f := newFake()
	f.folders = map[string][]string{".": {"a"}, "a": {"Sub"}, "a/Sub": {}}
	tt := start(t, f)
	openBrowserDialog(t, tt)
	click(t, tt, "a")
	click(t, tt, "Open")
	waitText(t, tt, "Sub")
	click(t, tt, "Up")
	click(t, tt, "a")
	click(t, tt, "Open")
	click(t, tt, "Sub")
	click(t, tt, "Select")
	waitText(t, tt, "a/Sub")
	if tt.HasExactText("Select") {
		t.Fatal("the browser is still open")
	}

	// It starts at the folder chosen before, and with nothing selected takes the folder shown.
	click(t, tt, "Browse…")
	waitText(t, tt, "Remote: a/Sub")
	click(t, tt, "Up")
	click(t, tt, "Up")
	waitText(t, tt, "Remote: .")
	click(t, tt, "a")
	click(t, tt, "Open")
	waitText(t, tt, "Sub")
	click(t, tt, "Select")
	waitText(t, tt, "a")
}

func TestBrowseError(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	openBrowserDialog(t, tt)
	waitText(t, tt, "Cannot list the folders: no such folder")
}

func TestProgressFollowsQueue(t *testing.T) {
	for _, tab := range []string{"Activity", "Settings"} {
		t.Run(tab, func(t *testing.T) {
			f := newFake()
			tt := start(t, f)
			click(t, tt, tab)
			waitFor(t, tt, "Sync now", func() bool { return menuItem(tt, "Docs", "Sync now") })
			f.job("m1", "running", "1 of 3")
			waitText(t, tt, "1 of 3")
			waitFor(t, tt, "Stop", func() bool { return menuItem(tt, "Docs", "Stop") })
			f.job("m1", "running", "2 of 3")
			waitText(t, tt, "2 of 3")
			if tab == "Activity" {
				waitText(t, tt, "🔄")
				waitText(t, tt, "Syncing")
			}
			f.job("m1", "done", "Up to date")
			waitText(t, tt, "Up to date")
			if tab == "Activity" {
				waitText(t, tt, "✓")
				waitFor(t, tt, "no sync mark", func() bool { return !tt.HasExactText("🔄") && !tt.HasExactText("Syncing") })
			}
			waitFor(t, tt, "Sync now again", func() bool { return menuItem(tt, "Docs", "Sync now") && !menuItem(tt, "Docs", "Stop") })
		})
	}
}

func TestPauseErrorShows(t *testing.T) {
	f := newFake()
	f.pauseErr = errors.New("disk full")
	f.job("m1", "running", "busy")
	tt := start(t, f)
	rowAction(t, tt, "Docs", "Stop")
	d := apptest.Dialogs()
	if len(d) != 1 || !strings.Contains(d[0].Message.Message+d[0].Message.Detail, "disk full") {
		t.Fatalf("dialogs %+v", d)
	}
}

func TestLaterConflictShows(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	click(t, tt, "Conflicts")
	waitText(t, tt, "No conflicts. Nothing to decide.")
	f.set(func() {
		f.conflicts = []client.Conflict{{MappingID: "m1", Path: "notes.txt", Reason: "Changed on both sides"}}
	})
	f.job("m1", "done", "1 conflict")
	click(t, tt, "Keep local")
	wantCalls(t, f, "resolveConflicts m1 notes.txt keep-local")
	waitText(t, tt, "Conflict decision queued")
}

func TestLoadErrorShowsUntilALoadSucceeds(t *testing.T) {
	f := newFake()
	f.loadErr = errors.New("database is locked")
	tt := start(t, f)
	const message = "Cannot load the accounts: database is locked"
	waitText(t, tt, message)
	f.set(func() { f.loadErr = nil })
	waitFor(t, tt, "cleared error", func() bool { return !tt.HasExactText(message) })
}

func TestRemoveAccountAsks(t *testing.T) {
	for _, c := range []struct {
		name   string
		button int
		want   []string
	}{
		{"cancel", 0, nil},
		{"keep", 1, []string{"removeAccount a1 keep"}},
		{"trash", 2, []string{"removeAccount a1 trash"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			tt := start(t, f)
			click(t, tt, "Settings")
			waitText(t, tt, "Sync folders")
			apptest.AnswerMessage(mygo.MessageResult{Button: c.button})
			// The account's Remove comes before the one of its folder.
			click(t, tt, "Remove")
			waitFor(t, tt, "removal", func() bool { return slices.Equal(f.log(), c.want) })
			d := apptest.Dialogs()
			if len(d) != 1 {
				t.Fatalf("dialogs %+v", d)
			}
			for _, part := range []string{"Work", "removed with it: 1.", "not on the server yet"} {
				if !strings.Contains(d[0].Message.Message, part) {
					t.Errorf("%q is not in %q", part, d[0].Message.Message)
				}
			}
		})
	}
}

func TestStartAtSignInSavesTheNewValue(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	click(t, tt, "Settings")
	const label = "Start KaliumDrive at sign-in"
	waitText(t, tt, label)
	for _, want := range []bool{true, false} {
		click(t, tt, label)
		waitFor(t, tt, "the new state", func() bool { return checked(t, tt, label) == want })
	}
	wantCalls(t, f, "setStartAtLogin on", "setStartAtLogin off")
}

func TestParallelCheckbox(t *testing.T) {
	const label = "Sync several folders at the same time"
	f := newFake()
	f.parallel = true
	tt := start(t, f)
	waitFor(t, tt, "Sync now", func() bool { return menuItem(tt, "Docs", "Sync now") })
	if tt.HasExactText("Parallel") || tt.HasExactText(label) {
		t.Fatal("Parallel is still on the Activity tab")
	}
	click(t, tt, "Settings")
	waitText(t, tt, label)
	if !checked(t, tt, label) {
		t.Fatal("Parallel is on but not ticked")
	}
	if description, _, _ := describedAs(tt, label); !strings.Contains(description, "of one server sync at once") {
		t.Fatalf("tooltip %q", description)
	}
	for _, want := range []bool{false, true} {
		click(t, tt, label)
		waitFor(t, tt, "the new state", func() bool { return checked(t, tt, label) == want })
	}
	wantCalls(t, f, "setParallel false", "setParallel true")
}

func TestMissingFiles(t *testing.T) {
	f := newFake()
	f.job("m1", "missing", "Local files missing. Choose how to proceed.")
	tt := start(t, f)
	const second = "Remove previously synced files from the server? This may be permanent. New and changed server files will be kept."

	waitText(t, tt, "Local files are missing") // it opens by itself
	waitText(t, tt, "Remove from server…")
	before, _ := tt.Find("Remove from server…")
	click(t, tt, "Remove from server…")
	waitText(t, tt, second)
	wantCalls(t, f)
	// A double click on the first button must not reach the second one.
	after, _ := tt.Find("Confirm removal")
	if before.X < after.X+after.W && after.X < before.X+before.W && before.Y < after.Y+after.H && after.Y < before.Y+before.H {
		t.Fatalf("Confirm removal %+v overlaps Remove from server %+v", after, before)
	}
	click(t, tt, "Go back")
	waitText(t, tt, "Remove from server…")
	tt.ClickAt(before.Center())
	tt.ClickAt(before.Center())
	wantCalls(t, f)
	if tt.HasExactText("Go back") {
		click(t, tt, "Go back")
	}
	click(t, tt, "Download again")
	rowAction(t, tt, "Docs", "Review…")
	click(t, tt, "Ignore until restart")
	rowAction(t, tt, "Docs", "Review…")
	click(t, tt, "Remove from server…")
	click(t, tt, "Confirm removal")
	wantCalls(t, f, "resolveMissing m1 download", "resolveMissing m1 ignore", "resolveMissing m1 remove")
	if tt.HasExactText("Local files are missing") {
		t.Fatal("the dialog is still open")
	}

	f.job("m1", "ignored", "Ignored until restart")
	waitText(t, tt, "Ignored until restart")
	if !rowDisabled(tt, "Docs", "Sync now", "Ignored until restart") {
		t.Fatal("Sync now of an ignored folder is not disabled with a reason")
	}
}

func TestPausedMissingFolderHasNoReview(t *testing.T) {
	f := newFake()
	f.mappings[0].Paused = true
	f.job("m1", "missing", "Local files missing.")
	tt := start(t, f)
	waitFor(t, tt, "Resume", func() bool { return menuItem(tt, "Docs", "Resume") })
	if menuItem(tt, "Docs", "Review…") {
		t.Fatal("a paused folder offers a decision the backend refuses")
	}
}

func TestPasswordIsMasked(t *testing.T) {
	tt := start(t, newFake())
	click(t, tt, "Settings")
	click(t, tt, "Add account")
	click(t, tt, "Use an app password instead")
	click(t, tt, "App password")
	tt.Type("s3cret")
	if tt.HasText("s3cret") || !tt.HasExactText("••••••") {
		t.Fatalf("password shown: %q", tt.Texts())
	}
}

func TestCancelledBrowserSignIn(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	click(t, tt, "Settings")
	click(t, tt, "Add account")
	// The server field has no label of its own: it takes the focus first.
	tt.Type("https://cloud.example")
	click(t, tt, "Sign in with browser")
	waitText(t, tt, "Waiting for the browser…")
	click(t, tt, "Cancel")
	wantCalls(t, f, "signInCancel")
	for range 20 {
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if d := apptest.Dialogs(); len(d) != 0 {
		t.Fatalf("dialogs after a cancelled sign-in: %+v", d)
	}
}

func TestSearch(t *testing.T) {
	f := newFake()
	f.searches = [][]client.SearchHit{
		{{Name: "first.txt", URL: "https://cloud.example/f/1"}},
		{{Name: "second.txt"}},
	}
	tt := start(t, f)
	click(t, tt, "Search")
	waitFor(t, tt, "a usable search", func() bool {
		info, ok := tt.AccessByRole(mygoui.RoleButton, "Search")
		return ok && !info.Disabled
	})
	clickButton(t, tt, "Search") // nothing to look for yet
	typeIn(t, tt, "Search")
	tt.Type("txt")
	clickButton(t, tt, "Search")
	waitText(t, tt, "first.txt")
	click(t, tt, "Open on server")
	if got := apptest.OpenedURLs(); !slices.Equal(got, []string{"https://cloud.example/f/1"}) {
		t.Fatalf("opened %q", got)
	}
	clickButton(t, tt, "Search")
	waitText(t, tt, "second.txt")
	if tt.HasExactText("first.txt") {
		t.Fatal("the old result is still shown")
	}
}

func TestTraySettingsSelectsTheTab(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	f.mu.Lock()
	open := f.openTray
	f.mu.Unlock()
	if open == nil {
		t.Fatal("nothing registered for the tray")
	}
	open()
	waitText(t, tt, "Start KaliumDrive at sign-in")
}

// notSynced returns n entries of one reason.
func notSynced(n int, reason string) []client.Conflict {
	out := make([]client.Conflict, n)
	for i := range out {
		out[i] = client.Conflict{MappingID: "m1", Path: fmt.Sprintf("folder%04d", i), Reason: reason}
	}
	return out
}

const serverError = "not synced: the server answered 500 Internal Server Error"

// checked reports whether the check box name is ticked.
func checked(t *testing.T, tt *mygoui.Tester, name string) bool {
	t.Helper()
	info, ok := tt.AccessByRole(mygoui.RoleCheckBox, name)
	if !ok {
		t.Fatalf("no check box %q; shown %q", name, tt.Texts())
	}
	return info.Checked
}

// describedAs reports the description and the state of the button name.
func describedAs(tt *mygoui.Tester, name string) (description string, disabled, found bool) {
	for _, a := range tt.AccessAll() {
		if a.Name == name {
			return a.Description, a.Disabled, true
		}
	}
	return "", false, false
}

func TestNotSyncedCanOnlyBeAcknowledged(t *testing.T) {
	f := newFake()
	f.conflicts = append(notSynced(2, serverError), client.Conflict{MappingID: "m1", Path: "locked", Reason: "not synced: permission denied"})
	// A decision queued for such a path is not shown: there is nothing to keep.
	f.pending = map[string]map[string]string{"m1": {"folder0000": "keep-local"}}
	tt := start(t, f)
	click(t, tt, "Conflicts")
	// One group for each reason, with the folder, the reason and the count.
	for _, text := range []string{"Docs", serverError, "not synced: permission denied", "2 paths", "1 path", "folder0001", "locked"} {
		waitText(t, tt, text)
	}
	for _, gone := range []string{"Keep local", "Keep remote", "Keep both"} {
		if tt.HasExactText(gone) {
			t.Errorf("%q is offered for a path that is not synced", gone)
		}
	}
	for _, button := range []string{"Acknowledge", "Acknowledge all"} {
		if description, _, _ := describedAs(tt, button); !strings.Contains(description, "The next sync tries them again.") {
			t.Errorf("tooltip of %q: %q", button, description)
		}
	}
	click(t, tt, "Acknowledge")
	waitFor(t, tt, "one path less", func() bool { return !tt.HasExactText("folder0000") })
	wantCalls(t, f, "acknowledge m1 1 "+serverError)
}

func TestThousandsOfPaths(t *testing.T) {
	f := newFake()
	f.conflicts = notSynced(5000, serverError)
	tt := start(t, f)
	click(t, tt, "Conflicts")
	waitText(t, tt, "5000 paths")
	waitText(t, tt, "folder0000")
	if rows := len(tt.Texts()); rows > 300 || tt.HasExactText("folder4999") {
		t.Fatalf("the list is not virtual: %d texts", rows)
	}
	click(t, tt, "Acknowledge all")
	waitText(t, tt, "No conflicts. Nothing to decide.")
	wantCalls(t, f, "acknowledge m1 5000 "+serverError)
}

func TestQueuedDecisionShows(t *testing.T) {
	f := newFake()
	f.conflicts = []client.Conflict{
		{MappingID: "m1", Path: "a.txt", Reason: "both sides changed"},
		{MappingID: "m1", Path: "b.txt", Reason: "both sides changed"},
	}
	f.pending = map[string]map[string]string{"m1": {"a.txt": "keep-remote"}}
	tt := start(t, f)
	click(t, tt, "Conflicts")
	waitText(t, tt, "Queued: Keep remote, applied at the next sync")
	waitText(t, tt, "2 conflicts, 1 queued")
	disabled := 0
	for _, a := range tt.AccessAll() {
		if a.Name == "Keep local" && a.Disabled {
			disabled++
		}
	}
	if disabled != 1 {
		t.Fatalf("%d disabled Keep local buttons, want 1", disabled)
	}
}

func TestNotSyncedWarning(t *testing.T) {
	for _, tab := range []string{"Activity", "Settings"} {
		t.Run(tab, func(t *testing.T) {
			f := newFake()
			f.conflicts = notSynced(62, serverError)
			f.job("m1", "done", "Up to date")
			tt := start(t, f)
			click(t, tt, tab)
			waitText(t, tt, "Up to date")
			waitText(t, tt, "62 paths not synced")
			click(t, tt, "Show")
			waitText(t, tt, "Acknowledge all")
		})
	}
}

func TestConflictsTabCount(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	waitText(t, tt, "/home/ann/Docs")
	if tt.HasExactText("3") {
		t.Fatal("a count without conflicts")
	}
	f.set(func() {
		f.conflicts = append(notSynced(2, serverError),
			client.Conflict{MappingID: "m1", Path: "a.txt", Reason: "both sides changed"},
			client.Conflict{MappingID: "m1", Path: "b.txt", Reason: "both sides changed"})
		f.pending = map[string]map[string]string{"m1": {"a.txt": "keep-both"}}
	})
	f.job("m1", "done", "2 conflicts, 2 not synced")
	waitText(t, tt, "3") // the queued one does not wait for the user
	tab, _ := tt.AccessByRole(mygoui.RoleTab, "Conflicts")
	badge, _ := tt.Find("3")
	if !tab.Bounds.Contains(badge.Center()) {
		t.Fatalf("count at %+v, tab at %+v", badge, tab.Bounds)
	}
}

func TestFolderName(t *testing.T) {
	one := []client.Account{{Server: "https://cloud.example"}, {Server: "https://Cloud.example:443/"}}
	two := append(slices.Clone(one), client.Account{Server: "http://other.example:8080/nc"})
	for _, c := range []struct {
		accounts []client.Account
		remote   string
		want     string
	}{
		{one, davRoot + "/Photography/catalogs", "Photography/catalogs"},
		{one, davRoot + "/My%20Files/50%25", "My Files/50%"},
		{one, davRoot, "/"},
		{one, "https://cloud.example/nc/remote.php/dav/files/a%2Fb/Docs", "Docs"},
		{two, davRoot + "/Docs", "Docs - https://cloud.example"},
		{two, "http://other.example:8080/nc/remote.php/dav/files/bob", "/ - http://other.example:8080"},
		{one, "https://cloud.example/elsewhere", "label"},
	} {
		if got := folderName(c.accounts, client.Mapping{Remote: c.remote, RemoteLabel: "label"}); got != c.want {
			t.Errorf("%s: %q, want %q", c.remote, got, c.want)
		}
	}
}

func TestFoldersAreNamedByServerPath(t *testing.T) {
	f := newFake()
	f.conflicts = notSynced(1, serverError)
	f.job("m1", "missing", "Local files missing.")
	tt := start(t, f)
	waitText(t, tt, "Local files are missing")
	tt.Key(0, mygoui.KeyEscape)
	waitFor(t, tt, "a closed dialog", func() bool { return !tt.HasExactText("Local files are missing") })
	for _, step := range [][]string{{"Activity"}, {"Settings"}, {"Conflicts"}, {"Activity", "Review…"}} {
		for _, label := range step {
			if label == "Review…" {
				rowAction(t, tt, "Docs", "Review…")
			} else {
				click(t, tt, label)
			}
		}
		waitText(t, tt, "Docs")
		if tt.HasText("Work:Docs") || tt.HasText("Local folder:") || tt.HasText("Path:") {
			t.Fatalf("%q: %q", step, tt.Texts())
		}
	}
	f.set(func() {
		f.accounts = append(f.accounts, client.Account{ID: "a2", Server: "https://other.example"})
	})
	f.job("m1", "done", "Up to date")
	waitText(t, tt, "Docs - https://cloud.example")
}

func TestAboutTabIsAtTheRight(t *testing.T) {
	tt := start(t, newFake())
	tt.Frame()
	about, _ := tt.AccessByRole(mygoui.RoleTab, "About")
	settings, _ := tt.AccessByRole(mygoui.RoleTab, "Settings")
	if right := about.Bounds.X + about.Bounds.W; right < 1100-20 || about.Bounds.X-settings.Bounds.X-settings.Bounds.W < 100 {
		t.Fatalf("About %+v, Settings %+v", about.Bounds, settings.Bounds)
	}
}

func TestFileManagerToggle(t *testing.T) {
	const label = "Show sync folders in the file manager"
	enabled := func(tt *mygoui.Tester) func() bool {
		return func() bool {
			_, disabled, found := describedAs(tt, label)
			return found && !disabled
		}
	}
	t.Run("supported", func(t *testing.T) {
		f := newFake()
		tt := start(t, f)
		click(t, tt, "Settings")
		for _, want := range []string{"setFileManager on", "setFileManager off"} {
			waitFor(t, tt, "an enabled toggle", enabled(tt))
			click(t, tt, label)
			waitFor(t, tt, want, func() bool {
				return slices.Contains(f.log(), want) && enabled(tt)() && checked(t, tt, label) == strings.HasSuffix(want, "on")
			})
		}
		wantCalls(t, f, "setFileManager on", "setFileManager off")
		f.set(func() { f.fileErr = errors.New("read-only file") })
		waitFor(t, tt, "an enabled toggle", enabled(tt))
		click(t, tt, label)
		waitFor(t, tt, "the error", func() bool { return len(apptest.Dialogs()) == 1 })
		waitFor(t, tt, "the setting read again", enabled(tt))
		if checked(t, tt, label) {
			t.Fatal("ticked although it was not saved")
		}
	})
	t.Run("unsupported", func(t *testing.T) {
		f := newFake()
		f.fileManager.Supported = false
		tt := start(t, f)
		click(t, tt, "Settings")
		waitFor(t, tt, "the reason", func() bool {
			description, disabled, _ := describedAs(tt, label)
			return disabled && strings.Contains(description, "no supported way")
		})
	})
}

func TestStopAllThenResumeAll(t *testing.T) {
	f := newFake()
	f.mappings = append(f.mappings, client.Mapping{ID: "m2", AccountID: "a1", Local: "/home/ann/Music", Remote: davRoot + "/Music"})
	f.job("m1", "running", "busy")
	f.job("m2", "done", "Up to date") // idle: Stop all pauses it too
	tt := start(t, f)
	disabled := func() bool {
		description, disabled, _ := describedAs(tt, "Resume all")
		return disabled && description == "No folder is paused"
	}
	waitText(t, tt, "busy")
	if !disabled() {
		t.Fatal("Resume all is not disabled with a reason while nothing is paused")
	}
	stopOff := func() bool {
		description, disabled, _ := describedAs(tt, "Stop all")
		return disabled && description == "Every folder is already paused"
	}
	if stopOff() {
		t.Fatal("Stop all is disabled while folders are active")
	}
	click(t, tt, "Stop all")
	waitText(t, tt, "Paused")
	waitFor(t, tt, "a disabled Stop all", stopOff)
	waitFor(t, tt, "both folders paused", func() bool {
		n := 0
		for _, text := range tt.Texts() {
			if text == "Paused" {
				n++
			}
		}
		return n == 2
	})
	waitFor(t, tt, "an enabled Resume all", func() bool { return !disabled() })
	click(t, tt, "Resume all")
	waitFor(t, tt, "no paused folder", func() bool { return disabled() && !stopOff() && !tt.HasExactText("Paused") })
	wantCalls(t, f, "setPaused m1 false", "setPaused m2 false")
}

func TestResumeAllReportsEveryFailure(t *testing.T) {
	f := newFake()
	f.mappings[0].Paused = true
	f.mappings = append(f.mappings, client.Mapping{ID: "m2", AccountID: "a1", Paused: true, Remote: davRoot + "/Music"})
	f.pauseErr = errors.New("disk full")
	tt := start(t, f)
	waitText(t, tt, "Music")
	click(t, tt, "Resume all")
	waitFor(t, tt, "the error", func() bool { return len(apptest.Dialogs()) == 1 })
	wantCalls(t, f, "setPaused m1 false", "setPaused m2 false")
	message := apptest.Dialogs()[0].Message.Message + apptest.Dialogs()[0].Message.Detail
	for _, part := range []string{"Docs: disk full", "Music: disk full"} {
		if !strings.Contains(message, part) {
			t.Errorf("%q is not in %q", part, message)
		}
	}
}

func TestBrowseDoubleClickAndSelect(t *testing.T) {
	f := newFake()
	f.folders = map[string][]string{".": {"a", "b"}, "a": {"Sub"}, "a/Sub": {}}
	tt := start(t, f)
	openBrowserDialog(t, tt)
	doubleClick := func(name string) {
		waitText(t, tt, name)
		box, _ := tt.Find(name)
		tt.ClickCount(box.Center(), 1)
		tt.ClickCount(box.Center(), 2)
	}
	selected := func(name string) bool {
		for _, a := range tt.AccessAll() {
			if a.Name == name && a.Selected {
				return true
			}
		}
		return false
	}

	// One click only selects, and the row says so.
	waitText(t, tt, "Select takes: the account root")
	click(t, tt, "b")
	waitText(t, tt, "Select takes: b")
	waitText(t, tt, "Remote: .")
	if !selected("b") || selected("a") {
		t.Fatal("b is not the selected row")
	}
	// A double click opens, and Select takes the selected folder.
	doubleClick("a")
	waitText(t, tt, "Remote: a")
	click(t, tt, "Sub")
	click(t, tt, "Select")
	waitText(t, tt, "a/Sub")
	if tt.HasExactText("Select") {
		t.Fatal("the browser is still open")
	}

	// With nothing selected, Select takes the current folder. Enter opens too.
	click(t, tt, "Browse…")
	waitText(t, tt, "Remote: a/Sub")
	click(t, tt, "Up")
	click(t, tt, "Up")
	waitText(t, tt, "Remote: .")
	click(t, tt, "a")
	tt.Key(0, mygoui.KeyEnter)
	waitText(t, tt, "Remote: a")
	waitText(t, tt, "Select takes: a")
	click(t, tt, "Select")
	waitFor(t, tt, "a closed browser", func() bool { return !tt.HasExactText("Select") })
	waitText(t, tt, "a")
}

func TestSyncFoldersSitInTheirAccount(t *testing.T) {
	f := newFake()
	f.accounts = append(f.accounts,
		client.Account{ID: "a2", Server: "https://cloud.example", Username: "bob", Alias: "Home"},
		client.Account{ID: "a3", Server: "https://cloud.example", Username: "cy", Alias: "Spare"})
	f.mappings = append(f.mappings, client.Mapping{ID: "m2", AccountID: "a2", Local: "/home/ann/Music", Remote: davRoot + "/Music"})
	tt := start(t, f)
	tt.Resize(1100, 1400)
	click(t, tt, "Settings")
	waitText(t, tt, "No sync folders yet.")
	waitText(t, tt, "Music")
	// From top to bottom: each folder is between its account and the next one.
	last := float32(0)
	for _, text := range []string{"Work", "Docs", "Home", "Music", "Spare", "No sync folders yet.", "Add account"} {
		box, ok := tt.Find(text)
		if !ok || box.Y <= last {
			t.Fatalf("%q is out of place at %v; shown %q", text, box.Y, tt.Texts())
		}
		last = box.Y
	}
}
