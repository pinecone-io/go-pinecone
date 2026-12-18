package pinecone

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinecone-io/go-pinecone/v8/internal/gen"
	db_data_grpc "github.com/pinecone-io/go-pinecone/v8/internal/gen/db_data/grpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	aliasCreatedAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	aliasUpdatedAt = time.Date(2026, 12, 2, 11, 30, 0, 0, time.UTC)
)

type aliasCapturingClient struct {
	db_data_grpc.NamespaceAliasServiceClient
	requests []proto.Message
	list     *db_data_grpc.ListNamespaceAliasesResponse
}

func (c *aliasCapturingClient) description(name, target string) *db_data_grpc.NamespaceAliasDescription {
	return &db_data_grpc.NamespaceAliasDescription{
		Name:            name,
		TargetNamespace: target,
		CreatedAt:       timestamppb.New(aliasCreatedAt),
		UpdatedAt:       timestamppb.New(aliasUpdatedAt),
	}
}

func (c *aliasCapturingClient) CreateNamespaceAlias(_ context.Context, in *db_data_grpc.CreateNamespaceAliasRequest, _ ...grpc.CallOption) (*db_data_grpc.NamespaceAliasDescription, error) {
	c.requests = append(c.requests, in)
	return c.description(in.Name, in.TargetNamespace), nil
}

func (c *aliasCapturingClient) DescribeNamespaceAlias(_ context.Context, in *db_data_grpc.DescribeNamespaceAliasRequest, _ ...grpc.CallOption) (*db_data_grpc.NamespaceAliasDescription, error) {
	c.requests = append(c.requests, in)
	return c.description(in.AliasName, "catalog"), nil
}

func (c *aliasCapturingClient) RepointNamespaceAlias(_ context.Context, in *db_data_grpc.RepointNamespaceAliasRequest, _ ...grpc.CallOption) (*db_data_grpc.NamespaceAliasDescription, error) {
	c.requests = append(c.requests, in)
	return c.description(in.AliasName, in.TargetNamespace), nil
}

func (c *aliasCapturingClient) DeleteNamespaceAlias(_ context.Context, in *db_data_grpc.DeleteNamespaceAliasRequest, _ ...grpc.CallOption) (*db_data_grpc.DeleteNamespaceAliasResponse, error) {
	c.requests = append(c.requests, in)
	return &db_data_grpc.DeleteNamespaceAliasResponse{}, nil
}

func (c *aliasCapturingClient) ListNamespaceAliases(_ context.Context, in *db_data_grpc.ListNamespaceAliasesRequest, _ ...grpc.CallOption) (*db_data_grpc.ListNamespaceAliasesResponse, error) {
	c.requests = append(c.requests, in)
	if c.list != nil {
		return c.list, nil
	}
	return &db_data_grpc.ListNamespaceAliasesResponse{}, nil
}

func newFakeAliasService() (*NamespaceAliasService, *aliasCapturingClient) {
	fake := &aliasCapturingClient{}
	return &NamespaceAliasService{client: fake}, fake
}

func TestNamespaceAliasRequestsUnit(t *testing.T) {
	svc, fake := newFakeAliasService()
	ctx := context.Background()

	created, err := svc.Create(ctx, &CreateNamespaceAliasParams{Name: "products", TargetNamespace: "__default__"})
	require.NoError(t, err)
	assert.Equal(t, &NamespaceAliasDescription{
		Name:            "products",
		TargetNamespace: "__default__",
		CreatedAt:       aliasCreatedAt,
		UpdatedAt:       aliasUpdatedAt,
	}, created)

	_, err = svc.Describe(ctx, "products")
	require.NoError(t, err)
	_, err = svc.Update(ctx, "products", &UpdateNamespaceAliasParams{TargetNamespace: "catalog-v2"})
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, "products"))

	expected := []proto.Message{
		&db_data_grpc.CreateNamespaceAliasRequest{Name: "products", TargetNamespace: "__default__"},
		&db_data_grpc.DescribeNamespaceAliasRequest{AliasName: "products"},
		&db_data_grpc.RepointNamespaceAliasRequest{AliasName: "products", TargetNamespace: "catalog-v2"},
		&db_data_grpc.DeleteNamespaceAliasRequest{AliasName: "products"},
	}
	require.Len(t, fake.requests, len(expected))
	for i := range expected {
		assert.True(t, proto.Equal(expected[i], fake.requests[i]), "request %d: got %v", i, fake.requests[i])
	}
}

