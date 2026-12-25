package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// routeServer answers "METHOD /path" with a status and a fixture, or a body
// when the fixture starts with {. It records the calls that are not GET
// /api/v1/apps, with their bodies (control_plane 085).
type routeServer struct {
	url   string
	mu    sync.Mutex
	calls []string
}

type route struct {
	status  int
	fixture string
}

func newRouteServer(t *testing.T, routes map[string]route) *routeServer {
	t.Helper()
	s := &routeServer{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		key := r.Method + " " + r.URL.Path
		if key == "GET /api/v1/apps" {
			_, _ = w.Write([]byte(fixture(t, "apps_for_status.json")))
			return
		}

		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, strings.TrimSpace(strings.TrimPrefix(key, "")+" "+string(body)))
		s.mu.Unlock()

		rt, ok := routes[key]
		if !ok {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"errors":[{"status":"404","code":"not_found","detail":"Not found"}]}`))
			return
		}
		w.WriteHeader(rt.status)
		switch {
		case strings.HasPrefix(rt.fixture, "{"):
			_, _ = w.Write([]byte(rt.fixture))
		case rt.fixture != "":
			_, _ = w.Write([]byte(fixture(t, rt.fixture)))
		}
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *routeServer) made() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.calls, "\n")
}

const (
	bakeryApp     = "/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb"
	oldDeployID   = "de910000-0000-4000-8000-000000000001"
	liveDeployID  = "de910000-0000-4000-8000-000000000003"
	oldBuildID    = "b1a1d000-0000-4000-8000-000000000001"
	pendingDomain = "d0a10000-0000-4000-8000-000000000002"
)

// ---- deploys

func TestDeploys(t *testing.T) {
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/deploys": {200, "deploys.json"}})

	code, stdout, stderr := runWithAPI(t, s.url, "deploys", "bakery")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}

	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "ROLLBACK") {
		t.Fatalf("want a header and three deploys:\n%s", stdout)
	}
	for i, want := range [][]string{
		{"deployed", "ccccccc", "-", liveDeployID},
		{"deploy_failed", "bbbbbbb", "-"},
		{"reverted", "aaaaaaa", "yes", oldDeployID},
	} {
		for _, w := range want {
			if !strings.Contains(lines[i+1], w) {
				t.Errorf("line %d has no %q: %q", i+1, w, lines[i+1])
			}
		}
	}
}

func TestDeploysJSON(t *testing.T) {
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/deploys": {200, "deploys_unknown.json"}})

	code, stdout, _ := runWithAPI(t, s.url, "deploys", "bakery", "--json")
	if code != exitOK {
		t.Fatalf("exit code = %d", code)
	}

	var got []map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("not a JSON array: %v\n%s", err, stdout)
	}
	if len(got) != 3 || got[2]["id"] != oldDeployID || got[2]["build"].(map[string]any)["id"] != oldBuildID {
		t.Errorf("got %v", got)
	}
	if v, ok := got[0]["rollback_available"]; !ok || v != nil {
		t.Errorf("rollback_available = %v, want null", v)
	}
}

func TestDeploysErrors(t *testing.T) {
	testAPIErrors(t, "deploys", "bakery")
}

// ---- rollback

func rollbackServer(t *testing.T, deploys string, rollback route) *routeServer {
	return newRouteServer(t, map[string]route{
		"GET " + bakeryApp + "/deploys":   {200, deploys},
		"POST " + bakeryApp + "/rollback": rollback,
		"GET /api/v1/builds/" + oldBuildID + "/wait": {200, `{"data":{"id":"` + oldBuildID +
			`","type":"build","attributes":{"status":"success","started_at":"2026-12-20T10:00:00Z","repo_commit":"aaaaaaa1"}},` +
			`"included":[],"meta":{"done":true,"result":"deployed"}}`},
	})
}

