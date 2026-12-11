package web

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laposa/testflow/app-go/internal/store"
)

// fakeManual records saved results in the runs fake's details.
type fakeManual struct {
	mu       sync.Mutex
	runs     *fakeRuns
	saved    []store.TestResult
	finished []int64
	err      error // returned by both methods
}

func (f *fakeManual) SaveManualResult(_ context.Context, runID int64, r store.TestResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.saved = append(f.saved, r)
	f.runs.mu.Lock()
	defer f.runs.mu.Unlock()
	d := f.runs.details[runID]
	d.Results[r.TestID] = r
	f.runs.details[runID] = d
	return nil
}

func (f *fakeManual) FinishManualRun(_ context.Context, runID, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.finished = append(f.finished, runID)
	return nil
}

const loginCase = `name: login
suite: auth
description: User can log in.
steps:
  - action: [ "Open the page" ]
    input:
      user: { description: "A user", value: "qa@example.com" }
      locale: en
    result: [ "It opens", "Form shown" ]
`

// manualEnv adds a manual run (20) in progress to runsEnv's manual
// service 12, which gets three tests (41-43). Test 41 has a result, and
// the files of 41 and 42 are on GitHub at the session's commit.
func manualEnv(t *testing.T) (*testEnv, *http.Cookie) {
	t.Helper()
	e, cookie := runsEnv(t)
	ts := e.testSessions.sessions[3]
	ts.Services[2].CommitSHA = "disc"
	ts.Services[2].Branch = "main"
	ts.Services[2].Suites = []store.Suite{{ID: 30, Name: "auth", Tests: []store.Test{
		{ID: 41, Name: "login.manual.yaml", Path: "m/login.manual.yaml"},
		{ID: 42, Name: "logout.manual.yaml", Path: "m/logout.manual.yaml"},
		{ID: 43, Name: "reset.manual.yaml", Path: "m/reset.manual.yaml"},
	}}}
	e.testSessions.sessions[3] = ts
	started := time.Now().Add(-time.Hour)
	run := store.Run{ID: 20, ServiceID: 12, Type: "manual", Status: "in_progress", HasTotals: true, Passed: 1,
		CommitSHA: "disc", StartedAt: &started, CreatedAt: started}
	e.runs.runs[3] = append(e.runs.runs[3], run)
	e.runs.details[20] = store.RunDetail{Run: run, Results: map[int64]store.TestResult{
		41: {TestID: 41, Status: "pass", Comment: "fine"},
	}}
	e.runs.owner[20] = 3
	e.files.files = map[string]string{
		"m/login.manual.yaml@disc":  loginCase,
		"m/logout.manual.yaml@disc": "steps: [ unclosed",
	}
	return e, cookie
}

func TestManualRunList(t *testing.T) {
	e, cookie := manualEnv(t)
	body := get(e.h, "/sessions/3", cookie).Body.String()
	assertContains(t, body,
		`<span class="running">In progress</span>`,
		`<a href="/sessions/3/runs/20/manual" class="button filled">Complete manual tests</a>`,
		`formaction="/sessions/3/runs/20/finish" formnovalidate hx-post="/sessions/3/runs/20/finish" hx-target="#runs" hx-swap="outerHTML" hx-confirm="Finish run 20? Tests without a result are marked as skipped.">Mark run as finished</button>`,
	)
	// The wizard opens as its own page, not in a dialog.
	assertNotContains(t, body, `<dialog id="manual-run"`, "hx-get=\"/sessions/3/runs/20/manual\"")
	// Manual runs are not synced: no polling.
	assertNotContains(t, body, "every 30s")

	// The run page links to the wizard page and marks no test "not found".
	body = get(e.h, "/sessions/3/runs/20", cookie).Body.String()
	assertContains(t, body, " and is still in progress.",
		`<a href="/sessions/3/runs/20/manual" class="button filled">Complete manual tests</a>`,
		`<span class="pass">1 passed</span>`, `<div class="comment"><i>fine</i></div>`)
	assertNotContains(t, body, "not found")
}

