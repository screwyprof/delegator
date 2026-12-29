package tzkt_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/screwyprof/delegator/pkg/tzkt"
)

// GetDelegations builds the request TzKT expects (filters, limit, select, sort) and turns every
// failure mode, from transport to status to body, into a distinct error.
func TestTzktClientGetDelegations(t *testing.T) {
	t.Parallel()

	t.Run("it parses successful response", func(t *testing.T) {
		t.Parallel()

		// Arrange
		expectedDelegations := []tzkt.Delegation{
			createTestDelegation(t, delegationFixture{
				ID:        1098907648,
				Level:     109,
				Timestamp: "2018-06-30T19:30:27Z",
				Address:   "tz1Wit2PqodvPeuRRhdQXmkrtU8e8bRYZecd",
				Amount:    25079312620,
			}),
			createTestDelegation(t, delegationFixture{
				ID:        1649410048,
				Level:     167,
				Timestamp: "2018-06-30T20:29:42Z",
				Address:   "tz1U2ufqFdVkN2RdYormwHtgm3ityYY1uqft",
				Amount:    10199999690,
			}),
		}

		server := httptest.NewServer(successHandler(t, expectedDelegations))
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		delegations, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 2,
		})

		// Assert
		assertDelegationsReceived(t, err, delegations, 2)
		assertParsedDelegationsMatch(t, expectedDelegations, delegations)
	})

	t.Run("it handles malformed URL", func(t *testing.T) {
		t.Parallel()

		// Arrange - Create client with invalid URL that will cause http.NewRequestWithContext to fail
		client := tzkt.NewClient(&http.Client{}, "http://a b.com/") // Invalid URL with space

		// Act
		delegations, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertAPIError(t, err, tzkt.ErrMalformedRequest, delegations)
	})

	t.Run("it handles HTTP request failure", func(t *testing.T) {
		t.Parallel()

		// Arrange - Create client with URL that will cause HTTP request to fail
		client := tzkt.NewClient(&http.Client{}, "http://invalid-nonexistent-domain.local")

		// Act
		delegations, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertAPIError(t, err, tzkt.ErrHTTPRequestFailed, delegations)
	})

	t.Run("it handles unexpected status code", func(t *testing.T) {
		t.Parallel()

		// Arrange
		server := newServerWithStatusCode(t, http.StatusInternalServerError)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		delegations, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertAPIError(t, err, tzkt.ErrUnexpectedStatus, delegations)
	})

	t.Run("it handles malformed response body", func(t *testing.T) {
		t.Parallel()

		// Arrange
		server := newServerWithInvalidJSON(t)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		delegations, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertAPIError(t, err, tzkt.ErrMalformedResponseBody, delegations)
	})

	t.Run("it uses provided limit when specified", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 25,
		})

		// Assert
		assertURLContainsParam(t, err, requestURL, "limit=25")
	})

	t.Run("it uses default limit when not specified", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 0,
		})

		// Assert
		assertURLContainsParam(t, err, requestURL, "limit=100")
	})

	t.Run("it includes select parameter for necessary fields", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertSelectParameterContainsAllRequiredFields(t, err, requestURL)
	})

	t.Run("it requests delegations in ascending level order", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)
		after, upTo := int64(12345), int64(12400)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit:            10,
			LevelGreaterThan: &after,
			LevelAtMost:      &upTo,
		})

		// Assert
		assertSortedByAscendingLevel(t, err, requestURL)
	})

	t.Run("it requests only applied delegations", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertURLContainsParam(t, err, requestURL, "status=applied")
	})

	t.Run("it accepts a base URL with a trailing slash", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := tzkt.NewClient(server.Client(), server.URL+"/")

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{})

		// Assert
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(requestURL, "/v1/operations/delegations?"), requestURL)
	})

	t.Run("it leaves out the level filters when nil", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit: 10,
		})

		// Assert
		assertLevelFiltersNotPresent(t, err, requestURL)
	})

	t.Run("it includes the level filters when specified", func(t *testing.T) {
		t.Parallel()

		// Arrange
		var requestURL string

		server := newURLTrackingServer(t, &requestURL)
		defer server.Close()

		client := newClientWithServer(server)
		after, upTo := int64(12345), int64(12400)

		// Act
		_, err := client.GetDelegations(t.Context(), tzkt.DelegationsRequest{
			Limit:            10,
			LevelGreaterThan: &after,
			LevelAtMost:      &upTo,
		})

		// Assert
		require.NoError(t, err)
		assertLevelFiltersPresent(t, requestURL, after, upTo)
	})
}

