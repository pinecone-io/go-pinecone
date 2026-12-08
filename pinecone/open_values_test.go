package pinecone

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// describeIndexFixture serves fixture to DescribeIndex and ListIndexes and returns both results.
func describeIndexFixture(t *testing.T, fixture indexModelFixture) []*Index {
	t.Helper()
	index := fixture.JSON()

	described, err := newWireClient(t, newWireServer(t, http.StatusOK, index).URL).DescribeIndex(context.Background(), "test-index")
	require.NoError(t, err)

	listed, err := newWireClient(t, newWireServer(t, http.StatusOK, `{"indexes": [`+index+`], "incompatible_indexes": []}`).URL).ListIndexes(context.Background())
	require.NoError(t, err)
	require.Len(t, listed, 1)

	return []*Index{described, listed[0]}
}

func TestDeprecatedVectorFieldsWithUnknownDenseField(t *testing.T) {
	cases := []struct {
		name       string
		fields     string
		vectorType string
		metric     IndexMetric
		dimension  *int32
	}{
		{
			name: "unknown _values type beside _sparse_values",
			fields: `{"_values": {"type": "dense_vector_v2", "dimension": 4, "metric": "cosine"},
				"_sparse_values": {"type": "sparse_vector"}}`,
		},
		{
			name: "unknown _values type without dense properties",
			fields: `{"_values": {"type": "geo_point"},
				"_sparse_values": {"type": "sparse_vector"}}`,
		},
		{
			name: "unknown document field with a dimension beside a sparse field",
			fields: `{"body": {"type": "dense_vector_v2", "dimension": 4},
				"terms": {"type": "sparse_vector"}}`,
			vectorType: "sparse",
			metric:     IndexMetricDotproduct,
		},
		{
			name: "unknown field with an embed beside a sparse field",
			fields: `{"body": {"type": "string_v2", "embed": {"model": "m"}},
				"terms": {"type": "sparse_vector"}}`,
			vectorType: "sparse",
			metric:     IndexMetricDotproduct,
		},
		{
			name: "unknown dense field beside a legacy semantic_text field",
			fields: `{"body": {"type": "dense_vector_v2", "metric": "cosine"},
				"chunk_text": {"type": "semantic_text", "model": "pinecone-sparse-english-v0", "dimension": 0}}`,
			vectorType: "sparse",
		},
		{
			name:       "unknown non-vector field with a metric keeps a sparse index sparse",
			fields:     `{"_sparse_values": {"type": "sparse_vector"}, "loc": {"type": "geo_point", "metric": "haversine"}}`,
			vectorType: "sparse",
			metric:     IndexMetricDotproduct,
		},
		{
			name:       "unknown field without dense properties keeps a sparse index sparse",
			fields:     `{"_sparse_values": {"type": "sparse_vector"}, "location": {"type": "geo_point", "precision": 7}}`,
			vectorType: "sparse",
			metric:     IndexMetricDotproduct,
		},
		{
			name: "a known dense field still wins over an unknown one",
			fields: `{"_values": {"type": "dense_vector", "dimension": 3, "metric": "euclidean"},
				"_sparse_values": {"type": "sparse_vector"}, "extra": {"type": "geo_point", "metric": "haversine"}}`,
			vectorType: "dense",
			metric:     IndexMetricEuclidean,
			dimension:  ptr(int32(3)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, idx := range describeIndexFixture(t, indexModelFixture{fields: tc.fields}) {
				assert.Equal(t, tc.vectorType, idx.VectorType)
				assert.Equal(t, tc.metric, idx.Metric)
				assert.Equal(t, tc.dimension, idx.Dimension)
			}
		})
	}
}

func TestUnknownReadCapacityModeIsKept(t *testing.T) {
	const readCapacity = `{"mode": "Burst", "burst": {"ceiling": 9},
		"status": {"state": "Ready", "current_replicas": 2, "current_shards": 1, "error_message": "slow"}}`
	want := &ReadCapacity{Unknown: &ReadCapacityUnknown{
		Mode: "Burst",
		Status: ReadCapacityStatus{
			State:           "Ready",
			CurrentReplicas: ptr(int32(2)),
			CurrentShards:   ptr(int32(1)),
			ErrorMessage:    ptr("slow"),
		},
		Raw: json.RawMessage(readCapacity),
	}}

	for _, idx := range describeIndexFixture(t, indexModelFixture{readCapacity: readCapacity}) {
		assert.Equal(t, want, idx.ReadCapacity)
		require.NotNil(t, idx.Spec)
		require.NotNil(t, idx.Spec.Serverless)
		assert.Equal(t, want, idx.Spec.Serverless.ReadCapacity)
	}
}

func TestReadCapacityAbsentOrNullStaysNil(t *testing.T) {
	for _, fixture := range []indexModelFixture{{}, {readCapacity: "null"}} {
		for _, idx := range describeIndexFixture(t, fixture) {
			assert.Nil(t, idx.ReadCapacity)
		}
	}
}

func TestUnknownDeploymentKeepsTypeAndRawValue(t *testing.T) {
	const deployment = `{"deployment_type": "edge", "cloud": "aws", "region": "us-east-1", "environment": "edge-1"}`
	for _, idx := range describeIndexFixture(t, indexModelFixture{deployment: deployment}) {
		assert.Equal(t, &IndexDeployment{Unknown: &UnknownDeployment{DeploymentType: "edge", Raw: json.RawMessage(deployment)}}, idx.Deployment)
		assert.Nil(t, idx.Spec)
	}
}

