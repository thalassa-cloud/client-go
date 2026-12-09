package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/gorilla/websocket"
	"github.com/sony/gobreaker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func setupTestServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/success":
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("success"))
		case "/not-found":
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte("not found"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("internal server error"))
		}
	}))
}

func TestNewClient(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	tests := []struct {
		name        string
		options     []Option
		expectError bool
		errorMsg    string
	}{
		{
			name:        "missing base URL",
			options:     []Option{},
			expectError: true,
			errorMsg:    "base URL is required",
		},
		{
			name: "with base URL only",
			options: []Option{
				WithBaseURL(server.URL),
			},
			expectError: false,
		},
		{
			name: "with base URL and organization",
			options: []Option{
				WithBaseURL(server.URL),
				WithOrganisation("test-org"),
			},
			expectError: false,
		},
		{
			name: "with base URL and project",
			options: []Option{
				WithBaseURL(server.URL),
				WithProject("test-project"),
			},
			expectError: false,
		},
		{
			name: "with base URL and timeout",
			options: []Option{
				WithBaseURL(server.URL),
				WithTimeout(5 * time.Second),
			},
			expectError: false,
		},
		{
			name: "with base URL and retries",
			options: []Option{
				WithBaseURL(server.URL),
				WithRetries(3, 1*time.Second, 5*time.Second),
			},
			expectError: false,
		},
		{
			name: "with base URL and method retries",
			options: []Option{
				WithBaseURL(server.URL),
				WithRetriesForMethods(3, 1*time.Second, 5*time.Second, http.MethodGet),
			},
			expectError: false,
		},
		{
			name: "with method retries requires methods",
			options: []Option{
				WithBaseURL(server.URL),
				WithRetriesForMethods(3, 1*time.Second, 5*time.Second),
			},
			expectError: true,
			errorMsg:    "at least one HTTP method is required",
		},
		{
			name: "with base URL and rate limit",
			options: []Option{
				WithBaseURL(server.URL),
				WithRateLimit(10, 5),
			},
			expectError: false,
		},
		{
			name: "with base URL and circuit breaker",
			options: []Option{
				WithBaseURL(server.URL),
				WithCircuitBreaker("test-breaker", gobreaker.Settings{
					Timeout: 5 * time.Second,
				}),
			},
			expectError: false,
		},
		{
			name: "with base URL and user agent",
			options: []Option{
				WithBaseURL(server.URL),
				WithUserAgent("test-user-agent"),
			},
			expectError: false,
		},
		{
			name: "with base URL and auth none",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthNone(),
			},
			expectError: false,
		},
		{
			name: "with base URL and auth custom",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthCustom(),
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(tt.options...)
			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, client)
		})
	}
}

func TestClientWithAuthOptions(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	tests := []struct {
		name        string
		options     []Option
		expectError bool
		errorMsg    string
	}{
		{
			name: "with personal access token",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthPersonalToken("test-token"),
			},
			expectError: false,
		},
		{
			name: "with empty personal access token",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthPersonalToken(""),
			},
			expectError: true,
			errorMsg:    "personal access token cannot be empty",
		},
		{
			name: "with basic auth",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthBasic("username", "password"),
			},
			expectError: false,
		},
		{
			name: "with basic auth missing username",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthBasic("", "password"),
			},
			expectError: true,
			errorMsg:    "basic auth requires username/password",
		},
		{
			name: "with basic auth missing password",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthBasic("username", ""),
			},
			expectError: true,
			errorMsg:    "basic auth requires username/password",
		},
		{
			name: "with OIDC auth",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthOIDC("client-id", "client-secret", "http://example.com/token", "scope1", "scope2"),
			},
			expectError: false,
		},
		{
			name: "with OIDC token exchange",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
					TokenURL:            server.URL + "/oidc/token",
					SubjectToken:        "sub.jwt",
					OrganisationID:      "org-1",
					ServiceAccountID:    "sa-1",
					AccessTokenLifetime: "39600s",
				}),
			},
			expectError: false,
		},
		{
			name: "OIDC token exchange missing token URL",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
					SubjectToken:     "sub.jwt",
					OrganisationID:   "org-1",
					ServiceAccountID: "sa-1",
				}),
			},
			expectError: true,
			errorMsg:    ErrOIDCTokenExchangeConfig.Error(),
		},
		{
			name: "OIDC token exchange missing subject token and file",
			options: []Option{
				WithBaseURL(server.URL),
				WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
					TokenURL:         server.URL + "/oidc/token",
					OrganisationID:   "org-1",
					ServiceAccountID: "sa-1",
				}),
			},
			expectError: true,
			errorMsg:    ErrOIDCTokenExchangeConfig.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(tt.options...)
			if tt.expectError {
				require.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
				return
			}
			require.NoError(t, err)
			require.NotNil(t, client)
		})
	}
}

