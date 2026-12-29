package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

func (f *fake) EditMapping(id, account, remote, local string) error {
	f.called("editMapping", id, account, remote, local)
	return nil
}
func (f *fake) RemoveMapping(id string, trash bool) error {
	f.called("removeMapping", id, fmt.Sprint(trash))
	return nil
}
func (f *fake) RemoteSubfolders(_, rel string) ([]client.FolderNode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.subfolders[rel]), nil
}
func (f *fake) SaveFolderSelection(_ string, nodes []client.FolderNode) ([]string, error) {
	f.called("saveFolderSelection")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = nodes
	return f.localExcluded, nil
}
func (f *fake) TrashExcludedFolders(id string, rels []string) error {
	f.called("trashExcluded", id, strings.Join(rels, ","))
	return nil
}
func (f *fake) GlobalExclusions() (string, error) { return f.rules, nil }
func (f *fake) SaveExclusions(id, text string) error {
	f.called("saveExclusions", fmt.Sprintf("%q %q", id, text))
	return nil
}
func (f *fake) SetCPULevel(level string) error {
	f.called("setCPULevel", level)
	f.set(func() { f.cpu = level })
	return nil
}
func (f *fake) SetTrayHide(on bool) error {
	f.called("setTrayHide", fmt.Sprint(on))
	f.set(func() { f.trayOff = !on })
	return nil
}
func (f *fake) MoveSync(id string, delta int) error {
	f.called("moveSync", id, fmt.Sprint(delta))
	return nil
}
func (f *fake) SyncFolder(id string) ([]client.SyncResult, error) {
	f.called("syncFolder", id)
	return nil, nil
}
func (f *fake) ShowLocalFile(file string) error {
	f.called("showLocalFile", file)
	return nil
}
func (f *fake) EditAccount(id, server, username, password, alias string) error {
	f.called("editAccount", id, server, username)
	return nil
}

// disabledWith reports whether the button name is off and says why.
func disabledWith(tt *mygoui.Tester, name, why string) bool {
	description, disabled, _ := describedAs(tt, name)
	return disabled && strings.Contains(description, why)
}

func TestEditSyncFolder(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	click(t, tt, "Settings")
	clickAfter(t, tt, "Sync folders", "Edit")
	waitText(t, tt, "Edit sync folder")
	click(t, tt, "Save changes")
	waitFor(t, tt, "the save", func() bool { return len(f.log()) == 1 })
	wantCalls(t, f, "editMapping m1 a1 Docs /home/ann/Docs")

	for button, want := range []string{"", "removeMapping m1 false", "removeMapping m1 true"} {
		clickAfter(t, tt, "Sync folders", "Edit")
		before := len(f.log())
		apptest.AnswerMessage(mygo.MessageResult{Button: button})
		click(t, tt, "Remove sync folder")
		if want != "" {
			waitFor(t, tt, want, func() bool { return slices.Contains(f.log(), want) })
		} else if len(f.log()) != before {
			t.Fatalf("Cancel removed: %q", f.log())
		}
		click(t, tt, "Cancel")
	}
}

func TestEditWaitsForTheSync(t *testing.T) {
	f := newFake()
	f.job("m1", "running", "docs/a.txt\nUploading\n1 of 2 files")
	tt := start(t, f)
	waitFor(t, tt, "a disabled Edit", func() bool { return rowDisabled(tt, "Docs", "Edit", "Stop the sync first") })
	for _, text := range []string{"Syncing", "docs/a.txt", "Uploading\n1 of 2 files", "1 active · 0 waiting"} {
		waitText(t, tt, text)
	}
}

// clickAfter clicks the first button name below the text above.
func clickAfter(t *testing.T, tt *mygoui.Tester, above, name string) {
	t.Helper()
	waitText(t, tt, above)
	top, _ := tt.Find(above)
	for _, a := range tt.AccessAll() {
		if a.Name == name && a.Bounds.Y > top.Y {
			tt.ClickAt(a.Bounds.Center())
			return
		}
	}
	t.Fatalf("no %q below %q", name, above)
}

