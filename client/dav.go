package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

type davResponse struct {
	Href   string        `xml:"href"`
	Status string        `xml:"status"`
	Props  []davPropstat `xml:"propstat"`
}
type davPropstat struct {
	Status string  `xml:"status"`
	Prop   davProp `xml:"prop"`
}

// statusOK reports whether a WebDAV status line such as "HTTP/1.1 200 OK" is a 2xx. An empty line counts as OK.
func statusOK(line string) bool {
	f := strings.Fields(line)
	if len(f) == 0 {
		return true
	}
	if len(f) < 2 {
		return false
	}
	code, err := strconv.Atoi(f[1])
	return err == nil && code >= 200 && code < 300
}

// prop returns the properties of the first successful propstat. ok is false when the server
// reported an error for this entry, or sent no properties: the listing is then not trustworthy.
func (r davResponse) prop() (davProp, bool) {
	if !statusOK(r.Status) {
		return davProp{}, false
	}
	for _, ps := range r.Props {
		if statusOK(ps.Status) {
			return ps.Prop, true
		}
	}
	return davProp{}, false
}

type davProp struct {
	ETag     string `xml:"getetag"`
	Resource struct {
		Collection *struct{} `xml:"collection"`
	} `xml:"resourcetype"`
	Length    string   `xml:"getcontentlength"`
	Checksums []string `xml:"checksums>checksum"`
}

// remoteFile is one file or folder in a listing. Rel is relative to the sync folder; its own root has "".
type remoteFile struct {
	URL  string
	Rel  string
	ETag string
	Dir  bool
	// Size and Checksum are what the server says about a file: -1 and "" when it says nothing.
	Size     int64
	Checksum string
}

// davTransport keeps a connection for each listing or download worker: the default keeps 2, so most requests opened a new one.
func davTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = listWorkers * MaxFoldersPerServer
	return t
}

var davClient = &http.Client{
	Transport:     countingTransport{davTransport()},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// httpClientForProxy returns an HTTP client that uses the given proxy settings and trusts
// the account's approved TLS certificates. proxyType is "none", "system", "http", or "socks5".
func httpClientForProxy(ctx context.Context, accountID, proxyType, proxyHost string, proxyPort int, proxyUser, proxyPassword string, proxyNeedsAuth bool) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = listWorkers * MaxFoldersPerServer

	switch proxyType {
	case "system":
		t.Proxy = http.ProxyFromEnvironment
	case "http":
		host := proxyHost
		if proxyPort > 0 {
			host = net.JoinHostPort(proxyHost, strconv.Itoa(proxyPort))
		}
		proxyURL := &url.URL{Scheme: "http", Host: host}
		if proxyUser != "" || proxyNeedsAuth {
			proxyURL.User = url.UserPassword(proxyUser, proxyPassword)
		}
		t.Proxy = http.ProxyURL(proxyURL)
	case "socks5":
		var auth *proxy.Auth
		if proxyUser != "" || proxyNeedsAuth {
			auth = &proxy.Auth{User: proxyUser, Password: proxyPassword}
		}
		dialer, err := proxy.SOCKS5("tcp", net.JoinHostPort(proxyHost, strconv.Itoa(proxyPort)), auth, proxy.Direct)
		if err != nil {
			// Fall back to no proxy if SOCKS5 setup fails
			break
		}
		t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.Dial(network, addr)
		}
	}

	tlsConfig, err := tlsConfigForAccount(ctx, accountID)
	if err == nil {
		t.TLSClientConfig = tlsConfig
	}

	return &http.Client{
		Transport:     countingTransport{t},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// sslError is returned when a TLS certificate cannot be verified and has not been approved by the user.
type sslError struct {
	accountID string
	certs     []*x509.Certificate
	errs      []error
}

func (e *sslError) Error() string {
	if len(e.errs) > 0 {
		return e.errs[0].Error()
	}
	return "TLS certificate verification failed"
}

// Approved certs are stored in settings.db under registry_state with key "approved_cert_<accountID>".
// Value is a comma-separated list of base64-encoded DER certificates.

func storeApprovedCert(ctx context.Context, accountID string, certDER []byte) error {
	db, e := openDB(ctx)
	if e != nil {
		return e
	}
	defer db.Close()
	key := "approved_cert_" + accountID
	var existing string
	err := db.QueryRowContext(ctx, "SELECT value FROM registry_state WHERE key=?", key).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		existing = ""
	} else if err != nil {
		return err
	}
	b64 := base64.StdEncoding.EncodeToString(certDER)
	if existing != "" {
		b64 = existing + "," + b64
	}
	_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO registry_state(key,value) VALUES(?,?)", key, b64)
	return err
}

