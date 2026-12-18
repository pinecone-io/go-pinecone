package pinecone_test

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/pinecone-io/go-pinecone/v8/pinecone"
)

// The examples in this file have no Output comment, so go test compiles them but never runs
// them. They call the live Pinecone API and are here to be shown on pkg.go.dev and kept
// compiling, not to test behavior.

// ExampleNewClient_withRetries enables automatic retries with exponential backoff.
// A RetryPolicy applies to both the REST (control/data/inference) and gRPC (data
// plane) clients. gRPC RESOURCE_EXHAUSTED and UNAVAILABLE are retried. A REST 429 is
// retried unless its reason is MONTHLY_LIMIT_EXCEEDED, a REST 501 is never retried, and
// other REST 5xx and transport errors are retried only for idempotent methods (GET, PUT,
// DELETE). See [pinecone.RetryPolicy].
func ExampleNewClient_withRetries() {
	pc, err := pinecone.NewClient(pinecone.NewClientParams{
		ApiKey:      os.Getenv("PINECONE_API_KEY"),
		RetryPolicy: pinecone.DefaultRetryPolicy(), // 3 retries, 500ms base, 30s cap, 2x
	})
	if err != nil {
		log.Fatalf("failed to create Client: %v", err)
	}

	// Requests made through pc now retry rate-limited and transient failures.
	_, err = pc.ListIndexes(context.Background())
	if err != nil {
		log.Fatalf("failed to list indexes: %v", err)
	}
}

// ExampleRetryPolicy configures a custom retry policy instead of the default.
func ExampleRetryPolicy() {
	policy := &pinecone.RetryPolicy{
		MaxRetries:        5,
		BaseDelay:         time.Second,
		MaxDelay:          time.Minute,
		BackoffMultiplier: 2,
	}

	pc, err := pinecone.NewClient(pinecone.NewClientParams{
		ApiKey:      os.Getenv("PINECONE_API_KEY"),
		RetryPolicy: policy,
	})
	if err != nil {
		log.Fatalf("failed to create Client: %v", err)
	}
	_ = pc
}

// Example_fullTextSearch creates an index with two full-text-search fields, upserts documents,
// and ranks them by BM25 relevance to a query. It mirrors the full-text search quickstart in
// the README.
func Example_fullTextSearch() {
	ctx := context.Background()

	// Reads the API key from the PINECONE_API_KEY environment variable.
	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	_, err = pc.CreateIndex(ctx, &pinecone.CreateIndexRequest{
		Name: "articles",
		Schema: pinecone.IndexSchema{
			Fields: map[string]pinecone.IndexSchemaField{
				"title": {String: &pinecone.StringField{FullTextSearch: &pinecone.FullTextSearchConfig{}}},
				"body":  {String: &pinecone.StringField{FullTextSearch: &pinecone.FullTextSearchConfig{}}},
			},
		},
	})
	if err != nil {
		log.Fatalf("Failed to create index: %v", err)
	}

	// Index creation returns before the index is ready to serve requests.
	var idx *pinecone.Index
	for {
		idx, err = pc.DescribeIndex(ctx, "articles")
		if err != nil {
			log.Fatalf("Failed to describe index: %v", err)
		}
		if idx.Status != nil && idx.Status.Ready {
			break
		}
		time.Sleep(5 * time.Second)
	}

	idxConnection, err := pc.Index(pinecone.NewIndexConnParams{Host: idx.Host, Namespace: "example-namespace"})
	if err != nil {
		log.Fatalf("Failed to create IndexConnection: %v", err)
	}
	defer idxConnection.Close()

	_, err = idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
		Documents: []pinecone.Document{
			{"_id": "doc-1", "title": "Apple orchards", "body": "Apple trees are grown in orchards across the world.", "year": 2021},
			{"_id": "doc-2", "title": "Citrus groves", "body": "Oranges and lemons grow in warm climates.", "year": 2023},
			{"_id": "doc-3", "title": "Orchard pests", "body": "Codling moths are a common pest in apple orchards.", "year": 2024},
		},
	})
	if err != nil {
		log.Fatalf("Failed to upsert documents: %v", err)
	}

	// Documents are indexed asynchronously and can take up to a minute to become searchable.
	time.Sleep(30 * time.Second)

	query := "apple orchards"
	res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
		TopK: 3,
		ScoreBy: []pinecone.DocumentScoringMethod{
			{Type: "text", Fields: []string{"title", "body"}, Query: &query},
		},
		IncludeFields: []string{"title"},
	})
	if err != nil {
		log.Fatalf("Failed to search documents: %v", err)
	}
	for _, match := range res.Matches {
		fmt.Printf("%s: %v\n", match.Id, match.Fields["title"])
	}
}

