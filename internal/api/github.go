package api

import (
	"context"
	"net/http"
	"time"
)

// GitHubInstall is a link where the user installs the Lilla Molnet GitHub app
// (control_plane 099). The installation is connected only when the same
// account is logged in in the browser, so the link gives nothing to anyone
// else who opens it.
type GitHubInstall struct {
	URL       string
	ExpiresIn time.Duration
}

// GitHubInstallURL asks for a link to install the GitHub app. Once the user
// has installed it, the repositories show up in Repositories.
func (c *Client) GitHubInstallURL(ctx context.Context) (GitHubInstall, error) {
	var doc document[struct{}, struct {
		InstallURL string `json:"install_url"`
		ExpiresIn  int    `json:"expires_in"`
	}]
	if err := c.document(ctx, request{method: http.MethodPost, path: []string{"github", "installations"}}, &doc); err != nil {
		return GitHubInstall{}, err
	}
	return GitHubInstall{URL: doc.Meta.InstallURL, ExpiresIn: time.Duration(doc.Meta.ExpiresIn) * time.Second}, nil
}
