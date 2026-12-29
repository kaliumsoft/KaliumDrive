package ui

import (
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

//go:embed tray_icon.png
var trayIcon []byte

// kaliumIcon is the kaliumdrive icon shown beside folders that have a sync connection.
var kaliumIcon func() mygoui.ImageSource = func() mygoui.ImageSource {
	src, err := mygoui.DecodeImage(trayIcon)
	if err != nil {
		return nil
	}
	return src
}

// connected reports whether folder f has an active sync connection to the server.
func connected(m *model, f client.Mapping) bool {
	state, _ := jobStatus(m, f)
	return state == "running" || state == "waiting" || state == "done"
}

func activityPanel(m *model) {
	mygoui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
		// Header: title and the controls that act on every folder.
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
			mygoui.Text("Sync").Style(style.FontWeight(style.Bold), style.FontSize(18), style.TextColor(style.Palette.Text))
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(6)).Children(func() {
				noneReady := func() bool {
					jobs := m.queue.Get().Jobs
					return !slices.ContainsFunc(m.mappings.Get(), func(f client.Mapping) bool {
						return f.Error == "" && !f.Paused && !slices.Contains([]string{"running", "waiting", "ignored", "missing"}, jobs[f.ID].State)
					})
				}
				all := mygoui.Button("Sync all now").Style(style.PaddingY(6), style.PaddingX(10))
				all.Disabled(noneReady).Tooltip(func() string {
					switch {
					case !noneReady():
						return ""
					case len(m.mappings.Get()) == 0:
						return "Add a sync folder in Settings first"
					}
					return "No folder is ready to sync"
				}).OnClick(func() {
					if _, err := service.SyncNow(); err != nil {
						mygo.Dialog.Error("Sync now", err.Error())
						return
					}
					mygoui.Current().Toast("Syncing all folders")
					m.reload()
				})
				stopAllButton(m)
				resumeAllButton(m)
			})
		})
		notSyncedWarning(m)
		mygoui.Show(func() bool { return len(m.queue.Get().Waiting)+syncing(m) > 0 }, func() {
			mygoui.Text(func() string {
				return fmt.Sprintf("%d active · %d waiting", syncing(m), len(m.queue.Get().Waiting))
			}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		mygoui.Show(func() bool { return len(m.mappings.Get()) == 0 }, func() {
			mygoui.Text(func() string {
				if len(m.accounts.Get()) == 0 {
					return "No sync folders yet. Add an account in Settings first."
				}
				return "No sync folders yet. Add one in Settings."
			}).Style(style.TextColor(style.Palette.TextMuted))
		}, func() {
			// One row per sync folder: the running ones first, then the waiting ones in their order.
			folders := func() []client.Mapping {
				accounts := m.accounts.Get()
				out := slices.Clone(m.mappings.Get())
				slices.SortStableFunc(out, func(a, b client.Mapping) int {
					return strings.Compare(folderName(accounts, a), folderName(accounts, b))
				})
				return out
			}
			mygoui.List(folders, func(f client.Mapping) string { return f.ID }, func(f client.Mapping, _ mygoui.ListRow) {
				mappingRow(m, f)
			}).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
		})
		// What the sync last said about no folder's progress: offline, a watcher, a move to the trash.
		mygoui.Show(func() bool { return m.queue.Get().Note != "" }, func() {
			// The word marks a failure for people who cannot tell the color.
			mygoui.DynamicOn(func() bool { return m.queue.Get().NoteBad }, func(bad bool) {
				color, mark := style.Palette.TextMuted, ""
				if bad {
					color, mark = style.Palette.Danger, "Error: "
				}
				mygoui.Text(func() string { return mark + m.queue.Get().Note }).Style(style.FontSize(11), style.TextColor(color))
			})
		})
	})
}

func syncing(m *model) int {
	n := 0
	for _, job := range m.queue.Get().Jobs {
		if job.State == "running" {
			n++
		}
	}
	return n
}

