package api

import "context"

// The states of an app's branch against what runs (control_plane 111).
const (
	BranchUpToDate    = "up_to_date"
	BranchBuilding    = "building"
	BranchBehind      = "behind"
	BranchNotDeployed = "not_deployed"
	BranchNoBranch    = "no_branch"
	BranchUnknown     = "unknown"
)

// Branch is whether the latest commit on the app's branch is the one that
// runs, read from GitHub when asked. The branch is the one a deploy without a
// branch builds: the auto deploy branch when auto deploy is on, else the
// repository's default branch. The commits are empty when unknown.
type Branch struct {
	State          string `json:"state"`
	Branch         string `json:"branch"`
	LatestCommit   string `json:"latest_commit"`
	DeployedCommit string `json:"deployed_commit"`
	BuildingCommit string `json:"building_commit"`
	AutoDeploy     bool   `json:"auto_deploy"`
}

// AppBranch reads whether the latest commit on the app's branch runs. Nothing
// is deployed by asking.
func (c *Client) AppBranch(ctx context.Context, appID string) (Branch, error) {
	var doc document[resource[Branch], struct{}]
	if err := c.get(ctx, []string{"apps", appID, "branch"}, nil, &doc); err != nil {
		return Branch{}, err
	}
	return doc.Data.Attributes, nil
}
