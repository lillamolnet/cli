package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lillamolnet/cli/internal/api"
)

// The apps list has Bakery with the same id as the status fixture.
func statusServer(t *testing.T) string {
	t.Helper()
	return statusServerWithHealth(t, "app_health.json")
}

// statusServerWithHealth answers the container's health with the fixture, or
// 404 for "".
func statusServerWithHealth(t *testing.T, health string) string {
	t.Helper()
	routes := map[string]string{
		"/api/v1/apps": "apps_for_status.json",
		"/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb": "app_status.json",
	}
	if health != "" {
		routes["/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb/health"] = health
	}
	return apiServer(t, routes, 404, `{"errors":[{"status":"404","code":"not_found","detail":"not found"}]}`)
}

func TestStatus(t *testing.T) {
	url := statusServer(t)

	for _, ref := range []string{"bakery", "fdf37127-5906-4c4c-9005-4da8cf355adb", "Bakery", "BAKERY"} {
		code, stdout, stderr := runWithAPI(t, url, "status", ref)
		if code != exitOK {
			t.Fatalf("%s: exit code = %d, stderr %q", ref, code, stderr)
		}

		for _, want := range []string{
			"Bakery (bakery)",
			"https://bakery.lillamolnet.se",
			"started",
			"failed, 2026-10-02 10:00 UTC, commit def5678, branch main",
			"mix compile failed",
			"deployed, 2026-10-01 10:03 UTC, commit abc1234",
			"Port:           4000\n",
			"Health check:   http /health\n",
			"Container:      running since 2026-12-27 10:02 UTC, 3 restarts since the deploy\n",
			"Last exit: out of memory, killed by the kernel, 2026-12-27 10:01 UTC\n",
			"1 process killed for lack of memory since the deploy\n",
			"Memory:         471 of 512 MB (92 %), close to the limit\n",
			"CPU:            24 % of 1 CPU\n",
			"Processes:      31 of 256\n",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("%s: stdout has no %q:\n%s", ref, want, stdout)
			}
		}
	}
}

