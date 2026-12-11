package views

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/laposa/testflow/app-go/internal/store"
	"github.com/laposa/testflow/app-go/internal/web/views/hx"
	g "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// RunsID is the id of the run list block, which htmx replaces when it
// polls, starts runs or refreshes them. RunsFormID is its form, whose
// fields (selected and expanded services) every request includes, so a
// swap keeps them. RunsErrorsID is the message area above the table.
const (
	RunsID        = "runs"
	RunsFormID    = "runs-form"
	RunsErrorsID  = "runs-errors"
	RunsLoadingID = "runs-loading" // overlay while "Refresh now" checks GitHub
)

// PollInterval is how often the session page polls the run list while
// runs are syncing (spec §8.5).
const PollInterval = "30s"

// RunListView is the run list of the session page (spec §8.4, §8.5).
type RunListView struct {
	SessionID int64
	Services  []store.Service
	Runs      []store.Run // by service, newest first
	Selected  map[int64]bool
	Expanded  map[int64]bool // services whose older runs are shown
	Now       time.Time
	Messages  []string // what went wrong starting or refreshing runs
}

// Syncing reports whether any run is still being synced, i.e. whether the
// list polls.
func (v RunListView) Syncing() bool {
	for _, r := range v.Runs {
		if r.Syncing(v.Now) {
			return true
		}
	}
	return false
}

func (v RunListView) base() string { return "/sessions/" + strconv.FormatInt(v.SessionID, 10) }

// RunList ports livewire/runs/list-runs.blade.php. It is a normal form:
// "Run" posts the selected services (all if none), and the toggle and
// "Refresh now" buttons work without JS through formaction. With htmx they
// replace this block instead. While runs are syncing, the block polls
// itself every 30 s and stops once nothing is left to sync (spec §8.5).
func RunList(v RunListView) g.Node {
	base := v.base()
	selected := 0
	for _, svc := range v.Services {
		if v.Selected[svc.ID] {
			selected++
		}
	}
	// While runs sync, the block reloads itself every 30 s. Otherwise it
	// has no hx-get, which would reload it on every click.
	var poll g.Node
	if v.Syncing() {
		poll = g.Group{hx.Get(base + "/runs"), hx.Trigger("every " + PollInterval), hx.Include("#" + RunsFormID),
			hx.Swap("outerHTML")}
	}
	return h.Div(h.ID(RunsID), h.Class("runs"), poll,
		h.Form(h.ID(RunsFormID), h.Method("post"), h.Action(base+"/runs"),
			hx.Post(base+"/runs"), hx.Target("#"+RunsID), hx.Swap("outerHTML"), hx.Sync("this:drop"),
			h.Div(h.ID(RunsErrorsID), h.Class("field-error"), h.Role("alert"), g.Map(v.Messages, ErrorText)),
			g.Map(v.Services, func(svc store.Service) g.Node {
				return g.If(v.Expanded[svc.ID], h.Input(h.Type("hidden"), h.Name("expand"), h.Value(id(svc.ID))))
			}),
			h.Table(h.Class("runs-list"),
				h.THead(h.Tr(
					h.Th(), h.Th(g.Text("Service")), h.Th(g.Text("Run ID")), h.Th(g.Text("Initiated")),
					h.Th(g.Text("Duration")), h.Th(g.Text("Results")), h.Th(),
				)),
				h.TBody(g.Map(v.Services, func(svc store.Service) g.Node { return serviceRows(v, svc) })),
			),
			h.Div(h.Class("list-runs-actions"),
				h.Button(h.Type("submit"), h.Class("button filled"), g.Attr("data-run-button"), g.Text(runLabel(selected))),
				h.Button(h.Type("submit"), h.Class("button"), h.FormAction(base+"/runs/sync"), h.FormNoValidate(),
					hx.Post(base+"/runs/sync"), hx.Target("#"+RunsID), hx.Swap("outerHTML"),
					hx.Indicator("#"+RunsLoadingID),
					h.Title("Check GitHub for news about the runs now"), g.Text("Refresh now")),
			),
		),
		// Covers the run list while "Refresh now" runs, which can take up to
		// 45 s.
		LoadingOverlay(RunsLoadingID, "Checking GitHub for the runs", true),
	)
}

// runLabel is the legacy button text; app.js updates it as boxes change.
func runLabel(selected int) string {
	if selected == 0 {
		return "Run All Tests"
	}
	return "Run Selected Tests (" + strconv.Itoa(selected) + ")"
}

