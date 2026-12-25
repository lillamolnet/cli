package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"
	"time"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// deployListJSON is a deploy in the --json output of deploys. It is a stable
// contract.
type deployListJSON struct {
	deployJSON
	// RollbackAvailable is null when the build server did not answer.
	RollbackAvailable *bool `json:"rollback_available"`
}

// How many deploys rollback looks through for one to roll back to. The
// platform keeps a few builds back, so this is plenty.
const rollbackSearch = 50

func newDeploysCommand(opts *options) *cobra.Command {
	var limit int

	cmd := &cobra.Command{
		Use:         "deploys <app>",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "List an app's deploys, and which can be rolled back to",
		Long: "List an app's deploys, newest first, with the build and commit of each.\n" +
			"ROLLBACK says which ones rollback can go back to: the platform keeps the\n" +
			"images of a few earlier builds. It is ? when the build server did not answer.",
		Example: "  lillamolnet deploys my-blog\n  lillamolnet deploys my-blog --limit 5 --json",
		Args:    exactlyOne("app"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 || limit > api.MaxDeploysPerPage {
				return usageError{fmt.Errorf("--limit must be between 1 and %d", api.MaxDeploysPerPage)}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			deploys, err := client.Deploys(cmd.Context(), app.ID, limit)
			if err != nil {
				return err
			}

			if opts.json {
				out := make([]deployListJSON, 0, len(deploys))
				for i := range deploys {
					out = append(out, deployListJSON{
						deployJSON:        *toDeployJSON(&deploys[i]),
						RollbackAvailable: deploys[i].RollbackAvailable,
					})
				}
				return json.NewEncoder(opts.stdout).Encode(out)
			}
			return printDeploys(opts.stdout, deploys)
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 10, fmt.Sprintf("how many deploys to show, at most %d", api.MaxDeploysPerPage))
	return cmd
}

func printDeploys(out io.Writer, deploys []api.Deploy) error {
	if len(deploys) == 0 {
		_, err := fmt.Fprintln(out, "No deploys yet.")
		return err
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "STARTED\tSTATUS\tCOMMIT\tBRANCH\tROLLBACK\tID")
	for _, d := range deploys {
		commit, branch := "", ""
		if d.Build != nil {
			commit, branch = shortCommit(d.Build.Commit), d.Build.Branch
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			formatTime(d.StartedAt), d.Status, dash(commit), dash(branch), rollbackMark(d.RollbackAvailable), d.ID)
	}
	return w.Flush()
}

func rollbackMark(available *bool) string {
	switch {
	case available == nil:
		return "?"
	case *available:
		return "yes"
	default:
		return "-"
	}
}

func newRollbackCommand(opts *options) *cobra.Command {
	var wait, yes bool
	var timeout time.Duration

	cmd := &cobra.Command{
		Use: "rollback <app> [<deploy>]",
		Example: "  lillamolnet rollback my-blog --wait\n" +
			"  lillamolnet rollback my-blog 556cad24-fb5f-4ece-903c-3c534f7126d5 --wait --yes",
		Annotations: map[string]string{scopeAnnotation: "read,deploy"},
		Short:       "Roll an app back to an earlier deploy, without building it again",
		Long: "Roll an app back to the build of an earlier deploy. The image is deployed\n" +
			"again as it was, without a new build, so it is quicker than a deploy.\n\n" +
			"<deploy> is a deploy id from lillamolnet deploys. Without it, the app goes back\n" +
			"to the newest earlier deploy that can be rolled back to. The platform keeps the\n" +
			"images of a few earlier builds. For an older version, revert the commit and\n" +
			"deploy.\n\n" +
			"With --wait, rollback follows the deploy to the end and exits like deploy\n" +
			"--wait. With auto deploy on, the next push deploys again.\n\n" + askHelp,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return usageError{fmt.Errorf("%s needs an app, and optionally a deploy, got %d arguments", cmd.CommandPath(), len(args))}
			}
			if len(args) == 2 && !uuidPattern.MatchString(args[1]) {
				return usageError{fmt.Errorf("%q is not a deploy id. Run 'lillamolnet deploys %s' to list them", args[1], args[0])}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return usageError{errors.New("--timeout must be positive")}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			deploys, err := client.Deploys(cmd.Context(), app.ID, rollbackSearch)
			if err != nil {
				return err
			}
			target, err := rollbackTarget(app, deploys, args[1:])
			if err != nil {
				return err
			}

			question := fmt.Sprintf("Roll %s back to the deploy of %s?", app.Subdomain, buildRef(target.Build))
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			build, err := client.Rollback(cmd.Context(), app.ID, target.ID)
			if err != nil {
				return rollbackError(err, app)
			}
			fmt.Fprintf(opts.stderr, "Rolling %s back to %s\n", app.Subdomain, buildRef(&build))

			result := api.WaitResult{Build: build, Result: api.ResultDeploying}
			timedOut := false
			if wait {
				result, timedOut, err = waitForDeploy(cmd.Context(), client, opts.stderr, build.ID, timeout)
				if err != nil {
					return err
				}
			}

			if err := printDeploy(opts, app, result); err != nil {
				return err
			}
			return deployOutcome(result, timedOut, timeout)
		},
	}

	cmd.Flags().BoolVar(&wait, "wait", false, "follow the deploy to the end")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Minute, "how long --wait waits, such as 5m")
	addYes(cmd, &yes)
	return cmd
}

