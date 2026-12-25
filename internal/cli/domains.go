package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// domainJSON is a domain in the --json output of domains. It is a stable
// contract.
type domainJSON struct {
	Domain     string     `json:"domain"`
	Verified   bool       `json:"verified"`
	VerifiedAt *time.Time `json:"verified_at"`
	// TXTName and TXTValue are the record that verifies the domain. Both are
	// null for a domain added before verification existed.
	TXTName  *string `json:"txt_name"`
	TXTValue *string `json:"txt_value"`
}

// domainChangeJSON is the --json output of domains add, check and remove.
type domainChangeJSON struct {
	App    string     `json:"app"`
	Result string     `json:"result"`
	Domain domainJSON `json:"domain"`
}

// How often domains check --wait asks. A variable, so that tests need not
// wait.
var domainCheckInterval = 30 * time.Second

func toDomainJSON(d api.Domain) domainJSON {
	return domainJSON{
		Domain: d.Domain, Verified: d.Verified, VerifiedAt: d.VerifiedAt,
		TXTName: optional(d.VerificationRecord), TXTValue: optional(d.VerificationToken),
	}
}

func newDomainsCommand(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "domains <app>",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "List, add, check and remove an app's custom domains",
		Long: "List an app's custom domains, and whether each is verified.\n\n" +
			"A domain is served once it is verified with a TXT record and the app has been\n" +
			"deployed. domains add prints the record.",
		Example: "  lillamolnet domains my-blog",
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

			domains, err := client.Domains(cmd.Context(), app.ID)
			if err != nil {
				return err
			}

			if opts.json {
				out := make([]domainJSON, 0, len(domains))
				for _, d := range domains {
					out = append(out, toDomainJSON(d))
				}
				return json.NewEncoder(opts.stdout).Encode(out)
			}

			if len(domains) == 0 {
				_, err := fmt.Fprintf(opts.stdout, "No custom domains. Add one: lillamolnet domains add %s <domain>\n", app.Subdomain)
				return err
			}
			w := tabwriter.NewWriter(opts.stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "DOMAIN\tVERIFIED\tTXT RECORD")
			for _, d := range domains {
				record := "-"
				if !d.Verified && d.VerificationRecord != "" {
					record = d.VerificationRecord + " " + d.VerificationToken
				}
				fmt.Fprintf(w, "%s\t%s\t%s\n", d.Domain, yesNo(d.Verified), record)
			}
			return w.Flush()
		},
	}

	cmd.AddCommand(newDomainsAddCommand(opts), newDomainsCheckCommand(opts), newDomainsRemoveCommand(opts))
	return cmd
}

func newDomainsAddCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "add <app> <domain>",
		Example:     "  lillamolnet domains add my-blog www.example.com --yes",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Add a custom domain to an app",
		Long: "Add a custom domain to an app, and print the TXT record that verifies it.\n\n" +
			"The domain is served once the record is in DNS, the platform has seen it, and\n" +
			"the app has been deployed. The platform looks for the record every five minutes\n" +
			"during the first week, and domains check looks at once. Point the domain at the\n" +
			"app too: a CNAME to the app's own address, or for a root domain an A record to\n" +
			"the address it resolves to.\n\n" + askHelp,
		Args: appAndOne("domain"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}

			if err := confirm(opts, yes, fmt.Sprintf("Add %s to %s?", args[1], app.Subdomain)); err != nil {
				return err
			}

			domain, err := client.AddDomain(cmd.Context(), app.ID, args[1])
			if err != nil {
				return domainError(err, app)
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(domainChangeJSON{
					App: app.Subdomain, Result: "added", Domain: toDomainJSON(domain),
				})
			}

			host := strings.TrimPrefix(strings.TrimPrefix(app.URL, "https://"), "http://")
			_, err = fmt.Fprintf(opts.stdout,
				"Added %s to %s. Verify it with a TXT record:\n"+
					"  Name:  %s\n"+
					"  Value: %s\n"+
					"Point it at the app with a CNAME to %s, or for a root domain an A record to\n"+
					"the address %s resolves to. Then check it and deploy:\n"+
					"  lillamolnet domains check %s %s --wait\n"+
					"  lillamolnet deploy %s --wait\n",
				domain.Domain, app.Subdomain, domain.VerificationRecord, domain.VerificationToken,
				host, host, app.Subdomain, domain.Domain, app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func newDomainsCheckCommand(opts *options) *cobra.Command {
	var wait bool
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:         "check <app> <domain>",
		Example:     "  lillamolnet domains check my-blog www.example.com --wait",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "Look for a domain's TXT record now",
		Long: "Look for a domain's TXT record now, like the Check now button, and verify the\n" +
			"domain when it is there. Exits with 12 when the record is not found.\n\n" +
			"With --wait, it looks again every 30 seconds until the record shows up, for at\n" +
			"most --timeout. DNS changes can take a while.",
		Args: appAndOne("domain"),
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
			domain, err := findDomain(cmd.Context(), client, app, args[1])
			if err != nil {
				return err
			}

			deadline := time.Now().Add(timeout)
			for {
				checked, err := client.CheckDomain(cmd.Context(), app.ID, domain.ID)
				if err == nil {
					domain = checked
					break
				}
				var apiErr *api.Error
				if !errors.As(err, &apiErr) || apiErr.Code != "not_verified" {
					return err
				}
				if !wait || time.Now().Add(domainCheckInterval).After(deadline) {
					return codeError{exitConflict, fmt.Sprintf(
						"the TXT record %s was not found yet. DNS changes can take a while to show up",
						domain.VerificationRecord)}
				}
				fmt.Fprintf(opts.stderr, "The TXT record is not there yet, looking again in %s\n", domainCheckInterval)
				select {
				case <-cmd.Context().Done():
					return cmd.Context().Err()
				case <-time.After(domainCheckInterval):
				}
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(domainChangeJSON{
					App: app.Subdomain, Result: "verified", Domain: toDomainJSON(domain),
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "%s is verified. Deploy the app to start serving it: lillamolnet deploy %s\n",
				domain.Domain, app.Subdomain)
			return err
		},
	}

	cmd.Flags().BoolVar(&wait, "wait", false, "look again until the record shows up")
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Minute, "how long --wait waits, such as 10m")
	return cmd
}

func newDomainsRemoveCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "remove <app> <domain>",
		Example:     "  lillamolnet domains remove my-blog www.example.com --yes",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Remove a custom domain from an app",
		Long:        "Remove a custom domain from an app. It stops being served at the next deploy.\n\n" + askHelp,
		Args:        appAndOne("domain"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := opts.client()
			if err != nil {
				return err
			}
			app, err := resolveApp(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			domain, err := findDomain(cmd.Context(), client, app, args[1])
			if err != nil {
				return err
			}

			if err := confirm(opts, yes, fmt.Sprintf("Remove %s from %s?", domain.Domain, app.Subdomain)); err != nil {
				return err
			}
			if err := client.RemoveDomain(cmd.Context(), app.ID, domain.ID); err != nil {
				return err
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(domainChangeJSON{
					App: app.Subdomain, Result: "removed", Domain: toDomainJSON(domain),
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "Removed %s from %s. It stops being served at the next deploy: lillamolnet deploy %s\n",
				domain.Domain, app.Subdomain, app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

// findDomain finds one of the app's domains by name, in any case.
func findDomain(ctx context.Context, client *api.Client, app api.App, name string) (api.Domain, error) {
	domains, err := client.Domains(ctx, app.ID)
	if err != nil {
		return api.Domain{}, err
	}
	for _, d := range domains {
		if strings.EqualFold(d.Domain, name) {
			return d, nil
		}
	}
	return api.Domain{}, notFoundError{fmt.Sprintf("%s has no domain %s. Run 'lillamolnet domains %s' to list them",
		app.Subdomain, name, app.Subdomain)}
}

// domainError explains why the API refused a domain.
func domainError(err error, app api.App) error {
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnprocessableEntity {
		return usageError{errors.New(apiErr.Detail)}
	}
	return err
}

// appAndOne requires an app and one more argument, named what.
func appAndOne(what string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != 2 {
			return usageError{fmt.Errorf("%s needs an app and a %s, got %d arguments", cmd.CommandPath(), what, len(args))}
		}
		return nil
	}
}
