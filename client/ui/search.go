package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// searchState is the search that the Search tab shows. It outlives the panel.
type searchState struct {
	term    *mygoui.Signal[string]
	groups  *mygoui.Signal[[]searchGroup] // one for each account asked
	version int                           // of the replies, so that a changed group is shown
	latest  int                           // the search whose replies count
}

// searchGroup is what one account answered.
type searchGroup struct {
	accountID, name, term string
	hits                  []client.SearchHit
	next, version         int
	busy                  bool
	failed                string
}

// Equal keeps the row of a group until a reply changes it.
func (g searchGroup) Equal(other searchGroup) bool { return g.version == other.version }

func newSearchState() *searchState {
	return &searchState{
		term:   mygoui.NewSignal(""),
		groups: mygoui.NewSignalFunc([]searchGroup(nil), func(a, b []searchGroup) bool { return slices.EqualFunc(a, b, searchGroup.Equal) }),
	}
}

func (s *searchState) start(accounts []client.Account) {
	term := strings.TrimSpace(s.term.Get())
	if term == "" || len(accounts) == 0 {
		return
	}
	s.latest++
	groups := make([]searchGroup, len(accounts))
	for i, a := range accounts {
		s.version++
		groups[i] = searchGroup{accountID: a.ID, name: accountName(a), term: term, version: s.version}
	}
	s.groups.Set(groups)
	for i := range groups {
		s.page(i)
	}
}

// page asks group i for its next results. All accounts are asked at once.
func (s *searchState) page(i int) {
	change := func(fn func(g *searchGroup)) searchGroup {
		groups := slices.Clone(s.groups.Get())
		fn(&groups[i])
		s.version++
		groups[i].version = s.version
		s.groups.Set(groups)
		return groups[i]
	}
	g := change(func(g *searchGroup) { g.busy, g.failed = true, "" })
	mine, svc := s.latest, service
	var err error
	async(func() (page client.SearchPage) {
		page, err = svc.Search(g.accountID, g.term, g.next)
		return page
	}, func(page client.SearchPage) {
		if mine != s.latest {
			return
		}
		change(func(g *searchGroup) {
			g.busy = false
			if err != nil {
				g.failed = err.Error()
				return
			}
			g.hits = append(slices.Clip(g.hits), page.Hits...)
			g.next = page.Next
		})
	})
}

func (g searchGroup) status() string {
	switch {
	case g.busy:
		return "Searching…"
	case g.failed != "":
		return "Search failed: " + g.failed
	case len(g.hits) == 0:
		return "Nothing found for “" + g.term + "”. Try a shorter part of the name."
	case g.next != 0:
		return fmt.Sprintf("%d+ found", len(g.hits))
	}
	return fmt.Sprintf("%d found", len(g.hits))
}

func searchPanel(m *model) {
	s := m.search
	muted := style.Of(style.TextColor(style.Palette.TextMuted))
	noAccount := func() bool { return len(m.accounts.Get()) == 0 }
	why := func() string {
		if noAccount() {
			return "Add an account in Settings first"
		}
		return ""
	}
	start := func() { s.start(m.accounts.Get()) }

	mygoui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
		mygoui.Text("Search").Style(style.FontWeight(style.Bold), style.FontSize(18), style.TextColor(style.Palette.Text))
		mygoui.Text("Finds files and folders by name, also those that are not on this device.").Style(muted, style.FontSize(11))
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center)).Children(func() {
			mygoui.TextInput(s.term).OnSubmit(start).Placeholder("Part of a file or folder name").Label("Search").Disabled(noAccount).Tooltip(why).Style(style.Width(300))
			mygoui.Button("Search").Style(style.PaddingY(6), style.PaddingX(10)).Disabled(noAccount).Tooltip(why).OnClick(start)
		})
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		mygoui.Show(func() bool { return len(s.groups.Get()) == 0 }, func() {
			mygoui.Text(func() string {
				if noAccount() {
					return "Search needs an account. Add one in Settings."
				}
				return "No search yet. Type part of a name and press Search."
			}).Style(muted)
		})
		mygoui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
			mygoui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				mygoui.For(s.groups, func(g searchGroup) string { return g.accountID }, func(g searchGroup) {
					mygoui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						mygoui.Text(g.name).Style(style.FontWeight(style.Bold), style.FontSize(14))
						mygoui.Text(g.status()).Style(muted, style.FontSize(11))
						for _, h := range g.hits {
							searchRow(h)
						}
						if g.next != 0 && !g.busy {
							mygoui.Button("Show more").Style(smallButton, style.AlignSelf(style.Start)).OnClick(func() {
								for i, other := range s.groups.Get() {
									if other.accountID == g.accountID {
										s.page(i)
									}
								}
							})
						}
					})
				})
			})
		})
	})
}

func searchRow(h client.SearchHit) {
	muted := style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	mygoui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8), style.PaddingY(6)).Children(func() {
			mygoui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0), style.Align(style.Start)).Children(func() {
				mygoui.Text(h.Name).Style(style.FontWeight(style.Bold))
				mygoui.Text(h.Folder).Style(muted)
				if h.Local == "" {
					mygoui.Text("Only on the server").Style(muted)
					return
				}
				mygoui.Button("Local path: " + h.Local).Tooltip("Show in file manager").Style(smallButton).OnClick(func() {
					if err := service.ShowLocalFile(h.Local); err != nil {
						mygo.Dialog.Error("Show file", err.Error())
					}
				})
			})
			if h.URL != "" {
				mygoui.Button("Open on server").Style(smallButton, style.NoShrink(true)).OnClick(func() {
					if err := mygo.Shell.OpenExternal(h.URL); err != nil {
						mygo.Dialog.Error("Open", err.Error())
					}
				})
			}
		})
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	})
}
