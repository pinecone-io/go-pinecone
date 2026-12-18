# Namespaces

A namespace is a partition within an index. Every data operation targets one namespace, whether it uses the Documents
API, the Vectors API, or the legacy Records API. An `IndexConnection` targets the namespace you set when you created it, or
the default namespace, `__default__`. For details, see
[Targeting an index](../client-configuration.md#targeting-an-index). To learn more about namespaces, see
[Manage namespaces](https://docs.pinecone.io/guides/manage-data/manage-namespaces).

Writing to a namespace that doesn't exist creates it. You can also create and manage namespaces directly. These
operations are supported only on serverless indexes.

The examples below assume an `IndexConnection` named `idxConnection`.

## Create a namespace

```go
ns, err := idxConnection.CreateNamespace(ctx, &pinecone.CreateNamespaceParams{
	Name: "example-namespace",
})
if err != nil {
	log.Fatalf("Failed to create namespace: %v", err)
}
fmt.Printf("Created namespace %s\n", ns.Name)
```

To index only some metadata fields for filtering, set `Schema` to a `MetadataSchema` that lists up to 50 fields, each
with `Filterable: true`. When `Schema` is nil, the namespace uses the index's metadata configuration. Creating a
namespace that already exists fails.

## List namespaces

`ListNamespaces` returns one page of namespaces at a time, with up to 100 per page (the default). To list only
namespaces whose names start with a string, set `Prefix`.

```go
limit := uint32(10)
var token *string

for {
	res, err := idxConnection.ListNamespaces(ctx, &pinecone.ListNamespacesParams{
		Limit:           &limit,
		PaginationToken: token,
	})
	if err != nil {
		log.Fatalf("Failed to list namespaces: %v", err)
	}
	for _, ns := range res.Namespaces {
		fmt.Printf("%s: %d records\n", ns.Name, ns.RecordCount)
	}
	if res.Pagination == nil || res.Pagination.Next == "" {
		break
	}
	token = &res.Pagination.Next
}
```

## Describe a namespace

```go
ns, err := idxConnection.DescribeNamespace(ctx, "example-namespace")
if err != nil {
	log.Fatalf("Failed to describe namespace: %v", err)
}
fmt.Printf("%s: %d records, %d bytes\n", ns.Name, ns.RecordCount, ns.SizeBytes)
```

`SizeBytes` is approximate. It reads 0 for data written before size tracking, and can still count recently deleted data.

## Delete a namespace

Deleting a namespace deletes every record in it. This can't be undone.

```go
err := idxConnection.DeleteNamespace(ctx, "example-namespace")
if err != nil {
	log.Fatalf("Failed to delete namespace: %v", err)
}
```

To describe or delete the default namespace, pass `"__default__"` or `""`.

While a namespace alias points to a namespace, deleting the namespace fails with `codes.FailedPrecondition` and the
reason `pinecone.ReasonNamespaceTargetedByAlias`. Repoint or delete those aliases first; to find them, see
[List aliases](#list-aliases).

## Namespace aliases

A namespace alias is a second name for a namespace. Readers name the alias, and you repoint it when the data behind it
changes. For example, you can rebuild a catalog in a new namespace and then move every reader to it at once, without
changing reader code. For details, see
[Manage namespace aliases](https://docs.pinecone.io/guides/manage-data/namespace-aliases/manage-aliases).

- An alias points to one existing, active namespace. Many aliases can point to the same namespace, and an alias can't
  point to another alias.
- Reads that name an alias are served by its target namespace, whichever API they use: vector fetch, list, and
  query; document search, fetch, and list; and `SearchRecords`. The response's `Namespace` field names the target.
- Writes that name an alias are rejected; write to the target namespace instead. The error depends on the API:

  | Operation | Error when the namespace is an alias |
  |---|---|
  | `UpsertVectors` | gRPC `codes.AlreadyExists`, reason `pinecone.ReasonNameInUseByAlias` |
  | `UpdateVector`, `UpdateVectorsByMetadata`, `DeleteVectors*` | gRPC `codes.FailedPrecondition`, reason `pinecone.ReasonWriteToAlias` |
  | `UpsertDocuments`, `UpsertRecords` | `*pinecone.PineconeError` with `Code` 409, no reason |
  | `UpdateDocuments`, `DeleteDocuments` | `*pinecone.PineconeError` with `Code` 412, no reason |
- Namespaces and aliases share one set of names.
- `ListNamespaces` and `DescribeIndexStats` report namespaces only, never aliases.
- Aliases must be enabled for the index. Otherwise every alias call fails with `codes.Unimplemented`.

Aliases belong to the index, so `idxConnection.NamespaceAliases` manages them whichever namespace the connection
targets. The alias methods use gRPC; `pinecone.ErrorInfoFrom(err)` reads the reason from their errors.

### Create an alias

```go
alias, err := idxConnection.NamespaceAliases.Create(ctx, &pinecone.CreateNamespaceAliasParams{
	Name:            "products",
	TargetNamespace: "catalog-v1",
})
if err != nil {
	log.Fatalf("Failed to create namespace alias: %v", err)
}
fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
```

To point an alias at the default namespace, set `TargetNamespace` to `"__default__"`; an empty value is rejected.

`Create` returns once the alias resolves on every reader, which takes about a second. A create retried after a timeout,
by you or by the client's `RetryPolicy`, can fail with `pinecone.ReasonAliasAlreadyExists` even though the first attempt
succeeded. When the error's `target_namespace` metadata matches your target, treat it as success:

```go
_, err := idxConnection.NamespaceAliases.Create(ctx, &pinecone.CreateNamespaceAliasParams{
	Name:            "products",
	TargetNamespace: "catalog-v1",
})
if info, ok := pinecone.ErrorInfoFrom(err); ok && info.Reason == pinecone.ReasonAliasAlreadyExists &&
	info.Metadata["target_namespace"] == "catalog-v1" {
	err = nil // the alias already points where we want it
}
if err != nil {
	log.Fatalf("Failed to create namespace alias: %v", err)
}
```

### Read through an alias

Name the alias wherever a read takes a namespace:

```go
readers := idxConnection.WithNamespace("products")
res, err := readers.FetchVectors(ctx, []string{"sku-1"})
if err != nil {
	log.Fatalf("Failed to fetch: %v", err)
}
fmt.Println("served by", res.Namespace) // catalog-v1
```

### Repoint an alias

`Update` repoints an alias at another namespace. The change is atomic, and reads through the alias that start after it
returns are served from the new namespace, with no polling. It's safe to retry.

```go
alias, err := idxConnection.NamespaceAliases.Update(ctx, "products", &pinecone.UpdateNamespaceAliasParams{
	TargetNamespace: "catalog-v2",
})
if err != nil {
	log.Fatalf("Failed to repoint namespace alias: %v", err)
}
fmt.Printf("%s now points to %s (updated %s)\n", alias.Name, alias.TargetNamespace, alias.UpdatedAt)
```

### Describe an alias

```go
alias, err := idxConnection.NamespaceAliases.Describe(ctx, "products")
if err != nil {
	log.Fatalf("Failed to describe namespace alias: %v", err)
}
fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
```

`DescribeNamespace` can't describe an alias. It fails with `pinecone.ReasonNamespaceOperationOnAlias`.

### List aliases

`List` returns one page of aliases, ordered by name. Filter by `Prefix`, `TargetNamespace`, or both, and follow
`Pagination.Next` for more pages; the token carries the filters.

```go
prefix := "prod"
params := &pinecone.ListNamespaceAliasesParams{Prefix: &prefix}
for {
	page, err := idxConnection.NamespaceAliases.List(ctx, params)
	if err != nil {
		log.Fatalf("Failed to list namespace aliases: %v", err)
	}
	for _, alias := range page.NamespaceAliases {
		fmt.Printf("%s -> %s\n", alias.Name, alias.TargetNamespace)
	}
	if page.Pagination == nil {
		break
	}
	params = &pinecone.ListNamespaceAliasesParams{PaginationToken: &page.Pagination.Next}
}
```

To find the aliases that point to a namespace, such as before deleting it, filter by `TargetNamespace`:

```go
target := "catalog-v1"
page, err := idxConnection.NamespaceAliases.List(ctx, &pinecone.ListNamespaceAliasesParams{TargetNamespace: &target})
if err != nil {
	log.Fatalf("Failed to list namespace aliases: %v", err)
}
fmt.Printf("%d aliases point to %s\n", page.TotalCount, target)
```

### Delete an alias

Deleting an alias leaves its target namespace and data unchanged. Reads that still name the alias return empty
results, not an error, so move readers off the alias first.

```go
err := idxConnection.NamespaceAliases.Delete(ctx, "products")
if err != nil {
	log.Fatalf("Failed to delete namespace alias: %v", err)
}
```

If a retried delete fails with `codes.NotFound`, the alias is gone.
