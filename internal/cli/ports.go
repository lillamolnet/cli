package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"text/tabwriter"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// portJSON is a port in the --json output of ports. It is a stable contract.
type portJSON struct {
	Protocol      string `json:"protocol"`
	ContainerPort int    `json:"container_port"`
	PublicPort    int    `json:"public_port"`
	Address       string `json:"address"`
}

// portChangeJSON is the --json output of ports add and remove.
type portChangeJSON struct {
	App         string   `json:"app"`
	Result      string   `json:"result"`
	Port        portJSON `json:"port"`
	TakesEffect string   `json:"takes_effect"`
}

func toPortJSON(p api.Port) portJSON {
	return portJSON{Protocol: p.Protocol, ContainerPort: p.ContainerPort, PublicPort: p.PublicPort, Address: p.Address}
}

func newPortsCommand(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "ports <app>",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "List, open and close an app's public TCP ports",
		Long: "List an app's public TCP ports, for traffic that is not HTTP, such as a game\n" +
			"server or MQTT. Clients connect to the address, and the traffic reaches the\n" +
			"container port. The platform does not encrypt it.",
		Example: "  lillamolnet ports my-blog",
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

			ports, err := client.Ports(cmd.Context(), app.ID)
			if err != nil {
				return err
			}

			if opts.json {
				out := make([]portJSON, 0, len(ports))
				for _, p := range ports {
					out = append(out, toPortJSON(p))
				}
				return json.NewEncoder(opts.stdout).Encode(out)
			}

			if len(ports) == 0 {
				_, err := fmt.Fprintln(opts.stdout, "No public ports.")
				return err
			}
			w := tabwriter.NewWriter(opts.stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ADDRESS\tPROTOCOL\tCONTAINER PORT")
			for _, p := range ports {
				fmt.Fprintf(w, "%s\t%s\t%d\n", p.Address, p.Protocol, p.ContainerPort)
			}
			return w.Flush()
		},
	}

	cmd.AddCommand(newPortsAddCommand(opts), newPortsRemoveCommand(opts))
	return cmd
}

func newPortsAddCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "add <app> <container-port>",
		Example:     "  lillamolnet ports add my-blog 25565 --yes",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Open a public TCP port to a port in the app's container",
		Long: "Open a public TCP port to a port the app listens on in its container, 1024 or\n" +
			"higher. The platform chooses the public port and prints the address. Takes\n" +
			"effect at the next deploy, and connections are dropped briefly at every deploy.\n\n" +
			askHelp,
		Args: appAndOne("container port"),
		RunE: func(cmd *cobra.Command, args []string) error {
			containerPort, err := strconv.Atoi(args[1])
			if err != nil || containerPort < 1024 || containerPort > 65535 {
				return usageError{fmt.Errorf("%q is not a port from 1024 to 65535", args[1])}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			if err := confirm(opts, yes, fmt.Sprintf("Open a public port to port %d in %s?", containerPort, app.Subdomain)); err != nil {
				return err
			}

			port, err := client.AddPort(cmd.Context(), app.ID, containerPort)
			if err != nil {
				return portError(err, app)
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(portChangeJSON{
					App: app.Subdomain, Result: "added", Port: toPortJSON(port), TakesEffect: "next_deploy",
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "Clients connect to %s, and reach port %d in %s. "+
				"It takes effect at the next deploy: lillamolnet deploy %s\n",
				port.Address, port.ContainerPort, app.Subdomain, app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func newPortsRemoveCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "remove <app> <public-port>",
		Example:     "  lillamolnet ports remove my-blog 20007 --yes",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Close a public TCP port",
		Long: "Close a public TCP port, given by its public port, as lillamolnet ports shows\n" +
			"it in the address. Takes effect at the next deploy.\n\n" + askHelp,
		Args: appAndOne("public port"),
		RunE: func(cmd *cobra.Command, args []string) error {
			publicPort, err := strconv.Atoi(args[1])
			if err != nil {
				return usageError{fmt.Errorf("%q is not a port", args[1])}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			ports, err := client.Ports(cmd.Context(), app.ID)
			if err != nil {
				return err
			}
			var port *api.Port
			for i := range ports {
				if ports[i].PublicPort == publicPort {
					port = &ports[i]
				}
			}
			if port == nil {
				return notFoundError{fmt.Sprintf("%s has no public port %d. Run 'lillamolnet ports %s' to list them",
					app.Subdomain, publicPort, app.Subdomain)}
			}

			if err := confirm(opts, yes, fmt.Sprintf("Close %s?", port.Address)); err != nil {
				return err
			}
			if err := client.RemovePort(cmd.Context(), app.ID, port.ID); err != nil {
				return err
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(portChangeJSON{
					App: app.Subdomain, Result: "removed", Port: toPortJSON(*port), TakesEffect: "next_deploy",
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "Closed %s. It takes effect at the next deploy: lillamolnet deploy %s\n",
				port.Address, app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

// portError explains why the API refused a port.
func portError(err error, app api.App) error {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) {
		return err
	}

	switch {
	case apiErr.Status == http.StatusUnprocessableEntity:
		return usageError{errors.New(apiErr.Detail)}
	case apiErr.Code == "quota_exceeded":
		return codeError{exitConflict, fmt.Sprintf("%s has as many ports as it can have. Close one first: lillamolnet ports remove %s <port>",
			app.Subdomain, app.Subdomain)}
	case apiErr.Status == http.StatusConflict:
		return codeError{exitConflict, apiErr.Detail}
	}
	return err
}