func stopAllButton(m *model) {
	why := func() string {
		fs := m.mappings.Get()
		if len(fs) > 0 && !slices.ContainsFunc(fs, func(f client.Mapping) bool { return !f.Paused }) {
			return "Every folder is already paused"
		}
		return ""
	}
	button := mygoui.Button("Stop all").Style(style.PaddingY(6), style.PaddingX(10))
	button.Disabled(func() bool { return why() != "" }).Tooltip(why).OnClick(func() {
		if err := service.StopSync(""); err != nil {
			mygo.Dialog.Error("Stop all", err.Error())
		} else {
			mygoui.Current().Toast("Stopped all syncs")
		}
		m.reload()
	})
}

func resumeAllButton(m *model) {
	busy := mygoui.NewSignal(false)
	why := func() string {
		switch {
		case busy.Get():
			return "Resuming…"
		case !slices.ContainsFunc(m.mappings.Get(), func(f client.Mapping) bool { return f.Paused }):
			return "No folder is paused"
		}
		return ""
	}
	button := mygoui.Button("Resume all").Style(style.PaddingY(6), style.PaddingX(10))
	button.Disabled(func() bool { return why() != "" }).Tooltip(why).OnClick(func() {
		svc, folders, accounts := service, m.mappings.Get(), m.accounts.Get()
		busy.Set(true)
		async(func() error {
			var errs []error
			for _, f := range folders {
				if !f.Paused {
					continue
				}
				if err := svc.SetPaused(f.ID, false); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", folderName(accounts, f), err))
				}
			}
			return errors.Join(errs...)
		}, func(err error) {
			busy.Set(false)
			if err != nil {
				mygo.Dialog.Error("Resume all", err.Error())
			}
			m.reload()
		})
	})
}

func mappingRow(m *model, f client.Mapping) {
	muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	row := mygoui.Column().Style(style.Width(style.Fill), style.Gap(4), style.PaddingY(8))
	// The same menu opens from the row's ... button (same level as the name, right aligned)
	// and from a right-click on the row.
	row.PopoverMenu(folderMenu(m, f))
	row.ContextMenu(folderMenu(m, f))
	row.Children(func() {
		// Name on the left, ... menu on the right, same level as the name.
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center)).Children(func() {
				if kaliumIcon != nil && connected(m, f) {
					mygoui.Image(kaliumIcon).Style(style.Width(16), style.Height(16))
				}
				mygoui.Text(func() string { return folderName(m.accounts.Get(), f) }).Style(style.FontWeight(style.Bold))
				mygoui.Show(func() bool { return stateWord(m, f) != "" }, func() {
					mygoui.Badge(func() string { return stateWord(m, f) })
				})
			})
			// A plain ... button (no arrow); a left click opens the menu,
			// as does a right-click on the row.
			mygoui.Button("⋮").Style(smallButton).Menu(folderMenu(m, f))
		})
		mygoui.Button(f.Local).Tooltip("Open in file manager").Style(style.FontSize(11), style.TextColor(style.Palette.Accent), style.BorderWidth(0), style.PaddingY(0), style.PaddingX(0), style.AlignSelf(style.Start)).OnClick(func() {
			if err := service.OpenLocalFolder(f.ID); err != nil {
				mygo.Dialog.Error("Open folder", err.Error())
			}
		})
		jobMessage(m, f, 11)
		mygoui.Show(func() bool { return m.queue.Get().Watchers[f.ID] != "" }, func() {
			mygoui.Text(func() string { return m.queue.Get().Watchers[f.ID] }).Style(muted).Tooltip(func() string {
				if m.queue.Get().Planned[f.ID] {
					return "The folder changed while it synced, so these changes may not be on the server yet."
				}
				return "Syncs run meanwhile. Until this ends, new local changes wait for the next sync."
			})
		})
		// A conflict with two versions and no queued choice waits for the user.
		waits := func() bool {
			pending := m.pending.Get()[f.ID]
			return slices.ContainsFunc(m.conflicts.Get(), func(c client.Conflict) bool {
				return c.MappingID == f.ID && !strings.HasPrefix(c.Reason, notSyncedPrefix) && pending[c.Path] == ""
			})
		}
		mygoui.Show(waits, func() {
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
				mygoui.Text("Waiting for your input").Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
				mygoui.Button("Open Conflicts to choose what to keep.").Style(smallButton).OnClick(m.showConflicts)
			})
		})
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Start), style.Wrap(true)).Children(func() {
			jobButton(m, f)
			// While it syncs or is paused, the button above already stops or resumes.
			mygoui.Show(func() bool {
				state, _ := jobStatus(m, f)
				return !slices.Contains([]string{"paused", "running", "waiting", "offline"}, state)
			}, func() {
				mygoui.Button("Pause").Tooltip("Nothing runs until you resume").Style(smallButton).OnClick(func() { setPaused(m, f, true) })
			})
			folderButtons(m, f)
			removeFolderButton(m, f)
		})
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	})
}

