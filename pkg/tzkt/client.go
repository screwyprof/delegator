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
	levelHeader      = "Tzkt-Level"
	queryParamLimit  = "limit"
	queryParamSelect = "select"
	// Pin ascending level order instead of relying on TzKT's default: with level.gt + limit only
	// ascending order returns the next contiguous batch, and callers checkpoint on the last level.
	queryParamSortAsc = "sort.asc"
	sortByLevel       = "level"
	// TzKT also returns operations that were included in a block but failed, or were undone or never
	// run because another one in their batch failed. None of those changed a delegation.
	queryParamStatus = "status"
	statusApplied    = "applied"
	// Select only necessary fields to minimize payload.
	defaultSelectFields = "id,timestamp,amount,sender,level"
)

// MaxLimit is the most delegations TzKT returns per request; it answers a larger limit with 400.
const MaxLimit = 10000

// Sentinel errors for different failure modes.
var (
	ErrMalformedRequest      = errors.New("malformed request")
	ErrHTTPRequestFailed     = errors.New("http request failed")
	ErrUnexpectedStatus      = errors.New("unexpected HTTP status code")
	ErrMalformedResponseBody = errors.New("malformed response body")
	ErrUnknownLevel          = errors.New("response does not say which block level it is from")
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

// DelegationsRequest selects a batch of delegations by block level, the one position in the chain
// that stays put: offsets shift as delegations arrive, and TzKT has renumbered its ids more than once.
type DelegationsRequest struct {
	Limit            uint64
	LevelGreaterThan *int64 // level.gt filter
	LevelAtMost      *int64 // level.le filter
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

// DelegationsPage is one response from TzKT.
type DelegationsPage struct {
	Delegations []Delegation
	// HeadLevel is the newest block the server that answered had. TzKT's servers aren't always equally
	// up to date, so how final these delegations are can only be judged by this, not by another response.
	HeadLevel int64
}

// GetDelegations retrieves applied delegations from the Tzkt API with filtering support.
func (c *Client) GetDelegations(ctx context.Context, req DelegationsRequest) (DelegationsPage, error) {
	req.Limit = effectiveLimit(req.Limit)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.buildDelegationsURL(req), nil)
	if err != nil {
		return DelegationsPage{}, fmt.Errorf("%w: %w", ErrMalformedRequest, err)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return DelegationsPage{}, fmt.Errorf("%w: %w", ErrHTTPRequestFailed, err)
	}
	defer func() {
		// Drain response body to enable connection reuse
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return DelegationsPage{}, fmt.Errorf("%w: %d", ErrUnexpectedStatus, resp.StatusCode)
	}

	var page DelegationsPage
	if err = json.NewDecoder(resp.Body).Decode(&page.Delegations); err != nil {
		return DelegationsPage{}, fmt.Errorf("%w: %w", ErrMalformedResponseBody, err)
	}

	page.HeadLevel, err = strconv.ParseInt(resp.Header.Get(levelHeader), 10, 64)
	if err != nil {
		return DelegationsPage{}, fmt.Errorf("%w: %s header: %w", ErrUnknownLevel, levelHeader, err)
	}

	return page, nil
}

func effectiveLimit(limit uint64) uint64 {
	if limit == 0 {
		return defaultLimit
	}

	return limit
}

func (c *Client) buildDelegationsURL(req DelegationsRequest) string {
	params := url.Values{}
	params.Set(queryParamLimit, strconv.FormatUint(req.Limit, 10))
	params.Set(queryParamSelect, defaultSelectFields)
	params.Set(queryParamSortAsc, sortByLevel)
	params.Set(queryParamStatus, statusApplied)

	// Add filtering parameters
	if req.LevelGreaterThan != nil {
		params.Set("level.gt", strconv.FormatInt(*req.LevelGreaterThan, 10))
	}

	if req.LevelAtMost != nil {
		params.Set("level.le", strconv.FormatInt(*req.LevelAtMost, 10))
	}

	return fmt.Sprintf("%s%s?%s", c.baseURL, delegationsPath, params.Encode())
}
