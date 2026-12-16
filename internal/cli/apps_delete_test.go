package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// deleteServer answers the app list, and DELETE of bakery with status.
func deleteServer(t *testing.T, status int, answer string) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps":
			_, _ = w.Write([]byte(fixture(t, "apps_for_status.json")))
		case r.URL.Path == "/api/v1/apps/"+bakeryID:
			mu.Lock()
			calls = append(calls, r.Method)
			mu.Unlock()
			w.WriteHeader(status)
			if answer != "" {
				_, _ = w.Write([]byte(fixture(t, answer)))
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)

	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), calls...)
	}
}

func TestAppsDelete(t *testing.T) {
	url, calls := deleteServer(t, 204, "")

	code, stdout, stderr := runWithAPI(t, url, "apps", "delete", "bakery", "--yes")
	if code != exitOK || strings.Join(calls(), ",") != "DELETE" || !strings.Contains(stdout, "Deleted bakery") {
		t.Errorf("exit code = %d, calls %v, stdout %q, stderr %q", code, calls(), stdout, stderr)
	}

	_, stdout, _ = runWithAPI(t, url, "apps", "delete", "bakery", "--yes", "--json")
	if strings.TrimSpace(stdout) != `{"app":"bakery","result":"deleted"}` {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestAppsDeleteNeedsYesWithoutTerminal(t *testing.T) {
	url, calls := deleteServer(t, 204, "")

	code, _, stderr := runWithAPI(t, url, "apps", "delete", "bakery")
	if code != exitUsage || !strings.Contains(stderr, "--yes") || len(calls()) != 0 {
		t.Errorf("exit code = %d, stderr %q, calls %v", code, stderr, calls())
	}
}

func TestAppsDeleteTeardownFailed(t *testing.T) {
	url, _ := deleteServer(t, 502, "app_teardown_failed.json")

	code, _, stderr := runWithAPI(t, url, "apps", "delete", "bakery", "--yes")
	if code == exitOK || !strings.Contains(stderr, "try again") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestAppsDeleteForbiddenNamesTheScope(t *testing.T) {
	url, _ := deleteServer(t, 403, "")

	code, _, stderr := runWithAPI(t, url, "apps", "delete", "bakery", "--yes")
	if code != exitForbidden || !strings.Contains(stderr, "apps:write") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}
