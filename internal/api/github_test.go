package api

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestGitHubInstallFixtureFollowsSpec(t *testing.T) {
	assertFollowsSpecFor(t, http.MethodPost, "/api/v1/github/installations", 200, readFixture(t, "github_install_url.json"))
	assertFollowsSpec(t, "/api/v1/repositories", readFixture(t, "repositories_empty.json"))
}

func TestGitHubInstallURL(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "github_install_url.json")))

	install, err := client.GitHubInstallURL(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodPost || req.URL.Path != "/api/v1/github/installations" ||
		req.Header.Get("Authorization") != "Bearer "+client.token {
		t.Errorf("request = %s %s, Authorization %q", req.Method, req.URL.Path, req.Header.Get("Authorization"))
	}
	if install.ExpiresIn != time.Hour ||
		install.URL != "https://github.com/apps/lilla-molnet/installations/select_target?state=SFMyNTY.g2gDdAAAAAJtAAAAAXI.test" {
		t.Errorf("install = %+v", install)
	}
}

// control_plane 106 steg 3.
func TestGitHubConnectionFixturesFollowSpec(t *testing.T) {
	assertFollowsSpec(t, "/api/v1/github/connections", readFixture(t, "github_connections.json"))
	assertFollowsSpecFor(t, http.MethodDelete, "/api/v1/github/connections/{id}", 200, readFixture(t, "github_disconnected.json"))
}

func TestGitHubConnections(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "github_connections.json")))

	connections, err := client.GitHubConnections(context.Background())
	if err != nil || req.Method != http.MethodGet || req.URL.Path != "/api/v1/github/connections" {
		t.Fatalf("request %s %s, err %v", req.Method, req.URL.Path, err)
	}
	if len(connections) != 2 || connections[0].Username != "ada" || connections[0].Apps[0].Subdomain != "bakery" ||
		connections[1].State != "suspended" {
		t.Errorf("connections = %+v", connections)
	}
}

func TestDisconnectGitHub(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "github_disconnected.json")))

	result, err := client.DisconnectGitHub(context.Background(), "c1")
	if err != nil || req.Method != http.MethodDelete || req.URL.Path != "/api/v1/github/connections/c1" {
		t.Fatalf("request %s %s, err %v", req.Method, req.URL.Path, err)
	}
	if result.UninstalledOnGitHub || len(result.Apps) != 1 || result.Apps[0].Subdomain != "bakery" {
		t.Errorf("result = %+v", result)
	}
}
