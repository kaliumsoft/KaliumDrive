package client

import (
	"sync"
	"sync/atomic"
)

// syncEvents keeps the last message of the sync that is not about one folder's progress, for the
// line under the folders. It has its own lock: updates are sent with the queue locked.
type syncEvents struct {
	sync.Mutex
	note   string
	failed bool
}

// SyncUpdates takes every change of the sync.
var SyncUpdates = &syncEvents{}

func (e *syncEvents) Broadcast(u SyncUpdate) error {
	switch u.State {
	case "queue", "progress", "watching":
		return nil
	}
	e.Lock()
	defer e.Unlock()
	e.note, e.failed = u.Message, u.State == "error" || u.State == "watch-error"
	return nil
}

func (e *syncEvents) last() (string, bool) {
	e.Lock()
	defer e.Unlock()
	return e.note, e.failed
}

// downloading is the tag of the update being downloaded and verified, "" otherwise.
var downloading atomic.Value

func downloadingUpdate() string {
	tag, _ := downloading.Load().(string)
	return tag
}