func TestOIDCTokenExchangeExchangesAndSetsBearer(t *testing.T) {
	var sawAuth string
	tokenCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oidc/token" && r.Method == http.MethodPost:
			tokenCalls++
			require.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))
			assert.Equal(t, DefaultUserAgent, r.Header.Get("User-Agent"))
			require.NoError(t, r.ParseForm())
			assert.Equal(t, "urn:ietf:params:oauth:grant-type:token-exchange", r.FormValue("grant_type"))
			assert.Equal(t, "gitlab-id-token", r.FormValue("subject_token"))
			assert.Equal(t, "urn:ietf:params:oauth:token-type:jwt", r.FormValue("subject_token_type"))
			assert.Equal(t, "org-42", r.FormValue("organisation_id"))
			assert.Equal(t, "sa-99", r.FormValue("service_account_id"))
			assert.Empty(t, r.FormValue("project_id"))
			assert.Equal(t, "39600s", r.FormValue("access_token_lifetime"))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "exchanged-access-token",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case r.URL.Path == "/success" && r.Method == http.MethodGet:
			sawAuth = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:            srv.URL + "/oidc/token",
			SubjectToken:        "gitlab-id-token",
			OrganisationID:      "org-42",
			ServiceAccountID:    "sa-99",
			AccessTokenLifetime: "39600s",
		}),
	)
	require.NoError(t, err)

	ctx := context.Background()
	resp, err := cl.Do(ctx, cl.R(), GET, "/success")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusOK, resp.StatusCode())
	assert.Equal(t, "Bearer exchanged-access-token", sawAuth)
	assert.Equal(t, 1, tokenCalls)

	// Cached token: second request should not hit token endpoint again.
	resp2, err := cl.Do(ctx, cl.R(), GET, "/success")
	require.NoError(t, err)
	require.NotNil(t, resp2)
	assert.Equal(t, http.StatusOK, resp2.StatusCode())
	assert.Equal(t, 1, tokenCalls)
	assert.Equal(t, "exchanged-access-token", cl.GetAuthToken())
}

func TestOIDCTokenExchangeSubjectTokenFile(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "idtoken")
	require.NoError(t, os.WriteFile(tokenPath, []byte("jwt-from-mounted-file\n"), 0o600))

	var gotSubject string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oidc/token" && r.Method == http.MethodPost:
			require.NoError(t, r.ParseForm())
			gotSubject = r.FormValue("subject_token")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 60})
		case r.URL.Path == "/ok":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:         srv.URL + "/oidc/token",
			SubjectTokenFile: tokenPath,
			OrganisationID:   "o",
			ServiceAccountID: "s",
		}),
	)
	require.NoError(t, err)

	_, err = cl.Do(context.Background(), cl.R(), GET, "/ok")
	require.NoError(t, err)
	assert.Equal(t, "jwt-from-mounted-file", gotSubject)
}

func TestOIDCTokenExchangeSendsProjectID(t *testing.T) {
	var gotProject string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oidc/token" && r.Method == http.MethodPost {
			require.NoError(t, r.ParseForm())
			gotProject = r.FormValue("project_id")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 60})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:         srv.URL + "/oidc/token",
			SubjectToken:     "jwt",
			OrganisationID:   "o",
			ServiceAccountID: "s",
			ProjectID:        "  prj-1  ",
		}),
	)
	require.NoError(t, err)

	_, err = cl.Do(context.Background(), cl.R(), GET, "/ok")
	require.NoError(t, err)
	assert.Equal(t, "prj-1", gotProject)
}

