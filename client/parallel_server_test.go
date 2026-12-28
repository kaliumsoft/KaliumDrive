package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestNextRunnable(t *testing.T) {
	folder := func(id, remote, local string) Mapping {
		return Mapping{ID: id, Remote: "https://files.example.org/dav/" + remote, Local: local}
	}
	docs := folder("docs", "Docs", "/sync/docs")
	music := folder("music", "Music", "/sync/music")
	for _, c := range []struct {
		name     string
		waiting  Mapping
		parallel bool
		running  []Mapping
		want     bool
	}{
		{"nothing runs", docs, false, nil, true},
		{"one at a time", music, false, []Mapping{docs}, false},
		{"same server", music, true, []Mapping{docs}, true},
		{"a name that starts the same", folder("x", "Docs2", "/sync/x"), true, []Mapping{docs}, true},
		{"the same folder", docs, true, []Mapping{docs}, false},
		{"inside on the server", folder("x", "Docs/sub", "/sync/x"), true, []Mapping{docs}, false},
		{"around on the server", folder("x", "", "/sync/x"), true, []Mapping{docs}, false},
		{"other case and default port", Mapping{ID: "x", Remote: "https://FILES.example.org:443/dav/docs", Local: "/sync/x"}, true, []Mapping{docs}, false},
		{"inside on disk", folder("x", "Other", "/sync/docs/sub"), true, []Mapping{docs}, false},
		{"inside on disk, other server", Mapping{ID: "x", Remote: "https://two.example.org/a", Local: "/sync/docs/sub"}, true, []Mapping{docs}, false},
		{"the server is full", folder("x", "x", "/sync/x"), true, []Mapping{docs, music, folder("p", "p", "/sync/p")}, false},
		{"another server", Mapping{ID: "x", Remote: "https://two.example.org/a", Local: "/sync/x"}, true, []Mapping{docs, music, folder("p", "p", "/sync/p")}, true},
	} {
		if got := nextRunnable(c.parallel, []Mapping{c.waiting}, c.running) == 0; got != c.want {
			t.Errorf("%s: runs %v, want %v", c.name, got, c.want)
		}
	}
}

// Two folders of one server sync together when Parallel is on, in the desktop queue and on the command line.
// Folders that share files never do.
func TestFoldersOfOneServerSyncTogether(t *testing.T) {
	for _, c := range []struct {
		name     string
		parallel bool
		folders  []string // on the server
		together int      // the most that run at once
	}{
		{"parallel", true, []string{"one", "two"}, 2},
		{"off", false, []string{"one", "two"}, 1},
		{"overlapping", true, []string{"one", "one/sub"}, 1},
		{"cap", true, []string{"one", "two", "three", "four"}, MaxFoldersPerServer},
	} {
		for _, way := range []string{"desktop", "command line"} {
			t.Run(c.name+" "+way, func(t *testing.T) {
				isolateConfig(t)
				ctx := context.Background()
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				// Every run asks the server first: hold that answer to see how many get there at once.
				var mu sync.Mutex
				var held, most int
				release := make(chan struct{})
				var hold bool
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					wait := hold
					if wait {
						held++
						most = max(most, held)
					}
					mu.Unlock()
					if wait {
						<-release
						mu.Lock()
						held--
						mu.Unlock()
					}
					w.WriteHeader(207)
					w.Write([]byte(`<multistatus xmlns="DAV:"><response><href>` + r.URL.EscapedPath() + `</href></response></multistatus>`))
				}))
				defer srv.Close()
				must(addAccount(ctx, srv.URL, "test", "secret"))
				as, err := accounts(ctx)
				must(err)
				defer deleteCredential(as[0].ID)
				for i, remote := range c.folders {
					must(addMapping(ctx, as[0].ID, remote, t.TempDir()+strconv.Itoa(i)))
				}
				must((Service{}).SetParallel(c.parallel))
				defer func() {
					desktop.Lock()
					desktop.parallel = true
					clear(desktop.status)
					desktop.Unlock()
				}()
				mu.Lock()
				hold = true
				mu.Unlock()

				finished := make(chan error, 1)
				if way == "desktop" {
					_, err := desktop.enqueue(ctx, "")
					must(err)
					go func() {
						if left := desktop.wait(time.Minute); left != 0 {
							t.Error("runs left:", left)
						}
						finished <- nil
					}()
				} else {
					go func() {
						_, err := syncAllWithOptions(ctx, syncOptions{})
						finished <- err
					}()
				}
				// Let the runs arrive one group at a time.
				arrived := func() int {
					mu.Lock()
					defer mu.Unlock()
					return held
				}
				for range 500 {
					if arrived() >= c.together {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				time.Sleep(100 * time.Millisecond) // one too many would arrive now
				close(release)
				must(<-finished)
				mu.Lock()
				defer mu.Unlock()
				if most != c.together {
					t.Fatalf("%d folders ran at once, want %d", most, c.together)
				}
			})
		}
	}
}
