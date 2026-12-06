package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/lillamolnet/cli/internal/api"
	"github.com/spf13/cobra"
)

// bucketJSON is a bucket in the --json output. It is a stable contract, and
// never has a secret.
type bucketJSON struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	BucketName      string      `json:"bucket_name"`
	Status          string      `json:"status"`
	Region          *string     `json:"region"`
	Endpoint        *string     `json:"endpoint"`
	SizeBytes       int64       `json:"size_bytes"`
	ObjectCount     int64       `json:"object_count"`
	UsageMeasuredAt *time.Time  `json:"usage_measured_at"`
	KeyRotatedAt    *time.Time  `json:"key_rotated_at"`
	OwnKey          *ownKeyJSON `json:"own_key"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

type ownKeyJSON struct {
	AccessKeyID string     `json:"access_key_id"`
	Access      string     `json:"access"`
	CreatedAt   *time.Time `json:"created_at"`
}

// bucketChangeJSON is the --json output of delete and key revoke.
type bucketChangeJSON struct {
	Bucket string `json:"bucket"`
	Result string `json:"result"`
}

// bucketAppJSON is the --json output of connect and disconnect.
type bucketAppJSON struct {
	Bucket      string   `json:"bucket"`
	App         string   `json:"app"`
	Result      string   `json:"result"`
	Keys        []string `json:"keys"`
	TakesEffect string   `json:"takes_effect"`
}

// bucketRotatedJSON is the --json output of rotate-key.
type bucketRotatedJSON struct {
	Bucket string `json:"bucket"`
	Result string `json:"result"`
	// UpdatedApps are the subdomains of the apps that need a deploy.
	UpdatedApps []string `json:"updated_apps"`
	TakesEffect string   `json:"takes_effect"`
}

// newKeyJSON is the --json output of key create, the only one with a secret.
type newKeyJSON struct {
	Bucket          string `json:"bucket"`
	BucketName      string `json:"bucket_name"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Access          string `json:"access"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

const (
	bucketScopes    = "read,storage:write"
	bucketEnvScopes = "read,storage:write,env:write"

	askHelp = "Asks first, unless --yes is given. Without a terminal, --yes is required."

	bucketArgHelp = "<bucket> is the bucket's name, as the first column of lillamolnet buckets shows\n" +
		"it. Its id or its name in S3 works too."
)

// How often create --wait asks for the bucket. A variable, so that tests need
// not wait.
var bucketPollPause = 2 * time.Second

func newBucketsCommand(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use: "buckets",
		Example: "  lillamolnet buckets\n" +
			"  lillamolnet buckets create uploads --wait --yes\n" +
			"  lillamolnet buckets connect uploads my-blog --yes",
		Annotations: map[string]string{scopeAnnotation: "read"},
		Short:       "List, create and delete buckets, and connect them to apps",
		Long: "List your buckets, newest first. A bucket is private S3-compatible storage for\n" +
			"files. An app's own disk is replaced at every deploy, so keep uploads in a\n" +
			"bucket.\n\n" +
			"The size and the number of objects are measured every night.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := opts.client()
			if err != nil {
				return err
			}
			buckets, err := client.Buckets(cmd.Context())
			if err != nil {
				return err
			}

			if opts.json {
				out := make([]bucketJSON, 0, len(buckets))
				for _, b := range buckets {
					out = append(out, toBucketJSON(b))
				}
				return json.NewEncoder(opts.stdout).Encode(out)
			}

			if len(buckets) == 0 {
				_, err := fmt.Fprintln(opts.stdout, "No buckets yet.")
				return err
			}
			w := tabwriter.NewWriter(opts.stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tSTATUS\tSIZE\tOBJECTS\tOWN KEY\tBUCKET NAME")
			for _, b := range buckets {
				fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n",
					b.Name, b.Status, formatBytes(b.SizeBytes), b.ObjectCount, ownKeyLabel(b.OwnKey), b.BucketName)
			}
			return w.Flush()
		},
	}

	cmd.AddCommand(newBucketsCreateCommand(opts), newBucketsDeleteCommand(opts), newBucketsConnectCommand(opts),
		newBucketsDisconnectCommand(opts), newBucketsRotateKeyCommand(opts), newBucketsKeyCommand(opts))
	return cmd
}

func newBucketsCreateCommand(opts *options) *cobra.Command {
	var yes, wait bool
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:         "create <name>",
		Example:     "  lillamolnet buckets create uploads --wait --yes",
		Annotations: map[string]string{scopeAnnotation: bucketScopes},
		Short:       "Create a bucket",
		Long: "Create a private bucket. The name is 3 to 40 lowercase letters, digits and\n" +
			"hyphens. The bucket is ready after a few seconds, and --wait waits for it.\n\n" + askHelp,
		Args: exactlyOne("name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return usageError{errors.New("--timeout must be positive")}
			}
			client, err := opts.client()
			if err != nil {
				return err
			}
			if err := confirm(opts, yes, fmt.Sprintf("Create the bucket %s?", args[0])); err != nil {
				return err
			}

			bucket, err := client.CreateBucket(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			if wait {
				fmt.Fprintf(opts.stderr, "Creating %s\n", bucket.Name)
				bucket, err = waitForBucket(cmd.Context(), client, opts.stderr, bucket, timeout)
				if err != nil {
					return err
				}
			}

			if opts.json {
				if err := json.NewEncoder(opts.stdout).Encode(toBucketJSON(bucket)); err != nil {
					return err
				}
			} else if bucket.Status == api.BucketReady {
				fmt.Fprintf(opts.stdout, "Created %s. Connect it to an app: lillamolnet buckets connect %s <app>\n",
					bucket.Name, bucket.Name)
			} else if bucket.Status == api.BucketCreating {
				fmt.Fprintf(opts.stdout, "%s is being created. See when it is ready: lillamolnet buckets\n", bucket.Name)
			}
			return bucketOutcome(bucket, wait, timeout)
		},
	}

	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the bucket is ready")
	cmd.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "how long --wait waits, such as 5m")
	addYes(cmd, &yes)
	return cmd
}

// waitForBucket asks for the bucket until it is no longer being created, or
// the timeout has passed. It returns the bucket as it was last.
func waitForBucket(ctx context.Context, client *api.Client, progress io.Writer, bucket api.Bucket, timeout time.Duration) (api.Bucket, error) {
	deadline := time.Now().Add(timeout)
	failures := 0

	for bucket.Status == api.BucketCreating && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return bucket, ctx.Err()
		case <-time.After(min(bucketPollPause, time.Until(deadline))):
		}

		latest, err := client.Bucket(ctx, bucket.ID)
		if err != nil {
			failures++
			if !retryable(err) || failures >= maxWaitFailures {
				return bucket, err
			}
			fmt.Fprintf(progress, "Lost contact with the API (%s), trying again\n", err)
			continue
		}
		failures = 0
		bucket = latest
	}
	return bucket, nil
}

// bucketOutcome is the error for a bucket that did not become ready. The
// bucket is already printed.
func bucketOutcome(bucket api.Bucket, waited bool, timeout time.Duration) error {
	switch {
	case bucket.Status == api.BucketError:
		return printedError{codeError{exitError, fmt.Sprintf(
			"%s could not be created. Delete it and try again: lillamolnet buckets delete %s", bucket.Name, bucket.Name)}}
	case waited && bucket.Status == api.BucketCreating:
		return printedError{codeError{exitTimeout, fmt.Sprintf(
			"gave up waiting after %s. %s is still being created", timeout, bucket.Name)}}
	}
	return nil
}

func newBucketsDeleteCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "delete <bucket>",
		Example:     "  lillamolnet buckets delete uploads --yes",
		Annotations: map[string]string{scopeAnnotation: bucketScopes},
		Short:       "Delete a bucket and all of its files",
		Long: "Delete a bucket and all of its files, at once. This cannot be undone, and there\n" +
			"is no backup. A bucket that is connected to an app is not deleted: disconnect it\n" +
			"first.\n\n" + askHelp,
		Args: exactlyOne("bucket"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, bucket, err := bucketFor(cmd, opts, args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Delete %s and all of its files? This cannot be undone.", bucket.Name)
			if err := confirm(opts, yes, question); err != nil {
				return err
			}
			if err := client.DeleteBucket(cmd.Context(), bucket.ID); err != nil {
				return bucketError(err, bucket, "")
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(bucketChangeJSON{Bucket: bucket.Name, Result: "deleting"})
			}
			_, err = fmt.Fprintf(opts.stdout, "Deleting %s and all of its files\n", bucket.Name)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func newBucketsConnectCommand(opts *options) *cobra.Command {
	var yes, overwrite bool

	cmd := &cobra.Command{
		Use: "connect <bucket> <app>",
		Example: "  lillamolnet buckets connect uploads my-blog --yes\n" +
			"  lillamolnet buckets connect uploads my-blog --overwrite --yes",
		Annotations: map[string]string{scopeAnnotation: bucketEnvScopes},
		Short:       "Connect a bucket to an app, by setting the variables S3 clients read",
		Long: "Connect a bucket to an app. The app gets BUCKET_NAME, AWS_ENDPOINT_URL_S3,\n" +
			"AWS_REGION, AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, which most S3 clients\n" +
			"read without any code. It takes effect at the next deploy.\n\n" +
			"When the app already has some of them with other values, nothing is changed, and\n" +
			"the command exits with 12 and names them. --overwrite replaces them, and the old\n" +
			"values are gone. --yes does not.\n\n" + askHelp,
		Args: bucketAndApp,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, bucket, app, err := bucketAndAppFor(cmd, opts, args)
			if err != nil {
				return err
			}

			question := fmt.Sprintf("Connect %s to %s?", bucket.Name, app.Subdomain)
			if overwrite {
				question = fmt.Sprintf("Connect %s to %s, and replace the variables it already has?", bucket.Name, app.Subdomain)
			}
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			keys, err := client.ConnectBucket(cmd.Context(), bucket.ID, app.ID, overwrite)
			if err != nil {
				return bucketError(err, bucket, app.Subdomain)
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(bucketAppJSON{
					Bucket: bucket.Name, App: app.Subdomain, Result: "connected", Keys: keys, TakesEffect: "next_deploy",
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "Connected %s to %s, which got %s.\n"+
				"It takes effect at the next deploy: lillamolnet deploy %s\n",
				bucket.Name, app.Subdomain, strings.Join(keys, ", "), app.Subdomain)
			return err
		},
	}
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "replace variables that the app already has")
	addYes(cmd, &yes)
	return cmd
}

func newBucketsDisconnectCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "disconnect <bucket> <app>",
		Example:     "  lillamolnet buckets disconnect uploads my-blog --yes",
		Annotations: map[string]string{scopeAnnotation: bucketEnvScopes},
		Short:       "Remove a bucket's variables from an app",
		Long: "Remove the variables that connect set from the app. The bucket and its files are\n" +
			"kept. It takes effect at the next deploy.\n\n" + askHelp,
		Args: bucketAndApp,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, bucket, app, err := bucketAndAppFor(cmd, opts, args)
			if err != nil {
				return err
			}
			if err := confirm(opts, yes, fmt.Sprintf("Remove %s's variables from %s?", bucket.Name, app.Subdomain)); err != nil {
				return err
			}

			err = client.DisconnectBucket(cmd.Context(), bucket.ID, app.ID)
			if api.IsStatus(err, http.StatusNotFound) {
				return notFoundError{fmt.Sprintf("%s is not connected to %s", bucket.Name, app.Subdomain)}
			}
			if err != nil {
				return bucketError(err, bucket, app.Subdomain)
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(bucketAppJSON{
					Bucket: bucket.Name, App: app.Subdomain, Result: "disconnected", Keys: []string{}, TakesEffect: "next_deploy",
				})
			}
			_, err = fmt.Fprintf(opts.stdout, "Disconnected %s from %s. It takes effect at the next deploy: lillamolnet deploy %s\n",
				bucket.Name, app.Subdomain, app.Subdomain)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func newBucketsRotateKeyCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "rotate-key <bucket>",
		Example:     "  lillamolnet buckets rotate-key uploads --yes",
		Annotations: map[string]string{scopeAnnotation: bucketEnvScopes},
		Short:       "Replace the key that connected apps use",
		Long: "Replace the key that connected apps use, for example when it may have leaked. The\n" +
			"old key stops working at once, and the apps get the new one at their next deploy.\n" +
			"Until then they cannot reach the bucket. The key itself is never shown.\n\n" +
			"Your own key, from buckets key create, is not affected.\n\n" + askHelp,
		Args: exactlyOne("bucket"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, bucket, err := bucketFor(cmd, opts, args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Rotate the key of %s? Connected apps cannot reach it until they are deployed.", bucket.Name)
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			apps, err := client.RotateBucketKey(cmd.Context(), bucket.ID)
			if err != nil {
				return bucketError(err, bucket, "")
			}

			subdomains := make([]string, 0, len(apps))
			for _, app := range apps {
				subdomains = append(subdomains, app.Subdomain)
			}
			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(bucketRotatedJSON{
					Bucket: bucket.Name, Result: "rotated", UpdatedApps: subdomains, TakesEffect: "next_deploy",
				})
			}

			if len(subdomains) == 0 {
				_, err = fmt.Fprintf(opts.stdout, "Rotated the key of %s. No apps are connected to it.\n", bucket.Name)
				return err
			}
			fmt.Fprintf(opts.stdout, "Rotated the key of %s. The old one no longer works, so deploy now:\n", bucket.Name)
			for _, subdomain := range subdomains {
				fmt.Fprintf(opts.stdout, "  lillamolnet deploy %s\n", subdomain)
			}
			return nil
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func newBucketsKeyCommand(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "key",
		Short: "Create and revoke a key of your own, for rclone and other S3 tools",
		Long: "A key of your own reaches a bucket's files outside your apps, with rclone or\n" +
			"another S3 tool. It only works for that bucket, and a bucket has at most one.\n" +
			"Creating or revoking it does not affect your apps.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError{fmt.Errorf("unknown command %q for %s", args[0], cmd.CommandPath())}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return usageError{fmt.Errorf("%s needs create or revoke", cmd.CommandPath())}
		},
	}
	cmd.AddCommand(newBucketsKeyCreateCommand(opts), newBucketsKeyRevokeCommand(opts))
	return cmd
}

func newBucketsKeyCreateCommand(opts *options) *cobra.Command {
	var yes, write, rclone bool

	cmd := &cobra.Command{
		Use: "create <bucket>",
		Example: "  lillamolnet buckets key create uploads\n" +
			"  lillamolnet buckets key create uploads --rclone --yes >> ~/.config/rclone/rclone.conf",
		Annotations: map[string]string{scopeAnnotation: bucketScopes},
		Short:       "Create a key of your own to a bucket",
		Long: "Create a key of your own to a bucket. It can list and read the files, and with\n" +
			"--write also change and delete them.\n\n" +
			"The secret is printed once, on stdout, and cannot be shown again. With --rclone,\n" +
			"stdout is a section for rclone.conf, so that the secret can go straight to the\n" +
			"file without being shown:\n\n" +
			"  lillamolnet buckets key create uploads --rclone --yes >> ~/.config/rclone/rclone.conf\n\n" + askHelp,
		Args: exactlyOne("bucket"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if rclone && opts.json {
				return usageError{errors.New("give --rclone or --json, not both")}
			}
			client, bucket, err := bucketFor(cmd, opts, args[0])
			if err != nil {
				return err
			}

			access, may := api.AccessRead, "read"
			if write {
				access, may = api.AccessReadWrite, "read, change and delete"
			}
			question := fmt.Sprintf("Create a key that can %s the files in %s?", may, bucket.Name)
			if err := confirm(opts, yes, question); err != nil {
				return err
			}

			created, secret, err := client.CreateOwnKey(cmd.Context(), bucket.ID, access)
			if err != nil {
				return bucketError(err, bucket, "")
			}
			bucket = created
			if bucket.OwnKey == nil || secret == "" {
				return errors.New("unexpected response from the API: no key")
			}

			switch {
			case opts.json:
				return json.NewEncoder(opts.stdout).Encode(newKeyJSON{
					Bucket: bucket.Name, BucketName: bucket.BucketName, Endpoint: bucket.Endpoint, Region: bucket.Region,
					Access: bucket.OwnKey.Access, AccessKeyID: bucket.OwnKey.ID, SecretAccessKey: secret,
				})
			case rclone:
				remote := "lillamolnet-" + bucket.Name
				// no_check_bucket: the key may not create buckets, which rclone
				// otherwise tries before an upload.
				if _, err := fmt.Fprintf(opts.stdout, "\n[%s]\ntype = s3\nprovider = Scaleway\naccess_key_id = %s\n"+
					"secret_access_key = %s\nregion = %s\nendpoint = %s\nno_check_bucket = true\n",
					remote, bucket.OwnKey.ID, secret, bucket.Region, bucket.Endpoint); err != nil {
					return err
				}
				fmt.Fprintf(opts.stderr, "Download all files with: rclone copy %s:%s ./%s\n", remote, bucket.BucketName, bucket.Name)
				return nil
			default:
				w := tabwriter.NewWriter(opts.stdout, 0, 0, 2, ' ', 0)
				fmt.Fprintf(w, "Access key:\t%s\n", bucket.OwnKey.ID)
				fmt.Fprintf(w, "Secret key:\t%s\n", secret)
				fmt.Fprintf(w, "Bucket:\t%s\n", bucket.BucketName)
				fmt.Fprintf(w, "Endpoint:\t%s\n", bucket.Endpoint)
				fmt.Fprintf(w, "Region:\t%s\n", bucket.Region)
				fmt.Fprintf(w, "Access:\t%s\n", accessLabel(bucket.OwnKey.Access))
				if err := w.Flush(); err != nil {
					return err
				}
				fmt.Fprintln(opts.stderr, "Save the secret key now. It cannot be shown again.")
				return nil
			}
		},
	}
	cmd.Flags().BoolVar(&write, "write", false, "let the key change and delete files too")
	cmd.Flags().BoolVar(&rclone, "rclone", false, "print a section for rclone.conf")
	addYes(cmd, &yes)
	return cmd
}

func newBucketsKeyRevokeCommand(opts *options) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:         "revoke <bucket>",
		Example:     "  lillamolnet buckets key revoke uploads --yes",
		Annotations: map[string]string{scopeAnnotation: bucketScopes},
		Short:       "Revoke your own key to a bucket",
		Long:        "Revoke your own key to a bucket. It stops working at once. Connected apps are\nnot affected.\n\n" + askHelp,
		Args:        exactlyOne("bucket"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, bucket, err := bucketFor(cmd, opts, args[0])
			if err != nil {
				return err
			}
			if bucket.OwnKey == nil {
				return notFoundError{fmt.Sprintf("%s has no key of your own", bucket.Name)}
			}
			if err := confirm(opts, yes, fmt.Sprintf("Revoke your own key to %s?", bucket.Name)); err != nil {
				return err
			}
			if err := client.RevokeOwnKey(cmd.Context(), bucket.ID); err != nil {
				return bucketError(err, bucket, "")
			}

			if opts.json {
				return json.NewEncoder(opts.stdout).Encode(bucketChangeJSON{Bucket: bucket.Name, Result: "revoked"})
			}
			_, err = fmt.Fprintf(opts.stdout, "Revoked your own key to %s. Connected apps are not affected.\n", bucket.Name)
			return err
		},
	}
	addYes(cmd, &yes)
	return cmd
}

func addYes(cmd *cobra.Command, yes *bool) {
	cmd.Flags().BoolVarP(yes, "yes", "y", false, "do not ask first")
}

func bucketAndApp(cmd *cobra.Command, args []string) error {
	if len(args) != 2 {
		return usageError{fmt.Errorf("%s needs a bucket and an app, got %d arguments", cmd.CommandPath(), len(args))}
	}
	return nil
}

func bucketFor(cmd *cobra.Command, opts *options, ref string) (*api.Client, api.Bucket, error) {
	client, err := opts.client()
	if err != nil {
		return nil, api.Bucket{}, err
	}
	bucket, err := resolveBucket(cmd.Context(), client, ref)
	return client, bucket, err
}

func bucketAndAppFor(cmd *cobra.Command, opts *options, args []string) (*api.Client, api.Bucket, api.App, error) {
	client, bucket, err := bucketFor(cmd, opts, args[0])
	if err != nil {
		return nil, api.Bucket{}, api.App{}, err
	}
	app, err := resolveApp(cmd.Context(), client, args[1])
	return client, bucket, app, err
}

// resolveBucket finds a bucket by name, id or its name in S3. An account
// never has two with the same name.
func resolveBucket(ctx context.Context, client *api.Client, ref string) (api.Bucket, error) {
	buckets, err := client.Buckets(ctx)
	if err != nil {
		return api.Bucket{}, err
	}
	for _, b := range buckets {
		if b.Name == ref {
			return b, nil
		}
	}
	for _, b := range buckets {
		if b.ID == ref || b.BucketName == ref {
			return b, nil
		}
	}
	return api.Bucket{}, notFoundError{fmt.Sprintf("no bucket %q. Run 'lillamolnet buckets' to list your buckets", ref)}
}

// bucketError explains why the API refused a change, and what to do.
func bucketError(err error, bucket api.Bucket, app string) error {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
		return err
	}

	switch apiErr.Code {
	case "env_vars_exist":
		return codeError{exitConflict, fmt.Sprintf("%s already has %s, with other values. Nothing was changed. "+
			"Replace them with --overwrite", app, strings.Join(metaStrings(apiErr.Meta["keys"], ""), ", "))}
	case "bucket_connected":
		apps := metaStrings(apiErr.Meta["apps"], "subdomain")
		msg := fmt.Sprintf("%s is connected to %s, so it was not deleted", bucket.Name, strings.Join(apps, ", "))
		if len(apps) > 0 {
			msg += fmt.Sprintf(". Disconnect it first: lillamolnet buckets disconnect %s %s", bucket.Name, apps[0])
		}
		return codeError{exitConflict, msg}
	case "bucket_not_ready":
		return codeError{exitConflict, fmt.Sprintf("%s is not ready. See its status: lillamolnet buckets", bucket.Name)}
	case "own_key_exists":
		return codeError{exitConflict, fmt.Sprintf("%s already has a key of your own. Revoke it first: "+
			"lillamolnet buckets key revoke %s", bucket.Name, bucket.Name)}
	}
	return codeError{exitConflict, err.Error()}
}

// metaStrings reads a list of strings from an error's meta, or with a field,
// a list of objects with it.
func metaStrings(value any, field string) []string {
	items, _ := value.([]any)
	var out []string
	for _, item := range items {
		if field != "" {
			object, _ := item.(map[string]any)
			item = object[field]
		}
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func toBucketJSON(b api.Bucket) bucketJSON {
	out := bucketJSON{
		ID: b.ID, Name: b.Name, BucketName: b.BucketName, Status: b.Status,
		Region: optional(b.Region), Endpoint: optional(b.Endpoint),
		SizeBytes: b.SizeBytes, ObjectCount: b.ObjectCount, UsageMeasuredAt: b.UsageMeasuredAt,
		KeyRotatedAt: b.KeyRotatedAt, CreatedAt: b.InsertedAt, UpdatedAt: b.UpdatedAt,
	}
	if b.OwnKey != nil {
		out.OwnKey = &ownKeyJSON{AccessKeyID: b.OwnKey.ID, Access: b.OwnKey.Access, CreatedAt: b.OwnKey.CreatedAt}
	}
	return out
}

func ownKeyLabel(key *api.OwnKey) string {
	if key == nil {
		return "-"
	}
	return accessLabel(key.Access)
}

func accessLabel(access string) string {
	switch access {
	case api.AccessRead:
		return "read only"
	case api.AccessReadWrite:
		return "read and write"
	default:
		return access
	}
}

func formatBytes(n int64) string {
	units := []string{"KB", "MB", "GB", "TB"}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	unit := ""
	for _, u := range units {
		value, unit = value/1024, u
		if value < 1024 {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", value, unit)
}

// explainBucketArg says what <bucket> is, for every command that takes one.
func explainBucketArg(cmd *cobra.Command) {
	if strings.Contains(cmd.Use, "<bucket>") {
		cmd.Long += "\n\n" + bucketArgHelp
	}
	for _, sub := range cmd.Commands() {
		explainBucketArg(sub)
	}
}
