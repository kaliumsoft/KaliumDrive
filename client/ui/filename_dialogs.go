package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// illegalFilenameChars are characters not allowed in file names on most systems.
var illegalFilenameChars = map[rune]bool{
	'\\': true, '/': true, ':': true, '?': true,
	'*': true, '"': true, '<': true, '>': true, '|': true,
}

// caseClashDialog shows when a file name clashes with an existing file only by letter casing.
// f is the folder, conflictPath is the path that cannot be synced, taggedPath is the
// server-side conflict-tagged copy. onRename is called with the chosen new relative path.
func caseClashDialog(m *model, f client.Mapping, conflictPath, taggedPath string, onRename func(string)) {
	open := mygoui.NewSignal(false)
	newName := mygoui.NewSignal(filepath.Base(conflictPath))
	errorMsg := mygoui.NewSignal("")
	allowed := mygoui.NewSignal(false)

	mygoui.Dialog(open, func(panel mygoui.Element) {
		panel.Style(style.Width(520), style.Padding(16), style.Gap(8))
		mygoui.Text("Case clash").Style(style.FontWeight(style.Bold), style.FontSize(16))
		mygoui.Text(fmt.Sprintf(
			"The file “%s” could not be synced because of a case clash conflict with an existing file on this system.",
			conflictPath,
		))
		mygoui.Text("This system does not support equal file names with only letter casing differences.")

		label := func(text string) {
			mygoui.Text(text).Style(style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.FontWeight(style.Bold)))
		}
		label("New file name")
		nameInput := mygoui.TextInput(newName).Placeholder(filepath.Base(conflictPath))
		nameInput.OnChange(func() {
			checkName(newName.Get(), conflictPath, errorMsg, allowed)
		})

		// Show existing and clashing files.
		showFileRow("Existing file", conflictPath)
		showFileRow("Clashing file", taggedPath)

		mygoui.Text(func() string { return errorMsg.Get() }).Style(style.TextColor(style.Palette.Danger))

		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
			mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
				open.Set(false)
			})
			ok := mygoui.PrimaryButton("Rename file").Style(style.PaddingY(6), style.PaddingX(10))
			ok.Disabled(func() bool { return !allowed.Get() }).Tooltip(func() string {
				if !allowed.Get() {
					return "Choose a valid, different file name"
				}
				return ""
			}).OnClick(func() {
				open.Set(false)
				newPath := filepath.Dir(conflictPath) + "/" + newName.Get()
				go func() {
					if err := service.RenameFile(f.ID, newPath); err != nil {
						mygoui.Current().Post(func() {
							errorMsg.Set(err.Error())
							open.Set(true)
						})
						return
					}
					mygoui.Current().Post(func() {
						onRename(newPath)
						m.reload()
					})
				}()
			})
		})
	})
	open.Set(true)
}

// invalidFilenameDialog shows when a file name contains characters not allowed on this system.
// onRename is called with the chosen new relative path.
func invalidFilenameDialog(m *model, f client.Mapping, filePath string, serverInvalid bool, onRename func(string)) {
	open := mygoui.NewSignal(false)
	newName := mygoui.NewSignal(filepath.Base(filePath))
	errorMsg := mygoui.NewSignal("")
	allowed := mygoui.NewSignal(false)

	explanation := "The following characters are not allowed on the system: \\ / : ? * \" < > | leading/trailing spaces"
	if serverInvalid {
		explanation = "The file name contains characters not allowed on the server."
	}

	mygoui.Dialog(open, func(panel mygoui.Element) {
		panel.Style(style.Width(520), style.Padding(16), style.Gap(8))
		mygoui.Text("Invalid file name").Style(style.FontWeight(style.Bold), style.FontSize(16))
		mygoui.Text(fmt.Sprintf(
			"The file “%s” could not be synced because the name contains characters which are not allowed on this system.",
			filePath,
		))
		mygoui.Text(explanation)

		label := func(text string) {
			mygoui.Text(text).Style(style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.FontWeight(style.Bold)))
		}
		label("New file name")
		nameInput := mygoui.TextInput(newName).Placeholder(filepath.Base(filePath))
		nameInput.OnChange(func() {
			checkInvalidName(newName.Get(), errorMsg, allowed, serverInvalid)
		})

		mygoui.Text(func() string { return errorMsg.Get() }).Style(style.TextColor(style.Palette.Danger))

		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.End), style.Gap(8)).Children(func() {
			mygoui.Button("Cancel").Style(style.PaddingY(6), style.PaddingX(10)).OnClick(func() {
				open.Set(false)
			})
			ok := mygoui.PrimaryButton("Rename file").Style(style.PaddingY(6), style.PaddingX(10))
			ok.Disabled(func() bool { return !allowed.Get() }).Tooltip(func() string {
				if !allowed.Get() {
					return "Choose a valid file name"
				}
				return ""
			}).OnClick(func() {
				open.Set(false)
				newPath := filepath.Dir(filePath) + "/" + newName.Get()
				go func() {
					if err := service.RenameFile(f.ID, newPath); err != nil {
						mygoui.Current().Post(func() {
							errorMsg.Set(err.Error())
							open.Set(true)
						})
						return
					}
					mygoui.Current().Post(func() {
						onRename(newPath)
						m.reload()
					})
				}()
			})
		})
	})
	open.Set(true)
}

func checkName(name, conflictPath string, errorMsg *mygoui.Signal[string], allowed *mygoui.Signal[bool]) {
	errorMsg.Set("")
	if name == filepath.Base(conflictPath) {
		allowed.Set(false)
		return
	}
	for r := range illegalFilenameChars {
		if strings.ContainsRune(name, r) {
			errorMsg.Set(fmt.Sprintf("File name contains illegal character: %c", r))
			allowed.Set(false)
			return
		}
	}
	if strings.HasSuffix(name, ".") || strings.HasPrefix(name, " ") || strings.HasSuffix(name, " ") {
		errorMsg.Set("File name cannot end with a dot or start/end with a space")
		allowed.Set(false)
		return
	}
	allowed.Set(true)
}

func checkInvalidName(name string, errorMsg *mygoui.Signal[string], allowed *mygoui.Signal[bool], _ bool) {
	errorMsg.Set("")
	for r := range illegalFilenameChars {
		if strings.ContainsRune(name, r) {
			errorMsg.Set(fmt.Sprintf("File name contains illegal character: %c", r))
			allowed.Set(false)
			return
		}
	}
	if strings.HasSuffix(name, ".") || strings.HasPrefix(name, " ") || strings.HasSuffix(name, " ") {
		errorMsg.Set("File name cannot end with a dot or start/end with a space")
		allowed.Set(false)
		return
	}
	allowed.Set(true)
}

func showFileRow(label, path string) {
	mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
		mygoui.Text(label).Style(style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted)))
		mygoui.Text(path).Style(style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted)))
	})
}
