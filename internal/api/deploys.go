package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// MaxDeploysPerPage is the most deploys the API returns at once.
const MaxDeploysPerPage = 100

type deploysDocument struct {
	Data []struct {
		resource[deployAttributes]
		Relationships relationships `json:"relationships"`
		Meta          struct {
			RollbackAvailable *bool `json:"rollback_available"`
		} `json:"meta"`
	} `json:"data"`
	Included []includedResource `json:"included"`
}

// Deploys returns an app's deploys, newest first, at most limit of them, with
// their builds and whether each can be rolled back to (control_plane 085).
func (c *Client) Deploys(ctx context.Context, appID string, limit int) ([]Deploy, error) {
	if limit < 1 || limit > MaxDeploysPerPage {
		return nil, fmt.Errorf("limit must be between 1 and %d, got %d", MaxDeploysPerPage, limit)
	}

	var doc deploysDocument
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	if err := c.get(ctx, []string{"apps", appID, "deploys"}, query, &doc); err != nil {
		return nil, err
	}

	included := make(map[identifier]includedResource, len(doc.Included))
	for _, r := range doc.Included {
		included[r.identifier] = r
	}

	deploys := make([]Deploy, 0, len(doc.Data))
	for _, r := range doc.Data {
		a := r.Attributes
		deploy := Deploy{
			ID:                r.ID,
			Status:            a.Status,
			ErrorReason:       deref(a.ErrorReason),
			StartedAt:         a.StartedAt.Time,
			FinishedAt:        timePtr(a.FinishedAt),
			RollbackAvailable: r.Meta.RollbackAvailable,
		}
		if ref := r.Relationships.related("build"); ref != nil {
			build, err := decodeBuild(included, *ref)
			if err != nil {
				return nil, err
			}
			deploy.Build = build
		}
		deploys = append(deploys, deploy)
	}
	return deploys, nil
}

// Rollback rolls the app back to the build of one of its earlier deploys,
// without building it again, and returns that build. Wait follows it. A
// deploy that can no longer be rolled back to is an *Error with the code
// rollback_not_available, and a stopped app one with app_stopped.
func (c *Client) Rollback(ctx context.Context, appID, deployID string) (Build, error) {
	body, err := json.Marshal(map[string]any{"data": map[string]any{"attributes": map[string]string{"deploy_id": deployID}}})
	if err != nil {
		return Build{}, err
	}

	var doc document[resource[buildAttributes], struct{}]
	r := request{method: http.MethodPost, path: []string{"apps", appID, "rollback"}, body: body}
	if err := c.document(ctx, r, &doc); err != nil {
		return Build{}, err
	}
	return toBuild(doc.Data.ID, doc.Data.Attributes), nil
}

// RetryBuild sends a build again that never reached the build server, like
// the Try again button, and returns it. Any other build is an *Error with the
// code not_retryable.
func (c *Client) RetryBuild(ctx context.Context, buildID string) (Build, error) {
	var doc document[resource[buildAttributes], struct{}]
	r := request{method: http.MethodPost, path: []string{"builds", buildID, "retry"}}
	if err := c.document(ctx, r, &doc); err != nil {
		return Build{}, err
	}
	return toBuild(doc.Data.ID, doc.Data.Attributes), nil
}
