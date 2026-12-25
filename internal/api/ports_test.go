package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

const portID = "90770000-0000-4000-8000-000000000001"

func TestPortFixturesFollowSpec(t *testing.T) {
	assertFollowsSpecFor(t, http.MethodGet, "/api/v1/apps/{app_id}/ports", 200, readFixture(t, "ports.json"))
	assertFollowsSpecFor(t, http.MethodPost, "/api/v1/apps/{app_id}/ports", 201, readFixture(t, "port_added.json"))
}

func TestPorts(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "ports.json")))

	ports, err := client.Ports(context.Background(), bakeryID)
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/api/v1/apps/"+bakeryID+"/ports" {
		t.Errorf("path = %s", req.URL.Path)
	}
	want := Port{ID: portID, Protocol: "tcp", ContainerPort: 5432, PublicPort: 20007, Address: "bakery.lillamolnet.se:20007"}
	if len(ports) != 1 || ports[0] != want {
		t.Errorf("ports = %+v", ports)
	}
}

func TestAddPort(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(data)
		w.WriteHeader(201)
		_, _ = w.Write(readFixture(t, "port_added.json"))
	}))
	t.Cleanup(srv.Close)
	client, _ := New(srv.URL, "key", "dev")

	port, err := client.AddPort(context.Background(), bakeryID, 5432)
	if err != nil {
		t.Fatal(err)
	}
	if got != `POST /api/v1/apps/`+bakeryID+`/ports {"data":{"attributes":{"container_port":5432}}}` {
		t.Errorf("request = %s", got)
	}
	if port.PublicPort != 20007 || port.Address != "bakery.lillamolnet.se:20007" {
		t.Errorf("port = %+v", port)
	}
}

func TestRemovePort(t *testing.T) {
	client, req := server(t, 204, "")

	if err := client.RemovePort(context.Background(), bakeryID, portID); err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodDelete || req.URL.Path != "/api/v1/apps/"+bakeryID+"/ports/"+portID {
		t.Errorf("request = %s %s", req.Method, req.URL.Path)
	}
}
