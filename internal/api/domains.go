package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Domain is an app's custom domain (control_plane 085, 096). It is served
// once it is verified with a TXT record named VerificationRecord with the
// value VerificationToken, and the app has been deployed.
type Domain struct {
	ID                 string
	Domain             string
	Verified           bool
	VerifiedAt         *time.Time
	VerificationRecord string
	VerificationToken  string
	// DNSTarget is what the domain's CNAME record should point to, and
	// DNSStatus whether it points to the app: ok, missing, wrong or unknown
	// (control_plane 103). Both are empty from an API before 103.
	DNSTarget string
	DNSStatus string
	// Certificate is whether the domain has a valid certificate: valid,
	// pending or unreachable, and empty until it is verified, or from an API
	// before control_plane 103 step 2.
	Certificate string
}

type domainAttributes struct {
	Domain             string   `json:"domain"`
	Verified           bool     `json:"verified"`
	VerifiedAt         *apiTime `json:"verified_at"`
	VerificationRecord *string  `json:"verification_record"`
	VerificationToken  *string  `json:"verification_token"`
	DNSTarget          *string  `json:"dns_target"`
	DNSStatus          *string  `json:"dns_status"`
	Certificate        *string  `json:"certificate"`
}

func toDomain(r resource[domainAttributes]) Domain {
	a := r.Attributes
	return Domain{
		ID:                 r.ID,
		Domain:             a.Domain,
		Verified:           a.Verified,
		VerifiedAt:         timePtr(a.VerifiedAt),
		VerificationRecord: deref(a.VerificationRecord),
		VerificationToken:  deref(a.VerificationToken),
		DNSTarget:          deref(a.DNSTarget),
		DNSStatus:          deref(a.DNSStatus),
		Certificate:        deref(a.Certificate),
	}
}

// Domains returns an app's custom domains, oldest first.
func (c *Client) Domains(ctx context.Context, appID string) ([]Domain, error) {
	var doc document[[]resource[domainAttributes], struct{}]
	if err := c.get(ctx, []string{"apps", appID, "domains"}, nil, &doc); err != nil {
		return nil, err
	}

	domains := make([]Domain, 0, len(doc.Data))
	for _, r := range doc.Data {
		domains = append(domains, toDomain(r))
	}
	return domains, nil
}

// AddDomain adds a custom domain to the app. A domain that is not valid,
// already in use, or one too many is an *Error with the status 422.
func (c *Client) AddDomain(ctx context.Context, appID, domain string) (Domain, error) {
	body, err := json.Marshal(map[string]any{"data": map[string]any{"attributes": map[string]string{"domain": domain}}})
	if err != nil {
		return Domain{}, err
	}
	return c.domain(ctx, request{method: http.MethodPost, path: []string{"apps", appID, "domains"}, body: body})
}

// CheckDomain checks the domain's TXT record now, and returns the domain when
// it is verified. When the record is not found yet, it is an *Error with the
// code not_verified.
func (c *Client) CheckDomain(ctx context.Context, appID, domainID string) (Domain, error) {
	return c.domain(ctx, request{method: http.MethodPost, path: []string{"apps", appID, "domains", domainID, "check"}})
}

// RemoveDomain removes a custom domain from the app.
func (c *Client) RemoveDomain(ctx context.Context, appID, domainID string) error {
	_, err := c.fetch(ctx, request{
		method: http.MethodDelete, path: []string{"apps", appID, "domains", domainID},
		accept: mediaType, limit: maxDocumentSize,
	})
	return err
}

func (c *Client) domain(ctx context.Context, r request) (Domain, error) {
	var doc document[resource[domainAttributes], struct{}]
	if err := c.document(ctx, r, &doc); err != nil {
		return Domain{}, err
	}
	return toDomain(doc.Data), nil
}
