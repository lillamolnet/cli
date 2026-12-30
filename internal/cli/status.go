package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// statusJSON is the --json output of status. It is a stable contract.
type statusJSON struct {
	App          appJSON        `json:"app"`
	LatestBuild  *buildJSON     `json:"latest_build"`
	LatestDeploy *deployJSON    `json:"latest_deploy"`
	Container    *containerJSON `json:"container"`
	Branch       *branchJSON    `json:"branch"`
}

// branchJSON is whether the latest commit on the app's branch runs
// (control_plane 111), or null in status --json when the platform could not
// say.
type branchJSON struct {
	State          string  `json:"state"`
	Branch         string  `json:"branch"`
	LatestCommit   *string `json:"latest_commit"`
	DeployedCommit *string `json:"deployed_commit"`
	BuildingCommit *string `json:"building_commit"`
	AutoDeploy     bool    `json:"auto_deploy"`
}

// containerJSON is how the app's container is doing right now
// (control_plane 097), or null in status --json when the platform could not
// ask its server.
type containerJSON struct {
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

type buildJSON struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	Branch      *string    `json:"branch"`
	Commit      *string    `json:"commit"`
	Trigger     *string    `json:"trigger"`
	ErrorReason *string    `json:"error_reason"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`

	DispatchAttempts int        `json:"dispatch_attempts"`
	NextDispatchAt   *time.Time `json:"next_dispatch_at"`
}

