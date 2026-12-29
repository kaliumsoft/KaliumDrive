package ui

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
)

// The tabs, in the order they show.
const (
	tabActivity = iota
	tabSearch
	tabConflicts
	tabSettings
	tabAbout
)

var pollInterval = 500 * time.Millisecond // tests shorten it

const statsInterval = 2 * time.Second

// model is what the panels share.
type model struct {
	accounts  *mygoui.Signal[[]client.Account]
	mappings  *mygoui.Signal[[]client.Mapping]
	conflicts *mygoui.Signal[[]client.Conflict]
	queue     *mygoui.Signal[client.QueueState]
	loadError *mygoui.Signal[string]
	removing  *mygoui.Signal[bool]            // an account or sync folder is being removed
	reviewing *mygoui.Signal[*client.Mapping] // the folder whose missing files are being decided
	reload    func()                          // reads everything again soon
	// pending has the queued conflict decisions: mapping ID -> path -> action.
	pending       *mygoui.Signal[map[string]map[string]string]
	acknowledging *mygoui.Signal[bool]
	showConflicts func()          // selects the Conflicts tab
	reviewed      map[string]bool // missing folders whose dialog has opened by itself
	form          *mygoui.Signal[*mappingForm]
	tree          *mygoui.Signal[*folderTree]
	excluded      *mygoui.Signal[*excludedAsk]
	rules         *mygoui.Signal[*rulesForm]
	stats         *mygoui.Signal[client.AppStats]
	search        *searchState // kept while other tabs show
	theme         *mygoui.Signal[string]
	palette       *mygoui.Signal[string]
}

// snapshot is one read of the Service; full says the database lists were read too.
type snapshot struct {
	queue     client.QueueState
	full      bool
	accounts  []client.Account
	mappings  []client.Mapping
	conflicts []client.Conflict
	pending   map[string]map[string]string
	errs      [3]error
}

// Root builds the whole native UI: a tab bar and the panel for the selected tab.
// It is passed to mygo.WindowOptions.Content, so mygo draws it instead of a web page.
func Root() {
	selected := mygoui.NewSignal(tabActivity)
	reload := make(chan struct{}, 1)
	m := &model{
		accounts:  mygoui.NewSignalFunc([]client.Account{}, equal[[]client.Account]),
		mappings:  mygoui.NewSignalFunc([]client.Mapping{}, equal[[]client.Mapping]),
		conflicts: mygoui.NewSignalFunc([]client.Conflict{}, equal[[]client.Conflict]),
		queue:     mygoui.NewSignalFunc(client.QueueState{}, equal[client.QueueState]),
		loadError: mygoui.NewSignal(""),
		removing:  mygoui.NewSignal(false),
		reviewing: mygoui.NewSignal[*client.Mapping](nil),

		pending:       mygoui.NewSignalFunc(map[string]map[string]string{}, equal[map[string]map[string]string]),
		acknowledging: mygoui.NewSignal(false),
		showConflicts: func() { selected.Set(tabConflicts) },

		reviewed: map[string]bool{},
		form:     mygoui.NewSignal[*mappingForm](nil),
		tree:     mygoui.NewSignal[*folderTree](nil),
		excluded: mygoui.NewSignal[*excludedAsk](nil),
		rules:    mygoui.NewSignal[*rulesForm](nil),
		stats:    mygoui.NewSignalFunc(client.AppStats{}, equal[client.AppStats]),
		search:   newSearchState(),

		reload: func() {
			select {
			case reload <- struct{}{}:
			default:
			}
		},
	}

	ctx := mygoui.Current()
	// A setting that cannot be read shows as its default.
	theme, _ := service.Theme()
	palette, _ := service.Palette()
	m.theme, m.palette = mygoui.NewSignal(theme), mygoui.NewSignal(palette)
	applyAppearance(ctx, theme, palette)
	service.OnOpenSettings(func() { ctx.Post(func() { selected.Set(tabSettings) }) })
	client.SetReloadSoon(func() { ctx.Post(func() { m.reload() }) })

	done := make(chan struct{})
	mygoui.OnCleanup(func() { close(done) })
	go m.poll(ctx, service, reload, done)

	labels := []string{tabActivity: "Activity", tabSearch: "Search", tabConflicts: "Conflicts", tabSettings: "Settings", tabAbout: "About"}

	mygoui.Column().Style(
		style.Width(style.Fill), style.Height(style.Fill),
		style.Padding(0),
	).Children(func() {
		mygoui.Show(func() bool { return m.loadError.Get() != "" }, func() {
			mygoui.Text(m.loadError).Style(style.Padding(4, 12), style.TextColor(style.Palette.Danger))
		})
		tabs := mygoui.Tabs(selected, labels...)
		tabs.Style(
			style.Direction(style.Horizontal),
			style.Width(style.Fill),
			style.Padding(0, 12),
		)
		// The count of what waits for the user.
		open := func() int { _, n := m.conflictCounts(); return n }
		tabs.Choice(tabConflicts).Style(style.Gap(6)).Children(func() {
			mygoui.Show(func() bool { return open() > 0 }, func() {
				mygoui.Badge(func() string { return strconv.Itoa(open()) })
			})
		})
		tabs.Choice(tabActivity).Style(style.Gap(6)).Children(func() {
			attentionDot(func() bool {
				jobs := m.queue.Get().Jobs
				return slices.ContainsFunc(m.mappings.Get(), func(f client.Mapping) bool {
					return f.Error != "" || jobs[f.ID].State == "error" || jobs[f.ID].State == "missing"
				})
			}, "A sync folder needs attention")
		})
		tabs.Choice(tabSettings).Style(style.Gap(6)).Children(func() {
			attentionDot(func() bool {
				return slices.ContainsFunc(m.mappings.Get(), func(f client.Mapping) bool { return f.Error != "" })
			}, "A sync folder has an error")
		})
		tabs.Choice(tabAbout).Style(style.MarginLeft(style.AutoMargin)) // at the right end
		mygoui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		// TabPanels rebuilds the panel whenever selected changes, so clicking
		// a tab actually switches screens.
		mygoui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
			mygoui.TabPanels(selected, []func(){
				tabActivity:  func() { activityPanel(m) },
				tabSearch:    func() { searchPanel(m) },
				tabConflicts: func() { conflictsPanel(m) },
				tabSettings:  func() { settingsPanel(m) },
				tabAbout:     func() { aboutPanel(m) },
			}...)
		})
		footer(m)
		missingDialog(m)
		mappingDialog(m)
		folderTreeDialog(m)
		excludedDialog(m)
		rulesDialog(m)
	})
}

