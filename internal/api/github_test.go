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
