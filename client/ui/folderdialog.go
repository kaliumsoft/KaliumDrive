package ui

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// mappingForm is the open dialog that adds a sync folder, or changes the one with id.
type mappingForm struct {
	id                        string
	account, remote, local    *mygoui.Signal[string]
	browsing, picking, saving *mygoui.Signal[bool]
}

// openMappingForm adds a sync folder to the account, or edits f.
func openMappingForm(m *model, accountID string, f *client.Mapping) {
	form := &mappingForm{
		account:  mygoui.NewSignal(accountID),
		remote:   mygoui.NewSignal(""),
		local:    mygoui.NewSignal(""),
		browsing: mygoui.NewSignal(false),
		picking:  mygoui.NewSignal(false),
		saving:   mygoui.NewSignal(false),
	}
	if f != nil {
		_, below, ok := serverPath(*f)
		if !ok {
			return // saving an empty path would move the folder to the account root
		}
		form.id = f.ID
		form.remote.Set(cmp.Or(below, "."))
		form.local.Set(f.Local)
	}
	m.form.Set(form)
}

func mappingDialog(m *model) {
	mygoui.DialogFor(m.form, func(form *mappingForm, panel mygoui.Element) {
		title, save := "Add sync folder", "Add"
		if form.id != "" {
			title, save = "Edit sync folder", "Save changes"
		}
		muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		label := func(text string) { mygoui.Text(text).Style(muted, style.FontWeight(style.Bold)) }
		panel.Style(style.Width(520), style.Padding(16), style.Gap(8))
		mygoui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(16))
		label("Account")
		mygoui.SelectNamed(form.account, func() []string {
			var ids []string
			for _, a := range m.accounts.Get() {
				ids = append(ids, a.ID)
			}
			return ids
		}, func(id string) string {
			for _, a := range m.accounts.Get() {
				if a.ID == id {
					return accountName(a)
				}
			}
			return id
		}).Label("Account")

		submit := func() {
			if form.saving.Get() {
				return
			}
			account, remote, local := form.account.Get(), form.remote.Get(), form.local.Get()
			form.saving.Set(true)
			async(func() error {
				if form.id == "" {
					return service.AddMapping(account, remote, local)
				}
				return service.EditMapping(form.id, account, remote, local)
			}, func(err error) {
				form.saving.Set(false)
				if err != nil {
					mygo.Dialog.Error(title, err.Error())
					return
				}
				if m.form.Get() == form {
					m.form.Set(nil)
				}
				mygoui.Current().Toast("Sync folder saved.")
				m.reload()
			})
		}
		label("Remote folder (relative to the account root)")
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center)).Children(func() {
			mygoui.TextInput(form.remote).OnSubmit(submit).Placeholder("Account root").Label("Remote folder").Style(style.Grow(1), style.Width(style.Fill))
			mygoui.Button("Browse…").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() { form.browsing.Set(true) })
		})
		mygoui.Text("Starts at the account’s user folder. Use . for its root.").Style(muted)
		label("Local folder")
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
			mygoui.TextInput(form.local).OnSubmit(submit).Placeholder("Choose a local folder").Label("Local folder").Style(style.Grow(1), style.Width(style.Fill))
			choose := mygoui.Button("Choose…").Style(style.PaddingY(6), style.PaddingX(10))
			lockWhile(choose, form.picking, "The folder chooser is open").OnClick(func() {
				current := form.local.Get()
				form.picking.Set(true)
				var err error
				async(func() (folder string) {
					folder, err = service.PickFolder(current)
					return folder
				}, func(folder string) {
					form.picking.Set(false)
					if err != nil {
						mygo.Dialog.Error("Choose folder", err.Error())
						return
					}
					if folder != "" {
						form.local.Set(folder)
					}
				})
			})
		})
		if form.id != "" {
			mygoui.Text("Changed folders pause with fresh sync history. Review before resuming.").Style(muted)
		}
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
			if i := slices.IndexFunc(m.mappings.Get(), func(f client.Mapping) bool { return f.ID == form.id }); i >= 0 {
				f := m.mappings.Get()[i]
				remove := mygoui.Button("Remove sync folder").Style(removeButton)
				lockWhile(remove, m.removing, "A removal is running").OnClick(func() { removeMapping(m, f) })
			}
			mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() { m.form.Set(nil) })
			button := mygoui.PrimaryButton(save).Style(style.PaddingY(6), style.PaddingX(10))
			lockWhile(button, form.saving, "Saving the sync folder…").OnClick(submit)
		})

		// Remote folder browser: single click selects, double click or Open navigates, Select confirms.
		mygoui.Dialog(form.browsing, func(panel mygoui.Element) {
			panel.Style(style.Width(460), style.Height(420), style.Padding(12), style.Gap(8))
			folderBrowser(form.account.Get(), form.remote.Get(), func(folder string) {
				form.remote.Set(folder)
				form.browsing.Set(false)
			}, func() { form.browsing.Set(false) })
		})
	})
}

