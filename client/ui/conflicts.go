package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// notSyncedPrefix starts the reason of a path that could not be synced, as client writes it. Such
// a path has no two versions to choose from: it can only be acknowledged.
const notSyncedPrefix = "not synced: "

const acknowledgeHint = "Hide this message until the error changes. The next sync tries them again."

var choices = []struct{ action, label, hint string }{
	{"keep-local", "Keep local", "Upload the local file over the server copy. If the local file is gone, delete the server copy."},
	{"keep-remote", "Keep remote", "Move the local file to the trash and download the server copy. If the server file is gone, only the local file moves."},
	{"keep-both", "Keep both", "Keep the local file as a copy and download the server version."},
}

// conflictItem is one row of the list: the heading of a group (path is empty) or one of its paths.
type conflictItem struct {
	mappingID, reason, path string
	chosen                  string // the queued action of the path
	count, queued           int    // of the group, on its heading
}

// conflictItems groups the conflicts by sync folder and reason, a heading before each group.
func conflictItems(cs []client.Conflict, pending map[string]map[string]string) []conflictItem {
	type key struct{ mappingID, reason string }
	groups := map[key][]conflictItem{}
	var order []key
	for _, c := range cs {
		k := key{c.MappingID, c.Reason}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		item := conflictItem{mappingID: c.MappingID, reason: c.Reason, path: c.Path}
		if !strings.HasPrefix(c.Reason, notSyncedPrefix) {
			item.chosen = pending[c.MappingID][c.Path]
		}
		groups[k] = append(groups[k], item)
	}
	items := make([]conflictItem, 0, len(cs)+len(order))
	for _, k := range order {
		head := conflictItem{mappingID: k.mappingID, reason: k.reason, count: len(groups[k])}
		for _, item := range groups[k] {
			if item.chosen != "" {
				head.queued++
			}
		}
		items = append(append(items, head), groups[k]...)
	}
	return items
}

// conflictCounts says how many paths are not synced, and how many entries no decision is queued for.
func (m *model) conflictCounts() (notSynced, open int) {
	pending := m.pending.Get()
	for _, c := range m.conflicts.Get() {
		if strings.HasPrefix(c.Reason, notSyncedPrefix) {
			notSynced++
			open++
		} else if pending[c.MappingID][c.Path] == "" {
			open++
		}
	}
	return notSynced, open
}

// notSyncedWarning is the line that leads to the Conflicts tab while paths are not synced.
func notSyncedWarning(m *model) {
	count := func() int { n, _ := m.conflictCounts(); return n }
	mygoui.Show(func() bool { return count() > 0 }, func() {
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
			mygoui.Text(func() string { return plural(count(), "path") + " not synced" }).Style(style.TextColor(style.Palette.Danger))
			mygoui.Button("Show").Style(smallButton).OnClick(m.showConflicts)
		})
	})
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func conflictsPanel(m *model) {
	folded := mygoui.NewSignalFunc(map[string]bool{}, equal[map[string]bool]) // the groups whose files are hidden
	mygoui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
		mygoui.Text("Conflicts").Style(style.FontWeight(style.Bold), style.FontSize(18), style.TextColor(style.Palette.Text))
		mygoui.Show(func() bool { return len(m.conflicts.Get()) == 0 }, func() {
			mygoui.Text("No conflicts. Nothing to decide.").Style(style.TextColor(style.Palette.TextMuted))
		}, func() {
			choosable := func() bool {
				return slices.ContainsFunc(m.conflicts.Get(), func(c client.Conflict) bool { return !strings.HasPrefix(c.Reason, notSyncedPrefix) })
			}
			mygoui.Show(choosable, func() {
				mygoui.Text("Files needing review stay in place on both sides. A choice applies at the next sync.").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				for _, c := range choices {
					mygoui.Text(c.label+": "+c.hint).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				}
			})
			// The list makes only the rows in view, so thousands of paths stay quick.
			items := func() []conflictItem {
				hidden := folded.Get()
				return slices.DeleteFunc(conflictItems(m.conflicts.Get(), m.pending.Get()), func(i conflictItem) bool {
					return i.path != "" && hidden[i.group()]
				})
			}
			mygoui.List(items, func(i conflictItem) string { return i.mappingID + "\x00" + i.reason + "\x00" + i.path },
				func(i conflictItem, _ mygoui.ListRow) {
					if i.path == "" {
						conflictHeading(m, i, folded)
					} else {
						conflictRow(m, i)
					}
				}).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
		})
	})
}

func (i conflictItem) group() string { return i.mappingID + "\x00" + i.reason }

// groupPaths are the paths of the group of i that no decision is queued for. It reads all of
// them, not only the rows in view.
func groupPaths(m *model, i conflictItem) []string {
	notSynced := strings.HasPrefix(i.reason, notSyncedPrefix)
	pending := m.pending.Get()[i.mappingID]
	var paths []string
	for _, c := range m.conflicts.Get() {
		if c.MappingID == i.mappingID && c.Reason == i.reason && (notSynced || pending[c.Path] == "") {
			paths = append(paths, c.Path)
		}
	}
	return paths
}