func TestOIDCTokenExchangeUsesCustomUserAgent(t *testing.T) {
	const customUA = "my-app/2 token-exchange"
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oidc/token" && r.Method == http.MethodPost {
			gotUA = r.Header.Get("User-Agent")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 60})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithUserAgent(customUA),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:         srv.URL + "/oidc/token",
			SubjectToken:     "jwt",
			OrganisationID:   "o",
			ServiceAccountID: "s",
		}),
	)
	require.NoError(t, err)
	_, err = cl.Do(context.Background(), cl.R(), GET, "/any")
	require.NoError(t, err)
	assert.Equal(t, customUA, gotUA)
}

func TestOIDCTokenExchangeSubjectTokenFilePrecedenceOverString(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "idtoken")
	require.NoError(t, os.WriteFile(tokenPath, []byte("from-file"), 0o600))

	var gotSubject string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oidc/token" && r.Method == http.MethodPost {
			require.NoError(t, r.ParseForm())
			gotSubject = r.FormValue("subject_token")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 60})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:         srv.URL + "/oidc/token",
			SubjectToken:     "from-string-should-not-be-used",
			SubjectTokenFile: tokenPath,
			OrganisationID:   "o",
			ServiceAccountID: "s",
		}),
	)
	require.NoError(t, err)
	_, err = cl.Do(context.Background(), cl.R(), GET, "/x")
	require.NoError(t, err)
	assert.Equal(t, "from-file", gotSubject)
}

func TestOIDCTokenExchangeSubjectTokenFileEmpty(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "empty")
	require.NoError(t, os.WriteFile(tokenPath, []byte("   \n"), 0o600))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:         srv.URL + "/oidc/token",
			SubjectTokenFile: tokenPath,
			OrganisationID:   "o",
			ServiceAccountID: "s",
		}),
	)
	require.NoError(t, err)

	_, err = cl.Do(context.Background(), cl.R(), GET, "/x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty")
}

func TestOIDCTokenExchangeErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oidc/token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cl, err := NewClient(
		WithBaseURL(srv.URL),
		WithAuthOIDCTokenExchange(OIDCTokenExchangeConfig{
			TokenURL:         srv.URL + "/oidc/token",
			SubjectToken:     "jwt",
			OrganisationID:   "o",
			ServiceAccountID: "s",
		}),
	)
	require.NoError(t, err)

	_, err = cl.Do(context.Background(), cl.R(), GET, "/nope")
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "401"))
}

func TestClientWithOptions(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	baseClient, err := NewClient(WithBaseURL(server.URL))
	require.NoError(t, err)
	require.NotNil(t, baseClient)

	// Test WithOptions
	client := baseClient.WithOptions(
		WithOrganisation("test-org"),
		WithProject("test-project"),
	)
	require.NotNil(t, client)

	// Verify the options were applied
	assert.Equal(t, "test-org", client.GetOrganisationIdentity())
	assert.Equal(t, server.URL, client.GetBaseURL())
}

func TestClientGetAuthToken(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Test with personal access token
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithAuthPersonalToken("test-token"),
	)
	require.NoError(t, err)
	assert.Equal(t, "test-token", client.GetAuthToken())

	// Test with bearer token (WithToken)
	client, err = NewClient(
		WithBaseURL(server.URL),
		WithToken("bearer-token"),
	)
	require.NoError(t, err)
	assert.Equal(t, "bearer-token", client.GetAuthToken())

	// Test with no auth
	client, err = NewClient(
		WithBaseURL(server.URL),
		WithAuthNone(),
	)
	require.NoError(t, err)
	assert.Empty(t, client.GetAuthToken())
}