// serviceRows is a service's latest run and, when expanded, its older runs.
func serviceRows(v RunListView, svc store.Service) g.Node {
	var runs []store.Run
	for _, r := range v.Runs {
		if r.ServiceID == svc.ID {
			runs = append(runs, r)
		}
	}
	// The same custom checkbox as the create session tree.
	box := h.Label(h.Class("checkbox"),
		h.Input(h.Type("checkbox"), h.Name("services"), h.Value(id(svc.ID)), h.Class("run-selector"),
			g.Attr("aria-label", "Select "+svc.DisplayName()),
			g.If(v.Selected[svc.ID], h.Checked()),
		),
		h.Span(h.Class("checkmark")),
	)
	if len(runs) == 0 {
		return h.Tr(h.Td(box), h.Td(g.Text(svc.DisplayName())),
			h.Td(g.Text("No runs")), h.Td(g.Text("-")), h.Td(g.Text("-")), h.Td(g.Text("-")), h.Td())
	}
	expanded := v.Expanded[svc.ID]
	var toggle g.Node
	if len(runs) > 1 {
		label, icon := "Show older runs", "plus.svg"
		if expanded {
			label, icon = "Hide older runs", "minus.svg"
		}
		toggle = h.Button(h.Type("submit"), h.Class("expand-icon"), h.Name("toggle"), h.Value(id(svc.ID)),
			h.FormMethod("get"), h.FormAction(v.base()), h.FormNoValidate(),
			hx.Get(v.base()+"/runs"), hx.Include("#"+RunsFormID), hx.Target("#"+RunsID), hx.Swap("outerHTML"),
			g.Attr("aria-expanded", strconv.FormatBool(expanded)), h.Title(label),
			h.Img(h.Src("/static/icons/"+icon), h.Alt(label), h.Class("icon")),
		)
	}
	rows := g.Group{h.Tr(h.Td(box), h.Td(g.Text(svc.DisplayName())), runCells(v, runs[0], true), h.Td(toggle))}
	if expanded {
		for _, r := range runs[1:] {
			rows = append(rows, h.Tr(h.Class("more-runs-list"), h.Td(), h.Td(), runCells(v, r, false), h.Td()))
		}
	}
	return rows
}

// runCells are the run id, initiated, duration and results cells. The
// latest run of a manual service in progress offers its actions.
func runCells(v RunListView, r store.Run, latest bool) g.Node {
	openManual := r.Type == store.RunManual && r.Status == store.RunInProgress
	var duration g.Node
	switch {
	case openManual:
		duration = h.Span(h.Class("running"), g.Text("In progress"))
	case r.FinishedAt != nil:
		duration = g.Text(HumanDuration(r.FinishedAt.Sub(runStart(r))))
	case r.Syncing(v.Now) && runWaiting(r):
		duration = h.Span(h.Class("running"), g.Text("Queued"))
	case r.Syncing(v.Now):
		duration = h.Span(h.Class("running"), g.Text("Running"))
	default:
		duration = g.Text("-")
	}
	var results g.Node
	switch {
	case openManual && latest:
		results = manualActions(v, r)
	case openManual && r.HasTotals:
		// The counts so far (older rows, reports).
		results = PassedFailed(r.Passed, r.Failed, r.Skipped, false)
	case openManual:
		results = g.Text("-")
	case r.HasTotals && r.FinishedAt != nil:
		results = PassedFailed(r.Passed, r.Failed, r.Skipped, false)
	case !r.Syncing(v.Now) || r.FinishedAt != nil:
		// Finished without a report or with one that did not parse, or
		// given up on: say how it ended.
		results = h.Span(h.Class("run-status run-status--"+r.Status), g.Text(r.Status))
	}
	return g.Group{
		h.Td(h.A(h.Href(v.base()+"/runs/"+id(r.ID)), h.Title("Show logs"), g.Text(id(r.ID)))),
		h.Td(Timestamp(r.CreatedAt)),
		h.Td(g.Iff(r.StartedAt != nil, func() g.Node {
			return h.Title("Picked by runner at " + r.StartedAt.Format("2 Jan 2006 15:04:05"))
		}), duration),
		h.Td(results),
	}
}