// treeNode is a remote folder of the selection tree with what has been loaded below it.
type treeNode struct {
	client.FolderNode
	open, loaded, loading bool
	touched               bool                 // ticked or unticked here, itself or a folder above
	on                    *mygoui.Signal[bool] // Checked, for the check box
	children              []*treeNode
}

// folderTree is the open "Choose folders to sync" dialog.
type folderTree struct {
	f       client.Mapping
	root    treeNode
	version *mygoui.Signal[int] // counts the changes of the nodes
	failed  *mygoui.Signal[string]
	saving  *mygoui.Signal[bool]
}

func (t *folderTree) changed() { t.version.Set(t.version.Get() + 1) }

// load reads the folders below n, "" for the sync folder itself, and opens it.
func (t *folderTree) load(n *treeNode) {
	if n.loading {
		return
	}
	n.loading = true
	t.changed()
	svc, rel := service, n.Rel
	var err error
	async(func() (nodes []client.FolderNode) {
		nodes, err = svc.RemoteSubfolders(t.f.ID, rel)
		return nodes
	}, func(nodes []client.FolderNode) {
		n.loading = false
		if err != nil {
			t.failed.Set(err.Error())
		} else {
			n.loaded, n.open = true, true
			for _, node := range nodes {
				// The saved ticks of the server's answer are out of date below a tick not saved yet.
				if n.touched {
					node.Checked = n.Checked
				}
				n.children = append(n.children, &treeNode{FolderNode: node, on: mygoui.NewSignal(node.Checked), touched: n.touched})
			}
		}
		t.changed()
	})
}

// check also sets the loaded folders below n, shown or not.
func (n *treeNode) check(checked bool) {
	n.Checked, n.touched = checked, true
	if n.on != nil { // the sync folder itself has no check box
		n.on.Set(checked)
	}
	for _, child := range n.children {
		child.check(checked)
	}
}

// all lists the loaded nodes, also those under collapsed folders, so that collapsing loses nothing.
func (n *treeNode) all() []client.FolderNode {
	out := []client.FolderNode{}
	for _, child := range n.children {
		out = append(append(out, child.FolderNode), child.all()...)
	}
	return out
}

// treeRow stays equal while its folder changes, so that the row is kept, with the keyboard focus.
type treeRow struct {
	node  *treeNode
	depth int
}

func (n *treeNode) rows(depth int) []treeRow {
	var out []treeRow
	for _, c := range n.children {
		out = append(out, treeRow{c, depth})
		if c.open {
			out = append(out, c.rows(depth+1)...)
		}
	}
	return out
}

func openFolderTree(m *model, f client.Mapping) {
	t := &folderTree{
		f:       f,
		version: mygoui.NewSignal(0),
		failed:  mygoui.NewSignal(""),
		saving:  mygoui.NewSignal(false),
	}
	m.tree.Set(t)
	t.load(&t.root)
}

