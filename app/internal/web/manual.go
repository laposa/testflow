package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"unicode/utf8"

	"github.com/laposa/testflow/app-go/internal/auth"
	"github.com/laposa/testflow/app-go/internal/github"
	"github.com/laposa/testflow/app-go/internal/store"
	"github.com/laposa/testflow/app-go/internal/testcase"
	"github.com/laposa/testflow/app-go/internal/web/views"
)

// ManualRuns saves results of manual runs and finishes them (store.Store).
type ManualRuns interface {
	SaveManualResult(ctx context.Context, runID int64, r store.TestResult) error
	FinishManualRun(ctx context.Context, runID, userID int64) error
}

// maxComment caps a tester's comment, in characters.
const maxComment = 10000

// Manual run messages (spec §8.7).
const (
	msgChooseResult   = "Choose pass or fail, or skip the test."
	msgCommentTooLong = "The comment is too long."
	msgRunFinished    = "This run is already finished."
	msgCaseFailed     = "Could not load the test case from GitHub. You can still record the result."
	msgCaseMissing    = "The test case is not in the repository at this commit. You can still record the result."
)

// showManual answers GET /sessions/{id}/runs/{run}/manual: the wizard at
// ?test={n} (1-based), or at the first test without a result (spec §8.7;
// legacy: ManualTestRun::loadRun). htmx gets the wizard block, a normal
// request the wizard page.
func (s *server) showManual(w http.ResponseWriter, r *http.Request) {
	ts, d, svc, ok := s.loadManualRun(w, r)
	if !ok {
		return
	}
	v := views.ManualRunView{SessionID: ts.ID, Run: d, Service: svc, Tests: manualTests(svc)}
	v.Index = firstOpen(v.Tests, d)
	if n, err := strconv.Atoi(r.URL.Query().Get("test")); err == nil {
		v.Index = min(max(n-1, 0), len(v.Tests)-1)
	}
	s.renderManual(w, r, http.StatusOK, ts, v)
}

// saveManual stores the result of one test (legacy:
// ManualTestRun::updateResults) and shows the next. Saving the last test
// finishes the run, which skips the tests without a result.
func (s *server) saveManual(w http.ResponseWriter, r *http.Request) {
	ts, d, svc, ok := s.loadManualRun(w, r)
	if !ok {
		return
	}
	testID, ok := pathID(w, r, "test")
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	v := views.ManualRunView{SessionID: ts.ID, Run: d, Service: svc, Tests: manualTests(svc), Index: -1}
	for i, t := range v.Tests {
		if t.ID == testID {
			v.Index = i
		}
	}
	if v.Index < 0 {
		http.NotFound(w, r)
		return
	}
	res := store.TestResult{TestID: testID, Status: r.PostForm.Get("result"), Comment: r.PostForm.Get("comment"),
		Steps: stepMarks(r.PostForm)}
	if r.PostForm.Has("skip") {
		res.Status = store.ResultSkipped
	}
	switch {
	case res.Status != store.ResultPass && res.Status != store.ResultFail && res.Status != store.ResultSkipped:
		v.Errors = []string{msgChooseResult}
	case utf8.RuneCountInString(res.Comment) > maxComment:
		v.Errors = []string{msgCommentTooLong}
	}
	if len(v.Errors) > 0 {
		v.Draft = &res
		s.renderManual(w, r, http.StatusUnprocessableEntity, ts, v)
		return
	}

	ctx := r.Context()
	err := s.Manual.SaveManualResult(ctx, d.ID, res)
	last := v.Index == len(v.Tests)-1
	if err == nil && last {
		u, _ := auth.UserFrom(ctx)
		err = s.Manual.FinishManualRun(ctx, d.ID, u.ID)
	}
	switch {
	case errors.Is(err, store.ErrConflict):
		v.Run.Status = store.RunSuccess // finished meanwhile
		v.Errors = []string{msgRunFinished}
		s.renderManual(w, r, http.StatusConflict, ts, v)
		return
	case err != nil:
		s.pageError(w, r, "save manual result", err)
		return
	}
	base := "/sessions/" + strconv.FormatInt(ts.ID, 10)
	if last {
		if !isHTMX(r) {
			http.Redirect(w, r, base, http.StatusSeeOther)
			return
		}
		v.Run.Status = store.RunSuccess
		s.renderManual(w, r, http.StatusOK, ts, v)
		return
	}
	if !isHTMX(r) {
		http.Redirect(w, r, manualURL(ts.ID, d.ID, v.Index+1), http.StatusSeeOther)
		return
	}
	if v.Run, err = s.Runs.RunDetail(ctx, ts.ID, d.ID); err != nil {
		s.pageError(w, r, "load run", err)
		return
	}
	v.Index++
	s.renderManual(w, r, http.StatusOK, ts, v)
}