// runWaiting reports a run no runner has picked up yet: queued on GitHub,
// or dispatched but not yet seen there (unknown).
func runWaiting(r store.Run) bool {
	return r.Status == store.RunQueued || r.Status == store.RunUnknown
}

// manualActions are the legacy "Complete manual tests" and "Mark run as
// finished" buttons. The first opens the wizard page; the second posts the
// run list form to finish the run.
func manualActions(v RunListView, r store.Run) g.Node {
	run := v.base() + "/runs/" + id(r.ID)
	return h.Div(h.Class("actions"),
		h.A(h.Href(run+"/manual"), h.Class("button filled"), g.Text("Complete manual tests")),
		h.Button(h.Type("submit"), h.Class("button"), h.FormAction(run+"/finish"), h.FormNoValidate(),
			hx.Post(run+"/finish"), hx.Target("#"+RunsID), hx.Swap("outerHTML"),
			hx.Confirm("Finish run "+id(r.ID)+"? Tests without a result are marked as skipped."),
			g.Text("Mark run as finished")),
	)
}

// runStart is when a runner picked the run up, or when it was dispatched.
func runStart(r store.Run) time.Time {
	if r.StartedAt != nil {
		return *r.StartedAt
	}
	return r.CreatedAt
}

// HumanDuration is d in words, largest unit first: "1 hour 2 minutes 5
// seconds" (legacy: CarbonInterval::cascade()->forHumans()).
func HumanDuration(d time.Duration) string {
	if d < time.Second {
		return "0 seconds"
	}
	units := []struct {
		size      time.Duration
		one, many string
	}{
		{24 * time.Hour, "day", "days"},
		{time.Hour, "hour", "hours"},
		{time.Minute, "minute", "minutes"},
		{time.Second, "second", "seconds"},
	}
	var parts []string
	for _, u := range units {
		if n := int(d / u.size); n > 0 {
			parts = append(parts, Plural(n, u.one, u.many))
			d -= time.Duration(n) * u.size
		}
	}
	return strings.Join(parts, " ")
}

// RunPage ports resources/views/sessions/run.blade.php: one run with each
// test's result, the JUnit report and the run log.
func RunPage(p Page, ts store.TestSession, svc store.Service, d store.RunDetail, now time.Time) g.Node {
	base := "/sessions/" + id(ts.ID)
	return Layout(p,
		Section(ts.Name, true,
			h.Div(h.Class("session-environment"),
				g.Text("Environment: "), h.Span(g.Text(Capitalize(ts.Environment))),
			),
			h.P(h.A(h.Href(base), g.Text("← Back to the session"))),
			h.P(g.Text("Run #"+id(d.ID)+" for "+svc.DisplayName()+".")),
			h.P(g.Text("Started at "), Timestamp(d.CreatedAt), g.Text(runWhen(d.Run, now))),
			h.P(g.Text("Status: "), h.Span(h.Class("run-status run-status--"+d.Status), g.Text(d.Status))),
			g.If(d.HasTotals, h.P(PassedFailed(d.Passed, d.Failed, d.Skipped, true))),
			g.If(d.Type == store.RunManual && d.Status == store.RunInProgress,
				h.P(h.A(h.Href(base+"/runs/"+id(d.ID)+"/manual"), h.Class("button filled"), g.Text("Complete manual tests")))),
			h.Section(
				h.Ul(h.Class("session-selected-suites run-tests"),
					g.Map(svc.Suites, func(suite store.Suite) g.Node {
						return h.Li(g.Text(suite.Name),
							h.Ul(g.Map(suite.Tests, func(t store.Test) g.Node { return runTest(base, svc, d, t) })),
						)
					}),
				),
				g.If(d.HasResults, h.Details(h.Class("run-output"),
					h.Summary(g.Text("Results in JUnit format")),
					h.Pre(g.Text(d.ResultLog)),
				)),
			),
			g.If(d.RunLog != "", h.Details(h.Class("run-output"),
				h.Summary(g.Text("Detailed run log")),
				h.Pre(g.Text(StripANSI(d.RunLog))),
			)),
			testDialog(),
		),
	)
}

// TestDialogID is the dialog that shows a test file on the run page.
const TestDialogID = "test-dialog"