func folderTreeDialog(m *model) {
	mygoui.DialogFor(m.tree, func(t *folderTree, panel mygoui.Element) {
		muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		panel.Style(style.Width(560), style.Height(560), style.Padding(16), style.Gap(8))
		mygoui.Text("Choose folders to sync").Style(style.FontWeight(style.Bold), style.FontSize(16))
		mygoui.Text(t.f.Local).Style(muted)
		mygoui.Text("Ticked items sync. Unticked files and folders are skipped on both sides and keep their local copies. Only files in the top folder are listed; files in subfolders follow their folder’s tick.").Style(muted)
		loading := func() bool { t.version.Get(); return !t.root.loaded && t.root.loading }
		mygoui.Show(loading, func() { mygoui.Text("Loading…").Style(muted) })
		mygoui.Show(func() bool { t.version.Get(); return t.root.loaded && len(t.root.children) == 0 }, func() {
			mygoui.Text("No files or subfolders here. Nothing to choose.").Style(muted)
		})
		rows := func() []treeRow { t.version.Get(); return t.root.rows(0) }
		mygoui.List(rows, func(r treeRow) string { return r.node.Rel }, func(r treeRow, _ mygoui.ListRow) {
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center), style.PaddingY(2), style.PaddingLeft(float32(r.depth*20))).Children(func() {
				n := r.node
				if n.File {
					mygoui.Row().Style(style.Width(28))
				} else {
					open := func() bool { t.version.Get(); return n.open }
					arrow := mygoui.Button(func() string {
						if open() {
							return "▾"
						}
						return "▸"
					}).Label(func() string {
						if open() {
							return "Collapse " + n.Name
						}
						return "Expand " + n.Name
					}).Style(smallButton, style.Width(28))
					// Not disabled while it loads, which would move the focus: load ignores a second press.
					arrow.OnClick(func() {
						if n.loaded {
							n.open = !n.open
							t.changed()
							return
						}
						t.load(n)
					})
				}
				mygoui.Checkbox(n.on, n.Name).OnChange(func() {
					n.check(n.on.Get())
					t.changed()
				})
			})
		}).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
		mygoui.Show(func() bool { return t.failed.Get() != "" }, func() {
			mygoui.Text(t.failed).Style(style.TextColor(style.Palette.Danger))
		})
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
			mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).AutoFocus().OnClick(func() { m.tree.Set(nil) })
			off := func() bool { t.version.Get(); return t.saving.Get() || !t.root.loaded }
			save := mygoui.PrimaryButton("Save selection").Style(style.PaddingY(6), style.PaddingX(10))
			save.Disabled(off).Tooltip(func() string {
				switch {
				case t.saving.Get():
					return "Saving the selection…"
				case off():
					return "The folders are not loaded"
				}
				return ""
			}).OnClick(func() { saveSelection(m, t) })
		})
	})
}

func saveSelection(m *model, t *folderTree) {
	nodes := t.root.all()
	t.saving.Set(true)
	svc := service
	var err error
	async(func() (local []string) {
		local, err = svc.SaveFolderSelection(t.f.ID, nodes)
		return local
	}, func(local []string) {
		t.saving.Set(false)
		if err != nil {
			t.failed.Set(err.Error())
			return
		}
		m.tree.Set(nil)
		excluded := 0
		for _, n := range nodes {
			if !n.Checked {
				excluded++
			}
		}
		mygoui.Current().Toast(fmt.Sprintf("Saved for %s: %d selected, %d excluded. Applies on the next sync.", t.f.Local, len(nodes)-excluded, excluded))
		if len(local) > 0 {
			m.excluded.Set(&excludedAsk{
				f: t.f, rels: local,
				choice: mygoui.NewSignal("keep"),
				failed: mygoui.NewSignal(""),
				busy:   mygoui.NewSignal(false),
			})
		}
		m.reload()
	})
}

// excludedAsk asks once what to do with unselected folders that exist locally.
type excludedAsk struct {
	f              client.Mapping
	rels           []string
	choice, failed *mygoui.Signal[string]
	busy           *mygoui.Signal[bool]
}

func excludedDialog(m *model) {
	mygoui.DialogFor(m.excluded, func(ask *excludedAsk, panel mygoui.Element) {
		panel.Style(style.Width(520), style.Padding(16), style.Gap(8))
		mygoui.Text("Unselected folders still exist locally in " + ask.f.Local + ". Remove them?")
		mygoui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(160)).Children(func() {
			mygoui.Column().Children(func() {
				for _, rel := range ask.rels {
					mygoui.Text(rel)
				}
			})
		})
		mygoui.RadioGroup(func() {
			mygoui.Radio(ask.choice, "keep", "Keep local copies")
			mygoui.Radio(ask.choice, "trash", "Move local copies to trash")
		}).Label("Local copies")
		mygoui.Show(func() bool { return ask.failed.Get() != "" }, func() {
			mygoui.Text(ask.failed).Style(style.TextColor(style.Palette.Danger))
		})
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
			mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).AutoFocus().OnClick(func() { m.excluded.Set(nil) })
			apply := mygoui.Button("Apply choice").Style(style.PaddingY(6), style.PaddingX(10))
			lockWhile(apply, ask.busy, "Moving to trash…").OnClick(func() {
				if ask.choice.Get() != "trash" {
					m.excluded.Set(nil)
					mygoui.Current().Toast("Unselected local folders kept.")
					return
				}
				ask.busy.Set(true)
				svc := service
				async(func() error { return svc.TrashExcludedFolders(ask.f.ID, ask.rels) }, func(err error) {
					ask.busy.Set(false)
					if err != nil {
						ask.failed.Set(err.Error())
						return
					}
					m.excluded.Set(nil)
					mygoui.Current().Toast("Unselected local folders moved to trash.")
					m.reload()
				})
			})
		})
	})
}
