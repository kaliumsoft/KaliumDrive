package ui

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

func settingsPanel(m *model) {
	addOpen := mygoui.NewSignal(false)
	editOpen := mygoui.NewSignal(false)
	editing := mygoui.NewSignal("")

	serverSig := mygoui.NewSignal("")
	usernameSig := mygoui.NewSignal("")
	passwordSig := mygoui.NewSignal("")
	aliasSig := mygoui.NewSignal("")
	showPassword := mygoui.NewSignal(false) // a new account asks for them only on request
	proxyTypeSig := mygoui.NewSignal("none")
	proxyHostSig := mygoui.NewSignal("")
	proxyPortSig := mygoui.NewSignal("8080")
	proxyUserSig := mygoui.NewSignal("")
	proxyPasswordSig := mygoui.NewSignal("")
	proxyNeedsAuthSig := mygoui.NewSignal(false)
	saving := mygoui.NewSignal(false)
	signingIn := mygoui.NewSignal(false)
	form, signIns := 0, 0 // count the openings of the account dialogs and the browser sign-ins
	var oldServer, oldUsername string

	openForm := func(open *mygoui.Signal[bool], id, server, username, alias string) {
		form++
		editing.Set(id)
		serverSig.Set(server)
		usernameSig.Set(username)
		aliasSig.Set(alias)
		passwordSig.Set("")
		oldServer, oldUsername = server, username
		showPassword.Set(id != "")
		if id != "" {
			proxyType, proxyHost, proxyPort, proxyUser, proxyPassword, proxyNeedsAuth, err := service.AccountProxySettings(id)
			if err == nil {
				proxyTypeSig.Set(proxyType)
				proxyHostSig.Set(proxyHost)
				proxyPortSig.Set(strconv.Itoa(proxyPort))
				proxyUserSig.Set(proxyUser)
				proxyPasswordSig.Set(proxyPassword)
				proxyNeedsAuthSig.Set(proxyNeedsAuth)
			}
		} else {
			proxyTypeSig.Set("none")
			proxyHostSig.Set("")
			proxyPortSig.Set("8080")
			proxyUserSig.Set("")
			proxyPasswordSig.Set("")
			proxyNeedsAuthSig.Set(false)
		}
		open.Set(true)
	}
	saveAccount := func(title string, open *mygoui.Signal[bool]) {
		if saving.Get() || signingIn.Get() {
			return
		}
		id, server, username, password, alias := editing.Get(), serverSig.Get(), usernameSig.Get(), passwordSig.Get(), aliasSig.Get()
		if id != "" && (server != oldServer || username != oldUsername) {
			answer, err := mygo.Dialog.Message(mygo.MessageOptions{
				Title:   title,
				Message: "Changing server or username pauses linked folders and resets sync history. Review destinations before resuming. Continue?",
				Buttons: []string{"Cancel", "Continue"},
			})
			if err != nil || answer.Button != 1 {
				return
			}
		}
		mine := form
		saving.Set(true)
		async(func() error {
			if id == "" {
				return service.AddAccount(server, username, password, alias)
			}
			return service.EditAccount(id, server, username, password, alias)
		}, func(err error) {
			saving.Set(false)
			if err != nil {
				mygo.Dialog.Error(title, err.Error())
				return
			}
			if mine == form {
				open.Set(false)
			}
			// Save proxy settings for the account.
			if id != "" {
				proxyPort := 8080
				if p, err := strconv.Atoi(proxyPortSig.Get()); err == nil {
					proxyPort = p
				}
				if err := service.SetAccountProxySettings(
					id,
					proxyTypeSig.Get(),
					proxyHostSig.Get(),
					proxyPort,
					proxyUserSig.Get(),
					proxyPasswordSig.Get(),
					proxyNeedsAuthSig.Get(),
				); err != nil {
					mygo.Dialog.Error(title, "Account saved, but proxy settings failed: "+err.Error())
					return
				}
			}
			// Start push notifications for the account (best effort).
			if id != "" {
				go func() {
					_ = service.StartPush(id)
				}()
			}
			mygoui.Current().Toast("Account saved.")
			m.reload()
		})
	}
	signIn := func(open *mygoui.Signal[bool]) {
		if signingIn.Get() || saving.Get() {
			return
		}
		if serverSig.Get() == "" {
			mygo.Dialog.Error("Sign in", "Enter the server first")
			return
		}
		id, server, alias := editing.Get(), serverSig.Get(), aliasSig.Get()
		signIns++
		mine, opened := signIns, form
		signingIn.Set(true)
		async(func() error { return service.SignIn(id, server, alias) }, func(err error) {
			current := mine == signIns
			if current {
				signingIn.Set(false)
			}
			// A cancelled sign-in is quiet, unless it left a password on the server to revoke.
			if err != nil && (current || strings.Contains(err.Error(), "the server issued an app password that was not saved")) {
				mygo.Dialog.Error("Sign in", err.Error())
			}
			if err == nil {
				if opened == form {
					open.Set(false)
				}
				mygoui.Current().Toast("Account saved.")
				m.reload()
			}
		})
	}
	cancelSignIn := func() {
		if signingIn.Get() {
			signIns++
			signingIn.Set(false)
			service.SignInCancel()
		}
	}
	// Closing a dialog, however it happens, ends the browser sign-in.
	for _, open := range []*mygoui.Signal[bool]{addOpen, editOpen} {
		mygoui.Watch(open.Get, func(open, _ bool) {
			if !open {
				cancelSignIn()
			}
		})
	}

	accountDialog := func(open *mygoui.Signal[bool], title, save string) {
		mygoui.Dialog(open, func(panel mygoui.Element) {
			panel.Style(style.Width(520), style.Padding(16), style.Gap(8))
			mygoui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(16))
			accountForm(serverSig, usernameSig, passwordSig, aliasSig, showPassword, editing.Peek() != "", func() {
				if showPassword.Get() {
					saveAccount(title, open)
				} else {
					signIn(open)
				}
			})
			muted := style.Of(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
			mygoui.Text("The password is stored in your system vault, or in a permissions-restricted config file when no vault is available. HTTP sends credentials and files without encryption.").Style(muted)

			mygoui.Text("Proxy").Style(style.FontWeight(style.Bold), style.FontSize(14), style.TextColor(style.Palette.TextMuted))
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12), style.Align(style.Center)).Children(func() {
				mygoui.Text("Proxy type")
				mygoui.RadioGroup(func() {
					mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12)).Children(func() {
						for _, c := range [][2]string{
							{"none", "No proxy"},
							{"system", "System proxy"},
							{"http", "HTTP proxy"},
							{"socks5", "SOCKS5 proxy"},
						} {
							mygoui.Radio(proxyTypeSig, c[0], c[1])
						}
					})
				}).Label("Proxy type")
			})
			manual := func() bool { return proxyTypeSig.Get() == "http" || proxyTypeSig.Get() == "socks5" }
			mygoui.Show(manual, func() {
				mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12), style.Align(style.Center)).Children(func() {
					mygoui.Text("Host")
					mygoui.TextInput(proxyHostSig).Placeholder("proxy.example.org").Style(style.Width(200))
					mygoui.Text("Port")
					mygoui.TextInput(proxyPortSig).Placeholder("8080").Style(style.Width(60))
				})
				mygoui.Checkbox(proxyNeedsAuthSig, "Authentication required")
				mygoui.Show(proxyNeedsAuthSig, func() {
					mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12), style.Align(style.Center)).Children(func() {
						mygoui.Text("User name")
						mygoui.TextInput(proxyUserSig).Style(style.Width(150))
						mygoui.Text("Password")
						mygoui.TextInput(proxyPasswordSig).Password(true).Style(style.Width(150))
					})
				})
			})
			mygoui.Show(signingIn, func() {
				mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
					mygoui.Text("Waiting for the browser…").Style(style.TextColor(style.Palette.TextMuted))
					mygoui.Button("Cancel sign-in").Style(smallButton).OnClick(func() {
						cancelSignIn()
						mygoui.Current().Toast("Sign-in canceled.")
					})
				})
			})
			waiting := func() bool { return signingIn.Get() || saving.Get() }
			why := func() string {
				switch {
				case signingIn.Get():
					return "Waiting for the browser sign-in to finish"
				case saving.Get():
					return "Saving the account…"
				}
				return ""
			}
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
				mygoui.Show(func() bool { return !showPassword.Get() }, func() {
					mygoui.Button("Use an app password instead").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() { showPassword.Set(true) })
				})
				mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() { open.Set(false) })
				browser := mygoui.Button("Sign in with browser").Style(style.PaddingY(6), style.PaddingX(10))
				browser.Disabled(waiting).Tooltip(why).OnClick(func() { signIn(open) })
				mygoui.Show(showPassword, func() {
					button := mygoui.PrimaryButton(save).Style(style.PaddingY(6), style.PaddingX(10))
					button.Disabled(waiting).Tooltip(why).OnClick(func() { saveAccount(title, open) })
				})
			})
		})
	}

	muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	heading := func(text string) {
		mygoui.Text(text).Style(style.FontWeight(style.Bold), style.FontSize(14), style.TextColor(style.Palette.TextMuted))
	}
	mygoui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
		mygoui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(12), style.Align(style.Start)).Children(func() {
			mygoui.Text("Settings").Style(style.FontWeight(style.Bold), style.FontSize(18), style.TextColor(style.Palette.Text))
			mygoui.Text("Add an account, then choose folders to sync. Changes apply on the next sync.").Style(muted)
			notSyncedWarning(m)

			heading("Accounts and sync folders")
			mygoui.Column().Style(style.Width(style.Fill)).Children(func() {
				mygoui.Show(func() bool { return len(m.accounts.Get()) == 0 }, func() {
					mygoui.Text("No accounts yet. Use “Add account” to connect a server, then add a sync folder.").Style(muted)
				})
				mygoui.For(m.accounts, func(a client.Account) string { return a.ID }, func(a client.Account) {
					accountBlock(m, a, func() {
						openForm(editOpen, a.ID, a.Server, a.Username, a.Alias)
					}, func() { openMappingForm(m, a.ID, nil) })
				})
			})
			mygoui.Button("Add account").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
				openForm(addOpen, "", "", "", "")
			})

			heading("Sync options")
			parallelCheckbox()
			cpuChoice()
			mygoui.Text("Global exclusions are name rules for files that never sync, in any folder.").Style(muted)
			mygoui.Button("Edit global exclusions").Style(smallButton).OnClick(func() { openRules(m, nil) })

			heading("Appearance")
			appearanceChoices(m)

			heading("Startup and tray")
			startLogin := mygoui.NewSignal(service.StartAtLogin()) // the system keeps the value
			// OnClick replaces the flip of the check box: show what the system says afterwards.
			box := mygoui.Checkbox(startLogin, "Start KaliumDrive at sign-in")
			box.Tooltip("Starts in the system tray when Minimize and close to system tray is on").OnClick(func() {
				if err := service.SetStartAtLogin(!startLogin.Get()); err != nil {
					mygo.Dialog.Error("Start at sign-in", err.Error())
				}
				startLogin.Set(service.StartAtLogin())
			})
			trayHideCheckbox()
			fileManagerCheckbox()
			sslCertificatePanel(m)

			accountDialog(addOpen, "Add account", "Add")
			accountDialog(editOpen, "Edit account", "Save")
		})
	})
}

