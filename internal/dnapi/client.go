// Package dnapi is a minimal client for the Defined Networking API.
//
// It uses only GET /v2/hosts. The v1 endpoint must not be used: it returns
// HTTP 200 with an empty data array for hosts on v2 (dual-stack) networks,
// which is indistinguishable from a network with no hosts.
package dnapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultBaseURL is the production Defined Networking API endpoint.
const DefaultBaseURL = "https://api.defined.net"

const pageSize = 100

// maxPages bounds the pagination loop so a misbehaving API (e.g. one that
// always reports hasNextPage) cannot spin forever.
const maxPages = 1000

// Host is a Defined Networking host, trimmed to the fields this tool uses.
type Host struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	IPAddresses  []string `json:"ipAddresses"`
	Tags         []string `json:"tags"`
	RoleID       string   `json:"roleID"`
	IsBlocked    bool     `json:"isBlocked"`
	IsLighthouse bool     `json:"isLighthouse"`
	IsRelay      bool     `json:"isRelay"`
	Metadata     struct {
		LastSeenAt string `json:"lastSeenAt"`
	} `json:"metadata"`
}

type hostsResponse struct {
	Data     []Host `json:"data"`
	Metadata struct {
		HasNextPage bool   `json:"hasNextPage"`
		NextCursor  string `json:"nextCursor"`
	} `json:"metadata"`
}

// Client calls the Defined Networking API.
type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

// NewClient returns a Client for the production API.
func NewClient(token string) *Client {
	return &Client{
		BaseURL:    DefaultBaseURL,
		Token:      token,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// ListHosts fetches all hosts, following cursor pagination.
func (c *Client) ListHosts(ctx context.Context) ([]Host, error) {
	var hosts []Host
	cursor := ""
	for page := 0; ; page++ {
		if page >= maxPages {
			return nil, fmt.Errorf("giving up after %d pages: API keeps reporting more", maxPages)
		}
		resp, err := c.listPage(ctx, cursor)
		if err != nil {
			return nil, err
		}
		hosts = append(hosts, resp.Data...)
		if !resp.Metadata.HasNextPage {
			return hosts, nil
		}
		if resp.Metadata.NextCursor == "" {
			return nil, fmt.Errorf("API reported hasNextPage without a nextCursor")
		}
		cursor = resp.Metadata.NextCursor
	}
}

func (c *Client) listPage(ctx context.Context, cursor string) (*hostsResponse, error) {
	q := url.Values{"pageSize": {fmt.Sprint(pageSize)}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	u := c.BaseURL + "/v2/hosts?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")

	res, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET /v2/hosts: %w", err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("GET /v2/hosts: reading response: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /v2/hosts: %s: %s", res.Status, truncate(body, 200))
	}

	var parsed hostsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("GET /v2/hosts: parsing response: %w", err)
	}
	return &parsed, nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}
