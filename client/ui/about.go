package ui

import (
	"cmp"
	"maps"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

func aboutPanel(m *model) {
	licenseOpen := mygoui.NewSignal(false)
	checking := mygoui.NewSignal(false)

	muted := style.Of(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
	mygoui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
		mygoui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(12)).Children(func() {
			mygoui.Text("About").Style(style.FontWeight(style.Bold), style.FontSize(18), style.TextColor(style.Palette.Text))
			mygoui.Text("KaliumDrive keeps folders on this device and on your servers in sync.").Style(muted)
			bi := service.BuildInfo()
			info := []string{
				"Version: " + bi.Version,
				"Commit:  " + bi.Commit,
				"Built (UTC): " + bi.Date,
				"MyGo:    " + bi.MyGo,
				"Go and platform: " + bi.Runtime,
				"License: GNU Affero General Public License v3.0 (AGPL-3.0). MyGo uses the MIT License.",
			}
			for _, line := range info {
				mygoui.Text(line).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
			mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8)).Children(func() {
				check := mygoui.Button("Check for updates").Style(style.PaddingY(6), style.PaddingX(10))
				lockWhile(check, checking, "Checking for updates…").OnClick(func() {
					checking.Set(true)
					async(func() struct{} { service.CheckForUpdate(); return struct{}{} }, func(struct{}) { checking.Set(false) })
				})
				mygoui.Button("License").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
					licenseOpen.Set(true)
				})
			})

			mygoui.Text("Only when you click, this asks GitHub for the list of released versions.").Style(muted)
			downloading := func() string { return m.queue.Get().Download }
			mygoui.Show(func() bool { return checking.Get() && downloading() == "" }, func() { mygoui.Text("Checking…").Style(muted) })
			mygoui.Show(func() bool { return downloading() != "" }, func() {
				mygoui.Text(func() string { return "Downloading and verifying " + downloading() + "…" }).Style(muted)
			})
			mygoui.Text("The licenses of the included libraries are in THIRD_PARTY_LICENSES.txt in the download.").Style(muted)

			mygoui.Text("Servers").Style(style.FontWeight(style.Bold), style.FontSize(14))
			mygoui.Text("What the server of each account says it runs. Asked when you open this tab.").Style(muted)
			serverVersions(m)

			// Scrollable license text: sized to its content, no empty space below.
			mygoui.Dialog(licenseOpen, func(panel mygoui.Element) {
				panel.Style(style.Padding(16), style.Gap(12))
				mygoui.Text("KaliumDrive license").Style(style.FontWeight(style.Bold), style.FontSize(16))
				mygoui.ScrollView().Style(style.Width(style.Fill), style.Height(300)).Children(func() {
					mygoui.Text(service.License()).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
				})
				mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End)).Children(func() {
					mygoui.Button("Close").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
						licenseOpen.Set(false)
					})
				})
			})
		})
	})
}

// serverVersions asks the servers of all accounts, each time the tab opens.
func serverVersions(m *model) {
	svc := service // the background work can outlive a test, which replaces service
	versions := mygoui.NewSignalFunc(map[string]client.ServerVersion(nil), maps.Equal[map[string]client.ServerVersion])
	failed := mygoui.NewSignal("")
	var err error
	async(func() (all []client.ServerVersion) {
		all, err = svc.ServerVersions()
		return all
	}, func(all []client.ServerVersion) {
		if err != nil {
			failed.Set("Error: " + err.Error())
			return
		}
		byID := map[string]client.ServerVersion{}
		for _, v := range all {
			byID[v.AccountID] = v
		}
		versions.Set(byID)
	})
	mygoui.Show(func() bool { return len(m.accounts.Get()) == 0 }, func() {
		mygoui.Text("No accounts yet. Add one in Settings.").Style(style.TextColor(style.Palette.TextMuted))
	})
	mygoui.Show(func() bool { return failed.Get() != "" }, func() {
		mygoui.Text(failed).Style(style.TextColor(style.Palette.Danger))
	})
	mygoui.For(m.accounts, func(a client.Account) string { return a.ID }, func(a client.Account) {
		mygoui.Column().Style(style.Gap(2)).Children(func() {
			mygoui.Text(accountName(a)).Style(style.FontWeight(style.Bold), style.FontSize(12))
			mygoui.Text(func() string {
				if failed.Get() != "" {
					return ""
				}
				all := versions.Get()
				if all == nil {
					return "Checking…"
				}
				v := all[a.ID] // none for an account added while the servers were asked
				return cmp.Or(v.Error, v.Version, "Checking…")
			}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
	})
}
