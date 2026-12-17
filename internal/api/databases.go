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

// Database is a Postgres database. Its password is stored encrypted, so that
// apps can be connected, and is only in the answers when it is created and
// when the password is changed.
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
	// UpdatedApps are the connected apps that got the new URL, after a new
	// password. They use it after their next deploy.
	UpdatedApps []AppRef `json:"updated_apps"`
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
// The old one stops working at once. Connected apps get the new URL, and are
// in the secret's UpdatedApps.
func (c *Client) RotateDatabasePassword(ctx context.Context, id string) (Database, DatabaseSecret, error) {
	var doc document[resource[databaseAttributes], DatabaseSecret]
	err := c.changeDatabase(ctx, http.MethodPost, []string{"databases", id, "rotate_password"}, nil, &doc)
	return toDatabase(doc.Data), doc.Meta, err
}

// ConnectOptions choose the variables that connect sets.
type ConnectOptions struct {
	// Overwrite replaces variables that the app has for something else.
	Overwrite bool
	// EnvKey is the name of the variable with the URL, DATABASE_URL if empty.
	EnvKey string
	// PGVars also sets PGHOST, PGPORT, PGUSER, PGPASSWORD, PGDATABASE and
	// PGSSLMODE.
	PGVars bool
}

// ConnectDatabase gives the app the connection URL, and returns the keys it
// set. When the app has some of them for something else nothing is changed,
// and it is an *Error with the code env_vars_exist, unless Overwrite is set.
// A database without a stored password is an *Error with the code
// no_password.
func (c *Client) ConnectDatabase(ctx context.Context, id, appID string, opts ConnectOptions) ([]string, error) {
	attributes := map[string]any{"overwrite": opts.Overwrite}
	if opts.EnvKey != "" {
		attributes["env_key"] = opts.EnvKey
	}
	if opts.PGVars {
		attributes["pg_vars"] = true
	}
	var doc document[resource[databaseAttributes], struct {
		Keys []string `json:"keys"`
	}]
	err := c.changeDatabase(ctx, http.MethodPut, []string{"databases", id, "apps", appID}, attributes, &doc)
	return doc.Meta.Keys, err
}

// DisconnectDatabase removes DATABASE_URL from a connected app.
func (c *Client) DisconnectDatabase(ctx context.Context, id, appID string) error {
	_, err := c.fetch(ctx, request{
		method: http.MethodDelete, path: []string{"databases", id, "apps", appID}, accept: mediaType,
		limit: maxDocumentSize, timeout: databaseTimeout,
	})
	return err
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
