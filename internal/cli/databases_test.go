package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const imagesDBID = "5d1e0c4a-0000-4000-8000-000000000001"

// databaseServer answers the list of databases, and the answers in turn for
// other calls. The last one repeats. It records the other calls.
type databaseServer struct {
	url   string
	mu    sync.Mutex
	calls []string
}

func newDatabaseServer(t *testing.T, answers ...answer) *databaseServer {
	t.Helper()
	s := &databaseServer{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/databases":
			_, _ = w.Write([]byte(fixture(t, "databases.json")))
			return
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps":
			_, _ = w.Write([]byte(fixture(t, "apps_for_status.json")))
			return
		}

		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.calls = append(s.calls, strings.TrimSpace(r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1/databases")+" "+string(body)))
		if len(answers) == 0 {
			t.Errorf("unexpected call: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
			return
		}
		a := answers[min(len(s.calls), len(answers))-1]
		w.WriteHeader(a.status)
		if a.fixture != "" {
			_, _ = w.Write([]byte(fixture(t, a.fixture)))
		}
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *databaseServer) made() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.calls, "\n")
}

const createdURI = "postgres://sp_u_0c9e11d2:db-s3cret-password-0123456789abcdef@db-1.lillamolnet.se:6432/sp_p_photos?sslmode=require"

func TestDatabasesList(t *testing.T) {
	s := newDatabaseServer(t)

	code, stdout, stderr := runWithAPI(t, s.url, "databases")
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if code != exitOK || len(lines) != 3 || !strings.HasPrefix(lines[1], "sp_p_images") ||
		!strings.Contains(lines[1], "8.2 MB") || !strings.Contains(lines[1], "5.0 GB") ||
		!strings.Contains(lines[1], "db-1.lillamolnet.se:6432") || !strings.Contains(lines[2], "disabled") {
		t.Errorf("exit code = %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}

	_, stdout, _ = runWithAPI(t, s.url, "databases", "--json")
	var got []databaseJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != imagesDBID || got[0].SizeBytes == nil || got[1].PasswordRotatedAt == nil {
		t.Errorf("got %+v", got)
	}
	if strings.Contains(stdout, "password\"") {
		t.Errorf("stdout = %q", stdout)
	}
}

// The URL alone on stdout, so that it can be piped to env set.
func TestDatabasesCreate(t *testing.T) {
	s := newDatabaseServer(t, answer{201, "database_created.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "databases", "create", "photos", "--yes")
	if code != exitOK || s.made() != `POST  {"data":{"attributes":{"name":"photos"},"type":"database"}}` {
		t.Errorf("exit code = %d, calls %q, stderr %q", code, s.made(), stderr)
	}
	if stdout != createdURI+"\n" || strings.Contains(stderr, "s3cret") || !strings.Contains(stderr, "cannot be shown again") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}

	_, stdout, _ = runWithAPI(t, s.url, "databases", "create", "--yes", "--json")
	var got newDatabaseJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || got.Name != "sp_p_photos" ||
		got.ConnectionURI != createdURI || got.Password == "" {
		t.Errorf("err %v, got %+v", err, got)
	}
	if !strings.HasSuffix(s.made(), "POST") {
		t.Errorf("a create without a name sent a body: %q", s.made())
	}
}

func TestDatabasesCreateNeedsYesWithoutTerminal(t *testing.T) {
	s := newDatabaseServer(t)

	code, _, stderr := runWithAPI(t, s.url, "databases", "create", "photos")
	if code != exitUsage || !strings.Contains(stderr, "--yes") || s.made() != "" {
		t.Errorf("exit code = %d, stderr %q, calls %q", code, stderr, s.made())
	}
}

func TestDatabasesCreateAtTheLimit(t *testing.T) {
	s := newDatabaseServer(t, answer{422, "database_limit.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "databases", "create", "four", "--yes")
	if code != exitConflict || stdout != "" || !strings.Contains(stderr, "at most 3 databases") ||
		!strings.Contains(stderr, "lillamolnet databases delete") {
		t.Errorf("exit code = %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestDatabasesDelete(t *testing.T) {
	for _, ref := range []string{"sp_p_images", "images", imagesDBID} {
		s := newDatabaseServer(t, answer{204, ""})

		code, stdout, stderr := runWithAPI(t, s.url, "databases", "delete", ref, "--yes")
		if code != exitOK || s.made() != "DELETE /"+imagesDBID || !strings.Contains(stdout, "Deleted sp_p_images") {
			t.Errorf("%s: exit code = %d, calls %q, stdout %q, stderr %q", ref, code, s.made(), stdout, stderr)
		}
	}

	s := newDatabaseServer(t)
	code, _, stderr := runWithAPI(t, s.url, "databases", "delete", "nope", "--yes")
	if code != exitNotFound || !strings.Contains(stderr, "no database \"nope\"") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestDatabasesRotatePassword(t *testing.T) {
	s := newDatabaseServer(t, answer{200, "database_rotated.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "databases", "rotate-password", "images", "--yes")
	if code != exitOK || s.made() != "POST /"+imagesDBID+"/rotate_password" {
		t.Errorf("exit code = %d, calls %q, stderr %q", code, s.made(), stderr)
	}
	if !strings.HasPrefix(stdout, "postgres://") || !strings.Contains(stdout, "new-s3cret") ||
		!strings.Contains(stderr, "bakery got the new URL") || !strings.Contains(stderr, "lillamolnet deploy bakery") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}

	_, stdout, _ = runWithAPI(t, s.url, "databases", "rotate-password", "images", "--yes", "--json")
	var out struct {
		UpdatedApps []string `json:"updated_apps"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || len(out.UpdatedApps) != 1 || out.UpdatedApps[0] != "bakery" {
		t.Errorf("--json: %q", stdout)
	}
}

// control_plane 070: the URL never leaves the platform.
func TestDatabasesConnect(t *testing.T) {
	s := newDatabaseServer(t, answer{200, "database_connected.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "databases", "connect", "images", "bakery", "--yes")
	if code != exitOK || s.made() != "PUT /"+imagesDBID+"/apps/"+bakeryID+` {"data":{"attributes":{"overwrite":false},"type":"database"}}` {
		t.Errorf("exit code = %d, calls %q, stderr %q", code, s.made(), stderr)
	}
	if !strings.Contains(stdout, "DATABASE_URL") || !strings.Contains(stdout, "lillamolnet deploy bakery") ||
		strings.Contains(stdout+stderr, "postgres://") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestDatabasesConnectWithNameAndPGVars(t *testing.T) {
	s := newDatabaseServer(t, answer{200, "database_connected.json"})

	code, _, stderr := runWithAPI(t, s.url, "databases", "connect", "images", "bakery", "--as", "DB_URL", "--pg-vars", "--yes")
	want := "PUT /" + imagesDBID + "/apps/" + bakeryID +
		` {"data":{"attributes":{"env_key":"DB_URL","overwrite":false,"pg_vars":true},"type":"database"}}`
	if code != exitOK || s.made() != want {
		t.Errorf("exit code = %d, calls %q, stderr %q", code, s.made(), stderr)
	}
}

// --yes alone never overwrites.
func TestDatabasesConnectDoesNotOverwrite(t *testing.T) {
	s := newDatabaseServer(t, answer{409, "database_env_vars_exist.json"}, answer{200, "database_connected.json"})

	code, _, stderr := runWithAPI(t, s.url, "databases", "connect", "images", "bakery", "--yes")
	if code != exitConflict || !strings.Contains(stderr, "--overwrite") || strings.Contains(s.made(), "true") {
		t.Errorf("exit code = %d, stderr %q, calls %q", code, stderr, s.made())
	}

	code, _, _ = runWithAPI(t, s.url, "databases", "connect", "images", "bakery", "--overwrite", "--yes")
	if code != exitOK || !strings.Contains(s.made(), `"overwrite":true`) {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}
}

func TestDatabasesConnectWithoutPassword(t *testing.T) {
	s := newDatabaseServer(t, answer{409, "database_no_password.json"})

	code, _, stderr := runWithAPI(t, s.url, "databases", "connect", "images", "bakery", "--yes")
	if code != exitConflict || !strings.Contains(stderr, "lillamolnet databases rotate-password sp_p_images") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestDatabasesCreateAndConnect(t *testing.T) {
	s := newDatabaseServer(t, answer{201, "database_created.json"}, answer{200, "database_connected.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "databases", "create", "photos", "--connect", "bakery", "--yes")
	if code != exitOK || strings.Count(s.made(), "\n") != 1 || !strings.Contains(s.made(), "PUT /") {
		t.Errorf("exit code = %d, calls %q, stderr %q", code, s.made(), stderr)
	}
	if strings.Contains(stdout+stderr, "postgres://") || !strings.Contains(stdout, "Connected") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}
}

func TestDatabasesDisconnect(t *testing.T) {
	s := newDatabaseServer(t, answer{204, ""}, answer{404, ""})

	code, _, _ := runWithAPI(t, s.url, "databases", "disconnect", "images", "bakery", "--yes")
	if code != exitOK || s.made() != "DELETE /"+imagesDBID+"/apps/"+bakeryID {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}
	code, _, stderr := runWithAPI(t, s.url, "databases", "disconnect", "images", "bakery", "--yes")
	if code != exitNotFound || !strings.Contains(stderr, "not connected") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestDatabasesForbiddenNamesTheScope(t *testing.T) {
	s := newDatabaseServer(t, answer{403, ""})

	code, _, stderr := runWithAPI(t, s.url, "databases", "create", "x", "--yes")
	if code != exitForbidden || !strings.Contains(stderr, "databases:write") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

// The name given to create works, as the platform makes it.
func TestDatabaseName(t *testing.T) {
	for in, want := range map[string]string{
		"storage-example": "storage_example",
		"Images":          "images",
		"my  shop!":       "my_shop",
		"-x-":             "x",
	} {
		if got := databaseName(in); got != want {
			t.Errorf("databaseName(%q) = %q, want %q", in, got, want)
		}
	}

	s := newDatabaseServer(t, answer{204, ""})
	if code, _, stderr := runWithAPI(t, s.url, "databases", "delete", "Images", "--yes"); code != exitOK {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}