func loadApprovedCerts(ctx context.Context, accountID string) ([][]byte, error) {
	db, e := openDB(ctx)
	if e != nil {
		return nil, e
	}
	defer db.Close()
	var existing string
	err := db.QueryRowContext(ctx, "SELECT value FROM registry_state WHERE key=?", "approved_cert_"+accountID).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	parts := strings.Split(existing, ",")
	out := make([][]byte, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		der, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			continue
		}
		out = append(out, der)
	}
	return out, nil
}

// storePendingSSLCert saves a certificate DER that awaits user approval.
func storePendingSSLCert(ctx context.Context, accountID string, certDER []byte) error {
	db, e := openDB(ctx)
	if e != nil {
		return e
	}
	defer db.Close()
	key := "ssl_pending_" + accountID
	var existing string
	err := db.QueryRowContext(ctx, "SELECT value FROM registry_state WHERE key=?", key).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		existing = ""
	} else if err != nil {
		return err
	}
	b64 := base64.StdEncoding.EncodeToString(certDER)
	if existing != "" {
		b64 = existing + "," + b64
	}
	_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO registry_state(key,value) VALUES(?,?)", key, b64)
	return err
}

// loadPendingSSLCerts returns the base64-encoded DER certificates awaiting user approval.
func loadPendingSSLCerts(ctx context.Context, accountID string) ([]string, error) {
	db, e := openDB(ctx)
	if e != nil {
		return nil, e
	}
	defer db.Close()
	var existing string
	err := db.QueryRowContext(ctx, "SELECT value FROM registry_state WHERE key=?", "ssl_pending_"+accountID).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	parts := strings.Split(existing, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

// approvePendingSSLCert moves certificate at index from pending to approved, then removes it from pending.
func approvePendingSSLCert(ctx context.Context, accountID string, certIndex int) error {
	certs, err := loadPendingSSLCerts(ctx, accountID)
	if err != nil {
		return err
	}
	if certIndex < 0 || certIndex >= len(certs) {
		return errors.New("certificate index out of range")
	}
	der, err := base64.StdEncoding.DecodeString(certs[certIndex])
	if err != nil {
		return err
	}
	if err := storeApprovedCert(ctx, accountID, der); err != nil {
		return err
	}
	// Remove from pending.
	remaining := append(certs[:certIndex], certs[certIndex+1:]...)
	db, e := openDB(ctx)
	if e != nil {
		return e
	}
	defer db.Close()
	key := "ssl_pending_" + accountID
	if len(remaining) == 0 {
		_, err = db.ExecContext(ctx, "DELETE FROM registry_state WHERE key=?", key)
	} else {
		_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO registry_state(key,value) VALUES(?,?)", key, strings.Join(remaining, ","))
	}
	return err
}

// tlsConfigForAccount returns a TLS config that trusts approved certs and reports unverifiable ones as sslError.
func tlsConfigForAccount(ctx context.Context, accountID string) (*tls.Config, error) {
	approvedDER, err := loadApprovedCerts(ctx, accountID)
	if err != nil {
		return nil, err
	}
	approved := make([]*x509.Certificate, 0, len(approvedDER))
	for _, der := range approvedDER {
		cert, err := x509.ParseCertificate(der)
		if err == nil {
			approved = append(approved, cert)
		}
	}
	return &tls.Config{
		InsecureSkipVerify: true, // we do our own verification in VerifyPeerCertificate
		VerifyPeerCertificate: func(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error {
			// If the normal verification succeeded, all good.
			if len(verifiedChains) > 0 {
				return nil
			}
			// Check if any of the raw certs are approved.
			for _, raw := range rawCerts {
				cert, err := x509.ParseCertificate(raw)
				if err != nil {
					continue
				}
				for _, a := range approved {
					if cert.Equal(a) {
						return nil
					}
				}
			}
			// Build sslError from the raw certs.
			certs := make([]*x509.Certificate, 0, len(rawCerts))
			errs := make([]error, 0, len(rawCerts))
			for _, raw := range rawCerts {
				cert, err := x509.ParseCertificate(raw)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				certs = append(certs, cert)
				errs = append(errs, errors.New("certificate not approved by user"))
			}
			return &sslError{accountID: accountID, certs: certs, errs: errs}
		},
	}, nil
}

func (Service) RemoteFolders(accountID, relative string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	all, err := accounts(ctx)
	if err != nil {
		return nil, err
	}
	for _, account := range all {
		if account.ID != accountID {
			continue
		}
		target, err := remoteFolderURL(account, relative)
		if err != nil {
			return nil, err
		}
		pwd, err := loadCredential(account.ID)
		if err != nil {
			return nil, err
		}
		defer clear(pwd)
		target = ensureSlash(target)
		c := davClient
		if account.ProxyType != "" && account.ProxyType != "none" {
			c = httpClientForProxy(ctx, account.ID, account.ProxyType, account.ProxyHost, account.ProxyPort, account.ProxyUser, account.ProxyPassword, account.ProxyNeedsAuth)
		}
		entries, _, err := listFolder(ctx, c, account, pwd, target, target)
		if err != nil {
			return nil, err
		}
		names := []string{}
		for _, r := range entries {
			if r.Dir && !strings.Contains(r.Rel, "/") && strings.TrimSpace(r.Rel) == r.Rel {
				names = append(names, r.Rel)
			}
		}
		slices.Sort(names)
		return slices.Compact(names), nil
	}
	return nil, errors.New("account does not exist")
}

// listWorkers bounds concurrent depth-one PROPFIND requests during a recursive listing.
const listWorkers = 4

// requestTimeout stops one stalled directory listing, or another request without a file, from blocking the whole run.
const requestTimeout = 3 * time.Minute

// folderList is the answer of the server for one folder.
type folderList struct {
	folder  remoteFile
	entries []remoteFile
	err     error
}

// listPool starts listWorkers goroutines that list the folders sent to ask. The caller has at most listWorkers folders
// without an answer read, so neither side ever waits to send. stop cancels the requests and ends the goroutines.
func listPool(ctx context.Context, c *http.Client, a Account, pwd []byte, root string) (ask chan<- remoteFile, answers <-chan folderList, stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	jobs, done := make(chan remoteFile, listWorkers), make(chan folderList, listWorkers)
	var wg sync.WaitGroup
	for range listWorkers {
		wg.Go(func() {
			for folder := range jobs {
				entries, _, err := listFolder(ctx, c, a, pwd, root, ensureSlash(folder.URL))
				done <- folderList{folder, entries, err}
			}
		})
	}
	return jobs, done, func() {
		cancel()
		close(jobs)
		wg.Wait()
	}
}

// listFolder returns what is directly inside the folder at target, with paths relative to root, and the folder's own ETag.
// A failed or missing entry makes the whole list an error: what a list leaves out would look deleted.
func listFolder(ctx context.Context, c *http.Client, a Account, pwd []byte, root, target string) ([]remoteFile, string, error) {
	rows, err := propfind(ctx, c, a, pwd, target, "1")
	if err != nil {
		return nil, "", err
	}
	base, err := url.Parse(root)
	if err != nil {
		return nil, "", err
	}
	current, err := url.Parse(target)
	if err != nil {
		return nil, "", err
	}
	entries := make([]remoteFile, 0, len(rows))
	etag, sawSelf := "", false
	for _, r := range rows {
		prop, ok := r.prop()
		if !ok {
			return nil, "", fmt.Errorf("incomplete listing of %s: no usable properties for %q (%s)", target, r.Href, strings.TrimSpace(r.Status))
		}
		item, err := current.Parse(r.Href)
		if err != nil {
			return nil, "", err
		}
		isDir := prop.Resource.Collection != nil
		if sameURL(item, current) {
			if !isDir {
				return nil, "", fmt.Errorf("remote path is no longer a folder: %s", target)
			}
			etag, sawSelf = prop.ETag, true
			continue
		}
		rel, err := relativeURL(base, item)
		if err != nil {
			return nil, "", err
		}
		size, err := strconv.ParseInt(strings.TrimSpace(prop.Length), 10, 64)
		if err != nil || size < 0 {
			size = -1
		}
		entries = append(entries, remoteFile{item.String(), rel, prop.ETag, isDir, size, strings.Join(prop.Checksums, " ")})
	}
	if !sawSelf {
		return nil, "", fmt.Errorf("incomplete listing of %s: server did not describe the folder itself", target)
	}
	return entries, etag, nil
}

func propfind(ctx context.Context, c *http.Client, a Account, pwd []byte, target, depth string) ([]davResponse, error) {
	body := `<?xml version="1.0"?><d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns"><d:prop>` +
		`<d:getetag/><d:resourcetype/><d:getcontentlength/><oc:checksums/></d:prop></d:propfind>`
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "PROPFIND", target, strings.NewReader(body))
	if e != nil {
		return nil, e
	}
	req.SetBasicAuth(a.Username, string(pwd))
	req.Header.Set("Depth", depth)
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	res, e := c.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 207 {
		return nil, statusError("PROPFIND", target, res)
	}
	return decodeMultistatus(netReader{res.Body, target})
}

// Resource limits for one directory listing. The body streams, so the total size is unbounded;
// each entry and the entry count are not.
const (
	maxListingEntryBytes = 1 << 20
	maxListingEntries    = 5_000_000
)

type entryLimit struct {
	r io.Reader
	n int64
}

func (l *entryLimit) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.n += int64(n)
	if l.n > maxListingEntryBytes {
		return n, fmt.Errorf("directory listing entry larger than %s", formatBytes(maxListingEntryBytes))
	}
	return n, err
}

// decodeMultistatus reads responses one at a time, so a very large folder needs no single large buffer.
func decodeMultistatus(r io.Reader) ([]davResponse, error) {
	lim := &entryLimit{r: r}
	dec := xml.NewDecoder(lim)
	var out []davResponse
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "response" {
			var resp davResponse
			if err := dec.DecodeElement(&resp, &se); err != nil {
				return nil, err
			}
			if len(out) >= maxListingEntries {
				return nil, fmt.Errorf("directory has more than %d entries", maxListingEntries)
			}
			out = append(out, resp)
			lim.n = 0
		}
	}
}

