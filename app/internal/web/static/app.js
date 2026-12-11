// TestFlow client behaviour that native HTML and htmx don't cover (spec §10, D17).
// Loaded as an external file so it fits the self-only Content-Security-Policy.
'use strict';

// Test tree "select all" (legacy: resources/js/app.js selectChildElements).
// A group checkbox in a <summary> checks or clears every test below it, and
// each group checkbox shows whether all, some (indeterminate) or none of its
// tests are selected.
(function () {
    function syncGroups(tree) {
        // Deepest groups first, so parents see their children's final state.
        const groups = Array.from(tree.querySelectorAll('.list')).reverse();
        for (const list of groups) {
            const box = list.querySelector(':scope > summary .group-selector');
            if (!box) continue;
            const tests = list.querySelectorAll('.test-selector');
            const checked = list.querySelectorAll('.test-selector:checked').length;
            box.checked = tests.length > 0 && checked === tests.length;
            box.indeterminate = checked > 0 && checked < tests.length;
        }
    }

    document.addEventListener('change', function (e) {
        const box = e.target;
        if (!(box instanceof HTMLInputElement) || box.type !== 'checkbox') return;
        const tree = box.closest('.list-interactive');
        if (!tree) return;
        if (box.classList.contains('group-selector')) {
            box.closest('.list').querySelectorAll('.test-selector').forEach(function (t) {
                t.checked = box.checked;
            });
        }
        syncGroups(tree);
    });

    // The script is deferred, so the DOM is parsed: reflect a selection kept
    // after a validation error.
    document.querySelectorAll('.list-interactive').forEach(syncGroups);
})();

// A form marked data-submit-once disables its submit buttons once it is
// sent, so a double click does not submit it twice (e.g. two sessions).
// The browser skips the submit event while required fields are invalid, so
// the buttons stay usable until the form can actually be sent.
(function () {
    document.addEventListener('submit', function (e) {
        const form = e.target;
        if (!(form instanceof HTMLFormElement) || !form.hasAttribute('data-submit-once')) return;
        if (form.dataset.submitted) {
            e.preventDefault();
            return;
        }
        form.dataset.submitted = 'true';
        form.querySelectorAll('button[type="submit"]:enabled, input[type="submit"]:enabled').forEach(function (b) {
            b.disabled = true;
            b.dataset.disabledOnSubmit = 'true';
        });
    });

    // Going back to the page can restore it from the back/forward cache with
    // the buttons still disabled. Only the ones disabled here are restored;
    // the server disables Create when there are no tests.
    window.addEventListener('pageshow', function (e) {
        if (!e.persisted) return;
        document.querySelectorAll('form[data-submit-once]').forEach(function (form) {
            delete form.dataset.submitted;
            form.querySelectorAll('[data-disabled-on-submit]').forEach(function (b) {
                b.disabled = false;
                delete b.dataset.disabledOnSubmit;
            });
        });
    });
})();

// Run list button label (legacy: "Run Selected Tests (n)" or "Run All
// Tests"). The server renders the right label; this keeps it in step with
// the checkboxes. The run list is replaced by htmx, so listen on document.
(function () {
    document.addEventListener('change', function (e) {
        const box = e.target;
        if (!(box instanceof HTMLInputElement) || !box.classList.contains('run-selector') || !box.form) return;
        const button = box.form.querySelector('[data-run-button]');
        if (!button) return;
        const n = box.form.querySelectorAll('.run-selector:checked').length;
        button.textContent = n > 0 ? 'Run Selected Tests (' + n + ')' : 'Run All Tests';
    });
})();

