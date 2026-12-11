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

// ManualFormID is the result form; the step radios outside it join it
// with form="…" so that their marks are sent and stored.
const ManualFormID = "manual-result"

// ManualRunView is the manual run wizard at one test (spec §8.7).
type ManualRunView struct {
	SessionID int64
	Session   string // the session's name, for the issue body
	Env       string // the session's environment, for the issue body
	PageURL   string // the absolute URL of the wizard at this test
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
			h.Div(h.ID(ManualContentID), ManualRun(v)),
			h.P(h.A(h.Href("/sessions/"+id(ts.ID)), g.Text("← Back to the session"))),
		),
	)
}

// ManualRun ports livewire/runs/manual-test-run (the pagination) and
// manual-test-form: one test case with its steps, and the result form.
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
	return h.Div(h.Class("manual-wizard"),
		pagination(v),
		h.Div(h.Class("manual-test"),
			testCaseHeading(v),
			g.If(len(v.Errors) > 0, ErrorList(v.Errors)),
			testCaseBody(v, res.Steps),
			h.Form(h.ID(ManualFormID), h.Method("post"), h.Action(v.base()+"/manual/"+id(t.ID)),
				hx.Post(v.base()+"/manual/"+id(t.ID)), hx.Target("#"+ManualContentID), hx.Swap("innerHTML"),
				hx.Sync("this:drop"),
				h.Textarea(h.Name("comment"), h.Placeholder("Additional information"), g.Attr("aria-label", "Comment"),
					h.MaxLength("10000"), g.Text(res.Comment)),
				h.Div(h.Class("test-status"),
					h.Div(h.Class("statuses"), h.Role("radiogroup"), g.Attr("aria-label", "Result"),
						resultChoice(store.ResultPass, "Pass", answered && res.Status == store.ResultPass),
						resultChoice(store.ResultFail, "Fail", answered && res.Status == store.ResultFail),
					),
					g.If(v.Service.RepositoryName != "", h.Div(h.Class("issue-actions"),
						// app.js adds the comment typed so far to the body.
						h.A(h.Class("create-issue"), h.Href(issueURL(v)), h.Target("_blank"), h.Rel("noopener"),
							h.Title("Report a problem with this test on GitHub"), g.Text("Create issue")),
					)),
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

func submitLabel(v ManualRunView) string {
	if v.Index == len(v.Tests)-1 {
		return "Submit and finish"
	}
	return "Submit"
}

// pagination is the "‹ test ›" bar: links, and a GET form whose dropdown
// jumps to a test.
func pagination(v ManualRunView) g.Node {
	url := v.base() + "/manual"
	link := func(class, label string, index int) g.Node {
		if index < 0 || index >= len(v.Tests) {
			return h.Span(h.Class(class+" disabled"), g.Attr("aria-hidden", "true"))
		}
		href := url + "?test=" + strconv.Itoa(index+1)
		return h.A(h.Class(class), h.Href(href), hx.Get(href), hx.Target("#"+ManualContentID), hx.Swap("innerHTML"),
			g.Attr("aria-label", label))
	}
	return h.Nav(h.Class("test-pagination"), g.Attr("aria-label", "Tests"),
		link("prev", "Previous test", v.Index-1),
		// Picking a test fires change: htmx loads it (replace keeps only the
		// last request). Without JS the Go button submits the form.
		h.Form(h.Method("get"), h.Action(url), h.Class("pages"),
			hx.Get(url), hx.Target("#"+ManualContentID), hx.Swap("innerHTML"), hx.Trigger("submit, change"),
			hx.Sync("this:replace"),
			testSelect(v),
			h.NoScript(h.Button(h.Type("submit"), g.Text("Go"))),
		),
		link("next", "Next test", v.Index+1),
	)
}

// testSelect is the pagination dropdown: "Search …", then one option per
// test, its value the test number and its label "n. suite / name" with
// underscores shown as spaces. app.js
// swaps the dropdown for a text field with these tests as a datalist when
// "Search …" is chosen; without JS that choice opens the first open test.
func testSelect(v ManualRunView) g.Node {
	options := make(g.Group, len(v.Tests), len(v.Tests)+1)
	for i, t := range v.Tests {
		n := strconv.Itoa(i + 1)
		label := t.Name
		if suite := suiteOf(v.Service, t.ID); suite != "" {
			label = suite + " / " + t.Name
		}
		// Underscores read as spaces (login_with_email → login with email).
		label = strings.ReplaceAll(label, "_", " ")
		options[i] = h.Option(h.Value(n), g.If(i == v.Index, h.Selected()), g.Text(n+". "+label))
	}
	return h.Select(h.Name("test"), h.Class("test-pagination-select"), g.Attr("aria-label", "Test"),
		h.Option(h.Value(""), g.Text("Search …")), options)
}

// testCaseHeading is the description from the file, when it parsed, and
// the warnings. The test's suite and name are in the dropdown above.
func testCaseHeading(v ManualRunView) g.Node {
	description := ""
	if c := v.Case; c != nil {
		description = c.Description
	}
	edit := editURL(v.Service, v.Tests[v.Index])
	return h.Div(h.Class("heading"),
		h.Div(h.Class("description"),
			g.If(description != "", h.Span(h.Title("description"), g.Text(description))),
			g.If(edit != "" && v.LoadError == "", h.A(h.Class("edit-test"), h.Href(edit), h.Target("_blank"),
				h.Rel("noopener"), h.Title("Edit the test file on GitHub"), g.Text("Edit on GitHub"))),
			g.If(len(v.Warnings) > 0, h.Div(h.Class("error"), h.Role("alert"),
				g.Text("This test contains the following errors, which may affect the result of the run:"),
				h.Ul(g.Map(v.Warnings, func(w string) g.Node { return h.Li(g.Text(w)) })),
			)),
		),
	)
}

// editURL is the GitHub editor for the test's file on the service's
// branch, or "" when the branch is not known (GitHub edits branches only).
func editURL(svc store.Service, t store.Test) string {
	if svc.RepositoryName == "" || svc.Branch == "" || t.Path == "" {
		return ""
	}
	return "https://github.com/" + escapeSegments(svc.RepositoryName) + "/edit/" +
		escapeSegments(svc.Branch) + "/" + escapeSegments(strings.TrimPrefix(t.Path, "/"))
}

// issueURL is GitHub's new issue form in the test's repository, with a
// title and a body that say which test, run and session it is about.
func issueURL(v ManualRunView) string {
	t := v.Tests[v.Index]
	name := strings.ReplaceAll(t.Name, "_", " ")
	if suite := suiteOf(v.Service, t.ID); suite != "" {
		name = strings.ReplaceAll(suite, "_", " ") + " / " + name
	}
	repo := "https://github.com/" + escapeSegments(v.Service.RepositoryName)
	ref := v.Run.CommitSHA
	if ref == "" {
		ref = v.Service.CommitSHA
	}
	file := "`" + t.Path + "`"
	if ref != "" {
		file = "[" + t.Path + "](" + repo + "/blob/" + url.PathEscape(ref) + "/" +
			escapeSegments(strings.TrimPrefix(t.Path, "/")) + ")"
	}
	body := []string{
		"**Test:** " + name,
		"**File:** " + file,
	}
	if v.Session != "" {
		body = append(body, "**Session:** "+v.Session)
	}
	if v.Env != "" {
		body = append(body, "**Environment:** "+v.Env)
	}
	run := "#" + id(v.Run.ID) + " (" + v.Service.DisplayName() + ")"
	if v.PageURL != "" {
		run = "[" + run + "](" + v.PageURL + ")"
	}
	body = append(body, "**Run:** "+run)
	if v.Case != nil && v.Case.Description != "" {
		body = append(body, "**Description:** "+v.Case.Description)
	}
	q := url.Values{}
	q.Set("title", "Manual test: "+name)
	q.Set("body", strings.Join(body, "\n"))
	return repo + "/issues/new?" + q.Encode()
}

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
// steps are the marks to preselect on the steps, from the saved result.
func testCaseBody(v ManualRunView, steps []string) g.Node {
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
				// Stored with the result. app.js also picks Pass when
				// every step passed and Fail when one failed.
				h.Td(h.Div(h.Class("radio-wrapper"),
					stepRadio(n, store.ResultPass, "Mark step "+n+" as passed", stepMark(steps, s.i) == store.ResultPass),
					stepRadio(n, store.ResultFail, "Mark step "+n+" as failed", stepMark(steps, s.i) == store.ResultFail),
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

// stepMark is the saved mark of the step with 0-based index i, or "".
func stepMark(steps []string, i int) string {
	if i < len(steps) {
		return steps[i]
	}
	return ""
}

func stepRadio(n, result, label string, checked bool) g.Node {
	return h.Label(h.Class("custom-radio"), h.Title(label),
		h.Input(h.Type("radio"), h.Name("step-"+n), h.Value(result), h.FormAttr(ManualFormID), h.Class("radio-"+result),
			g.Attr("aria-label", label), g.If(checked, h.Checked())),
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
