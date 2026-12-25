package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// settingsServer answers the app list and PATCH of bakery, and records what
// was sent.
func settingsServer(t *testing.T, status int, answer string) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var sent []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps":
			_, _ = w.Write([]byte(fixture(t, "apps_for_status.json")))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/apps/"+bakeryID:
			body, _ := io.ReadAll(r.Body)
			var doc struct {
				Data struct {
					Attributes json.RawMessage `json:"attributes"`
				} `json:"data"`
			}
			_ = json.Unmarshal(body, &doc)
			mu.Lock()
			sent = append(sent, string(doc.Data.Attributes))
			mu.Unlock()
			w.WriteHeader(status)
			_, _ = w.Write([]byte(fixture(t, answer)))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), sent...)
	}
}

func TestAppsSet(t *testing.T) {
	url, sent := settingsServer(t, 200, "app_settings_updated.json")

	code, stdout, stderr := runWithAPI(t, url, "apps", "set", "bakery", "--health-check-path", "/health")
	if code != exitOK || !strings.Contains(stdout, "health check http /health") || !strings.Contains(stdout, "lillamolnet deploy bakery") {
		t.Errorf("exit code = %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// A path means an http check.
	if got := strings.Join(sent(), "|"); got != `{"health_check_path":"/health","health_check_type":"http"}` {
		t.Errorf("sent %s", got)
	}

	runWithAPI(t, url, "apps", "set", "bakery", "--port", "8080", "--no-auto-deploy")
	if got := sent()[1]; got != `{"auto_deploy_enabled":false,"container_port":8080}` {
		t.Errorf("sent %s", got)
	}
}

func TestAppsSetRefusesNothingAndBadValues(t *testing.T) {
	url, sent := settingsServer(t, 200, "app_settings_updated.json")

	for _, args := range [][]string{
		{"apps", "set", "bakery"},
		{"apps", "set", "bakery", "--health-check-path", "health"},
		{"apps", "set", "bakery", "--health-check", "udp"},
		{"apps", "set", "bakery", "--auto-deploy", "main", "--no-auto-deploy"},
	} {
		if code, _, stderr := runWithAPI(t, url, args...); code != exitUsage {
			t.Errorf("%v: exit code = %d, stderr %q", args, code, stderr)
		}
	}
	if len(sent()) != 0 {
		t.Errorf("sent %v", sent())
	}
}

func TestAppsSetInvalidValueFromTheAPI(t *testing.T) {
	url, _ := settingsServer(t, 400, "app_settings_invalid.json")

	code, _, stderr := runWithAPI(t, url, "apps", "set", "bakery", "--port", "80")
	if code != exitUsage || !strings.Contains(stderr, "between 1024 and 65535") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

// Agent test 5 (2026-12-25): the agent tried --yes, then --auto-deploy main.
func TestAppsSetAutoDeployBranchAndYes(t *testing.T) {
	url, sent := settingsServer(t, 200, "app_settings_updated.json")

	code, _, stderr := runWithAPI(t, url, "apps", "set", "bakery", "--auto-deploy=main", "--yes")
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if got := sent()[0]; got != `{"auto_deploy_branch":"main","auto_deploy_enabled":true}` {
		t.Errorf("sent %s", got)
	}

	for _, args := range [][]string{
		{"apps", "set", "bakery", "--auto-deploy", "main"},
		{"apps", "set", "--auto-deploy", "main", "bakery"},
		{"apps", "create", "--auto-deploy", "main", "--yes"},
	} {
		code, _, stderr := runWithAPI(t, url, args...)
		if code != exitUsage || !strings.Contains(stderr, "--auto-deploy=main") {
			t.Errorf("%v: exit code = %d, stderr %q", args, code, stderr)
		}
	}
	if len(sent()) != 1 {
		t.Errorf("sent %v", sent())
	}
}