func TestManualWizard(t *testing.T) {
	e, cookie := manualEnv(t)

	// It opens at the first test without a result, whose file does not
	// parse: the raw file is shown with the error.
	rec := getHTMX(e, "/sessions/3/runs/20/manual", cookie)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}
	// The address bar shows the test it opened at.
	if got := rec.Header().Get("HX-Replace-Url"); got != "/sessions/3/runs/20/manual?test=2" {
		t.Errorf("HX-Replace-Url = %q", got)
	}
	assertContains(t, rec.Body.String(),
		`<form method="get" action="/sessions/3/runs/20/manual" class="pages" hx-get="/sessions/3/runs/20/manual" hx-target="#manual-run-content" hx-swap="innerHTML" hx-trigger="submit, change" hx-sync="this:replace">`,
		`<select name="test" class="test-pagination-select" aria-label="Test"><option value="">Search …</option><option value="1">1. auth / `,
		`<option value="2" selected>2. auth / logout.manual.yaml</option>`,
		`<a class="prev" href="/sessions/3/runs/20/manual?test=1" hx-get="/sessions/3/runs/20/manual?test=1"`,
		`The test case could not be read (test case: yaml:`,
		`<pre class="manual-test-raw">steps: [ unclosed</pre>`,
		`<form id="manual-result" method="post" action="/sessions/3/runs/20/manual/42" hx-post="/sessions/3/runs/20/manual/42" hx-target="#manual-run-content" hx-swap="innerHTML" hx-sync="this:drop">`,
		`>Submit</button>`,
	)

	// Test 1 parses; its result is preselected with the comment.
	body := getHTMX(e, "/sessions/3/runs/20/manual?test=1", cookie).Body.String()
	assertContains(t, body,
		`<span title="description">User can log in.</span><a class="edit-test" href="https://github.com/laposa/shop/edit/main/m/login.manual.yaml" target="_blank" rel="noopener" title="Edit the test file on GitHub">Edit on GitHub</a>`,
		`<td>1</td><td>Open the page<div class="input"><div>user: A user: <button type="button" class="copy-to-clipboard" title="Copy to clipboard">qa@example.com</button></div><div>locale: en</div></div></td>`,
		`<ul class="bullet-list"><li>It opens</li><li>Form shown</li></ul>`,
		`<input type="radio" name="step-1" value="pass" form="manual-result" class="radio-pass" aria-label="Mark step 1 as passed">`,
		`>fine</textarea>`,
		`<input type="radio" name="result" value="pass" required class="result-pass" checked>`,
		`<span class="prev disabled" aria-hidden="true"></span>`,
	)
	// "Create issue" opens GitHub's new issue form, filled in.
	assertContains(t, body,
		`<div class="issue-actions"><a class="create-issue" href="https://github.com/laposa/shop/issues/new?body=`,
		`target="_blank" rel="noopener" title="Report a problem with this test on GitHub">Create issue</a></div>`,
	)
	issue := issueHref(t, body)
	if got, want := issue.Query().Get("title"), "Manual test: auth / login.manual.yaml"; got != want {
		t.Errorf("issue title = %q, want %q", got, want)
	}
	for _, want := range []string{
		"**Test:** auth / login.manual.yaml",
		"**File:** [m/login.manual.yaml](https://github.com/laposa/shop/blob/disc/m/login.manual.yaml)",
		"**Run:** [#20 (shop/web (manual))](http://example.com/sessions/3/runs/20/manual?test=1)",
		"**Description:** User can log in.",
	} {
		if !strings.Contains(issue.Query().Get("body"), want) {
			t.Errorf("issue body = %q, want it to contain %q", issue.Query().Get("body"), want)
		}
	}
	// "login" matches login.manual.yaml: no warning.
	assertNotContains(t, body, "does not match")

	// The last test is missing on GitHub; out-of-range pages are clamped.
	rec = getHTMX(e, "/sessions/3/runs/20/manual?test=99", cookie)
	if got := rec.Header().Get("HX-Replace-Url"); got != "/sessions/3/runs/20/manual?test=3" {
		t.Errorf("clamped: HX-Replace-Url = %q", got)
	}
	body = rec.Body.String()
	assertContains(t, body, msgCaseMissing, `value="3"`, `>Submit and finish</button>`, `<span class="next disabled"`)

	// Without htmx it is a page.
	body = get(e.h, "/sessions/3/runs/20/manual", cookie).Body.String()
	assertContains(t, body, "<!doctype html>", `<div id="manual-run-content"><div class="manual-wizard">`, "← Back to the session")

	// An automated run has no wizard; another session's run is not found.
	for _, target := range []string{"/sessions/3/runs/7/manual", "/sessions/4/runs/20/manual"} {
		if rec := get(e.h, target, cookie); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
}

