package pinecone

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

func TestIndexConnectionPrintingRedactsAPIKey(t *testing.T) {
	const apiKey = "pcsk_secret_test_key"
	pc, err := NewClient(NewClientParams{ApiKey: apiKey})
	require.NoError(t, err)

	callerMetadata := map[string]string{"x-extra": "md"}
	idx, err := pc.Index(NewIndexConnParams{Host: "my-index-host.io", Namespace: "ns", AdditionalMetadata: callerMetadata})
	require.NoError(t, err)
	t.Cleanup(func() { _ = idx.Close() })
	require.Equal(t, apiKey, idx.additionalMetadata()["Api-Key"], "the connection must still send the key")

	type callerState struct {
		name string
		conn IndexConnection
	}
	caller := callerState{name: "caller", conn: *idx}
	values := map[string]any{
		"pointer":                  idx,
		"value":                    *idx,
		"pointer in a slice":       []any{idx},
		"value in a slice":         []IndexConnection{*idx},
		"value in a private field": caller,
	}
	verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%t", "%b", "%o", "%e", "%g", "%c", "%U", "%p", "%T", "%z", "%10.3v"}
	for _, verb := range verbs {
		for name, value := range values {
			assert.NotContains(t, fmt.Sprintf(verb, value), apiKey, "%s of %s", verb, name)
		}
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d"} {
		assert.Contains(t, fmt.Sprintf(verb, idx), "ns", verb)
	}
	for name, value := range values {
		for _, str := range reflectStrings(reflect.ValueOf(value)) {
			assert.NotContains(t, str, apiKey, "reflection dump of %s", name)
		}
	}
	assert.Contains(t, reflectStrings(reflect.ValueOf(caller)), "ns", "the dump reaches the connection's fields")

	assert.Equal(t, `IndexConnection{namespace: "ns"}`, fmt.Sprintf("%+v", idx))
	assert.Equal(t, `pinecone.IndexConnection{namespace: "ns"}`, fmt.Sprintf("%#v", idx))
	assert.NotContains(t, fmt.Sprintf("%+v", idx.WithNamespace("other")), apiKey)

	assert.Equal(t, map[string]string{"x-extra": "md"}, callerMetadata, "Index must not write into the caller's map")
}

func TestUndecodableResponseNamesOperation(t *testing.T) {
	const truncated = `{"name": "i", "oops`
	tests := []struct {
		name string
		want string
		call func(pc *Client, idx *IndexConnection) error
	}{
		{"ListIndexes", "failed to decode list indexes response: ", func(pc *Client, _ *IndexConnection) error {
			_, err := pc.ListIndexes(context.Background())
			return err
		}},
		{"ListCollections", "failed to decode list collections response: ", func(pc *Client, _ *IndexConnection) error {
			_, err := pc.ListCollections(context.Background())
			return err
		}},
		{"SearchRecords", "failed to decode search records response: ", func(_ *Client, idx *IndexConnection) error {
			_, err := idx.SearchRecords(context.Background(), &SearchRecordsRequest{
				Query: SearchRecordsQuery{TopK: 1, Inputs: &map[string]interface{}{"text": "apples"}},
			})
			return err
		}},
		{"StartImport", "failed to decode start import response: ", func(_ *Client, idx *IndexConnection) error {
			_, err := idx.StartImport(context.Background(), "s3://b/d", nil, nil)
			return err
		}},
		{"DescribeImport", "failed to decode describe import response: ", func(_ *Client, idx *IndexConnection) error {
			_, err := idx.DescribeImport(context.Background(), "101")
			return err
		}},
		{"ListImports", "failed to decode list imports response: ", func(_ *Client, idx *IndexConnection) error {
			_, err := idx.ListImports(context.Background(), nil)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newWireServer(t, http.StatusOK, truncated)
			err := tt.call(newWireClient(t, server.URL), newWireIndexConnection(t, server.URL, "ns"))
			require.Error(t, err)
			assert.True(t, strings.HasPrefix(err.Error(), tt.want), "got %q", err.Error())
			assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
		})
	}

	t.Run("Rerank request that can't be encoded", func(t *testing.T) {
		pc := newWireClient(t, "http://127.0.0.1:1")
		_, err := pc.Inference.Rerank(context.Background(), &RerankRequest{
			Model:      "m",
			Query:      "q",
			Documents:  []Document{{"text": "a"}},
			Parameters: &map[string]interface{}{"x": math.NaN()},
		})
		require.Error(t, err)
		assert.True(t, strings.HasPrefix(err.Error(), "failed to rerank: "), "got %q", err.Error())
	})
}

