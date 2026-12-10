package views

import (
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/laposa/testflow/app-go/internal/store"
	"github.com/laposa/testflow/app-go/internal/testcase"
	"github.com/laposa/testflow/app-go/internal/web/views/hx"
	g "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// ManualContentID is the block of the wizard page that the wizard's
// requests replace.
const ManualContentID = "manual-run-content"

// ManualRunView is the manual run wizard at one test (spec §8.7).
type ManualRunView struct {
	SessionID int64
	Run       store.RunDetail
	Service   store.Service
	Tests     []store.Test // in wizard order
	Index     int          // the current test

	Case       *testcase.TestCase // nil if it could not be loaded or parsed
	Warnings   []string           // e.g. the name does not match the file name
	LoadError  string             // the file could not be read from GitHub
	Raw        string             // the file, when it does not parse
	ParseError string

	Draft  *store.TestResult // what the tester sent, when it is re-shown with Errors
	Errors []string
}

func (v ManualRunView) base() string {
	return "/sessions/" + id(v.SessionID) + "/runs/" + id(v.Run.ID)
}

// ManualRunPage is the wizard page; htmx replaces its #manual-run-content
// as the tester moves through the tests.
func ManualRunPage(p Page, ts store.TestSession, v ManualRunView) g.Node {
	return Layout(p,
		Section(ts.Name, true,
			h.Div(h.Class("manual-run-layout"),
				g.If(v.Run.Status == store.RunInProgress, testTree(v)),
				h.Div(h.ID(ManualContentID), ManualRun(v)),
			),
			h.P(h.A(h.Href("/sessions/"+id(ts.ID)), g.Text("← Back to the session"))),
		),
	)
}

// ManualRun ports livewire/runs/manual-test-run and manual-test-form: one
// test case with its steps, and the result form. The side panel
// (testTree) moves between tests.
// Every link and form works without JS; htmx replaces #manual-run-content
// with the answer instead.
func ManualRun(v ManualRunView) g.Node {
	if v.Run.Status != store.RunInProgress {
		return h.Div(h.Class("manual-wizard"),
			g.If(len(v.Errors) > 0, ErrorList(v.Errors)),
			h.P(h.Role("status"), g.Text("Run #"+id(v.Run.ID)+" for "+v.Service.DisplayName()+" is finished. ")),
			h.P(h.A(h.Href("/sessions/"+id(v.SessionID)+"/runs/"+id(v.Run.ID)), g.Text("Show the results"))),
		)
	}
	t := v.Tests[v.Index]
	res, answered := v.Run.Results[t.ID]
	if v.Draft != nil {
		res, answered = *v.Draft, true
	}
	return h.Div(h.Class("manual-wizard"), g.Attr("data-test", strconv.Itoa(v.Index+1)),
		h.Div(h.Class("manual-test"),
			testCaseHeading(v),
			g.If(len(v.Errors) > 0, ErrorList(v.Errors)),
			testCaseBody(v),
			h.Form(h.Method("post"), h.Action(v.base()+"/manual/"+id(t.ID)),
				hx.Post(v.base()+"/manual/"+id(t.ID)), hx.Target("#"+ManualContentID), hx.Swap("innerHTML"),
				hx.Sync("this:drop"),
				h.Textarea(h.Name("comment"), h.Placeholder("Additional information"), g.Attr("aria-label", "Comment"),
					h.MaxLength("10000"), g.Text(res.Comment)),
				h.Div(h.Class("test-status"),
					h.Div(h.Class("statuses"), h.Role("radiogroup"), g.Attr("aria-label", "Result"),
						resultChoice(store.ResultPass, "Pass", answered && res.Status == store.ResultPass),
						resultChoice(store.ResultFail, "Fail", answered && res.Status == store.ResultFail),
					),
					h.Div(h.Class("actions"),
						h.Button(h.Type("submit"), h.Name("skip"), h.Value("1"), h.Class("skip"), h.FormNoValidate(),
							g.Text("Skip")),
						h.Button(h.Type("submit"), h.Class("submit"), g.Text(submitLabel(v))),
					),
				),
			),
		),
	)
}

// testTree is the side panel: every test by name, grouped by suite in
// collapsible <details>, the current one marked. It sits outside
// #manual-run-content, so the filter, the open suites and the scroll
// position stay as htmx swaps the test; app.js moves the mark (from the
// wizard's data-test) and filters the tree as the tester types. Without JS
// the links load the page and the filter stays hidden.
func testTree(v ManualRunView) g.Node {
	url := v.base() + "/manual"
	n := 0
	suites := make(g.Group, 0, len(v.Service.Suites))
	for _, suite := range v.Service.Suites {
		if len(suite.Tests) == 0 {
			continue
		}
		open := false
		items := make(g.Group, len(suite.Tests))
		for i, t := range suite.Tests {
			n++
			current := n-1 == v.Index
			open = open || current
			href := url + "?test=" + strconv.Itoa(n)
			items[i] = h.Li(h.A(h.Href(href), hx.Get(href), hx.Target("#"+ManualContentID), hx.Swap("innerHTML"),
				g.Attr("data-test", strconv.Itoa(n)), g.If(current, g.Attr("aria-current", "page")),
				h.Title(treeName(t.Name)), g.Text(truncate(treeName(t.Name), treeNameMax))))
		}
		suites = append(suites, h.Li(h.Details(h.Class("test-tree-suite"), g.If(open, h.Open()),
			h.Summary(g.Text(displayName(suite.Name))),
			h.Ul(items),
		)))
	}
	return h.Aside(h.Class("test-tree"), g.Attr("aria-label", "Tests"),
		h.H3(g.Text("Manual test run")),
		h.Input(h.Type("search"), h.Class("test-tree-filter"), h.Placeholder("Filter tests…"),
			g.Attr("aria-label", "Filter tests"), h.AutoComplete("off"), g.Attr("hidden")),
		h.Ul(h.Class("test-tree-suites"), suites),
		h.P(h.Class("test-tree-empty"), g.Attr("hidden"), g.Text("No test matches.")),
	)
}

// treeNameMax is how many characters of a test name the side panel shows
// before it cuts the name with "..."; the link's title has the whole name.
const treeNameMax = 30

// treeName is a test's name in the side panel: without the ".manual.yaml"
// every manual test has, underscores as spaces.
func treeName(name string) string { return displayName(strings.TrimSuffix(name, ".manual.yaml")) }

// truncate cuts s to max characters followed by "...", when it is longer.
func truncate(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return strings.TrimRight(string(r[:max]), " ") + "..."
	}
	return s
}

