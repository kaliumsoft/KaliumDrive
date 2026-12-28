package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Settings keys: whether to show the sync folders, and the entries this profile created. Only those
// are ever changed or removed, so several profiles (--config) do not touch each other's entries.
const (
	fileManagerSetting = "file_manager"
	fileManagerRecord  = "file_manager_entries"
)

// fileManagerEntry is one sync folder in the navigation pane or sidebar of the file manager.
type fileManagerEntry struct {
	ID   string `json:"id"` // mapping ID
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon,omitempty"`
}

var fileManagerMu sync.Mutex

// FileManagerStatus is what the Settings page shows.
type FileManagerStatus struct {
	Supported bool `json:"supported"`
	Enabled   bool `json:"enabled"`
}

func (Service) FileManagerEntries() (FileManagerStatus, error) {
	enabled, err := fileManagerEnabled(context.Background())
	return FileManagerStatus{Supported: fileManagerSupported, Enabled: enabled}, err
}

func (Service) SetFileManagerEntries(enabled bool) error {
	if !fileManagerSupported {
		return errors.New("this system offers no supported way to show sync folders in the file manager")
	}
	ctx := context.Background()
	was, err := fileManagerEnabled(ctx)
	if err != nil {
		return err
	}
	if err := setSetting(ctx, fileManagerSetting, strconv.FormatBool(enabled)); err != nil {
		return fmt.Errorf("save the file manager setting: %w", err)
	}
	err = refreshFileManager(ctx)
	if err == nil {
		return nil
	}
	if !enabled {
		return fmt.Errorf("could not remove all sync folders from the file manager; fix the problem and restart KaliumDrive to try again: %w", err)
	}
	if !was {
		err = errors.Join(err, setSetting(ctx, fileManagerSetting, "false"), refreshFileManager(ctx))
	}
	return fmt.Errorf("could not show the sync folders in the file manager; fix the problem and turn the setting on again: %w", err)
}

func fileManagerEnabled(ctx context.Context) (bool, error) {
	value, _, err := getSetting(ctx, fileManagerSetting)
	return value == "true", err
}

// updateFileManager refreshes after a change that is already saved, so a failure is only logged.
func updateFileManager(ctx context.Context) {
	if err := refreshFileManager(context.WithoutCancel(ctx)); err != nil {
		log.Print("update the file manager: ", err)
	}
}

// refreshFileManager makes the file manager match the setting and the sync folders. It can run while
// mappingMu is held, so it must not take that lock.
func refreshFileManager(ctx context.Context) error {
	if !fileManagerSupported {
		return nil
	}
	fileManagerMu.Lock()
	defer fileManagerMu.Unlock()
	enabled, err := fileManagerEnabled(ctx)
	if err != nil {
		return fmt.Errorf("read the file manager setting: %w", err)
	}
	var recorded []fileManagerEntry
	value, ok, err := getSetting(ctx, fileManagerRecord)
	if err == nil && ok {
		err = json.Unmarshal([]byte(value), &recorded)
	}
	if err != nil {
		return fmt.Errorf("read the file manager entries: %w", err)
	}
	var desired []fileManagerEntry
	if enabled {
		if desired, err = fileManagerEntries(ctx); err != nil {
			return err
		}
	}

	// Pair by folder path, the same ID first: an edited sync folder gets a new ID but keeps its path.
	taken := make([]bool, len(recorded))
	previous := make([]*fileManagerEntry, len(desired))
	for _, sameID := range []bool{true, false} {
		for i, e := range desired {
			for j, r := range recorded {
				if previous[i] == nil && !taken[j] && r.Path == e.Path && (!sameID || r.ID == e.ID) {
					previous[i], taken[j] = &recorded[j], true
				}
			}
		}
	}
	var now []fileManagerEntry
	var errs []error
	changed := false
	for j, r := range recorded {
		if taken[j] {
			continue
		}
		changed = true
		if err := removeFileManagerEntry(r); err != nil {
			errs = append(errs, fmt.Errorf("remove %s from the file manager: %w", r.Name, err))
			now = append(now, r)
		}
	}
	for i, e := range desired {
		// An unchanged entry is not written again: if the user removed or unpinned it, that stays.
		if previous[i] != nil && *previous[i] == e {
			now = append(now, e)
			continue
		}
		changed = true
		exists, err := setFileManagerEntry(previous[i], e)
		if err != nil {
			errs = append(errs, fmt.Errorf("add %s to the file manager: %w", e.Name, err))
		}
		now = append(now, exists...)
	}
	if changed {
		fileManagerChanged()
	}
	if !slices.Equal(now, recorded) {
		data, err := json.Marshal(now)
		if err == nil {
			err = setSetting(ctx, fileManagerRecord, string(data))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("save the file manager entries: %w", err))
		}
	}
	return errors.Join(errs...)
}

// fileManagerEntries are the entries the sync folders should have, named after their folder on the
// server. With accounts on more than one server, each name ends in the server's host, so that equal
// folder names stay apart.
func fileManagerEntries(ctx context.Context) ([]fileManagerEntry, error) {
	as, err := accounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	ms, err := mappings(ctx)
	if err != nil {
		return nil, fmt.Errorf("read sync folders: %w", err)
	}
	origins := map[string]bool{}
	hosts := map[string]string{} // by account ID
	roots := map[string]string{} // by account ID
	for _, a := range as {
		u, err := serverURL(a.Server)
		if err != nil {
			return nil, fmt.Errorf("server of account %s: %w", a.Username, err)
		}
		defaultPort := ":443"
		if u.Scheme == "http" {
			defaultPort = ":80"
		}
		host := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(u.Host), defaultPort), ":")
		origins[u.Scheme+"://"+host] = true
		hosts[a.ID] = host
		if roots[a.ID], err = remoteFolderURL(a, ""); err != nil {
			return nil, fmt.Errorf("server folder of account %s: %w", a.Username, err)
		}
	}
	lineBreaks := strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")
	icon := fileManagerIcon()
	var entries []fileManagerEntry
	for _, m := range ms {
		name := filepath.Base(m.Local)
		if name == string(filepath.Separator) {
			name = m.Local
		}
		// The account root has no path of its own, so it keeps the local name.
		if suffix, ok := strings.CutPrefix(m.Remote, roots[m.AccountID]+"/"); ok && suffix != "" {
			if name, err = url.PathUnescape(suffix); err != nil {
				return nil, fmt.Errorf("server folder of %s: %w", m.Local, err)
			}
		}
		if len(origins) > 1 && hosts[m.AccountID] != "" {
			name += " - " + hosts[m.AccountID]
		}
		entries = append(entries, fileManagerEntry{ID: m.ID, Name: lineBreaks.Replace(name), Path: m.Local, Icon: icon})
	}
	return entries, nil
}