// cpuChoice limits how much of one processor core the sync uses.
func cpuChoice() {
	level := mygoui.NewSignal(service.Queue().CPULevel)
	mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12), style.Align(style.Center)).Children(func() {
		mygoui.Text("CPU use")
		mygoui.RadioGroup(func() {
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12)).Children(func() {
				for _, c := range [][2]string{{"low", "Low (25%)"}, {"normal", "Normal (50%)"}, {"high", "High (80%)"}} {
					mygoui.Radio(level, c[0], c[1]).OnChange(func() {
						if err := service.SetCPULevel(level.Get()); err != nil {
							mygo.Dialog.Error("CPU use", err.Error())
							level.Set(service.Queue().CPULevel)
						}
					})
				}
			})
		}).Label("CPU use")
	})
}

// trayHideCheckbox chooses whether closing or minimizing the window keeps the app in the tray.
func trayHideCheckbox() {
	enabled, err := service.TrayHideEnabled()
	on := mygoui.NewSignal(enabled)
	why := "Closing or minimizing the window keeps KaliumDrive running in the system tray"
	if !service.TrayAvailable() {
		why = "No tray available: closing or minimizing does not hide the window"
	}
	if err != nil {
		why = "The setting cannot be read: " + err.Error()
	}
	box := mygoui.Checkbox(on, "Minimize and close to system tray")
	box.Disabled(err != nil).Tooltip(why).OnClick(func() {
		want := !on.Get()
		if err := service.SetTrayHide(want); err != nil {
			mygo.Dialog.Error("System tray", err.Error())
			return
		}
		on.Set(want)
	})
}