func TestRollbackToTheNewestThatCan(t *testing.T) {
	s := rollbackServer(t, "deploys.json", route{202, "rollback_started.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "rollback", "bakery", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}

	if !strings.Contains(s.made(), `POST `+bakeryApp+`/rollback {"data":{"attributes":{"deploy_id":"`+oldDeployID+`"}}}`) {
		t.Errorf("calls:\n%s", s.made())
	}
	if !strings.Contains(stderr, "Rolling bakery back to commit aaaaaaa") {
		t.Errorf("stderr = %q", stderr)
	}
	if !strings.Contains(stdout, oldBuildID) {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRollbackWait(t *testing.T) {
	s := rollbackServer(t, "deploys.json", route{202, "rollback_started.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "rollback", "bakery", oldDeployID, "--wait", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "Deployed bakery") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRollbackToADeployThatCannot(t *testing.T) {
	s := rollbackServer(t, "deploys.json", route{202, "rollback_started.json"})

	code, _, stderr := runWithAPI(t, s.url, "rollback", "bakery", liveDeployID, "--yes")
	if code != exitConflict {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitConflict, stderr)
	}
	if strings.Contains(s.made(), "POST") {
		t.Errorf("rolled back anyway:\n%s", s.made())
	}
}

func TestRollbackUnknownDeploy(t *testing.T) {
	s := rollbackServer(t, "deploys.json", route{202, "rollback_started.json"})

	code, _, _ := runWithAPI(t, s.url, "rollback", "bakery", "00000000-0000-4000-8000-000000000000", "--yes")
	if code != exitNotFound {
		t.Errorf("exit code = %d, want %d", code, exitNotFound)
	}

	code, _, _ = runWithAPI(t, s.url, "rollback", "bakery", "nope", "--yes")
	if code != exitUsage {
		t.Errorf("not an id: exit code = %d, want %d", code, exitUsage)
	}
}

func TestRollbackWithoutAnswerFromBuildServer(t *testing.T) {
	s := rollbackServer(t, "deploys_unknown.json", route{202, "rollback_started.json"})

	code, _, stderr := runWithAPI(t, s.url, "rollback", "bakery", "--yes")
	if code != exitError || !strings.Contains(stderr, "did not say") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestRollbackRefused(t *testing.T) {
	for code, want := range map[string]string{
		"rollback_not_available": "can no longer be rolled back",
		"app_stopped":            "lillamolnet start bakery",
	} {
		s := rollbackServer(t, "deploys.json", route{409, `{"errors":[{"status":"409","code":"` + code + `","detail":"x"}]}`})

		exit, _, stderr := runWithAPI(t, s.url, "rollback", "bakery", "--yes")
		if exit != exitConflict || !strings.Contains(stderr, want) {
			t.Errorf("%s: exit code = %d, stderr %q", code, exit, stderr)
		}
	}
}

func TestRollbackNeedsYesWithoutATerminal(t *testing.T) {
	s := rollbackServer(t, "deploys.json", route{202, "rollback_started.json"})

	code, _, _ := runWithAPI(t, s.url, "rollback", "bakery")
	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
	if strings.Contains(s.made(), "POST") {
		t.Errorf("rolled back without --yes:\n%s", s.made())
	}
}

// ---- builds retry

func TestBuildsRetry(t *testing.T) {
	s := newRouteServer(t, map[string]route{
		"POST /api/v1/builds/" + failedBuildID + "/retry": {202, "build_retried.json"},
	})

	code, stdout, stderr := runWithAPI(t, s.url, "builds", "retry", failedBuildID)
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, failedBuildID) {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestBuildsRetryNotRetryable(t *testing.T) {
	s := newRouteServer(t, map[string]route{
		"POST /api/v1/builds/" + failedBuildID + "/retry": {409, `{"errors":[{"status":"409","code":"not_retryable","detail":"x"}]}`},
	})

	code, _, stderr := runWithAPI(t, s.url, "builds", "retry", failedBuildID)
	if code != exitConflict || !strings.Contains(stderr, "Deploy the app") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

// ---- domains

func TestDomains(t *testing.T) {
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/domains": {200, "domains.json"}})

	code, stdout, stderr := runWithAPI(t, s.url, "domains", "bakery")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"bakery.example", "www.bakery.example", "_lillamolnet-challenge.www.bakery.example a2b4c6d8e2f4g6h8j2k4m6n8p2"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout has no %q:\n%s", want, stdout)
		}
	}
}

func TestDomainsJSON(t *testing.T) {
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/domains": {200, "domains.json"}})

	code, stdout, _ := runWithAPI(t, s.url, "domains", "bakery", "--json")
	if code != exitOK {
		t.Fatalf("exit code = %d", code)
	}
	var got []domainJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Verified || *got[1].TXTName != "_lillamolnet-challenge.www.bakery.example" {
		t.Errorf("got %+v", got)
	}
}

func TestDomainsAdd(t *testing.T) {
	s := newRouteServer(t, map[string]route{"POST " + bakeryApp + "/domains": {201, "domain_added.json"}})

	code, stdout, stderr := runWithAPI(t, s.url, "domains", "add", "bakery", "www.bakery.example", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if s.made() != `POST `+bakeryApp+`/domains {"data":{"attributes":{"domain":"www.bakery.example"}}}` {
		t.Errorf("calls:\n%s", s.made())
	}
	for _, want := range []string{"Name:  _lillamolnet-challenge.www.bakery.example", "Value: a2b4c6d8e2f4g6h8j2k4m6n8p2", "CNAME to bakery.lillamolnet.se"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout has no %q:\n%s", want, stdout)
		}
	}
}

func TestDomainsAddInvalid(t *testing.T) {
	s := newRouteServer(t, map[string]route{"POST " + bakeryApp + "/domains": {422,
		`{"errors":[{"status":"422","code":"invalid_attribute","detail":"domain is already in use"}]}`}})

	code, _, stderr := runWithAPI(t, s.url, "domains", "add", "bakery", "x.example", "--yes")
	if code != exitUsage || !strings.Contains(stderr, "domain is already in use") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestDomainsCheck(t *testing.T) {
	s := newRouteServer(t, map[string]route{
		"GET " + bakeryApp + "/domains":                              {200, "domains.json"},
		"POST " + bakeryApp + "/domains/" + pendingDomain + "/check": {200, "domain_verified.json"},
	})

	code, stdout, stderr := runWithAPI(t, s.url, "domains", "check", "bakery", "WWW.bakery.example")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "www.bakery.example is verified") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestDomainsCheckNotYet(t *testing.T) {
	notYet := route{409, `{"errors":[{"status":"409","code":"not_verified","detail":"x"}]}`}
	s := newRouteServer(t, map[string]route{
		"GET " + bakeryApp + "/domains":                              {200, "domains.json"},
		"POST " + bakeryApp + "/domains/" + pendingDomain + "/check": notYet,
	})

	code, _, stderr := runWithAPI(t, s.url, "domains", "check", "bakery", "www.bakery.example")
	if code != exitConflict || !strings.Contains(stderr, "_lillamolnet-challenge.www.bakery.example") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}

	// --wait looks again until the timeout.
	defer func(d time.Duration) { domainCheckInterval = d }(domainCheckInterval)
	domainCheckInterval = 10 * time.Millisecond

	code, _, stderr = runWithAPI(t, s.url, "domains", "check", "bakery", "www.bakery.example", "--wait", "--timeout", "50ms")
	if code != exitConflict || !strings.Contains(stderr, "looking again") {
		t.Errorf("--wait: exit code = %d, stderr %q", code, stderr)
	}
}

// Agent test 5 (2026-12-25): the TXT record showed up before the CNAME
// record, and the deploy got no certificate (control_plane 103).
func TestDomainsCheckWaitsForTheCNAME(t *testing.T) {
	s := newRouteServer(t, map[string]route{
		"GET " + bakeryApp + "/domains":                              {200, "domains.json"},
		"POST " + bakeryApp + "/domains/" + pendingDomain + "/check": {200, "domain_verified_dns_missing.json"},
	})

	code, _, stderr := runWithAPI(t, s.url, "domains", "check", "bakery", "www.bakery.example", "--json")
	if code != exitConflict || !strings.Contains(stderr, "CNAME record with the value bakery.lillamolnet.se") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}

	defer func(d time.Duration) { domainCheckInterval = d }(domainCheckInterval)
	domainCheckInterval = 10 * time.Millisecond

	code, _, stderr = runWithAPI(t, s.url, "domains", "check", "bakery", "www.bakery.example", "--wait", "--timeout", "50ms")
	if code != exitConflict || !strings.Contains(stderr, "looking again in 10ms: www.bakery.example is verified, but does not point") {
		t.Errorf("--wait: exit code = %d, stderr %q", code, stderr)
	}
}

func TestDomainsShowsTheMissingRecord(t *testing.T) {
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/domains": {200, "domains.json"}})

	code, stdout, stderr := runWithAPI(t, s.url, "domains", "bakery")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"DNS", "TXT _lillamolnet-challenge.www.bakery.example"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout has no %q:\n%s", want, stdout)
		}
	}

	_, stdout, _ = runWithAPI(t, s.url, "domains", "bakery", "--json")
	var got []domainJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got[0].DNSStatus == nil || *got[0].DNSStatus != "ok" || *got[1].DNSTarget != "bakery.lillamolnet.se" {
		t.Errorf("got %+v", got)
	}
}

// A domain that points to the app but got no certificate at the deploy
// needs another deploy (control_plane 103).
func TestDomainsSaysWhenToDeployAgain(t *testing.T) {
	pending := `{"data":[{"type":"domain","id":"d1","attributes":{"domain":"bakery.example","verified":true,` +
		`"verified_at":"2026-12-20T11:00:00Z","verification_record":"_lillamolnet-challenge.bakery.example",` +
		`"verification_token":"x","dns_target":"bakery.lillamolnet.se","dns_status":"ok","certificate":"pending"}}]}`
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/domains": {200, pending}})

	code, stdout, stderr := runWithAPI(t, s.url, "domains", "bakery")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "bakery.example points to the app but has no certificate yet") ||
		!strings.Contains(stdout, "lillamolnet deploy bakery --wait") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestDomainsRemove(t *testing.T) {
	s := newRouteServer(t, map[string]route{
		"GET " + bakeryApp + "/domains":                     {200, "domains.json"},
		"DELETE " + bakeryApp + "/domains/" + pendingDomain: {204, ""},
	})

	code, _, stderr := runWithAPI(t, s.url, "domains", "remove", "bakery", "www.bakery.example", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(s.made(), "DELETE "+bakeryApp+"/domains/"+pendingDomain) {
		t.Errorf("calls:\n%s", s.made())
	}

	code, _, _ = runWithAPI(t, s.url, "domains", "remove", "bakery", "nope.example", "--yes")
	if code != exitNotFound {
		t.Errorf("unknown domain: exit code = %d, want %d", code, exitNotFound)
	}
}

func TestDomainsErrors(t *testing.T) {
	testAPIErrors(t, "domains", "bakery")
}

// ---- ports

func TestPorts(t *testing.T) {
	s := newRouteServer(t, map[string]route{"GET " + bakeryApp + "/ports": {200, "ports.json"}})

	code, stdout, stderr := runWithAPI(t, s.url, "ports", "bakery")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "bakery.lillamolnet.se:20007") || !strings.Contains(stdout, "5432") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestPortsAdd(t *testing.T) {
	s := newRouteServer(t, map[string]route{"POST " + bakeryApp + "/ports": {201, "port_added.json"}})

	code, stdout, stderr := runWithAPI(t, s.url, "ports", "add", "bakery", "5432", "--yes", "--json")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if s.made() != `POST `+bakeryApp+`/ports {"data":{"attributes":{"container_port":5432}}}` {
		t.Errorf("calls:\n%s", s.made())
	}
	var got portChangeJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got.Port.Address != "bakery.lillamolnet.se:20007" || got.TakesEffect != "next_deploy" {
		t.Errorf("got %+v", got)
	}

	for _, port := range []string{"80", "x", "70000"} {
		if code, _, _ := runWithAPI(t, s.url, "ports", "add", "bakery", port, "--yes"); code != exitUsage {
			t.Errorf("port %s: exit code = %d, want %d", port, code, exitUsage)
		}
	}
}

func TestPortsAddQuota(t *testing.T) {
	s := newRouteServer(t, map[string]route{"POST " + bakeryApp + "/ports": {409,
		`{"errors":[{"status":"409","code":"quota_exceeded","detail":"x"}]}`}})

	code, _, stderr := runWithAPI(t, s.url, "ports", "add", "bakery", "5432", "--yes")
	if code != exitConflict || !strings.Contains(stderr, "ports remove bakery") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestPortsRemove(t *testing.T) {
	s := newRouteServer(t, map[string]route{
		"GET " + bakeryApp + "/ports":                                         {200, "ports.json"},
		"DELETE " + bakeryApp + "/ports/90770000-0000-4000-8000-000000000001": {204, ""},
	})

	code, _, stderr := runWithAPI(t, s.url, "ports", "remove", "bakery", "20007", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(s.made(), "DELETE "+bakeryApp+"/ports/90770000-0000-4000-8000-000000000001") {
		t.Errorf("calls:\n%s", s.made())
	}

	code, _, _ = runWithAPI(t, s.url, "ports", "remove", "bakery", "20008", "--yes")
	if code != exitNotFound {
		t.Errorf("unknown port: exit code = %d, want %d", code, exitNotFound)
	}
}

func TestPortsErrors(t *testing.T) {
	testAPIErrors(t, "ports", "bakery")
}
