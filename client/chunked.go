package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

// Files larger than chunkThreshold upload in pieces (Nextcloud "chunked upload v2"), so that the next attempt sends only
// the pieces that the server does not have yet. Variables so tests can use small files.
var (
	chunkThreshold int64 = 20 << 20
	chunkSize      int64 = 10 << 20 // Nextcloud wants at least 5 MiB for all pieces but the last
)

const maxChunks = 10000

// errAssembling means that the server accepted the upload but did not confirm the file.
var errAssembling = errors.New("the server is still putting the upload together; the next sync checks it")

// errNoChunks means that the file has to go with a single PUT.
var errNoChunks = errors.New("chunked upload is not possible")

type chunkServer int

const (
	noChunks chunkServer = iota
	goFileChunks
	nextcloudChunks
)

// chunkServerFor says whether and how the server of a takes chunked uploads with a guarded last step.
// Anything unknown is noChunks: a server that ignores the condition would overwrite another writer's version.
func chunkServerFor(ctx context.Context, c *http.Client, a Account, pwd []byte) chunkServer {
	server, err := url.Parse(a.Server)
	if err != nil || a.Server == "" {
		return noChunks
	}
	limited, cancel := context.WithTimeout(ctx, serverVersionTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodGet, server.JoinPath("ocs/v2.php/cloud/capabilities").String()+"?format=json", nil)
	if err != nil {
		return noChunks
	}
	req.SetBasicAuth(a.Username, string(pwd))
	req.Header.Set("OCS-APIRequest", "true")
	res, err := c.Do(req)
	if err != nil {
		return noChunks
	}
	defer res.Body.Close()
	var answer struct {
		OCS struct {
			Data struct {
				Capabilities struct {
					Dav     struct{ Chunking string }
					Theming *struct{ Name string }
				}
			}
		}
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer) != nil {
		return noChunks
	}
	capabilities := answer.OCS.Data.Capabilities
	if capabilities.Dav.Chunking != "1.0" {
		return noChunks
	}
	version, err := serverVersion(a)
	switch {
	case err != nil:
		return noChunks
	case strings.HasPrefix(version, "KaliumStorage "), strings.HasPrefix(version, "goFileServer "):
		return goFileChunks
	// Older goFileServer calls itself Nextcloud too, but has no theming.
	case strings.HasPrefix(version, "Reports itself as Nextcloud ") && capabilities.Theming != nil:
		return nextcloudChunks
	}
	return noChunks
}

// chunkCondition returns the header that makes the final MOVE fail when the destination is no longer what etag names.
// ok is false when the server has no safe one, so the file has to go with a single PUT.
func chunkCondition(kind chunkServer, destination *url.URL, etag string) (name, value string, ok bool) {
	switch {
	case kind == goFileChunks && etag == "*":
		return "If-None-Match", "*", true
	case kind == goFileChunks && etag != "":
		return "If-Match", etag, true
	// Nextcloud applies If-Match to the source of a MOVE, and has nothing safe for a new file.
	case kind == nextcloudChunks && strongETag(etag):
		return "If", "<" + destination.EscapedPath() + "> ([" + etag + "])", true
	}
	return "", "", false
}

// uploadsURL returns the upload folder for id that belongs to the files URL destination.
func uploadsURL(destination *url.URL, username, id string) (string, bool) {
	before, _, ok := strings.Cut(destination.EscapedPath(), "/remote.php/dav/files/"+url.PathEscape(username)+"/")
	if !ok {
		return "", false
	}
	u := *destination
	u.RawPath = before + "/remote.php/dav/uploads/" + url.PathEscape(username) + "/" + id
	decoded, err := url.PathUnescape(u.RawPath)
	u.Path, u.RawQuery = decoded, ""
	return u.String(), err == nil
}