// finishManual answers POST /sessions/{id}/runs/{run}/finish from the run
// list (legacy: ManualTestRun::markRunAsFinished): tests without a result
// are skipped. The run list comes back, or the session page without htmx.
func (s *server) finishManual(w http.ResponseWriter, r *http.Request) {
	ts, d, _, ok := s.loadManualRun(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	u, _ := auth.UserFrom(ctx)
	var msgs []string
	err := s.Manual.FinishManualRun(ctx, d.ID, u.ID)
	switch {
	case errors.Is(err, store.ErrConflict):
		msgs = []string{"Run " + strconv.FormatInt(d.ID, 10) + " is already finished."}
	case err != nil:
		s.runsError(w, r, "finish manual run", err)
		return
	}
	if !isHTMX(r) && len(msgs) == 0 {
		http.Redirect(w, r, "/sessions/"+strconv.FormatInt(ts.ID, 10), http.StatusSeeOther)
		return
	}
	s.renderRuns(w, r, http.StatusOK, ts, parseRunState(r), msgs, isHTMX(r))
}

// maxSteps bounds the step-N fields read from the form.
const maxSteps = 500

// stepMarks are the step-N radios of the form (N from 1), in step order:
// pass, fail or "" for a step left unmarked, up to the last marked step.
// Other values are ignored.
func stepMarks(form url.Values) []string {
	var marks []string
	for n := 1; n <= maxSteps; n++ {
		v := form.Get("step-" + strconv.Itoa(n))
		if v != store.ResultPass && v != store.ResultFail {
			continue
		}
		for len(marks) < n-1 {
			marks = append(marks, "")
		}
		marks = append(marks, v)
	}
	return marks
}

// manualURL is the wizard page at the test with the given 0-based index.
func manualURL(sessionID, runID int64, index int) string {
	return "/sessions/" + strconv.FormatInt(sessionID, 10) + "/runs/" + strconv.FormatInt(runID, 10) +
		"/manual?test=" + strconv.Itoa(index+1)
}

// loadManualRun is loadRun for a manual run; another run is a 404.
func (s *server) loadManualRun(w http.ResponseWriter, r *http.Request) (store.TestSession, store.RunDetail, store.Service, bool) {
	ts, d, svc, ok := s.loadRun(w, r)
	if ok && (d.Type != store.RunManual || len(manualTests(svc)) == 0) {
		http.NotFound(w, r)
		return store.TestSession{}, store.RunDetail{}, store.Service{}, false
	}
	return ts, d, svc, ok
}

// renderManual loads the current test case and renders the wizard, as a
// fragment for htmx or as a page. For htmx it also puts the current test
// into the address bar (?test=N), so a reload or a shared link opens the
// same test. It replaces the history entry instead of pushing one: going
// back would ask for the whole page with HX-Request set, and get the
// fragment.
func (s *server) renderManual(w http.ResponseWriter, r *http.Request, status int, ts store.TestSession, v views.ManualRunView) {
	if v.Run.Status == store.RunInProgress {
		v.Session, v.Env = ts.Name, ts.Environment
		v.PageURL = s.absURL(r, manualURL(ts.ID, v.Run.ID, v.Index))
		s.loadTestCase(r.Context(), &v)
	}
	if isHTMX(r) {
		if v.Run.Status == store.RunInProgress {
			w.Header().Set("HX-Replace-Url", manualURL(ts.ID, v.Run.ID, v.Index))
		}
		s.render(w, r, status, views.ManualRun(v))
		return
	}
	s.render(w, r, status, views.ManualRunPage(s.page(r, "Run #"+strconv.FormatInt(v.Run.ID, 10)), ts, v))
}

// loadTestCase reads the current test's file at the run's commit and
// parses it. Problems are shown in the wizard, which still records the
// result (spec §8.8).
func (s *server) loadTestCase(ctx context.Context, v *views.ManualRunView) {
	t := v.Tests[v.Index]
	b, err := s.TestFiles.File(ctx, v.Service.RepositoryName, t.Path, runRef(v.Run, v.Service))
	switch {
	case errors.Is(err, github.ErrNotFound):
		v.LoadError = msgCaseMissing
		return
	case err != nil:
		s.Logger.WarnContext(ctx, "load test case failed", "run.id", v.Run.ID, "test.id", t.ID, "err", err)
		v.LoadError = msgCaseFailed
		return
	}
	tc, err := testcase.Parse(b)
	if err != nil {
		v.Raw, v.ParseError = string(b), err.Error()
		return
	}
	v.Case, v.Warnings = &tc, tc.Warnings(t.Name)
}

// manualTests are the tests of a manual service in wizard order.
func manualTests(svc store.Service) []store.Test {
	var tests []store.Test
	for _, suite := range svc.Suites {
		tests = append(tests, suite.Tests...)
	}
	return tests
}

// firstOpen is the index of the first test without a result, or 0.
func firstOpen(tests []store.Test, d store.RunDetail) int {
	for i, t := range tests {
		if _, ok := d.Results[t.ID]; !ok {
			return i
		}
	}
	return 0
}

// fileCache keeps test files read from GitHub. A file at a commit never
// changes, so entries do not expire; the cache starts over when it would
// hold more than fileCacheBytes (legacy cached each test case for an
// hour). Files over fileCacheMaxFile are not kept: test cases are a few
// KB, while "Show file contents" can read any test file.
type fileCache struct {
	TestFiles
	mu    sync.Mutex
	files map[string][]byte
	size  int // bytes held
}

const (
	fileCacheBytes   = 16 << 20
	fileCacheMaxFile = 1 << 20
)

func newFileCache(f TestFiles) *fileCache {
	return &fileCache{TestFiles: f, files: map[string][]byte{}}
}

func (c *fileCache) File(ctx context.Context, repo, path, ref string) ([]byte, error) {
	key := url.PathEscape(repo) + "/" + url.PathEscape(ref) + "/" + path
	c.mu.Lock()
	b, ok := c.files[key]
	c.mu.Unlock()
	if ok {
		return b, nil
	}
	b, err := c.TestFiles.File(ctx, repo, path, ref)
	if err != nil {
		return nil, err
	}
	if len(b) > fileCacheMaxFile {
		return b, nil
	}
	c.mu.Lock()
	if _, ok := c.files[key]; !ok {
		if c.size+len(b) > fileCacheBytes {
			clear(c.files)
			c.size = 0
		}
		c.files[key] = b
		c.size += len(b)
	}
	c.mu.Unlock()
	return b, nil
}