// sslCertificatePanel shows TLS certificates that await user approval, per account.
func sslCertificatePanel(m *model) {
	muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	heading := func(text string) {
		mygoui.Text(text).Style(style.FontWeight(style.Bold), style.FontSize(14), style.TextColor(style.Palette.TextMuted))
	}
	hasPending := func() bool {
		for _, a := range m.accounts.Get() {
			certs, err := service.SSLPendingCerts(a.ID)
			if err == nil && len(certs) > 0 {
				return true
			}
		}
		return false
	}
	mygoui.Show(hasPending, func() {
		heading("SSL certificates")
		mygoui.Text("The following server certificates could not be verified. Approve them to trust the connection.").Style(muted)
		mygoui.For(m.accounts, func(a client.Account) string { return a.ID }, func(a client.Account) {
			certs, err := service.SSLPendingCerts(a.ID)
			if err != nil || len(certs) == 0 {
				return
			}
			mygoui.Column().Style(style.Width(style.Fill), style.PaddingY(6)).Children(func() {
				mygoui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
					name := a.Alias
					if name == "" {
						name = a.Username + " @ " + a.Server
					}
					mygoui.Text(name).Style(style.FontWeight(style.Bold), style.FontSize(15))
					mygoui.Text(a.Server).Style(muted)
					for i, certB64 := range certs {
						certIdx := i
						der, decodeErr := base64.StdEncoding.DecodeString(certB64)
						fingerprint := "?"
						if decodeErr == nil {
							if cert, parseErr := x509.ParseCertificate(der); parseErr == nil {
								fingerprint = fmt.Sprintf("%x", cert.Signature)[:16]
							}
						}
						mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
							mygoui.Text("Certificate " + strconv.Itoa(certIdx+1) + " (" + fingerprint + ")")
							mygoui.Button("Trust").Style(smallButton).OnClick(func() {
								if err := service.ApproveSSLCert(a.ID, certIdx); err != nil {
									mygo.Dialog.Error("SSL certificate", err.Error())
									return
								}
								m.reload()
							})
						})
					}
				})
			})
		})
	})
}