func TestStatusJSON(t *testing.T) {
	code, stdout, _ := runWithAPI(t, statusServer(t), "status", "bakery", "--json")
	if code != exitOK {
		t.Fatalf("exit code = %d", code)
	}

	var got struct {
		App          map[string]any `json:"app"`
		LatestBuild  map[string]any `json:"latest_build"`
		LatestDeploy map[string]any `json:"latest_deploy"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}

	if got.App["subdomain"] != "bakery" || got.App["url"] != "https://bakery.lillamolnet.se" {
		t.Errorf("app = %v", got.App)
	}

	settings := map[string]any{"container_port": 4000.0, "health_check_type": "http", "health_check_path": "/health",
		"health_check_port": nil, "memory_limit_mb": 512.0, "cpu_limit": 1.0, "pids_limit": 256.0}
	for key, want := range settings {
		if value, ok := got.App[key]; !ok || value != want {
			t.Errorf("app.%s = %v, want %v", key, value, want)
		}
	}

	wantBuild := map[string]any{
		"id":           "f712304f-d4c6-4c1d-be59-40a3cb90920d",
		"status":       "failed",
		"branch":       "main",
		"commit":       "def5678abc",
		"trigger":      "manual",
		"error_reason": "mix compile failed",
		"started_at":   "2026-10-02T10:00:00Z",
		"finished_at":  "2026-10-02T10:01:00Z",

		"dispatch_attempts": 0.0,
		"next_dispatch_at":  nil,
	}
	if !jsonEqual(got.LatestBuild, wantBuild) {
		t.Errorf("latest_build = %v\nwant %v", got.LatestBuild, wantBuild)
	}

	if got.LatestDeploy["status"] != "deployed" || got.LatestDeploy["error_reason"] != nil {
		t.Errorf("latest_deploy = %v", got.LatestDeploy)
	}
	build, _ := got.LatestDeploy["build"].(map[string]any)
	if build["commit"] != "abc1234def" || build["status"] != "success" {
		t.Errorf("deployed build = %v", build)
	}
}

func TestStatusUnknownApp(t *testing.T) {
	code, stdout, stderr := runWithAPI(t, statusServer(t), "status", "nope")

	if code != exitNotFound {
		t.Errorf("exit code = %d, want %d", code, exitNotFound)
	}
	if stdout != "" || !strings.Contains(stderr, `no app "nope"`) {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
}

func TestStatusNeedsOneApp(t *testing.T) {
	for _, args := range [][]string{{"status"}, {"status", "a", "b"}} {
		code, _, _ := runWithAPI(t, statusServer(t), args...)
		if code != exitUsage {
			t.Errorf("%v: exit code = %d, want %d", args, code, exitUsage)
		}
	}
}

func TestStatusErrors(t *testing.T) {
	testAPIErrors(t, "status", "bakery")
}

func TestDescribeSettings(t *testing.T) {
	cases := map[string]api.Settings{
		"http /":        {ContainerPort: 4000, HealthCheckType: "http"},
		"http /healthz": {ContainerPort: 4000, HealthCheckType: "http", HealthCheckPath: "/healthz"},
		"tcp":           {ContainerPort: 5000, HealthCheckType: "tcp", HealthCheckPort: 5000},
		"tcp 5027":      {ContainerPort: 4000, HealthCheckType: "tcp", HealthCheckPort: 5027},
	}
	for want, s := range cases {
		if got := describeHealthCheck(s); got != want {
			t.Errorf("describeHealthCheck(%+v) = %q, want %q", s, got, want)
		}
	}

	limits := map[string]api.Settings{
		"512 MB memory, 1 CPU, 256 processes":    {MemoryLimitMB: 512, CPULimit: 1, PidsLimit: 256},
		"1024 MB memory, 0.5 CPU, 100 processes": {MemoryLimitMB: 1024, CPULimit: 0.5, PidsLimit: 100},
		"2048 MB memory, 2 CPUs, 512 processes":  {MemoryLimitMB: 2048, CPULimit: 2, PidsLimit: 512},
	}
	for want, s := range limits {
		if got := describeLimits(s); got != want {
			t.Errorf("describeLimits(%+v) = %q, want %q", s, got, want)
		}
	}
}

// control_plane 059: a push that has not reached the build server.
func TestStatusBuildNotSent(t *testing.T) {
	next := time.Date(2026, 11, 7, 14, 5, 0, 0, time.UTC)
	cases := []struct {
		build api.Build
		want  []string
	}{
		{
			api.Build{Status: "pending"},
			[]string{"Waiting for the build server\n"},
		},
		{
			api.Build{Status: "pending", DispatchAttempts: 3, NextDispatchAt: &next,
				ErrorReason: "Build server returned status 503"},
			[]string{
				"Waiting for the build server: 3 attempts failed, next at 14:05 UTC\n",
				"Build server returned status 503\n",
			},
		},
		{
			api.Build{Status: "failed", DispatchAttempts: 10,
				ErrorReason: "not_sent: Build server returned status 503"},
			[]string{
				"Could not be sent to the build server, gave up after 10 attempts\n",
				"  Build server returned status 503\n",
				"Deploy again with: lillamolnet deploy bakery\n",
			},
		},
	}

	for _, tc := range cases {
		var out bytes.Buffer
		status := api.AppStatus{App: api.App{Name: "Bakery", Subdomain: "bakery"}, LatestBuild: &tc.build}
		if err := printStatus(&out, status, nil, nil); err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%+v: no %q in:\n%s", tc.build, want, out.String())
			}
		}
	}

	var out bytes.Buffer
	failed := api.Build{Status: "failed", ErrorReason: "docker_build_failed"}
	_ = printStatus(&out, api.AppStatus{App: api.App{Subdomain: "bakery"}, LatestBuild: &failed}, nil, nil)
	if strings.Contains(out.String(), "build server") || strings.Contains(out.String(), "Deploy again") {
		t.Errorf("a build that failed on the build server is not a push that was never sent:\n%s", out.String())
	}
}

// control_plane 097: without usage the limits stand alone, and a container
// that cannot be read is not an error.
func TestStatusContainer(t *testing.T) {
	cases := []struct {
		health string
		want   []string
		absent []string
	}{
		{"app_health_stopped.json",
			[]string{"Container:      stopped\n", "Limits:         512 MB memory, 1 CPU, 256 processes\n"},
			[]string{"Memory:", "Last exit"}},
		{"",
			[]string{"Container:      unknown, the platform could not read it right now\n", "Limits:"},
			[]string{"Memory:"}},
	}

	for _, tc := range cases {
		code, stdout, stderr := runWithAPI(t, statusServerWithHealth(t, tc.health), "status", "bakery")
		if code != exitOK {
			t.Fatalf("%q: exit code = %d, stderr %q", tc.health, code, stderr)
		}
		for _, want := range tc.want {
			if !strings.Contains(stdout, want) {
				t.Errorf("%q: stdout has no %q:\n%s", tc.health, want, stdout)
			}
		}
		for _, absent := range tc.absent {
			if strings.Contains(stdout, absent) {
				t.Errorf("%q: stdout has %q:\n%s", tc.health, absent, stdout)
			}
		}
	}
}

func TestStatusJSONContainer(t *testing.T) {
	for _, tc := range []struct {
		health string
		want   any
	}{{"app_health.json", "running"}, {"", nil}} {
		code, stdout, _ := runWithAPI(t, statusServerWithHealth(t, tc.health), "status", "bakery", "--json")
		if code != exitOK {
			t.Fatalf("exit code = %d", code)
		}

		var got struct {
			Container map[string]any `json:"container"`
		}
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, stdout)
		}

		if tc.want == nil {
			if got.Container != nil {
				t.Errorf("container = %v, want null", got.Container)
			}
			continue
		}
		if got.Container["state"] != tc.want || got.Container["memory_mb"] != 471.2 ||
			got.Container["oom_killed"] != true || got.Container["memory_limit_mb"] != 512.0 {
			t.Errorf("container = %v", got.Container)
		}
	}
}

func TestDescribeLastExit(t *testing.T) {
	at := time.Date(2026, 12, 27, 21, 21, 59, 0, time.UTC)
	yes, code := true, 1

	for _, tc := range []struct {
		h    api.Health
		want string
	}{
		{api.Health{}, ""},
		{api.Health{FinishedAt: &at, OOMKilled: &yes}, "Last exit: out of memory, killed by the kernel, 2026-12-27 21:21 UTC"},
		{api.Health{FinishedAt: &at, ExitCode: &code}, "Last exit: exit code 1, 2026-12-27 21:21 UTC"},
		{api.Health{FinishedAt: &at}, "Last exit: the cause is no longer known, 2026-12-27 21:21 UTC"},
	} {
		if got := describeLastExit(&tc.h); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.h, got, tc.want)
		}
	}
}

// statusServerWithBranch answers the branch with the fixture
// (control_plane 111).
func statusServerWithBranch(t *testing.T, branch string) string {
	t.Helper()
	return apiServer(t, map[string]string{
		"/api/v1/apps": "apps_for_status.json",
		"/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb":        "app_status.json",
		"/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb/health": "app_health.json",
		"/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb/branch": branch,
	}, 404, `{"errors":[{"status":"404","code":"not_found","detail":"not found"}]}`)
}

func TestStatusBranch(t *testing.T) {
	for fixture, wants := range map[string][]string{
		// The tester's case 2026-12-30: auto deploy was turned on, and the
		// commit already on the branch was never deployed.
		"app_branch_behind.json": {
			"Branch:         main, the latest commit abc1234 isn't deployed\n",
			"Auto deploy only deploys new pushes.\n",
			"Deploy it with: lillamolnet deploy bakery\n",
		},
		"app_branch_not_deployed.json": {
			"Branch:         main at abc1234, never deployed\n",
			"Deploy with: lillamolnet deploy bakery\n",
		},
		"app_branch_no_branch.json": {
			"Branch:         main does not exist in the repository yet\n",
			"Dockerfile in the root of the repository",
		},
	} {
		code, stdout, stderr := runWithAPI(t, statusServerWithBranch(t, fixture), "status", "bakery")
		if code != exitOK {
			t.Fatalf("%s: exit code = %d, stderr %q", fixture, code, stderr)
		}
		for _, want := range wants {
			if !strings.Contains(stdout, want) {
				t.Errorf("%s: stdout has no %q:\n%s", fixture, want, stdout)
			}
		}
	}
}

func TestStatusWithoutBranch(t *testing.T) {
	code, stdout, _ := runWithAPI(t, statusServer(t), "status", "bakery")
	if code != exitOK {
		t.Fatalf("exit code = %d", code)
	}
	if strings.Contains(stdout, "Branch:") {
		t.Errorf("a branch the platform could not read is left out:\n%s", stdout)
	}
}

func TestStatusBranchJSON(t *testing.T) {
	code, stdout, _ := runWithAPI(t, statusServerWithBranch(t, "app_branch_behind.json"), "status", "bakery", "--json")
	if code != exitOK {
		t.Fatalf("exit code = %d", code)
	}

	var got struct {
		Branch map[string]any `json:"branch"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if got.Branch["state"] != "behind" || got.Branch["branch"] != "main" ||
		got.Branch["latest_commit"] != "abc1234567890abcdef1234567890abcdef1234" ||
		got.Branch["building_commit"] != nil || got.Branch["auto_deploy"] != true {
		t.Errorf("branch = %v", got.Branch)
	}

	code, stdout, _ = runWithAPI(t, statusServer(t), "status", "bakery", "--json")
	if code != exitOK || !strings.Contains(stdout, `"branch":null`) {
		t.Errorf("without a branch, branch is null: %s", stdout)
	}
}
