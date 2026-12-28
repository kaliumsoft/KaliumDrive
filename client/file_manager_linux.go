package client

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The sidebar of GNOME Files shows the GTK bookmarks, one "file:///escaped/path Label" per line.
const fileManagerSupported = true

func fileManagerIcon() string { return "" }

func fileManagerChanged() {} // Files watches the bookmarks file

// bookmarkLine reports whether a line bookmarks path, and the label it has.
func bookmarkLine(line, path string) (label string, ok bool) {
	uri, label, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" || u.Path == "" {
		return "", false
	}
	return label, filepath.Clean(u.Path) == filepath.Clean(path)
}

// bookmarkIndex finds the line for path, preferring the one with our label. It returns -1 without one.
func bookmarkIndex(lines []string, path, ours string) int {
	found := -1
	for i, line := range lines {
		label, ok := bookmarkLine(line, path)
		if !ok {
			continue
		}
		if label == ours {
			return i
		}
		if found < 0 {
			found = i
		}
	}
	return found
}

// setFileManagerEntry adds or renames a bookmark and returns the entries this profile then owns.
func setFileManagerEntry(old *fileManagerEntry, e fileManagerEntry) ([]fileManagerEntry, error) {
	// Only the ID changed, or nothing: a line the user removed must not come back.
	if old != nil && old.Name == e.Name {
		return []fileManagerEntry{e}, nil
	}
	owned := true
	err := editBookmarks(func(lines []string) []string {
		if old == nil {
			if bookmarkIndex(lines, e.Path, "") >= 0 {
				owned = false // the user's own bookmark
				return lines
			}
			line := (&url.URL{Scheme: "file", Path: e.Path}).String() + " " + e.Name
			// Keep the file's way of ending, so that removing the line restores it byte for byte.
			if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
				lines[n-1] += "\n"
				return append(lines, line)
			}
			return append(lines, line+"\n")
		}
		if i := bookmarkIndex(lines, e.Path, old.Name); i >= 0 {
			if label, _ := bookmarkLine(lines[i], e.Path); label == old.Name {
				uri, _, _ := strings.Cut(strings.TrimRight(lines[i], "\r\n"), " ")
				end := lines[i][len(strings.TrimRight(lines[i], "\r\n")):]
				lines[i] = uri + " " + e.Name + end
			}
		}
		return lines
	})
	switch {
	case err != nil && old != nil:
		return []fileManagerEntry{*old}, err
	case err != nil || !owned:
		return nil, err
	}
	return []fileManagerEntry{e}, nil
}

func removeFileManagerEntry(e fileManagerEntry) error {
	return editBookmarks(func(lines []string) []string {
		i := bookmarkIndex(lines, e.Path, e.Name)
		if i < 0 {
			return lines
		}
		if i > 0 && i == len(lines)-1 && !strings.HasSuffix(lines[i], "\n") {
			lines[i-1] = strings.TrimSuffix(lines[i-1], "\n")
		}
		return slices.Delete(lines, i, i+1)
	})
}

// editBookmarks rewrites the bookmarks file, only when edit changes it. The lines keep their endings.
func editBookmarks(edit func([]string) []string) error {
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	name := filepath.Join(config, "gtk-3.0", "bookmarks")
	// Write to the target of a symbolic link (dotfiles), even one that does not exist yet.
	for hops := 0; ; hops++ {
		target, err := os.Readlink(name)
		if err != nil {
			break // not a link, or missing
		}
		if hops == 40 {
			return fmt.Errorf("too many symbolic links: %s", name)
		}
		if !filepath.IsAbs(target) {
			dir, err := filepath.EvalSymlinks(filepath.Dir(name))
			if err != nil {
				return err
			}
			target = filepath.Join(dir, target)
		}
		name = target
	}
	mode := fs.FileMode(0600)
	data, err := os.ReadFile(name)
	switch {
	case err == nil:
		info, err := os.Stat(name)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("read bookmarks: %w", err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	next := strings.Join(edit(lines), "")
	if next == string(data) {
		return nil
	}
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".bookmarks-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(mode); err == nil {
		_, err = f.WriteString(next)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp, name); err != nil {
		return fmt.Errorf("save bookmarks: %w", err)
	}
	return nil
}