// accountBlock is one account and, inside its border, the sync folders that belong to it.
func accountBlock(m *model, a client.Account, edit, addFolder func()) {
	muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	// The padding of the outer column is the space between two blocks.
	mygoui.Column().Style(style.Width(style.Fill), style.PaddingY(6)).Children(func() {
		mygoui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8)).Children(func() {
			mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
				mygoui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
					name := a.Alias
					if name == "" {
						name = a.Username + " @ " + a.Server
					}
					mygoui.Text(name).Style(style.FontWeight(style.Bold), style.FontSize(15))
					mygoui.Text(a.Server).Style(muted)
					mygoui.Text("User " + a.Username).Style(muted)
				})
				mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(6), style.NoShrink(true)).Children(func() {
					mygoui.Button("Edit").Style(smallButton).OnClick(edit)
					remove := mygoui.Button("Remove").Style(removeButton)
					lockWhile(remove, m.removing, "A removal is running").OnClick(func() { confirmRemoveAccount(m, a) })
				})
			})
			mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
			mygoui.Column().Style(style.Width(style.Fill), style.PaddingLeft(16), style.Gap(6)).Children(func() {
				mygoui.Text("Sync folders").Style(muted, style.FontWeight(style.Bold))
				own := func() []client.Mapping { return mappingsForAccount(m.mappings.Get(), a.ID) }
				mygoui.Show(func() bool { return len(own()) > 0 }, func() {
					mygoui.For(own, func(f client.Mapping) string { return f.ID }, func(f client.Mapping) {
						mappingSettingsRow(m, f)
					})
				}, func() {
					mygoui.Text("No sync folders yet.").Style(muted)
				})
				mygoui.Row().Style(style.Direction(style.Horizontal)).Children(func() {
					mygoui.Button("Add sync folder").Style(smallButton).OnClick(addFolder)
				})
			})
		})
	})
}

