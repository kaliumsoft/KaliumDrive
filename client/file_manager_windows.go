package client

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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

// desktopIniContent is the desktop.ini that makes Explorer use the kaliumdrive.exe
// itself as the folder icon. IconIndex=1 points to the first (and only) icon
// resource embedded in the executable (see client/kaliumdrive.rc).
const desktopIniContent = `[.ShellClassInfo]
IconFile=%s
IconIndex=1
`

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
		if err := removeFolderIcon(old.Path); err != nil {
			return []fileManagerEntry{*old}, err
		}
	}
	if err := writeEntry(guid, pinned, e); err != nil {
		// Recorded without a name, it differs from the wanted entry: written again or removed later.
		return []fileManagerEntry{{ID: e.ID, Path: e.Path}}, err
	}
	if err := setFolderIcon(e.Path); err != nil {
		return []fileManagerEntry{e}, err
	}
	fileManagerChanged()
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
	if err := removeFolderIcon(e.Path); err != nil {
		return err
	}
	fileManagerChanged()
	return nil
}

// fileManagerChanged tells Explorer to read the registry again.
func fileManagerChanged() {
	const assocChanged, idList = 0x08000000, 0
	_, _, _ = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(assocChanged, idList, 0, 0)
}

// setFolderIcon writes desktop.ini into folder pointing to kaliumdrive.exe
// as the icon source. Explorer reads desktop.ini and shows the exe's embedded
// icon (IconIndex=1) on the folder. No separate .ico file is needed in the
// synced folder.
func setFolderIcon(folder string) error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	iniContent := fmt.Sprintf(desktopIniContent, exePath)
	iniPath := filepath.Join(folder, "desktop.ini")
	if err := os.WriteFile(iniPath, []byte(iniContent), 0o644); err != nil {
		return err
	}
	// desktop.ini must be hidden+system so it doesn't clutter the folder.
	if err := setFileAttributes(iniPath, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM); err != nil && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return err
	}
	// The folder itself must be system for Explorer to apply desktop.ini.
	if err := setFileAttributes(folder, windows.FILE_ATTRIBUTE_READONLY|windows.FILE_ATTRIBUTE_SYSTEM); err != nil {
		return err
	}
	return nil
}

// removeFolderIcon removes desktop.ini from folder and clears the system
// attribute so the folder stops showing the custom icon.
func removeFolderIcon(folder string) error {
	_ = os.Remove(filepath.Join(folder, "desktop.ini"))
	folderPtr, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(folderPtr)
	if err != nil {
		return nil
	}
	attrs &^= windows.FILE_ATTRIBUTE_SYSTEM
	attrs &^= windows.FILE_ATTRIBUTE_READONLY
	return windows.SetFileAttributes(folderPtr, attrs)
}

// setFileAttributes wraps windows.SetFileAttributes.
func setFileAttributes(path string, attrs uint32) error {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.SetFileAttributes(pathPtr, attrs)
}

// fileManagerIcon returns the path to the kaliumdrive executable with ",0"
// appended, for use as the DefaultIcon registry value pointing to the
// embedded icon resource (index 0).
func fileManagerIcon() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe + ",0"
}