// displayName shows underscores as spaces (login_with_email → login with email).
func displayName(name string) string { return strings.ReplaceAll(name, "_", " ") }

func submitLabel(v ManualRunView) string {
	if v.Index == len(v.Tests)-1 {
		return "Submit and finish"
	}
	return "Submit"
}

// testCaseHeading is the description from the file, when it parsed, and
// the warnings, under the test's "suite / name".
func testCaseHeading(v ManualRunView) g.Node {
	description := ""
	if c := v.Case; c != nil {
		description = c.Description
	}
	t := v.Tests[v.Index]
	suite := suiteOf(v.Service, t.ID)
	return h.Div(h.Class("heading"),
		h.H3(h.Class("test-title"),
			g.If(suite != "", h.Span(h.Class("suite"), g.Text(displayName(suite)+" / "))),
			g.Text(displayName(t.Name)),
		),
		h.Div(h.Class("description"),
			g.If(description != "", h.Span(h.Title("description"), g.Text(description))),
			g.If(len(v.Warnings) > 0, h.Div(h.Class("error"), h.Role("alert"),
				g.Text("This test contains the following errors, which may affect the result of the run:"),
				h.Ul(g.Map(v.Warnings, func(w string) g.Node { return h.Li(g.Text(w)) })),
			)),
		),
	)
}

// suiteOf is the name of the suite that holds the test, or "".
func suiteOf(svc store.Service, testID int64) string {
	for _, suite := range svc.Suites {
		for _, t := range suite.Tests {
			if t.ID == testID {
				return suite.Name
			}
		}
	}
	return ""
}