// fileManagerCheckbox shows the sync folders in the file manager, or removes them from it.
func fileManagerCheckbox() {
	svc := service // the background work can outlive a test, which replaces service
	status := mygoui.NewSignal(client.FileManagerStatus{})
	on := mygoui.NewSignal(false)
	busy := mygoui.NewSignal("Reading the setting…") // why the check box waits
	read := func() {
		var err error
		async(func() (s client.FileManagerStatus) {
			s, err = svc.FileManagerEntries()
			return s
		}, func(s client.FileManagerStatus) {
			if err != nil {
				busy.Set("The setting cannot be read: " + err.Error())
				return
			}
			status.Set(s)
			on.Set(s.Enabled)
			busy.Set("")
		})
	}
	why := func() string {
		if reason := busy.Get(); reason != "" {
			return reason
		}
		if !status.Get().Supported {
			return "macOS offers no supported way to do this. You can drag a sync folder to the Finder sidebar."
		}
		return ""
	}
	box := mygoui.Checkbox(on, "Show sync folders in the file manager")
	box.Disabled(func() bool { return why() != "" }).Tooltip(why)
	box.OnClick(func() {
		enabled := !on.Get()
		busy.Set("Updating the file manager…")
		async(func() error { return svc.SetFileManagerEntries(enabled) }, func(err error) {
			if err != nil {
				mygo.Dialog.Error("File manager", err.Error())
			}
			read() // show what was saved
		})
	})
	read()
}

// parallelCheckbox chooses whether several folders sync at the same time.
func parallelCheckbox() {
	on := mygoui.NewSignal(service.Queue().Parallel)
	// OnClick replaces the flip of the check box: show what the service says afterwards.
	mygoui.Checkbox(on, "Sync several folders at the same time").Tooltip(fmt.Sprintf(
		"Up to %d folders of one server sync at once. Folders that overlap take turns. Unticked, one folder syncs at a time.",
		client.MaxFoldersPerServer)).OnClick(func() {
		if err := service.SetParallel(!on.Get()); err != nil {
			mygo.Dialog.Error("Parallel sync", err.Error())
		}
		on.Set(service.Queue().Parallel)
	})
}

