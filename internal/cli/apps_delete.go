package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

// appDeletedJSON is the --json output of apps delete.
type appDeletedJSON struct {
	App    string `json:"app"`
	Result string `json:"result"`
}

func newAppsDeleteCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "delete <app>",
		Example:     "  lillamolnet apps delete my-blog --yes",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Delete an app",
		Long: "Delete an app. Its containers, image and routing are removed, and its\n" +
			"environment variables, domains and TCP ports are deleted at once. The\n" +
			"subdomain is then free. You cannot undo it. Databases and buckets are not\n" +
			"deleted: they are your own, and you delete them with databases delete and\n" +
			"buckets delete.\n\n" +
			"When the build server cannot remove the app, the command fails and the app\n" +
			"stays marked as being deleted. Run it again.\n\n" + askHelp,
		Args: exactlyOne("app"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			question := fmt.Sprintf("Delete %s? It goes offline, and its variables and domains are gone. "+
				"This cannot be undone.", app.Subdomain)
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			fmt.Fprintf(opts.stderr, "Deleting %s\n", app.Subdomain)
			if err := client.DeleteApp(cmd.Context(), app.ID); err != nil {
				return err
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(appDeletedJSON{App: app.Subdomain, Result: "deleted"})
			}
			_, err = fmt.Fprintf(opts.stdout, "Deleted %s. The subdomain is free.\n", app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}
