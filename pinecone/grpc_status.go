package pinecone

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"google.golang.org/grpc/codes"
)

func grpcStatusHeader(h http.Header) (int32, bool) {
	v := h.Get("Grpc-Status")
	if v == "" || v == "0" {
		return 0, false
	}
	code, err := strconv.ParseInt(v, 10, 32)
	if err != nil || code == 0 {
		return 2, true
	}
	return int32(code), true
}

func grpcMessageHeader(h http.Header) string {
	v := h.Get("Grpc-Message")
	if decoded, err := url.PathUnescape(v); err == nil {
		return decoded
	}
	return v
}

func httpStatusFromGRPC(code int32) int {
	switch codes.Code(code) {
	case codes.Canceled:
		return 499
	case codes.InvalidArgument, codes.FailedPrecondition, codes.OutOfRange:
		return http.StatusBadRequest
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout
	case codes.NotFound:
		return http.StatusNotFound
	case codes.AlreadyExists, codes.Aborted:
		return http.StatusConflict
	case codes.PermissionDenied:
		return http.StatusForbidden
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests
	case codes.Unimplemented:
		return http.StatusNotImplemented
	case codes.Unavailable:
		return http.StatusServiceUnavailable
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	default:
		return http.StatusInternalServerError
	}
}

// A gRPC transcoder that can't convert an error answers 2xx with an empty body and only the
// grpc-status header, which would otherwise read as a success.
type grpcStatusDoer struct {
	client *http.Client
}

func (d grpcStatusDoer) Do(req *http.Request) (*http.Response, error) {
	resp, err := d.client.Do(req)
	if err != nil || !isSuccessStatus(resp.StatusCode) {
		return resp, err
	}
	if code, ok := grpcStatusHeader(resp.Header); ok {
		resp.StatusCode = httpStatusFromGRPC(code)
		resp.Status = fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return resp, nil
}

func newGRPCStatusDoer(client *http.Client) grpcStatusDoer {
	if client == nil {
		client = &http.Client{}
	}
	return grpcStatusDoer{client: client}
}
