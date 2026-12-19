package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const installURL = "https://github.com/apps/lilla-molnet/installations/select_target?state=SFMyNTY.g2gDdAAAAAJtAAAAAXI.test"

// installServer answers GET /repositories with emptyFor empty lists and then
// repositories.json, as when the user installs the GitHub app meanwhile
// (control_plane 099). POST /github/installations gives the link, and POST
// /apps creates the app.
type installServer struct {
	url      string
	mu       sync.Mutex
	listed   int
	emptyFor int
	links    int
	created  int
}

func newInstallServer(t *testing.T, emptyFor int) *installServer {
	t.Helper()
	s := &installServer{emptyFor: emptyFor}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		s.mu.Lock()
		defer s.mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repositories":
			s.listed++
			if s.listed <= s.emptyFor {
				_, _ = w.Write(absFixture(t, "repositories_empty.json"))
			} else {
				_, _ = w.Write(absFixture(t, "repositories.json"))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/github/installations":
			s.links++
			_, _ = w.Write(absFixture(t, "github_install_url.json"))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps":
			s.created++
			w.WriteHeader(201)
			_, _ = w.Write(absFixture(t, "app_created.json"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *installServer) counts() (listed, links, created int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listed, s.links, s.created
}

// runInTerminal runs the CLI against url, logged in, as if stdin were a
// terminal with input typed in it.
func runInTerminal(t *testing.T, url, input string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	getenv := loggedIn(t, url)
	code = Execute(args, Input{Reader: strings.NewReader(input), Terminal: true}, &out, &errOut, getenv)
	return code, out.String(), errOut.String()
}

// stubWaiting makes the waits instant and keeps the links the browser was
// asked to open.
func stubWaiting(t *testing.T) *[]string {
	t.Helper()
	var opened []string
	openBrowser = func(url string) error { opened = append(opened, url); return nil }
	sleep = func(context.Context, time.Duration) {}
	t.Cleanup(func() {
		openBrowser = defaultOpenBrowser
		sleep = func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		}
	})
	return &opened
}

func TestAppsCreateInstallsTheGitHubAppAndWaits(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 3)

	code, stdout, stderr := runInTerminal(t, s.url, "\n", "apps", "create", "--repo", "example/Bakery", "--yes")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if len(*opened) != 1 || (*opened)[0] != installURL {
		t.Errorf("opened = %v", *opened)
	}
	listed, links, created := s.counts()
	if listed != 4 || links != 1 || created != 1 {
		t.Errorf("listed %d, links %d, created %d", listed, links, created)
	}
	if !strings.Contains(stderr, installURL) || !strings.Contains(stderr, "same account as here") ||
		!strings.Contains(stdout, "Created bakery") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}
}

func TestAppsCreateAsksBeforeInstalling(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 1)

	// Enter is yes. The confirmation of the app itself follows.
	code, _, stderr := runInTerminal(t, s.url, "\ny\n", "apps", "create", "--repo", "example/Bakery")
	if code != exitOK || !strings.Contains(stderr, "[Y/n]") || len(*opened) != 1 {
		t.Errorf("exit code = %d, opened %v, stderr %q", code, *opened, stderr)
	}
}

func TestAppsCreateDeclinesInstalling(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 100)

	code, _, stderr := runInTerminal(t, s.url, "n\n", "apps", "create", "--repo", "example/Bakery")

	if code != exitNotFound || len(*opened) != 0 || !strings.Contains(stderr, installURL) {
		t.Errorf("exit code = %d, opened %v, stderr %q", code, *opened, stderr)
	}
	if _, _, created := s.counts(); created != 0 {
		t.Errorf("created %d apps", created)
	}
}

func TestAppsCreateWithoutTerminalGivesTheLink(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 100)

	code, stdout, stderr := runWithAPI(t, s.url, "apps", "create", "--repo", "example/Bakery", "--yes", "--json")

	if code != exitNotFound || len(*opened) != 0 || !strings.Contains(stderr, installURL) ||
		!strings.Contains(stderr, "lillamolnet github connect --repo example/Bakery in the background") {
		t.Errorf("exit code = %d, opened %v, stderr %q", code, *opened, stderr)
	}
	var out errorJSON
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || !strings.Contains(out.Error.Message, installURL) {
		t.Errorf("stdout %q: %v", stdout, err)
	}
	if listed, _, _ := s.counts(); listed != 1 {
		t.Errorf("listed %d times, want no waiting", listed)
	}
}