// rowAction opens the sync folder row's menu with a right-click and clicks item.
// Per-folder actions now live only in that menu (left-click ... or right-click row).
// The menu closes itself once an item is chosen.
func rowAction(t *testing.T, tt *mygoui.Tester, folder, item string) {
	t.Helper()
	waitText(t, tt, folder)
	if err := tt.RightClick(folder); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, item)
	if err := tt.Click(item); err != nil {
		t.Fatal(err)
	}
}

// rowDisabled reports whether the menu item item of the folder row named folder is disabled
// with a tooltip containing why. No item is chosen, so the menu is closed afterwards.
func rowDisabled(tt *mygoui.Tester, folder, item, why string) bool {
	if err := tt.RightClick(folder); err != nil {
		return false
	}
	defer tt.Key(0, mygoui.KeyEscape)
	return disabledWith(tt, item, why)
}

// menuItem reports whether the folder row's menu offers item. No item is chosen.
func menuItem(tt *mygoui.Tester, folder, item string) bool {
	if err := tt.RightClick(folder); err != nil {
		return false
	}
	defer tt.Key(0, mygoui.KeyEscape)
	return tt.HasExactText(item)
}

func TestChooseFolders(t *testing.T) {
	for _, trash := range []bool{false, true} {
		t.Run(fmt.Sprint("trash ", trash), func(t *testing.T) {
			f := newFake()
			f.subfolders = map[string][]client.FolderNode{
				"":    {{Rel: "a", Name: "a", Checked: true}, {Rel: "b", Name: "b", Checked: true}, {Rel: "top.txt", Name: "top.txt", Checked: true, File: true}},
				"a":   {{Rel: "a/x", Name: "x", Checked: true}},
				"a/x": {},
			}
			f.localExcluded = []string{"a"}
			tt := start(t, f)
			rowAction(t, tt, "Docs", "Choose folders")
			click(t, tt, "Expand a")
			waitText(t, tt, "x")
			click(t, tt, "a") // unticks what is below too
			waitFor(t, tt, "x unticked", func() bool { return !checked(t, tt, "x") })
			click(t, tt, "Collapse a")
			click(t, tt, "Save selection")
			waitText(t, tt, "Apply choice")
			var got []string
			f.set(func() {
				for _, n := range f.saved {
					got = append(got, fmt.Sprint(n.Rel, " ", n.Checked))
				}
			})
			if want := []string{"a false", "a/x false", "b true", "top.txt true"}; !slices.Equal(got, want) {
				t.Fatalf("saved %q", got)
			}
			// Keep is chosen and Cancel has the focus.
			if info, _ := tt.AccessByRole(mygoui.RoleRadio, "Keep local copies"); !info.Checked {
				t.Fatal("Keep is not the default")
			}
			waitFor(t, tt, "Cancel focused", func() bool { return tt.Focused("Cancel") })
			if trash {
				click(t, tt, "Move local copies to trash")
			}
			click(t, tt, "Apply choice")
			waitFor(t, tt, "a closed question", func() bool { return !tt.HasExactText("Apply choice") })
			want := []string{"saveFolderSelection"}
			if trash {
				want = append(want, "trashExcluded m1 a")
			}
			wantCalls(t, f, want...)
		})
	}
}

func TestFolderSelectionKeyboardKeeps(t *testing.T) {
	f := newFake()
	f.subfolders = map[string][]client.FolderNode{"": {{Rel: "a", Name: "a"}}}
	f.localExcluded = []string{"a"}
	tt := start(t, f)
	rowAction(t, tt, "Docs", "Choose folders")
	click(t, tt, "Save selection")
	waitFor(t, tt, "Cancel focused", func() bool { return tt.HasExactText("Apply choice") && tt.Focused("Cancel") })
	tt.Key(0, mygoui.KeyEnter)
	waitFor(t, tt, "a closed question", func() bool { return !tt.HasExactText("Apply choice") })
	wantCalls(t, f, "saveFolderSelection")
}