// Example_bringYourOwnVectors creates a vector index, upserts records with vectors you've
// generated, and queries by similarity. It mirrors the bring-your-own-vectors quickstart in the
// README.
func Example_bringYourOwnVectors() {
	ctx := context.Background()

	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	metric := pinecone.IndexMetricCosine
	dimension := int32(3)

	_, err = pc.CreateServerlessIndex(ctx, &pinecone.CreateServerlessIndexRequest{
		Name:      "docs-example",
		Cloud:     pinecone.CloudAWS,
		Region:    "us-east-1",
		Metric:    &metric,
		Dimension: &dimension,
	})
	if err != nil {
		log.Fatalf("Failed to create index: %v", err)
	}

	var idx *pinecone.Index
	for {
		idx, err = pc.DescribeIndex(ctx, "docs-example")
		if err != nil {
			log.Fatalf("Failed to describe index: %v", err)
		}
		if idx.Status != nil && idx.Status.Ready {
			break
		}
		time.Sleep(5 * time.Second)
	}

	idxConnection, err := pc.Index(pinecone.NewIndexConnParams{Host: idx.Host, Namespace: "example-namespace"})
	if err != nil {
		log.Fatalf("Failed to create IndexConnection: %v", err)
	}
	defer idxConnection.Close()

	_, err = idxConnection.UpsertVectors(ctx, []*pinecone.Vector{
		{Id: "A", Values: &[]float32{0.1, 0.2, 0.3}},
		{Id: "B", Values: &[]float32{0.3, 0.2, 0.1}},
	})
	if err != nil {
		log.Fatalf("Failed to upsert vectors: %v", err)
	}

	res, err := idxConnection.QueryByVectorValues(ctx, &pinecone.QueryByVectorValuesRequest{
		Vector: []float32{0.1, 0.2, 0.3},
		TopK:   2,
	})
	if err != nil {
		log.Fatalf("Failed to query: %v", err)
	}
	for _, match := range res.Matches {
		fmt.Printf("%s: %f\n", match.Vector.Id, match.Score)
	}
}