func TestAppsCreateNoBrowser(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 1)

	code, _, stderr := runInTerminal(t, s.url, "", "apps", "create", "--repo", "example/Bakery", "--yes", "--no-browser")
	if code != exitOK || len(*opened) != 0 || !strings.Contains(stderr, installURL) {
		t.Errorf("exit code = %d, opened %v, stderr %q", code, *opened, stderr)
	}
}

func TestAppsCreateGivesUpWaiting(t *testing.T) {
	stubWaiting(t)
	s := newInstallServer(t, 1<<30)

	// The waits are instant, so only the deadline stops the loop. A short
	// one keeps the test fast.
	code, _, stderr := runInTerminalWithTimeout(t, s.url, 50*time.Millisecond, "apps", "create", "--repo", "example/Bakery", "--yes")
	if code != exitTimeout || !strings.Contains(stderr, "gave up waiting") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func runInTerminalWithTimeout(t *testing.T, url string, timeout time.Duration, args ...string) (int, string, string) {
	t.Helper()
	prev := githubWaitTimeout
	githubWaitTimeout = timeout
	t.Cleanup(func() { githubWaitTimeout = prev })
	return runInTerminal(t, url, "", args...)
}

func TestGitHubConnectWaitsForTheRepository(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 2)

	code, stdout, stderr := runInTerminal(t, s.url, "", "github", "connect", "--repo", "example/Bakery")

	if code != exitOK || len(*opened) != 1 || !strings.Contains(stdout, "reaches example/Bakery") {
		t.Errorf("exit code = %d, opened %v, stdout %q, stderr %q", code, *opened, stdout, stderr)
	}
}

func TestGitHubConnectWhenAlreadyReached(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 0)

	code, stdout, _ := runInTerminal(t, s.url, "", "github", "connect", "--repo", "example/Bakery")

	if _, links, _ := s.counts(); code != exitOK || links != 0 || len(*opened) != 0 ||
		!strings.Contains(stdout, "already reach example/Bakery") {
		t.Errorf("exit code = %d, links %d, stdout %q", code, links, stdout)
	}
}

// Without a terminal it waits all the same, as login does, so that an agent can
// run it in the background. It does not open the browser then.
func TestGitHubConnectWaitsWithoutTerminal(t *testing.T) {
	opened := stubWaiting(t)
	s := newInstallServer(t, 3)

	code, stdout, stderr := runWithAPI(t, s.url, "github", "connect", "--repo", "example/Bakery")

	if code != exitOK || len(*opened) != 0 || !strings.Contains(stderr, installURL) ||
		!strings.Contains(stdout, "reaches example/Bakery") {
		t.Errorf("exit code = %d, opened %v, stdout %q, stderr %q", code, *opened, stdout, stderr)
	}
	if listed, _, _ := s.counts(); listed != 4 {
		t.Errorf("listed %d times", listed)
	}
}

func TestGitHubConnectJSON(t *testing.T) {
	stubWaiting(t)
	s := newInstallServer(t, 1)

	code, stdout, stderr := runWithAPI(t, s.url, "github", "connect", "--repo", "example/Bakery", "--json")

	var out githubConnectJSON
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != exitOK {
		t.Fatalf("exit code = %d, stdout %q, stderr %q: %v", code, stdout, stderr, err)
	}
	if out.Repository != "example/Bakery" || out.Repositories != 2 || out.AlreadyConnected {
		t.Errorf("out = %+v", out)
	}
	if !strings.Contains(stderr, installURL) {
		t.Errorf("stderr %q", stderr)
	}

	code, stdout, _ = runWithAPI(t, s.url, "github", "connect", "--repo", "example/Bakery", "--json")
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != exitOK || !out.AlreadyConnected {
		t.Errorf("exit code = %d, stdout %q: %v", code, stdout, err)
	}
}

func TestGitHubConnectGivesUpWithoutTerminal(t *testing.T) {
	stubWaiting(t)
	s := newInstallServer(t, 1<<30)
	prev := githubWaitTimeout
	githubWaitTimeout = 50 * time.Millisecond
	t.Cleanup(func() { githubWaitTimeout = prev })

	code, _, stderr := runWithAPI(t, s.url, "github", "connect", "--repo", "example/Bakery")
	if code != exitTimeout || !strings.Contains(stderr, "gave up waiting") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}