// stateWord is the badge of folder f, "" when there is nothing to say.
func stateWord(m *model, f client.Mapping) string {
	state, _ := jobStatus(m, f)
	switch state {
	case "error":
		return "Error"
	case "paused":
		return "Paused"
	case "waiting":
		return "Waiting"
	case "running":
		return "Syncing"
	case "missing":
		return "Needs your decision"
	case "offline":
		return "Retrying"
	case "checking":
		return "Checking"
	case "done":
		if m.queue.Get().Planned[f.ID] {
			return "Changes waiting"
		}
	}
	return ""
}

// brokenFolder is why the actions that need the sync history are off.
const brokenFolder = "Its sync history cannot be read. See the error text."

func setPaused(m *model, f client.Mapping, paused bool) {
	if err := service.SetPaused(f.ID, paused); err != nil {
		mygo.Dialog.Error("Sync folder", err.Error())
	}
	m.reload()
}

// jobStatus is the state of folder f and the text that goes with it. It follows the queue.
func jobStatus(m *model, f client.Mapping) (state, message string) {
	switch {
	case f.Error != "":
		return "error", f.Error
	case f.Paused:
		return "paused", "Nothing runs until you resume it."
	}
	q := m.queue.Get()
	job := q.Jobs[f.ID]
	if i := slices.Index(q.Waiting, f.ID); i >= 0 {
		return "waiting", fmt.Sprintf("Position %d of %d in the queue", i+1, len(q.Waiting))
	}
	if job.Message == "" {
		return job.State, "Not synced yet"
	}
	return job.State, job.Message
}

// jobMessage shows the progress of folder f. With several lines the first is a file path, which
// keeps its end when it is too long; the others are the transfer and the file count.
func jobMessage(m *model, f client.Mapping, size float32) {
	mygoui.DynamicOn(func() string {
		state, _ := jobStatus(m, f)
		return state
	}, func(state string) {
		line := style.Of(style.FontSize(size), style.TextColor(stateColor(state)))
		file := func() (string, string) {
			_, message := jobStatus(m, f)
			first, rest, several := strings.Cut(message, "\n")
			if !several {
				return "", message
			}
			return first, rest
		}
		mygoui.Show(func() bool { first, _ := file(); return first != "" }, func() {
			mygoui.Text(func() string { first, _ := file(); return first }).TruncateStart().Style(line, style.Width(style.Fill))
		})
		mygoui.Text(func() string { _, rest := file(); return rest }).Style(line)
	})
}

// jobButton is the one button of folder f that depends on its state.
func jobButton(m *model, f client.Mapping) {
	mygoui.DynamicOn(func() string {
		state, _ := jobStatus(m, f)
		return state
	}, func(state string) {
		syncNow := func() {
			if _, err := service.SyncFolder(f.ID); err != nil {
				mygo.Dialog.Error("Sync folder", err.Error())
			}
			m.reload()
		}
		switch state {
		case "paused":
			mygoui.Button("Resume").Style(smallButton).OnClick(func() { setPaused(m, f, false) })
		case "running", "waiting":
			mygoui.Button("Stop").Style(smallButton).OnClick(func() { setPaused(m, f, true) })
		case "offline":
			mygoui.Button("Retry now").Style(smallButton).OnClick(syncNow)
			mygoui.Button("Stop").Style(smallButton).OnClick(func() { setPaused(m, f, true) })
		case "missing":
			mygoui.Button("Review…").Style(smallButton).OnClick(func() { m.reviewing.Set(&f) })
		default:
			sync := mygoui.Button("Sync now").Style(smallButton)
			switch {
			case f.Error != "":
				sync.Disabled(true).Tooltip(brokenFolder)
			case state == "ignored":
				sync.Disabled(true).Tooltip("Ignored until restart")
			default:
				sync.OnClick(syncNow)
			}
		}
	})
}

