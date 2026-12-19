package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// How often and how long the CLI asks for the repositories while the user
// installs the GitHub app (control_plane 099). The platform caches the list
// for at most a minute, so a repository added on GitHub shows up within it.
// Variables, so that the tests can shorten the wait.
var (
	githubPollPause   = 3 * time.Second
	githubWaitTimeout = 10 * time.Minute
)

// appsCreateFallbackURL is where the GitHub app is installed in a browser,
// when the API gave no link.
const appsCreateFallbackURL = "https://lillamolnet.se/apps/new"

func newGitHubCommand(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "github",
		Short: "Connect your GitHub account to Lilla Molnet",
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newGitHubConnectCommand(opts))
	return cmd
}

func newGitHubConnectCommand(opts *options) *cobra.Command {
	var repoFlag string
	var noBrowser bool

	cmd := &cobra.Command{
		Use: "connect",
		Example: "  lillamolnet github connect\n" +
			"  lillamolnet github connect --repo ada/blog",
		Annotations: map[string]string{scopeAnnotation: "read,apps:write"},
		Short:       "Install the Lilla Molnet GitHub app, through the browser",
		Long: "Install the Lilla Molnet GitHub app on a repository, so that an app can be made\n" +
			"from it. lillamolnet opens a link in the browser, where you choose the GitHub\n" +
			"account and the repositories, and waits until the repository shows up. You\n" +
			"must be logged in to lillamolnet.se in that browser, with the same account as\n" +
			"here. The installation is connected only then.\n\n" +
			"The repository is --repo, or the git remote origin of the one you are in. Outside\n" +
			"a repository, it waits until a new repository shows up.\n\n" +
			"lillamolnet apps create does the same when the repository is not reached.\n" +
			"Without a terminal, or with --json, it only prints the link.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fullName := repoFlag
			if fullName == "" {
				if parsed, ok := githubFullName(readRepo(cmd.Context()).remote); ok {
					fullName = parsed
				}
			} else if !validFullName.MatchString(fullName) {
				return usageError{fmt.Errorf("--repo must be owner/repo, got %q", fullName)}
			}

			client, err := opts.client()
			if err != nil {
				return err
			}

			before, err := client.Repositories(cmd.Context())
			if err != nil {
				return err
			}
			if fullName != "" && len(matchRepositories(before, fullName, "")) > 0 {
				_, err := fmt.Fprintf(opts.stdout, "Your GitHub accounts on Lilla Molnet already reach %s\n", fullName)
				return err
			}

			install, err := client.GitHubInstallURL(cmd.Context())
			if err != nil {
				return err
			}
			if opts.json || !opts.interactive {
				return codeError{exitError, installMessage(install.URL, fullName)}
			}

			found, err := waitForInstall(cmd.Context(), opts, client, install, noBrowser, func(repos []api.Repository) bool {
				if fullName != "" {
					return len(matchRepositories(repos, fullName, "")) > 0
				}
				return newRepository(before, repos)
			})
			if err != nil {
				return err
			}
			if fullName != "" {
				_, err = fmt.Fprintf(opts.stdout, "GitHub is connected, and Lilla Molnet reaches %s\n", fullName)
				return err
			}
			_, err = fmt.Fprintf(opts.stdout, "GitHub is connected. Lilla Molnet reaches %d repositories\n", len(found))
			return err
		},
	}

	cmd.Flags().StringVar(&repoFlag, "repo", "", "the GitHub repository to wait for, as owner/repo. Defaults to the git remote origin")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "only print the link, do not open the browser")
	return cmd
}

// installMessage is the error when the GitHub app does not reach the
// repository and the CLI cannot wait in a terminal: the link to give the user.
func installMessage(url, fullName string) string {
	what := "the repository"
	if fullName != "" {
		what = fullName
	}
	return fmt.Sprintf("none of your GitHub accounts on Lilla Molnet reaches %s. "+
		"Install the Lilla Molnet GitHub app on it in a browser where you are logged in to Lilla Molnet: %s "+
		"The link works for an hour. Then run the command again", what, url)
}