func TestManualImages(t *testing.T) {
	e, cookie := manualEnv(t)
	e.files.files["m/reset.manual.yaml@disc"] = `name: reset
suite: auth
description: Reset the password.
steps:
  - action: [ "Open the page" ]
    action_images:
      - img/open page.png
      - path: /shared/form.svg
        caption: The <reset> form
    result: [ "It opens" ]
    result_images:
      - ../../outside.png
      - A description, not a path
`
	e.files.files["m/img/open page.png@disc"] = "PNG"
	e.files.files["shared/form.svg@disc"] = "<svg/>"
	e.files.files["m/notes.txt@disc"] = "text"

	body := getHTMX(e, "/sessions/3/runs/20/manual?test=3", cookie).Body.String()
	assertContains(t, body,
		// Action images are in the action cell, after the action.
		`<td>Open the page<div class="step-images" aria-label="Step 1 action images" role="group">`+
			`<figure class="step-image"><a href="/sessions/3/runs/20/tests/43/images/m/img/open%20page.png" target="_blank" rel="noopener" data-image-viewer title="open page.png">`+
			`<img src="/sessions/3/runs/20/tests/43/images/m/img/open%20page.png" alt="open page.png" width="200" loading="lazy" decoding="async"></a></figure>`+
			`<figure class="step-image"><a href="/sessions/3/runs/20/tests/43/images/shared/form.svg" target="_blank" rel="noopener" data-image-viewer title="The &lt;reset&gt; form">`+
			`<img src="/sessions/3/runs/20/tests/43/images/shared/form.svg" alt="The &lt;reset&gt; form" width="200" loading="lazy" decoding="async"></a>`+
			`<figcaption>The &lt;reset&gt; form</figcaption></figure></div></td>`,
		// Result images are in the result cell.
		`<td><ul class="bullet-list"><li>It opens</li></ul><div class="step-images" aria-label="Step 1 expected result images" role="group">`+
			`<figure class="step-image"><p class="error">The image “../../outside.png” is outside the repository.</p></figure></div></td>`,
		// Text in an image list is a warning.
		`Step 1, result_images: “A description, not a path” is not an image path (use caption for a description).`,
	)

	rec := get(e.h, "/sessions/3/runs/20/tests/43/images/m/img/open%20page.png", cookie)
	if rec.Code != http.StatusOK || rec.Body.String() != "PNG" || rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("Cache-Control") != "private, max-age=3600" {
		t.Errorf("png: status = %d, type = %q, cache = %q, body = %q", rec.Code, rec.Header().Get("Content-Type"),
			rec.Header().Get("Cache-Control"), rec.Body.String())
	}
	rec = get(e.h, "/sessions/3/runs/20/tests/43/images/shared/form.svg", cookie)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" ||
		rec.Header().Get("Content-Security-Policy") != imageCSP {
		t.Errorf("svg: status = %d, type = %q, csp = %q", rec.Code, rec.Header().Get("Content-Type"),
			rec.Header().Get("Content-Security-Policy"))
	}
	for target, want := range map[string]int{
		"/sessions/3/runs/20/tests/43/images/m/notes.txt":     http.StatusNotFound, // not an image
		"/sessions/3/runs/20/tests/43/images/m/missing.png":   http.StatusNotFound, // not on GitHub
		"/sessions/3/runs/20/tests/99/images/m/img/a.png":     http.StatusNotFound, // not a test of the run
		"/sessions/4/runs/20/tests/43/images/shared/form.svg": http.StatusNotFound,
	} {
		if rec := get(e.h, target, cookie); rec.Code != want {
			t.Errorf("%s: status = %d, want %d", target, rec.Code, want)
		}
	}
	e.files.err = errors.New("timeout")
	if rec := get(e.h, "/sessions/3/runs/20/tests/43/images/m/other.png", cookie); rec.Code != http.StatusBadGateway {
		t.Errorf("GitHub error: status = %d, want 502", rec.Code)
	}
}

