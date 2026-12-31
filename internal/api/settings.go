package api

import (
	"context"
	"encoding/json"
	"net/http"
)

// SettingsChange is what PATCH /api/v1/apps/:id changes (control_plane 085).
// A nil field is left as it is.
type SettingsChange struct {
	Name              *string
	Description       *string
	ContainerPort     *int
	HealthCheckType   *string
	HealthCheckPath   *string
	HealthCheckPort   *int
	AutoDeployEnabled *bool
	AutoDeployBranch  *string
	// Subdomain is routed from the next deploy (control_plane 106).
	Subdomain *string
	// Repo is owner/name, among the repositories the account's GitHub
	// connections reach. IntegrationID chooses the connection when more than
	// one reaches it.
	Repo          *string
	IntegrationID *string
}

// Empty is whether the change changes nothing.
func (s SettingsChange) Empty() bool {
	return len(s.attributes()) == 0
}

// derefAny is the value a pointer points to, for a field that is set.
func derefAny[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func (s SettingsChange) attributes() map[string]any {
	a := map[string]any{}
	set := func(key string, value any, ok bool) {
		if ok {
			a[key] = value
		}
	}
	set("name", derefAny(s.Name), s.Name != nil)
	set("description", derefAny(s.Description), s.Description != nil)
	set("container_port", derefAny(s.ContainerPort), s.ContainerPort != nil)
	set("health_check_type", derefAny(s.HealthCheckType), s.HealthCheckType != nil)
	set("health_check_path", derefAny(s.HealthCheckPath), s.HealthCheckPath != nil)
	set("health_check_port", derefAny(s.HealthCheckPort), s.HealthCheckPort != nil)
	set("auto_deploy_enabled", derefAny(s.AutoDeployEnabled), s.AutoDeployEnabled != nil)
	set("auto_deploy_branch", derefAny(s.AutoDeployBranch), s.AutoDeployBranch != nil)
	set("subdomain", derefAny(s.Subdomain), s.Subdomain != nil)
	set("repo", derefAny(s.Repo), s.Repo != nil)
	set("integration_id", derefAny(s.IntegrationID), s.IntegrationID != nil)
	return a
}

// UpdateAppSettings changes the app's settings, and returns the app. The
// change takes effect at the next deploy. A value that is not valid is an
// *Error with the status 400 and the field in its detail.
func (c *Client) UpdateAppSettings(ctx context.Context, appID string, change SettingsChange) (App, error) {
	body, err := json.Marshal(map[string]any{
		"data": map[string]any{"type": "app", "id": appID, "attributes": change.attributes()},
	})
	if err != nil {
		return App{}, err
	}
	var doc document[resource[appAttributes], struct{}]
	if err := c.document(ctx, request{method: http.MethodPatch, path: []string{"apps", appID}, body: body}, &doc); err != nil {
		return App{}, err
	}
	return toApp(doc.Data), nil
}