func TestNamespaceAliasEmptyTargetIsSentAsGivenUnit(t *testing.T) {
	svc, fake := newFakeAliasService()
	ctx := context.Background()

	_, err := svc.Create(ctx, &CreateNamespaceAliasParams{Name: "products"})
	require.NoError(t, err)
	_, err = svc.Update(ctx, "products", &UpdateNamespaceAliasParams{})
	require.NoError(t, err)

	require.Len(t, fake.requests, 2)
	assert.Equal(t, "", fake.requests[0].(*db_data_grpc.CreateNamespaceAliasRequest).TargetNamespace,
		"an empty target is left for the server to reject, not rewritten to __default__")
	assert.Equal(t, "", fake.requests[1].(*db_data_grpc.RepointNamespaceAliasRequest).TargetNamespace)
}

func TestListNamespaceAliasesUnit(t *testing.T) {
	t.Run("nil params send an empty request", func(t *testing.T) {
		svc, fake := newFakeAliasService()
		res, err := svc.List(context.Background(), nil)
		require.NoError(t, err)

		require.Len(t, fake.requests, 1)
		assert.True(t, proto.Equal(&db_data_grpc.ListNamespaceAliasesRequest{}, fake.requests[0]))
		assert.NotNil(t, res.NamespaceAliases, "an empty page has an empty, non-nil slice")
		assert.Empty(t, res.NamespaceAliases)
		assert.Nil(t, res.Pagination)
		assert.Equal(t, int32(0), res.TotalCount)
	})

	t.Run("params and response map through", func(t *testing.T) {
		svc, fake := newFakeAliasService()
		total := int32(3)
		fake.list = &db_data_grpc.ListNamespaceAliasesResponse{
			NamespaceAliases: []*db_data_grpc.NamespaceAliasDescription{
				fake.description("a", "catalog"),
				fake.description("b", "catalog"),
			},
			Pagination: &db_data_grpc.Pagination{Next: "token-2"},
			TotalCount: &total,
		}
		token, prefix, target := "token-1", "a", "catalog"
		limit := uint32(2)

		res, err := svc.List(context.Background(), &ListNamespaceAliasesParams{
			PaginationToken: &token,
			Limit:           &limit,
			Prefix:          &prefix,
			TargetNamespace: &target,
		})
		require.NoError(t, err)

		assert.True(t, proto.Equal(&db_data_grpc.ListNamespaceAliasesRequest{
			PaginationToken: &token,
			Limit:           &limit,
			Prefix:          &prefix,
			TargetNamespace: &target,
		}, fake.requests[0]))
		require.Len(t, res.NamespaceAliases, 2)
		assert.Equal(t, "a", res.NamespaceAliases[0].Name)
		assert.Equal(t, "catalog", res.NamespaceAliases[1].TargetNamespace)
		assert.Equal(t, &Pagination{Next: "token-2"}, res.Pagination)
		assert.Equal(t, int32(3), res.TotalCount)
	})
}

func TestNamespaceAliasValidationUnit(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		call func(*NamespaceAliasService) error
		want string
	}{
		{"create nil params", func(s *NamespaceAliasService) error { _, err := s.Create(ctx, nil); return err }, "cannot be nil"},
		{"create empty name", func(s *NamespaceAliasService) error {
			_, err := s.Create(ctx, &CreateNamespaceAliasParams{TargetNamespace: "catalog"})
			return err
		}, "Name"},
		{"describe empty name", func(s *NamespaceAliasService) error { _, err := s.Describe(ctx, ""); return err }, "name"},
		{"update empty name", func(s *NamespaceAliasService) error {
			_, err := s.Update(ctx, "", &UpdateNamespaceAliasParams{TargetNamespace: "catalog"})
			return err
		}, "name"},
		{"update nil params", func(s *NamespaceAliasService) error { _, err := s.Update(ctx, "products", nil); return err }, "cannot be nil"},
		{"delete empty name", func(s *NamespaceAliasService) error { return s.Delete(ctx, "") }, "name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, fake := newFakeAliasService()
			require.ErrorContains(t, tc.call(svc), tc.want)
			assert.Empty(t, fake.requests, "nothing is sent")
		})
	}
}

func TestNamespaceAliasServiceUninitializedUnit(t *testing.T) {
	idx := &IndexConnection{}
	_, err := idx.NamespaceAliases.Describe(context.Background(), "products")
	require.ErrorContains(t, err, "Client.Index")

	_, err = (&NamespaceAliasService{}).List(context.Background(), nil)
	require.ErrorContains(t, err, "Client.Index")
}

func TestToNamespaceAliasDescriptionNilTimestampsUnit(t *testing.T) {
	got := toNamespaceAliasDescription(&db_data_grpc.NamespaceAliasDescription{Name: "products", TargetNamespace: "catalog"})
	assert.True(t, got.CreatedAt.IsZero(), "a missing timestamp is the zero time, not the Unix epoch")
	assert.True(t, got.UpdatedAt.IsZero())
	assert.Nil(t, toNamespaceAliasDescription(nil))
	assert.Nil(t, toListNamespaceAliasesResponse(nil))
}

