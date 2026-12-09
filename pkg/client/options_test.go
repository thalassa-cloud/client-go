package client

import (
	"errors"
	"net/http"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeHTTPMethods(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		methods []string
		want    []string
		wantErr string
	}{
		{name: "empty", wantErr: "at least one HTTP method is required"},
		{name: "blank method", methods: []string{"GET", " "}, wantErr: "HTTP method cannot be empty"},
		{name: "normalizes case and trim", methods: []string{" get ", "Head"}, want: []string{"GET", "HEAD"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := normalizeHTTPMethods(tt.methods)
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Len(t, got, len(tt.want))
			for _, method := range tt.want {
				_, ok := got[method]
				assert.True(t, ok, "missing method %s", method)
			}
		})
	}
}

func TestRetryTransportErrorForMethods(t *testing.T) {
	t.Parallel()

	transportErr := errors.New("read: connection reset by peer")
	retryGET := retryTransportErrorForMethods(map[string]struct{}{
		http.MethodGet: {},
	})
	retryGETAndHEAD := retryTransportErrorForMethods(map[string]struct{}{
		http.MethodGet:  {},
		http.MethodHead: {},
	})

	tests := []struct {
		name  string
		retry resty.RetryConditionFunc
		resp  *resty.Response
		err   error
		want  bool
	}{
		{name: "nil error", retry: retryGET, resp: responseWithMethod(http.MethodGet), err: nil, want: false},
		{name: "nil response", retry: retryGET, resp: nil, err: transportErr, want: false},
		{name: "nil request", retry: retryGET, resp: &resty.Response{}, err: transportErr, want: false},
		{name: "allowed get", retry: retryGET, resp: responseWithMethod(http.MethodGet), err: transportErr, want: true},
		{name: "disallowed post", retry: retryGET, resp: responseWithMethod(http.MethodPost), err: transportErr, want: false},
		{name: "allowed head", retry: retryGETAndHEAD, resp: responseWithMethod("head"), err: transportErr, want: true},
		{name: "disallowed put with multi allowlist", retry: retryGETAndHEAD, resp: responseWithMethod(http.MethodPut), err: transportErr, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.retry(tt.resp, tt.err))
		})
	}
}

func responseWithMethod(method string) *resty.Response {
	return &resty.Response{
		Request: &resty.Request{Method: method},
	}
}