// folderBrowser fills the dialog that picks a folder of the account. It starts at start; the
// account root is ".", and chosen gets paths relative to it.
func folderBrowser(account, start string, chosen func(string), closed func()) {
	start = path.Clean("./" + strings.TrimLeft(strings.ReplaceAll(start, `\`, "/"), "/"))
	if start == ".." || strings.HasPrefix(start, "../") {
		start = "."
	}
	current := mygoui.NewSignal(start)
	selected := mygoui.NewSignal("")
	names := mygoui.NewSignalFunc([]string{}, slices.Equal[[]string])
	failed := mygoui.NewSignal("")
	loading := mygoui.NewSignal(true)
	latest := 0 // the listing whose reply counts

	load := func(dir string) {
		latest++
		mine := latest
		var err error
		async(func() (folders []string) {
			folders, err = service.RemoteFolders(account, dir)
			return folders
		}, func(folders []string) {
			if mine != latest {
				return
			}
			loading.Set(false)
			if err != nil {
				failed.Set("Cannot list the folders: " + err.Error())
				return
			}
			names.Set(folders)
		})
	}
	show := func(dir string) {
		current.Set(dir)
		selected.Set("")
		names.Set(nil)
		failed.Set("")
		loading.Set(true)
		load(dir)
	}

	mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(6), style.Align(style.Center)).Children(func() {
		atRoot := func() bool { return current.Get() == "." }
		mygoui.Button("Up").Style(style.PaddingY(4), style.PaddingX(8)).Disabled(atRoot).Tooltip(func() string {
			if atRoot() {
				return "This is the account root"
			}
			return ""
		}).OnClick(func() { show(path.Dir(current.Get())) })
		mygoui.Text(func() string { return "Remote: " + current.Get() }).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
	})
	mygoui.Show(loading, func() { mygoui.Text("Loading…").Style(style.TextColor(style.Palette.TextMuted)) })
	mygoui.Show(func() bool { return failed.Get() != "" }, func() {
		mygoui.Text(failed).Style(style.TextColor(style.Palette.Danger))
	})
	// A click or the arrows select a folder, a double click or Enter opens it.
	mygoui.List(names, func(name string) string { return name }, func(name string, _ mygoui.ListRow) {
		mygoui.Text(name).Style(style.PaddingY(4), style.PaddingX(8))
	}).Select(selected).
		OnActivate(func(name string) { show(path.Join(current.Get(), name)) }).
		RowLabel(func(name string) string { return name }).
		Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).
		AutoFocus()
	mygoui.Text(func() string {
		folder := path.Join(current.Get(), selected.Get())
		if folder == "." {
			folder = "the account root"
		}
		return "Select takes: " + folder
	}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
		none := func() bool { return selected.Get() == "" }
		mygoui.Button("Open").Style(style.PaddingY(6), style.PaddingX(10)).Disabled(none).Tooltip(func() string {
			if none() {
				return "Select a folder first"
			}
			return ""
		}).OnClick(func() { show(path.Join(current.Get(), selected.Get())) })
		mygoui.Button("Select").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
			chosen(path.Join(current.Get(), selected.Get()))
		})
		mygoui.Button("Close").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(closed)
	})
	load(start)
}

// confirmRemoveAccount removes an account only after an explicit choice.
func confirmRemoveAccount(m *model, a client.Account) {
	name := a.Alias
	if name == "" {
		name = a.Username + " @ " + a.Server
	}
	folders := len(mappingsForAccount(m.mappings.Get(), a.ID))
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Title: "Remove account",
		Message: fmt.Sprintf("Remove the account “%s”? Sync folders removed with it: %d. Server files stay. "+
			"Moving the local folders to trash includes files that are not on the server yet.", name, folders),
		Buttons:            []string{"Cancel", "Keep local folders", "Move local folders to trash"},
		DestructiveButtons: []int{2},
	})
	if err != nil || answer.Button == 0 {
		return
	}
	trash := answer.Button == 2
	remove(m, "Remove account", func() error { return service.RemoveAccount(a.ID, trash) })
}

func mappingsForAccount(all []client.Mapping, accountID string) []client.Mapping {
	out := make([]client.Mapping, 0, len(all))
	for _, m := range all {
		if m.AccountID == accountID {
			out = append(out, m)
		}
	}
	return out
}

func mappingSettingsRow(m *model, f client.Mapping) {
	mygoui.Column().Style(style.Width(style.Fill), style.Gap(4), style.PaddingY(5)).Children(func() {
		mygoui.Text(func() string { return folderName(m.accounts.Get(), f) }).Style(style.FontWeight(style.Bold))
		mygoui.Text(f.Local).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
		jobMessage(m, f, 10)
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Center), style.Wrap(true)).Children(func() {
			jobButton(m, f)
			folderButtons(m, f)
			moveButtons(m, f)
			removeFolderButton(m, f)
		})
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	})
}

// moveButtons changes the place of a waiting folder in the queue.
func moveButtons(m *model, f client.Mapping) {
	place := func() (int, int) {
		waiting := m.queue.Get().Waiting
		return slices.Index(waiting, f.ID), len(waiting)
	}
	mygoui.Show(func() bool { i, _ := place(); return i >= 0 }, func() {
		for _, move := range []struct {
			label, end string
			delta      int
		}{{"Move up", "Already first in the queue", -1}, {"Move down", "Already last in the queue", 1}} {
			atEnd := func() bool { i, n := place(); return i+move.delta < 0 || i+move.delta >= n }
			mygoui.Button(move.label).Style(smallButton).Disabled(atEnd).Tooltip(func() string {
				if atEnd() {
					return move.end
				}
				return ""
			}).OnClick(func() {
				if err := service.MoveSync(f.ID, move.delta); err != nil {
					mygo.Dialog.Error(move.label, err.Error())
				}
			})
		}
	})
}

func accountForm(server, username, password, alias *mygoui.Signal[string], showPassword *mygoui.Signal[bool], editing bool, submit func()) {
	label := func(text string) {
		mygoui.Text(text).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.FontWeight(style.Bold))
	}
	label("Server")
	mygoui.TextInput(server).OnSubmit(submit).Placeholder("https://files.example.org").Error(func() string {
		if server.Get() == "" {
			return "Required"
		}
		return ""
	})
	label("Alias (optional)")
	mygoui.TextInput(alias).OnSubmit(submit).Placeholder("Work").Error(func() string {
		if strings.Contains(alias.Get(), ":") {
			return "Cannot contain “:”"
		}
		return ""
	})
	mygoui.Show(showPassword, func() {
		label("User name")
		mygoui.TextInput(username).OnSubmit(submit).Label("User name")
		label("App password")
		placeholder := "App password"
		if editing {
			placeholder = "Leave blank to keep password"
		}
		mygoui.TextInput(password).Password(true).OnSubmit(submit).Placeholder(placeholder).Label("App password")
	})
}