// folderButtons are what both lists offer to change a sync folder.
func folderButtons(m *model, f client.Mapping) {
	busy := func() bool {
		state := m.queue.Get().Jobs[f.ID].State
		return state == "running" || state == "waiting"
	}
	broken := f.Error != ""
	why := func(other string) func() string {
		return func() string {
			if broken {
				return brokenFolder
			}
			return other
		}
	}
	_, _, known := serverPath(f)
	edit := mygoui.Button("Edit").Style(smallButton)
	edit.Disabled(func() bool { return broken || !known || busy() }).Tooltip(func() string {
		switch {
		case broken:
			return brokenFolder
		case !known:
			return "The address of this folder cannot be read"
		case busy():
			return "Can't edit while syncing. Stop the sync first."
		}
		return ""
	}).OnClick(func() { openMappingForm(m, f.AccountID, &f) })
	mygoui.Button("Choose folders").Style(smallButton).Disabled(broken).Tooltip(why("")).OnClick(func() { openFolderTree(m, f) })
	mygoui.Button(fmt.Sprintf("Exclusions (%d)", len(f.Exclusions))).Style(smallButton).Disabled(broken).
		Tooltip(why("Files and folders that never sync")).OnClick(func() { openRules(m, &f) })
}

func removeFolderButton(m *model, f client.Mapping) {
	lockWhile(mygoui.Button("Remove").Style(removeButton), m.removing, "A removal is running").OnClick(func() { removeMapping(m, f) })
}

// folderMenu builds the per-folder menu: stop/resume/retry/review/sync, pause, edit, choose
// folders, exclusions, remove. It feeds both the row's left menu button and its right-click
// context menu, so the same actions are available either way.
func folderMenu(m *model, f client.Mapping) func(*mygoui.Menu) {
	return func(menu *mygoui.Menu) {
		state, _ := jobStatus(m, f)
		jobState := m.queue.Get().Jobs[f.ID].State
		busy := jobState == "running" || jobState == "waiting"
		broken := f.Error != ""
		_, _, known := serverPath(f)
		syncNow := func() {
			if _, err := service.SyncFolder(f.ID); err != nil {
				mygo.Dialog.Error("Sync folder", err.Error())
			}
			m.reload()
		}
		switch state {
		case "paused":
			menu.Item("Resume").OnClick(func() { setPaused(m, f, false) })
		case "running", "waiting":
			menu.Item("Stop").OnClick(func() { setPaused(m, f, true) })
		case "offline":
			menu.Item("Retry now").OnClick(syncNow)
			menu.Item("Stop").OnClick(func() { setPaused(m, f, true) })
		case "missing":
			menu.Item("Review…").OnClick(func() { m.reviewing.Set(&f) })
		default:
			item := menu.Item("Sync now")
			switch {
			case broken:
				item.Disabled(true).Tooltip(brokenFolder)
			case state == "ignored":
				item.Disabled(true).Tooltip("Ignored until restart")
			default:
				item.OnClick(syncNow)
			}
		}
		if !slices.Contains([]string{"paused", "running", "waiting", "offline"}, state) {
			menu.Item("Pause").Tooltip("Nothing runs until you resume").OnClick(func() { setPaused(m, f, true) })
		}
		menu.Separator()
		editWhy := ""
		switch {
		case broken:
			editWhy = brokenFolder
		case !known:
			editWhy = "The address of this folder cannot be read"
		case busy:
			editWhy = "Can't edit while syncing. Stop the sync first."
		}
		menu.Item("Edit").Disabled(broken || !known || busy).Tooltip(editWhy).OnClick(func() { openMappingForm(m, f.AccountID, &f) })
		chooseWhy := ""
		if broken {
			chooseWhy = brokenFolder
		}
		menu.Item("Choose folders").Disabled(broken).Tooltip(chooseWhy).OnClick(func() { openFolderTree(m, f) })
		exclWhy := brokenFolder
		if !broken {
			exclWhy = "Files and folders that never sync"
		}
		menu.Item(fmt.Sprintf("Exclusions (%d)", len(f.Exclusions))).Disabled(broken).Tooltip(exclWhy).OnClick(func() { openRules(m, &f) })
		menu.Separator()
		menu.Item("Remove").Danger().Disabled(m.removing.Get()).OnClick(func() { removeMapping(m, f) })
	}
}