// putChunked is put for a large file. It returns errNoChunks when the caller has to send a single PUT instead.
//
// A file that changes in a way that a piece no longer matches sum also gets errNoChunks, so that the single PUT treats it
// as it does any file that changes while it is sent. A file that only grows keeps matching: the announced prefix is sent.
//
// The upload folder is named after the destination and the content, and a piece is sent only when its bytes are those of
// the content with the hash sum. So every piece that is already there, from this or an earlier run, can be left alone.
func putChunked(parent context.Context, c *http.Client, a Account, pwd []byte, remote, etag, sum string, f *os.File, info os.FileInfo, progress func(int64, int64, bool)) (string, fileStat, error) {
	fail := func(err error) (string, fileStat, error) { return "", fileStat{}, err }
	destination, err := url.Parse(remote)
	if err != nil {
		return fail(errNoChunks)
	}
	condition, value, ok := chunkCondition(chunkServerFor(parent, c, a, pwd), destination, etag)
	if !ok {
		return fail(errNoChunks)
	}
	size := info.Size()
	piece := max(chunkSize, (size+maxChunks-1)/maxChunks)
	id := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d\x00%s\x00%d", remote, size, info.ModTime().UnixNano(), sum, piece))
	folder, ok := uploadsURL(destination, a.Username, "kaliumdrive-"+hex.EncodeToString(id[:20]))
	if !ok {
		return fail(errNoChunks)
	}

	// Read everything once first: it shows that the file still has the hash sum, and what each piece has to be.
	buffer := make([]byte, piece)
	read := func(offset int64) ([]byte, error) {
		data := buffer[:min(piece, size-offset)]
		if _, err := f.ReadAt(data, offset); errors.Is(err, io.EOF) {
			return nil, errNoChunks // it got shorter
		} else if err != nil {
			return nil, err
		}
		return data, nil
	}
	digest := sha256.New()
	var pieces [][sha256.Size]byte
	for offset := int64(0); offset < size; offset += piece {
		if err := parent.Err(); err != nil {
			return fail(err)
		}
		data, err := read(offset)
		if err != nil {
			return fail(err)
		}
		digest.Write(data)
		pieces = append(pieces, sha256.Sum256(data))
	}
	if hex.EncodeToString(digest.Sum(nil)) != sum {
		return fail(errHashOutdated)
	}

	ctx, touch, done := stallGuard(parent)
	defer done()
	discard := func() {
		_ = deleteRemote(context.WithoutCancel(parent), c, a, pwd, folder, "")
	}
	// send makes one request of the upload and returns its answer when the status is one of want.
	send := func(method, target string, body io.Reader, length int64, header http.Header, want ...int) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, target, body)
		if err != nil {
			return nil, err
		}
		req.ContentLength = length
		req.Header = header
		req.Header.Set("Destination", remote)
		req.Header.Set("OC-Total-Length", strconv.FormatInt(size, 10))
		req.SetBasicAuth(a.Username, string(pwd))
		res, err := c.Do(req)
		if err != nil {
			return nil, stalled(err, parent, ctx)
		}
		res.Body.Close()
		for _, code := range want {
			if res.StatusCode == code {
				return res, nil
			}
		}
		switch res.StatusCode {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict,
			http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusNotImplemented, http.StatusInsufficientStorage:
			// The single PUT has the same guard and reports a real problem itself.
			discard()
			return nil, errNoChunks
		}
		return nil, statusError(method, target, res)
	}

	res, err := send("MKCOL", folder, nil, 0, http.Header{}, http.StatusCreated, http.StatusMethodNotAllowed)
	if err != nil {
		return fail(err)
	}
	present := map[string]int64{}
	if res.StatusCode == http.StatusMethodNotAllowed { // an earlier attempt made it
		rows, err := propfind(ctx, c, a, pwd, ensureSlash(folder), "1")
		if err != nil {
			return fail(stalled(err, parent, ctx))
		}
		for _, row := range rows {
			prop, ok := row.prop()
			href, err := url.Parse(row.Href)
			if !ok || err != nil || prop.Resource.Collection != nil {
				continue
			}
			if n, err := strconv.ParseInt(strings.TrimSpace(prop.Length), 10, 64); err == nil {
				present[path.Base(href.Path)] = n
			}
		}
	}
	report := func(sent int64) {
		if progress != nil {
			progress(sent, size, false)
		}
	}
	for i, want := range pieces {
		offset := int64(i) * piece
		length := min(piece, size-offset)
		name := fmt.Sprintf("%05d", i+1)
		if n, ok := present[name]; ok && n == length {
			report(offset + length)
			continue
		}
		data, err := read(offset)
		if err == nil && sha256.Sum256(data) != want {
			err = errNoChunks
		}
		if err != nil {
			discard()
			return fail(err)
		}
		touch(stallTimeout)
		body := &progressReader{r: bytes.NewReader(data), total: length, touch: func() { touch(stallTimeout) },
			cb: func(n, _ int64, _ bool) { report(offset + n) }}
		if _, err := send(http.MethodPut, folder+"/"+name, io.NopCloser(body), length, http.Header{}, http.StatusCreated, http.StatusNoContent, http.StatusOK); err != nil {
			return fail(err)
		}
	}
	header := http.Header{}
	header.Set(condition, value)
	header.Set("OC-Checksum", "SHA256:"+sum)
	if modified := info.ModTime().Unix(); modified > 0 {
		header.Set("X-OC-MTime", strconv.FormatInt(modified, 10))
	}
	// The server now checks the pieces and copies them into the file. Allow for a slow disk: 2 MiB per second.
	touch(stallTimeout + time.Duration(size>>21)*time.Second)
	res, err = send("MOVE", folder+"/.file", nil, 0, header, http.StatusCreated, http.StatusNoContent, http.StatusAccepted, http.StatusPreconditionFailed)
	switch {
	case err != nil:
		return fail(err)
	case res.StatusCode == http.StatusPreconditionFailed:
		discard()
		return fail(errPrecondition)
	case res.StatusCode == http.StatusAccepted:
		return fail(errAssembling)
	}
	if progress != nil {
		progress(size, size, true)
	}
	newETag := res.Header.Get("ETag")
	if newETag == "" {
		newETag = res.Header.Get("OC-ETag")
	}
	if newETag == "" {
		// shortcut: as after a PUT without an ETag, this HEAD can name another writer's version.
		if newETag, err = head(ctx, c, a, pwd, remote); err != nil {
			return fail(err)
		}
	}
	return newETag, fileStat{size, info.ModTime().UnixNano(), sum}, nil
}
