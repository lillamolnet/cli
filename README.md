# lillamolnet

The command line interface for [Lilla Molnet](https://lillamolnet.se). It works
for people and for coding agents: every command has `--json` output and exit
codes that mean something.

> Early development. The commands below are what exists today.

## Install

On macOS, with [Homebrew](https://brew.sh):

```sh
brew install --cask lillamolnet/tap/lillamolnet
```

This installs `lillamolnet` and the short alias `lm`.

On Linux and Windows, download the archive for your system from
[the releases](https://github.com/lillamolnet/cli/releases), unpack it and put
`lillamolnet` (or `lillamolnet.exe`) on your `PATH`. `checksums.txt` has the
SHA-256 of every archive.

With Go 1.25 or newer:

```sh
go install github.com/lillamolnet/cli/cmd/lillamolnet@latest
```

The binaries are not signed yet. The Homebrew cask removes the macOS quarantine
flag, so that macOS runs the binary. If you download the macOS archive by hand,
run `xattr -d com.apple.quarantine lillamolnet` once.

## Commands

`<app>` is the app's subdomain, as the first column of `lillamolnet apps` shows
it: `my-blog` for `https://my-blog.lillamolnet.se`. Its id or name works too.
`lillamolnet <command> --help` shows examples.

| Command | What it does |
|---|---|
| `lillamolnet version` | Prints the version. `lillamolnet --version` does the same |
| `lillamolnet login` | Logs in through the browser and saves an API key |
| `lillamolnet logout` | Revokes the saved key and removes it |
| `lillamolnet whoami` | Shows the user and the API key in use, with its scopes and expiry |
| `lillamolnet apps` | Lists your apps, newest first |
| `lillamolnet apps create` | Creates an app from the GitHub repository you are in, or the one in `--repo owner/repo`. The platform chooses the servers. `--name` and `--subdomain` default to the repository's name, and `--auto-deploy` deploys every push to the default branch, or to `--auto-deploy=<branch>`. When Lilla Molnet cannot read the repository through GitHub, it opens a link where you connect GitHub and choose the repository, and waits. The app is not deployed |
| `lillamolnet apps set <app>` | Changes an app's port (`--port`), health check (`--health-check`, `--health-check-path`, `--health-check-port`), name, description or auto deploy (`--auto-deploy[=branch]`, with an equals sign, and `--no-auto-deploy`). Only the flags you give change. Takes effect at the next deploy. It does not ask first, and takes `--yes` without effect. `apps create` takes the same flags for the port and the health check |
| `lillamolnet apps delete <app>` | Deletes an app. Its containers, environment variables, domains and TCP ports are removed, and the subdomain is free. This cannot be undone. Databases and buckets are kept |
| `lillamolnet status <app>` | Shows an app with its port and health check, how its container is doing right now (running, restarts since the deploy, out of memory, and memory, CPU and processes against its limits), its latest build and latest deploy, and whether the latest commit on its branch runs. `<app>` is the subdomain, id or name |
| `lillamolnet check [<app>]` | Checks that the repository in the current directory can be deployed, without deploying it. Without `<app>`, the app is found from the git remote. `--build` also builds and runs the image with Docker, and `--env-file` gives it env variables |
| `lillamolnet builds <app>` | Lists an app's builds, newest first. `--limit` sets how many, at most 100 |
| `lillamolnet builds retry <build>` | Sends a build again that never reached the build server, like the Try again button. Only such a build can be: its error starts with `not_sent`. `--wait` as for `deploy` |
| `lillamolnet build-logs <build>` | Prints a build's log. `<build>` is a build id, from `builds` or `status` |
| `lillamolnet deploy <app> [--wait]` | Builds and deploys an app, like the Deploy button. `--wait` follows it to the end, for at most `--timeout` (default 30m). `--branch` builds another branch. Without it, the auto deploy branch is built when auto deploy is on, and otherwise the default branch |
| `lillamolnet deploys <app>` | Lists an app's deploys, newest first, with their commit, and which ones `rollback` can go back to. `--limit` sets how many, at most 100 |
| `lillamolnet rollback <app> [<deploy>]` | Rolls an app back to the image of an earlier deploy, without building it again. Without `<deploy>`, the newest earlier deploy that can be rolled back to. The platform keeps a few earlier builds. `--wait` follows it to the end, as for `deploy` |
| `lillamolnet logs <app>` | Prints an app's logs, oldest first. `--since` (default 1h, at most 168h), `--limit` (default 200, at most 1000), `--grep` and `--follow`. `--limit` keeps the newest lines, and `--grep` is case-sensitive and applied before it |
| `lillamolnet env <app>` | Lists an app's environment variables by key. The values are never shown |
| `lillamolnet env set <app> KEY=VALUE` | Sets a variable, or rotates a secret one. The value can also come on stdin. Takes effect at the next deploy |
| `lillamolnet env unset <app> KEY` | Removes a variable. Takes effect at the next deploy |
| `lillamolnet domains <app>` | Lists an app's custom domains, whether each is verified, whether it points to the app in DNS (`dns_status`: ok, missing, wrong or unknown), with the record that is missing, and whether it has a valid certificate (`certificate`: valid, pending or unreachable). A domain that points to the app without a certificate needs another deploy |
| `lillamolnet domains add <app> <domain>` | Adds a custom domain, and prints the TXT record that verifies it. The domain is served once it is verified and the app has been deployed |
| `lillamolnet domains check <app> <domain>` | Looks for the TXT record now, like the Check now button, and then checks that the domain points to the app with a CNAME record. Exits 0 when both are in place, and then it is time to deploy. `--wait` looks again every 30 seconds, for at most `--timeout` (default 30m) |
| `lillamolnet domains remove <app> <domain>` | Removes a custom domain. It stops being served at the next deploy |
| `lillamolnet ports <app>` | Lists an app's public TCP ports, for traffic that is not HTTP, with the address clients connect to |
| `lillamolnet ports add <app> <container-port>` | Opens a public TCP port to a port in the app's container. The platform chooses the public port. Takes effect at the next deploy |
| `lillamolnet ports remove <app> <public-port>` | Closes a public TCP port. Takes effect at the next deploy |
| `lillamolnet databases` | Lists your Postgres databases, newest first, with their size and limit |
| `lillamolnet databases create [name]` | Creates a Postgres database on a server the platform chooses, and prints the connection URL once, alone on stdout, so that it can be piped to `env set`. `--connect <app>` gives the app `DATABASE_URL` instead, and prints no URL |
| `lillamolnet databases connect <database> <app>` | Gives the app the connection URL as a secret, in `DATABASE_URL` or the name `--as` gives, without printing it. `--pg-vars` also sets `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE` and `PGSSLMODE`. It does not replace variables the app has for something else unless `--overwrite` is given |
| `lillamolnet databases disconnect <database> <app>` | Removes the database's variables from a connected app |
| `lillamolnet databases rotate-password <database>` | Gives a database a new password, and prints the new connection URL once. The old one stops working at once, and connected apps get the new URL |
| `lillamolnet databases delete <database>` | Deletes a database and everything in it, at once. This cannot be undone |
| `lillamolnet buckets` | Lists your buckets, private S3-compatible storage for files, newest first |
| `lillamolnet buckets create <name>` | Creates a bucket. `--wait` waits until it is ready, for at most `--timeout` (default 2m) |
| `lillamolnet buckets connect <bucket> <app>` | Gives the app the variables S3 clients read. If the app already has some with other values, nothing is changed unless you give `--overwrite`. Takes effect at the next deploy |
| `lillamolnet buckets disconnect <bucket> <app>` | Removes those variables from the app. Takes effect at the next deploy |
| `lillamolnet buckets rotate-key <bucket>` | Replaces the key that connected apps use. The old one stops working at once, so deploy the apps |
| `lillamolnet buckets key create <bucket>` | Creates a key of your own, for rclone and other S3 tools. Read only unless you give `--write`. `--rclone` prints a section for `rclone.conf` |
| `lillamolnet buckets key revoke <bucket>` | Revokes your own key. Connected apps are not affected |
| `lillamolnet buckets delete <bucket>` | Deletes a bucket and all of its files, at once. This cannot be undone |
| `lillamolnet github connect` | Installs the Lilla Molnet GitHub app on a repository, through a link in the browser, and waits until the repository shows up. You must be logged in to lillamolnet.se in that browser, with the same account. Without a terminal it waits all the same, as `login` does, but does not open the browser |
| `lillamolnet stop <app>` | Stops an app without removing it |
| `lillamolnet start <app>` | Starts a stopped app |

Every command takes `--json`.

## Logging in

```sh
lillamolnet login
```

shows a code and opens the browser. Approve the code on lillamolnet.se, and
choose what the key may do and how long it is valid. The key is saved in
`~/.config/lillamolnet/credentials` (or `$XDG_CONFIG_HOME`), readable only by
you. `lillamolnet logout` revokes it and removes it.

A coding agent on the same computer uses the saved key, and never needs to see
it. On another computer, run `lillamolnet login` there and approve the code from
any device. The key is never read from the environment, so that it stays out of
shells, logs and transcripts.

## Configuration

| Variable | Meaning |
|---|---|
| `LILLAMOLNET_API_URL` | The API to use. Defaults to `https://lillamolnet.se`. A saved key is only sent to the API it was saved for. |

A key has scopes. `deploy`, `rollback`, `builds retry`, `stop` and `start` need `read` and `deploy`. `logs` needs `logs:read`,
since logs may contain personal data, and also `read` unless you give the
app's id. `env set` and `env unset` need `read` and `env:write`. `apps create`, `apps set`, `apps delete`, `github connect`, and adding and removing domains and ports need `read`
and `apps:write`. Changes to buckets need `read` and `storage:write`, and `buckets connect`,
`disconnect` and `rotate-key` also `env:write`. Changes to databases need `read` and
`databases:write`, and `databases connect`, `disconnect` and `create --connect` also
`env:write`, as does `rotate-password` when apps are connected. `read` is enough for the other commands. A key from before
`storage:write` or `databases:write` existed does not have it. Run `lillamolnet login` again.

## Output

Data goes to stdout, errors go to stderr. With `--json`, stdout is a single JSON
value. The JSON format is a stable contract: fields may be added, but are not
removed or changed. The tables in normal output may change at any time.

When a command fails with `--json`, stdout holds an error object, and the
error is also printed as text on stderr:

```json
{"error": {"code": "not_found", "message": "no app \"my-blg\". Run 'lillamolnet apps' to list your apps", "exit_code": 5}}
```

`code` names the exit code: `error`, `usage`, `auth`, `forbidden`, `not_found`,
`unreachable`, `build_failed`, `deploy_failed`, `timeout`, `already_building`,
`check_failed` or `conflict`. `http_status` is there when the API refused the call, and
`required_scopes` when the key lacks a scope. `deploy --wait` prints its result
instead when the build or the deploy fails, or the wait times out, and `check`
when a check fails, since the result already says how it went.

`logs` prints notes on stderr, never on stdout: when `--limit` cut older lines,
and when there were no lines at all. New lines can take up to a minute to show
up, for example right after a deploy.

The CLI never asks interactive questions when stdin is not a terminal.
`apps create`, `rollback`, `env set`, `env unset`, `stop` and the commands that
change a domain, a port or a bucket ask before changing anything when stdin is a
terminal, and need `--yes`
when it is not. Give a secret on stdin rather than as an
argument, so that it does not end up in the shell's history:

```sh
printf %s "$DATABASE_URL" | lillamolnet env set myapp DATABASE_URL --yes
```

Three commands print a secret. `databases create` and `databases rotate-password`
print the connection URL alone on stdout, and the rest on stderr, so it can go
straight to an app:

```sh
lillamolnet databases create images --yes | lillamolnet env set myapp DATABASE_URL --yes
```

`databases create --connect myapp` and `databases connect` do the same without the URL
leaving the platform.

`buckets key create` prints a key. With `--rclone` it can go straight to the file:

```sh
lillamolnet buckets key create uploads --rclone --yes >> ~/.config/rclone/rclone.conf
```

### JSON formats

`whoami --json`:

```json
{
  "id": "2e3dd1de-6ec3-4aec-8c17-21a3d96ad63b",
  "email": "ada@example.com",
  "api_key": {
    "name": "laptop",
    "scopes": ["read", "deploy"],
    "expires_at": "2027-01-07T20:10:44Z"
  }
}
```

`apps --json` is an array, newest first. `stopped` is the state you asked for,
not whether the container runs right now. `stopped_by` is `user` or `platform`.

The last seven fields are how the platform runs the app. `container_port` is
the port the app must listen on, and the value of `PORT`. `health_check_type`
is `http` or `tcp`. An `http` check asks for `health_check_path`, or `/` when
it is `null`, and a `tcp` check connects to `health_check_port`, or to
`container_port` when it is `null`. The limits are set by the platform. The
seven are `null` from a version of the API that does not have them.

```json
[
  {
    "id": "c4c0ea51-0000-4000-8000-000000000002",
    "name": "Old shop",
    "subdomain": "old-shop",
    "url": "https://old-shop.lillamolnet.se",
    "description": null,
    "repo_url": "https://github.com/example/shop",
    "default_branch": null,
    "auto_deploy_enabled": false,
    "auto_deploy_branch": null,
    "stopped": true,
    "stopped_at": "2026-10-05T12:30:00Z",
    "stopped_by": "user",
    "created_at": "2026-09-01T10:00:00Z",
    "updated_at": "2026-10-05T12:30:00Z",
    "container_port": 4000,
    "health_check_type": "tcp",
    "health_check_path": null,
    "health_check_port": 5000,
    "memory_limit_mb": 1024,
    "cpu_limit": 0.5,
    "pids_limit": 256
  }
]
```

`apps create --json` prints the new app, as one object in the same format as
`apps --json`.

`github connect --json` prints the repository it waited for, how many
repositories your GitHub accounts reach now, and whether the repository was
reached already, so that no link was made. The link is on stderr.

```json
{
  "repository": "ada/blog",
  "repositories": 3,
  "already_connected": false
}
```

`status --json` has the app, in the same format as `apps --json`, its latest
build, its latest deploy, its container and its branch. The latest deploy can belong to an
older build than the latest, for example when the latest build failed. Both
are `null` for an app that has never been built.

`container` is read from the app's server when you ask, and is `null` when the
platform could not read it. `state` is `running`, `restarting`, `paused`,
`exited`, `missing` (the container of the running deploy is gone: deploy
again), `stopped` or `not_deployed`. `restarts_since_deploy` starts from 0 at
each deploy. `exit_code` and `oom_killed` say why the main process last
stopped, also after a restart, and `oom_kills` counts every process the kernel
killed for lack of memory since the deploy, workers too. They come from the
server's recent container events, which reach back days, and are `null` when
the server no longer remembers. `health` is the image's own `HEALTHCHECK`, or
`null`. `memory_mb` (MiB),
`cpu_percent` (of one CPU) and `pids` are only there while the container runs,
and the limits always.

`branch` is whether the latest commit on the branch runs, read from GitHub when
you ask, and `null` when the platform could not read it. The branch is the auto
deploy branch when auto deploy is on, and otherwise the default branch. `state`
is `up_to_date`, `building`, `behind` (the branch has a commit that does not
run: deploy it), `not_deployed` or `no_branch` (the repository has no such
branch yet). `latest_commit`, `deployed_commit` and `building_commit` are full
commits, or `null`. Auto deploy only deploys new pushes, so `behind` with
`auto_deploy` true means a commit that was there before it was turned on.

```json
{
  "app": { "id": "fdf37127-5906-4c4c-9005-4da8cf355adb", "name": "Bakery", "subdomain": "bakery", "...": "..." },
  "latest_build": {
    "id": "f712304f-d4c6-4c1d-be59-40a3cb90920d",
    "status": "failed",
    "branch": "main",
    "commit": "def5678abc",
    "trigger": "manual",
    "error_reason": "mix compile failed",
    "started_at": "2026-10-02T10:00:00Z",
    "finished_at": "2026-10-02T10:01:00Z",
    "dispatch_attempts": 0,
    "next_dispatch_at": null
  },
  "latest_deploy": {
    "id": "c1135c59-4ac0-4879-8343-849bdc008eac",
    "status": "deployed",
    "error_reason": null,
    "started_at": "2026-10-01T10:03:10Z",
    "finished_at": "2026-10-01T10:03:40Z",
    "build": { "id": "556cad24-fb5f-4ece-903c-3c534f7126d5", "status": "success", "commit": "abc1234def", "...": "..." }
  },
  "container": {
    "state": "running",
    "restarts_since_deploy": 3,
    "oom_killed": true,
    "oom_kills": 1,
    "exit_code": 137,
    "started_at": "2026-12-27T10:02:00Z",
    "finished_at": "2026-12-27T10:01:58Z",
    "health": null,
    "memory_mb": 471.2,
    "cpu_percent": 23.5,
    "pids": 31,
    "memory_limit_mb": 512,
    "cpu_limit": 1,
    "pids_limit": 256
  }
}
```

`check --json` has the app's subdomain, or `null` when no app deploys the
repository, the settings it was checked against, in the same format as in
`apps --json`, and the checks. `status` is `ok`, `warning` or `error`, and `ok`
is `false` when a check is an error. Then check exits with 11. The names of
the checks are `app`, `git`, `branch`, `pushed`, `dockerfile`, `port`,
`command`, `labels` and `build_args`, and with `--build` also `docker`,
`build`, `image_labels`, `run` and `health_check`. A check that does not apply
is left out.

```json
{
  "app": "bakery",
  "settings": { "container_port": 4000, "health_check_type": "http", "health_check_path": "/health", "...": "..." },
  "ok": false,
  "checks": [
    { "name": "dockerfile", "status": "ok", "message": "Dockerfile in the repository root" },
    { "name": "port", "status": "error", "message": "the command listens on port 80, but the platform sends traffic to port 4000. ..." }
  ]
}
```

`builds --json` is an array of builds, in the same format as `latest_build` in
`status --json`, newest first.

A build is `pending` until the platform has sent it to the build server. If
the build server does not answer, the platform tries again, up to 10 times
over a few hours. `dispatch_attempts` is how many attempts have failed so far,
`next_dispatch_at` when the next one is made, and `error_reason` the latest
error. When the platform gives up, the build is `failed` with an `error_reason`
that starts with `not_sent`, and it has no log. Deploy again to build the
branch once more, or use **Try again** in the app's Deployments tab, which
builds the same commit. `status` and `deploy --wait` say all of this in words.

`build-logs --json` is `{"id": "<build id>", "log": "<the log>"}`. Without
`--json`, the log is printed as it is.

The platform keeps at most 50,000 lines of a build's log. A longer log ends with
the line `… log truncated after 50000 lines`. A response over 100 MB is an error
rather than cut off.

`deploy --json` has the app, its URL, the build, its latest deploy, and how it
went. `result` is `queued`, `building` or `deploying` while it goes on, and
`deployed`, `build_failed` or `deploy_failed` when `done` is true. Without
`--wait`, `result` is `queued`. A build that could not be sent to the build
server is `build_failed`, with an `error_reason` that starts with `not_sent`.

```json
{
  "app": "bakery",
  "url": "https://bakery.lillamolnet.se",
  "build": { "id": "560b8ba0-8027-449f-b695-d5a4c13077bc", "status": "success", "commit": "def5678abc", "...": "..." },
  "deploy": { "id": "...", "status": "deployed", "...": "..." },
  "done": true,
  "result": "deployed"
}
```

With `--wait`, progress goes to stderr. A short outage of the API, such as while
it is being deployed, does not stop the wait.

`logs --json` prints one JSON object per log line, also with `--follow`:

```json
{"ts":"1791626222878119000","time":"2026-10-10T09:57:02.878119Z","line":"GET / 200","container":"app-...-blue"}
```

`ts` is nanoseconds since the Unix epoch, as text, and orders the lines exactly.

`env --json` is an array of `{"key", "scope", "secret", "last_rotated_at",
"created_at", "updated_at"}`, never with a value. `env set --json` and
`env unset --json` give `{"app", "key", "result", "scope", "secret",
"takes_effect"}`, where `result` is `created`, `updated`, `rotated` or `removed`
and `takes_effect` is `next_deploy`.

`databases --json` is an array of databases, newest first. `status` is
`creating`, `ready` or `disabled`. The size is measured every night, and
`size_bytes` and `size_measured_at` are `null` until then. `storage_limit_mb` is
how large the database may grow. The password is never in it.

```json
[
  {
    "id": "5d1e0c4a-0000-4000-8000-000000000001",
    "name": "sp_p_images",
    "status": "ready",
    "host": "db-1.lillamolnet.se",
    "port": 6432,
    "username": "sp_u_4f2a9c1e",
    "sslmode": "require",
    "size_bytes": 8650752,
    "size_measured_at": "2026-12-16T03:00:02Z",
    "storage_limit_mb": 5120,
    "password_rotated_at": null,
    "created_at": "2026-12-10T09:30:00Z",
    "updated_at": "2026-12-16T03:00:02Z"
  }
]
```

`databases create --json` and `databases rotate-password --json` give one
database with `password` and `connection_uri` as well, the only time they are
shown. `rotate-password --json` also has `updated_apps`, the subdomains of the
connected apps that got the new URL. `databases delete --json` gives
`{"database", "result"}`, where `result` is `deleted`. `databases connect --json`,
`disconnect --json` and `create --connect --json` give `{"database", "app",
"result", "keys", "takes_effect"}`, where `result` is `connected` or `disconnected`
and `takes_effect` is `next_deploy`.

`buckets --json` is an array of buckets, newest first, and
`buckets create --json` one of them. `status` is `creating`, `ready`, `deleting`
or `error`. `region` and `endpoint` are `null` until the bucket is ready. The size
and the number of objects are measured every night, at `usage_measured_at`.
`own_key` is `null` without a key of your own, and `access` is `read` or
`read_write`.

```json
[
  {
    "id": "7b0c3a52-0000-4000-8000-000000000001",
    "name": "uploads",
    "bucket_name": "lm-uploads-0a1b2c3d",
    "status": "ready",
    "region": "fr-par",
    "endpoint": "https://s3.fr-par.scw.cloud",
    "size_bytes": 1572864,
    "object_count": 12,
    "usage_measured_at": "2026-12-07T03:00:04Z",
    "key_rotated_at": null,
    "own_key": { "access_key_id": "SCWOWNKEY00000000000", "access": "read", "created_at": "2026-12-06T16:20:00Z" },
    "created_at": "2026-12-06T12:00:00Z",
    "updated_at": "2026-12-07T03:00:04Z"
  }
]
```

`buckets connect --json` and `buckets disconnect --json` give `{"bucket", "app",
"result", "keys", "takes_effect"}`, where `result` is `connected` or
`disconnected` and `keys` are the variables that were set. `buckets rotate-key
--json` gives `{"bucket", "result", "updated_apps", "takes_effect"}`, with the
subdomains of the apps that need a deploy. `buckets delete --json` and `buckets
key revoke --json` give `{"bucket", "result"}`, where `result` is `deleting` or
`revoked`. `buckets key create --json` gives `{"bucket", "bucket_name", "endpoint",
"region", "access", "access_key_id", "secret_access_key"}`, with the secret.

`apps set --json` gives the app, in the same format as `apps --json`.

`apps delete --json` gives `{"app", "result"}`, where `result` is `deleted`.

`stop --json` and `start --json` give `{"app": ..., "result": ...}`, with the app
in the same format as `apps --json`. `result` is `stopped`, `started`,
`redeploying` (the container was gone, so the same build is deployed again) or
`not_deployed`.

## Exit codes

`lillamolnet help exit-codes` prints the same list.

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Unknown error |
| 2 | Wrong usage, such as an unknown command or flag, or a malformed id |
| 3 | No API key, or the key is invalid, expired or revoked |
| 4 | The key lacks the scope the command needs |
| 5 | Not found, such as an unknown app or build |
| 6 | The API could not be reached |
| 7 | `deploy --wait`: the build failed |
| 8 | `deploy --wait`: the deploy failed |
| 9 | `deploy --wait` and `buckets create --wait`: gave up waiting after `--timeout`. The work goes on |
| 10 | `deploy`: a build of the app is already queued or running, so no new one was started |
| 11 | `check`: a check failed |
| 12 | `apps create`: the subdomain is taken, and the error names a free one. `env set`: a secret variable cannot become plain. `databases create`: the account has as many databases as it may. `databases connect` and `create --connect`: the app has `DATABASE_URL` for another database, the database has no stored password, or it is not ready. `buckets`: the app already has the variables, the bucket is connected or not ready, or it already has a key of your own |

## Repository requirements

`lillamolnet help requirements` prints this. `lillamolnet check` tests the
repository you are in against it, and `lillamolnet check --build` also builds and
runs the image with Docker, as the platform does.

```text
What the platform expects of a repository. lillamolnet check tests the
repository you are in against it, without deploying.

Source:
  - The repository is on GitHub, and the app is connected to it.
    lillamolnet apps create makes an app from the repository you are in. The
    platform builds from GitHub, never from your computer, so push before
    you deploy.
  - lillamolnet deploy and the Deploy button build the repository's default
    branch. With auto deploy, each new push to the app's auto deploy branch
    builds that branch, but commits already on it are not deployed.
    lillamolnet apps --json shows both, and lillamolnet status says when the
    branch is ahead of what runs.

Build:
  - A Dockerfile in the root of the repository. The root is the build
    context. No other path or directory is supported.
  - The platform runs docker build . without build args. Env variables are
    only set when the container starts, so a build that needs one, such as
    DATABASE_URL, fails.
  - No labels that start with traefik. or spwnr. The image is rejected.

Run:
  - Listen on $PORT, on all interfaces (0.0.0.0). PORT is the app's port,
    4000 unless another one is chosen. An image that listens on port 80 does
    not work without a change.
  - The container runs with --cap-drop=ALL and only CHOWN, SETUID, SETGID
    and NET_BIND_SERVICE added back, and with no-new-privileges.
  - Limits: 512 MB memory without swap, 1 CPU and 256 processes, unless the
    platform has set others for the app.

Health check:
  - Within 60 s, an answer below 500 on /, or 2xx on the app's health check
    path when it has one. The request has X-Forwarded-Proto: https, so a
    redirect to https does not pass on a path of its own.
  - With a tcp health check, it is enough that the port accepts a
    connection.
  - Then the container must keep running for 10 s without a restart, and
    answer again.

lillamolnet status <app> shows the app's port, health check and limits, and
how its container is doing.
```

## For coding agents

`lillamolnet help agents` prints this, so an agent finds it without the README.

```text
Workflow:
  lillamolnet whoami --json            who is logged in, and the key's scopes
  lillamolnet apps --json              the apps. <app> is the subdomain
  lillamolnet status <app> --json      the container right now, and the latest
                                       build and deploy
  lillamolnet apps create --yes        an app from the GitHub repo here
  lillamolnet check --json             whether the repo here can be deployed
  lillamolnet deploy <app> --wait      build and deploy, and wait for the result
  lillamolnet build-logs <build>       the log of a build, for a failed one
  lillamolnet deploys <app>            earlier deploys, and which can be rolled
                                       back to
  lillamolnet rollback <app> --wait    back to the newest earlier deploy that can
  lillamolnet logs <app> --since 15m   the app's own logs
  lillamolnet databases --json         the Postgres databases
  lillamolnet buckets --json           the buckets, for files that must be kept

Logging in:
  If a command exits with 3, run lillamolnet login and ask the user to approve
  the code in a browser. The key is saved on this computer. It is never read
  from the environment, and you never need to see it.

Output:
  Use --json to parse output. stdout is then one JSON value, or one per line
  for logs. When a command fails, stdout holds
  {"error": {"code", "message", "exit_code"}} and stderr the same as text.
  The exit code says what happened: lillamolnet help exit-codes.

Scopes:
  read           apps, status, check, builds, build-logs, deploys, domains,
                 ports, databases, buckets, github, env (names only)
  deploy         deploy, rollback, builds retry, stop and start, together
                 with read
  logs:read      logs. Also read, unless <app> is the app's id
  env:write      env set and env unset, together with read
  apps:write     apps create, apps set, apps delete, github connect and
                 disconnect, and adding and removing domains and ports,
                 together with read
  storage:write  changes to buckets, together with read. buckets connect,
                 disconnect and rotate-key also need env:write
  databases:write  changes to databases, together with read. databases
                 connect, disconnect and create --connect also need env:write,
                 and so does rotate-password when apps are connected
  Exit code 4 means the key lacks one. The user creates a new key with
  lillamolnet login.

Repository:
  lillamolnet help requirements lists what the platform expects of a
  repository: on GitHub, a Dockerfile in the root, an app that listens on
  $PORT, and a health check that passes. check tests the repo you are in
  against it and changes nothing. check --build also builds and runs the
  image with the platform's flags and health check, which needs Docker running
  on this computer. check exits with 11 when a check is an error.

New app:
  An app is made from a GitHub repository that Lilla Molnet can read through
  GitHub. When it cannot, apps create exits with 5. Then run, in the
  background as for login:
    lillamolnet github connect --repo owner/repo
  It prints a link on stderr and exits with 0 once the repository shows up,
  or 9 after ten minutes. Show the user the link: they connect GitHub in a
  browser where they are logged in to Lilla Molnet with the same account.
  Go on when the command exits, without asking the user. Never try to
  connect GitHub yourself. Then, in the repository:
    lillamolnet apps create --health-check-path /health --yes
                                       the platform chooses the servers
    lillamolnet check --build          does it build, start and pass the check
    lillamolnet deploy <app> --wait    the first deploy
  apps create exits with 5 when no GitHub account of the user reaches the
  repository, and with 12 when the subdomain is taken. The error then names a
  free one for --subdomain. It never picks another subdomain by itself.

Database:
  A Postgres database for an app, without the URL passing through you:
    lillamolnet databases create <name> --connect <app> --yes
    lillamolnet deploy <app> --wait
  The app gets the URL as a secret in DATABASE_URL, and it is never printed.
  Read the code for the name the app uses: --as DB_URL names it, and
  --pg-vars also sets PGHOST, PGPORT, PGUSER, PGPASSWORD, PGDATABASE and
  PGSSLMODE, which psql, psycopg, Node's pg and other libpq clients read
  without code. The URL starts with postgresql://. An existing database is
  connected with databases connect <database> <app>, with the same flags.
  Both exit with 12 and change nothing when the app has one of the variables
  for something else. Ask the user before you use --overwrite. During the
  beta an account has at most 1 database and 1 bucket, and create exits with
  12 at the limit: ask the user before you delete one to make room. databases
  delete removes everything in it, without a backup.
  rotate-password gives every connected app the new URL and PGPASSWORD, and
  they need a deploy. A database created before 2026-12-17 has no stored
  password, and connect exits with 12 until rotate-password has given it one.
  The URL ends in ?sslmode=require, and the server has a certificate from
  Let's Encrypt for the name in it. Node's pg, psql and most other clients
  need nothing more. Ecto ignores sslmode and connects without TLS, which the
  server refuses. Without changing the code, give the app the URL with
  ssl=true added, which Ecto reads, instead of --connect:
    lillamolnet databases create <name> --yes \
      | sed 's/$/\&ssl=true/' \
      | lillamolnet env set <app> DATABASE_URL --yes
  The app still counts as connected, and rotate-password keeps ssl=true.

Files:
  An app's disk is replaced at every deploy. Uploads belong in a bucket:
    lillamolnet buckets create uploads --wait --yes
    lillamolnet buckets connect uploads <app> --yes
    lillamolnet deploy <app> --wait
  The app then has BUCKET_NAME, AWS_ENDPOINT_URL_S3, AWS_REGION,
  AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY. connect exits with 12 and
  changes nothing when the app already has one of them with another value. Ask
  the user before you use --overwrite: the old values are gone.
  buckets key create prints a secret. Use --rclone and send stdout to a file,
  so that you never see it. buckets delete removes all files, without a backup.

Domains and ports:
  domains add <app> <domain> prints a TXT record that the user adds in their
  DNS, and a CNAME or A record that points the domain at the app. Show both to
  the user: you cannot change their DNS. domains check <app> <domain> --wait
  exits 0 when the TXT record is found and the domain points to the app.
  Deploy only then: the certificate is requested at the deploy, and only again
  at the next one. domains <app> --json shows each domain's certificate, and
  pending while dns_status is ok means deploy again. ports add <app>
  <container-port> opens a public TCP port for traffic that is not HTTP, and
  prints the address clients connect to.

Good to know:
  - When an app misbehaves, run status <app> first, before logs. It says
    whether the container runs, how many times it restarted since the
    deploy, whether it ran out of memory, and memory, CPU and processes
    against the app's limits.
  - deploy --wait exits 0 when the new version is live, 7 when the build
    failed and 8 when the deploy failed. build-logs shows why.
  - When the latest deploy broke a working app, roll back first with
    rollback <app> --wait, which deploys an earlier image without building,
    and fix the code after. rollback exits like deploy --wait, and with 5
    when no earlier deploy can be rolled back to.
  - New log lines can take up to a minute to show up, for example right after
    a deploy. No lines is not an error.
  - logs --limit keeps the newest lines, and says on stderr when it cut any.
    --grep is case-sensitive.
  - Without a terminal, apps create, apps delete, rollback, stop, env set,
    env unset and changes to domains, ports, databases and buckets need --yes.
    Give a secret on stdin: printf %s "$VALUE" | lillamolnet env set <app> KEY --yes
  - Env changes take effect at the next deploy.
  - deploy --branch builds another branch. With auto deploy on, the next push
    to the auto deploy branch replaces it.
  - Auto deploy only deploys new pushes. A commit that was on the branch before
    it was turned on is not deployed: status says so, and deploy deploys it.
  - Deploy, rollback, stop, apps delete, env changes and ports affect a live
    app, and apps create takes a subdomain. Ask the user first unless they
    asked for it.
    apps delete cannot be undone.
```

## Development

```sh
go test ./...
go run ./cmd/lillamolnet --help
```

The tests check the test responses against `api/openapi.json`, a copy of the
API's OpenAPI spec. Update it with `scripts/update-openapi.sh`.

## License

[MIT](LICENSE)
