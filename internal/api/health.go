package api

import (
	"context"
	"time"
)

// The states of an app's container (control_plane 097).
const (
	HealthRunning     = "running"
	HealthRestarting  = "restarting"
	HealthPaused      = "paused"
	HealthExited      = "exited"
	HealthMissing     = "missing"
	HealthStopped     = "stopped"
	HealthNotDeployed = "not_deployed"
)

// Health is how an app's container is doing right now, read from its server
// when asked. The pointers are nil when the API leaves the field out or it is
// unknown: usage is only there while the container runs.
type Health struct {
	State               string     `json:"state"`
	RestartsSinceDeploy *int       `json:"restarts_since_deploy"`
	OOMKilled           *bool      `json:"oom_killed"`
	OOMKills            *int       `json:"oom_kills"`
	ExitCode            *int       `json:"exit_code"`
	StartedAt           *time.Time `json:"started_at"`
	FinishedAt          *time.Time `json:"finished_at"`
	Health              *string    `json:"health"`
	MemoryMB            *float64   `json:"memory_mb"`
	CPUPercent          *float64   `json:"cpu_percent"`
	Pids                *int       `json:"pids"`
	MemoryLimitMB       int        `json:"memory_limit_mb"`
	CPULimit            float64    `json:"cpu_limit"`
	PidsLimit           int        `json:"pids_limit"`
}

// AppHealth reads how the app's container is doing. When the platform cannot
// ask its server right now it is an *Error with the code
// build_server_unreachable.
func (c *Client) AppHealth(ctx context.Context, appID string) (Health, error) {
	var doc document[resource[Health], struct{}]
	if err := c.get(ctx, []string{"apps", appID, "health"}, nil, &doc); err != nil {
		return Health{}, err
	}
	return doc.Data.Attributes, nil
}
