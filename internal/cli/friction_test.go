package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/lillamolnet/cli/internal/api"
)

// control_plane 086: friktionen som en agent utan förkunskaper hittade.

// An unknown command with --help is an error, not the main help.
func TestUnknownCommandWithHelp(t *testing.T) {
	for _, args := range [][]string{{"nope", "--help"}, {"apps create", "--help"}, {"nope"}} {
		code, stdout, stderr := runWithAPI(t, "http://127.0.0.1:1", args...)
		if code != exitUsage || !strings.Contains(stderr, "unknown command") || strings.Contains(stdout, "Usage:") {
			t.Errorf("%q: exit code = %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"help", "agents"}, {"apps", "create", "--help"}, {"--help"}} {
		if code, _, stderr := runWithAPI(t, "http://127.0.0.1:1", args...); code != exitOK {
			t.Errorf("%q: exit code = %d, stderr %q", args, code, stderr)
		}
	}
}

func TestEnvListSubcommand(t *testing.T) {
	s := newEnvServer(t, 200, "env_rotated.json", 204)

	code, stdout, stderr := runWithAPI(t, s.url, "env", "list", "bakery")
	if code != exitOK || !strings.Contains(stdout, "DATABASE_URL") {
		t.Errorf("exit code = %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// A new variable gets runtime, an existing one keeps its scope.
func TestEnvSetScopeDefault(t *testing.T) {
	s := newEnvServer(t, 201, "env_created.json", 204)

	runWithAPI(t, s.url, "env", "set", "bakery", "NEW_KEY=x", "--yes")
	if attrs := s.sentAttributes(0); attrs["scope"] != "runtime" {
		t.Errorf("new key: %v", attrs)
	}

	runWithAPI(t, s.url, "env", "set", "bakery", "DATABASE_URL=x", "--yes")
	if attrs := s.sentAttributes(1); attrs["scope"] != nil {
		t.Errorf("existing key: %v", attrs)
	}

	runWithAPI(t, s.url, "env", "set", "bakery", "NEXT_PUBLIC_X=x", "--scope", "both", "--yes")
	if attrs := s.sentAttributes(2); attrs["scope"] != "both" {
		t.Errorf("--scope: %v", attrs)
	}
}

// The certificate is from Let's Encrypt (infra 038): pg needs nothing, Ecto
// needs ssl=true.
func TestAgentsHelpHasTLS(t *testing.T) {
	_, stdout, _ := runWithAPI(t, "http://127.0.0.1:1", "help", "agents")
	if strings.Contains(stdout, "uselibpqcompat") || !strings.Contains(stdout, "&ssl=true") ||
		strings.Contains(stdout, "self-signed") || strings.Contains(stdout, "See the docs") {
		t.Errorf("help agents: %q", stdout)
	}
}

// An app that has never been deployed is not "started" (086).
func TestDeployedState(t *testing.T) {
	never := api.App{}
	if got := deployedState(never, nil); got != "not deployed" {
		t.Errorf("never deployed: %q", got)
	}
	if got := deployedState(never, &api.Deploy{}); got != "started" {
		t.Errorf("deployed: %q", got)
	}
	stopped := time.Now()
	if got := deployedState(api.App{StoppedAt: &stopped}, nil); got != "stopped" {
		t.Errorf("stopped: %q", got)
	}
}