func equal[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

// poll keeps the signals fresh until done closes. The queue is in memory and is read on every
// tick. The lists open databases: they are read at the start, on reload, when a job comes,
// goes or changes state, and again while the last read failed.
func (m *model) poll(ctx *mygoui.Context, svc backend, reload, done <-chan struct{}) {
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	var seen map[string]string
	var sampled time.Time
	dirty := true
	for {
		s := snapshot{queue: svc.Queue()}
		states := make(map[string]string, len(s.queue.Jobs))
		for id, job := range s.queue.Jobs {
			states[id] = job.State
		}
		if dirty || !maps.Equal(states, seen) {
			s.full, seen = true, states
			s.accounts, s.errs[0] = svc.Accounts()
			s.mappings, s.errs[1] = svc.Mappings()
			s.conflicts, s.errs[2] = svc.Conflicts()
			dirty = s.errs != [3]error{}
			s.pending = map[string]map[string]string{}
			for _, c := range s.conflicts {
				if _, ok := s.pending[c.MappingID]; !ok {
					s.pending[c.MappingID] = svc.PendingResolutions(c.MappingID)
				}
			}
		}
		if time.Since(sampled) >= statsInterval {
			sampled = time.Now()
			stats := svc.Stats()
			ctx.Post(func() { m.stats.Set(stats) })
		}
		ctx.Post(func() { m.apply(s) })
		select {
		case <-done:
			return
		case <-tick.C:
		case <-reload:
			dirty = true
		}
	}
}

func (m *model) apply(s snapshot) {
	m.queue.Set(s.queue)
	if !s.full {
		m.askAboutMissing()
		return
	}
	message := ""
	for i, what := range []string{"accounts", "sync folders", "conflicts"} {
		if s.errs[i] != nil {
			message = fmt.Sprintf("Cannot load the %s: %v", what, s.errs[i])
		}
	}
	m.loadError.Set(message)
	if s.errs[0] == nil {
		m.accounts.Set(s.accounts)
	}
	if s.errs[1] == nil {
		m.mappings.Set(s.mappings)
		gone := func(id string) bool {
			return !slices.ContainsFunc(s.mappings, func(f client.Mapping) bool { return f.ID == id })
		}
		if form := m.form.Get(); form != nil && form.id != "" && gone(form.id) {
			m.form.Set(nil)
		}
	}
	if s.errs[2] == nil {
		m.pending.Set(s.pending)
		m.conflicts.Set(s.conflicts)
	}
	m.askAboutMissing()
}

// askAboutMissing opens the decision about missing files by itself, once each time they go missing.
func (m *model) askAboutMissing() {
	jobs := m.queue.Get().Jobs
	for _, f := range m.mappings.Get() {
		switch {
		case jobs[f.ID].State != "missing":
			delete(m.reviewed, f.ID)
		case !f.Paused && !m.reviewed[f.ID] && m.reviewing.Get() == nil &&
			m.form.Get() == nil && m.tree.Get() == nil && m.rules.Get() == nil && m.excluded.Get() == nil:
			m.reviewed[f.ID] = true
			m.reviewing.Set(&f)
		}
	}
}

// attentionDot marks a tab that has something waiting for the user.
func attentionDot(waits func() bool, why string) {
	mygoui.Show(waits, func() { mygoui.Badge("!").Tooltip(why) })
}

// footer shows the CPU, memory and transfer rates of the app, and its build.
func footer(m *model) {
	b := service.BuildInfo()
	muted := style.Of(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
	mygoui.Row().Style(style.Direction(style.Horizontal), style.Justify(style.SpaceBetween), style.Gap(8), style.Padding(2, 12), style.NoShrink(true)).Children(func() {
		mygoui.Text(func() string {
			s := m.stats.Get()
			text := fmt.Sprintf("Mem %.0f MB · ↓ %.0f KB/s · ↑ %.0f KB/s", s.MemMB, s.DownKB, s.UpKB)
			if s.CPU >= 0 {
				text = fmt.Sprintf("CPU %.0f%% · ", s.CPU) + text
			}
			return text
		}).Style(muted)
		mygoui.Text(fmt.Sprintf("commit %.7s · built %s", b.Commit, b.Date)).Tooltip("commit " + b.Commit + "\nbuilt " + b.Date).Style(muted)
	})
}
