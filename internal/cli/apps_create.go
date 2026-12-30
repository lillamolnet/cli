package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// autoDeployDefault is --auto-deploy without a branch: the repository's
// default branch. git does not allow a space in a branch, so it is never one.
const autoDeployDefault = "default branch"

func newAppsCreateCommand(opts *options) *cobra.Command {
	var repoFlag, name, subdomain, description, autoDeploy, integration string
	var yes, noBrowser bool
	var run runFlags

	cmd := &cobra.Command{
		Use: "create",
		Example: "  lillamolnet apps create --yes\n" +
			"  lillamolnet apps create --repo ada/blog --subdomain ada-blog --auto-deploy --yes\n" +
			"  lillamolnet apps create --repo ada/shop --health-check-path /health --yes",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Create an app from a GitHub repository",
		Long: "Create an app from a GitHub repository. Without --repo, the repository is the\n" +
			"git remote origin of the one you are in. The platform chooses the servers, and\n" +
			"takes the repository's address and default branch from GitHub.\n\n" +
			"The name and the subdomain default to the repository's name. When the subdomain\n" +
			"is taken, the command fails with a free one to give with --subdomain, rather\n" +
			"than choosing one itself.\n\n" +
			"Lilla Molnet must be connected to GitHub with access to the repository. When\n" +
			"it is not, lillamolnet asks to open a link in the browser, where you connect\n" +
			"GitHub and choose the repository, and waits until the repository shows up. You must be logged in to lillamolnet.se in\n" +
			"that browser, with the same account as here. With --yes it does not ask. Without\n" +
			"a terminal, or with --json, it exits with 5 instead, and the error has the link\n" +
			"and lillamolnet github connect, which waits for the connection in the\n" +
			"background. When more than one of your GitHub accounts reaches the repository,\n" +
			"choose one with --integration.\n\n" +
			runFlagsHelp + " They can be changed later with lillamolnet apps set.\n\n" +
			"The app is not deployed. Next, give it the variables its code reads, then check\n" +
			"and deploy it:\n\n" +
			"  lillamolnet env set <app> KEY=VALUE\n" +
			"  lillamolnet databases create <name> --connect <app> --yes\n" +
			"  lillamolnet buckets create <name> --wait --yes && lillamolnet buckets connect <name> <app> --yes\n" +
			"  lillamolnet check --build\n" +
			"  lillamolnet deploy <app> --wait\n\n" +
			"With --json the output is the app alone, so these steps are only here.\n\n" +
			"Asks before creating, unless --yes is given. Without a terminal, --yes is\n" +
			"required.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := autoDeploySpaceError(cmd, autoDeploy, args, 0); err != nil {
				return err
			}
			return noArgs(cmd, args)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, err := run.change(cmd.Flags())
			if err != nil {
				return err
			}
			fullName := repoFlag
			if fullName == "" {
				remote := readRepo(cmd.Context()).remote
				if remote == "" {
					return usageError{errors.New("no git remote origin here. Give the repository with --repo owner/repo")}
				}
				parsed, ok := githubFullName(remote)
				if !ok {
					return usageError{fmt.Errorf("the git remote origin %s is not on GitHub. "+
						"The platform builds from GitHub. Give the repository with --repo owner/repo", remote)}
				}
				fullName = parsed
			} else if !validFullName.MatchString(fullName) {
				return usageError{fmt.Errorf("--repo must be owner/repo, got %q", fullName)}
			}

			repoName := fullName[strings.Index(fullName, "/")+1:]
			if name == "" {
				name = repoName
			}
			if subdomain == "" {
				subdomain = subdomainFrom(repoName)
				if subdomain == "" {
					return usageError{fmt.Errorf("%q does not make a subdomain. Give one with --subdomain", repoName)}
				}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}

			repo, err := findRepository(cmd, opts, client, fullName, integration, yes, noBrowser)
			if err != nil {
				return err
			}

			branch := autoDeploy
			if branch == autoDeployDefault {
				branch = repo.DefaultBranch
			}

			summary := fmt.Sprintf("Create %s at %s from %s", name, subdomain, repo.FullName)
			if branch != "" {
				summary += fmt.Sprintf(", deploying every push to %s", branch)
			}
			if err := confirm(opts, yes, summary+"?"); err != nil {
				return err
			}

			app, err := client.CreateApp(cmd.Context(), api.CreateApp{
				RepoID: repo.ID, IntegrationID: repo.IntegrationID,
				Name: name, Subdomain: subdomain, Description: description, AutoDeployBranch: branch,
			})
			if err != nil {
				return createError(err, subdomain)
			}

			// The API creates the app without them, so they follow at once.
			if !settings.Empty() {
				updated, err := client.UpdateAppSettings(cmd.Context(), app.ID, settings)
				if err != nil {
					return fmt.Errorf("created %s, but its settings were not changed: %w. "+
						"Change them with lillamolnet apps set %s", app.Subdomain, settingsError(err), app.Subdomain)
				}
				app = updated
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(toAppJSON(app))
			}
			_, err = fmt.Fprintf(opts.stdout, "Created %s from %s: %s\n"+
				"It is not deployed yet. Next:\n"+
				"  Give it the variables its code reads, such as DATABASE_URL:\n"+
				"    lillamolnet env set %s KEY=VALUE\n"+
				"    lillamolnet databases create <name> --connect %s --yes\n"+
				"    lillamolnet buckets create <name> --wait --yes && lillamolnet buckets connect <name> %s --yes\n"+
				"  lillamolnet check --build\n"+
				"  lillamolnet deploy %s --wait\n",
				app.Subdomain, repo.FullName, app.URL, app.Subdomain, app.Subdomain, app.Subdomain, app.Subdomain)
			if err != nil {
				return err
			}
			// What a push does from now on (control_plane 111).
			if app.AutoDeployEnabled {
				_, err = fmt.Fprintf(opts.stdout, "After that, every new push to %s is deployed.\n", app.AutoDeployBranch)
			} else {
				_, err = fmt.Fprintf(opts.stdout, "Pushes are not deployed: deploy with lillamolnet deploy, "+
					"or turn on auto deploy with lillamolnet apps set %s --auto-deploy\n", app.Subdomain)
			}
			return err
		},
	}

	cmd.Flags().StringVar(&repoFlag, "repo", "", "the GitHub repository, as owner/repo. Defaults to the git remote origin")
	cmd.Flags().StringVar(&name, "name", "", "the app's name. Defaults to the repository's name")
	cmd.Flags().StringVar(&subdomain, "subdomain", "", "the app's subdomain. Defaults to the repository's name")
	cmd.Flags().StringVar(&description, "description", "", "a description of the app")
	cmd.Flags().StringVar(&autoDeploy, "auto-deploy", "", "deploy every new push to the branch, not the commits already on it. Without a branch, the default branch")
	cmd.Flags().Lookup("auto-deploy").NoOptDefVal = autoDeployDefault
	cmd.Flags().StringVar(&integration, "integration", "", "the GitHub integration's id, when more than one reaches the repository")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask before creating")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "when the GitHub app must be installed, only print the link")
	run.register(cmd.Flags())
	return cmd
}