// testCaseBody is the steps table, or what went wrong reading the file.
func testCaseBody(v ManualRunView) g.Node {
	switch {
	case v.LoadError != "":
		return h.P(h.Class("alert"), h.Role("alert"), g.Text(v.LoadError))
	case v.Case == nil:
		return g.Group{
			h.P(h.Class("alert"), h.Role("alert"),
				g.Text("The test case could not be read ("+v.ParseError+"). This is the file as it is:")),
			h.Pre(h.Class("manual-test-raw"), g.Text(v.Raw)),
		}
	}
	t := v.Tests[v.Index]
	return h.Table(
		h.THead(h.Tr(h.Th(g.Text("Step")), h.Th(g.Text("Action")), h.Th(g.Text("Expected result")), h.Th())),
		h.TBody(g.Map(indexed(v.Case.Steps), func(s indexedStep) g.Node {
			n := strconv.Itoa(s.i + 1)
			return h.Tr(
				h.Td(g.Text(n)),
				h.Td(lines(s.Action), g.If(len(s.Input) > 0, h.Div(h.Class("input"),
					g.Map(s.Input, func(in testcase.Input) g.Node { return inputLine(in) }),
				)), stepImages(v, t, s.ActionImages, "Step "+n+" action")),
				h.Td(h.Ul(h.Class("bullet-list"), g.Map(s.Result, func(r string) g.Node { return h.Li(g.Text(r)) })),
					stepImages(v, t, s.ResultImages, "Step "+n+" expected result")),
				// Aids only: app.js picks Pass when every step passed and
				// Fail when one failed. They are not sent.
				h.Td(h.Div(h.Class("radio-wrapper"),
					stepRadio(n, "pass", "Mark step "+n+" as passed"),
					stepRadio(n, "fail", "Mark step "+n+" as failed"),
				)),
			)
		})),
	)
}

// stepImages are the thumbnails of a step's action or result images. A
// thumbnail links to the full image, which opens in a new tab without JS;
// app.js shows it in a dialog instead. label names the images' section for
// screen readers.
func stepImages(v ManualRunView, t store.Test, imgs []testcase.Image, label string) g.Node {
	if len(imgs) == 0 {
		return nil
	}
	return h.Div(h.Class("step-images"), g.Attr("aria-label", label+" images"), h.Role("group"),
		g.Map(imgs, func(img testcase.Image) g.Node {
			alt := img.Caption
			if alt == "" {
				alt = path.Base(img.Path)
			}
			p, ok := testcase.ResolveImage(t.Path, img.Path)
			if !ok {
				return h.Figure(h.Class("step-image"),
					h.P(h.Class("error"), g.Text("The image “"+img.Path+"” is outside the repository.")))
			}
			src := v.base() + "/tests/" + id(t.ID) + "/images/" + escapeSegments(p)
			return h.Figure(h.Class("step-image"),
				h.A(h.Href(src), h.Target("_blank"), h.Rel("noopener"), g.Attr("data-image-viewer"), h.Title(alt),
					h.Img(h.Src(src), h.Alt(alt), h.Width("200"), g.Attr("loading", "lazy"), g.Attr("decoding", "async")),
				),
				g.If(img.Caption != "", h.FigCaption(g.Text(img.Caption))),
			)
		}),
	)
}

// escapeSegments escapes each segment of a slash-separated path.
func escapeSegments(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

type indexedStep struct {
	i int
	testcase.Step
}

func indexed(steps []testcase.Step) []indexedStep {
	out := make([]indexedStep, len(steps))
	for i, s := range steps {
		out[i] = indexedStep{i, s}
	}
	return out
}

// lines is one action as text, several as a bullet list (legacy).
func lines(items []string) g.Node {
	switch len(items) {
	case 0:
		return nil
	case 1:
		return g.Text(items[0])
	}
	return h.Ul(h.Class("bullet-list"), g.Map(items, func(s string) g.Node { return h.Li(g.Text(s)) }))
}

// inputLine is "name: description: value" with a copy button on the value,
// or "name: value" for a plain value (legacy).
func inputLine(in testcase.Input) g.Node {
	if in.Plain {
		return h.Div(g.Text(in.Name + ": " + in.Value))
	}
	return h.Div(g.Text(in.Name+": "+in.Description+": "),
		h.Button(h.Type("button"), h.Class("copy-to-clipboard"), h.Title("Copy to clipboard"), g.Text(in.Value)))
}

func stepRadio(n, result, label string) g.Node {
	return h.Label(h.Class("custom-radio"), h.Title(label),
		h.Input(h.Type("radio"), h.Name("step-"+n), h.Class("radio-"+result), g.Attr("aria-label", label)),
		h.Div(h.Class("radio "+result)),
	)
}

func resultChoice(value, label string, checked bool) g.Node {
	return h.Label(
		h.Input(h.Type("radio"), h.Name("result"), h.Value(value), h.Required(), h.Class("result-"+value),
			g.If(checked, h.Checked())),
		h.Div(h.Class(value), g.Text(label)),
	)
}