// rollbackTarget is the deploy in ids, or without one the newest deploy that
// can be rolled back to.
func rollbackTarget(app api.App, deploys []api.Deploy, ids []string) (api.Deploy, error) {
	if len(ids) == 1 {
		for _, d := range deploys {
			if d.ID == ids[0] {
				if d.RollbackAvailable != nil && !*d.RollbackAvailable {
					return api.Deploy{}, codeError{exitConflict, fmt.Sprintf(
						"%s cannot be rolled back to that deploy. Run 'lillamolnet deploys %s' to see which can",
						app.Subdomain, app.Subdomain)}
				}
				return d, nil
			}
		}
		return api.Deploy{}, notFoundError{fmt.Sprintf(
			"%s has no deploy %s among its latest %d. Run 'lillamolnet deploys %s' to list them",
			app.Subdomain, ids[0], rollbackSearch, app.Subdomain)}
	}

	unknown := false
	for _, d := range deploys {
		if d.RollbackAvailable == nil {
			unknown = true
			continue
		}
		if *d.RollbackAvailable {
			return d, nil
		}
	}
	if unknown {
		return api.Deploy{}, codeError{exitError, "the build server did not say which deploys can be rolled back to. Try again, or name a deploy"}
	}
	return api.Deploy{}, notFoundError{fmt.Sprintf(
		"%s has no earlier deploy that can be rolled back to. Revert the commit and deploy instead",
		app.Subdomain)}
}

func buildRef(b *api.Build) string {
	if b == nil {
		return "an earlier build"
	}
	if b.Commit != "" {
		return "commit " + shortCommit(b.Commit)
	}
	return "build " + b.ID
}

// rollbackError explains why the API refused a rollback.
func rollbackError(err error, app api.App) error {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
		return err
	}

	switch apiErr.Code {
	case "rollback_not_available":
		return codeError{exitConflict, fmt.Sprintf(
			"%s can no longer be rolled back to that deploy. Run 'lillamolnet deploys %s' to see which can",
			app.Subdomain, app.Subdomain)}
	case "app_stopped":
		return codeError{exitConflict, fmt.Sprintf("%s is stopped. Start it first: lillamolnet start %s",
			app.Subdomain, app.Subdomain)}
	}
	return codeError{exitConflict, err.Error()}
}

func newBuildsRetryCommand(opts *options) *cobra.Command {
	var wait bool
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:         "retry <build>",
		Example:     "  lillamolnet builds retry 556cad24-fb5f-4ece-903c-3c534f7126d5 --wait",
		Annotations: map[string]string{scopeAnnotation: "read,deploy"},
		Short:       "Send a build again that never reached the build server",
		Long: "Send a build again that never reached the build server, like the Try again\n" +
			"button. Only such a build can be sent again: its error starts with not_sent.\n" +
			"The platform tries a few times by itself first. To build anew, deploy.\n\n" +
			"With --wait, it follows the build and the deploy to the end, as deploy --wait.",
		Args: exactlyOne("build"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !uuidPattern.MatchString(args[0]) {
				return usageError{fmt.Errorf("%q is not a build id. Build ids look like 556cad24-fb5f-4ece-903c-3c534f7126d5", args[0])}
			}
			if timeout <= 0 {
				return usageError{errors.New("--timeout must be positive")}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}

			build, err := client.RetryBuild(cmd.Context(), args[0])
			var apiErr *api.Error
			if errors.As(err, &apiErr) && apiErr.Code == "not_retryable" {
				return codeError{exitConflict, "only a build that never reached the build server can be sent again. " +
					"Deploy the app to build it anew"}
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(opts.stderr, "Sent build %s again\n", build.ID)

			result := api.WaitResult{Build: build, Result: api.ResultQueued}
			timedOut := false
			if wait {
				result, timedOut, err = waitForDeploy(cmd.Context(), client, opts.stderr, build.ID, timeout)
				if err != nil {
					return err
				}
			}

			if err := printRetry(opts, result); err != nil {
				return err
			}
			return deployOutcome(result, timedOut, timeout)
		},
	}

	cmd.Flags().BoolVar(&wait, "wait", false, "follow the build and the deploy to the end")
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Minute, "how long --wait waits, such as 10m")
	return cmd
}

// retryResultJSON is the --json output of builds retry. It is a stable
// contract, like deploy's without the app, which a build id does not name.
type retryResultJSON struct {
	Build  *buildJSON  `json:"build"`
	Deploy *deployJSON `json:"deploy"`
	Done   bool        `json:"done"`
	Result string      `json:"result"`
}

func printRetry(opts *options, r api.WaitResult) error {
	if opts.json {
		return json.NewEncoder(opts.stdout).Encode(retryResultJSON{
			Build: toBuildJSON(&r.Build), Deploy: toDeployJSON(r.Deploy), Done: r.Done, Result: r.Result,
		})
	}

	var err error
	switch r.Result {
	case api.ResultDeployed:
		_, err = fmt.Fprintf(opts.stdout, "Deployed %s\n", buildRef(&r.Build))
	case api.ResultBuildFailed:
		_, err = fmt.Fprintf(opts.stdout, "Build %s failed%s. See its log: lillamolnet build-logs %s\n",
			r.Build.ID, reason(r.Build.ErrorReason), r.Build.ID)
	case api.ResultDeployFailed:
		deployReason := ""
		if r.Deploy != nil {
			deployReason = reason(r.Deploy.ErrorReason)
		}
		_, err = fmt.Fprintf(opts.stdout, "The deploy of build %s failed%s. See its log: lillamolnet build-logs %s\n",
			r.Build.ID, deployReason, r.Build.ID)
	default:
		_, err = fmt.Fprintf(opts.stdout, "Build %s: %s\n", r.Build.ID, r.Result)
	}
	return err
}