func TestClientDo(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client with base URL
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithAuthPersonalToken("test-token"),
	)
	require.NoError(t, err, "expected no error, got %v", err)
	require.NotNil(t, client, "expected client, got nil")

	// Create a request
	req := client.R()
	require.NotNil(t, req)

	// Test successful request
	ctx := context.Background()
	resp, err := client.Do(ctx, req, http.MethodGet, "/success")
	require.NoError(t, err, "expected no error, got %v", err)
	require.NotNil(t, resp, "expected response, got nil")
	assert.Equal(t, http.StatusOK, resp.StatusCode(), "expected status ok, got %d", resp.StatusCode())
	assert.Equal(t, "success", string(resp.Body()), "expected body success, got %s", string(resp.Body()))

	// Test not found request
	resp, err = client.Do(ctx, req, http.MethodGet, "/not-found")
	require.NoError(t, err, "expected no error, got %v", err)
	require.NotNil(t, resp, "expected response, got nil")
	assert.Equal(t, http.StatusNotFound, resp.StatusCode(), "expected status not found, got %d", resp.StatusCode())
	assert.Equal(t, "not found", string(resp.Body()), "expected body not found, got %s", string(resp.Body()))
}

// mockResponse is a mock implementation of resty.Response for testing
type mockResponse struct {
	statusCode int
	body       string
}

func (m *mockResponse) StatusCode() int {
	return m.statusCode
}

func (m *mockResponse) String() string {
	return m.body
}

func (m *mockResponse) IsError() bool {
	return m.statusCode >= 400
}

func TestClientCheck(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithAuthPersonalToken("test-token"),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	// Test successful request
	resp, err := client.R().Get("/success")
	require.NoError(t, err, "expected no error, got %v", err)
	err = client.Check(resp)
	assert.NoError(t, err, "expected no error, got %v", err)

	// Test not found request
	resp, err = client.R().Get("/not-found")
	require.NoError(t, err, "expected no error, got %v", err)
	err = client.Check(resp)
	assert.Error(t, err, "expected error, got nil")
	assert.True(t, IsNotFound(err), "expected not found error, got %v", err)
}

func TestClientDialWebsocket(t *testing.T) {
	tests := []struct {
		name           string
		options        []Option
		wantAuthHeader string
		wantOrgHeader  string
	}{
		{
			name: "personal access token via Authorization header",
			options: []Option{
				WithAuthPersonalToken("test-token"),
			},
			wantAuthHeader: "Token test-token",
		},
		{
			name: "bearer token via WithToken",
			options: []Option{
				WithToken("bearer-token"),
			},
			wantAuthHeader: "Token bearer-token",
		},
		{
			name: "organization header",
			options: []Option{
				WithAuthPersonalToken("test-token"),
				WithOrganisation("test-org"),
			},
			wantAuthHeader: "Token test-token",
			wantOrgHeader:  "test-org",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upgrader := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Empty(t, r.URL.Query().Get("token"), "token must not be sent in query string")
				assert.Equal(t, tt.wantAuthHeader, r.Header.Get("Authorization"))
				if tt.wantOrgHeader != "" {
					assert.Equal(t, tt.wantOrgHeader, r.Header.Get("X-Organisation-Identity"))
				}
				conn, err := upgrader.Upgrade(w, r, nil)
				require.NoError(t, err)
				conn.Close()
			}))
			t.Cleanup(server.Close)

			wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
			client, err := NewClient(append([]Option{WithBaseURL(server.URL)}, tt.options...)...)
			require.NoError(t, err)

			conn, err := client.DialWebsocket(context.Background(), wsURL)
			require.NoError(t, err)
			require.NotNil(t, conn)
			conn.Close()
		})
	}
}

