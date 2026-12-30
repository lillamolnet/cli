package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// runFlags are the settings for how the platform runs an app, on both apps set
// and apps create (control_plane 085).
type runFlags struct {
	port, healthCheckPort  int
	healthCheck, checkPath string
}

const runFlagsHelp = "--port is the port the app listens on, and the value of PORT. --health-check is\n" +
	"http or tcp. An http check asks for --health-check-path, / by default, and any\n" +
	"answer below 500 passes for /, while another path must answer 2xx. A tcp check\n" +
	"connects to --health-check-port, or to --port. A new version only takes over\n" +
	"when it passes, so a path such as /health that checks the database stops a\n" +
	"broken deploy."

func (f *runFlags) register(flags *pflag.FlagSet) {
	flags.IntVar(&f.port, "port", 0, "the port the app listens on, 1024 to 65535")
	flags.StringVar(&f.healthCheck, "health-check", "", "http or tcp")
	flags.StringVar(&f.checkPath, "health-check-path", "", "the path an http check asks for, such as /health")
	flags.IntVar(&f.healthCheckPort, "health-check-port", 0, "the port a tcp check connects to")
}

// change is the settings change for the flags that were given.
func (f *runFlags) change(flags *pflag.FlagSet) (api.SettingsChange, error) {
	var c api.SettingsChange
	if flags.Changed("port") {
		c.ContainerPort = &f.port
	}
	if flags.Changed("health-check") {
		if f.healthCheck != "http" && f.healthCheck != "tcp" {
			return c, usageError{fmt.Errorf("--health-check must be http or tcp, got %q", f.healthCheck)}
		}
		c.HealthCheckType = &f.healthCheck
	}
	if flags.Changed("health-check-path") {
		if !strings.HasPrefix(f.checkPath, "/") {
			return c, usageError{fmt.Errorf("--health-check-path must start with /, got %q", f.checkPath)}
		}
		c.HealthCheckPath = &f.checkPath
		// A path means an http check.
		if c.HealthCheckType == nil {
			httpCheck := "http"
			c.HealthCheckType = &httpCheck
		}
	}
	if flags.Changed("health-check-port") {
		c.HealthCheckPort = &f.healthCheckPort
	}
	return c, nil
}

func newAppsSetCommand(opts *options) *cobra.Command {
	var run runFlags
	var name, description, autoDeploy string
	var noAutoDeploy, yes bool

	cmd := &cobra.Command{
		Use: "set <app>",
		Example: "  lillamolnet apps set my-blog --health-check-path /health\n" +
			"  lillamolnet apps set my-blog --port 8080 --auto-deploy=main\n" +
			"  lillamolnet apps set mqtt-broker --health-check tcp --health-check-port 1883",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Change an app's port, health check, name or auto deploy",
		Long: "Change an app's settings. Only the flags you give are changed, and the change\n" +
			"takes effect at the next deploy. lillamolnet status <app> shows them.\n\n" +
			runFlagsHelp + "\n\n" +
			"--auto-deploy deploys every push to the branch, or to the default branch without\n" +
			"one. Give the branch with an equals sign: --auto-deploy=main. Only new pushes\n" +
			"are deployed, not the commits already on the branch: deploy those with\n" +
			"lillamolnet deploy, and lillamolnet status says when the branch is ahead.\n" +
			"--no-auto-deploy turns it off. The subdomain and the repository are changed in the dashboard.\n\n" +
			"apps set does not ask first, so --yes is accepted but changes nothing.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := autoDeploySpaceError(cmd, autoDeploy, args, 1); err != nil {
				return err
			}
			return exactlyOne("app")(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			change, err := run.change(cmd.Flags())
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("name") {
				change.Name = &name
			}
			if cmd.Flags().Changed("description") {
				change.Description = &description
			}
			if cmd.Flags().Changed("auto-deploy") && noAutoDeploy {
				return usageError{errors.New("give --auto-deploy or --no-auto-deploy, not both")}
			}
			if noAutoDeploy {
				off := false
				change.AutoDeployEnabled = &off
			}

			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("auto-deploy") {
				on, branch := true, autoDeploy
				if branch == autoDeployDefault {
					branch = app.DefaultBranch
				}
				change.AutoDeployEnabled, change.AutoDeployBranch = &on, &branch
			}
			if change.Empty() {
				return usageError{fmt.Errorf("nothing to change. See lillamolnet apps set --help")}
			}

			updated, err := client.UpdateAppSettings(cmd.Context(), app.ID, change)
			if err != nil {
				return settingsError(err)
			}
			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(toAppJSON(updated))
			}
			_, err = fmt.Fprintf(opts.stdout, "Updated %s: %s.\nIt takes effect at the next deploy: lillamolnet deploy %s --wait\n",
				updated.Subdomain, describeSettings(updated), updated.Subdomain)
			return err
		},
	}

	run.register(cmd.Flags())
	cmd.Flags().StringVar(&name, "name", "", "the app's name")
	cmd.Flags().StringVar(&description, "description", "", "a description of the app")
	cmd.Flags().StringVar(&autoDeploy, "auto-deploy", "", "deploy every new push to the branch, not the commits already on it. Without a branch, the default branch")
	cmd.Flags().Lookup("auto-deploy").NoOptDefVal = autoDeployDefault
	cmd.Flags().BoolVar(&noAutoDeploy, "no-auto-deploy", false, "stop deploying every push")
	addYes(cmd, &yes)
	return cmd
}

// autoDeploySpaceError explains --auto-deploy main, with a space: the branch
// is optional, so it must follow an equals sign, and main became an argument.
func autoDeploySpaceError(cmd *cobra.Command, autoDeploy string, args []string, want int) error {
	if len(args) == want+1 && cmd.Flags().Changed("auto-deploy") && autoDeploy == autoDeployDefault {
		return usageError{fmt.Errorf("give the branch with an equals sign, as in --auto-deploy=main. "+
			"Without one, --auto-deploy is the default branch, and the branch became an extra argument: %s",
			strings.Join(args, " "))}
	}
	return nil
}

// describeSettings is the port, health check and auto deploy, in one line.
func describeSettings(app api.App) string {
	s := app.Settings
	check := s.HealthCheckType
	switch s.HealthCheckType {
	case "tcp":
		port := s.HealthCheckPort
		if port == 0 {
			port = s.ContainerPort
		}
		check = fmt.Sprintf("tcp on port %d", port)
	default:
		path := s.HealthCheckPath
		if path == "" {
			path = "/"
		}
		check = "http " + path
	}
	auto := "auto deploy off"
	if app.AutoDeployEnabled {
		auto = "auto deploy from " + app.AutoDeployBranch
	}
	return fmt.Sprintf("port %d, health check %s, %s", s.ContainerPort, check, auto)
}

// settingsError says which value the API did not accept.
func settingsError(err error) error {
	var apiErr *api.Error
	if errors.As(err, &apiErr) && (apiErr.Status == http.StatusBadRequest || apiErr.Status == http.StatusUnprocessableEntity) {
		return usageError{errors.New(apiErr.Detail)}
	}
	return err
}