type deployJSON struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	ErrorReason *string    `json:"error_reason"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	Build       *buildJSON `json:"build"`
}

// notFoundError means that something the user named does not exist.
type notFoundError struct{ msg string }

func (e notFoundError) Error() string { return e.msg }

func newStatusCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:         "status <app>",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "Show an app, its container, and its latest build and deploy",
		Long: "Show an app, how its container is doing right now, and its latest build and\n" +
			"its latest deploy.\n\n" +
			"The container line says whether it runs, how many times it restarted since\n" +
			"the deploy and whether it ran out of memory, with memory, CPU and processes\n" +
			"against the app's limits. Look here first when an app misbehaves, before the\n" +
			"logs.\n\n" +
			"The latest deploy can belong to an older build than the latest, for example\n" +
			"when the latest build failed.\n\n" +
			"The branch line says whether the latest commit on the branch runs. Auto deploy\n" +
			"only deploys new pushes, so a commit that was on the branch before auto deploy\n" +
			"was turned on, or that came while it was off, waits for lillamolnet deploy.",
		Example: "  lillamolnet status my-blog\n  lillamolnet status my-blog --json",
		Args:    exactlyOne("app"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := opts.client()
			if err != nil {
				return err
			}

			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			status, err := client.AppStatus(cmd.Context(), app.ID)
			if err != nil {
				return err
			}

			// The container is read from its server. When that fails the rest
			// is still worth showing, and the exit code stays the same.
			var health *api.Health
			if h, err := client.AppHealth(cmd.Context(), app.ID); err == nil {
				health = &h
			}

			// The branch is read from GitHub, and like the container it is
			// left out when that fails.
			var branch *api.Branch
			if b, err := client.AppBranch(cmd.Context(), app.ID); err == nil && b.State != api.BranchUnknown {
				branch = &b
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(statusJSON{
					App:          toAppJSON(status.App),
					LatestBuild:  toBuildJSON(status.LatestBuild),
					LatestDeploy: toDeployJSON(status.LatestDeploy),
					Container:    toContainerJSON(health),
					Branch:       toBranchJSON(branch),
				})
			}
			return printStatus(opts.stdout, status, health, branch)
		},
	}
}

// resolveApp finds an app by id, subdomain or name, in that order.
func resolveApp(ctx context.Context, client *api.Client, ref string) (api.App, error) {
	apps, err := client.Apps(ctx)
	if err != nil {
		return api.App{}, err
	}

	for _, app := range apps {
		if app.ID == ref || app.Subdomain == ref {
			return app, nil
		}
	}

	var named []api.App
	for _, app := range apps {
		if strings.EqualFold(app.Name, ref) {
			named = append(named, app)
		}
	}

	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return api.App{}, notFoundError{fmt.Sprintf("no app %q. Run 'lillamolnet apps' to list your apps", ref)}
	default:
		subdomains := make([]string, len(named))
		for i, app := range named {
			subdomains[i] = app.Subdomain
		}
		return api.App{}, usageError{fmt.Errorf("several apps are named %q. Use the subdomain: %s",
			ref, strings.Join(subdomains, ", "))}
	}
}

func printStatus(out io.Writer, status api.AppStatus, health *api.Health, branch *api.Branch) error {
	app := status.App
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	fmt.Fprintf(w, "App:\t%s (%s)\n", app.Name, app.Subdomain)
	if app.URL != "" {
		fmt.Fprintf(w, "URL:\t%s\n", app.URL)
	}
	fmt.Fprintf(w, "State:\t%s\n", deployedState(app, status.LatestDeploy))
	printContainer(w, app, health)
	fmt.Fprintf(w, "Repo:\t%s\n", app.RepoURL)
	if s := app.Settings; s.ContainerPort != 0 {
		fmt.Fprintf(w, "Port:\t%d\n", s.ContainerPort)
		fmt.Fprintf(w, "Health check:\t%s\n", describeHealthCheck(s))
		if health == nil || health.MemoryMB == nil {
			fmt.Fprintf(w, "Limits:\t%s\n", describeLimits(s))
		}
	}

	if b := status.LatestBuild; b != nil {
		fmt.Fprintf(w, "Latest build:\t%s\n", describeBuild(b))
		if line := describeDispatch(b); line != "" {
			fmt.Fprintf(w, "\t%s\n", line)
		}
		if b.ErrorReason != "" {
			fmt.Fprintf(w, "\t%s\n", sendError(b.ErrorReason))
		}
		if notSent(b) {
			fmt.Fprintf(w, "\tDeploy again with: lillamolnet deploy %s\n", app.Subdomain)
		}
	} else {
		fmt.Fprintf(w, "Latest build:\tnone\n")
	}

	if d := status.LatestDeploy; d != nil {
		line := fmt.Sprintf("%s, %s", d.Status, formatTime(d.StartedAt))
		if d.Build != nil && d.Build.Commit != "" {
			line += ", commit " + shortCommit(d.Build.Commit)
		}
		fmt.Fprintf(w, "Latest deploy:\t%s\n", line)
		if d.ErrorReason != "" {
			fmt.Fprintf(w, "\t%s\n", d.ErrorReason)
		}
	} else {
		fmt.Fprintf(w, "Latest deploy:\tnone\n")
	}

	printBranch(w, app.Subdomain, branch)
	return w.Flush()
}

// printBranch says whether the latest commit on the branch runs, and what to do
// when it does not (control_plane 111). Nothing is said when it is unknown.
func printBranch(w io.Writer, subdomain string, b *api.Branch) {
	if b == nil {
		return
	}

	switch b.State {
	case api.BranchUpToDate:
		fmt.Fprintf(w, "Branch:\t%s, the latest commit runs\n", b.Branch)
	case api.BranchBuilding:
		fmt.Fprintf(w, "Branch:\t%s, the latest commit is being built\n", b.Branch)
	case api.BranchBehind:
		fmt.Fprintf(w, "Branch:\t%s, the latest commit %s isn't deployed\n", b.Branch, shortCommit(b.LatestCommit))
		if b.AutoDeploy {
			fmt.Fprintf(w, "\tAuto deploy only deploys new pushes.\n")
		}
		fmt.Fprintf(w, "\tDeploy it with: lillamolnet deploy %s\n", subdomain)
	case api.BranchNotDeployed:
		fmt.Fprintf(w, "Branch:\t%s at %s, never deployed\n", b.Branch, shortCommit(b.LatestCommit))
		if b.AutoDeploy {
			fmt.Fprintf(w, "\tPush to %s to deploy, or run: lillamolnet deploy %s\n", b.Branch, subdomain)
		} else {
			fmt.Fprintf(w, "\tDeploy with: lillamolnet deploy %s\n", subdomain)
		}
	case api.BranchNoBranch:
		fmt.Fprintf(w, "Branch:\t%s does not exist in the repository yet\n", b.Branch)
		fmt.Fprintf(w, "\tPush a commit with a Dockerfile in the root of the repository, then deploy.\n")
	}
}

func toBranchJSON(b *api.Branch) *branchJSON {
	if b == nil {
		return nil
	}
	return &branchJSON{
		State:          b.State,
		Branch:         b.Branch,
		LatestCommit:   nonEmpty(b.LatestCommit),
		DeployedCommit: nonEmpty(b.DeployedCommit),
		BuildingCommit: nonEmpty(b.BuildingCommit),
		AutoDeploy:     b.AutoDeploy,
	}
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// memoryWarning is the share of the memory limit from which status warns.
const memoryWarning = 0.9

// printContainer writes how the container is doing, and its usage against the
// app's limits while it runs.
func printContainer(w io.Writer, app api.App, h *api.Health) {
	if h == nil {
		fmt.Fprintf(w, "Container:\tunknown, the platform could not read it right now\n")
		return
	}

	fmt.Fprintf(w, "Container:\t%s\n", describeContainer(app, h))
	if line := describeLastExit(h); line != "" {
		fmt.Fprintf(w, "\t%s\n", line)
	}
	// Since the deploy, the main process and workers, as far as the server
	// remembers.
	if h.OOMKills != nil && *h.OOMKills > 0 {
		fmt.Fprintf(w, "\t%s killed for lack of memory since the deploy\n",
			plural(*h.OOMKills, "process", "processes"))
	}
	if h.Health != nil {
		fmt.Fprintf(w, "\tThe image's own health check: %s\n", *h.Health)
	}

	if h.MemoryMB != nil {
		line := fmt.Sprintf("%.0f of %d MB (%.0f %%)", *h.MemoryMB, h.MemoryLimitMB,
			100**h.MemoryMB/float64(h.MemoryLimitMB))
		if *h.MemoryMB >= memoryWarning*float64(h.MemoryLimitMB) {
			line += ", close to the limit"
		}
		fmt.Fprintf(w, "Memory:\t%s\n", line)
	}
	if h.CPUPercent != nil {
		fmt.Fprintf(w, "CPU:\t%.0f %% of %s\n", *h.CPUPercent, describeCPUs(h.CPULimit))
	}
	if h.Pids != nil {
		fmt.Fprintf(w, "Processes:\t%d of %d\n", *h.Pids, h.PidsLimit)
	}
}

// describeContainer is "running since 2026-12-27 10:02 UTC, 3 restarts since
// the deploy".
func describeContainer(app api.App, h *api.Health) string {
	var line string
	switch h.State {
	case api.HealthRunning:
		line = "running"
		if h.StartedAt != nil {
			line += " since " + formatTime(*h.StartedAt)
		}
	case api.HealthRestarting:
		line = "restarting: it stopped, and is started again"
	case api.HealthExited:
		line = "not running"
	case api.HealthMissing:
		return "missing: the container of the running deploy is gone. Deploy again with: lillamolnet deploy " +
			app.Subdomain
	case api.HealthStopped:
		return "stopped"
	case api.HealthNotDeployed:
		return "none, the app has not been deployed"
	default:
		line = h.State
	}

	if h.RestartsSinceDeploy != nil && *h.RestartsSinceDeploy > 0 {
		line += ", " + plural(*h.RestartsSinceDeploy, "restart", "restarts") + " since the deploy"
	}
	return line
}

// describeLastExit says why the main process last stopped, or "" when it
// never has. The server only remembers why for a few days.
func describeLastExit(h *api.Health) string {
	if h.FinishedAt == nil {
		return ""
	}
	var why string
	switch {
	case h.OOMKilled != nil && *h.OOMKilled:
		why = "out of memory, killed by the kernel"
	case h.ExitCode != nil:
		why = "exit code " + strconv.Itoa(*h.ExitCode)
	default:
		why = "the cause is no longer known"
	}
	return "Last exit: " + why + ", " + formatTime(*h.FinishedAt)
}

func toContainerJSON(h *api.Health) *containerJSON {
	if h == nil {
		return nil
	}
	c := containerJSON(*h)
	return &c
}

// describeHealthCheck says what a deploy waits for: "http /health", "http /",
// "tcp" or "tcp 5000". A tcp check has its own port only when it differs
// from the container port.
func describeHealthCheck(s api.Settings) string {
	if s.HealthCheckType == "tcp" {
		if s.HealthCheckPort != 0 && s.HealthCheckPort != s.ContainerPort {
			return fmt.Sprintf("tcp %d", s.HealthCheckPort)
		}
		return "tcp"
	}
	if s.HealthCheckPath == "" {
		return "http /"
	}
	return "http " + s.HealthCheckPath
}

// describeLimits is "512 MB memory, 1 CPU, 256 processes".
func describeLimits(s api.Settings) string {
	return fmt.Sprintf("%d MB memory, %s, %d processes", s.MemoryLimitMB, describeCPUs(s.CPULimit), s.PidsLimit)
}

// describeCPUs is "1 CPU" or "2 CPUs".
func describeCPUs(n float64) string {
	cpus := strconv.FormatFloat(n, 'f', -1, 64) + " CPU"
	if n > 1 {
		cpus += "s"
	}
	return cpus
}

func describeBuild(b *api.Build) string {
	parts := []string{b.Status, formatTime(b.StartedAt)}
	if b.Commit != "" {
		parts = append(parts, "commit "+shortCommit(b.Commit))
	}
	if b.Branch != "" {
		parts = append(parts, "branch "+b.Branch)
	}
	return strings.Join(parts, ", ")
}

// notSent reports whether the platform gave up sending the build to the build
// server (control_plane 059).
func notSent(b *api.Build) bool {
	return b.Status == "failed" && strings.HasPrefix(b.ErrorReason, notSentPrefix)
}

const notSentPrefix = "not_sent"

// describeDispatch says why a build has not reached the build server, or ""
// when it has. Then the build's error reason is the latest failure.
func describeDispatch(b *api.Build) string {
	switch {
	case b.Status == "pending" && b.DispatchAttempts == 0:
		return "Waiting for the build server"
	case b.Status == "pending":
		line := "Waiting for the build server: " + plural(b.DispatchAttempts, "attempt", "attempts") + " failed"
		if b.NextDispatchAt != nil {
			line += ", next at " + b.NextDispatchAt.UTC().Format("15:04 UTC")
		}
		return line
	case notSent(b):
		return "Could not be sent to the build server, gave up after " +
			plural(b.DispatchAttempts, "attempt", "attempts")
	default:
		return ""
	}
}

// sendError is the error reason without the prefix that marks a build as
// never sent.
func sendError(reason string) string {
	return strings.TrimPrefix(strings.TrimPrefix(reason, notSentPrefix), ": ")
}

func formatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

func toBuildJSON(b *api.Build) *buildJSON {
	if b == nil {
		return nil
	}
	return &buildJSON{
		ID:          b.ID,
		Status:      b.Status,
		Branch:      optional(b.Branch),
		Commit:      optional(b.Commit),
		Trigger:     optional(b.Trigger),
		ErrorReason: optional(b.ErrorReason),
		StartedAt:   b.StartedAt,
		FinishedAt:  b.FinishedAt,

		DispatchAttempts: b.DispatchAttempts,
		NextDispatchAt:   b.NextDispatchAt,
	}
}

func toDeployJSON(d *api.Deploy) *deployJSON {
	if d == nil {
		return nil
	}
	return &deployJSON{
		ID:          d.ID,
		Status:      d.Status,
		ErrorReason: optional(d.ErrorReason),
		StartedAt:   d.StartedAt,
		FinishedAt:  d.FinishedAt,
		Build:       toBuildJSON(d.Build),
	}
}