func TestClientSetOrganisation(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client
	client, err := NewClient(
		WithBaseURL(server.URL),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	// Test SetOrganisation method
	client.SetOrganisation("test-org")
	assert.Equal(t, "test-org", client.GetOrganisationIdentity())
}

func TestClientWithMiddleware(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client with middleware
	middlewareCalled := false
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithMiddleware(func(c *resty.Client, req *resty.Request) error {
			middlewareCalled = true
			return nil
		}),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	// Make a request to trigger the middleware
	resp, err := client.R().Get("/success")
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Verify the middleware was called
	assert.True(t, middlewareCalled)
}

func TestClientWithRateLimit(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client with rate limit
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithRateLimit(10, 5),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	// Access the limiter through reflection to verify it's set
	clientStruct := client.(*thalassaCloudClient)
	assert.NotNil(t, clientStruct.limiter)
	assert.Equal(t, rate.Limit(10), clientStruct.limiter.Limit())
	assert.Equal(t, 5, clientStruct.limiter.Burst())
}

func TestClientWithCircuitBreaker(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client with circuit breaker
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithCircuitBreaker("test-breaker", gobreaker.Settings{
			Timeout: 5 * time.Second,
		}),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	// Access the breaker through reflection to verify it's set
	clientStruct := client.(*thalassaCloudClient)
	assert.NotNil(t, clientStruct.breaker)
	assert.Equal(t, "test-breaker", clientStruct.breaker.Name())
}

func TestClientWithInsecure(t *testing.T) {
	server := setupTestServer()
	defer server.Close()

	// Create a client with insecure option
	client, err := NewClient(
		WithBaseURL(server.URL),
		WithInsecure(),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	// Access the client through reflection to verify TLS config
	clientStruct := client.(*thalassaCloudClient)
	transport := clientStruct.resty.GetClient().Transport.(*http.Transport)
	assert.True(t, transport.TLSClientConfig.InsecureSkipVerify)
}

func TestParseHTTPMethod(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      httpMethod
		expectErr bool
	}{
		{"GET uppercase", "GET", GET, false},
		{"get lowercase", "get", GET, false},
		{"Post mixed", "Post", POST, false},
		{"POST", "POST", POST, false},
		{"PUT", "PUT", PUT, false},
		{"PATCH", "PATCH", PATCH, false},
		{"DELETE", "DELETE", DELETE, false},
		{"with spaces", "  GET  ", GET, false},
		{"invalid", "INVALID", "", true},
		{"empty", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseHTTPMethod(tt.input)
			if tt.expectErr {
				require.Error(t, err)
				assert.True(t, errors.Is(err, ErrUnsupportedHTTPMethod))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRawRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/success":
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("success"))
		case "/echo":
			if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				body, _ := io.ReadAll(r.Body)
				w.Write(body)
				return
			}
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok"))
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte("not found"))
		}
	}))
	defer server.Close()

	client, err := NewClient(
		WithBaseURL(server.URL),
		WithAuthNone(),
	)
	require.NoError(t, err)
	require.NotNil(t, client)

	ctx := context.Background()

	tests := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
		wantBody   string
		expectErr  bool
	}{
		{
			name:       "GET without body",
			method:     "GET",
			path:       "/success",
			body:       nil,
			wantStatus: http.StatusOK,
			wantBody:   "success",
			expectErr:  false,
		},
		{
			name:       "GET with path",
			method:     "get",
			path:       "/success",
			body:       nil,
			wantStatus: http.StatusOK,
			wantBody:   "success",
			expectErr:  false,
		},
		{
			name:       "POST with JSON body",
			method:     "POST",
			path:       "/echo",
			body:       []byte(`{"key":"value"}`),
			wantStatus: http.StatusOK,
			wantBody:   `{"key":"value"}`,
			expectErr:  false,
		},
		{
			name:       "DELETE without body",
			method:     "DELETE",
			path:       "/echo",
			body:       nil,
			wantStatus: http.StatusOK,
			wantBody:   "ok",
			expectErr:  false,
		},
		{
			name:      "invalid method",
			method:    "INVALID",
			path:      "/success",
			body:      nil,
			expectErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := client.RawRequest(ctx, tt.method, tt.path, tt.body)
			if tt.expectErr {
				require.Error(t, err)
				assert.Nil(t, resp)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, tt.wantStatus, resp.StatusCode(), "status code")
			assert.Equal(t, tt.wantBody, resp.String(), "response body")
		})
	}
}
