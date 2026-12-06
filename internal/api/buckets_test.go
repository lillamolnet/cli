package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBucketFixturesFollowSpec(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
		fixture      string
	}{
		{"GET", "/api/v1/buckets", 200, "buckets.json"},
		{"POST", "/api/v1/buckets", 202, "bucket_creating.json"},
		{"GET", "/api/v1/buckets/{id}", 200, "bucket_creating.json"},
		{"GET", "/api/v1/buckets/{id}", 200, "bucket_ready.json"},
		{"GET", "/api/v1/buckets/{id}", 200, "bucket_failed.json"},
		{"DELETE", "/api/v1/buckets/{id}", 202, "bucket_deleting.json"},
		{"PUT", "/api/v1/buckets/{id}/apps/{app_id}", 200, "bucket_connected.json"},
		{"POST", "/api/v1/buckets/{id}/rotate_key", 200, "bucket_rotated.json"},
		{"POST", "/api/v1/buckets/{id}/own_key", 201, "bucket_own_key.json"},
	} {
		assertFollowsSpecFor(t, tc.method, tc.path, tc.status, readFixture(t, tc.fixture))
	}
}

func TestBuckets(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "buckets.json")))

	buckets, err := client.Buckets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/api/v1/buckets" || len(buckets) != 2 {
		t.Fatalf("path = %q, buckets = %+v", req.URL.Path, buckets)
	}
	if b := buckets[0]; b.Name != "uploads" || b.SizeBytes != 1572864 || b.ObjectCount != 12 || b.UsageMeasuredAt == nil || b.OwnKey != nil {
		t.Errorf("bucket = %+v", b)
	}
	if key := buckets[1].OwnKey; key == nil || key.Access != AccessRead || key.CreatedAt == nil {
		t.Errorf("own key = %+v", key)
	}
}

// A bucket that is being created has null for most fields.
func TestBucketBeingCreated(t *testing.T) {
	client, _ := server(t, 202, string(readFixture(t, "bucket_creating.json")))

	b, err := client.CreateBucket(context.Background(), "images")
	if err != nil || b.Status != BucketCreating || b.Region != "" || b.SizeBytes != 0 {
		t.Errorf("bucket = %+v, err = %v", b, err)
	}
}

func TestBucketChanges(t *testing.T) {
	ctx := context.Background()

	for _, tc := range []struct {
		name    string
		status  int
		fixture string
		call    func(*Client) error
		request string
		body    map[string]any
	}{
		{"create", 202, "bucket_creating.json",
			func(c *Client) error { _, err := c.CreateBucket(ctx, "images"); return err },
			"POST /api/v1/buckets", map[string]any{"name": "images"}},
		{"delete", 202, "bucket_deleting.json",
			func(c *Client) error { return c.DeleteBucket(ctx, "b1") },
			"DELETE /api/v1/buckets/b1", nil},
		{"delete, already gone", 204, "",
			func(c *Client) error { return c.DeleteBucket(ctx, "b1") },
			"DELETE /api/v1/buckets/b1", nil},
		{"connect", 200, "bucket_connected.json",
			func(c *Client) error { _, err := c.ConnectBucket(ctx, "b1", "a1", false); return err },
			"PUT /api/v1/buckets/b1/apps/a1", map[string]any{"overwrite": false}},
		{"connect with overwrite", 200, "bucket_connected.json",
			func(c *Client) error { _, err := c.ConnectBucket(ctx, "b1", "a1", true); return err },
			"PUT /api/v1/buckets/b1/apps/a1", map[string]any{"overwrite": true}},
		{"disconnect", 204, "",
			func(c *Client) error { return c.DisconnectBucket(ctx, "b1", "a1") },
			"DELETE /api/v1/buckets/b1/apps/a1", nil},
		{"rotate", 200, "bucket_rotated.json",
			func(c *Client) error { _, err := c.RotateBucketKey(ctx, "b1"); return err },
			"POST /api/v1/buckets/b1/rotate_key", nil},
		{"own key", 201, "bucket_own_key.json",
			func(c *Client) error { _, _, err := c.CreateOwnKey(ctx, "b1", AccessRead); return err },
			"POST /api/v1/buckets/b1/own_key", map[string]any{"access": "read"}},
		{"revoke own key", 204, "",
			func(c *Client) error { return c.RevokeOwnKey(ctx, "b1") },
			"DELETE /api/v1/buckets/b1/own_key", nil},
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

			if err := tc.call(client); err != nil {
				t.Fatal(err)
			}
			if request != tc.request {
				t.Errorf("request = %q, want %q", request, tc.request)
			}
			if tc.body == nil {
				if len(sent) != 0 {
					t.Errorf("sent %s", sent)
				}
				return
			}
			var doc struct {
				Data struct {
					Attributes map[string]any `json:"attributes"`
				} `json:"data"`
			}
			_ = json.Unmarshal(sent, &doc)
			got, _ := json.Marshal(doc.Data.Attributes)
			want, _ := json.Marshal(tc.body)
			if string(got) != string(want) {
				t.Errorf("attributes = %s, want %s", got, want)
			}
		})
	}
}
