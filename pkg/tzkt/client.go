// Package tzkt is a minimal client for the TzKT API's delegation operations.
package tzkt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Internal API constants.
const (
	defaultLimit     = 100
	delegationsPath  = "/v1/operations/delegations"
	queryParamLimit  = "limit"
	queryParamSelect = "select"
	// Pin ascending id order instead of relying on TzKT's default: with id.gt + limit only
	// ascending order returns the next contiguous batch, and callers checkpoint on the last id.
	queryParamSortAsc = "sort.asc"
	sortByID          = "id"
	// TzKT also returns operations that were included in a block but failed, or were undone or never
	// run because another one in their batch failed. None of those changed a delegation.
	queryParamStatus = "status"
	statusApplied    = "applied"
	// Select only necessary fields to minimize payload.
	defaultSelectFields = "id,timestamp,amount,sender,level"
)

// Sentinel errors for different failure modes.
var (
	ErrMalformedRequest      = errors.New("malformed request")
	ErrHTTPRequestFailed     = errors.New("http request failed")
	ErrUnexpectedStatus      = errors.New("unexpected HTTP status code")
	ErrMalformedResponseBody = errors.New("malformed response body")
)

// Client represents a Tzkt API client.
type Client struct {
	httpClient *http.Client
	baseURL    string
}

// NewClient creates a new Tzkt API client with explicit dependencies.
func NewClient(httpClient *http.Client, baseURL string) *Client {
	return &Client{
		httpClient: httpClient,
		baseURL:    strings.TrimSuffix(baseURL, "/"), // the path is joined with its own slash
	}
}

// DelegationsRequest selects a batch of delegations. Paging is by id only (id.gt): the stable,
// stateless keyset the scraper resumes from; offsets shift as new delegations arrive.
type DelegationsRequest struct {
	Limit         uint64
	IDGreaterThan *int64 // id.gt filter
}

// Delegation represents a Tezos delegation from Tzkt API.
type Delegation struct {
	ID        int64     `json:"id"`
	Level     int64     `json:"level"`
	Timestamp time.Time `json:"timestamp"`
	Sender    struct {
		Address string `json:"address"`
	} `json:"sender"`
	Amount int64 `json:"amount"`
}

// GetDelegations retrieves applied delegations from the Tzkt API with filtering support.
func (c *Client) GetDelegations(ctx context.Context, req DelegationsRequest) ([]Delegation, error) {
	req.Limit = effectiveLimit(req.Limit)

	httpReq, err := c.buildRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHTTPRequestFailed, err)
	}
	defer func() {
		// Drain response body to enable connection reuse
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %d", ErrUnexpectedStatus, resp.StatusCode)
	}

	var delegations []Delegation
	if err := json.NewDecoder(resp.Body).Decode(&delegations); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformedResponseBody, err)
	}

	return delegations, nil
}

func effectiveLimit(limit uint64) uint64 {
	if limit == 0 {
		return defaultLimit
	}

	return limit
}

func (c *Client) buildRequest(ctx context.Context, req DelegationsRequest) (*http.Request, error) {
	fullURL := c.buildDelegationsURL(req)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformedRequest, err)
	}

	return httpReq, nil
}

func (c *Client) buildDelegationsURL(req DelegationsRequest) string {
	params := url.Values{}
	params.Set(queryParamLimit, strconv.FormatUint(req.Limit, 10))
	params.Set(queryParamSelect, defaultSelectFields)
	params.Set(queryParamSortAsc, sortByID)
	params.Set(queryParamStatus, statusApplied)

	// Add filtering parameters
	if req.IDGreaterThan != nil {
		params.Set("id.gt", strconv.FormatInt(*req.IDGreaterThan, 10))
	}

	return fmt.Sprintf("%s%s?%s", c.baseURL, delegationsPath, params.Encode())
}
