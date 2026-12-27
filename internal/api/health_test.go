package api

import (
	"context"
	"net/http"
	"testing"
)

func TestHealthFixturesFollowSpec(t *testing.T) {
	assertFollowsSpecFor(t, http.MethodGet, "/api/v1/apps/{id}/health", 200, readFixture(t, "app_health.json"))
	assertFollowsSpecFor(t, http.MethodGet, "/api/v1/apps/{id}/health", 200, readFixture(t, "app_health_stopped.json"))
}

func TestAppHealth(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "app_health.json")))

	h, err := client.AppHealth(context.Background(), "fdf37127-5906-4c4c-9005-4da8cf355adb")
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodGet || req.URL.Path != "/api/v1/apps/fdf37127-5906-4c4c-9005-4da8cf355adb/health" {
		t.Errorf("request = %s %s", req.Method, req.URL.Path)
	}
	if h.State != HealthRunning || *h.RestartsSinceDeploy != 3 || !*h.OOMKilled || *h.MemoryMB != 471.2 ||
		h.MemoryLimitMB != 512 || h.Health != nil || h.StartedAt == nil {
		t.Errorf("health = %+v", h)
	}
}

func TestAppHealthStopped(t *testing.T) {
	client, _ := server(t, 200, string(readFixture(t, "app_health_stopped.json")))

	h, err := client.AppHealth(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if h.State != HealthStopped || h.MemoryMB != nil || h.RestartsSinceDeploy != nil {
		t.Errorf("health = %+v", h)
	}
}

func TestAppHealthUnreachable(t *testing.T) {
	client, _ := server(t, 502, string(readFixture(t, "app_health_unreachable.json")))

	_, err := client.AppHealth(context.Background(), "x")
	if apiErr, ok := err.(*Error); !ok || apiErr.Code != "build_server_unreachable" {
		t.Errorf("err = %v", err)
	}
}