func TestUnknownDeploymentIsRefusedOnRequests(t *testing.T) {
	server := newWireServer(t, http.StatusCreated, indexModelFixture{}.JSON())
	_, err := newWireClient(t, server.URL).CreateIndex(context.Background(), &CreateIndexRequest{
		Name:       "test-index",
		Schema:     IndexSchema{Fields: map[string]IndexSchemaField{"_values": {DenseVector: &DenseVectorField{Dimension: 3, Metric: IndexMetricCosine}}}},
		Deployment: &IndexDeployment{Unknown: &UnknownDeployment{DeploymentType: "edge"}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "IndexDeployment.Unknown is only reported on responses")
	assert.Empty(t, server.requests())
}

func TestUnknownVectorTypeIsSentAsWritten(t *testing.T) {
	cases := []struct {
		name string
		call func(pc *Client) error
		want string
	}{
		{
			name: "CreateServerlessIndex with dimension and metric",
			call: func(pc *Client) error {
				_, err := pc.CreateServerlessIndex(context.Background(), &CreateServerlessIndexRequest{
					Name: "test-index", Cloud: CloudAWS, Region: "us-east-1",
					VectorType: ptr("binary"), Dimension: ptr(int32(8)), Metric: ptr(IndexMetric("hamming")),
				})
				return err
			},
			want: `{"name": "test-index",
				"schema": {"fields": {"_values": {"type": "binary", "dimension": 8, "metric": "hamming"}}},
				"deployment": {"deployment_type": "managed", "cloud": "aws", "region": "us-east-1"}, "tags": null}`,
		},
		{
			name: "CreateBYOCIndex without dimension or metric",
			call: func(pc *Client) error {
				_, err := pc.CreateBYOCIndex(context.Background(), &CreateBYOCIndexRequest{
					Name: "test-index", Environment: "byoc-env", VectorType: ptr("binary"),
				})
				return err
			},
			want: `{"name": "test-index", "deletion_protection": "disabled",
				"schema": {"fields": {"_values": {"type": "binary"}}},
				"deployment": {"deployment_type": "byoc", "environment": "byoc-env"}, "tags": null}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newWireServer(t, http.StatusCreated, indexModelFixture{}.JSON())
			require.NoError(t, tc.call(newWireClient(t, server.URL)))
			requests := server.requests()
			require.Len(t, requests, 1)
			assert.JSONEq(t, tc.want, requests[0].body)
		})
	}
}

func TestDecodeErrorsNameTheOperation(t *testing.T) {
	controlPlane := map[string]func(pc *Client) error{
		"list indexes": func(pc *Client) error {
			_, err := pc.ListIndexes(context.Background())
			return err
		},
		"list collections": func(pc *Client) error {
			_, err := pc.ListCollections(context.Background())
			return err
		},
	}
	for op, call := range controlPlane {
		t.Run(op, func(t *testing.T) {
			err := call(newWireClient(t, newWireServer(t, http.StatusOK, `{"indexes": [`).URL))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "failed to decode "+op+" response: ")
			assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
		})
	}

	dataPlane := map[string]func(idx *IndexConnection) error{
		"search records": func(idx *IndexConnection) error {
			_, err := idx.SearchRecords(context.Background(), &SearchRecordsRequest{
				Query: SearchRecordsQuery{TopK: 1, Inputs: &map[string]interface{}{"text": "apples"}},
			})
			return err
		},
		"start import": func(idx *IndexConnection) error {
			_, err := idx.StartImport(context.Background(), "s3://bucket/path", nil, nil)
			return err
		},
		"describe import": func(idx *IndexConnection) error {
			_, err := idx.DescribeImport(context.Background(), "1")
			return err
		},
		"list imports": func(idx *IndexConnection) error {
			_, err := idx.ListImports(context.Background(), &ListImportsRequest{})
			return err
		},
	}
	for op, call := range dataPlane {
		t.Run(op, func(t *testing.T) {
			server := newWireServer(t, http.StatusOK, `{"id":`)
			err := call(newWireIndexConnection(t, server.URL, "ns"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "failed to decode "+op+" response: ")
			assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
		})
	}
}

func TestAPIKeyCreatedAt(t *testing.T) {
	createdAt := time.Date(2025, 9, 23, 19, 32, 16, 368747000, time.UTC)
	body := `{"id":"` + testResourceId + `","name":"k","project_id":"` + testProjectId + `","roles":["ProjectEditor"],"created_at":"2025-09-23T19:32:16.368747Z"}`

	client, _ := newAdminStatusTestClient(t, http.StatusOK, body)
	key, err := client.APIKey.Describe(context.Background(), testResourceId)
	require.NoError(t, err)
	require.NotNil(t, key.CreatedAt)
	assert.True(t, createdAt.Equal(*key.CreatedAt))

	client, _ = newAdminStatusTestClient(t, http.StatusOK, `{"data":[`+body+`]}`)
	keys, err := client.APIKey.List(context.Background(), testProjectId)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.NotNil(t, keys[0].CreatedAt)
	assert.True(t, createdAt.Equal(*keys[0].CreatedAt))

	client, _ = newAdminStatusTestClient(t, http.StatusOK, testAPIKeyWithSecretBody)
	created, err := client.APIKey.Create(context.Background(), testProjectId, &CreateAPIKeyParams{Name: "k"})
	require.NoError(t, err)
	assert.Nil(t, created.Key.CreatedAt)
}
