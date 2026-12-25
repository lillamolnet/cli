package api

import (
	"context"
	"encoding/json"
	"net/http"
)

// Port is an app's public TCP port (control_plane 034, 085). Clients connect
// to Address, and the traffic reaches ContainerPort in the app's container.
type Port struct {
	ID            string
	Protocol      string
	ContainerPort int
	PublicPort    int
	Address       string
}

type portAttributes struct {
	Protocol      string  `json:"protocol"`
	ContainerPort int     `json:"container_port"`
	PublicPort    int     `json:"public_port"`
	Address       *string `json:"address"`
}

func toPort(r resource[portAttributes]) Port {
	a := r.Attributes
	return Port{
		ID:            r.ID,
		Protocol:      a.Protocol,
		ContainerPort: a.ContainerPort,
		PublicPort:    a.PublicPort,
		Address:       deref(a.Address),
	}
}

// Ports returns an app's public TCP ports.
func (c *Client) Ports(ctx context.Context, appID string) ([]Port, error) {
	var doc document[[]resource[portAttributes], struct{}]
	if err := c.get(ctx, []string{"apps", appID, "ports"}, nil, &doc); err != nil {
		return nil, err
	}

	ports := make([]Port, 0, len(doc.Data))
	for _, r := range doc.Data {
		ports = append(ports, toPort(r))
	}
	return ports, nil
}

// AddPort opens a public TCP port to the port in the app's container. The
// platform chooses the public port. One port too many is an *Error with the
// code quota_exceeded, and no free port one with no_free_port.
func (c *Client) AddPort(ctx context.Context, appID string, containerPort int) (Port, error) {
	body, err := json.Marshal(map[string]any{"data": map[string]any{"attributes": map[string]int{"container_port": containerPort}}})
	if err != nil {
		return Port{}, err
	}

	var doc document[resource[portAttributes], struct{}]
	r := request{method: http.MethodPost, path: []string{"apps", appID, "ports"}, body: body}
	if err := c.document(ctx, r, &doc); err != nil {
		return Port{}, err
	}
	return toPort(doc.Data), nil
}

// RemovePort closes a public TCP port.
func (c *Client) RemovePort(ctx context.Context, appID, portID string) error {
	_, err := c.fetch(ctx, request{
		method: http.MethodDelete, path: []string{"apps", appID, "ports", portID},
		accept: mediaType, limit: maxDocumentSize,
	})
	return err
}