func TestExclusionEditors(t *testing.T) {
	f := newFake()
	f.rules = "*.tmp"
	f.mappings[0].Exclusions = []string{"/build"}
	tt := start(t, f)
	rowAction(t, tt, "Docs", "Exclusions (1)")
	click(t, tt, "Inherited global rules")
	waitText(t, tt, "*.tmp")
	click(t, tt, "Save exclusions")
	click(t, tt, "Settings")
	click(t, tt, "Edit global exclusions")
	waitText(t, tt, "Applies to all sync folders. Starts with Nextcloud’s default patterns.")
	click(t, tt, "Save exclusions")
	wantCalls(t, f, `saveExclusions "m1" "/build"`, `saveExclusions "" "*.tmp"`)
}

func TestCPUAndTray(t *testing.T) {
	f := newFake()
	f.cpu = "normal"
	tt := start(t, f)
	click(t, tt, "Settings")
	waitText(t, tt, "Low (25%)")
	if info, _ := tt.AccessByRole(mygoui.RoleRadio, "Normal (50%)"); !info.Checked {
		t.Fatal("Normal is not chosen")
	}
	click(t, tt, "Low (25%)")
	const tray = "Minimize and close to system tray"
	if !checked(t, tt, tray) {
		t.Fatal("not ticked")
	}
	click(t, tt, tray)
	waitFor(t, tt, "unticked", func() bool { return !checked(t, tt, tray) })
	wantCalls(t, f, "setCPULevel low", "setTrayHide false")
	if d, _, _ := describedAs(tt, "Start KaliumDrive at sign-in"); !strings.Contains(d, "Starts in the system tray") {
		t.Fatalf("tooltip %q", d)
	}
}

func TestNoTraySaysSo(t *testing.T) {
	f := newFake()
	f.noTray = true
	tt := start(t, f)
	click(t, tt, "Settings")
	waitText(t, tt, "Startup and tray")
	if d, _, _ := describedAs(tt, "Minimize and close to system tray"); !strings.Contains(d, "No tray available") {
		t.Fatalf("tooltip %q", d)
	}
}

func TestChangedServerAsksFirst(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	click(t, tt, "Settings")
	click(t, tt, "Edit")
	click(t, tt, "Save")
	waitFor(t, tt, "the save", func() bool { return len(f.log()) == 1 })
	if len(apptest.Dialogs()) != 0 {
		t.Fatal("asked although nothing changed")
	}
	// A changed user name asks first, and Cancel saves nothing.
	for button, calls := range []int{1, 2} {
		click(t, tt, "Edit")
		waitText(t, tt, "Edit account")
		typeIn(t, tt, "User name")
		tt.Type("x")
		apptest.AnswerMessage(mygo.MessageResult{Button: button})
		click(t, tt, "Save")
		waitFor(t, tt, "the calls", func() bool { return len(f.log()) == calls })
		if button == 0 {
			click(t, tt, "Cancel")
		}
	}
	if len(apptest.Dialogs()) != 2 {
		t.Fatalf("dialogs %+v", apptest.Dialogs())
	}
}

func TestServerVersions(t *testing.T) {
	f := newFake()
	f.versions = []client.ServerVersion{{AccountID: "a1", Version: "Nextcloud 31"}}
	tt := start(t, f)
	click(t, tt, "About")
	waitText(t, tt, "Nextcloud 31")
	waitText(t, tt, "Work · ann @ https://cloud.example")
	wantCalls(t, f, "serverVersions")
}

