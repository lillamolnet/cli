package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDatabaseFixturesFollowSpec(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
		fixture      string
	}{
		{"GET", "/api/v1/databases", 200, "databases.json"},
		{"POST", "/api/v1/databases", 201, "database_created.json"},
		{"POST", "/api/v1/databases/{id}/rotate_password", 200, "database_rotated.json"},
		{"PUT", "/api/v1/databases/{id}/apps/{app_id}", 200, "database_connected.json"},
	} {
		assertFollowsSpecFor(t, tc.method, tc.path, tc.status, readFixture(t, tc.fixture))
	}
}

func TestDatabases(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "databases.json")))

	databases, err := client.Databases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/api/v1/databases" || len(databases) != 2 {
		t.Fatalf("path = %q, databases = %+v", req.URL.Path, databases)
	}
	db := databases[0]
	if db.Name != "sp_p_images" || db.Port != 6432 || db.SizeBytes == nil || *db.SizeBytes != 8650752 || db.RotatedAt != nil {
		t.Errorf("database = %+v", db)
	}
	if db := databases[1]; db.SizeBytes != nil || db.RotatedAt == nil || db.Status != DatabaseDisabled {
		t.Errorf("database = %+v", db)
	}
}

func TestDatabaseChanges(t *testing.T) {
	ctx := context.Background()

	for _, tc := range []struct {
		name    string
		status  int
		fixture string
		call    func(*Client) (string, error)
		request string
		body    string
	}{
		{"create", 201, "database_created.json",
			func(c *Client) (string, error) {
				_, s, err := c.CreateDatabase(ctx, "photos")
				return s.ConnectionURI, err
			},
			"POST /api/v1/databases", `{"data":{"attributes":{"name":"photos"},"type":"database"}}`},
		{"create without a name", 201, "database_created.json",
			func(c *Client) (string, error) {
				_, s, err := c.CreateDatabase(ctx, "")
				return s.ConnectionURI, err
			},
			"POST /api/v1/databases", ""},
		{"delete", 204, "",
			func(c *Client) (string, error) { return "", c.DeleteDatabase(ctx, "d1") },
			"DELETE /api/v1/databases/d1", ""},
		{"rotate", 200, "database_rotated.json",
			func(c *Client) (string, error) {
				_, s, err := c.RotateDatabasePassword(ctx, "d1")
				return s.Password, err
			},
			"POST /api/v1/databases/d1/rotate_password", ""},
		{"rotate names the updated apps", 200, "database_rotated.json",
			func(c *Client) (string, error) {
				_, s, err := c.RotateDatabasePassword(ctx, "d1")
				if len(s.UpdatedApps) != 1 {
					return "", errors.New("no updated apps")
				}
				return s.UpdatedApps[0].Subdomain, err
			},
			"POST /api/v1/databases/d1/rotate_password", ""},
		{"connect", 200, "database_connected.json",
			func(c *Client) (string, error) {
				keys, err := c.ConnectDatabase(ctx, "d1", "a1", ConnectOptions{})
				if len(keys) != 1 {
					return "", errors.New("no keys")
				}
				return keys[0], err
			},
			"PUT /api/v1/databases/d1/apps/a1", `{"data":{"attributes":{"overwrite":false},"type":"database"}}`},
		{"connect with a name and the PG variables", 200, "database_connected.json",
			func(c *Client) (string, error) {
				keys, err := c.ConnectDatabase(ctx, "d1", "a1", ConnectOptions{EnvKey: "DB_URL", PGVars: true})
				if len(keys) != 1 {
					return "", errors.New("no keys")
				}
				return keys[0], err
			},
			"PUT /api/v1/databases/d1/apps/a1",
			`{"data":{"attributes":{"env_key":"DB_URL","overwrite":false,"pg_vars":true},"type":"database"}}`},
		{"disconnect", 204, "",
			func(c *Client) (string, error) { return "", c.DisconnectDatabase(ctx, "d1", "a1") },
			"DELETE /api/v1/databases/d1/apps/a1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request string
			var sent []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				request = r.Method + " " + r.URL.Path
				sent, _ = io.ReadAll(r.Body)
				w.WriteHeader(tc.status)
				if tc.fixture != "" {
					_, _ = w.Write(readFixture(t, tc.fixture))
				}
			}))
			defer srv.Close()
			client, _ := New(srv.URL, "key", "dev")

			secret, err := tc.call(client)
			if err != nil {
				t.Fatal(err)
			}
			if request != tc.request || string(sent) != tc.body {
				t.Errorf("request = %q with %s", request, sent)
			}
			if tc.fixture != "" && secret == "" {
				t.Error("no secret")
			}
		})
	}
}

func TestDatabaseLimit(t *testing.T) {
	client, _ := server(t, 422, string(readFixture(t, "database_limit.json")))

	_, _, err := client.CreateDatabase(context.Background(), "four")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "database_limit_reached" {
		t.Fatalf("err = %v", err)
	}
}

// DELETE /api/v1/apps/{id} (control_plane 084): the spec has it, with 204.
func TestDeleteApp(t *testing.T) {
	doc := loadSpec(t)
	if op := doc.Paths.Find("/api/v1/apps/{id}").GetOperation("DELETE"); op == nil || op.Responses.Status(204) == nil {
		t.Fatal("the spec has no DELETE /api/v1/apps/{id} with 204")
	}

	var request string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request = r.Method + " " + r.URL.Path
		w.WriteHeader(204)
	}))
	defer srv.Close()
	client, _ := New(srv.URL, "key", "dev")

	if err := client.DeleteApp(context.Background(), "a1"); err != nil || request != "DELETE /api/v1/apps/a1" {
		t.Errorf("request = %q, err = %v", request, err)
	}
}