func deleteRemote(ctx context.Context, c *http.Client, a Account, pwd []byte, remote, etag string) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodDelete, remote, nil)
	if e != nil {
		return e
	}
	req.SetBasicAuth(a.Username, string(pwd))
	if etag != "" {
		req.Header.Set("If-Match", etag)
	}
	res, e := c.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusPreconditionFailed {
		return errPrecondition
	}
	if res.StatusCode == http.StatusNotFound {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return statusError("DELETE", remote, res)
	}
	return nil
}
func head(ctx context.Context, c *http.Client, a Account, pwd []byte, target string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if e != nil {
		return "", e
	}
	req.SetBasicAuth(a.Username, string(pwd))
	res, e := c.Do(req)
	if e != nil {
		return "", e
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", statusError("HEAD", target, res)
	}
	return res.Header.Get("ETag"), nil
}

func childURL(root, rel string) (string, error) {
	u, e := url.Parse(root)
	if e != nil {
		return "", e
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	base := strings.TrimRight(u.EscapedPath(), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("invalid remote path %q", rel)
		}
		base += "/" + url.PathEscape(part)
	}
	u.RawPath = base
	decoded, e := url.PathUnescape(base)
	if e != nil {
		return "", e
	}
	u.Path = decoded
	return u.String(), nil
}
func relativeURL(root, item *url.URL) (string, error) {
	if !strings.EqualFold(root.Scheme, item.Scheme) || !strings.EqualFold(root.Host, item.Host) {
		return "", fmt.Errorf("server returned a URL outside the configured server: %s", item)
	}
	rel, ok := strings.CutPrefix(item.Path, strings.TrimSuffix(root.Path, "/")+"/")
	if !ok {
		return "", fmt.Errorf("server returned path outside remote root: %s", item)
	}
	rel = strings.TrimSuffix(rel, "/")
	for part := range strings.SplitSeq(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("invalid remote path %q", rel)
		}
	}
	return rel, nil
}
func sameURL(a, b *url.URL) bool {
	return a.Host == b.Host && strings.TrimSuffix(a.Path, "/") == strings.TrimSuffix(b.Path, "/")
}
func ensureSlash(s string) string {
	if strings.HasSuffix(s, "/") {
		return s
	}
	return s + "/"
}
