package pinecone

import (
	"context"
	"fmt"
	"time"

	db_data_grpc "github.com/pinecone-io/go-pinecone/v8/internal/gen/db_data/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// NamespaceAliasService manages the [namespace aliases] of one index. Reach it through
// [IndexConnection].NamespaceAliases.
//
// An alias is a second name that resolves to an existing namespace in the index. Reads that name an
// alias, such as a query on idx.WithNamespace("products"), are served from its target namespace;
// writes that name an alias are rejected. Many aliases can resolve to the same namespace, and an
// alias can't resolve to another alias.
//
// The methods use gRPC and return gRPC status errors; read their reason with [ErrorInfoFrom]. An
// index without namespace aliases enabled returns codes.Unimplemented.
//
// [namespace aliases]: https://docs.pinecone.io/guides/manage-data/namespace-aliases/manage-aliases
type NamespaceAliasService struct {
	client             db_data_grpc.NamespaceAliasServiceClient
	additionalMetadata func() map[string]string
}

// NamespaceAliasDescription describes a namespace alias and the namespace it resolves to.
type NamespaceAliasDescription struct {
	// Name is the name of the alias. It can't be changed after the alias is created.
	Name string `json:"name"`
	// TargetNamespace is the namespace the alias resolves to. The default namespace is reported as
	// "__default__".
	TargetNamespace string `json:"target_namespace"`
	// CreatedAt is when the alias was created.
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is when the alias was last repointed. It equals CreatedAt until the first
	// [NamespaceAliasService.Update], and advances on every Update, including one that repoints the
	// alias to its current target.
	UpdatedAt time.Time `json:"updated_at"`
}

// CreateNamespaceAliasParams holds the parameters for [NamespaceAliasService.Create].
type CreateNamespaceAliasParams struct {
	// Name (Required) is the name of the alias: 1-512 characters of printable ASCII, excluding space
	// and / ? # % & = \ ; +, and not "__default__", "." or "..". Namespaces and aliases share one set
	// of names.
	Name string
	// TargetNamespace (Required) is the namespace the alias resolves to. It must be an existing,
	// active namespace, not an alias. Use "__default__" for the default namespace; an empty value is
	// sent as is and rejected with [ReasonTargetNamespaceRequired].
	TargetNamespace string
}

// UpdateNamespaceAliasParams holds the parameters for [NamespaceAliasService.Update].
type UpdateNamespaceAliasParams struct {
	// TargetNamespace (Required) is the namespace the alias resolves to after the update, with the
	// same rules as [CreateNamespaceAliasParams].TargetNamespace.
	TargetNamespace string
}

// ListNamespaceAliasesParams holds the parameters for [NamespaceAliasService.List].
type ListNamespaceAliasesParams struct {
	// PaginationToken (Optional) is Pagination.Next from the previous response. It carries that
	// listing's filters; if Prefix or TargetNamespace is set too, it must match.
	PaginationToken *string
	// Limit (Optional) is the maximum number of aliases per page, 1-100. Defaults to 100.
	Limit *uint32
	// Prefix (Optional) returns only aliases whose names start with this value.
	Prefix *string
	// TargetNamespace (Optional) returns only aliases that resolve to this namespace. Use
	// "__default__" for the default namespace. Combines with Prefix.
	TargetNamespace *string
}

// ListNamespaceAliasesResponse is returned by [NamespaceAliasService.List].
type ListNamespaceAliasesResponse struct {
	// NamespaceAliases are the aliases on this page, ordered by name. It's empty, not nil, when no
	// alias matches.
	NamespaceAliases []*NamespaceAliasDescription `json:"namespace_aliases"`
	// Pagination holds the token for the next page, or is nil when there are no more results.
	Pagination *Pagination `json:"pagination,omitempty"`
	// TotalCount is the number of aliases in the index that match the filters, across all pages. It
	// can change between pages when aliases are created or deleted.
	TotalCount int32 `json:"total_count"`
}

// Create creates an alias that resolves to an existing namespace in the index. It returns once the
// alias resolves on every reader, which takes about a second; size ctx's deadline accordingly.
//
// If the alias already exists, Create fails with codes.AlreadyExists and
// [ReasonAliasAlreadyExists]. When the error's Metadata["target_namespace"] matches the target
// requested, an earlier attempt of this call created the alias, such as one retried after a timeout
// or by the Client's RetryPolicy.
//
// Parameters:
//   - ctx: A context.Context object controls the request's lifetime,
//     allowing for the request to be canceled or to timeout according to the context's deadline.
//   - in: A pointer to a [CreateNamespaceAliasParams] object.
//
// Returns a pointer to a [NamespaceAliasDescription] object or an error if the request fails.
//
// Example:
//
//	alias, err := idxConnection.NamespaceAliases.Create(ctx, &pinecone.CreateNamespaceAliasParams{
//		Name:            "products",
//		TargetNamespace: "catalog-v1",
//	})
//	if err != nil {
//		log.Fatalf("Failed to create namespace alias: %v", err)
//	}
//	fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
func (s *NamespaceAliasService) Create(ctx context.Context, in *CreateNamespaceAliasParams) (*NamespaceAliasDescription, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if in == nil {
		return nil, fmt.Errorf("in (*CreateNamespaceAliasParams) cannot be nil")
	}
	if in.Name == "" {
		return nil, fmt.Errorf("must specify a Name to create a namespace alias")
	}
	res, err := s.client.CreateNamespaceAlias(s.ctx(ctx), &db_data_grpc.CreateNamespaceAliasRequest{
		Name:            in.Name,
		TargetNamespace: in.TargetNamespace,
	})
	if err != nil {
		return nil, err
	}
	return toNamespaceAliasDescription(res), nil
}

// Describe returns an alias and the namespace it resolves to. It fails with codes.NotFound when no
// alias has that name.
//
// Parameters:
//   - ctx: A context.Context object controls the request's lifetime,
//     allowing for the request to be canceled or to timeout according to the context's deadline.
//   - name: The name of the alias to describe.
//
// Returns a pointer to a [NamespaceAliasDescription] object or an error if the request fails.
//
// Example:
//
//	alias, err := idxConnection.NamespaceAliases.Describe(ctx, "products")
//	if err != nil {
//		log.Fatalf("Failed to describe namespace alias: %v", err)
//	}
//	fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
func (s *NamespaceAliasService) Describe(ctx context.Context, name string) (*NamespaceAliasDescription, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("must specify a name to describe a namespace alias")
	}
	res, err := s.client.DescribeNamespaceAlias(s.ctx(ctx), &db_data_grpc.DescribeNamespaceAliasRequest{AliasName: name})
	if err != nil {
		return nil, err
	}
	return toNamespaceAliasDescription(res), nil
}