// Example_integratedEmbedding creates a document index whose "body" field uses integrated
// embedding, so Pinecone embeds its text with a hosted model, then upserts and searches with plain
// text. It mirrors the integrated embedding quickstart in the README.
func Example_integratedEmbedding() {
	ctx := context.Background()

	// Reads the API key from the PINECONE_API_KEY environment variable.
	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	_, err = pc.CreateIndex(ctx, &pinecone.CreateIndexRequest{
		Name: "embedded-articles",
		Schema: pinecone.IndexSchema{
			Fields: map[string]pinecone.IndexSchemaField{
				"body": {String: &pinecone.StringField{Embed: &pinecone.EmbedConfig{}}},
			},
		},
	})
	if err != nil {
		log.Fatalf("Failed to create index: %v", err)
	}

	// Index creation returns before the index is ready to serve requests.
	var idx *pinecone.Index
	for {
		idx, err = pc.DescribeIndex(ctx, "embedded-articles")
		if err != nil {
			log.Fatalf("Failed to describe index: %v", err)
		}
		if idx.Status != nil && idx.Status.Ready {
			break
		}
		time.Sleep(5 * time.Second)
	}

	idxConnection, err := pc.Index(pinecone.NewIndexConnParams{Host: idx.Host, Namespace: "example-namespace"})
	if err != nil {
		log.Fatalf("Failed to create IndexConnection: %v", err)
	}
	defer idxConnection.Close()

	_, err = idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
		Documents: []pinecone.Document{
			{"_id": "doc-1", "body": "Apples are a great source of dietary fiber.", "category": "nutrition"},
			{"_id": "doc-2", "body": "The Apple I was released in 1976.", "category": "product"},
		},
	})
	if err != nil {
		log.Fatalf("Failed to upsert documents: %v", err)
	}

	// Documents are indexed asynchronously and can take up to a minute to become searchable.
	time.Sleep(30 * time.Second)

	query := "healthy snacks"
	res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
		TopK: 2,
		ScoreBy: []pinecone.DocumentScoringMethod{
			{Type: pinecone.DocumentScoringTypeEmbed, Fields: []string{"body"}, Query: &query},
		},
		IncludeFields: []string{"body"},
	})
	if err != nil {
		log.Fatalf("Failed to search documents: %v", err)
	}
	for _, match := range res.Matches {
		fmt.Printf("%s: %v\n", match.Id, match.Fields["body"])
	}
}

// Example_legacyIntegratedIndex creates a legacy integrated index with CreateIndexForModel, then
// upserts and searches with plain text through the legacy Records API. For new work, use a
// document index with integrated embedding instead (see Example_integratedEmbedding).
func Example_legacyIntegratedIndex() {
	ctx := context.Background()

	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	_, err = pc.CreateIndexForModel(ctx, &pinecone.CreateIndexForModelRequest{
		Name:   "example-legacy-integrated-index",
		Cloud:  pinecone.CloudAWS,
		Region: "us-east-1",
		Embed: pinecone.CreateIndexForModelEmbed{
			Model:    "multilingual-e5-large",
			FieldMap: map[string]interface{}{"text": "chunk_text"},
		},
	})
	if err != nil {
		log.Fatalf("Failed to create index: %v", err)
	}

	var idx *pinecone.Index
	for {
		idx, err = pc.DescribeIndex(ctx, "example-legacy-integrated-index")
		if err != nil {
			log.Fatalf("Failed to describe index: %v", err)
		}
		if idx.Status != nil && idx.Status.Ready {
			break
		}
		time.Sleep(5 * time.Second)
	}

	idxConnection, err := pc.Index(pinecone.NewIndexConnParams{Host: idx.Host, Namespace: "example-namespace"})
	if err != nil {
		log.Fatalf("Failed to create IndexConnection: %v", err)
	}
	defer idxConnection.Close()

	err = idxConnection.UpsertRecords(ctx, []*pinecone.IntegratedRecord{
		{"_id": "rec1", "chunk_text": "Apples are a great source of dietary fiber.", "category": "nutrition"},
		{"_id": "rec2", "chunk_text": "The Apple I was released in 1976.", "category": "product"},
	})
	if err != nil {
		log.Fatalf("Failed to upsert records: %v", err)
	}

	res, err := idxConnection.SearchRecords(ctx, &pinecone.SearchRecordsRequest{
		Query: pinecone.SearchRecordsQuery{
			TopK:   2,
			Inputs: &map[string]interface{}{"text": "healthy snacks"},
		},
	})
	if err != nil {
		log.Fatalf("Failed to search records: %v", err)
	}
	for _, hit := range res.Result.Hits {
		fmt.Printf("%s: %f\n", hit.Id, hit.Score)
	}
}

