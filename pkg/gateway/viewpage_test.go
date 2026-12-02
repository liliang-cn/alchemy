package gateway_test

import (
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/gateway"
	"github.com/liliang-cn/alchemy/web"
)

// viewerPage is what a browser gets for one job: the served document and the
// embedded script that draws it. The page's words live in the script, so the
// assertions on what the page can say are made against both.
func viewerPage(t *testing.T, f *fixture) string {
	t.Helper()
	return pageBody(t, f, gateway.ViewPrefix+"jobs/"+f.aDDLJob(t)) + bundle(t)
}

// bundle is every file of the embedded view, concatenated.
func bundle(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	err := fs.WalkDir(web.Dist(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(web.Dist(), path)
		b.Write(raw)
		return err
	})
	if err != nil {
		t.Fatalf("read the embedded view: %v", err)
	}
	return b.String()
}

// stylesheets is every embedded .css file.
func stylesheets(t *testing.T) []string {
	t.Helper()
	paths, err := fs.Glob(web.Dist(), "assets/*.css")
	if err != nil || len(paths) == 0 {
		t.Fatalf("the embedded view has no stylesheet: %v", err)
	}
	var out []string
	for _, p := range paths {
		raw, _ := fs.ReadFile(web.Dist(), p)
		out = append(out, string(raw))
	}
	return out
}

// asset is the path of one embedded file under assets/, for the routes that
// name one.
func asset(t *testing.T) string {
	t.Helper()
	entries, err := fs.ReadDir(web.Dist(), "assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("the embedded view has no assets: %v", err)
	}
	return entries[0].Name()
}

func pageBody(t *testing.T, f *fixture, path string) string {
	t.Helper()
	resp := f.do(t, http.MethodGet, path, testToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", path, resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(raw)
}

// The offline guarantee, as a test rather than as a promise in a comment.
//
// This runs on a private VM. A page that pulls a graph library from a CDN
// renders a blank rectangle on a machine with no route out, and does it
// silently — a script that fails to load raises nothing a person sees, so the
// symptom is "the viewer is broken" and the cause is three networks away. The
// only way to be sure is to have nothing to fetch, so the assertion is that
// the document references no external origin at all.
func TestThePageFetchesNothingFromTheNetwork(t *testing.T) {
	f := serve(t, harness{})
	id := f.aDDLJob(t)

	external := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']\s*(https?:)?//`)
	for _, page := range []string{
		pageBody(t, f, gateway.ViewPrefix),
		pageBody(t, f, gateway.ViewPrefix+"jobs/"+id),
		bundle(t),
	} {
		if m := external.FindString(page); m != "" {
			t.Errorf("the page references an external resource (%q); on a VM with no internet it renders nothing and says nothing", m)
		}
		for _, host := range []string{"cdn.", "unpkg", "jsdelivr", "cdnjs", "googleapis", "fonts.g"} {
			if strings.Contains(page, host) {
				t.Errorf("the page mentions %q", host)
			}
		}
	}
}

// The unauthenticated answer is a page a person can act on. It is the body of
// a 401 rather than a route of its own (see viewauth_test.go), so what is
// tested here is only that the body is usable: it has somewhere to type the
// token, and it says where the token goes.
func TestTheUnauthenticatedPageOffersAWayIn(t *testing.T) {
	f := serve(t, harness{})
	req, err := http.NewRequest(http.MethodGet, f.http.URL+gateway.ViewPrefix, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Accept", "text/html")
	resp, err := f.http.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), testToken) {
		t.Fatal("the 401 body contains the token")
	}
	// The 401 body is the view itself, and its script draws the sign-in form.
	page := string(raw) + bundle(t)
	if !strings.Contains(page, "`password`") && !strings.Contains(page, `"password"`) {
		t.Error("no password field; a person navigating here has no way to present a token")
	}
	if !strings.Contains(page, gateway.ViewPrefix+"session") {
		t.Errorf("the page does not name %ssession, which is where the token goes", gateway.ViewPrefix)
	}
	if strings.Contains(page, testToken) {
		t.Fatal("the 401 body contains the token")
	}
}

