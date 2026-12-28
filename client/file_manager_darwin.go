package client

import "errors"

// macOS offers no supported way for an app to add folders to the Finder sidebar.
const fileManagerSupported = false

func fileManagerIcon() string { return "" }

func setFileManagerEntry(*fileManagerEntry, fileManagerEntry) ([]fileManagerEntry, error) {
	return nil, errors.ErrUnsupported
}

func removeFileManagerEntry(fileManagerEntry) error { return errors.ErrUnsupported }

func fileManagerChanged() {}