// decide queues a choice. It runs in the background: a group can hold thousands of paths.
func decide(m *model, mappingID string, paths []string, action string) {
	m.acknowledging.Set(true)
	async(func() error { return service.ResolveConflicts(mappingID, paths, action) }, func(err error) {
		m.acknowledging.Set(false)
		if err != nil {
			mygo.Dialog.Error("Resolve conflict", err.Error())
		} else {
			mygoui.Current().Toast("Conflict decision queued")
		}
		m.reload()
	})
}

func conflictHeading(m *model, i conflictItem, folded *mygoui.Signal[map[string]bool]) {
	notSynced := strings.HasPrefix(i.reason, notSyncedPrefix)
	mygoui.Column().Style(style.Width(style.Fill), style.Gap(4), style.PaddingY(8)).Children(func() {
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		mygoui.Text(func() string {
			for _, f := range m.mappings.Get() {
				if f.ID == i.mappingID {
					return folderName(m.accounts.Get(), f)
				}
			}
			return i.mappingID
		}).Style(style.FontWeight(style.Bold), style.FontSize(14))
		badge, color := "Not synced", style.Palette.Warning
		switch {
		case notSynced:
		case i.queued < i.count:
			badge = "Waiting for your input"
		default:
			badge, color = "Queued, applied at next sync", style.Palette.TextMuted
		}
		mygoui.Text(badge).Style(style.FontSize(11), style.TextColor(color))
		mygoui.Text(i.reason).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			count := plural(i.count, "conflict")
			if notSynced {
				count = plural(i.count, "path")
			} else if i.queued > 0 {
				count += fmt.Sprintf(", %d queued", i.queued)
			}
			mygoui.Text(count).Style(style.FontSize(12))
			mygoui.Button(func() string {
				if folded.Get()[i.group()] {
					return "Show files"
				}
				return "Hide files"
			}).Style(smallButton).OnClick(func() {
				next := maps.Clone(folded.Get())
				next[i.group()] = !next[i.group()]
				folded.Set(next)
			})
			if notSynced {
				button := mygoui.Button("Acknowledge all").Style(smallButton)
				button.Disabled(m.acknowledging).Tooltip(acknowledgeHint).OnClick(func() {
					acknowledge(m, i.mappingID, groupPaths(m, i), i.reason)
				})
				return
			}
			// The bulk buttons leave queued rows alone, so they cannot replace a choice already made.
			none := i.queued == i.count
			for _, c := range choices {
				button := mygoui.Button(c.label + " all").Style(smallButton)
				hint := c.hint
				if none {
					hint = "Already queued, applied at the next sync. " + hint
				}
				button.Disabled(func() bool { return none || m.acknowledging.Get() }).Tooltip(hint).OnClick(func() {
					decide(m, i.mappingID, groupPaths(m, i), c.action)
				})
			}
		})
		if notSynced {
			mygoui.Text("Nothing to choose here. Fix the cause, or exclude the path. The next sync tries again.").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		} else if i.queued < i.count {
			mygoui.Text("Choose what to keep for each file below. Nothing changes until you choose.").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		}
	})
}

// acknowledge runs in the background: a group can hold thousands of paths.
func acknowledge(m *model, mappingID string, paths []string, reason string) {
	m.acknowledging.Set(true)
	async(func() error { return service.AcknowledgeProblems(mappingID, paths, reason) }, func(err error) {
		m.acknowledging.Set(false)
		if err != nil {
			mygo.Dialog.Error("Acknowledge", err.Error())
		}
		m.reload()
	})
}

func conflictRow(m *model, i conflictItem) {
	mygoui.Row().Style(style.Width(style.Fill), style.Direction(style.Horizontal), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8), style.PaddingY(4), style.PaddingRight(12)).Children(func() {
		mygoui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
			mygoui.Text(i.path)
			for _, c := range choices {
				if c.action == i.chosen {
					mygoui.Text("Queued: "+c.label+", applied at the next sync").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				}
			}
		})
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if strings.HasPrefix(i.reason, notSyncedPrefix) {
				button := mygoui.Button("Acknowledge").Style(smallButton)
				button.Disabled(m.acknowledging).Tooltip(acknowledgeHint).OnClick(func() { acknowledge(m, i.mappingID, []string{i.path}, i.reason) })
				return
			}
			for _, c := range choices {
				button := mygoui.Button(c.label).Style(smallButton)
				if i.chosen != "" {
					button.Disabled(true).Tooltip("Already queued, applied at the next sync")
					continue
				}
				button.Tooltip(c.hint).OnClick(func() {
					if err := service.ResolveConflicts(i.mappingID, []string{i.path}, c.action); err != nil {
						mygo.Dialog.Error("Resolve conflict", err.Error())
						return
					}
					mygoui.Current().Toast("Conflict decision queued")
					m.reload()
				})
			}
		})
	})
}
