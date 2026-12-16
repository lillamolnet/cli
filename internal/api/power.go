package api

import (
	"context"
	"net/http"
	"time"
)

// The results of stopping and starting an app.
const (
	PowerStopped     = "stopped"
	PowerStarted     = "started"
	PowerRedeploying = "redeploying"
	PowerNotDeployed = "not_deployed"
)

// StopApp stops the app without removing it, and returns it.
func (c *Client) StopApp(ctx context.Context, appID string) (App, string, error) {
	return c.power(ctx, appID, "stop")
}

// StartApp starts a stopped app, and returns it and what happened: started,
// redeploying when its container was gone, or not_deployed.
func (c *Client) StartApp(ctx context.Context, appID string) (App, string, error) {
	return c.power(ctx, appID, "start")
}

func (c *Client) power(ctx context.Context, appID, action string) (App, string, error) {
	var doc document[resource[appAttributes], struct {
		Result string `json:"result"`
	}]
	if err := c.document(ctx, request{method: http.MethodPost, path: []string{"apps", appID, action}}, &doc); err != nil {
		return App{}, "", err
	}
	return toApp(doc.Data), doc.Meta.Result, nil
}

// appDeleteTimeout is for the build server's teardown, which the API waits
// for.
const appDeleteTimeout = 3 * time.Minute

// DeleteApp deletes the app (control_plane 084). The build server removes its
// containers, and its variables, domains and TCP ports are deleted. When the
// teardown fails it is an *Error with the code teardown_failed, and the app is
// marked as being deleted, so a new call does it again.
func (c *Client) DeleteApp(ctx context.Context, appID string) error {
	_, err := c.fetch(ctx, request{
		method: http.MethodDelete, path: []string{"apps", appID}, accept: mediaType,
		limit: maxDocumentSize, timeout: appDeleteTimeout,
	})
	return err
}
