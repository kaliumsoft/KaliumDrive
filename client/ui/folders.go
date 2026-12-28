package ui

import (
	"net/url"
	"strings"

	"kaliumdrive/client"
)

// serverPath is the folder of f below the account root, "" for the root itself.
func serverPath(f client.Mapping) (u *url.URL, below string, ok bool) {
	u, err := url.Parse(f.Remote)
	if err != nil {
		return nil, "", false
	}
	_, below, found := strings.Cut(u.EscapedPath(), "/remote.php/dav/files/")
	if !found {
		return nil, "", false
	}
	_, below, _ = strings.Cut(below, "/") // the user name
	below, err = url.PathUnescape(strings.TrimSuffix(below, "/"))
	return u, below, err == nil
}

// folderName names a sync folder by its path on the server, below the account root: "/" for the
// root itself. With accounts on more than one server it ends in the server.
func folderName(accounts []client.Account, f client.Mapping) string {
	u, name, ok := serverPath(f)
	if !ok {
		return fallbackName(f)
	}
	if name == "" {
		name = "/"
	}
	origins := map[string]bool{}
	for _, a := range accounts {
		if s, err := url.Parse(strings.TrimSpace(a.Server)); err == nil {
			origins[origin(s)] = true
		}
	}
	if len(origins) > 1 {
		name += " - " + origin(u)
	}
	return name
}

func fallbackName(f client.Mapping) string {
	if f.RemoteLabel != "" {
		return f.RemoteLabel
	}
	return f.Remote
}

// origin is the scheme, host and port of u, without a default port.
func origin(u *url.URL) string {
	host := strings.ToLower(u.Host)
	if port := u.Port(); port == "" || (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		host = strings.TrimSuffix(host, ":"+port)
	}
	return u.Scheme + "://" + host
}

// accountName names an account where there is no block around it.
func accountName(a client.Account) string {
	name := a.Username + " @ " + a.Server
	if a.Alias != "" {
		name = a.Alias + " · " + name
	}
	return name
}
