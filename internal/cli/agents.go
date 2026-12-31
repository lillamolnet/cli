package cli

// agentsHelp is the help topic lillamolnet help agents: what a coding agent
// needs to deploy and debug with the CLI, without the README. The README has
// the same text, which a test checks.
const agentsHelp = `For coding agents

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
    apps delete cannot be undone.`