func TestManualSave(t *testing.T) {
	e, cookie := manualEnv(t)

	// Without a choice the test is shown again with the message and the
	// comment kept.
	rec := postHTMX(e, "/sessions/3/runs/20/manual/42", url.Values{"comment": {"tried"}}, cookie)
	if rec.Code != http.StatusUnprocessableEntity || len(e.manual.saved) != 0 {
		t.Fatalf("no result: status = %d, saved = %v", rec.Code, e.manual.saved)
	}
	assertContains(t, rec.Body.String(), msgChooseResult, `>tried</textarea>`)

	// Skip wins over a chosen result and moves on to the next test.
	rec = postHTMX(e, "/sessions/3/runs/20/manual/42", url.Values{"result": {"pass"}, "skip": {"1"}, "comment": {"later"}}, cookie)
	if rec.Code != http.StatusOK || !reflect.DeepEqual(e.manual.saved[0], store.TestResult{TestID: 42, Status: "skipped", Comment: "later"}) {
		t.Fatalf("skip: status = %d, saved = %+v", rec.Code, e.manual.saved)
	}
	assertContains(t, rec.Body.String(), `value="3"`, `action="/sessions/3/runs/20/manual/43"`)
	if got := rec.Header().Get("HX-Replace-Url"); got != "/sessions/3/runs/20/manual?test=3" {
		t.Errorf("skip: HX-Replace-Url = %q", got)
	}

	// Without htmx: redirect to the next test.
	rec = postForm(e.h, "/sessions/3/runs/20/manual/41", url.Values{"result": {"fail"}}, cookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sessions/3/runs/20/manual?test=2" {
		t.Errorf("non-htmx save = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// The step marks are saved in step order, unmarked steps as "" and
	// other values ignored, and shown again on the test.
	marks := url.Values{"result": {"fail"}, "step-1": {"pass"}, "step-2": {"maybe"}, "step-3": {"fail"}}
	postHTMX(e, "/sessions/3/runs/20/manual/41", marks, cookie)
	if got := e.manual.saved[len(e.manual.saved)-1].Steps; !reflect.DeepEqual(got, []string{"pass", "", "fail"}) {
		t.Errorf("steps = %q", got)
	}
	assertContains(t, getHTMX(e, "/sessions/3/runs/20/manual?test=1", cookie).Body.String(),
		`<input type="radio" name="step-1" value="pass" form="manual-result" class="radio-pass" aria-label="Mark step 1 as passed" checked>`,
		`<input type="radio" name="step-1" value="fail" form="manual-result" class="radio-fail" aria-label="Mark step 1 as failed">`,
	)

	// The last test finishes the run and links to the results.
	rec = postHTMX(e, "/sessions/3/runs/20/manual/43", url.Values{"result": {"pass"}}, cookie)
	if rec.Code != http.StatusOK || len(e.manual.finished) != 1 {
		t.Errorf("last: status = %d, finished = %v", rec.Code, e.manual.finished)
	}
	// A finished run has no current test: the address stays.
	if got := rec.Header().Get("HX-Replace-Url"); got != "" {
		t.Errorf("last: HX-Replace-Url = %q, want none", got)
	}
	assertContains(t, rec.Body.String(), "Run #20 for shop/web (manual) is finished.", `href="/sessions/3/runs/20"`)
	rec = postForm(e.h, "/sessions/3/runs/20/manual/43", url.Values{"result": {"pass"}}, cookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sessions/3" {
		t.Errorf("non-htmx last = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// A run finished meanwhile.
	e.manual.err = store.ErrConflict
	rec = postHTMX(e, "/sessions/3/runs/20/manual/42", url.Values{"result": {"pass"}}, cookie)
	if rec.Code != http.StatusConflict {
		t.Errorf("finished run: status = %d", rec.Code)
	}
	assertContains(t, rec.Body.String(), msgRunFinished)

	// Other bad input.
	e.manual.err = nil
	long := url.Values{"result": {"pass"}, "comment": {strings.Repeat("x", maxComment+1)}}
	if rec := postHTMX(e, "/sessions/3/runs/20/manual/42", long, cookie); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), msgCommentTooLong) {
		t.Errorf("long comment: status = %d", rec.Code)
	}
	if rec := postHTMX(e, "/sessions/3/runs/20/manual/31", url.Values{"result": {"pass"}}, cookie); rec.Code != http.StatusNotFound {
		t.Errorf("test of another service: status = %d", rec.Code)
	}
	e.manual.err = errors.New("db down")
	if rec := postHTMX(e, "/sessions/3/runs/20/manual/42", url.Values{"result": {"pass"}}, cookie); rec.Code != http.StatusInternalServerError {
		t.Errorf("store error: status = %d", rec.Code)
	}
}

func TestManualFinish(t *testing.T) {
	e, cookie := manualEnv(t)
	rec := postHTMX(e, "/sessions/3/runs/20/finish", url.Values{"services": {"10"}}, cookie)
	if rec.Code != http.StatusOK || len(e.manual.finished) != 1 || e.manual.finished[0] != 20 {
		t.Fatalf("finish = %d, finished = %v", rec.Code, e.manual.finished)
	}
	// The run list comes back with the selection kept.
	assertContains(t, rec.Body.String(), `<div id="runs"`, `value="10" class="run-selector" aria-label="Select shop/web (automated)" checked`)

	if rec := postForm(e.h, "/sessions/3/runs/20/finish", url.Values{}, cookie); rec.Code != http.StatusSeeOther {
		t.Errorf("non-htmx finish = %d", rec.Code)
	}
	e.manual.err = store.ErrConflict
	assertContains(t, postHTMX(e, "/sessions/3/runs/20/finish", url.Values{}, cookie).Body.String(), "Run 20 is already finished.")
	if rec := postHTMX(e, "/sessions/3/runs/7/finish", url.Values{}, cookie); rec.Code != http.StatusNotFound {
		t.Errorf("automated run: status = %d", rec.Code)
	}
}

// countingFiles serves files of a given size and counts the reads.
type countingFiles struct {
	mu    sync.Mutex
	reads map[string]int
	size  int
}

func (f *countingFiles) File(_ context.Context, _, path, _ string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads[path]++
	if path == "missing" {
		return nil, errors.New("not there")
	}
	return make([]byte, f.size), nil
}

func TestFileCache(t *testing.T) {
	ctx := t.Context()
	src := &countingFiles{reads: map[string]int{}, size: 1 << 10}
	c := newFileCache(src)
	for range 2 {
		if b, err := c.File(ctx, "laposa/shop", "a", "sha"); err != nil || len(b) != 1<<10 {
			t.Fatalf("File = %d bytes, %v", len(b), err)
		}
	}
	if src.reads["a"] != 1 {
		t.Errorf("cached file read %d times, want 1", src.reads["a"])
	}
	// Another ref is another file; errors are not cached.
	_, _ = c.File(ctx, "laposa/shop", "a", "other")
	_, _ = c.File(ctx, "laposa/shop", "missing", "sha")
	_, _ = c.File(ctx, "laposa/shop", "missing", "sha")
	if src.reads["a"] != 2 || src.reads["missing"] != 2 {
		t.Errorf("reads = %v", src.reads)
	}

	// A file over the per-file limit is served but not kept.
	src.size = fileCacheMaxFile + 1
	_, _ = c.File(ctx, "laposa/shop", "big", "sha")
	_, _ = c.File(ctx, "laposa/shop", "big", "sha")
	if src.reads["big"] != 2 {
		t.Errorf("big file read %d times, want 2", src.reads["big"])
	}

	// The cache never holds more than fileCacheBytes: it starts over.
	src.size = fileCacheMaxFile
	for i := range fileCacheBytes/fileCacheMaxFile + 1 {
		_, _ = c.File(ctx, "laposa/shop", "f"+strconv.Itoa(i), "sha")
		if c.size > fileCacheBytes {
			t.Fatalf("cache holds %d bytes", c.size)
		}
	}
	if n := fileCacheBytes/fileCacheMaxFile + 1; len(c.files) >= n {
		t.Errorf("cache kept all %d files, want it to start over", len(c.files))
	}
}

// issueHref is the "Create issue" link's URL in body.
func issueHref(t *testing.T, body string) *url.URL {
	t.Helper()
	_, rest, ok := strings.Cut(body, `<a class="create-issue" href="`)
	if !ok {
		t.Fatal("no Create issue link")
	}
	href, _, _ := strings.Cut(rest, `"`)
	u, err := url.Parse(html.UnescapeString(href))
	if err != nil {
		t.Fatal(err)
	}
	return u
}
