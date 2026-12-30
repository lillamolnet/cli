package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// databaseJSON is a database in the --json output. It is a stable contract.
// The password is only in newDatabaseJSON.
type databaseJSON struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Status            string     `json:"status"`
	Host              string     `json:"host"`
	Port              int        `json:"port"`
	Username          string     `json:"username"`
	SSLMode           string     `json:"sslmode"`
	SizeBytes         *int64     `json:"size_bytes"`
	SizeMeasuredAt    *time.Time `json:"size_measured_at"`
	StorageLimitMB    int64      `json:"storage_limit_mb"`
	PasswordRotatedAt *time.Time `json:"password_rotated_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// newDatabaseJSON is the --json output of create and rotate-password, the
// only ones with the password.
type newDatabaseJSON struct {
	databaseJSON
	Password      string `json:"password"`
	ConnectionURI string `json:"connection_uri"`
	// UpdatedApps is only in rotate-password's output: the connected apps
	// that got the new URL, by subdomain.
	UpdatedApps *[]string `json:"updated_apps,omitempty"`
}

// databaseChangeJSON is the --json output of delete.
type databaseChangeJSON struct {
	Database string `json:"database"`
	Result   string `json:"result"`
}

// databaseAppJSON is the --json output of connect, disconnect and create
// with --connect.
type databaseAppJSON struct {
	Database    string   `json:"database"`
	App         string   `json:"app"`
	Result      string   `json:"result"`
	Keys        []string `json:"keys"`
	TakesEffect string   `json:"takes_effect"`
}

const (
	databaseScopes    = "read,databases:write"
	databaseEnvScopes = "read,databases:write,env:write"

	// The prefix the platform gives every database name.
	databaseNamePrefix = "sp_p_"

	databaseArgHelp = "<database> is the database's name, as the first column of lillamolnet databases\n" +
		"shows it, or the name you gave create, such as storage-example for\n" +
		"sp_p_storage_example. Its id works too."

	secretOnStdout = "The connection URL is printed once, on stdout, and cannot be shown again. Pipe\n" +
		"it to an app so that it stays out of your terminal and your shell's history:"
)

func newDatabasesCommand(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use: "databases",
		Example: "  lillamolnet databases\n" +
			"  lillamolnet databases create images --connect my-blog --yes",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "List, create and delete Postgres databases",
		Long: "List your Postgres databases, newest first. The platform chooses the server, and\n" +
			"apps reach it over a private network, with TLS.\n\n" +
			"The size is measured every night. A database that reaches its limit can no\n" +
			"longer grow.\n\n" +
			"The password is printed once, by create and rotate-password, and never again.\n" +
			"After that it is only in the variables of the apps the database is connected\n" +
			"to, such as DATABASE_URL: the app reads it when it runs, but lillamolnet env\n" +
			"never shows the value. databases connect gives one more app the password, and\n" +
			"rotate-password gives the database a new one.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := opts.client()
			if err != nil {
				return err
			}
			databases, err := client.Databases(cmd.Context())
			if err != nil {
				return err
			}

			if opts.json {
				out := make([]databaseJSON, 0, len(databases))
				for _, db := range databases {
					out = append(out, toDatabaseJSON(db))
				}
				return json.NewEncoder(opts.stdout).Encode(out)
			}

			if len(databases) == 0 {
				_, err := fmt.Fprintln(opts.stdout, "No databases yet. Create one: lillamolnet databases create <name>")
				return err
			}
			w := tabwriter.NewWriter(opts.stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tSTATUS\tSIZE\tLIMIT\tUSER\tHOST")
			for _, db := range databases {
				size := "-"
				if db.SizeBytes != nil {
					size = formatBytes(*db.SizeBytes)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s:%d\n",
					db.Name, db.Status, size, formatBytes(db.StorageLimitMB<<20), db.Username, db.Host, db.Port)
			}
			return w.Flush()
		},
	}

	cmd.AddCommand(newDatabasesCreateCommand(opts), newDatabasesDeleteCommand(opts),
		newDatabasesConnectCommand(opts), newDatabasesDisconnectCommand(opts),
		newDatabasesRotatePasswordCommand(opts))
	return cmd
}

func newDatabasesCreateCommand(opts *options) *cobra.Command {
	var yes bool
	var connectApp string
	var connect api.ConnectOptions

	cmd := &cobra.Command{
		Use: "create [name]",
		Example: "  lillamolnet databases create images --connect my-blog --yes\n" +
			"  lillamolnet databases create images --yes --json",
		Annotations: map[string]string{scopeAnnotation: databaseScopes},
		Short:       "Create a Postgres database",
		Long: "Create a Postgres database. The name gets the prefix sp_p_, in lowercase letters,\n" +
			"digits and underscores, and without a name it is random. It takes a few seconds.\n\n" +
			"--connect gives an app DATABASE_URL, as databases connect does, and the URL is\n" +
			"not printed. --as and --pg-vars work as for databases connect. It needs the\n" +
			"env:write scope too. When the app already has one of the variables for\n" +
			"something else, the database is created but not connected, and the command\n" +
			"exits with 12.\n\n" +
			"Without --connect, " + lowerFirst(secretOnStdout) + "\n\n" +
			"  lillamolnet databases create images --yes | lillamolnet env set my-blog DATABASE_URL --yes\n\n" +
			"The URL ends in ?sslmode=require, with a certificate from Let's Encrypt. Ecto\n" +
			"ignores sslmode and needs ssl=true added to the URL: lillamolnet help agents\n" +
			"shows how, without changing the code.\n\n" + askHelp,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageError{fmt.Errorf("%s takes at most one name, got %d arguments", cmd.CommandPath(), len(args))}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			client, err := opts.client()
			if err != nil {
				return err
			}
			var app api.App
			if connectApp != "" {
				if app, err = resolveApp(cmd.Context(), client, connectApp); err != nil {
					return err
				}
			}
			question := "Create a database?"
			if name != "" {
				question = fmt.Sprintf("Create the database %s?", name)
			}
			if connectApp != "" {
				question = strings.TrimSuffix(question, "?") + fmt.Sprintf(", and connect it to %s?", app.Subdomain)
			}
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			fmt.Fprintln(opts.stderr, "Creating the database")
			db, secret, err := client.CreateDatabase(cmd.Context(), name)
			if err != nil {
				return databaseError(err, "", "")
			}
			if connectApp == "" {
				return printSecret(opts, db, secret, fmt.Sprintf("Created %s.", db.Name))
			}

			fmt.Fprintf(opts.stderr, "Created %s.\n", db.Name)
			keys, err := client.ConnectDatabase(cmd.Context(), db.ID, app.ID, connect)
			if err != nil {
				return databaseError(err, db.Name, app.Subdomain)
			}
			return printConnected(opts, db, app, keys)
		},
	}
	cmd.Flags().StringVar(&connectApp, "connect", "", "give this app DATABASE_URL")
	addConnectFlags(cmd, &connect)
	addYes(cmd, &yes)
	return cmd
}

func addConnectFlags(cmd *cobra.Command, connect *api.ConnectOptions) {
	cmd.Flags().StringVar(&connect.EnvKey, "as", "", "the variable's name, instead of DATABASE_URL")
	cmd.Flags().BoolVar(&connect.PGVars, "pg-vars", false,
		"also set PGHOST, PGPORT, PGUSER, PGPASSWORD, PGDATABASE and PGSSLMODE")
}

func newDatabasesConnectCommand(opts *options) *cobra.Command {
	var yes bool
	var connect api.ConnectOptions

	cmd := &cobra.Command{
		Use: "connect <database> <app>",
		Example: "  lillamolnet databases connect sp_p_images my-blog --yes\n" +
			"  lillamolnet databases connect sp_p_images my-blog --as DB_URL --yes\n" +
			"  lillamolnet databases connect sp_p_images my-blog --pg-vars --yes",
		Annotations: map[string]string{scopeAnnotation: databaseEnvScopes},
		Short:       "Connect a database to an app, by setting DATABASE_URL",
		Long: "Connect a database to an app. The app gets the connection URL as a secret, in\n" +
			"DATABASE_URL, and the URL is never printed. It takes effect at the next deploy.\n" +
			"A new password from rotate-password reaches every connected app by itself.\n\n" +
			"Read the app's code for the name it uses. --as names the variable, for example\n" +
			"DB_URL for Laravel. --pg-vars also sets PGHOST, PGPORT, PGUSER, PGPASSWORD,\n" +
			"PGDATABASE and PGSSLMODE, which psql, psycopg, Node's pg and other libpq\n" +
			"clients read without any code. The URL starts with postgresql://.\n\n" +
			"When the app already has one of the variables for something else, nothing is\n" +
			"changed, and the command exits with 12. --overwrite replaces them, and the old\n" +
			"values are gone. --yes does not. Variables for the same database get the\n" +
			"current values, and a URL keeps parameters of its own, such as ssl=true.\n\n" +
			"A database created before 2026-12-17 has no stored password, and exits with 12:\n" +
			"give it one with rotate-password first.\n\n" + askHelp,
		Args: databaseAndApp,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, db, app, err := databaseAndAppFor(cmd, opts, args)
			if err != nil {
				return err
			}

			question := fmt.Sprintf("Connect %s to %s?", db.Name, app.Subdomain)
			if connect.Overwrite {
				question = fmt.Sprintf("Connect %s to %s, and replace variables it already has?", db.Name, app.Subdomain)
			}
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			keys, err := client.ConnectDatabase(cmd.Context(), db.ID, app.ID, connect)
			if err != nil {
				return databaseError(err, db.Name, app.Subdomain)
			}
			return printConnected(opts, db, app, keys)
		},
	}
	cmd.Flags().BoolVar(&connect.Overwrite, "overwrite", false, "replace variables that the app has for something else")
	addConnectFlags(cmd, &connect)
	addYes(cmd, &yes)
	return cmd
}

func newDatabasesDisconnectCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "disconnect <database> <app>",
		Example:     "  lillamolnet databases disconnect sp_p_images my-blog --yes",
		Annotations: map[string]string{scopeAnnotation: databaseEnvScopes},
		Short:       "Remove a database's variables from an app",
		Long: "Remove the database's variables from a connected app: the URLs with its user,\n" +
			"under any name, and the PG variables. The database and its data are kept. It\n" +
			"takes effect at the next deploy.\n\n" + askHelp,
		Args: databaseAndApp,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, db, app, err := databaseAndAppFor(cmd, opts, args)
			if err != nil {
				return err
			}
			if err := confirm(opts, yes, fmt.Sprintf("Remove the variables for %s from %s?", db.Name, app.Subdomain)); err != nil {
				return err
			}

			err = client.DisconnectDatabase(cmd.Context(), db.ID, app.ID)
			if api.IsStatus(err, http.StatusNotFound) {
				return notFoundError{fmt.Sprintf("%s is not connected to %s", db.Name, app.Subdomain)}
			}
			if err != nil {
				return databaseError(err, db.Name, app.Subdomain)
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(databaseAppJSON{
					Database: db.Name, App: app.Subdomain, Result: "disconnected", Keys: []string{}, TakesEffect: "next_deploy",
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "Disconnected %s from %s. It takes effect at the next deploy: lillamolnet deploy %s\n",
				db.Name, app.Subdomain, app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func printConnected(opts *options, db api.Database, app api.App, keys []string) error {
	if opts.json {
		return json.NewEncoder(opts.stdout).Encode(databaseAppJSON{
			Database: db.Name, App: app.Subdomain, Result: "connected", Keys: keys, TakesEffect: "next_deploy",
		})
	}
	_, err := fmt.Fprintf(opts.stdout, "Connected %s to %s, which got %s.\n"+
		"It takes effect at the next deploy: lillamolnet deploy %s\n",
		db.Name, app.Subdomain, strings.Join(keys, ", "), app.Subdomain)
	return err
}

func databaseAndApp(cmd *cobra.Command, args []string) error {
	if len(args) != 2 {
		return usageError{fmt.Errorf("%s needs a database and an app, got %d arguments", cmd.CommandPath(), len(args))}
	}
	return nil
}

func databaseAndAppFor(cmd *cobra.Command, opts *options, args []string) (*api.Client, api.Database, api.App, error) {
	client, db, err := databaseFor(cmd, opts, args[0])
	if err != nil {
		return nil, api.Database{}, api.App{}, err
	}
	app, err := resolveApp(cmd.Context(), client, args[1])
	return client, db, app, err
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func newDatabasesDeleteCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "delete <database>",
		Example:     "  lillamolnet databases delete sp_p_images --yes",
		Annotations: map[string]string{scopeAnnotation: databaseScopes},
		Short:       "Delete a database and everything in it",
		Long: "Delete a database and everything in it, at once. This cannot be undone, and\n" +
			"there is no backup to restore from. Apps that use it stop working.\n\n" + askHelp,
		Args: exactlyOne("database"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, db, err := databaseFor(cmd, opts, args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Delete %s and everything in it? This cannot be undone.", db.Name)
			if err := confirm(opts, yes, question); err != nil {
				return err
			}
			if err := client.DeleteDatabase(cmd.Context(), db.ID); err != nil {
				return databaseError(err, db.Name, "")
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(databaseChangeJSON{Database: db.Name, Result: "deleted"})
			}
			_, err = fmt.Fprintf(opts.stdout, "Deleted %s\n", db.Name)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func newDatabasesRotatePasswordCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "rotate-password <database>",
		Example:     "  lillamolnet databases rotate-password sp_p_images --yes > /dev/null",
		Annotations: map[string]string{scopeAnnotation: databaseScopes},
		Short:       "Give a database a new password",
		Long: "Give a database a new password. The old one stops working at once. Connected\n" +
			"apps, those whose DATABASE_URL has the database's user, get the new URL, with\n" +
			"parameters of their own such as ssl=true kept. They are named on stderr, and\n" +
			"need a deploy. With connected apps, the env:write scope is needed too.\n\n" +
			secretOnStdout + "\n\n" +
			"  lillamolnet databases rotate-password sp_p_images --yes > /dev/null\n\n" +
			"The new URL has the server's name, also for a database created before\n" +
			"2026-12-17 with an IP address, and the password is stored, so that apps can\n" +
			"be connected with databases connect.\n\n" +
			askHelp,
		Args: exactlyOne("database"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, db, err := databaseFor(cmd, opts, args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Give %s a new password? Connected apps get it, and stop working until they are deployed.", db.Name)
			if err := confirm(opts, yes, question); err != nil {
				return err
			}
			name := db.Name
			db, secret, err := client.RotateDatabasePassword(cmd.Context(), db.ID)
			if err != nil {
				return databaseError(err, name, "")
			}
			apps := make([]string, 0, len(secret.UpdatedApps))
			for _, a := range secret.UpdatedApps {
				apps = append(apps, a.Subdomain)
			}
			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(newDatabaseJSON{
					databaseJSON: toDatabaseJSON(db), Password: secret.Password, ConnectionURI: secret.ConnectionURI,
					UpdatedApps: &apps,
				})
			}
			done := fmt.Sprintf("%s has a new password. No apps are connected to it.", db.Name)
			if len(apps) > 0 {
				done = fmt.Sprintf("%s has a new password, and %s got the new URL. Deploy them: lillamolnet deploy %s.",
					db.Name, strings.Join(apps, ", "), apps[0])
			}
			return printSecret(opts, db, secret, done)
		},
	}
	addYes(cmd, &yes)
	return cmd
}

// printSecret prints the connection URL alone on stdout, or with --json the
// database with the password, and the rest on stderr.
func printSecret(opts *options, db api.Database, secret api.DatabaseSecret, done string) error {
	if opts.json {
		return json.NewEncoder(opts.stdout).Encode(newDatabaseJSON{
			databaseJSON: toDatabaseJSON(db), Password: secret.Password, ConnectionURI: secret.ConnectionURI,
		})
	}
	fmt.Fprintf(opts.stderr, "%s The connection URL is on stdout, and cannot be shown again.\n", done)
	_, err := fmt.Fprintln(opts.stdout, secret.ConnectionURI)
	return err
}

func databaseFor(cmd *cobra.Command, opts *options, ref string) (*api.Client, api.Database, error) {
	client, err := opts.client()
	if err != nil {
		return nil, api.Database{}, err
	}
	db, err := resolveDatabase(cmd.Context(), client, ref)
	return client, db, err
}

// resolveDatabase finds a database by its name, its name without sp_p_, or
// its id.
func resolveDatabase(ctx context.Context, client *api.Client, ref string) (api.Database, error) {
	databases, err := client.Databases(ctx)
	if err != nil {
		return api.Database{}, err
	}
	for _, want := range []string{ref, databaseNamePrefix + ref, databaseNamePrefix + databaseName(ref)} {
		for _, db := range databases {
			if db.Name == want {
				return db, nil
			}
		}
	}
	for _, db := range databases {
		if db.ID == ref {
			return db, nil
		}
	}
	return api.Database{}, notFoundError{fmt.Sprintf("no database %q. Run 'lillamolnet databases' to list your databases", ref)}
}

var notIdentifier = regexp.MustCompile(`[^a-z0-9_]+`)

// databaseName is the name as the platform makes it from what create was
// given: lowercase, and runs of other characters than a-z, 0-9 and _ as one
// _. storage-example becomes sp_p_storage_example.
func databaseName(name string) string {
	name = notIdentifier.ReplaceAllString(strings.ToLower(name), "_")
	name = strings.Trim(name, "_")
	if len(name) > 40 {
		name = name[:40]
	}
	return name
}

// databaseError explains why the API refused a change, and what to do. db and
// app name what the command was about, when it is known.
func databaseError(err error, db, app string) error {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	switch {
	case apiErr.Code == "database_limit_reached":
		return codeError{exitConflict, apiErr.Detail + ": lillamolnet databases delete <database>"}
	case apiErr.Code == "env_vars_exist":
		return codeError{exitConflict, fmt.Sprintf("%s already has %s, for something else. "+
			"Nothing was changed. Replace them with --overwrite, or choose another name with --as",
			app, strings.Join(metaStrings(apiErr.Meta["keys"], ""), ", "))}
	case apiErr.Code == "no_password":
		return codeError{exitConflict, fmt.Sprintf("the platform has no password stored for %s. "+
			"Give it a new one, then connect it: lillamolnet databases rotate-password %s", db, db)}
	case apiErr.Code == "database_not_ready":
		return codeError{exitConflict, fmt.Sprintf("%s is not ready. See its status: lillamolnet databases", db)}
	case apiErr.Status == http.StatusUnprocessableEntity:
		return usageError{errors.New(strings.TrimSpace(apiErr.Detail))}
	}
	return err
}

func toDatabaseJSON(db api.Database) databaseJSON {
	return databaseJSON{
		ID: db.ID, Name: db.Name, Status: db.Status, Host: db.Host, Port: db.Port,
		Username: db.Username, SSLMode: db.SSLMode, SizeBytes: db.SizeBytes,
		SizeMeasuredAt: db.SizeMeasuredAt, StorageLimitMB: db.StorageLimitMB,
		PasswordRotatedAt: db.RotatedAt, CreatedAt: db.InsertedAt, UpdatedAt: db.UpdatedAt,
	}
}

// explainDatabaseArg says what <database> is, for every command that takes one.
func explainDatabaseArg(cmd *cobra.Command) {
	if strings.Contains(cmd.Use, "<database>") {
		cmd.Long += "\n\n" + databaseArgHelp
	}
	for _, sub := range cmd.Commands() {
		explainDatabaseArg(sub)
	}
}