var validFullName = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// findRepository finds the repository among those the user's GitHub
// integrations reach. When none reaches it, the user may install the GitHub
// app on it from here (control_plane 099).
func findRepository(cmd *cobra.Command, opts *options, client *api.Client, fullName, integration string, yes, noBrowser bool) (api.Repository, error) {
	repos, err := client.Repositories(cmd.Context())
	if err != nil {
		return api.Repository{}, err
	}

	matching := matchRepositories(repos, fullName, integration)
	if len(matching) == 0 {
		if integration != "" {
			return api.Repository{}, notFoundError{fmt.Sprintf("the GitHub integration %s does not reach %s", integration, fullName)}
		}
		return installGitHubApp(cmd, opts, client, fullName, yes, noBrowser)
	}
	return pickRepository(matching, fullName)
}

// matchRepositories is the repositories named fullName, through the
// integration when one is given.
func matchRepositories(repos []api.Repository, fullName, integration string) []api.Repository {
	var matching []api.Repository
	for _, r := range repos {
		if strings.EqualFold(r.FullName, fullName) && (integration == "" || r.IntegrationID == integration) {
			matching = append(matching, r)
		}
	}
	return matching
}

// pickRepository is the one repository, or an error when more than one GitHub
// account reaches it.
func pickRepository(matching []api.Repository, fullName string) (api.Repository, error) {
	if len(matching) == 1 {
		return matching[0], nil
	}
	ids := make([]string, len(matching))
	for i, r := range matching {
		ids[i] = r.IntegrationID
	}
	return api.Repository{}, usageError{fmt.Errorf("more than one of your GitHub accounts reaches %s. "+
		"Choose one with --integration: %s", fullName, strings.Join(ids, ", "))}
}

// createError explains what the API answered when it did not create the app.
func createError(err error, subdomain string) error {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) {
		return err
	}

	switch {
	case apiErr.Status == http.StatusConflict && apiErr.Code == "subdomain_taken":
		msg := fmt.Sprintf("the subdomain %s is taken", subdomain)
		if free, ok := apiErr.Meta["suggested_subdomain"].(string); ok && free != "" {
			msg += fmt.Sprintf(". Try --subdomain %s", free)
		}
		return codeError{exitConflict, msg}
	case apiErr.Code == "repo_not_reachable":
		return notFoundError{"none of your GitHub accounts on Lilla Molnet reaches the repository any more. " +
			"Connect GitHub and give it access to the repository with lillamolnet github connect, and try again"}
	case apiErr.Code == "app_limit_reached", apiErr.Status == http.StatusServiceUnavailable:
		return codeError{exitError, apiErr.Detail}
	}
	return err
}

// githubFullName reads owner/repo from a GitHub remote, such as
// https://github.com/ada/blog.git or git@github.com:ada/blog.git.
func githubFullName(remote string) (string, bool) {
	u := strings.TrimSpace(remote)
	host, path := "", ""
	if m := scpLikeURL.FindStringSubmatch(u); m != nil && !strings.Contains(u, "://") {
		host, path = m[1], m[2]
	} else {
		_, rest, ok := strings.Cut(u, "://")
		if !ok {
			return "", false
		}
		// A user and token, as in https://user:token@github.com/a/b.
		if at := strings.Index(rest, "@"); at >= 0 && !strings.Contains(rest[:at], "/") {
			rest = rest[at+1:]
		}
		host, path, _ = strings.Cut(rest, "/")
	}

	if !strings.EqualFold(host, "github.com") {
		return "", false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if !validFullName.MatchString(path) {
		return "", false
	}
	return path, true
}

// subdomainFrom makes a subdomain of a repository's name: lowercase letters,
// digits and hyphens, 3 to 63 characters, or "" when that is not possible.
func subdomainFrom(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
				b.WriteRune('-')
			}
		}
	}

	s := b.String()
	if len(s) > 63 {
		s = s[:63]
	}
	s = strings.Trim(s, "-")
	if len(s) < 3 {
		return ""
	}
	return s
}
