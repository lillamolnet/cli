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

// GitHubConnection is a connection to a GitHub account, and the apps that
// build from it (control_plane 106).
type GitHubConnection struct {
	ID       string
	Username string
	// State is active, or suspended when the installation is suspended on
	// GitHub. A suspended connection's apps do not build.
	State string
	Apps  []ConnectionApp
}

// ConnectionApp is an app that builds from a GitHub connection.
type ConnectionApp struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Subdomain string `json:"subdomain"`
}

// Disconnected is what disconnecting GitHub did.
type Disconnected struct {
	// UninstalledOnGitHub is false when GitHub did not answer. The connection
	// is removed anyway.
	UninstalledOnGitHub bool `json:"uninstalled_on_github"`
	// Apps built from the connection, and do not build until their repository
	// is chosen again.
	Apps []ConnectionApp `json:"apps"`
}

type gitHubConnectionAttributes struct {
	Username string          `json:"username"`
	State    string          `json:"state"`
	Apps     []ConnectionApp `json:"apps"`
}

// GitHubConnections lists the account's GitHub connections, newest first.
func (c *Client) GitHubConnections(ctx context.Context) ([]GitHubConnection, error) {
	var doc document[[]resource[gitHubConnectionAttributes], struct{}]
	if err := c.get(ctx, []string{"github", "connections"}, nil, &doc); err != nil {
		return nil, err
	}
	connections := make([]GitHubConnection, 0, len(doc.Data))
	for _, r := range doc.Data {
		connections = append(connections, GitHubConnection{
			ID: r.ID, Username: r.Attributes.Username, State: r.Attributes.State, Apps: r.Attributes.Apps,
		})
	}
	return connections, nil
}

// DisconnectGitHub uninstalls Lilla Molnet from the GitHub account and
// removes the connection.
func (c *Client) DisconnectGitHub(ctx context.Context, id string) (Disconnected, error) {
	var doc document[struct{}, Disconnected]
	err := c.document(ctx, request{method: http.MethodDelete, path: []string{"github", "connections", id}}, &doc)
	return doc.Meta, err
}
