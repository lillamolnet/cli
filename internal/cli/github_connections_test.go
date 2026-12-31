package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// connectionsServer answers the GitHub connections and DELETE of them, and
// records the deletes (control_plane 106).
func connectionsServer(t *testing.T, list string) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var deleted []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/github/connections":
			_, _ = w.Write([]byte(list))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/github/connections/"):
			mu.Lock()
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/api/v1/github/connections/"))
			mu.Unlock()
			_, _ = w.Write([]byte(fixture(t, "github_disconnected.json")))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), deleted...)
	}
}

func TestGitHubLists(t *testing.T) {
	url, _ := connectionsServer(t, fixture(t, "github_connections.json"))

	code, stdout, stderr := runWithAPI(t, url, "github")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"GITHUB", "ada ", "active", "bakery", "ada-org", "suspended"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout %q does not have %q", stdout, want)
		}
	}

	code, stdout, _ = runWithAPI(t, url, "github", "--json")
	var out []gitHubConnectionJSON
	if code != exitOK || json.Unmarshal([]byte(stdout), &out) != nil || len(out) != 2 || out[1].Apps == nil {
		t.Errorf("exit code = %d, stdout %q", code, stdout)
	}

	empty, _ := connectionsServer(t, `{"data": [], "jsonapi": {"version": "1.0"}}`)
	if _, stdout, _ := runWithAPI(t, empty, "github"); !strings.Contains(stdout, "lillamolnet github connect") {
		t.Errorf("stdout %q", stdout)
	}
}

func TestGitHubDisconnect(t *testing.T) {
	url, deleted := connectionsServer(t, fixture(t, "github_connections.json"))

	code, _, stderr := runWithAPI(t, url, "github", "disconnect", "ada")
	if code != exitUsage || !strings.Contains(stderr, "--yes") || len(deleted()) != 0 {
		t.Fatalf("without --yes: exit code = %d, stderr %q, deleted %v", code, stderr, deleted())
	}

	code, stdout, stderr := runWithAPI(t, url, "github", "disconnect", "ADA", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if got := deleted(); len(got) != 1 || got[0] != "4da7dd7a-3f8c-41ea-b8ef-87d359712a99" {
		t.Errorf("deleted %v", got)
	}
	for _, want := range []string{"Disconnected GitHub account ada", "Uninstall it under Settings", "apps set bakery --repo"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout %q does not say %q", stdout, want)
		}
	}

	runWithAPI(t, url, "github", "disconnect", "9b1f2c3d-0000-4000-8000-000000000002", "--yes")
	if got := deleted(); len(got) != 2 || got[1] != "9b1f2c3d-0000-4000-8000-000000000002" {
		t.Errorf("deleted %v", got)
	}

	if code, _, stderr := runWithAPI(t, url, "github", "disconnect", "nobody", "--yes"); code != exitNotFound {
		t.Errorf("unknown: exit code = %d, stderr %q", code, stderr)
	}
}

func TestGitHubDisconnectTwoConnectionsToOneAccount(t *testing.T) {
	two := strings.ReplaceAll(fixture(t, "github_connections.json"), `"ada-org"`, `"ada"`)
	url, deleted := connectionsServer(t, two)

	code, _, stderr := runWithAPI(t, url, "github", "disconnect", "ada", "--yes")
	if code != exitUsage || !strings.Contains(stderr, "Give the id") || len(deleted()) != 0 {
		t.Errorf("exit code = %d, stderr %q, deleted %v", code, stderr, deleted())
	}
}