// ExampleClient_ConfigureIndex_replicaAutoscaling creates an index with dedicated read capacity
// that autoscales between 1 and 2 replicas per shard, then widens the bounds. Dedicated read
// capacity is billed while the index exists.
func ExampleClient_ConfigureIndex_replicaAutoscaling() {
	ctx := context.Background()

	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	nodeType := "b1"
	shards := int32(1)
	dimension := int32(3)

	_, err = pc.CreateServerlessIndex(ctx, &pinecone.CreateServerlessIndexRequest{
		Name:      "autoscaling-example",
		Cloud:     pinecone.CloudAWS,
		Region:    "us-east-1",
		Dimension: &dimension,
		ReadCapacity: &pinecone.ReadCapacityParams{
			Dedicated: &pinecone.ReadCapacityDedicatedConfig{
				NodeType: &nodeType,
				Shards:   &shards,
				Scaling: &pinecone.ReadCapacityScaling{
					Auto: &pinecone.ReadCapacityAutoScaling{MinReplicas: 1, MaxReplicas: 2},
				},
			},
		},
	})
	if err != nil {
		log.Fatalf("Failed to create index: %v", err)
	}

	for {
		idx, err := pc.DescribeIndex(ctx, "autoscaling-example")
		if err != nil {
			log.Fatalf("Failed to describe index: %v", err)
		}
		if rc := idx.ReadCapacity; rc != nil && rc.Dedicated != nil {
			status := rc.Dedicated.Status
			if status.State == "Ready" {
				break
			}
			if status.State == "Error" {
				message := "no error message"
				if status.ErrorMessage != nil {
					message = *status.ErrorMessage
				}
				log.Fatalf("Read capacity error: %s", message)
			}
		}
		time.Sleep(30 * time.Second)
	}

	idx, err := pc.ConfigureIndex(ctx, "autoscaling-example", pinecone.ConfigureIndexParams{
		ReadCapacity: &pinecone.ReadCapacityParams{
			Dedicated: &pinecone.ReadCapacityDedicatedConfig{
				Scaling: &pinecone.ReadCapacityScaling{
					Auto: &pinecone.ReadCapacityAutoScaling{MinReplicas: 1, MaxReplicas: 3},
				},
			},
		},
	})
	if err != nil {
		log.Fatalf("Failed to configure index: %v", err)
	}
	if rc := idx.ReadCapacity; rc != nil && rc.Dedicated != nil && rc.Dedicated.Scaling != nil && rc.Dedicated.Scaling.Auto != nil {
		auto := rc.Dedicated.Scaling.Auto
		fmt.Printf("autoscaling between %d and %d replicas per shard\n", auto.MinReplicas, auto.MaxReplicas)
	}
}