func TestPauseMoveAndRetry(t *testing.T) {
	f := newFake()
	f.mappings = append(f.mappings, client.Mapping{ID: "m2", AccountID: "a1", Local: "/home/ann/Music", Remote: davRoot + "/Music"})
	f.waiting = []string{"m2", "m1"}
	tt := start(t, f)
	waitText(t, tt, "Position 1 of 2 in the queue")
	music, _ := tt.Find("Music")
	docs, _ := tt.Find("Docs")
	if docs.Y > music.Y {
		t.Fatal("the folders are not in alphabetical order")
	}
	click(t, tt, "Settings")
	// Docs is second in the queue: it can only move up, Music only down.
	clickAfter(t, tt, "Sync folders", "Move up")
	wantCalls(t, f, "moveSync m1 -1")
	f.set(func() { f.waiting = nil })
	f.job("m1", "offline", "Offline")
	f.job("m2", "running", "busy")
	click(t, tt, "Activity")
	rowAction(t, tt, "Docs", "Retry now")
	rowAction(t, tt, "Music", "Stop")
	waitFor(t, tt, "both calls", func() bool { return len(f.log()) == 3 })
	wantCalls(t, f, "moveSync m1 -1", "syncFolder m1", "setPaused m2 true")
}

func TestBrokenFolder(t *testing.T) {
	f := newFake()
	f.mappings[0].Error = "history unreadable"
	tt := start(t, f)
	waitText(t, tt, "history unreadable")
	for _, button := range []string{"Sync now", "Edit", "Choose folders", "Exclusions (0)"} {
		if !rowDisabled(tt, "Docs", button, "sync history cannot be read") {
			t.Errorf("%s is not disabled with a reason", button)
		}
	}
	if !tt.HasExactText("!") {
		t.Error("no mark on the tabs")
	}
}

func TestGroupDecision(t *testing.T) {
	for _, c := range []struct{ button, action string }{{"Keep local all", "keep-local"}, {"Keep remote all", "keep-remote"}, {"Keep both all", "keep-both"}} {
		f := newFake()
		f.conflicts = []client.Conflict{{MappingID: "m1", Path: "a", Reason: "both"}, {MappingID: "m1", Path: "b", Reason: "both"}, {MappingID: "m1", Path: "c", Reason: "both"}}
		f.pending = map[string]map[string]string{"m1": {"b": "keep-local"}}
		tt := start(t, f)
		click(t, tt, "Conflicts")
		click(t, tt, "Hide files")
		waitFor(t, tt, "hidden rows", func() bool { return !tt.HasExactText("a") })
		click(t, tt, "Show files")
		waitText(t, tt, "a")
		click(t, tt, c.button)
		want := "resolveConflicts m1 a,c " + c.action // not the queued one
		waitFor(t, tt, want, func() bool { return slices.Equal(f.log(), []string{want}) })
	}
}

func TestSearchShowsMoreAndLocalFiles(t *testing.T) {
	f := newFake()
	f.searches = [][]client.SearchHit{{{Name: "one.txt", Local: "/home/ann/Docs/one.txt"}}}
	tt := start(t, f)
	click(t, tt, "Search")
	waitFor(t, tt, "a usable field", func() bool {
		info, ok := tt.AccessByRole(mygoui.RoleButton, "Search")
		return ok && !info.Disabled
	})
	typeIn(t, tt, "Search")
	tt.Type("one")
	tt.Key(0, mygoui.KeyEnter)
	waitText(t, tt, "1 found")
	click(t, tt, "Local path: /home/ann/Docs/one.txt")
	wantCalls(t, f, "showLocalFile /home/ann/Docs/one.txt")
	// The results stay while another tab shows.
	click(t, tt, "Activity")
	click(t, tt, "Search")
	waitText(t, tt, "one.txt")
}

func TestSearchNeedsAnAccount(t *testing.T) {
	f := newFake()
	f.accounts = nil
	tt := start(t, f)
	click(t, tt, "Search")
	waitText(t, tt, "Search needs an account. Add one in Settings.")
	if b, ok := tt.AccessByRole(mygoui.RoleButton, "Search"); !ok || !b.Disabled || b.Description != "Add an account in Settings first" {
		t.Fatal("Search is not disabled with a reason")
	}
}

