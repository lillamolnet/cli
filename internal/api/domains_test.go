package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

const pendingDomainID = "d0a10000-0000-4000-8000-000000000002"

func TestDomainFixturesFollowSpec(t *testing.T) {
	assertFollowsSpecFor(t, http.MethodGet, "/api/v1/apps/{app_id}/domains", 200, readFixture(t, "domains.json"))
	assertFollowsSpecFor(t, http.MethodPost, "/api/v1/apps/{app_id}/domains", 201, readFixture(t, "domain_added.json"))
	assertFollowsSpecFor(t, http.MethodPost, "/api/v1/apps/{app_id}/domains/{id}/check", 200, readFixture(t, "domain_verified.json"))
}

func TestDomains(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "domains.json")))

	domains, err := client.Domains(context.Background(), bakeryID)
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/api/v1/apps/"+bakeryID+"/domains" {
		t.Errorf("path = %s", req.URL.Path)
	}
	if len(domains) != 2 || !domains[0].Verified || domains[0].VerifiedAt == nil || domains[1].Verified {
		t.Fatalf("domains = %+v", domains)
	}
	if domains[1].VerificationRecord != "_lillamolnet-challenge.www.bakery.example" ||
		domains[1].VerificationToken != "a2b4c6d8e2f4g6h8j2k4m6n8p2" {
		t.Errorf("pending = %+v", domains[1])
	}
}

func TestAddDomain(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(data)
		w.WriteHeader(201)
		_, _ = w.Write(readFixture(t, "domain_added.json"))
	}))
	t.Cleanup(srv.Close)
	client, _ := New(srv.URL, "key", "dev")

	domain, err := client.AddDomain(context.Background(), bakeryID, "www.bakery.example")
	if err != nil {
		t.Fatal(err)
	}
	if got != `POST /api/v1/apps/`+bakeryID+`/domains {"data":{"attributes":{"domain":"www.bakery.example"}}}` {
		t.Errorf("request = %s", got)
	}
	if domain.ID != pendingDomainID || domain.Verified {
		t.Errorf("domain = %+v", domain)
	}
}

func TestCheckDomain(t *testing.T) {
	client, req := server(t, 200, string(readFixture(t, "domain_verified.json")))

	domain, err := client.CheckDomain(context.Background(), bakeryID, pendingDomainID)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodPost || req.URL.Path != "/api/v1/apps/"+bakeryID+"/domains/"+pendingDomainID+"/check" {
		t.Errorf("request = %s %s", req.Method, req.URL.Path)
	}
	if !domain.Verified {
		t.Errorf("domain = %+v", domain)
	}
}

func TestRemoveDomain(t *testing.T) {
	client, req := server(t, 204, "")

	if err := client.RemoveDomain(context.Background(), bakeryID, pendingDomainID); err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodDelete || req.URL.Path != "/api/v1/apps/"+bakeryID+"/domains/"+pendingDomainID {
		t.Errorf("request = %s %s", req.Method, req.URL.Path)
	}
}