// A gRPC transcoder that can't convert an error answers 200 with only grpc-status and
// grpc-message headers. That must not read as a success.
func TestTranscoderGRPCStatusOnSuccessResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("Grpc-Status", "12")
		w.Header().Set("Grpc-Message", "Method%20not%20implemented")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	idx := newWireIndexConnection(t, server.URL, "ns")

	err := idx.CancelImport(context.Background(), "101")
	var pcErr *PineconeError
	require.ErrorAs(t, err, &pcErr)
	assert.Equal(t, http.StatusNotImplemented, pcErr.Code)
	assert.Equal(t, "UNIMPLEMENTED", pcErr.ErrorCode)
	assert.Equal(t, "failed to cancel import: Method not implemented", pcErr.Message)

	_, err = idx.DescribeImport(context.Background(), "101")
	require.ErrorAs(t, err, &pcErr)
	assert.Equal(t, "UNIMPLEMENTED", pcErr.ErrorCode)

	_, err = idx.SearchRecords(context.Background(), &SearchRecordsRequest{
		Query: SearchRecordsQuery{TopK: 1, Inputs: &map[string]interface{}{"text": "apples"}},
	})
	require.ErrorAs(t, err, &pcErr)
	assert.Equal(t, "UNIMPLEMENTED", pcErr.ErrorCode)
}

func TestTranscoderGRPCStatusZeroIsSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Grpc-Status", "0")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	require.NoError(t, newWireIndexConnection(t, server.URL, "ns").CancelImport(context.Background(), "101"))
}

func serverReturning429(body string) (*httptest.Server, *int32) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, body)
	}))
	return srv, &calls
}

func TestRetryTransportMonthlyLimitNotRetried(t *testing.T) {
	bodies := map[string]string{
		"ErrorResponse": `{"error": {"code": "RESOURCE_EXHAUSTED", "reason": "MONTHLY_LIMIT_EXCEEDED", "message": "monthly limit"}, "status": 429}`,
		"rpcStatus":     `{"code": 8, "message": "monthly limit", "details": [{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "MONTHLY_LIMIT_EXCEEDED"}]}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			srv, calls := serverReturning429(body)
			defer srv.Close()

			resp, err := NewRetryHTTPClient(fastPolicy(3), nil).Post(srv.URL, "application/json", strings.NewReader("{}"))
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, int32(1), atomic.LoadInt32(calls))

			got, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Equal(t, body, string(got), "the caller still reads the whole body")
		})
	}
}

func TestRetryTransportRateLimitStillRetried(t *testing.T) {
	for name, body := range map[string]string{
		"rate limit reason": `{"error": {"code": "RESOURCE_EXHAUSTED", "reason": "RATE_LIMIT_EXCEEDED", "message": "slow down"}, "status": 429}`,
		"no reason":         `{"error": {"code": "RESOURCE_EXHAUSTED", "message": "slow down"}, "status": 429}`,
		"not JSON":          `Too Many Requests`,
		"empty":             ``,
	} {
		t.Run(name, func(t *testing.T) {
			srv, calls := serverReturning429(body)
			defer srv.Close()

			resp, err := NewRetryHTTPClient(fastPolicy(2), nil).Post(srv.URL, "application/json", strings.NewReader("{}"))
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, int32(3), atomic.LoadInt32(calls))
		})
	}
}

func TestRetryTransportMonthlyLimitReachesPineconeError(t *testing.T) {
	body := `{"error": {"code": "RESOURCE_EXHAUSTED", "reason": "MONTHLY_LIMIT_EXCEEDED", "message": "monthly limit"}, "status": 429}`
	srv, calls := serverReturning429(body)
	defer srv.Close()

	pc, err := NewClientBase(NewClientBaseParams{
		Host:        srv.URL,
		Headers:     map[string]string{"Api-Key": "test-api-key"},
		RetryPolicy: fastPolicy(3),
	})
	require.NoError(t, err)
	_, err = pc.ListIndexes(context.Background())
	var pcErr *PineconeError
	require.True(t, errors.As(err, &pcErr), "got %v", err)
	assert.Equal(t, ReasonMonthlyLimitExceeded, pcErr.Reason)
	assert.Equal(t, int32(1), atomic.LoadInt32(calls))
}

func TestRetryTransportNoRetryOnNotImplemented(t *testing.T) {
	srv, calls, _ := serverReturning(http.StatusNotImplemented, 5)
	defer srv.Close()
	resp, err := NewRetryHTTPClient(fastPolicy(3), nil).Get(srv.URL)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusNotImplemented, resp.StatusCode)
	assert.Equal(t, int32(1), atomic.LoadInt32(calls))
}

func TestRetryTransportRetriesHTTPVersionNotSupportedOnGet(t *testing.T) {
	srv, calls, _ := serverReturning(http.StatusHTTPVersionNotSupported, 1)
	defer srv.Close()
	resp, err := NewRetryHTTPClient(fastPolicy(3), nil).Get(srv.URL)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, int32(2), atomic.LoadInt32(calls))
}

// reflectStrings returns every string reachable from v, unexported fields included, following
// pointers, interfaces, maps, slices and structs the way reflection-based dumpers such as spew do
// when told to ignore String methods.
func reflectStrings(v reflect.Value) []string {
	var out []string
	seen := map[uintptr]bool{}
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			out = append(out, v.String())
		case reflect.Pointer:
			// A live grpc.ClientConn is mutated by grpc's own goroutines, so walking it races. The API
			// key isn't reachable through it by reflection anyway: it lives in closures.
			if v.Type() == reflect.TypeFor[*grpc.ClientConn]() {
				return
			}
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				walk(iter.Key())
				walk(iter.Value())
			}
		}
	}
	walk(v)
	return out
}
