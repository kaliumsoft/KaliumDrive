package ui

import (
	"cmp"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// rulesForm is the open editor of exclusion rules: the global ones, or those of the folder f.
type rulesForm struct {
	f            *client.Mapping // nil for the global rules
	global       string
	text, failed *mygoui.Signal[string]
	inherited    *mygoui.Signal[bool]
}

func openRules(m *model, f *client.Mapping) {
	global, err := service.GlobalExclusions()
	if err != nil {
		mygo.Dialog.Error("Exclusions", err.Error())
		return
	}
	text := global
	if f != nil {
		text = strings.Join(f.Exclusions, "\n")
	}
	m.rules.Set(&rulesForm{f: f, global: global, text: mygoui.NewSignal(text), failed: mygoui.NewSignal(""), inherited: mygoui.NewSignal(false)})
}

func rulesDialog(m *model) {
	mygoui.DialogFor(m.rules, func(r *rulesForm, panel mygoui.Element) {
		muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		id, title, scope := "", "Global exclusions", "Applies to all sync folders. Starts with Nextcloud’s default patterns."
		if r.f != nil {
			id, title, scope = r.f.ID, "Folder exclusions", "These rules apply after global rules for "+r.f.Local
		}
		panel.Style(style.Width(520), style.Padding(16), style.Gap(8))
		mygoui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(16))
		mygoui.Text(scope).Style(muted)
		mygoui.Text("One rule per line. Use *.tmp anywhere or build/cache for a relative path. Prefix with ! to include, for example !keep.tmp. The last match wins.").Style(muted)
		if r.f != nil {
			mygoui.Collapsible("Inherited global rules", r.inherited, func() {
				mygoui.ScrollView().Style(style.Width(style.Fill), style.Height(100)).Children(func() {
					mygoui.Text(cmp.Or(r.global, "No global rules.")).Style(muted)
				})
			})
		}
		mygoui.TextArea(r.text).Label("Rules").Style(style.Width(style.Fill), style.Height(200))
		mygoui.Show(func() bool { return r.failed.Get() != "" }, func() {
			mygoui.Text(r.failed).Style(style.TextColor(style.Palette.Danger))
		})
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
			mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() { m.rules.Set(nil) })
			mygoui.PrimaryButton("Save exclusions").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
				if err := service.SaveExclusions(id, r.text.Get()); err != nil {
					r.failed.Set(err.Error())
					return
				}
				m.rules.Set(nil)
				mygoui.Current().Toast("Exclusions saved. Changes apply on the next sync.")
				m.reload()
			})
		})
	})
}
