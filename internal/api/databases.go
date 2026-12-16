package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// The statuses of a database. A database the platform could not create is
// never listed.
const (
	DatabaseCreating = "creating"
	DatabaseReady    = "ready"
	DatabaseDisabled = "disabled"
)

// databaseTimeout is for changes that the API makes on the database server
// while the client waits.
const databaseTimeout = 2 * time.Minute

// Database is a Postgres database. Its password is not stored, and is only in
// the answers when it is created and when the password is changed.
type Database struct {
	ID       string
	Name     string
	Status   string
	Host     string
	Port     int
	Username string
	SSLMode  string
	// SizeBytes is measured every night, and nil until then.
	SizeBytes      *int64
	SizeMeasuredAt *time.Time
	StorageLimitMB int64
	RotatedAt      *time.Time
	InsertedAt     time.Time
	UpdatedAt      time.Time
}

// DatabaseSecret is what the API shows once: the password and the URI with
// it.
type DatabaseSecret struct {
	Password      string `json:"password"`
	ConnectionURI string `json:"connection_uri"`
}

type databaseAttributes struct {
	Name           string   `json:"name"`
	Status         string   `json:"status"`
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	Username       string   `json:"username"`
	SSLMode        string   `json:"sslmode"`
	SizeBytes      *int64   `json:"size_bytes"`
	SizeMeasuredAt *apiTime `json:"size_measured_at"`
	StorageLimitMB int64    `json:"storage_limit_mb"`
	RotatedAt      *apiTime `json:"rotated_at"`
	InsertedAt     apiTime  `json:"inserted_at"`
	UpdatedAt      apiTime  `json:"updated_at"`
}

func toDatabase(r resource[databaseAttributes]) Database {
	a := r.Attributes
	return Database{
		ID: r.ID, Name: a.Name, Status: a.Status, Host: a.Host, Port: a.Port,
		Username: a.Username, SSLMode: a.SSLMode, SizeBytes: a.SizeBytes,
		SizeMeasuredAt: timePtr(a.SizeMeasuredAt), StorageLimitMB: a.StorageLimitMB,
		RotatedAt:  timePtr(a.RotatedAt),
		InsertedAt: a.InsertedAt.Time, UpdatedAt: a.UpdatedAt.Time,
	}
}

// Databases returns the user's databases, newest first.
func (c *Client) Databases(ctx context.Context) ([]Database, error) {
	var doc document[[]resource[databaseAttributes], struct{}]
	if err := c.get(ctx, []string{"databases"}, nil, &doc); err != nil {
		return nil, err
	}

	databases := make([]Database, 0, len(doc.Data))
	for _, r := range doc.Data {
		databases = append(databases, toDatabase(r))
	}
	return databases, nil
}

// CreateDatabase creates a database on a server the platform chooses, and
// returns when it is ready. An empty name gives a random one. The limit is an
// *Error with the code database_limit_reached.
func (c *Client) CreateDatabase(ctx context.Context, name string) (Database, DatabaseSecret, error) {
	var attributes map[string]any
	if name != "" {
		attributes = map[string]any{"name": name}
	}
	var doc document[resource[databaseAttributes], DatabaseSecret]
	err := c.changeDatabase(ctx, http.MethodPost, []string{"databases"}, attributes, &doc)
	return toDatabase(doc.Data), doc.Meta, err
}

// DeleteDatabase deletes the database and everything in it, at once.
func (c *Client) DeleteDatabase(ctx context.Context, id string) error {
	_, err := c.fetch(ctx, request{
		method: http.MethodDelete, path: []string{"databases", id}, accept: mediaType,
		limit: maxDocumentSize, timeout: databaseTimeout,
	})
	return err
}

// RotateDatabasePassword gives the database a new password, and returns it.
// The old one stops working at once.
func (c *Client) RotateDatabasePassword(ctx context.Context, id string) (Database, DatabaseSecret, error) {
	var doc document[resource[databaseAttributes], DatabaseSecret]
	err := c.changeDatabase(ctx, http.MethodPost, []string{"databases", id, "rotate_password"}, nil, &doc)
	return toDatabase(doc.Data), doc.Meta, err
}

func (c *Client) changeDatabase(ctx context.Context, method string, path []string, attributes map[string]any, out any) error {
	r := request{method: method, path: path, timeout: databaseTimeout}
	if attributes != nil {
		body, err := json.Marshal(map[string]any{"data": map[string]any{"type": "database", "attributes": attributes}})
		if err != nil {
			return err
		}
		r.body = body
	}
	return c.document(ctx, r, out)
}
