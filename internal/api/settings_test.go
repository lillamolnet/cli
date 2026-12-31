package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppSettingsFixtureFollowsSpec(t *testing.T) {
	assertFollowsSpecFor(t, "PATCH", "/api/v1/apps/{id}", 200, readFixture(t, "app_settings_updated.json"))
	assertFollowsSpecFor(t, "PATCH", "/api/v1/apps/{id}", 200, readFixture(t, "app_settings_renamed.json"))
}

// control_plane 106: the field of a 400 comes from source.pointer.
func TestSettingsErrorHasTheField(t *testing.T) {
	err := decodeError(400, readFixture(t, "app_settings_subdomain_taken.json")).(*Error)
	if err.Field != "subdomain" || err.Detail != "has already been taken" {
		t.Errorf("error %+v", err)
	}
}

// Only the fields that are set are sent.
func TestUpdateAppSettings(t *testing.T) {
	var request string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request = r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &sent)
		_, _ = w.Write(readFixture(t, "app_settings_updated.json"))
	}))
	defer srv.Close()
	client, _ := New(srv.URL, "key", "dev")

	path, port := "/health", 4000
	app, err := client.UpdateAppSettings(context.Background(), "a1", SettingsChange{HealthCheckPath: &path, ContainerPort: &port})
	if err != nil || request != "PATCH /api/v1/apps/a1" || app.Settings.HealthCheckPath != "/health" {
		t.Fatalf("request %q, app %+v, err %v", request, app.Settings, err)
	}

	data := sent["data"].(map[string]any)
	got, _ := json.Marshal(data["attributes"])
	if data["id"] != "a1" || data["type"] != "app" || string(got) != `{"container_port":4000,"health_check_path":"/health"}` {
		t.Errorf("sent %v", sent)
	}

	if !(SettingsChange{}).Empty() || (SettingsChange{HealthCheckPath: &path}).Empty() {
		t.Error("Empty")
	}
}
