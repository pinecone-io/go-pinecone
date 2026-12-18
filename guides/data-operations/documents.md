# Working with documents

A document index is an index with a document schema, created with `CreateIndex` (see
[Create a document index](../index-management/indexes.md#create-a-document-index)). You read and write
its data through the Documents API, using these methods on `IndexConnection`. Document indexes support fields with
[integrated embedding](#integrated-embedding), where Pinecone embeds a field's text for you.

| Method | Description |
|--------|-------------|
| `UpsertDocuments` | Write documents, replacing any with the same `_id` |
| `SearchDocuments` | Rank documents with full-text, query-string, dense vector, sparse vector, or integrated embedding scoring, or a fusion of them |
| `FetchDocuments` | Retrieve documents by ID or by filter |
| `UpdateDocuments` | Patch fields on documents by ID, or on every document that matches a filter |
| `DeleteDocuments` | Delete documents by ID, by filter, or all at once |
| `ListDocuments` | List document IDs, optionally by prefix |

Vector indexes use the [Vectors API](./vectors.md) instead. The two APIs don't cross over, so writing vectors to a
document index returns an error.

The examples below assume an `IndexConnection` named `idxConnection` that targets a document index. For how to create
one, see [Targeting an index](../client-configuration.md#targeting-an-index). Each operation runs against the
connection's namespace.

## Documents

A `Document` is a `map[string]interface{}`. Every document needs an `"_id"` field and at least one field declared in
the index schema. Any field that isn't in the schema is stored on the document as metadata and indexed automatically
for filtering. Metadata values must be strings, numbers, booleans, or lists of strings.

The examples on this page use an index with two full-text-search fields:

```go
schema := pinecone.IndexSchema{
	Fields: map[string]pinecone.IndexSchemaField{
		"title": {String: &pinecone.StringField{FullTextSearch: &pinecone.FullTextSearchConfig{}}},
		"body":  {String: &pinecone.StringField{FullTextSearch: &pinecone.FullTextSearchConfig{}}},
	},
}
```

## Upsert documents

`UpsertDocuments` writes documents into the namespace. Upserting a document with an existing `_id` replaces the whole
document. To change only some fields, use [`UpdateDocuments`](#update-documents).

```go
res, err := idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
	Documents: []pinecone.Document{
		{"_id": "doc-1", "title": "Apple orchards", "body": "Apple trees are grown in orchards across the world.", "year": 2021},
		{"_id": "doc-2", "title": "Citrus groves", "body": "Oranges and lemons grow in warm climates.", "year": 2023},
		{"_id": "doc-3", "title": "Orchard pests", "body": "Codling moths are a common pest in apple orchards.", "year": 2024},
	},
})
if err != nil {
	log.Fatalf("Failed to upsert documents: %v", err)
}
fmt.Printf("Upserted %d documents\n", res.UpsertedCount)
```

These limits apply to upserts:

| Limit | Value |
|-------|-------|
| Documents per request | 1,000, or 96 on an index with [integrated embedding](#integrated-embedding) |
| Request size | 2 MB |
| Document size | 2 MB |
| `_id` length | 512 characters |
| Size per full-text-search field value | 100 KB |
| Tokens per full-text-search field value | 10,000 |
| Filterable metadata per document | 40 KB (full-text-search fields don't count) |

Documents are indexed asynchronously, so newly upserted documents may not be searchable right away. It can take up to
a minute, or longer with many indexed fields. If you need to read your writes, for example in a test, poll with a
bounded timeout until the expected results appear. To confirm that an index holds the documents you expect, see
[Check data freshness](https://docs.pinecone.io/guides/index-data/check-data-freshness).

## Search documents

`SearchDocuments` returns the `TopK` documents (1 to 10,000) ranked by the scoring methods in `ScoreBy`. Each
`DocumentScoringMethod` has a `Type`:

| Type | Scores by | Requires |
|------|-----------|----------|
| `"text"` | BM25 over full-text-search fields | `Fields` (one or more) and `Query` |
| `"query_string"` | A Lucene query string | `Query`, with `Fields` left empty |
| `"dense_vector"` | Dense vector similarity | `Fields` (exactly one dense vector field) and `Values` |
| `"sparse_vector"` | Sparse vector similarity | `Fields` (exactly one sparse vector field) and `SparseValues` |
| `"embed"` | Dense similarity to query text that Pinecone embeds | `Fields` (exactly one field that sets `Embed`) and `Query` |
| `"sparse_embed"` | Sparse similarity to query text that Pinecone embeds | `Fields` (exactly one field that sets `SparseEmbed`) and `Query` |

The `DocumentScoringType*` constants, such as `pinecone.DocumentScoringTypeEmbed`, hold these values.

A `"dense_vector"`, `"sparse_vector"`, `"embed"`, or `"sparse_embed"` method can share `ScoreBy` with other methods,
including another of the same type, only when `Fusion` is set; see [Rank fusion](#rank-fusion). Without `Fusion`,
several `"text"` and `"query_string"` methods are summed into one BM25 ranking.

By default, a match carries only its `Id` and `Score`. List the fields to return in `IncludeFields`, or pass
`[]string{"*"}` to return every field.

Search, fetch, and list responses report usage in `Usage`: `ReadUnits`, the read units the request consumed, and
`EgressBytes`, the billed size of the response in bytes.

### Full-text search

A `"text"` method ranks documents by BM25 relevance to the query. The query's terms are combined with OR, so a
document that contains any of them can match.

```go
query := "apple orchards"

res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 5,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: "text", Fields: []string{"title", "body"}, Query: &query},
	},
	IncludeFields: []string{"title"},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
for _, match := range res.Matches {
	if match.Score != nil {
		fmt.Printf("%s (%.3f): %v\n", match.Id, *match.Score, match.Fields["title"])
	}
}
```

`Score` is nil when the score isn't a finite number.

### Query strings

A `"query_string"` method takes a Lucene query string, which supports operators such as `AND`, `OR`, quoted phrases,
and boosting with `^`. Use field qualifiers (`field:(clause)`) to target a field, or leave them out to search every
full-text-search field. Unqualified terms are combined with OR.

```go
query := `title:(orchard) AND body:("apple orchards" OR pest)`

res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 5,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: "query_string", Query: &query},
	},
	IncludeFields: []string{"*"},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

For the full syntax, see [Query syntax](https://docs.pinecone.io/guides/search/full-text-search/query-syntax).

### Vector search

To search by vector similarity, the index needs a dense or sparse vector field, and each document stores its vector
under that field's name:

```go
// The index schema declares "your_vector" as a DenseVectorField with Dimension 3.
_, err := idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
	Documents: []pinecone.Document{
		{"_id": "doc-1", "your_vector": []float32{0.1, 0.2, 0.3}, "genre": "drama"},
	},
})
if err != nil {
	log.Fatalf("Failed to upsert documents: %v", err)
}

queryVector := []float32{0.1, 0.2, 0.3}

res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 10,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: "dense_vector", Fields: []string{"your_vector"}, Values: &queryVector},
	},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

For a sparse vector field, set `Type` to `"sparse_vector"` and pass `SparseValues`:

```go
res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 10,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{
			Type:   "sparse_vector",
			Fields: []string{"sparse_terms"},
			SparseValues: &pinecone.SparseValues{
				Indices: []uint32{10, 45, 16},
				Values:  []float32{0.5, 0.5, 0.2},
			},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

### Filter search results

`Filter` narrows the documents searched before they're scored. It accepts the metadata operators `$eq`, `$ne`, `$gt`,
`$gte`, `$lt`, `$lte`, `$in`, `$nin`, `$exists`, `$and`, `$or`, and `$not`. Top-level keys are combined with AND, and
each `$in` or `$nin` accepts up to 10,000 values.

```go
query := "orchard"

res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 5,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: "text", Fields: []string{"body"}, Query: &query},
	},
	Filter: map[string]interface{}{
		"year": map[string]interface{}{"$gte": 2022},
	},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

Filters on search and fetch requests also accept three text-match operators on full-text-search fields:

| Operator | Matches documents where the field |
|----------|-----------------------------------|
| `$match_phrase` | Contains the exact phrase |
| `$match_all` | Contains every token, in any order |
| `$match_any` | Contains at least one token |

Text-match operators reuse the field's tokenizer and stemmer, and treat their value as literal text. They compose with
metadata operators under `$and`, `$or`, and `$not`. A common pattern is to rank by a dense vector and require a phrase
with a filter:

```go
res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 10,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: "dense_vector", Fields: []string{"your_vector"}, Values: &queryVector},
	},
	Filter: map[string]interface{}{
		"$and": []interface{}{
			map[string]interface{}{"body": map[string]interface{}{"$match_phrase": "apple orchards"}},
			map[string]interface{}{"body": map[string]interface{}{"$not": map[string]interface{}{"$match_any": "citrus lemon"}}},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

Filtered updates and deletes don't accept text-match operators. To update or delete documents by their text, search or
fetch the matching IDs first.

For more on filters, see [Filter by metadata](https://docs.pinecone.io/guides/search/filter-by-metadata).

### Rank fusion

To rank by several kinds of scoring in one search, such as full-text search and a dense vector, set `Fusion`. Each
method in `ScoreBy` ranks documents on its own, and Pinecone fuses the rankings with reciprocal rank fusion (RRF). The
fused ranking orders documents by the sum, over the methods that returned them, of `weight / (RankConstant + rank)`,
where `rank` is the document's 1-based position in that method's ranking.

```go
query := "apple orchards"
queryVector := []float32{0.1, 0.2, 0.3}

res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 10,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: pinecone.DocumentScoringTypeText, Fields: []string{"title", "body"}, Query: &query},
		{Type: pinecone.DocumentScoringTypeDenseVector, Fields: []string{"your_vector"}, Values: &queryVector},
	},
	Fusion: &pinecone.DocumentFusion{Type: pinecone.DocumentFusionTypeRRF},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

With only `Type` set, every method has a weight of 1 and `RankConstant` is 60. The window, the number of top-ranked
documents each method contributes to fusion, defaults to a value clamped to the range 100–1,000, then raised to `TopK`
if needed.

#### Weights and windows

To tune the fusion, give every method an `Alias` and set its options in `Fusion.Clauses`, keyed by alias. This search
counts the dense ranking twice as much as the full-text one and uses a `RankConstant` of 20:

```go
res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 10,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: pinecone.DocumentScoringTypeText, Fields: []string{"title", "body"}, Query: &query, Alias: "lexical"},
		{Type: pinecone.DocumentScoringTypeDenseVector, Fields: []string{"your_vector"}, Values: &queryVector, Alias: "semantic"},
	},
	Fusion: &pinecone.DocumentFusion{
		Type:         pinecone.DocumentFusionTypeRRF,
		RankConstant: new(int64(20)),
		Clauses: map[string]pinecone.DocumentFusionClause{
			"lexical":  {Weight: new(float32(1))},
			"semantic": {Weight: new(float32(2))},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
```

| Setting | Where | Default | Rule |
|---------|-------|---------|------|
| `Alias` | Each `DocumentScoringMethod` | None | Set on every method or on none; unique and non-empty |
| `Weight` | Each entry in `Fusion.Clauses` | 1 on every method, when no method sets one | Greater than 0 and finite; set for every method or for none |
| `Window` | `Fusion.Window`, or each entry in `Fusion.Clauses` | Chosen by Pinecone | From `TopK` to 10,000; set it in one place, and per method either for every method or for none |
| `RankConstant` | `Fusion` | 60 | At least 1 |

A fused search takes at least 2 methods, and at most 5 on an on-demand index or 10 on a dedicated index
([contact Support](https://app.pinecone.io/organizations/-/settings/support/ticket) if you need more), and every key in
`Fusion.Clauses` must name an alias.

#### Fused scores

A fused match's `Score` is its RRF score, not a BM25 score or a vector similarity.

Set `IncludeScores` to see how each method ranked a match. `ClauseScores` then holds one `DocumentClauseScore` per
method: `ClauseScores[i]` belongs to `ScoreBy[i]`, whatever the aliases. `Rank` is nil when that method didn't rank the
match within its window. `Score` is the method's own score, and is nil when `Rank` is nil or the score isn't finite:

```go
res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 10,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: pinecone.DocumentScoringTypeText, Fields: []string{"title", "body"}, Query: &query},
		{Type: pinecone.DocumentScoringTypeDenseVector, Fields: []string{"your_vector"}, Values: &queryVector},
	},
	Fusion: &pinecone.DocumentFusion{Type: pinecone.DocumentFusionTypeRRF, IncludeScores: true},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
for _, match := range res.Matches {
	for i, clause := range match.ClauseScores {
		if clause.Rank == nil {
			fmt.Printf("%s: not ranked by ScoreBy[%d]\n", match.Id, i)
			continue
		}
		fmt.Printf("%s: rank %d in ScoreBy[%d]\n", match.Id, *clause.Rank, i)
		if clause.Score != nil {
			fmt.Printf("  score %.3f\n", *clause.Score)
		}
	}
}
```

For background on how RRF combines rankings, see
[Reciprocal rank fusion](https://docs.pinecone.io/guides/search/reciprocal-rank-fusion).

## Integrated embedding

With integrated embedding, Pinecone embeds a field's text for you. Set `Embed` (dense) or `SparseEmbed` (sparse) on a
`StringField`, upsert plain text, and search with query text. Pinecone embeds document text with a hosted model on
upsert and update, and embeds the query with the same model on search. You never handle the vectors.

```go
model := "llama-text-embed-v2"

_, err := pc.CreateIndex(ctx, &pinecone.CreateIndexRequest{
	Name: "embedded-articles",
	Schema: pinecone.IndexSchema{
		Fields: map[string]pinecone.IndexSchemaField{
			"body": {String: &pinecone.StringField{
				Embed:       &pinecone.EmbedConfig{Model: &model},
				SparseEmbed: &pinecone.SparseEmbedConfig{},
			}},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to create index: %v", err)
}
```

Every field of `EmbedConfig` and `SparseEmbedConfig` is optional. An empty `EmbedConfig` selects the default model, at
its default dimension and metric. The configuration is fixed at creation. `DescribeIndex` reports it resolved, with
every omitted field filled in from the model. `WriteParameters` and `ReadParameters` set the model parameters used to
embed document text and query text. To see which parameters a model accepts, call `pc.Inference.DescribeModel` and read `SupportedParameters`.
`ProcessingLocation` sets where the dense model processes your data, such as `"us"`. When it's omitted, the model's
default processing location is used. Supported locations depend on the model and your plan; see
[Processing locations](https://docs.pinecone.io/guides/index-data/processing-locations).

An index has one dense slot and one sparse slot. At most one field can be a `DenseVectorField` or set `Embed`, and at
most one can be a `SparseVectorField` or set `SparseEmbed`. A single field can set `Embed` and `SparseEmbed` together,
and full-text search as well.

Upsert documents with the field's text as a string:

```go
res, err := idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
	Documents: []pinecone.Document{
		{"_id": "article-1", "body": "Plant apple trees in a sunny orchard with well-drained soil.", "category": "gardening"},
	},
})
if err != nil {
	log.Fatalf("Failed to upsert documents: %v", err)
}
if res.Usage != nil {
	fmt.Printf("Embedded %d tokens\n", res.Usage.EmbedTotalTokens)
}
```

`UpsertDocumentsResponse.Usage` and `UpdateDocumentsResponse.Usage` report `EmbedTotalTokens`, the tokens Pinecone
embedded for the write. `Usage` is nil when the request embedded nothing.

Search with an `"embed"` or `"sparse_embed"` method that names the field and passes the query as text:

```go
query := "how do I grow fruit trees"

res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 5,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{Type: pinecone.DocumentScoringTypeEmbed, Fields: []string{"body"}, Query: &query},
	},
	IncludeFields: []string{"body"},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
if res.Usage.EmbedTotalTokens != nil {
	fmt.Printf("Embedded %d query tokens\n", *res.Usage.EmbedTotalTokens)
}
```

Like a vector method, an `"embed"` or `"sparse_embed"` method can share `ScoreBy` with other methods only through
[rank fusion](#rank-fusion).
`Usage.EmbedTotalTokens` counts the query tokens Pinecone embedded, and is nil when the response doesn't report it.

### Per-search model parameters

An `"embed"` method embeds the query with the field's `ReadParameters`. To override them for one search, set
`Parameters`. Only `task_type` can be set, and only on a field whose model takes one: look for `task_type` in the
model's `SupportedParameters` from `pc.Inference.DescribeModel` or `pc.Inference.ListModels`. The task must be
compatible with the field's write `task_type`; for example, a field written with `classification` accepts only
`classification`. A `"sparse_embed"` method takes no `Parameters`.

The default model takes no `task_type`, so this example creates its own `fact-checks` index, whose `body` field embeds
with `gemini-embedding-2` for retrieval, waits for it to be ready, and connects to it:

```go
model := "gemini-embedding-2"
writeParameters := map[string]interface{}{"task_type": "retrieval_document"}

_, err := pc.CreateIndex(ctx, &pinecone.CreateIndexRequest{
	Name: "fact-checks",
	Schema: pinecone.IndexSchema{
		Fields: map[string]pinecone.IndexSchemaField{
			"body": {String: &pinecone.StringField{
				Embed: &pinecone.EmbedConfig{Model: &model, WriteParameters: &writeParameters},
			}},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to create index: %v", err)
}

var factIndex *pinecone.Index
for {
	factIndex, err = pc.DescribeIndex(ctx, "fact-checks")
	if err != nil {
		log.Fatalf("Failed to describe index: %v", err)
	}
	if factIndex.Status != nil && factIndex.Status.Ready {
		break
	}
	time.Sleep(5 * time.Second)
}

factChecks, err := pc.Index(pinecone.NewIndexConnParams{Host: factIndex.Host, Namespace: "claims-en"})
if err != nil {
	log.Fatalf("Failed to create IndexConnection for Host %v: %v", factIndex.Host, err)
}
defer factChecks.Close()

_, err = factChecks.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
	Documents: []pinecone.Document{
		{"_id": "fact-1", "body": "The Eiffel Tower is 330 m tall."},
	},
})
if err != nil {
	log.Fatalf("Failed to upsert documents: %v", err)
}

query := "Is the Eiffel Tower taller than 300 m?"

res, err := factChecks.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
	TopK: 5,
	ScoreBy: []pinecone.DocumentScoringMethod{
		{
			Type:       pinecone.DocumentScoringTypeEmbed,
			Fields:     []string{"body"},
			Query:      &query,
			Parameters: map[string]interface{}{"task_type": "fact_verification"},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to search documents: %v", err)
}
fmt.Printf("Found %d documents\n", len(res.Matches))
```

### Stored text

By default, the field's text is stored, and stored text is always indexed for full-text search. So a field that sets
only `Embed` also supports `"text"` and `"query_string"` methods, and `DescribeIndex` reports `FullTextSearch` with
default settings.

`StoreText` is only meaningful as `false`, on a field that sets `Embed` or `SparseEmbed`. The API rejects `StoreText`
false on a field without `Embed` or `SparseEmbed`, and together with `FullTextSearch`, each with a 400. Turning off text
storage can save space when the field is only used for similarity search, or keep sensitive text out of Pinecone:

```go
storeText := false

_, err := pc.CreateIndex(ctx, &pinecone.CreateIndexRequest{
	Name: "embedded-notes",
	Schema: pinecone.IndexSchema{
		Fields: map[string]pinecone.IndexSchemaField{
			"notes": {String: &pinecone.StringField{Embed: &pinecone.EmbedConfig{}, StoreText: &storeText}},
		},
	},
})
if err != nil {
	log.Fatalf("Failed to create index: %v", err)
}
```

An unstored field has no full-text search. It can only be searched with an `"embed"` or `"sparse_embed"` method, and
`$match_*` filters can't use it. Its text can't be returned either: a fetch or search whose `IncludeFields` names it is
rejected with a 400, and `[]string{"*"}` leaves it out. If you're not sure whether you'll need full-text search, keep
text storage on, for more search flexibility later. Like the rest of the schema, it can't be changed after creation.

### Request limits

An upsert or update request against a document index with integrated embedding carries at most 96 documents, rather than the
usual 1,000. Split larger writes into requests of 96 documents or fewer.

On API version `2026-10`, these errors name their cause in `PineconeError.Reason`, and `TypedDetails()` reads the facts
that come with it:

- `pinecone.ReasonTooManyDocuments` (`INVALID_ARGUMENT`): the request has more documents than the operation takes.
  `LimitDocuments` and `ActualDocuments` give the limit and the count you sent.
- `pinecone.ReasonRateLimitExceeded` (`RESOURCE_EXHAUSTED`): an embedding rate limit was hit. Retry after backing off.
- `pinecone.ReasonMonthlyLimitExceeded` (`RESOURCE_EXHAUSTED`): the monthly embedding limit was hit. Retrying fails until
  the limit resets or the plan changes.

The two embedding limits set `Field` and `Model`. Other errors may not set a reason, so branch on `ErrorCode` when
`Reason` is empty or one you don't recognize.

```go
_, err := idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{Documents: documents})
var pcErr *pinecone.PineconeError
if errors.As(err, &pcErr) && pcErr.Reason == pinecone.ReasonTooManyDocuments {
	if d := pcErr.TypedDetails(); d != nil && d.LimitDocuments != nil {
		fmt.Printf("send at most %d documents per request\n", *d.LimitDocuments)
	}
}
```

## Fetch documents

`FetchDocuments` retrieves documents by ID (up to 1,000 per request) or by filter. Set exactly one of `Ids` or `Filter`.
`IncludeFields` limits the fields returned. When it's empty, every field is returned.

```go
res, err := idxConnection.FetchDocuments(ctx, &pinecone.FetchDocumentsRequest{
	Ids: []string{"doc-1", "doc-2"},
})
if err != nil {
	log.Fatalf("Failed to fetch documents: %v", err)
}
for id, doc := range res.Documents {
	fmt.Printf("%s: %v\n", id, doc["title"])
}
```

A fetch by filter returns one page at a time, with 100 documents per page by default and 10,000 at most (set `Limit`
to change it). When more documents match, the response has a `Pagination.Next` token. Pass it as `PaginationToken` to
get the next page:

```go
filter := map[string]interface{}{"year": map[string]interface{}{"$gte": 2022}}
var token *string

for {
	res, err := idxConnection.FetchDocuments(ctx, &pinecone.FetchDocumentsRequest{
		Filter:          filter,
		PaginationToken: token,
	})
	if err != nil {
		log.Fatalf("Failed to fetch documents: %v", err)
	}
	for id := range res.Documents {
		fmt.Println(id)
	}
	if res.Pagination == nil || res.Pagination.Next == "" {
		break
	}
	token = &res.Pagination.Next
}
```

## Update documents

`UpdateDocuments` patches documents in one of two ways, which you can't combine in one request.

To update documents by ID, pass up to 1,000 partial documents. Each one names a document by `_id`. Its other entries
set those fields, and an optional `"_remove_fields"` entry lists fields to remove. Fields you don't mention are left
unchanged, and an update to an ID that doesn't exist has no effect. Null values are rejected, so list a field in
`"_remove_fields"` to delete it.

```go
_, err := idxConnection.UpdateDocuments(ctx, &pinecone.UpdateDocumentsRequest{
	Documents: []pinecone.Document{
		{"_id": "doc-1", "year": 2022, "_remove_fields": []string{"draft"}},
	},
})
if err != nil {
	log.Fatalf("Failed to update documents: %v", err)
}
```

To update every document that matches a filter, pass `Filter` with `SetFields`, `RemoveFields`, or both. A filtered
update can change metadata fields only. It rejects fields declared in the schema, so patch those by ID. The response's
`MatchedRecords` reports how many documents matched the filter when the update was accepted:

```go
res, err := idxConnection.UpdateDocuments(ctx, &pinecone.UpdateDocumentsRequest{
	Filter:    map[string]interface{}{"year": map[string]interface{}{"$lt": 2023}},
	SetFields: map[string]interface{}{"archived": true},
})
if err != nil {
	log.Fatalf("Failed to update documents: %v", err)
}
if res.MatchedRecords != nil {
	fmt.Printf("Matched %d documents\n", *res.MatchedRecords)
}
```

Updates are applied asynchronously.

## Delete documents

`DeleteDocuments` deletes documents by ID (up to 1,000 per request), by filter, or all documents in the namespace. Set
exactly one of `Ids`, `Filter`, or `DeleteAll`. Deletes are applied asynchronously.

```go
// Delete by ID.
_, err := idxConnection.DeleteDocuments(ctx, &pinecone.DeleteDocumentsRequest{
	Ids: []string{"doc-1"},
})
if err != nil {
	log.Fatalf("Failed to delete documents: %v", err)
}

// Delete every document that matches a filter.
res, err := idxConnection.DeleteDocuments(ctx, &pinecone.DeleteDocumentsRequest{
	Filter: map[string]interface{}{"archived": map[string]interface{}{"$eq": true}},
})
if err == nil && res.MatchedRecords != nil {
	fmt.Printf("Matched %d documents\n", *res.MatchedRecords)
}

// Delete every document in the namespace.
_, err = idxConnection.DeleteDocuments(ctx, &pinecone.DeleteDocumentsRequest{
	DeleteAll: true,
})
```

Only a filtered delete reports `MatchedRecords`. An empty `Filter` is rejected rather than matching every document, so
use `DeleteAll` to clear the namespace.

## List documents

`ListDocuments` lists document IDs in the namespace in sorted order, optionally limited to IDs that start with
`Prefix`. Results are paginated the same way as a fetch by filter:

```go
prefix := "doc-"
var token *string

for {
	res, err := idxConnection.ListDocuments(ctx, &pinecone.ListDocumentsRequest{
		Prefix:          &prefix,
		PaginationToken: token,
	})
	if err != nil {
		log.Fatalf("Failed to list documents: %v", err)
	}
	for _, doc := range res.Documents {
		fmt.Println(doc.Id)
	}
	if res.Pagination == nil || res.Pagination.Next == "" {
		break
	}
	token = &res.Pagination.Next
}
```