// Update repoints the named alias at another namespace. The change is atomic: on failure, the alias
// keeps its current target. It returns once the new target is live on every reader, which takes
// about a second, so reads through the alias that start after it returns need no polling.
// Repointing is safe to retry. It fails with codes.NotFound when no alias has that name.
//
// Parameters:
//   - ctx: A context.Context object controls the request's lifetime,
//     allowing for the request to be canceled or to timeout according to the context's deadline.
//   - name: The name of the alias to repoint.
//   - in: A pointer to an [UpdateNamespaceAliasParams] object.
//
// Returns a pointer to the updated [NamespaceAliasDescription] or an error if the request fails.
//
// Example:
//
//	alias, err := idxConnection.NamespaceAliases.Update(ctx, "products", &pinecone.UpdateNamespaceAliasParams{
//		TargetNamespace: "catalog-v2",
//	})
//	if err != nil {
//		log.Fatalf("Failed to repoint namespace alias: %v", err)
//	}
//	fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
func (s *NamespaceAliasService) Update(ctx context.Context, name string, in *UpdateNamespaceAliasParams) (*NamespaceAliasDescription, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("must specify a name to update a namespace alias")
	}
	if in == nil {
		return nil, fmt.Errorf("in (*UpdateNamespaceAliasParams) cannot be nil")
	}
	res, err := s.client.RepointNamespaceAlias(s.ctx(ctx), &db_data_grpc.RepointNamespaceAliasRequest{
		AliasName:       name,
		TargetNamespace: in.TargetNamespace,
	})
	if err != nil {
		return nil, err
	}
	return toNamespaceAliasDescription(res), nil
}

