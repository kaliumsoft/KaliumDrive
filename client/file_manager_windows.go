package client

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Each sync folder is a shell folder in the navigation pane, registered for this user as Nextcloud
// and OneDrive do it. packaging/windows.iss removes these keys on uninstall.
const fileManagerSupported = true

const (
	clsidKey     = `Software\Classes\CLSID\`
	explorerKey  = `Software\Microsoft\Windows\CurrentVersion\Explorer\`
	namespaceKey = explorerKey + `Desktop\NameSpace\`
	hideIconsKey = explorerKey + `HideDesktopIcons\NewStartPanel`
	pinnedValue  = "System.IsPinnedToNameSpaceTree"
)

// fileManagerIcon is the desktop program. The command line has its own exe, which would otherwise
// change the recorded icon on every command.
func fileManagerIcon() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if strings.EqualFold(filepath.Base(exe), "kaliumdrive-cli.exe") {
		desktopExe := filepath.Join(filepath.Dir(exe), "kaliumdrive.exe")
		if _, err := os.Stat(desktopExe); err == nil {
			exe = desktopExe
		}
	}
	return exe + ",0"
}

// entryGUID formats a mapping ID as a GUID. The ID names keys that get deleted, so check it first.
func entryGUID(id string) (string, error) {
	if b, err := hex.DecodeString(id); err != nil || len(b) != 16 {
		return "", errors.New("invalid sync folder ID")
	}
	return "{" + id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:] + "}", nil
}

// setFileManagerEntry registers a folder and returns the entries that then exist.
func setFileManagerEntry(old *fileManagerEntry, e fileManagerEntry) ([]fileManagerEntry, error) {
	guid, err := entryGUID(e.ID)
	if err != nil {
		return nil, err
	}
	// The user can unpin an entry; a rewrite or a new ID for the same folder must keep that.
	source := guid
	if old != nil {
		if source, err = entryGUID(old.ID); err != nil {
			return []fileManagerEntry{*old}, err
		}
	}
	pinned := uint32(1)
	if k, err := registry.OpenKey(registry.CURRENT_USER, clsidKey+source, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue(pinnedValue); err == nil && v == 0 {
			pinned = 0
		}
		k.Close()
	}
	if old != nil && old.ID != e.ID {
		if err := removeFileManagerEntry(*old); err != nil {
			return []fileManagerEntry{*old}, err
		}
	}
	if err := writeEntry(guid, pinned, e); err != nil {
		// Recorded without a name, it differs from the wanted entry: written again or removed later.
		return []fileManagerEntry{{ID: e.ID, Path: e.Path}}, err
	}
	return []fileManagerEntry{e}, nil
}

func writeEntry(guid string, pinned uint32, e fileManagerEntry) error {
	var errs []error
	write := func(path string, set func(registry.Key) []error) {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			errs = append(errs, err)
			return
		}
		errs = append(errs, set(k)...)
		errs = append(errs, k.Close())
	}
	root := clsidKey + guid
	write(root, func(k registry.Key) []error {
		return []error{k.SetStringValue("", e.Name), k.SetDWordValue(pinnedValue, pinned), k.SetDWordValue("SortOrderIndex", 0x41)}
	})
	write(root+`\DefaultIcon`, func(k registry.Key) []error { return []error{k.SetStringValue("", e.Icon)} })
	write(root+`\InProcServer32`, func(k registry.Key) []error {
		return []error{k.SetExpandStringValue("", `%SystemRoot%\system32\shell32.dll`)}
	})
	write(root+`\Instance`, func(k registry.Key) []error {
		return []error{k.SetStringValue("CLSID", "{0E5AAE11-A475-4c5b-AB00-C66DE400274E}")}
	})
	write(root+`\Instance\InitPropertyBag`, func(k registry.Key) []error {
		// Not REG_EXPAND_SZ: a % in a folder name is not a variable.
		return []error{k.SetDWordValue("Attributes", 0x11), k.SetStringValue("TargetFolderPath", e.Path)}
	})
	write(root+`\ShellFolder`, func(k registry.Key) []error {
		return []error{k.SetDWordValue("FolderValueFlags", 0x28), k.SetDWordValue("Attributes", 0xF080004D)}
	})
	write(namespaceKey+guid, func(k registry.Key) []error {
		return []error{k.SetStringValue("", e.Name), k.SetStringValue("KaliumDrive", e.ID)}
	})
	write(hideIconsKey, func(k registry.Key) []error { return []error{k.SetDWordValue(guid, 1)} })
	return errors.Join(errs...)
}

func removeFileManagerEntry(e fileManagerEntry) error {
	guid, err := entryGUID(e.ID)
	if err != nil {
		return err
	}
	// DeleteKey is not recursive: children go first.
	root := clsidKey + guid
	for _, path := range []string{
		namespaceKey + guid,
		root + `\DefaultIcon`,
		root + `\InProcServer32`,
		root + `\Instance\InitPropertyBag`,
		root + `\Instance`,
		root + `\ShellFolder`,
		root,
	} {
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, hideIconsKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(guid); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// fileManagerChanged tells Explorer to read the registry again.
func fileManagerChanged() {
	const assocChanged, idList = 0x08000000, 0
	_, _, _ = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(assocChanged, idList, 0, 0)
}
