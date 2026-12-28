package client

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kaliumdrive/filelock"
)

// A download of a file larger than smallDownload that has a strong ETag leaves its bytes behind when it is stopped or
// fails, and the next attempt asks only for the rest. The partial's name is bound to the file's URL and ETag, so another
// version never continues it. While it is written it has a different name: a partial of a process that was killed is
// never continued, as nothing says that all its bytes reached the disk.
const (
	partialPrefix = tempPrefix + "part-"
	openSuffix    = ".open"
	// partialMaxAge is how long an unfinished download stays on disk.
	partialMaxAge = 7 * 24 * time.Hour
)

// errNoResume means that the answer to a resumable request cannot be joined to what is here.
var errNoResume = errors.New("the server did not send the requested part of the file")

func strongETag(etag string) bool { return len(etag) > 2 && etag[0] == '"' && etag[len(etag)-1] == '"' }

func canResume(r remoteFile) bool { return r.Size > smallDownload && strongETag(r.ETag) }

func partialName(r remoteFile) string {
	sum := sha256.Sum256([]byte(r.URL + "\x00" + r.ETag))
	return partialPrefix + hex.EncodeToString(sum[:16])
}

// partial is the state of one resumable download.
type partial struct {
	size, offset int64
	etag         string
	f            *os.File
	digest       hash.Hash // of the offset bytes in f
	keep         bool      // the bytes in f are known to belong to etag
}

func (p *partial) reset() error {
	p.offset, p.keep = 0, false
	p.digest.Reset()
	if err := p.f.Truncate(0); err != nil {
		return err
	}
	_, err := p.f.Seek(0, io.SeekStart)
	return err
}

// fetchPartial downloads r into a partial file in dir, continuing an earlier attempt. On success the caller owns the
// returned file. On failure the bytes stay for the next attempt, unless they are of no use or the disk is full.
func fetchPartial(ctx context.Context, c *http.Client, a Account, pwd []byte, r remoteFile, dir string, progress func(int64, int64, bool)) (name string, modified time.Time, sum string, err error) {
	kept := filepath.Join(dir, partialName(r))
	open := kept + openSuffix // not the result: a failing return empties that before the deferred clean-up
	_ = os.Remove(open)
	if info, e := os.Lstat(kept); e == nil && info.Mode().IsRegular() && info.Size() < r.Size && time.Since(info.ModTime()) < partialMaxAge {
		_ = os.Rename(kept, open)
	}
	_ = os.Remove(kept)
	f, err := os.OpenFile(open, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return "", time.Time{}, "", err
	}
	p := &partial{size: r.Size, etag: r.ETag, f: f, digest: sha256.New()}
	complete := false
	defer func() {
		if complete {
			return
		}
		keep := p.keep && !filelock.DiskFull(err) && f.Sync() == nil
		info, e := f.Stat()
		if f.Close() == nil && keep && e == nil && info.Size() > 0 && os.Rename(open, kept) == nil {
			return
		}
		_ = os.Remove(open)
	}()
	if p.offset, err = io.Copy(p.digest, f); err != nil {
		return "", time.Time{}, "", err
	}
	p.keep = p.offset > 0
	for {
		resumed := p.offset > 0
		modified, err = fetchRemote(ctx, c, a, pwd, r.URL, r.ETag, io.MultiWriter(f, p.digest), p, progress)
		if err == nil && p.offset > 0 {
			// Two pieces were joined, so the result has to match what the server says about the whole file.
			resumed, err = true, checkJoined(ctx, open, p, r)
		}
		if resumed && errors.Is(err, errNoResume) {
			if err = p.reset(); err == nil {
				continue
			}
		}
		if err != nil {
			return "", time.Time{}, "", err
		}
		break
	}
	if err = f.Sync(); err != nil {
		p.keep = false
		return "", time.Time{}, "", err
	}
	complete = true
	if err = f.Close(); err != nil {
		_ = os.Remove(open)
		return "", time.Time{}, "", err
	}
	return open, modified, hex.EncodeToString(p.digest.Sum(nil)), nil
}

// checkJoined verifies the size of a resumed download and, when the listing has one, its checksum.
func checkJoined(ctx context.Context, name string, p *partial, r remoteFile) error {
	info, err := p.f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != r.Size {
		return errNoResume
	}
	if want := listedSum(r.Checksum, "SHA256", sha256.Size); want != "" {
		if want != hex.EncodeToString(p.digest.Sum(nil)) {
			return errNoResume
		}
	} else if want := listedSum(r.Checksum, "SHA1", sha1.Size); want != "" {
		own, err := fileSum(ctx, name, sha1.New())
		if err != nil {
			return err
		}
		if own != want {
			return errNoResume
		}
	}
	return nil
}

// resumablePartial reports whether the temp file d is a partial download that a later attempt can still continue.
func (s *syncRun) resumablePartial(d fs.DirEntry) bool {
	if !d.Type().IsRegular() || !strings.HasPrefix(d.Name(), partialPrefix) {
		return false
	}
	if s.partials == nil {
		s.partials = map[string]bool{}
		for _, r := range s.remote {
			if canResume(r) {
				s.partials[partialName(r)] = true
			}
		}
	}
	info, err := d.Info()
	return err == nil && s.partials[d.Name()] && time.Since(info.ModTime()) < partialMaxAge
}

// removePartials deletes unfinished downloads below root, for a folder that is not synced any more.
func removePartials(root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), partialPrefix) {
			_ = os.Remove(p)
		}
		return nil
	})
}