// Test file dialog on the run page (legacy: openModal in
// sessions/run.blade.php). A test name links to the raw file; this loads it
// into the <dialog> instead of a new tab. The text goes in as textContent,
// so the file is never parsed as HTML. Escape and the focus trap come from
// the browser; a click on the backdrop closes the dialog.
(function () {
    const dialog = document.getElementById('test-dialog');
    if (!dialog) return;
    const title = dialog.querySelector('h2');
    const loading = dialog.querySelector('.loading');
    const content = dialog.querySelector('.content');
    const edit = dialog.querySelector('.edit-test');
    let current = null; // the request in flight, aborted by the next one

    function show(text, failed) {
        loading.hidden = true;
        content.hidden = false;
        content.textContent = text;
        content.classList.toggle('error', failed);
    }

    document.addEventListener('click', function (e) {
        const link = e.target instanceof Element && e.target.closest('a[data-test-file]');
        // Keep the browser's own handling for a new tab or window.
        if (!link || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
        e.preventDefault();

        if (current) current.abort();
        const request = new AbortController();
        current = request;
        title.textContent = link.textContent;
        const editURL = link.dataset.editUrl || '';
        edit.href = editURL || '#';
        edit.hidden = !editURL;
        loading.hidden = false;
        content.hidden = true;
        dialog.showModal();

        fetch(link.href, { signal: request.signal, credentials: 'same-origin' })
            .then(function (res) {
                // An expired sign-in redirects to the login page: go there
                // instead of showing its HTML as the file.
                if (res.redirected) {
                    window.location.assign(res.url);
                    return;
                }
                const plain = (res.headers.get('Content-Type') || '').startsWith('text/plain');
                if (res.ok && plain) return res.text().then(function (t) { show(t, false); });
                if (res.ok) {
                    show('Could not load the file.', true);
                    return;
                }
                show(res.status === 404 ? 'The file is not in the repository at this commit.'
                    : 'Could not load the file from GitHub.', true);
            })
            .catch(function (err) {
                if (err.name !== 'AbortError') show('Could not load the file.', true);
            });
    });

    // The dialog has no padding of its own, so a click on it is a click
    // on the backdrop.
    dialog.addEventListener('click', function (e) {
        if (e.target === dialog) dialog.close();
    });
    dialog.addEventListener('close', function () {
        if (current) current.abort();
        current = null;
    });
})();

// Manual run wizard page: "Create issue" adds the comment typed so far to
// the issue body. The link is built by the server and works without JS.
(function () {
    document.addEventListener('click', function (e) {
        const link = e.target instanceof Element && e.target.closest('a.create-issue');
        if (!link) return;
        const form = link.closest('form');
        const comment = form && form.querySelector('textarea[name="comment"]');
        const text = comment ? comment.value.trim() : '';
        const url = new URL(link.getAttribute('href'));
        const body = (url.searchParams.get('body') || '').split('\n\n**Comment:**')[0];
        url.searchParams.set('body', text ? body + '\n\n**Comment:**\n' + text : body);
        link.href = url.toString();
    });
})();

// Manual run wizard page: a new test starts at the top of the page.
(function () {
    document.addEventListener('htmx:after:swap', function (e) {
        const content = document.getElementById('manual-run-content');
        if (content && e.target instanceof Node && content.contains(e.target)) window.scrollTo(0, 0);
    });
})();

// Manual run wizard: "Search …" in the test dropdown swaps it for a text
// field listing the same tests in a <datalist>. The dropdown stays in the
// form, hidden, and carries the choice: picking a test from the list sets
// it and lets the change event reach htmx, which loads that test. Other
// text loads nothing; leaving the field with it brings the dropdown back.
(function () {
    function match(input) {
        const option = Array.from(input.list ? input.list.options : []).find(function (o) {
            return o.value === input.value;
        });
        return option ? option.dataset.test : null;
    }

    function restore(input, select) {
        input.list && input.list.remove();
        input.remove();
        select.hidden = false;
        select.focus();
    }

    function search(select) {
        // Back to the current test, so the form never sends "".
        const current = Array.from(select.options).find(function (o) { return o.defaultSelected; });
        select.value = current ? current.value : select.options[1].value;

        const list = document.createElement('datalist');
        list.id = 'manual-run-tests';
        Array.from(select.options).forEach(function (o) {
            if (o.value === '') return;
            const option = document.createElement('option');
            option.value = o.text;
            option.dataset.test = o.value;
            list.append(option);
        });
        const input = document.createElement('input');
        input.type = 'text';
        input.className = 'test-pagination-search';
        input.placeholder = 'Search …';
        input.autocomplete = 'off';
        input.setAttribute('list', list.id);
        input.setAttribute('aria-label', 'Search tests');
        input.addEventListener('keydown', function (e) {
            // Enter submits the form: only for a test from the list.
            if (e.key === 'Enter' && !match(input)) e.preventDefault();
            if (e.key === 'Escape') {
                e.preventDefault();
                restore(input, select);
            }
        });
        input.addEventListener('blur', function () {
            if (input.isConnected && !match(input)) restore(input, select);
        });
        select.hidden = true;
        select.after(input, list);
        input.focus();
    }

    // Capture: this runs before htmx sees the change on the form.
    document.addEventListener('change', function (e) {
        const el = e.target;
        if (el instanceof HTMLSelectElement && el.matches('.test-pagination-select') && el.value === '') {
            e.stopPropagation();
            search(el);
        } else if (el instanceof HTMLInputElement && el.matches('.test-pagination-search')) {
            const test = match(el);
            const select = el.form && el.form.querySelector('.test-pagination-select');
            if (!test || !select) {
                e.stopPropagation();
                return;
            }
            select.value = test;
        }
    }, true);
})();

// Manual test steps: marking every step passed picks Pass, and marking one
// failed picks Fail (legacy: list-runs.blade.php markTestAs). The step
// marks are not sent.
(function () {
    document.addEventListener('change', function (e) {
        const box = e.target;
        if (!(box instanceof HTMLInputElement) || !box.closest('.custom-radio')) return;
        const test = box.closest('.manual-test');
        if (!test) return;
        const passes = Array.from(test.querySelectorAll('.custom-radio .radio-pass'));
        const fails = Array.from(test.querySelectorAll('.custom-radio .radio-fail'));
        let pick = null;
        if (fails.some(function (f) { return f.checked; })) pick = test.querySelector('.result-fail');
        else if (passes.length > 0 && passes.every(function (p) { return p.checked; })) pick = test.querySelector('.result-pass');
        if (pick) pick.checked = true;
    });
})();

// Step image viewer. A thumbnail in a manual test step links to the full
// image (a new tab without JS); this shows it in a modal <dialog> instead,
// as large as the viewport allows. The dialog is made on first use and
// stacks above the wizard's dialog, so Escape closes only the image.
(function () {
    let dialog = null;
    let image = null;
    let caption = null;

    function make() {
        dialog = document.createElement('dialog');
        dialog.className = 'image-dialog';
        dialog.setAttribute('aria-label', 'Image');
        const form = document.createElement('form');
        form.method = 'dialog';
        form.className = 'image-dialog-close';
        const close = document.createElement('button');
        close.type = 'submit';
        close.className = 'close';
        close.setAttribute('aria-label', 'Close');
        close.textContent = '×';
        form.append(close);
        image = document.createElement('img');
        caption = document.createElement('p');
        caption.className = 'image-dialog-caption';
        dialog.append(form, image, caption);
        document.body.append(dialog);

        // The dialog has no padding, so a click on it is on the backdrop.
        dialog.addEventListener('click', function (e) {
            if (e.target === dialog) dialog.close();
        });
        // Stop loading a large image that is no longer shown.
        dialog.addEventListener('close', function () {
            image.removeAttribute('src');
        });
    }

    document.addEventListener('click', function (e) {
        const link = e.target instanceof Element && e.target.closest('a[data-image-viewer]');
        // Keep the browser's own handling for a new tab or window.
        if (!link || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        if (!dialog) make();
        const thumb = link.querySelector('img');
        const figcaption = link.closest('figure') && link.closest('figure').querySelector('figcaption');
        image.alt = thumb ? thumb.alt : '';
        image.src = link.href;
        caption.textContent = figcaption ? figcaption.textContent : '';
        caption.hidden = !figcaption;
        dialog.showModal();
    });
})();

// Copy a test input's value (legacy: copyValueToClipboard). The button
// says "Copied" for two seconds through a class.
(function () {
    document.addEventListener('click', function (e) {
        const button = e.target instanceof Element && e.target.closest('.copy-to-clipboard');
        if (!button || !navigator.clipboard) return;
        navigator.clipboard.writeText(button.textContent).then(function () {
            button.classList.add('copied');
            setTimeout(function () { button.classList.remove('copied'); }, 2000);
        });
    });
})();

// Report "Print" button (legacy: onclick="window.print()", an inline script
// the CSP forbids). It starts hidden, since it does nothing without JS.
(function () {
    document.querySelectorAll('[data-print]').forEach(function (b) { b.hidden = false; });
    document.addEventListener('click', function (e) {
        if (e.target instanceof Element && e.target.closest('[data-print]')) window.print();
    });
})();
