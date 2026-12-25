package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const bakeryID = "fdf37127-5906-4c4c-9005-4da8cf355adb"

func TestDeploysFixturesFollowSpec(t *testing.T) {
	assertFollowsSpecFor(t, http.MethodGet, "/api/v1/apps/{id}/deploys", 200, readFixture(t, "deploys.json"))
	assertFollowsSpecFor(t, http.MethodGet, "/api/v1/apps/{id}/deploys", 200, readFixture(t, "deploys_unknown.json"))
	assertFollowsSpecFor(t, http.MethodPost, "/api/v1/apps/{id}/rollback", 202, readFixture(t, "rollback_started.json"))
	assertFollowsSpecFor(t, http.MethodPost, "/api/v1/builds/{id}/retry", 202, readFixture(t, "build_retried.json"))
}

func TestDeploys(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "deploys.json")))

	deploys, err := client.Deploys(context.Background(), bakeryID, 5)
	if err != nil {
		t.Fatal(err)
	}

	if req.URL.Path != "/api/v1/apps/"+bakeryID+"/deploys" || req.URL.Query().Get("limit") != "5" {
		t.Errorf("request = %s", req.URL)
	}
	if len(deploys) != 3 {
		t.Fatalf("got %d deploys", len(deploys))
	}

	live, failed, old := deploys[0], deploys[1], deploys[2]
	if live.Status != "deployed" || *live.RollbackAvailable || live.Build == nil || live.Build.Commit[:7] != "ccccccc" {
		t.Errorf("live = %+v", live)
	}
	if failed.ErrorReason != "health check failed" {
		t.Errorf("failed = %+v", failed)
	}
	if !*old.RollbackAvailable || old.Build.ID != "b1a1d000-0000-4000-8000-000000000001" {
		t.Errorf("old = %+v", old)
	}
}

func TestDeploysWithoutAnswerFromBuildServer(t *testing.T) {
	client, _ := server(t, 200, string(readFixture(t, "deploys_unknown.json")))

	deploys, err := client.Deploys(context.Background(), bakeryID, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range deploys {
		if d.RollbackAvailable != nil {
			t.Errorf("%s: rollback_available = %v, want nil", d.ID, *d.RollbackAvailable)
		}
	}
}

func TestDeploysLimit(t *testing.T) {
	client, _ := server(t, 200, `{"data": []}`)
	for _, limit := range []int{0, 101} {
		if _, err := client.Deploys(context.Background(), bakeryID, limit); err == nil {
			t.Errorf("limit %d: no error", limit)
		}
	}
}

func TestRollback(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body = r.Method + " " + r.URL.Path + " " + string(data)
		w.WriteHeader(202)
		_, _ = w.Write(readFixture(t, "rollback_started.json"))
	}))
	t.Cleanup(srv.Close)
	client, _ := New(srv.URL, "key", "dev")

	build, err := client.Rollback(context.Background(), bakeryID, "de910000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}

	want := `POST /api/v1/apps/` + bakeryID + `/rollback {"data":{"attributes":{"deploy_id":"de910000-0000-4000-8000-000000000001"}}}`
	if body != want {
		t.Errorf("request = %s", body)
	}
	if build.ID != "b1a1d000-0000-4000-8000-000000000001" || build.Status != "success" {
		t.Errorf("build = %+v", build)
	}
}

func TestRollbackNotAvailable(t *testing.T) {
	client, _ := server(t, 409, `{"errors":[{"status":"409","code":"rollback_not_available","detail":"no"}]}`)

	_, err := client.Rollback(context.Background(), bakeryID, "x")
	var apiErr *Error
	if !errorsAs(err, &apiErr) || apiErr.Code != "rollback_not_available" {
		t.Errorf("err = %v", err)
	}
}

func TestRetryBuild(t *testing.T) {
	client, req := server(t, 202, string(readFixture(t, "build_retried.json")))

	build, err := client.RetryBuild(context.Background(), "f712304f-d4c6-4c1d-be59-40a3cb90920d")
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/builds/f712304f-d4c6-4c1d-be59-40a3cb90920d/retry") {
		t.Errorf("request = %s %s", req.Method, req.URL.Path)
	}
	if build.Status != "pending" {
		t.Errorf("build = %+v", build)
	}
}

func errorsAs(err error, target **Error) bool { return errors.As(err, target) }
