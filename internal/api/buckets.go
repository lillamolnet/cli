package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// The statuses of a bucket. It is created and deleted in the background.
const (
	BucketCreating = "creating"
	BucketReady    = "ready"
	BucketDeleting = "deleting"
	BucketError    = "error"
)

// What a key of the user's own may do.
const (
	AccessRead      = "read"
	AccessReadWrite = "read_write"
)

// bucketTimeout is for changes that the API makes at the storage provider
// while the client waits.
const bucketTimeout = time.Minute

// Bucket is a bucket in the object storage. The key that connected apps use
// is never in the API.
type Bucket struct {
	ID   string
	Name string
	// BucketName is the name S3 clients use. It is unique at the provider.
	BucketName string
	Status     string
	// Region and Endpoint are empty until the bucket is ready.
	Region   string
	Endpoint string
	// SizeBytes and ObjectCount are measured every night.
	SizeBytes       int64
	ObjectCount     int64
	UsageMeasuredAt *time.Time
	KeyRotatedAt    *time.Time
	// OwnKey is the user's own key, or nil.
	OwnKey     *OwnKey
	InsertedAt time.Time
	UpdatedAt  time.Time
}

// OwnKey is the user's own key to a bucket, without the secret.
type OwnKey struct {
	ID        string
	Access    string
	CreatedAt *time.Time
}

// AppRef names an app in an answer about a bucket.
type AppRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Subdomain string `json:"subdomain"`
}

type bucketAttributes struct {
	Name            string   `json:"name"`
	BucketName      string   `json:"bucket_name"`
	Status          string   `json:"status"`
	Region          string   `json:"region"`
	Endpoint        string   `json:"endpoint"`
	SizeBytes       int64    `json:"size_bytes"`
	ObjectCount     int64    `json:"object_count"`
	UsageMeasuredAt *apiTime `json:"usage_measured_at"`
	RotatedAt       *apiTime `json:"rotated_at"`
	OwnKeyID        string   `json:"own_key_id"`
	OwnKeyAccess    string   `json:"own_key_access"`
	OwnKeyCreatedAt *apiTime `json:"own_key_created_at"`
	InsertedAt      apiTime  `json:"inserted_at"`
	UpdatedAt       apiTime  `json:"updated_at"`
}

func toBucket(r resource[bucketAttributes]) Bucket {
	a := r.Attributes
	b := Bucket{
		ID: r.ID, Name: a.Name, BucketName: a.BucketName, Status: a.Status,
		Region: a.Region, Endpoint: a.Endpoint,
		SizeBytes: a.SizeBytes, ObjectCount: a.ObjectCount,
		UsageMeasuredAt: timePtr(a.UsageMeasuredAt), KeyRotatedAt: timePtr(a.RotatedAt),
		InsertedAt: a.InsertedAt.Time, UpdatedAt: a.UpdatedAt.Time,
	}
	if a.OwnKeyID != "" {
		b.OwnKey = &OwnKey{ID: a.OwnKeyID, Access: a.OwnKeyAccess, CreatedAt: timePtr(a.OwnKeyCreatedAt)}
	}
	return b
}

// Buckets returns the user's buckets, newest first.
func (c *Client) Buckets(ctx context.Context) ([]Bucket, error) {
	var doc document[[]resource[bucketAttributes], struct{}]
	if err := c.get(ctx, []string{"buckets"}, nil, &doc); err != nil {
		return nil, err
	}

	buckets := make([]Bucket, 0, len(doc.Data))
	for _, r := range doc.Data {
		buckets = append(buckets, toBucket(r))
	}
	return buckets, nil
}

// Bucket returns the bucket with the id.
func (c *Client) Bucket(ctx context.Context, id string) (Bucket, error) {
	var doc document[resource[bucketAttributes], struct{}]
	if err := c.get(ctx, []string{"buckets", id}, nil, &doc); err != nil {
		return Bucket{}, err
	}
	return toBucket(doc.Data), nil
}

// CreateBucket creates a bucket. It is creating until the platform is done.
func (c *Client) CreateBucket(ctx context.Context, name string) (Bucket, error) {
	var doc document[resource[bucketAttributes], struct{}]
	err := c.changeBucket(ctx, http.MethodPost, []string{"buckets"}, map[string]any{"name": name}, &doc)
	return toBucket(doc.Data), err
}

// DeleteBucket starts deleting the bucket and all of its files. While apps
// are connected it is an *Error with the code bucket_connected.
func (c *Client) DeleteBucket(ctx context.Context, id string) error {
	return c.removeFromBucket(ctx, "buckets", id)
}

// ConnectBucket sets the bucket's variables on the app, and returns their
// keys. When the app already has some with other values nothing is changed,
// and it is an *Error with the code env_vars_exist, unless overwrite is true.
func (c *Client) ConnectBucket(ctx context.Context, id, appID string, overwrite bool) ([]string, error) {
	var doc document[resource[bucketAttributes], struct {
		Keys []string `json:"keys"`
	}]
	err := c.changeBucket(ctx, http.MethodPut, []string{"buckets", id, "apps", appID},
		map[string]any{"overwrite": overwrite}, &doc)
	return doc.Meta.Keys, err
}

// DisconnectBucket removes the bucket's variables from the app.
func (c *Client) DisconnectBucket(ctx context.Context, id, appID string) error {
	return c.removeFromBucket(ctx, "buckets", id, "apps", appID)
}

// RotateBucketKey replaces the key that connected apps use, and returns the
// apps that got the new one. They use it after their next deploy.
func (c *Client) RotateBucketKey(ctx context.Context, id string) ([]AppRef, error) {
	var doc document[resource[bucketAttributes], struct {
		UpdatedApps []AppRef `json:"updated_apps"`
	}]
	err := c.changeBucket(ctx, http.MethodPost, []string{"buckets", id, "rotate_key"}, nil, &doc)
	return doc.Meta.UpdatedApps, err
}

// CreateOwnKey creates the user's own key to the bucket, and returns the
// bucket and the secret, which the API only gives once.
func (c *Client) CreateOwnKey(ctx context.Context, id, access string) (Bucket, string, error) {
	var doc document[resource[bucketAttributes], struct {
		SecretAccessKey string `json:"secret_access_key"`
	}]
	err := c.changeBucket(ctx, http.MethodPost, []string{"buckets", id, "own_key"},
		map[string]any{"access": access}, &doc)
	return toBucket(doc.Data), doc.Meta.SecretAccessKey, err
}

// RevokeOwnKey revokes the user's own key to the bucket.
func (c *Client) RevokeOwnKey(ctx context.Context, id string) error {
	return c.removeFromBucket(ctx, "buckets", id, "own_key")
}

func (c *Client) changeBucket(ctx context.Context, method string, path []string, attributes map[string]any, out any) error {
	r := request{method: method, path: path, timeout: bucketTimeout}
	if attributes != nil {
		body, err := json.Marshal(map[string]any{"data": map[string]any{"type": "bucket", "attributes": attributes}})
		if err != nil {
			return err
		}
		r.body = body
	}
	return c.document(ctx, r, out)
}

func (c *Client) removeFromBucket(ctx context.Context, path ...string) error {
	_, err := c.fetch(ctx, request{
		method: http.MethodDelete, path: path, accept: mediaType, limit: maxDocumentSize, timeout: bucketTimeout,
	})
	return err
}
