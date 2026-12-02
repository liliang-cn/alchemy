package gateway_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/gateway"
)

// A person arriving without a job ID starts from the job list, and can start
// a job from the same page: upload through /ui/sources, create through
// /ui/jobs, and find it in the list.
func TestTheLandingPageListsJobsAndCanStartOne(t *testing.T) {
	f := serve(t, harness{})
	existing := f.aDDLJob(t)

	home := pageBody(t, f, gateway.ViewPrefix) + bundle(t)
	for _, want := range []string{"/ui/jobs", "/ui/sources", "Review every record"} {
		if !strings.Contains(home, want) {
			t.Errorf("the landing page never mentions %q", want)
		}
	}

	resp := f.do(t, http.MethodPost, gateway.ViewPrefix+"sources?name=more.sql&kind=SOURCE_KIND_DDL&media_type=application/sql",
		testToken, strings.NewReader("CREATE TABLE u (id int);"), "Content-Type", "application/octet-stream")
	var src struct {
		ID string `json:"id"`
	}
	decode(t, resp, &src)
	if src.ID == "" {
		t.Fatal("upload through /ui/sources returned no source id")
	}
	resp = f.do(t, http.MethodPost, gateway.ViewPrefix+"jobs", testToken,
		strings.NewReader(`{"source_ids":["`+src.ID+`"],"part":"schema"}`), "Content-Type", "application/json")
	var job struct {
		ID string `json:"id"`
	}
	decode(t, resp, &job)
	if job.ID == "" {
		t.Fatal("create through /ui/jobs returned no job id")
	}

	resp = f.do(t, http.MethodGet, gateway.ViewPrefix+"jobs", testToken, nil)
	var list struct {
		Jobs []struct {
			Job struct {
				ID string `json:"id"`
			} `json:"job"`
			Sources []string `json:"sources"`
		} `json:"jobs"`
	}
	decode(t, resp, &list)
	if len(list.Jobs) != 2 || list.Jobs[0].Job.ID != job.ID || list.Jobs[1].Job.ID != existing {
		t.Fatalf("list = %+v, want %s then %s", list.Jobs, job.ID, existing)
	}
	if len(list.Jobs[0].Sources) != 1 || list.Jobs[0].Sources[0] != "more.sql" {
		t.Fatalf("sources = %v, want [more.sql]", list.Jobs[0].Sources)
	}
}

func decode(t *testing.T, resp *http.Response, into any) {
	t.Helper()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
}
