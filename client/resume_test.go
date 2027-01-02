package client

import (
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// big is larger than the thresholds that smallTransfers sets, and no two of its pieces are the same.
const big = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJ"

func smallTransfers(t *testing.T) {
	a, b, c := smallDownload, chunkThreshold, chunkSize
	t.Cleanup(func() { smallDownload, chunkThreshold, chunkSize = a, b, c })
	smallDownload, chunkThreshold, chunkSize = 10, 10, 10
}

func (r *rig) partials() []string {
	r.Helper()
	names, err := filepath.Glob(r.path(partialPrefix + "*"))
	r.check(err)
	return names
}

// cutDownload answers the next GET with the first n bytes of the file and then drops the connection.
func (r *rig) cutDownload(n int) {
	r.dav.onRequest(func(w http.ResponseWriter, q *http.Request, p string) bool {
		if q.Method != "GET" {
			return false
		}
		r.dav.Lock()
		node := *r.dav.nodes[p]
		r.dav.Unlock()
		w.Header().Set("ETag", node.etag)
		w.Header().Set("Content-Length", strconv.Itoa(len(node.data)))
		io.WriteString(w, node.data[:n])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
}

// recordRanges notes the Range header of every GET, and lets change answer instead of the server.
func (r *rig) recordRanges(change func(q *http.Request)) *[]string {
	ranges := &[]string{}
	r.dav.onRequest(func(_ http.ResponseWriter, q *http.Request, _ string) bool {
		if q.Method == "GET" {
			*ranges = append(*ranges, q.Header.Get("Range"))
			if change != nil {
				change(q)
			}
		}
		return false
	})
	return ranges
}

func interrupted(t *testing.T) *rig {
	smallTransfers(t)
	r := newRig(t)
	r.dav.put("big", big)
	r.cutDownload(20)
	if _, err := r.sync(); err == nil && r.read("big") != "<absent>" {
		t.Fatal("cut download accepted:", r.read("big"))
	}
	if p := r.partials(); len(p) != 1 || strings.HasSuffix(p[0], openSuffix) {
		t.Fatal("partial downloads:", p)
	}
	return r
}

func (r *rig) wantDownloaded(data string) {
	r.Helper()
	if got := r.read("big"); got != data {
		r.Fatalf("got %q", got)
	}
	if p := r.partials(); len(p) != 0 {
		r.Fatal("partial downloads left:", p)
	}
}

func TestDownloadResumes(t *testing.T) {
	r := interrupted(t)
	ranges := r.recordRanges(nil)
	r.mustSync()
	if !slices.Equal(*ranges, []string{"bytes=20-"}) {
		t.Fatal(*ranges)
	}
	r.wantDownloaded(big)
	r.wantConflicts()
	// The baseline has the hash of the whole file, so nothing moves again.
	ranges = r.recordRanges(nil)
	r.mustSync()
	if len(*ranges) != 0 || slices.ContainsFunc(r.dav.log, func(s string) bool { return strings.HasPrefix(s, "PUT") }) {
		t.Fatal(r.dav.log)
	}
}

func TestDownloadOfAChangedFileStartsOver(t *testing.T) {
	r := interrupted(t)
	next := strings.ToUpper(big) + "!"
	r.dav.put("big", next)
	ranges := r.recordRanges(nil)
	r.mustSync()
	if !slices.Equal(*ranges, []string{""}) {
		t.Fatal(*ranges)
	}
	r.wantDownloaded(next)
}

func TestDownloadFromAServerWithoutRange(t *testing.T) {
	r := interrupted(t)
	ranges := r.recordRanges(func(q *http.Request) { q.Header.Del("Range") })
	r.mustSync()
	if len(*ranges) != 1 {
		t.Fatal(*ranges)
	}
	r.wantDownloaded(big)
}

func TestDownloadChecksWhatItJoined(t *testing.T) {
	r := interrupted(t)
	r.dav.Lock()
	r.dav.nodes["big"].sum = fmt.Sprintf("SHA1:%x", sha1.Sum([]byte(big)))
	r.dav.Unlock()
	p := r.partials()[0]
	r.check(os.WriteFile(p, []byte(strings.Repeat("x", 20)), 0600)) // damaged on disk
	ranges := r.recordRanges(nil)
	r.mustSync()
	if !slices.Equal(*ranges, []string{"bytes=20-", ""}) {
		t.Fatal(*ranges)
	}
	r.wantDownloaded(big)
}

func TestScanKeepsOnlyUsefulPartials(t *testing.T) {
	r := interrupted(t)
	kept := r.partials()[0]
	other := r.path(partialPrefix + "0123")
	r.check(os.WriteFile(other, []byte("x"), 0600))
	r.check(os.WriteFile(kept+openSuffix, []byte("x"), 0600))
	// The download fails before it starts, and the scan comes after it.
	r.dav.onRequest(func(w http.ResponseWriter, q *http.Request, _ string) bool {
		if q.Method != "GET" {
			return false
		}
		w.WriteHeader(403)
		return true
	})
	r.mustSync()
	if p := r.partials(); !slices.Equal(p, []string{kept}) {
		t.Fatal(p)
	}
	old := time.Now().Add(-partialMaxAge - time.Hour)
	r.check(os.Chtimes(kept, old, old))
	r.mustSync()
	if p := r.partials(); len(p) != 0 {
		t.Fatal("old partial left:", p)
	}
}

// chunks makes the rig's server one with chunked upload, and returns the upload folders.
type chunks struct {
	*rig
	mu      sync.Mutex // one upload request at a time: a dropped one can still be running when the test goes on
	folders map[string]map[string]string
	version string // what the version endpoint says
	theming bool
	// before sees each upload request first, and returns true when it has answered it.
	before func(w http.ResponseWriter, q *http.Request) bool
	log    []string
}

const davUploads = "/remote.php/dav/uploads/test/"

func newChunks(t *testing.T) *chunks {
	smallTransfers(t)
	c := &chunks{rig: newRig(t), folders: map[string]map[string]string{}, version: `{"product":"goFileServer","version":"1.1.0"}`}
	c.dav.front = c.serve
	return c
}

func (c *chunks) serve(w http.ResponseWriter, q *http.Request) bool {
	switch {
	case q.URL.Path == "/ocs/v2.php/cloud/capabilities":
		theming := ""
		if c.theming {
			theming = `,"theming":{"name":"Nextcloud"}`
		}
		io.WriteString(w, `{"ocs":{"data":{"capabilities":{"dav":{"chunking":"1.0"}`+theming+`}}}}`)
	case q.URL.Path == "/api/sync/v1/version":
		io.WriteString(w, c.version)
	case q.URL.Path == "/status.php":
		io.WriteString(w, `{"productname":"Nextcloud","versionstring":"30.0.0"}`)
	case strings.HasPrefix(q.URL.Path, davUploads):
		c.mu.Lock()
		defer c.mu.Unlock()
		id, name, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(q.URL.Path, davUploads), "/"), "/")
		c.log = append(c.log, strings.TrimSpace(q.Method+" "+name))
		if c.before != nil && c.before(w, q) {
			return true
		}
		folder := c.folders[id]
		switch {
		case q.Method == "MKCOL" && folder != nil:
			w.WriteHeader(405)
		case q.Method == "MKCOL":
			c.folders[id] = map[string]string{}
			w.WriteHeader(201)
		case folder == nil:
			w.WriteHeader(404)
		case q.Method == "PUT":
			data, err := io.ReadAll(q.Body)
			if err != nil {
				return true
			}
			folder[name] = string(data)
			w.WriteHeader(201)
		case q.Method == "DELETE":
			delete(c.folders, id)
			w.WriteHeader(204)
		case q.Method == "PROPFIND":
			w.WriteHeader(207)
			io.WriteString(w, `<multistatus xmlns="DAV:">`)
			for n, data := range folder {
				io.WriteString(w, davEntry(davUploads+id+"/"+n, &davNode{data: data}))
			}
			io.WriteString(w, `</multistatus>`)
		case q.Method == "MOVE":
			c.assemble(w, q, id)
		}
	default:
		return false
	}
	return true
}

func (c *chunks) assemble(w http.ResponseWriter, q *http.Request, id string) {
	_, p, _ := strings.Cut(q.Header.Get("Destination"), davRoot+"/")
	var names []string
	for n := range c.folders[id] {
		names = append(names, n)
	}
	slices.Sort(names)
	var data strings.Builder
	for _, n := range names {
		data.WriteString(c.folders[id][n])
	}
	c.dav.Lock()
	defer c.dav.Unlock()
	node := c.dav.nodes[p]
	match, none := q.Header.Get("If-Match"), q.Header.Get("If-None-Match")
	if tagged := q.Header.Get("If"); tagged != "" { // as sabre/dav does
		match = strings.TrimSuffix(tagged[strings.Index(tagged, "[")+1:], "])")
	}
	switch {
	case data.Len() != atoi(q.Header.Get("OC-Total-Length")):
		w.WriteHeader(400)
	case none == "*" && node != nil, match != "" && (node == nil || node.etag != match):
		w.WriteHeader(412)
	default:
		node = &davNode{data: data.String()}
		c.dav.set(path.Clean(p), node)
		delete(c.folders, id)
		w.Header().Set("ETag", node.etag)
		w.WriteHeader(201)
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func (c *chunks) singlePuts() int {
	return len(slices.DeleteFunc(slices.Clone(c.dav.log), func(s string) bool { return !strings.HasPrefix(s, "PUT ") }))
}

func (c *chunks) wantServer(data string) {
	c.Helper()
	if got := c.dav.read("big"); got != data {
		c.Fatalf("server has %q", got)
	}
}

var allPieces = []string{"MKCOL", "PUT 00001", "PUT 00002", "PUT 00003", "PUT 00004", "PUT 00005", "MOVE .file"}

func TestChunkedUploadNewAndChanged(t *testing.T) {
	c := newChunks(t)
	c.write("big", big)
	c.mustSync()
	c.wantServer(big)
	if !slices.Equal(c.log, allPieces) || c.singlePuts() != 0 {
		t.Fatal(c.log, c.dav.log)
	}
	c.log = nil
	c.write("big", big+"more")
	c.mustSync()
	c.wantServer(big + "more")
	if !slices.Equal(c.log, allPieces) || c.singlePuts() != 0 {
		t.Fatal(c.log, c.dav.log)
	}
}

func TestChunkedUploadResumes(t *testing.T) {
	c := newChunks(t)
	c.write("big", big)
	c.before = func(_ http.ResponseWriter, q *http.Request) bool {
		if strings.HasSuffix(q.URL.Path, "/00003") {
			panic(http.ErrAbortHandler)
		}
		return false
	}
	if _, err := c.sync(); err == nil && c.dav.read("big") != "<absent>" {
		t.Fatal("interrupted upload arrived")
	}
	c.mu.Lock()
	c.before, c.log = nil, nil
	c.mu.Unlock()
	c.mustSync()
	c.wantServer(big)
	if want := []string{"MKCOL", "PROPFIND", "PUT 00003", "PUT 00004", "PUT 00005", "MOVE .file"}; !slices.Equal(c.log, want) {
		t.Fatal(c.log)
	}
	c.wantConflicts()
}

func TestChunkedUploadKeepsAnotherWritersVersion(t *testing.T) {
	for _, existing := range []bool{false, true} {
		c := newChunks(t)
		if existing {
			c.write("big", "old")
			c.mustSync()
		}
		c.write("big", big)
		c.before = func(_ http.ResponseWriter, q *http.Request) bool {
			if q.Method == "MOVE" {
				c.dav.put("big", "theirs")
			}
			return false
		}
		c.mustSync()
		c.wantServer("theirs")
		if c.read("big") != big || len(c.folders) != 0 {
			t.Fatal(c.read("big"), c.folders)
		}
		c.wantConflicts(map[bool]string{false: "big: remote file already exists", true: "big: remote changed during upload"}[existing])
	}
}

// A file that changes under a chunked upload ends up as with a single PUT: what was announced, or else what is there now.
func TestChunkedUploadOfAFileThatChanges(t *testing.T) {
	upper := strings.ToUpper(big)
	for name, test := range map[string]struct {
		change       string // the file's content from the second piece on
		server       string
		puts, pieces int
	}{
		"appended to":      {big + "appended", big, 0, 5},
		"rewritten":        {upper, upper, 1, 2},
		"got shorter":      {big[:12], "<absent>", 1, 2},
		"appended rewrite": {upper + "appended", upper + "appended", 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			c := newChunks(t)
			c.T = t
			c.write("big", big)
			c.before = func(_ http.ResponseWriter, q *http.Request) bool {
				if strings.HasSuffix(q.URL.Path, "/00002") {
					c.write("big", test.change)
				}
				return false
			}
			c.sync()
			c.mu.Lock()
			c.before = nil
			c.mu.Unlock()
			pieces := len(slices.DeleteFunc(slices.Clone(c.log), func(s string) bool { return !strings.HasPrefix(s, "PUT ") }))
			if c.dav.read("big") != test.server || c.singlePuts() < test.puts || pieces != test.pieces || len(c.folders) != 0 {
				t.Fatal(c.dav.read("big"), c.log, c.dav.log, c.folders)
			}
			if test.puts == 0 && c.singlePuts() != 0 {
				t.Fatal(c.dav.log)
			}
			c.mustSync()
			c.wantServer(test.change)
			c.wantConflicts()
		})
	}
}

func TestChunksOnKaliumStorage(t *testing.T) {
	c := newChunks(t)
	c.version = `{"product":"KaliumStorage","version":"2.0.0"}`
	c.write("big", big)
	c.mustSync()
	c.wantServer(big)
	if len(c.log) == 0 || c.singlePuts() != 0 {
		t.Fatal(c.log, c.dav.log)
	}
}

// Without a guarded last step the file goes with one PUT, as before.
func TestSinglePutWhereChunksAreNotSafe(t *testing.T) {
	for name, server := range map[string]struct {
		version string
		theming bool
	}{
		"old goFileServer that says Nextcloud": {`{}`, false},
		"Nextcloud, new file":                  {`{}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			c := newChunks(t)
			c.T = t
			c.version, c.theming = server.version, server.theming
			c.write("big", big)
			c.mustSync()
			c.wantServer(big)
			if len(c.log) != 0 || c.singlePuts() != 1 {
				t.Fatal(c.log, c.dav.log)
			}
		})
	}
	t.Run("no chunking", func(t *testing.T) {
		smallTransfers(t)
		r := newRig(t)
		r.write("big", big)
		r.mustSync()
		if r.dav.read("big") != big || slices.ContainsFunc(r.dav.log, func(s string) bool { return strings.HasPrefix(s, "MKCOL") }) {
			t.Fatal(r.dav.log)
		}
	})
	t.Run("refused chunk", func(t *testing.T) {
		c := newChunks(t)
		c.T = t
		c.before = func(w http.ResponseWriter, q *http.Request) bool {
			if q.Method == "PUT" {
				w.WriteHeader(507)
				return true
			}
			return false
		}
		c.write("big", big)
		c.mustSync()
		c.wantServer(big)
		if c.singlePuts() != 1 || len(c.folders) != 0 {
			t.Fatal(c.log, c.dav.log)
		}
	})
}

func TestNextcloudChunkedUpdate(t *testing.T) {
	c := newChunks(t)
	c.version, c.theming = `{}`, true
	c.write("big", "old")
	c.mustSync()
	c.write("big", big)
	var condition string
	c.before = func(_ http.ResponseWriter, q *http.Request) bool {
		if q.Method == "MOVE" {
			condition = q.Header.Get("If") + "|" + q.Header.Get("If-Match")
		}
		return false
	}
	c.mustSync()
	c.wantServer(big)
	if !strings.HasPrefix(condition, "<"+davRoot+"/big> ([\"") || !strings.HasSuffix(condition, "\"])|") {
		t.Fatal(condition)
	}
}

func TestAccountRemovalDeletesPartials(t *testing.T) {
	for name, remove := range map[string]func(*rig) error{
		"window": func(r *rig) error { return (Service{}).RemoveAccount(r.a.ID, false) },
		"cli":    func(r *rig) error { return cliRemoveAccount(context.Background(), []string{"remove-account", r.a.ID}) },
	} {
		t.Run(name, func(t *testing.T) {
			r := interrupted(t)
			r.write("mine", "kept")
			r.check(remove(r))
			if p := r.partials(); len(p) != 0 || r.read("mine") != "kept" {
				t.Fatal(p, r.read("mine"))
			}
		})
	}
}