// ExampleIndexConnection_SearchDocuments_rankFusion creates a document index whose "body" field
// supports both full-text search and integrated embedding, then runs one search that fuses
// the BM25 and dense rankings with reciprocal rank fusion and prints how each method ranked every
// match.
func ExampleIndexConnection_SearchDocuments_rankFusion() {
	ctx := context.Background()

	// Reads the API key from the PINECONE_API_KEY environment variable.
	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	_, err = pc.CreateIndex(ctx, &pinecone.CreateIndexRequest{
		Name: "hybrid-articles",
		Schema: pinecone.IndexSchema{
			Fields: map[string]pinecone.IndexSchemaField{
				"body": {String: &pinecone.StringField{
					FullTextSearch: &pinecone.FullTextSearchConfig{},
					Embed:          &pinecone.EmbedConfig{},
				}},
			},
		},
	})
	if err != nil {
		log.Fatalf("Failed to create index: %v", err)
	}

	// Index creation returns before the index is ready to serve requests.
	var idx *pinecone.Index
	for {
		idx, err = pc.DescribeIndex(ctx, "hybrid-articles")
		if err != nil {
			log.Fatalf("Failed to describe index: %v", err)
		}
		if idx.Status != nil && idx.Status.Ready {
			break
		}
		time.Sleep(5 * time.Second)
	}

	idxConnection, err := pc.Index(pinecone.NewIndexConnParams{Host: idx.Host, Namespace: "example-namespace"})
	if err != nil {
		log.Fatalf("Failed to create IndexConnection: %v", err)
	}
	defer idxConnection.Close()

	_, err = idxConnection.UpsertDocuments(ctx, &pinecone.UpsertDocumentsRequest{
		Documents: []pinecone.Document{
			{"_id": "doc-1", "body": "Error E1042: the refund failed because the card expired."},
			{"_id": "doc-2", "body": "How to get your money back when a payment doesn't go through."},
		},
	})
	if err != nil {
		log.Fatalf("Failed to upsert documents: %v", err)
	}

	// Documents are indexed asynchronously and can take up to a minute to become searchable.
	time.Sleep(30 * time.Second)

	query := "refund failed E1042"
	res, err := idxConnection.SearchDocuments(ctx, &pinecone.SearchDocumentsRequest{
		TopK: 2,
		ScoreBy: []pinecone.DocumentScoringMethod{
			{Type: pinecone.DocumentScoringTypeText, Fields: []string{"body"}, Query: &query},
			{Type: pinecone.DocumentScoringTypeEmbed, Fields: []string{"body"}, Query: &query},
		},
		Fusion: &pinecone.DocumentFusion{Type: pinecone.DocumentFusionTypeRRF, IncludeScores: true},
	})
	if err != nil {
		log.Fatalf("Failed to search documents: %v", err)
	}
	for _, match := range res.Matches {
		if match.Score != nil {
			fmt.Printf("%s: fused score %.4f\n", match.Id, *match.Score)
		}
		for i, clause := range match.ClauseScores {
			if clause.Rank == nil {
				fmt.Printf("  ScoreBy[%d]: not ranked\n", i)
				continue
			}
			fmt.Printf("  ScoreBy[%d]: rank %d\n", i, *clause.Rank)
			if clause.Score != nil {
				fmt.Printf("    score %.3f\n", *clause.Score)
			}
		}
	}
}

// ExampleNamespaceAliasService_Update serves reads from a stable alias name, then moves every
// reader to a rebuilt namespace at once by repointing the alias.
func ExampleNamespaceAliasService_Update() {
	ctx := context.Background()

	// Reads the API key from the PINECONE_API_KEY environment variable.
	pc, err := pinecone.NewClient(pinecone.NewClientParams{})
	if err != nil {
		log.Fatalf("Failed to create Client: %v", err)
	}

	idx, err := pc.DescribeIndex(ctx, "products-index")
	if err != nil {
		log.Fatalf("Failed to describe index: %v", err)
	}
	idxConnection, err := pc.Index(pinecone.NewIndexConnParams{Host: idx.Host})
	if err != nil {
		log.Fatalf("Failed to create IndexConnection: %v", err)
	}
	defer idxConnection.Close()

	// Point the alias at the current namespace. Rerunning this is safe: an alias that already
	// points at the same namespace is left as it is.
	_, err = idxConnection.NamespaceAliases.Create(ctx, &pinecone.CreateNamespaceAliasParams{
		Name:            "products",
		TargetNamespace: "catalog-v1",
	})
	if info, ok := pinecone.ErrorInfoFrom(err); ok && info.Reason == pinecone.ReasonAliasAlreadyExists &&
		info.Metadata["target_namespace"] == "catalog-v1" {
		err = nil
	}
	if err != nil {
		log.Fatalf("Failed to create namespace alias: %v", err)
	}

	// Readers name the alias, not the namespace.
	readers := idxConnection.WithNamespace("products")
	res, err := readers.FetchVectors(ctx, []string{"sku-1"})
	if err != nil {
		log.Fatalf("Failed to fetch: %v", err)
	}
	fmt.Println("served by", res.Namespace)

	// After writing a rebuilt catalog to "catalog-v2", move every reader to it at once.
	alias, err := idxConnection.NamespaceAliases.Update(ctx, "products", &pinecone.UpdateNamespaceAliasParams{
		TargetNamespace: "catalog-v2",
	})
	if err != nil {
		log.Fatalf("Failed to repoint namespace alias: %v", err)
	}
	fmt.Printf("%s now points to %s\n", alias.Name, alias.TargetNamespace)
}