// missingDialog asks what to do about the missing files of m.reviewing.
// Removing from the server takes a second step.
func missingDialog(m *model) {
	mygoui.DialogFor(m.reviewing, func(f *client.Mapping, panel mygoui.Element) {
		confirm := mygoui.NewSignal(false)
		decide := func(action string) {
			if err := service.ResolveMissing(f.ID, action); err != nil {
				mygo.Dialog.Error("Local files are missing", err.Error())
				return
			}
			m.reviewing.Set(nil)
			m.reload()
		}
		panel.Style(style.Width(520), style.Padding(16), style.Gap(12))
		mygoui.Text("Local files are missing").Style(style.FontWeight(style.Bold), style.FontSize(16))
		mygoui.Text(func() string { return folderName(m.accounts.Get(), *f) })
		mygoui.Text(f.Local).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		row := func() mygoui.Element {
			return mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8))
		}
		mygoui.Show(confirm, func() {
			mygoui.Text("Remove previously synced files from the server? This may be permanent. New and changed server files will be kept.")
			// The two ends of the row: "Confirm removal" shares no area with the button that led
			// here, so a double click cannot confirm.
			row().Style(style.Width(style.Fill), style.Justify(style.SpaceBetween)).Children(func() {
				mygoui.Button("Confirm removal").Style(removeButton).OnClick(func() { decide("remove") })
				mygoui.Button("Go back").Style(smallButton).OnClick(func() { confirm.Set(false) })
			})
		}, func() {
			mygoui.Text("Previously synced files are missing locally but still exist on the server. Check that the local drive is connected.")
			row().Children(func() {
				mygoui.Button("Download again").Style(smallButton).OnClick(func() { decide("download") })
				mygoui.Button("Ignore until restart").Style(smallButton).OnClick(func() { decide("ignore") })
				mygoui.Button("Remove from server…").Style(removeButton).OnClick(func() { confirm.Set(true) })
			})
		})
	})
}

func removeMapping(m *model, f client.Mapping) {
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Title:              "Remove sync folder",
		Message:            "Remove the sync folder “" + folderName(m.accounts.Get(), f) + "” (" + f.Local + ")? Server files stay; the local folder can be moved to trash.",
		Buttons:            []string{"Cancel", "Keep local", "Trash local"},
		DestructiveButtons: []int{2},
	})
	if err != nil || answer.Button == 0 {
		return
	}
	trash := answer.Button == 2
	remove(m, "Remove sync folder", func() error { return service.RemoveMapping(f.ID, trash) })
}

// remove runs a removal in the background.
func remove(m *model, title string, work func() error) {
	m.removing.Set(true)
	async(work, func(err error) {
		m.removing.Set(false)
		if err != nil {
			mygo.Dialog.Error(title, err.Error())
		}
		m.reload()
	})
}

var removeButton = style.Of(
	style.PaddingY(4), style.PaddingX(8), style.FontSize(11),
	style.TextColor(style.Palette.Danger),
)

func stateColor(state string) style.Color {
	switch state {
	case "error":
		return style.Palette.Danger
	case "running", "syncing", "waiting", "offline":
		return style.Palette.Accent
	case "done", "idle":
		return style.Palette.Text
	default:
		return style.Palette.TextMuted
	}
}

var smallButton = style.Of(
	style.PaddingY(4), style.PaddingX(8),
	style.FontSize(11),
)