// Delete deletes the named alias; its target namespace and data are unchanged. Reads that still
// name the alias are treated as reads of a namespace that doesn't exist, returning empty results
// rather than an error, so move readers off the alias first. It returns once no reader resolves the
// alias, which takes about a second.
//
// It fails with codes.NotFound when no alias has that name; for a retried delete, that means the
// alias is already gone.
//
// Parameters:
//   - ctx: A context.Context object controls the request's lifetime,
//     allowing for the request to be canceled or to timeout according to the context's deadline.
//   - name: The name of the alias to delete.
//
// Returns an error if the request fails.
//
// Example:
//
//	err := idxConnection.NamespaceAliases.Delete(ctx, "products")
//	if err != nil {
//		log.Fatalf("Failed to delete namespace alias: %v", err)
//	}
func (s *NamespaceAliasService) Delete(ctx context.Context, name string) error {
	if err := s.check(); err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("must specify a name to delete a namespace alias")
	}
	_, err := s.client.DeleteNamespaceAlias(s.ctx(ctx), &db_data_grpc.DeleteNamespaceAliasRequest{AliasName: name})
	return err
}

// List returns one page of the index's aliases, ordered by name. To read every page, pass each
// response's Pagination.Next as PaginationToken until Pagination is nil.
//
// Parameters:
//   - ctx: A context.Context object controls the request's lifetime,
//     allowing for the request to be canceled or to timeout according to the context's deadline.
//   - in: Optional limit, filters, and pagination token; nil lists from the start with defaults.
//
// Returns a pointer to a [ListNamespaceAliasesResponse] object or an error if the request fails.
//
// Example:
//
//	target := "catalog-v1"
//	params := &pinecone.ListNamespaceAliasesParams{TargetNamespace: &target}
//	for {
//		page, err := idxConnection.NamespaceAliases.List(ctx, params)
//		if err != nil {
//			log.Fatalf("Failed to list namespace aliases: %v", err)
//		}
//		for _, alias := range page.NamespaceAliases {
//			fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
//		}
//		if page.Pagination == nil {
//			break
//		}
//		params = &pinecone.ListNamespaceAliasesParams{PaginationToken: &page.Pagination.Next}
//	}
func (s *NamespaceAliasService) List(ctx context.Context, in *ListNamespaceAliasesParams) (*ListNamespaceAliasesResponse, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	req := &db_data_grpc.ListNamespaceAliasesRequest{}
	if in != nil {
		req.PaginationToken = in.PaginationToken
		req.Limit = in.Limit
		req.Prefix = in.Prefix
		req.TargetNamespace = in.TargetNamespace
	}
	res, err := s.client.ListNamespaceAliases(s.ctx(ctx), req)
	if err != nil {
		return nil, err
	}
	return toListNamespaceAliasesResponse(res), nil
}

func (s *NamespaceAliasService) check() error {
	if s == nil || s.client == nil {
		return fmt.Errorf("NamespaceAliases is not initialized: create the IndexConnection with Client.Index")
	}
	return nil
}

func (s *NamespaceAliasService) ctx(ctx context.Context) context.Context {
	return withOutgoingMetadata(ctx, s.additionalMetadata)
}

func toNamespaceAliasDescription(a *db_data_grpc.NamespaceAliasDescription) *NamespaceAliasDescription {
	if a == nil {
		return nil
	}
	return &NamespaceAliasDescription{
		Name:            a.Name,
		TargetNamespace: a.TargetNamespace,
		CreatedAt:       timeFromProto(a.CreatedAt),
		UpdatedAt:       timeFromProto(a.UpdatedAt),
	}
}

func toListNamespaceAliasesResponse(res *db_data_grpc.ListNamespaceAliasesResponse) *ListNamespaceAliasesResponse {
	if res == nil {
		return nil
	}
	aliases := make([]*NamespaceAliasDescription, 0, len(res.NamespaceAliases))
	for _, a := range res.NamespaceAliases {
		aliases = append(aliases, toNamespaceAliasDescription(a))
	}
	return &ListNamespaceAliasesResponse{
		NamespaceAliases: aliases,
		Pagination:       toPaginationGrpc(res.Pagination),
		TotalCount:       derefOrDefault(res.TotalCount, 0),
	}
}

// timeFromProto returns the zero time for a nil timestamp, where AsTime would return the Unix epoch.
func timeFromProto(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}