// The keyboard stays on a check box or arrow it used, so that the next key press reaches it.
func TestFolderTreeKeepsTheFocus(t *testing.T) {
	f := newFake()
	f.subfolders = map[string][]client.FolderNode{"": {{Rel: "a", Name: "a", Checked: true}}, "a": {{Rel: "a/x", Name: "x", Checked: true}}}
	tt := start(t, f)
	rowAction(t, tt, "Docs", "Choose folders")
	waitText(t, tt, "a")
	if err := tt.Focus("a"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{false, true} {
		tt.Key(0, mygoui.KeySpace)
		waitFor(t, tt, "the new state", func() bool { return checked(t, tt, "a") == want })
		if !tt.Focused("a") {
			t.Fatal("the check box lost the focus")
		}
	}
}

// background is the color of the window at its left edge, where nothing is drawn.
func background(tt *mygoui.Tester) string {
	tt.Advance(time.Second)
	r, g, b, _ := tt.Image().At(2, 500).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func TestThemeAndPalette(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	waitText(t, tt, "Docs")
	if got := background(tt); got != "#f6f8fa" {
		t.Fatalf("default %s", got)
	}
	tt.SetDark(true)
	if got := background(tt); got != "#0b1017" {
		t.Fatalf("system, dark desktop %s", got)
	}
	click(t, tt, "Settings")
	click(t, tt, "Light")
	if got := background(tt); got != "#f6f8fa" {
		t.Fatalf("light %s", got)
	}
	click(t, tt, "Kalium")
	if got := background(tt); got != "#efe4fc" {
		t.Fatalf("light kalium %s", got)
	}
	click(t, tt, "Dark")
	tt.SetDark(false)
	if got := background(tt); got != "#17122b" {
		t.Fatalf("dark kalium %s", got)
	}
	click(t, tt, "System")
	if got := background(tt); got != "#efe4fc" {
		t.Fatalf("system kalium %s", got)
	}
	wantCalls(t, f, "setTheme light", "setPalette kalium", "setTheme dark", "setTheme system")
}

func TestSavedAppearanceShowsAtStart(t *testing.T) {
	f := newFake()
	f.theme, f.palette = "dark", "kalium"
	tt := start(t, f)
	waitText(t, tt, "Docs")
	if got := background(tt); got != "#17122b" {
		t.Fatalf("%s", got)
	}
}

func TestSyncNoteAndDownload(t *testing.T) {
	f := newFake()
	tt := start(t, f)
	f.set(func() { f.note = "Offline; changes will reconcile after reconnect" })
	waitText(t, tt, "Offline; changes will reconcile after reconnect")
	f.set(func() { f.note, f.noteBad = "Local watcher stopped", true })
	waitText(t, tt, "Error: Local watcher stopped")
	f.set(func() { f.download = "v9.0.0" })
	click(t, tt, "About")
	waitText(t, tt, "Downloading and verifying v9.0.0…")
}

// Below a tick not saved yet, folders loaded afterwards follow it, not the saved rules.
func TestUntickedFolderStaysUntickedWhenExpanded(t *testing.T) {
	f := newFake()
	f.subfolders = map[string][]client.FolderNode{
		"":      {{Rel: "a", Name: "a", Checked: true}},
		"a":     {{Rel: "a/x", Name: "x", Checked: true}},
		"a/x":   {{Rel: "a/x/y", Name: "y", Checked: true}},
		"a/x/y": {},
	}
	tt := start(t, f)
	rowAction(t, tt, "Docs", "Choose folders")
	click(t, tt, "a")
	click(t, tt, "Expand a")
	click(t, tt, "Expand x")
	waitText(t, tt, "y")
	if checked(t, tt, "x") || checked(t, tt, "y") {
		t.Fatal("ticked below an unticked folder")
	}
	click(t, tt, "Save selection")
	waitFor(t, tt, "the save", func() bool { return slices.Contains(f.log(), "saveFolderSelection") })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.saved) != 3 || slices.ContainsFunc(f.saved, func(n client.FolderNode) bool { return n.Checked }) {
		t.Fatalf("saved %+v", f.saved)
	}
}