// §5b's obligations are what separate this viewer from one for a different
// product, so the page has to be able to say all of them. These are the words
// that must be in the document: the counts block §5 requires in full, and the
// producer split §5b calls the field that matters.
//
// Asserting on the markup is coarse and it is the right coarseness: a template
// that quietly loses the violations counter is a viewer that shows a run with
// four hundred violations as a success, and no Go test of a handler would
// catch it.
func TestThePageCanSayEverySectionFiveNumber(t *testing.T) {
	f := serve(t, harness{})
	page := viewerPage(t, f)
	for _, name := range []string{
		"entities", "relations", "deterministic", "inferred",
		"violations", "conflicts", "duplicates", "chunks_empty", "guesses",
	} {
		if !strings.Contains(page, name) {
			t.Errorf("the page never mentions %q; §5 says every returned graph carries that number", name)
		}
	}
	for _, producer := range []string{"ddl", "graph-import", "llm-extract", "tabular"} {
		if !strings.Contains(page, producer) {
			t.Errorf("the page never mentions the %q producer; §5b's field that matters cannot be the primary encoding if the legend cannot name it", producer)
		}
	}
	if !strings.Contains(page, "<noscript") {
		t.Error("no <noscript>; a browser with scripting off must be told why the page is empty rather than shown an empty page")
	}
	// Light is the default and dark is opt-in, never the operating system's
	// choice: the rule must exist and must be keyed on data-theme.
	if !strings.Contains(page, `[data-theme=dark]`) && !strings.Contains(page, `[data-theme="dark"]`) {
		t.Error("the page has no opt-in dark-mode rule")
	}
	// Checked on the stylesheet: the toast library carries a "system" theme
	// in its script, and the page pins it to light.
	for _, css := range stylesheets(t) {
		if strings.Contains(css, "prefers-color-scheme") {
			t.Error("the stylesheet follows the operating system into dark mode; light is the default")
		}
	}
}

// Every verb the review queue takes has a control on the page.
//
// This is the test that would have caught a page with no Accept. pkg/review
// takes four verbs; three of them name a queue item, and the page could send
// two. That gap is not cosmetic: a duplicate pair is answered "these are two
// things" with accept, merge.go refuses reject on a duplicate item outright,
// and edit means merge — so with accept missing there was no way to keep two
// records that a reviewer believes in, and the job stayed held until somebody
// left the browser and used the RPC.
//
// Asserting on the markup is coarse, and it is the right coarseness for the
// same reason the counts test gives: no Go test of a handler notices that a
// button is gone.
func TestThePageCanSendEveryVerbThatNamesAQueueItem(t *testing.T) {
	f := serve(t, harness{})
	page := viewerPage(t, f)
	for _, verb := range []string{"REVIEW_VERB_ACCEPT", "REVIEW_VERB_EDIT", "REVIEW_VERB_REJECT"} {
		if !strings.Contains(page, verb) {
			t.Errorf("the page never sends %s; it is a verb the queue takes and a reviewer who needs it has to leave the browser", verb)
		}
	}
}

// A held job's findings reach the page from the queue, not only from the graph.
//
// WatchJob carries counts and conflicts and nothing else, which is viewdata.go's
// own decision and a sound one. The consequence is that a job held with
// duplicates or unchecked records rather than conflicts has no graph to draw,
// so the page draws the records the queue names: it must fetch the findings
// route and read each item's targets.
func TestAHeldJobDrawsTheQueueItCanStillBeAskedAbout(t *testing.T) {
	f := serve(t, harness{})
	page := viewerPage(t, f)
	for _, needed := range []string{"/findings", "REF_KIND_RELATION", "REF_KIND_ENTITY", "targets"} {
		if !strings.Contains(page, needed) {
			t.Errorf("the page never mentions %s; a job held by anything but a conflict has nothing to draw and nothing to list", needed)
		}
	}
}

// A conflict is answered as one queue item about its subject, so the review
// panel is titled by the item and shows both claims beside it. The old page
// drew each side as its own node and once titled the panel by the side
// clicked while the buttons acted on the subject; the claims are now shown
// side by side under the item, read from the held graph's conflicts.
func TestAConflictItemShowsBothClaims(t *testing.T) {
	f := serve(t, harness{})
	page := viewerPage(t, f)
	for _, needed := range []string{"REVIEW_KIND_CONFLICT", "conflicts", "statement"} {
		if !strings.Contains(page, needed) {
			t.Errorf("the page never mentions %s; a conflict item cannot show the two claims it asks about", needed)
		}
	}
}