// HeadLevel tells the scraper how far the chain has got.
func TestTzktClientHeadLevel(t *testing.T) {
	t.Parallel()

	t.Run("it returns the newest block's level", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v1/head", r.URL.Path)

			_, _ = w.Write([]byte(`{"chain":"mainnet","level":16451126}`))
		}))
		defer server.Close()

		level, err := newClientWithServer(server).HeadLevel(t.Context())

		require.NoError(t, err)
		assert.Equal(t, int64(16451126), level)
	})

	t.Run("it handles unexpected status code", func(t *testing.T) {
		t.Parallel()

		server := newServerWithStatusCode(t, http.StatusServiceUnavailable)
		defer server.Close()

		_, err := newClientWithServer(server).HeadLevel(t.Context())

		require.ErrorIs(t, err, tzkt.ErrUnexpectedStatus)
	})
}

// delegationFixture names the fields of a TzKT delegation used as test data.
type delegationFixture struct {
	ID        int64
	Level     int64
	Timestamp string // RFC 3339
	Address   string
	Amount    int64
}

func createTestDelegation(t *testing.T, f delegationFixture) tzkt.Delegation {
	t.Helper()

	parsedTime, err := time.Parse(time.RFC3339, f.Timestamp)
	require.NoError(t, err, "fixture timestamp must be RFC 3339")

	d := tzkt.Delegation{ID: f.ID, Level: f.Level, Timestamp: parsedTime, Amount: f.Amount}
	d.Sender.Address = f.Address

	return d
}

func successHandler(t *testing.T, delegations []tzkt.Delegation) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		response, err := json.Marshal(delegations)
		assert.NoError(t, err, "Failed to marshal test data")

		_, err = w.Write(response)
		assert.NoError(t, err, "Failed to write response")
	}
}

func newServerWithStatusCode(t *testing.T, statusCode int) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(statusCode)
	}))
}

func newServerWithInvalidJSON(t *testing.T) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte(`{"invalid json": broken`))
		assert.NoError(t, err, "Failed to write malformed response")
	}))
}

func newURLTrackingServer(t *testing.T, urlCapture *string) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*urlCapture = r.URL.String()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte(`[]`))
		assert.NoError(t, err, "Failed to write response")
	}))
}

func newClientWithServer(server *httptest.Server) *tzkt.Client {
	return tzkt.NewClient(server.Client(), server.URL)
}

func assertAPIError(t *testing.T, err error, expectedError error, delegations []tzkt.Delegation) {
	t.Helper()
	require.ErrorIs(t, err, expectedError)
	assert.Nil(t, delegations)
}

func assertDelegationsReceived(t *testing.T, err error, delegations []tzkt.Delegation, expectedCount int) {
	t.Helper()
	require.NoError(t, err)
	require.Len(t, delegations, expectedCount, "Expected to receive %d delegations", expectedCount)
}

func assertURLContainsParam(t *testing.T, err error, requestURL, expectedParam string) {
	t.Helper()
	require.NoError(t, err)
	assert.Contains(t, requestURL, expectedParam, "Expected URL to contain parameter: %s", expectedParam)
}

func assertParsedDelegationsMatch(t *testing.T, expected, actual []tzkt.Delegation) {
	t.Helper()
	assert.Equal(t, expected, actual, "Parsed delegations should match expected values")
}

func assertSelectParameterContainsAllRequiredFields(t *testing.T, err error, requestURL string) {
	t.Helper()
	require.NoError(t, err)

	requiredFields := []string{"id", "timestamp", "amount", "sender", "level"}

	assert.Contains(t, requestURL, "select=", "Expected URL to contain select parameter")

	for _, field := range requiredFields {
		assert.Contains(t, requestURL, field,
			"Expected select parameter to include required field: %s", field)
	}
}

// assertSortedByAscendingLevel checks the request pins TzKT's order rather than relying on its
// default: with level.gt + limit, only ascending order returns the next contiguous batch, and
// callers checkpoint on the last delegation's level.
func assertSortedByAscendingLevel(t *testing.T, err error, requestURL string) {
	t.Helper()
	require.NoError(t, err)

	u, parseErr := url.Parse(requestURL)
	require.NoError(t, parseErr)
	assert.Equal(t, "level", u.Query().Get("sort.asc"), "Expected an explicit ascending level sort")
}

func assertLevelFiltersNotPresent(t *testing.T, err error, requestURL string) {
	t.Helper()
	require.NoError(t, err)
	assert.NotContains(t, requestURL, "level.gt", "Expected no lower bound when not specified")
	assert.NotContains(t, requestURL, "level.le", "Expected no upper bound when not specified")
}

func assertLevelFiltersPresent(t *testing.T, requestURL string, after, upTo int64) {
	t.Helper()

	assert.Contains(t, requestURL, fmt.Sprintf("level.gt=%d", after))
	assert.Contains(t, requestURL, fmt.Sprintf("level.le=%d", upTo))
}
