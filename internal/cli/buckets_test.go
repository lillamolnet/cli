package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	uploadsID = "7b0c3a52-0000-4000-8000-000000000001"
	backupsID = "7b0c3a52-0000-4000-8000-000000000002"
	imagesID  = "7b0c3a52-0000-4000-8000-000000000003"
)

type answer struct {
	status  int
	fixture string
}

// bucketServer answers the lists of apps and buckets, and the answers in turn
// for other calls. The last one repeats. It records the other calls.
type bucketServer struct {
	url   string
	mu    sync.Mutex
	calls []string
}

func newBucketServer(t *testing.T, answers ...answer) *bucketServer {
	t.Helper()
	s := &bucketServer{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps":
			_, _ = w.Write([]byte(fixture(t, "apps_for_status.json")))
			return
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/buckets":
			_, _ = w.Write([]byte(fixture(t, "buckets.json")))
			return
		}

		body, _ := io.ReadAll(r.Body)
		var doc struct {
			Data struct {
				Attributes json.RawMessage `json:"attributes"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &doc)

		s.mu.Lock()
		defer s.mu.Unlock()
		call := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1/buckets")
		s.calls = append(s.calls, strings.TrimSpace(call+" "+string(doc.Data.Attributes)))
		if len(answers) == 0 {
			t.Errorf("unexpected call: %s", call)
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

func (s *bucketServer) made() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.calls, "\n")
}

func noBucketPause(t *testing.T) {
	old := bucketPollPause
	bucketPollPause = time.Millisecond
	t.Cleanup(func() { bucketPollPause = old })
}

func TestBucketsList(t *testing.T) {
	s := newBucketServer(t)

	code, stdout, stderr := runWithAPI(t, s.url, "buckets")
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if code != exitOK || len(lines) != 3 || !strings.HasPrefix(lines[1], "uploads") || !strings.Contains(lines[1], "1.5 MB") ||
		!strings.Contains(lines[2], "read only") {
		t.Errorf("exit code = %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}

	_, stdout, _ = runWithAPI(t, s.url, "buckets", "--json")
	var got []bucketJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != uploadsID || got[0].OwnKey != nil || got[1].OwnKey == nil || got[1].OwnKey.Access != "read" {
		t.Errorf("got %+v", got)
	}
}

func TestBucketsCreate(t *testing.T) {
	noBucketPause(t)

	s := newBucketServer(t, answer{202, "bucket_creating.json"})
	code, stdout, _ := runWithAPI(t, s.url, "buckets", "create", "images", "--yes")
	if code != exitOK || s.made() != `POST  {"name":"images"}` || !strings.Contains(stdout, "is being created") {
		t.Errorf("exit code = %d, calls %q, stdout %q", code, s.made(), stdout)
	}

	// --wait asks until it is ready, also past a short outage.
	s = newBucketServer(t, answer{202, "bucket_creating.json"}, answer{200, "bucket_creating.json"},
		answer{503, ""}, answer{200, "bucket_ready.json"})
	code, stdout, stderr := runWithAPI(t, s.url, "buckets", "create", "images", "--wait", "--yes", "--json")
	var got bucketJSON
	if err := json.Unmarshal([]byte(stdout), &got); code != exitOK || err != nil || got.Status != "ready" || *got.Region != "fr-par" {
		t.Errorf("exit code = %d, err %v, got %+v, stderr %q", code, err, got, stderr)
	}
	if n := strings.Count(s.made(), "GET /"+imagesID); n != 3 {
		t.Errorf("asked %d times", n)
	}
}

// A bucket that is not ready prints one JSON value and says why on stderr.
func TestBucketsCreateThatDoesNotGetReady(t *testing.T) {
	noBucketPause(t)

	for _, tc := range []struct {
		fixture, status, stderr string
		code                    int
	}{
		{"bucket_failed.json", "error", "could not be created", exitError},
		{"bucket_creating.json", "creating", "gave up waiting", exitTimeout},
	} {
		s := newBucketServer(t, answer{202, "bucket_creating.json"}, answer{200, tc.fixture})
		code, stdout, stderr := runWithAPI(t, s.url, "buckets", "create", "images", "--wait", "--timeout", "50ms", "--yes", "--json")

		var got bucketJSON
		if err := json.Unmarshal([]byte(stdout), &got); err != nil || got.Status != tc.status {
			t.Errorf("err %v, stdout %q", err, stdout)
		}
		if code != tc.code || !strings.Contains(stderr, tc.stderr) {
			t.Errorf("exit code = %d, stderr %q", code, stderr)
		}
	}
}

func TestBucketsConnect(t *testing.T) {
	s := newBucketServer(t, answer{200, "bucket_connected.json"})

	code, stdout, _ := runWithAPI(t, s.url, "buckets", "connect", "uploads", "bakery", "--yes")
	if code != exitOK || s.made() != "PUT /"+uploadsID+"/apps/"+bakeryID+` {"overwrite":false}` {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}
	if !strings.Contains(stdout, "AWS_SECRET_ACCESS_KEY") || !strings.Contains(stdout, "lillamolnet deploy bakery") {
		t.Errorf("stdout = %q", stdout)
	}
}

// --yes alone never overwrites.
func TestBucketsConnectDoesNotOverwrite(t *testing.T) {
	s := newBucketServer(t, answer{409, "bucket_env_vars_exist.json"}, answer{200, "bucket_connected.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "buckets", "connect", "uploads", "bakery", "--yes", "--json")
	for _, want := range []string{"AWS_REGION, AWS_SECRET_ACCESS_KEY", "Nothing was changed", "--overwrite"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr has no %q: %q", want, stderr)
		}
	}
	if code != exitConflict || !strings.Contains(stdout, `"code":"conflict"`) || strings.Contains(s.made(), "true") {
		t.Errorf("exit code = %d, stdout %q, calls %q", code, stdout, s.made())
	}

	code, _, _ = runWithAPI(t, s.url, "buckets", "connect", "uploads", "bakery", "--overwrite", "--yes")
	if code != exitOK || !strings.HasSuffix(s.made(), `{"overwrite":true}`) {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}
}

func TestBucketsDisconnect(t *testing.T) {
	s := newBucketServer(t, answer{204, ""}, answer{404, ""})

	code, _, _ := runWithAPI(t, s.url, "buckets", "disconnect", "uploads", "bakery", "--yes")
	if code != exitOK || s.made() != "DELETE /"+uploadsID+"/apps/"+bakeryID {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}

	code, _, stderr := runWithAPI(t, s.url, "buckets", "disconnect", "uploads", "bakery", "--yes")
	if code != exitNotFound || !strings.Contains(stderr, "uploads is not connected to bakery") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestBucketsRotateKey(t *testing.T) {
	s := newBucketServer(t, answer{200, "bucket_rotated.json"})

	code, stdout, _ := runWithAPI(t, s.url, "buckets", "rotate-key", "uploads", "--yes")
	if code != exitOK || s.made() != "POST /"+uploadsID+"/rotate_key" || !strings.Contains(stdout, "lillamolnet deploy bakery") {
		t.Errorf("exit code = %d, calls %q, stdout %q", code, s.made(), stdout)
	}

	_, stdout, _ = runWithAPI(t, s.url, "buckets", "rotate-key", "uploads", "--yes", "--json")
	if !strings.Contains(stdout, `"updated_apps":["bakery"]`) {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestBucketsKeyCreate(t *testing.T) {
	s := newBucketServer(t, answer{201, "bucket_own_key.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "buckets", "key", "create", "uploads", "--yes")
	if code != exitOK || s.made() != "POST /"+uploadsID+`/own_key {"access":"read"}` {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}
	if !strings.Contains(stdout, "own-s3cret") || strings.Contains(stderr, "own-s3cret") || !strings.Contains(stderr, "cannot be shown again") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}

	runWithAPI(t, s.url, "buckets", "key", "create", "uploads", "--write", "--yes")
	if !strings.HasSuffix(s.made(), `{"access":"read_write"}`) {
		t.Errorf("calls %q", s.made())
	}
}

// stdout goes to rclone.conf, so it holds the section and nothing else.
func TestBucketsKeyCreateForRclone(t *testing.T) {
	s := newBucketServer(t, answer{201, "bucket_own_key.json"})

	code, stdout, stderr := runWithAPI(t, s.url, "buckets", "key", "create", "uploads", "--rclone", "--yes")
	want := `
[lillamolnet-uploads]
type = s3
provider = Scaleway
access_key_id = SCWOWNKEY00000000000
secret_access_key = own-s3cret
region = fr-par
endpoint = https://s3.fr-par.scw.cloud
no_check_bucket = true
`
	if code != exitOK || stdout != want {
		t.Errorf("exit code = %d, stdout:\n%s", code, stdout)
	}
	if strings.Contains(stderr, "own-s3cret") || !strings.Contains(stderr, "rclone copy lillamolnet-uploads:lm-uploads-0a1b2c3d ./uploads") {
		t.Errorf("stderr = %q", stderr)
	}

	if code, _, _ := runWithAPI(t, s.url, "buckets", "key", "create", "uploads", "--rclone", "--json", "--yes"); code != exitUsage {
		t.Errorf("with --json: exit code = %d", code)
	}
}

func TestBucketsKeyRevoke(t *testing.T) {
	s := newBucketServer(t, answer{204, ""})

	code, _, _ := runWithAPI(t, s.url, "buckets", "key", "revoke", "backups", "--yes")
	if code != exitOK || s.made() != "DELETE /"+backupsID+"/own_key" {
		t.Errorf("exit code = %d, calls %q", code, s.made())
	}

	code, _, stderr := runWithAPI(t, s.url, "buckets", "key", "revoke", "uploads", "--yes")
	if code != exitNotFound || !strings.Contains(stderr, "has no key of your own") {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestBucketsDelete(t *testing.T) {
	// By name, id and the name in S3.
	for _, ref := range []string{"uploads", uploadsID, "lm-uploads-0a1b2c3d"} {
		s := newBucketServer(t, answer{202, "bucket_deleting.json"})
		code, _, _ := runWithAPI(t, s.url, "buckets", "delete", ref, "--yes")
		if code != exitOK || s.made() != "DELETE /"+uploadsID {
			t.Errorf("%s: exit code = %d, calls %q", ref, code, s.made())
		}
	}

	s := newBucketServer(t)
	if code, _, stderr := runWithAPI(t, s.url, "buckets", "delete", "nope", "--yes"); code != exitNotFound || !strings.Contains(stderr, `no bucket "nope"`) {
		t.Errorf("exit code = %d, stderr %q", code, stderr)
	}
}

func TestBucketsConflicts(t *testing.T) {
	for _, tc := range []struct {
		fixture string
		args    []string
		stderr  string
	}{
		{"bucket_has_apps.json", []string{"delete", "uploads"}, "lillamolnet buckets disconnect uploads bakery"},
		{"bucket_not_ready.json", []string{"rotate-key", "uploads"}, "uploads is not ready"},
		{"bucket_own_key_exists.json", []string{"key", "create", "uploads"}, "lillamolnet buckets key revoke uploads"},
	} {
		s := newBucketServer(t, answer{409, tc.fixture})
		code, _, stderr := runWithAPI(t, s.url, append([]string{"buckets"}, append(tc.args, "--yes")...)...)
		if code != exitConflict || !strings.Contains(stderr, tc.stderr) {
			t.Errorf("%s: exit code = %d, stderr %q", tc.fixture, code, stderr)
		}
	}
}

// Every change asks in a terminal, and needs --yes without one.
func TestBucketsChangesAsk(t *testing.T) {
	for _, args := range [][]string{
		{"create", "images"},
		{"delete", "uploads"},
		{"connect", "uploads", "bakery"},
		{"connect", "uploads", "bakery", "--overwrite"},
		{"disconnect", "uploads", "bakery"},
		{"rotate-key", "uploads"},
		{"key", "create", "uploads"},
		{"key", "revoke", "backups"},
	} {
		s := newBucketServer(t)
		args = append([]string{"buckets"}, args...)

		if code, _, stderr := runWithInput(t, s.url, "", false, args...); code != exitUsage || !strings.Contains(stderr, "--yes") {
			t.Errorf("%v without a terminal: exit code = %d, stderr %q", args, code, stderr)
		}
		if code, _, stderr := runWithInput(t, s.url, "n\n", true, args...); code != exitError || !strings.Contains(stderr, "[y/N]") {
			t.Errorf("%v answered no: exit code = %d, stderr %q", args, code, stderr)
		}
		if s.made() != "" {
			t.Errorf("%v made calls: %s", args, s.made())
		}
	}
}

func TestBucketsUsageErrors(t *testing.T) {
	s := newBucketServer(t)
	for _, args := range [][]string{
		{"buckets", "nope"},
		{"buckets", "create"},
		{"buckets", "create", "images", "--timeout", "0s", "--yes"},
		{"buckets", "connect", "uploads", "--yes"},
		{"buckets", "key"},
		{"buckets", "key", "nope"},
	} {
		if code, _, _ := runWithAPI(t, s.url, args...); code != exitUsage {
			t.Errorf("%v: exit code = %d, want %d", args, code, exitUsage)
		}
	}
}

func TestBucketsErrors(t *testing.T) {
	testAPIErrors(t, "buckets")
	testAPIErrors(t, "buckets", "create", "images", "--yes")
	testAPIErrors(t, "buckets", "connect", "uploads", "bakery", "--yes")
	testAPIErrors(t, "buckets", "key", "create", "uploads", "--yes")
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1572864: "1.5 MB", 5 << 40: "5.0 TB", 5000 << 40: "5000.0 TB"} {
		if got := formatBytes(n); got != want {
			t.Errorf("%d = %q, want %q", n, got, want)
		}
	}
}