// installGitHubApp is apps create's way past a repository that no GitHub
// account reaches. In a terminal it asks, opens the link and waits for the
// repository. Otherwise, or when the user says no, the error has the link.
func installGitHubApp(cmd *cobra.Command, opts *options, client *api.Client, fullName string, yes, noBrowser bool) (api.Repository, error) {
	install, err := client.GitHubInstallURL(cmd.Context())
	if err != nil {
		// An older platform, or a key without apps:write: the page in the
		// dashboard still works.
		return api.Repository{}, notFoundError{installMessage(appsCreateFallbackURL, fullName)}
	}
	if opts.json || !opts.interactive {
		return api.Repository{}, notFoundError{installMessage(install.URL, fullName)}
	}

	fmt.Fprintf(opts.stderr, "None of your GitHub accounts on Lilla Molnet reaches %s.\n", fullName)
	if !yes && !askYes(opts, "Install the Lilla Molnet GitHub app on it now, in the browser?") {
		return api.Repository{}, notFoundError{installMessage(install.URL, fullName)}
	}

	repos, err := waitForInstall(cmd.Context(), opts, client, install, noBrowser, func(repos []api.Repository) bool {
		return len(matchRepositories(repos, fullName, "")) > 0
	})
	if err != nil {
		return api.Repository{}, err
	}
	return pickRepository(matchRepositories(repos, fullName, ""), fullName)
}

// waitForInstall shows the link, opens it and asks for the repositories until
// done says that the installation has arrived.
func waitForInstall(ctx context.Context, opts *options, client *api.Client, install api.GitHubInstall,
	noBrowser bool, done func([]api.Repository) bool) ([]api.Repository, error) {
	fmt.Fprintf(opts.stderr, "Open %s\n", install.URL)
	fmt.Fprintln(opts.stderr, "Choose the GitHub account and the repositories there. You must be logged in to\n"+
		"Lilla Molnet in that browser, with the same account as here.")
	if !noBrowser {
		if err := openBrowser(install.URL); err == nil {
			fmt.Fprintln(opts.stderr, "The browser should open by itself.")
		}
	}
	fmt.Fprintln(opts.stderr, "Waiting for the installation...")

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	timeout := githubWaitTimeout
	if install.ExpiresIn > 0 {
		timeout = min(timeout, install.ExpiresIn)
	}
	deadline := time.Now().Add(timeout)
	failures := 0

	for time.Now().Before(deadline) {
		sleep(ctx, githubPollPause)
		if ctx.Err() != nil {
			return nil, codeError{exitError, "stopped waiting. Run the command again once the GitHub app is installed"}
		}

		repos, err := client.Repositories(ctx)
		if err != nil {
			failures++
			if !retryable(err) || failures >= maxWaitFailures {
				return nil, err
			}
			continue
		}
		failures = 0
		if done(repos) {
			return repos, nil
		}
	}
	return nil, codeError{exitTimeout, fmt.Sprintf("gave up waiting after %s. "+
		"Run the command again once the GitHub app is installed", timeout)}
}

// newRepository reports whether after has a repository, or an integration,
// that before did not.
func newRepository(before, after []api.Repository) bool {
	seen := make(map[string]bool, len(before))
	for _, r := range before {
		seen[fmt.Sprintf("%d/%s", r.ID, r.IntegrationID)] = true
	}
	for _, r := range after {
		if !seen[fmt.Sprintf("%d/%s", r.ID, r.IntegrationID)] {
			return true
		}
	}
	return false
}

// askYes asks on stderr, with yes as the answer when the user just presses
// enter.
func askYes(opts *options, question string) bool {
	fmt.Fprintf(opts.stderr, "%s [Y/n] ", question)
	answer, err := readLine(opts.stdin)
	if err != nil && answer == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "", "y", "yes":
		return true
	default:
		return false
	}
}

// readLine reads one line, a byte at a time, so that the rest of stdin is
// left for the next question. A bufio.Reader would read ahead and swallow it.
func readLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return string(line), nil
			}
			line = append(line, b[0])
		}
		if err != nil {
			return string(line), err
		}
	}
}