func TestNamespaceAliasServiceFormatHidesMetadataUnit(t *testing.T) {
	svc := &NamespaceAliasService{additionalMetadata: metadataFunc(map[string]string{"Api-Key": "secret-key"})}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		assert.NotContains(t, fmt.Sprintf(verb, svc), "secret-key", verb)
	}
}

func errorInfoStatus(t *testing.T, code codes.Code, reason string, md map[string]string) error {
	t.Helper()
	st, err := status.New(code, "alias error").WithDetails(
		&errdetails.BadRequest{},
		&errdetails.ErrorInfo{Reason: reason, Domain: "pinecone.io", Metadata: md},
	)
	require.NoError(t, err)
	return st.Err()
}

func TestErrorInfoFromUnit(t *testing.T) {
	aliasExists := errorInfoStatus(t, codes.AlreadyExists, ReasonAliasAlreadyExists, map[string]string{"target_namespace": "catalog"})
	details := map[string]any{"field": "text", "limit": float64(10)}

	cases := []struct {
		name   string
		err    error
		ok     bool
		reason string
		md     map[string]string
	}{
		{"nil", nil, false, "", nil},
		{"plain error", errors.New("boom"), false, "", nil},
		{"status without details", status.Error(codes.NotFound, "missing"), false, "", nil},
		{"status with ErrorInfo after another detail", aliasExists, true, ReasonAliasAlreadyExists, map[string]string{"target_namespace": "catalog"}},
		{"wrapped status", fmt.Errorf("creating alias: %w", aliasExists), true, ReasonAliasAlreadyExists, map[string]string{"target_namespace": "catalog"}},
		{"status ErrorInfo without metadata", errorInfoStatus(t, codes.Unimplemented, "SOME_REASON", nil), true, "SOME_REASON", nil},
		{"PineconeError with reason", &PineconeError{Reason: ReasonRateLimitExceeded, details: &details}, true, ReasonRateLimitExceeded, map[string]string{"field": "text", "limit": "10"}},
		{"wrapped PineconeError", fmt.Errorf("embedding: %w", &PineconeError{Reason: ReasonTooManyDocuments}), true, ReasonTooManyDocuments, nil},
		{"PineconeError without reason", &PineconeError{Code: 500}, false, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := ErrorInfoFrom(tc.err)
			require.Equal(t, tc.ok, ok)
			if !tc.ok {
				assert.Nil(t, info)
				return
			}
			assert.Equal(t, tc.reason, info.Reason)
			assert.Equal(t, tc.md, info.Metadata)
		})
	}
}

func TestErrorInfoFromCopiesMetadataUnit(t *testing.T) {
	err := errorInfoStatus(t, codes.AlreadyExists, ReasonAliasAlreadyExists, map[string]string{"target_namespace": "catalog"})
	first, ok := ErrorInfoFrom(err)
	require.True(t, ok)
	first.Metadata["target_namespace"] = "changed"

	second, ok := ErrorInfoFrom(err)
	require.True(t, ok)
	assert.Equal(t, "catalog", second.Metadata["target_namespace"])
}

type aliasServer struct {
	db_data_grpc.UnimplementedNamespaceAliasServiceServer
	mu       sync.Mutex
	metadata []metadata.MD
	errs     []error
	calls    int
}

func (s *aliasServer) next(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	md, _ := metadata.FromIncomingContext(ctx)
	s.metadata = append(s.metadata, md)
	s.calls++
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

func (s *aliasServer) CreateNamespaceAlias(ctx context.Context, in *db_data_grpc.CreateNamespaceAliasRequest) (*db_data_grpc.NamespaceAliasDescription, error) {
	if err := s.next(ctx); err != nil {
		return nil, err
	}
	return &db_data_grpc.NamespaceAliasDescription{Name: in.Name, TargetNamespace: in.TargetNamespace,
		CreatedAt: timestamppb.New(aliasCreatedAt), UpdatedAt: timestamppb.New(aliasCreatedAt)}, nil
}

func (s *aliasServer) DeleteNamespaceAlias(ctx context.Context, _ *db_data_grpc.DeleteNamespaceAliasRequest) (*db_data_grpc.DeleteNamespaceAliasResponse, error) {
	if err := s.next(ctx); err != nil {
		return nil, err
	}
	return &db_data_grpc.DeleteNamespaceAliasResponse{}, nil
}

func startAliasServer(t *testing.T, srv *aliasServer) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := grpc.NewServer()
	db_data_grpc.RegisterNamespaceAliasServiceServer(s, srv)
	go func() { _ = s.Serve(lis) }()
	t.Cleanup(s.Stop)
	return "http://" + lis.Addr().String()
}