// testDialog is filled and opened by app.js when a test name is clicked
// (legacy: the test-dialog modal). The browser handles Escape and the focus
// trap; the close button is a method=dialog form, so it needs no script.
func testDialog() g.Node {
	return h.Dialog(h.ID(TestDialogID), h.Class("test-dialog"), g.Attr("aria-labelledby", TestDialogID+"-title"),
		h.Div(h.Class("test-dialog-body"),
			h.Div(h.Class("test-dialog-header"),
				h.H2(h.ID(TestDialogID+"-title")),
				h.Div(h.Class("test-dialog-actions"),
					// app.js sets the href from the test link's data-edit-url
					// and hides it when the link has none.
					h.A(h.Class("edit-test"), h.Href("#"), h.Target("_blank"), h.Rel("noopener"),
						h.Title("Edit the test file on GitHub"), g.Attr("hidden"), g.Text("Edit on GitHub")),
					h.Form(h.Method("dialog"),
						h.Button(h.Type("submit"), h.Class("close"), g.Attr("aria-label", "Close"), g.Text("×")),
					),
				),
			),
			// The spinner while the file loads (legacy: a relative loading
			// overlay in the dialog).
			h.Div(h.Class("loading"), LoadingOverlay("", "Loading the test file", true)),
			h.Pre(h.Class("content"), g.Attr("hidden")),
		),
	)
}

// runTest is one test of the run page: its name links to the file at the
// run's commit, followed by its result, or "not found" if the report does
// not mention it. data-edit-url is the GitHub editor for the dialog's
// "Edit on GitHub" link.
func runTest(base string, svc store.Service, d store.RunDetail, t store.Test) g.Node {
	res, ok := d.Results[t.ID]
	edit := editURL(svc, t)
	return h.Li(h.Class("test-file"),
		// app.js opens it in the dialog; without JS it opens in a new tab.
		h.A(h.Href(base+"/runs/"+id(d.ID)+"/tests/"+id(t.ID)), h.Target("_blank"), h.Rel("noopener"),
			g.Attr("data-test-file"), g.If(edit != "", g.Attr("data-edit-url", edit)),
			h.Title("Show file contents"), g.Text(t.Name)),
		g.Text(" "), testStatus(d.Run, res, ok),
		testComment(res, ok),
	)
}

// testComment is a test's comment, inside its list item so that the two
// stay together (legacy: <br/><i class="comment">).
func testComment(res store.TestResult, ok bool) g.Node {
	return g.If(ok && res.Comment != "", h.Div(h.Class("comment"), h.I(g.Text(res.Comment))))
}

// runWhen ends "Started at {time}": how long the run took, or why it has
// not finished.
func runWhen(r store.Run, now time.Time) string {
	switch {
	case r.FinishedAt != nil:
		return " and ran for " + HumanDuration(r.FinishedAt.Sub(runStart(r))) + "."
	case r.Type == store.RunManual && r.Status == store.RunInProgress:
		return " and is still in progress."
	case r.Syncing(now) && runWaiting(r):
		return " and is still queued …"
	case r.Syncing(now):
		return " and is still running …"
	}
	return " and never reported back."
}

// testStatus is a test's result icon (title "Execution time 1.2s" for
// automated runs; manual tests have no time), "not found" when the run's
// report does not mention it, or nil.
func testStatus(r store.Run, res store.TestResult, ok bool) g.Node {
	switch {
	case ok:
		var title string
		if r.Type == store.RunAutomated {
			title = "Execution time " + seconds(res.Duration)
			if res.Status == "error" {
				title = "Error. " + title
			}
		}
		return h.Span(h.Class("test-status "+res.Status), g.If(title != "", h.Title(title)), g.Attr("aria-label", res.Status))
	case r.HasTotals && r.Type == store.RunAutomated: // an unparsable report says nothing about single tests
		return h.Span(h.Class("test-status not-found"), g.Text("not found"))
	}
	return nil
}

// seconds is a test's time with one decimal: "1.2s".
func seconds(d float64) string { return strconv.FormatFloat(d, 'f', 1, 64) + "s" }

// ansiEscape matches ANSI escape sequences (colours, cursor moves) in logs.
var ansiEscape = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-Z\\-_]`)

// StripANSI removes ANSI escape sequences, which GitHub run logs use for
// colour. Legacy turned them into coloured HTML with ansi_up; plain text
// keeps the CSP self-only and needs no script (D17).
func StripANSI(s string) string { return ansiEscape.ReplaceAllString(s, "") }

func id(n int64) string { return strconv.FormatInt(n, 10) }