func newAliasTestConnection(t *testing.T, host string, policy *RetryPolicy) *IndexConnection {
	t.Helper()
	pc, err := NewClient(NewClientParams{ApiKey: "test-api-key", RetryPolicy: policy})
	require.NoError(t, err)
	idx, err := pc.Index(NewIndexConnParams{Host: host, Namespace: "ns-1"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = idx.Close() })
	return idx
}

func TestNamespaceAliasesOverGrpcUnit(t *testing.T) {
	srv := &aliasServer{}
	idx := newAliasTestConnection(t, startAliasServer(t, srv), nil)
	ctx := context.Background()

	alias, err := idx.WithNamespace("other").NamespaceAliases.Create(ctx, &CreateNamespaceAliasParams{Name: "products", TargetNamespace: "catalog"})
	require.NoError(t, err)
	assert.Equal(t, "catalog", alias.TargetNamespace)
	assert.Equal(t, aliasCreatedAt, alias.CreatedAt)
	assert.Same(t, idx.NamespaceAliases, idx.WithNamespace("other").NamespaceAliases)

	require.Len(t, srv.metadata, 1)
	md := srv.metadata[0]
	assert.Equal(t, []string{"test-api-key"}, md.Get("api-key"))
	assert.Equal(t, []string{gen.PineconeApiVersion}, md.Get("x-pinecone-api-version"))
}

func TestNamespaceAliasErrorsOverGrpcUnit(t *testing.T) {
	srv := &aliasServer{errs: []error{
		errorInfoStatus(t, codes.AlreadyExists, ReasonAliasAlreadyExists, map[string]string{"alias_name": "products", "target_namespace": "catalog"}),
	}}
	idx := newAliasTestConnection(t, startAliasServer(t, srv), nil)

	_, err := idx.NamespaceAliases.Create(context.Background(), &CreateNamespaceAliasParams{Name: "products", TargetNamespace: "catalog"})
	require.Error(t, err)
	assert.Equal(t, codes.AlreadyExists, status.Code(err), "alias errors are gRPC status errors")
	var pcErr *PineconeError
	assert.False(t, errors.As(err, &pcErr), "alias errors are not PineconeErrors")

	info, ok := ErrorInfoFrom(err)
	require.True(t, ok)
	assert.Equal(t, ReasonAliasAlreadyExists, info.Reason)
	assert.Equal(t, "catalog", info.Metadata["target_namespace"])
}

func TestNamespaceAliasRetriesUnit(t *testing.T) {
	policy := &RetryPolicy{MaxRetries: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond, BackoffMultiplier: 1}

	t.Run("not enabled is not retried", func(t *testing.T) {
		srv := &aliasServer{errs: []error{status.Error(codes.Unimplemented, "namespace aliases are not enabled")}}
		idx := newAliasTestConnection(t, startAliasServer(t, srv), policy)

		err := idx.NamespaceAliases.Delete(context.Background(), "products")
		assert.Equal(t, codes.Unimplemented, status.Code(err))
		assert.Equal(t, 1, srv.calls)
	})

	t.Run("unavailable create is replayed", func(t *testing.T) {
		srv := &aliasServer{errs: []error{status.Error(codes.Unavailable, "try again")}}
		idx := newAliasTestConnection(t, startAliasServer(t, srv), policy)

		_, err := idx.NamespaceAliases.Create(context.Background(), &CreateNamespaceAliasParams{Name: "products", TargetNamespace: "catalog"})
		require.NoError(t, err)
		assert.Equal(t, 2, srv.calls, "the Create GoDoc warns that a retried create can return ReasonAliasAlreadyExists")
	})
}

func TestNamespaceAliasReasonsAreDistinctUnit(t *testing.T) {
	reasons := []string{
		ReasonAliasAlreadyExists, ReasonNameInUseByNamespace, ReasonAliasNameInvalid, ReasonTargetNamespaceRequired,
		ReasonTargetNamespaceNotFound, ReasonTargetNamespaceNotActive, ReasonTargetIsAlias, ReasonAliasesPerIndexExceeded,
		ReasonWriteToAlias, ReasonNameInUseByAlias, ReasonNamespaceOperationOnAlias, ReasonNamespaceTargetedByAlias,
	}
	seen := map[string]bool{}
	for _, r := range reasons {
		assert.False(t, seen[r], "duplicate reason %s", r)
		assert.Equal(t, strings.ToUpper(r), r)
		seen[r] = true
	}
}
