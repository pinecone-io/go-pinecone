package pinecone

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
)

// IndexMetric is the [similarity metric] to be used by similarity search against a Pinecone [Index].
//
// [similarity metric]: https://docs.pinecone.io/guides/index-data/create-an-index#similarity-metrics
type IndexMetric string

const (
	// IndexMetricCosine is cosine similarity. [Client.CreateServerlessIndex] and
	// [Client.CreateBYOCIndex] use it for an index that stores dense vectors when Metric is unset.
	IndexMetricCosine IndexMetric = "cosine"
	// IndexMetricDotproduct is the dot product. It is required for sparse vectors, and for hybrid
	// queries on a vector index that stores both dense and sparse vectors.
	IndexMetricDotproduct IndexMetric = "dotproduct"
	// IndexMetricEuclidean is Euclidean (L2) distance.
	IndexMetricEuclidean IndexMetric = "euclidean"
)

// IndexStatusState is the state of a Pinecone [Index], as reported in IndexStatus.State. The API
// may add states, so don't assume the constants below are exhaustive.
type IndexStatusState string

const (
	// IndexStatusStateDisabled means the index is disabled.
	IndexStatusStateDisabled IndexStatusState = "Disabled"
	// IndexStatusStateFailed means the index is in a failed state.
	IndexStatusStateFailed IndexStatusState = "Failed"
	// IndexStatusStateInitializationFailed means the index failed to initialize.
	IndexStatusStateInitializationFailed IndexStatusState = "InitializationFailed"
	// IndexStatusStateInitializing means the index is being created or upgraded.
	IndexStatusStateInitializing IndexStatusState = "Initializing"
	// IndexStatusStateReady means the index is ready to serve requests.
	IndexStatusStateReady IndexStatusState = "Ready"
	// IndexStatusStateScalingDown means the index is scaling down.
	IndexStatusStateScalingDown IndexStatusState = "ScalingDown"
	// IndexStatusStateScalingUp means the index is scaling up.
	IndexStatusStateScalingUp IndexStatusState = "ScalingUp"
	// IndexStatusStateScalingUpPodSize means a pod-based index is being scaled to a larger pod size.
	IndexStatusStateScalingUpPodSize IndexStatusState = "ScalingUpPodSize"
	// IndexStatusStateTerminating means the index is being deleted.
	IndexStatusStateTerminating IndexStatusState = "Terminating"
)

// DeletionProtection determines whether [deletion protection] is "enabled" or "disabled" for the [Index].
// When "enabled", the [Index] cannot be deleted. Defaults to "disabled".
//
// [deletion protection]: https://docs.pinecone.io/guides/manage-data/manage-indexes#configure-deletion-protection
type DeletionProtection string

const (
	// DeletionProtectionEnabled prevents the index from being deleted.
	DeletionProtectionEnabled DeletionProtection = "enabled"
	// DeletionProtectionDisabled allows the index to be deleted.
	DeletionProtectionDisabled DeletionProtection = "disabled"
)

// Cloud is the [cloud provider] hosting a Pinecone [Index].
//
// [cloud provider]: https://docs.pinecone.io/guides/index-data/create-an-index#cloud-regions
type Cloud string

const (
	// CloudAWS is Amazon Web Services.
	CloudAWS Cloud = "aws"
	// CloudAzure is Microsoft Azure.
	CloudAzure Cloud = "azure"
	// CloudGCP is Google Cloud Platform.
	CloudGCP Cloud = "gcp"
)

// IndexStatus is the status of a Pinecone [Index].
type IndexStatus struct {
	// Ready reports whether the index can serve requests. It is true when State is
	// IndexStatusStateReady or IndexStatusStateDisabled, and while an existing index is being upgraded;
	// it is false while a pod-based index is scaling. A dedicated read capacity change doesn't make it
	// false; see ReadCapacity.Dedicated.Status for that. Check State to tell a disabled index from a
	// ready one.
	Ready bool `json:"ready"`
	// State is the current [IndexStatusState] of the index.
	State IndexStatusState `json:"state"`
}

// IndexSpec is the infrastructure specification (serverless, pod-based, or BYOC) of a Pinecone [Index].
// Only one of the following fields will be present: Pod, Serverless, BYOC.
type IndexSpec struct {
	// Pod is the [PodSpec] of a pod-based index.
	Pod *PodSpec `json:"pod,omitempty"`
	// Serverless is the [ServerlessSpec] of a serverless index.
	Serverless *ServerlessSpec `json:"serverless,omitempty"`
	// BYOC is the [BYOCSpec] of a BYOC index.
	BYOC *BYOCSpec `json:"byoc,omitempty"`
}

// IndexEmbed represents the embedding model of a legacy integrated index, derived from its
// [SemanticTextField], including the record field mapped to the embedding input.
type IndexEmbed struct {
	// Model is the name of the embedding model used to create the index (e.g., "multilingual-e5-large").
	Model string `json:"model"`
	// Dimension is the dimension of the embedding model, specifying the size of the output vector.
	Dimension *int32 `json:"dimension,omitempty"`
	// Metric is the distance metric used by the embedding model. If VectorType is "sparse", the
	// metric must be "dotproduct". If VectorType is "dense", the metric defaults to "cosine".
	Metric *IndexMetric `json:"metric,omitempty"`
	// VectorType is always nil: Pinecone API versions 2026-07 and later don't report it. A nil
	// Dimension means the model produces sparse vectors.
	VectorType *string `json:"vector_type,omitempty"`
	// FieldMap identifies the name of the text field from your document model that is embedded.
	FieldMap *map[string]interface{} `json:"field_map,omitempty"`
	// ReadParameters are the read parameters for the embedding model.
	ReadParameters *map[string]interface{} `json:"read_parameters,omitempty"`
	// WriteParameters are the write parameters for the embedding model.
	WriteParameters *map[string]interface{} `json:"write_parameters,omitempty"`
}

// IndexTags is a set of key-value pairs attached to a Pinecone [Index]. An index can have at most 20
// tags. Keys must be 1-80 characters of ASCII letters, digits, '_', or '-'. Values must be 120
// characters or less of printable ASCII characters or spaces.
type IndexTags map[string]string

// IndexSchema is the schema of a Pinecone [Index]. The schema defines the typed fields that records
// in the index can contain, including vector fields, string fields searched by full-text search or
// by integrated embedding, the semantic text field of a legacy integrated index, and metadata fields.
//
// Vector indexes, including indexes created from a dimension and metric, report their vectors under
// the reserved field names "_values" (dense) and "_sparse_values" (sparse). Metadata fields
// configured for filtering on older indexes are reported as [LegacyMetadataField] entries.
type IndexSchema struct {
	// Fields maps each field name to its [IndexSchemaField] configuration. Fields of a type this SDK
	// version doesn't know are left out.
	Fields map[string]IndexSchemaField `json:"fields"`
}

// IndexSchemaField is the configuration of a single field in an [IndexSchema]. Exactly one of the
// pointer fields is non-nil, identifying the field's type. A response field whose type this SDK
// version doesn't know has no IndexSchemaField: it is left out of [IndexSchema].Fields.
type IndexSchemaField struct {
	// DenseVector is set when the field is a [DenseVectorField].
	DenseVector *DenseVectorField `json:"dense_vector,omitempty"`
	// SparseVector is set when the field is a [SparseVectorField].
	SparseVector *SparseVectorField `json:"sparse_vector,omitempty"`
	// SemanticText is set when the field is a [SemanticTextField]. Reported on responses only.
	SemanticText *SemanticTextField `json:"semantic_text,omitempty"`
	// String is set when the field is a [StringField].
	String *StringField `json:"string,omitempty"`
	// StringList is set when the field is a [StringListField]. Reported on responses only.
	StringList *StringListField `json:"string_list,omitempty"`
	// Boolean is set when the field is a [BooleanField]. Reported on responses only.
	Boolean *BooleanField `json:"boolean,omitempty"`
	// Float is set when the field is a [FloatField]. Reported on responses only.
	Float *FloatField `json:"float,omitempty"`
	// Integer is set when the field is an [IntegerField]. Reported on responses only.
	Integer *IntegerField `json:"integer,omitempty"`
	// LegacyMetadata is set when the field is a [LegacyMetadataField]. Reported on responses only.
	LegacyMetadata *LegacyMetadataField `json:"legacy_metadata,omitempty"`
}

// DenseVectorField is a dense vector field configuration. Stores fixed-dimension floating-point
// vectors for approximate nearest-neighbor (ANN) search.
type DenseVectorField struct {
	// Dimension is the number of dimensions in the dense vectors stored in this field.
	Dimension int32 `json:"dimension"`
	// Metric is the distance metric used for similarity search.
	Metric IndexMetric `json:"metric"`
	// Description (Optional) describes the field, at most 256 bytes.
	Description *string `json:"description,omitempty"`
}

// SparseVectorField is a sparse vector field configuration. Sparse fields take no dimension and no
// metric; sparse scoring is not configurable.
type SparseVectorField struct {
	// Description (Optional) describes the field, at most 256 bytes.
	Description *string `json:"description,omitempty"`
}

// SemanticTextField is the embedded text field of a legacy integrated index, as returned when
// describing an index created with [Client.CreateIndexForModel]. Legacy integrated indexes require
// the legacy Records API ([IndexConnection.UpsertRecords] and [IndexConnection.SearchRecords]). A
// SemanticTextField cannot be declared when creating an index directly; for new work, create a
// document index with a [StringField] that uses integrated embedding (Embed or SparseEmbed).
type SemanticTextField struct {
	// Model is the name of the embedding model of the legacy integrated index.
	Model string `json:"model"`
	// Dimension is the dimension of the vectors the model produces. Nil for models that produce
	// sparse vectors.
	Dimension *int32 `json:"dimension,omitempty"`
	// Metric is the distance metric used for similarity search.
	Metric *IndexMetric `json:"metric,omitempty"`
	// ReadParameters are model-specific parameters applied at query time, such as "input_type".
	ReadParameters *map[string]interface{} `json:"read_parameters,omitempty"`
	// WriteParameters are model-specific parameters applied at write time, such as "input_type".
	WriteParameters *map[string]interface{} `json:"write_parameters,omitempty"`
	// Description is the field's description, if one was set.
	Description *string `json:"description,omitempty"`
}

// StringField is a string field configuration. When declared at index creation, the field must set
// at least one of FullTextSearch, Embed, or SparseEmbed; they can be combined, so the same text can
// be searched by full-text search, dense integrated embedding, and sparse integrated embedding. Filterable is reported
// on responses when the field is indexed for metadata filtering only. Metadata fields are applied
// when upserting documents.
//
// By default the field's text is stored, and a stored field is always indexed for full-text search.
// A nil FullTextSearch on a stored field is equivalent to &FullTextSearchConfig{}: full-text search
// with default settings. Set StoreText to false to embed the text without storing it.
//
// For example, a schema whose "body" field is searched by full-text search and dense integrated
// embedding, and whose "notes" field uses sparse integrated embedding without storing its text:
//
//	storeText := false
//	schema := pinecone.IndexSchema{
//		Fields: map[string]pinecone.IndexSchemaField{
//			"body": {String: &pinecone.StringField{
//				FullTextSearch: &pinecone.FullTextSearchConfig{},
//				Embed:          &pinecone.EmbedConfig{},
//			}},
//			"notes": {String: &pinecone.StringField{
//				SparseEmbed: &pinecone.SparseEmbedConfig{},
//				StoreText:   &storeText,
//			}},
//		},
//	}
//
// An index has one dense vector slot and one sparse vector slot: at most one field may be a
// [DenseVectorField] or set Embed, and at most one may be a [SparseVectorField] or set SparseEmbed.
type StringField struct {
	// FullTextSearch is the [FullTextSearchConfig] for the field. On responses, it is reported with
	// its resolved settings for every field whose text is stored.
	FullTextSearch *FullTextSearchConfig `json:"full_text_search,omitempty"`
	// Embed (Optional) is the [EmbedConfig] for dense integrated embedding with a hosted model.
	// Pinecone embeds the field's text on upsert and update, and embeds the query of an "embed"
	// [DocumentScoringMethod] with the same model. Fixed at index creation.
	Embed *EmbedConfig `json:"embed,omitempty"`
	// SparseEmbed (Optional) is the [SparseEmbedConfig] for sparse integrated embedding with a hosted
	// model. Pinecone embeds the field's text on upsert and update, and embeds the query of a
	// "sparse_embed" [DocumentScoringMethod] with the same model. Fixed at index creation.
	SparseEmbed *SparseEmbedConfig `json:"sparse_embed,omitempty"`
	// StoreText (Optional) determines whether the field's text is stored. Defaults to true, in which
	// case the field is also indexed for full-text search. It is only meaningful as false, on a field
	// that sets Embed or SparseEmbed: the API rejects StoreText false on a field without Embed or
	// SparseEmbed, and together with FullTextSearch, each with a 400.
	//
	// When false, the text is embedded and then discarded. Turning off text storage can save space
	// when the field is only used for similarity search, or keep sensitive text out of Pinecone. It
	// also means the field has no full-text search: it can only be searched with an "embed" or
	// "sparse_embed" [DocumentScoringMethod], it can't be matched by $match_* filters, and a fetch
	// or search whose IncludeFields names it is rejected with a 400 ("*" leaves it out). If you're
	// not sure whether you'll need full-text search, keep text storage on, for more search
	// flexibility later. Fixed at index creation.
	StoreText *bool `json:"store_text,omitempty"`
	// Filterable reports whether the field is indexed for metadata filtering. Reported on
	// responses only; ignored when creating an index.
	Filterable *bool `json:"filterable,omitempty"`
	// Description (Optional) describes the field, at most 256 bytes.
	Description *string `json:"description,omitempty"`
}

// FullTextSearchConfig configures full-text search on a [StringField]. StopWords requires
// Stemming; Ngram cannot be combined with Stemming or StopWords.
type FullTextSearchConfig struct {
	// Language (Optional) is the language for text analysis. Defaults to "en".
	Language *string `json:"language,omitempty"`
	// Stemming (Optional) determines whether stemming is applied during text analysis. Defaults to false.
	Stemming *bool `json:"stemming,omitempty"`
	// StopWords (Optional) determines whether stop words are filtered during text analysis.
	// Requires Stemming. Defaults to false.
	StopWords *bool `json:"stop_words,omitempty"`
	// Ngram (Optional) tokenizes the field into character n-grams instead of words. See [NgramConfig].
	Ngram *NgramConfig `json:"ngram,omitempty"`
}

// EmbedConfig configures dense integrated embedding for a [StringField] of a document index, with a
// hosted dense embedding model. Every field is optional when creating an index; an empty EmbedConfig
// selects the default model at its default dimension and metric. When describing an index, Model,
// Dimension, and Metric are always reported, and the parameters are reported as resolved at
// creation: those set in the create request merged with the model's defaults.
//
// The parameter defaults are chosen per model and are rarely worth changing. Call
// [InferenceService.DescribeModel] and read SupportedParameters to see which keys a model accepts,
// and refer to the [model guide] for available models and their supported dimensions.
//
// [model guide]: https://docs.pinecone.io/guides/index-data/create-an-index#embedding-models
type EmbedConfig struct {
	// Model (Optional) is the name of a hosted dense embedding model. Defaults to
	// "llama-text-embed-v2".
	Model *string `json:"model,omitempty"`
	// Dimension (Optional) is the dimension of the embedding vectors. Defaults to the model's default
	// dimension; a dimension the model doesn't support is rejected.
	Dimension *int32 `json:"dimension,omitempty"`
	// Metric (Optional) is the distance metric used for similarity search. Defaults to the model's
	// default metric; a metric the model doesn't support is rejected.
	Metric *IndexMetric `json:"metric,omitempty"`
	// ProcessingLocation (Optional) is where the model processes your data, such as "us". Defaults
	// to the model's default processing location. Supported processing locations depend on the model
	// and your plan; see [Processing locations]. Fixed at creation, and reported when describing an
	// index.
	//
	// [Processing locations]: https://docs.pinecone.io/guides/index-data/processing-locations
	ProcessingLocation *string `json:"processing_location,omitempty"`
	// ReadParameters (Optional) are model-specific parameters applied when embedding search query
	// text, such as "truncate".
	ReadParameters *map[string]interface{} `json:"read_parameters,omitempty"`
	// WriteParameters (Optional) are model-specific parameters applied when embedding document text,
	// such as "truncate".
	WriteParameters *map[string]interface{} `json:"write_parameters,omitempty"`
}

// SparseEmbedConfig configures sparse integrated embedding for a [StringField] of a document index,
// with a hosted sparse embedding model. Every field is optional when creating an index; an empty
// SparseEmbedConfig selects the default model. Sparse embeddings have no dimension or metric. When
// describing an index, Model is always reported, and the parameters are reported as resolved at
// creation.
//
// As with [EmbedConfig], the parameter defaults are chosen per model and are rarely worth changing.
// Call [InferenceService.DescribeModel] and read SupportedParameters to see which keys a model
// accepts, and refer to the [model guide] for available models.
//
// [model guide]: https://docs.pinecone.io/guides/index-data/create-an-index#embedding-models
type SparseEmbedConfig struct {
	// Model (Optional) is the name of a hosted sparse embedding model. Defaults to
	// "pinecone-sparse-english-v0".
	Model *string `json:"model,omitempty"`
	// ReadParameters (Optional) are model-specific parameters applied when embedding search query
	// text, such as "truncate".
	ReadParameters *map[string]interface{} `json:"read_parameters,omitempty"`
	// WriteParameters (Optional) are model-specific parameters applied when embedding document text,
	// such as "truncate".
	WriteParameters *map[string]interface{} `json:"write_parameters,omitempty"`
}

// NgramConfig configures character n-gram tokenization for substring matching on a full-text-search
// [StringField].
type NgramConfig struct {
	// MinGram is the minimum n-gram length. Must be at least 1 and no greater than MaxGram.
	MinGram int `json:"min_gram"`
	// MaxGram is the maximum n-gram length. Must be no less than MinGram and at most 10.
	MaxGram int `json:"max_gram"`
	// PrefixOnly (Optional) generates only prefix n-grams anchored at the start of each token
	// (e.g. for autocomplete). Defaults to false.
	PrefixOnly *bool `json:"prefix_only,omitempty"`
}

// StringListField is a string array field configuration reported in index schemas. String array
// values are indexed automatically at upsert time and cannot be declared at index creation.
type StringListField struct {
	// Filterable reports whether the field is indexed for metadata filtering.
	Filterable *bool `json:"filterable,omitempty"`
	// Description is the field's description, if one was set.
	Description *string `json:"description,omitempty"`
}

// BooleanField is a boolean field configuration reported in index schemas. Boolean values are
// indexed automatically at upsert time and cannot be declared at index creation.
type BooleanField struct {
	// Filterable reports whether the field is indexed for metadata filtering.
	Filterable *bool `json:"filterable,omitempty"`
	// Description is the field's description, if one was set.
	Description *string `json:"description,omitempty"`
}

// FloatField is a numeric (floating-point) field configuration reported in index schemas. Numeric
// values are indexed automatically at upsert time and cannot be declared at index creation.
type FloatField struct {
	// Filterable reports whether the field is indexed for metadata filtering.
	Filterable *bool `json:"filterable,omitempty"`
	// Description is the field's description, if one was set.
	Description *string `json:"description,omitempty"`
}

// IntegerField is an integer field configuration reported in index schemas. Integer values are
// indexed automatically at upsert time and cannot be declared at index creation.
type IntegerField struct {
	// Filterable reports whether the field is indexed for metadata filtering.
	Filterable *bool `json:"filterable,omitempty"`
	// Description is the field's description, if one was set.
	Description *string `json:"description,omitempty"`
}

// LegacyMetadataField is a metadata field from an index that pre-dates typed schemas, carrying only
// whether the field is indexed for filtering.
type LegacyMetadataField struct {
	// Filterable reports whether the field is indexed for metadata filtering.
	Filterable bool `json:"filterable"`
}

// IndexDeployment describes where a Pinecone [Index] runs. Exactly one of the pointer fields is
// non-nil, identifying the deployment type.
type IndexDeployment struct {
	// Managed is set for a serverless index. See [ManagedDeployment].
	Managed *ManagedDeployment `json:"managed,omitempty"`
	// Pod is set for a pod-based index. See [PodDeployment]. Pod-based indexes can't be created
	// on API versions 2026-07 and later, but existing ones are still reported.
	Pod *PodDeployment `json:"pod,omitempty"`
	// Byoc is set for a BYOC index. See [ByocDeployment].
	Byoc *ByocDeployment `json:"byoc,omitempty"`
	// Unknown is set on responses for an index whose deployment type this SDK version doesn't know.
	// See [UnknownDeployment]. Requests refuse it.
	Unknown *UnknownDeployment `json:"unknown,omitempty"`
}

// UnknownDeployment is the deployment of an index whose deployment type is newer than this SDK
// version. It keeps what the API sent, so the index is still reported.
type UnknownDeployment struct {
	// DeploymentType is the deployment type the API reported.
	DeploymentType string `json:"deployment_type"`
	// Raw is the deployment object exactly as the API sent it.
	Raw json.RawMessage `json:"raw,omitempty"`
}

// ManagedDeployment is the deployment configuration for a serverless (managed) index. Environment
// is returned in responses and must not be set when creating an index.
type ManagedDeployment struct {
	// Cloud is the public cloud where the index is hosted.
	Cloud Cloud `json:"cloud"`
	// Region is the cloud region where the index is hosted.
	Region string `json:"region"`
	// Environment is the Pinecone environment hosting the index. Reported on responses only.
	Environment *string `json:"environment,omitempty"`
}

// PodDeployment is the deployment configuration of a pod-based index.
type PodDeployment struct {
	// Environment is the environment where the index is hosted.
	Environment string `json:"environment"`
	// PodType is the pod type of the index: one of "s1", "p1", or "p2", followed by ".x1", ".x2",
	// ".x4", or ".x8".
	PodType string `json:"pod_type"`
	// Replicas is the number of replicas. Replicas duplicate the index for higher availability
	// and throughput.
	Replicas *int32 `json:"replicas,omitempty"`
	// Shards is the number of shards. Shards split the data across multiple pods.
	Shards *int32 `json:"shards,omitempty"`
}

// ByocDeployment is the deployment configuration of a BYOC (bring-your-own-cloud) index.
type ByocDeployment struct {
	// Environment is the BYOC environment where the index is hosted.
	Environment string `json:"environment"`
}

// Index is a Pinecone [Index] object.
//
// An index is described by its [IndexSchema] and [IndexDeployment]. The Metric, VectorType,
// Dimension, Spec, and Embed fields are derived from them for backward compatibility and are
// deprecated; see the field docs.
type Index struct {
	// Name is the name of the index.
	Name string `json:"name"`
	// Host is the URL address where the index is hosted.
	Host string `json:"host"`
	// Schema is the [IndexSchema] of the index, defining its typed fields.
	Schema *IndexSchema `json:"schema,omitempty"`
	// Deployment is the [IndexDeployment] of the index (managed, pod, or BYOC). For a deployment
	// type this SDK version doesn't know, only Deployment.Unknown is set.
	Deployment *IndexDeployment `json:"deployment,omitempty"`
	// ReadCapacity is the [ReadCapacity] configuration of the index. It's nil when the API reports
	// none, such as for a pod-based index. For a read capacity mode this SDK version doesn't know,
	// only ReadCapacity.Unknown is set.
	ReadCapacity *ReadCapacity `json:"read_capacity,omitempty"`
	// DeletionProtection is whether deletion protection is "enabled" or "disabled" for the index.
	DeletionProtection DeletionProtection `json:"deletion_protection,omitempty"`
	// PrivateHost is the private endpoint URL of the index, if any.
	PrivateHost *string `json:"private_host,omitempty"`
	// SourceCollection is the name of the collection this index was created from, if any.
	SourceCollection *string `json:"source_collection,omitempty"`
	// SourceBackupId is the ID of the backup this index was restored from, if any.
	SourceBackupId *string `json:"source_backup_id,omitempty"`
	// CmekId is the ID of the customer-managed encryption key (CMEK) used to encrypt the index, if any.
	CmekId *string `json:"cmek_id,omitempty"`
	// Status is the [IndexStatus] of the index, which includes index state information.
	Status *IndexStatus `json:"status,omitempty"`
	// Tags are the custom [IndexTags] added to the index.
	Tags *IndexTags `json:"tags,omitempty"`

	// Metric is the distance metric of the index's dense vectors: the Metric of its [DenseVectorField],
	// or of the Embed config of a [StringField] with dense integrated embedding. It is "dotproduct" for
	// an index that stores only sparse vectors.
	//
	// Deprecated: Derived from Schema for backward compatibility. Use the [DenseVectorField] or the
	// [StringField] Embed config in Schema instead.
	Metric IndexMetric `json:"metric"`
	// VectorType is the index's vector type: "dense" when a [DenseVectorField] or a [StringField] with
	// Embed holds its dense vectors, "sparse" when it stores only sparse vectors (a [SparseVectorField]
	// or a [StringField] with SparseEmbed), and empty for an index with no vector field.
	//
	// Deprecated: Derived from Schema for backward compatibility. Use the vector fields in Schema instead.
	VectorType string `json:"vector_type"`
	// Dimension is the dimension of the index's dense vectors: the Dimension of its
	// [DenseVectorField], or of the Embed config of a [StringField] with dense integrated embedding.
	// Nil for an index that stores only sparse vectors.
	//
	// Deprecated: Derived from Schema for backward compatibility. Use the [DenseVectorField] or the
	// [StringField] Embed config in Schema instead.
	Dimension *int32 `json:"dimension,omitempty"`
	// Spec is the index's [IndexSpec]: a [PodSpec], [ServerlessSpec], or [BYOCSpec]. Nil when
	// Deployment is nil or holds a deployment type this SDK version doesn't know, which has no
	// IndexSpec equivalent; read Deployment.Unknown instead.
	//
	// Deprecated: Derived from Deployment for backward compatibility. Use Deployment instead.
	Spec *IndexSpec `json:"spec,omitempty"`
	// Embed is the [IndexEmbed] model configured for a legacy integrated index, if applicable. It is
	// nil for every other index, including a document index whose [StringField] fields use integrated
	// embedding: read their Embed and SparseEmbed from Schema.
	//
	// Deprecated: Derived from Schema for backward compatibility. Use the [SemanticTextField] in Schema instead.
	Embed *IndexEmbed `json:"embed,omitempty"`
}

// Collection is a Pinecone [collection entity]. Only available for pod-based Indexes.
//
// [collection entity]: https://docs.pinecone.io/guides/indexes/pods/understanding-collections
type Collection struct {
	// Name is the name of the collection.
	Name string `json:"name"`
	// Size is the total size of the collection in bytes.
	Size int64 `json:"size"`
	// Status is the [CollectionStatus] of the collection.
	Status CollectionStatus `json:"status"`
	// Dimension is the dimensionality of the vectors for each record stored in the collection.
	Dimension int32 `json:"dimension"`
	// VectorCount is the number of records (vectors) stored in the collection.
	VectorCount int32 `json:"vector_count"`
	// Environment is the environment where the collection is hosted.
	Environment string `json:"environment"`
}

// IncompatibleCollection is a collection that exists in the project but uses features this SDK's
// API version can't represent, so [Client.ListCollections] leaves it out. List these with
// [Client.ListIncompatibleCollections].
type IncompatibleCollection struct {
	// Name is the name of the collection.
	Name string `json:"name"`
	// MinimumAPIVersion is the earliest generally available API version that can describe the
	// collection, such as "2027-04", in the form the X-Pinecone-Api-Version header uses. Every later
	// generally available API version can also describe it. It's nil when no generally available API
	// version can describe the collection yet; PreviewAPIVersion may still be set. Use the two version
	// fields, not Message, to act on the entry.
	MinimumAPIVersion *string `json:"minimum_api_version"`
	// PreviewAPIVersion is the earliest early-access API version that can describe the collection,
	// such as "2027-07.alpha", in the form the X-Pinecone-Api-Version header uses. It's nil when no
	// early-access API version can. It's set independently of MinimumAPIVersion, and both may be set.
	// When both are nil, no public API version can describe the collection yet.
	PreviewAPIVersion *string `json:"preview_api_version"`
	// Message explains in plain words why the collection can't be described and what to do. Its
	// wording may change.
	Message string `json:"message"`
}

// CollectionStatus is the status of a Pinecone [Collection].
type CollectionStatus string

const (
	// CollectionStatusInitializing means the collection is being created.
	CollectionStatusInitializing CollectionStatus = "Initializing"
	// CollectionStatusReady means the collection is ready to use.
	CollectionStatusReady CollectionStatus = "Ready"
	// CollectionStatusTerminating means the collection is being deleted.
	CollectionStatusTerminating CollectionStatus = "Terminating"
	// CollectionStatusTerminated means the collection has been deleted.
	CollectionStatusTerminated CollectionStatus = "Terminated"
)

// PodSpecMetadataConfig represents the metadata fields to be indexed when a Pinecone [Index] is created.
type PodSpecMetadataConfig struct {
	// Indexed (Optional) lists the metadata fields to index. When nil, all metadata fields are indexed.
	Indexed *[]string `json:"indexed,omitempty"`
}

// PodSpec is the infrastructure specification of a pod-based Pinecone [Index]. Only available for pod-based Indexes.
type PodSpec struct {
	// Environment is the environment where the index is hosted.
	Environment string `json:"environment"`
	// PodType is the pod type used for the index. Must be one of "s1", "p1", or "p2" followed by
	// ".x1", ".x2", ".x4", or ".x8".
	PodType string `json:"pod_type"`
	// PodCount is the number of pods used for the index. Should equal ShardCount × Replicas.
	PodCount int `json:"pod_count"`
	// Replicas is the number of replicas. Replicas duplicate the index. They provide higher
	// availability and throughput.
	Replicas int32 `json:"replicas"`
	// ShardCount is the number of shards. Shards split your data across multiple pods so you can
	// fit more data into an index.
	ShardCount int32 `json:"shard_count"`
	// SourceCollection is the name of the [Collection] used as a source for the index.
	SourceCollection *string `json:"source_collection,omitempty"`
	// MetadataConfig is always nil: Pinecone API versions 2026-07 and later don't report it. Metadata
	// fields configured for filtering are reported in Index.Schema.
	MetadataConfig *PodSpecMetadataConfig `json:"metadata_config,omitempty"`
}

// ServerlessSpec is the infrastructure specification of a serverless Pinecone [Index]. Only available for serverless Indexes.
type ServerlessSpec struct {
	// Cloud is the public cloud provider where the index is hosted.
	Cloud Cloud `json:"cloud"`
	// Region is the region where the index is hosted.
	Region string `json:"region"`
	// Schema is always nil: Pinecone API versions 2026-07 and later don't report it. Metadata
	// fields configured for filtering are reported in Index.Schema.
	Schema *MetadataSchema `json:"schema,omitempty"`
	// SourceCollection is the name of the [Collection] used as a source for the index.
	SourceCollection *string `json:"source_collection,omitempty"`
	// ReadCapacity is the [ReadCapacity] configuration of the serverless index.
	ReadCapacity *ReadCapacity `json:"read_capacity,omitempty"`
}

// BYOCSpec is the infrastructure specification of a BYOC Pinecone [Index].
type BYOCSpec struct {
	// Environment is the environment where the index is hosted.
	Environment string `json:"environment"`
	// Schema is always nil: Pinecone API versions 2026-07 and later don't report it. Metadata
	// fields configured for filtering are reported in Index.Schema.
	Schema *MetadataSchema `json:"schema,omitempty"`
	// ReadCapacity is the [ReadCapacity] configuration of the index.
	ReadCapacity *ReadCapacity `json:"read_capacity,omitempty"`
}

// IncompatibleIndex is an index that exists in the project but uses features this SDK's API
// version can't represent, so [Client.ListIndexes] leaves it out. List these with
// [Client.ListIncompatibleIndexes]. It carries only the fields below; for example, whether
// deletion protection is on isn't reported.
type IncompatibleIndex struct {
	// Name is the name of the index.
	Name string `json:"name"`
	// MinimumAPIVersion is the earliest generally available API version that can describe the index,
	// such as "2027-04", in the form the X-Pinecone-Api-Version header uses. Every later generally
	// available API version can also describe it. It's nil when no generally available API version can
	// describe the index yet; PreviewAPIVersion may still be set. Use the two version fields, not
	// Message, to act on the entry.
	MinimumAPIVersion *string `json:"minimum_api_version"`
	// PreviewAPIVersion is the earliest early-access API version that can describe the index, such as
	// "2027-07.alpha", in the form the X-Pinecone-Api-Version header uses. It's nil when no
	// early-access API version can. It's set independently of MinimumAPIVersion, and both may be set.
	// When both are nil, no public API version can describe the index yet.
	PreviewAPIVersion *string `json:"preview_api_version"`
	// Message explains in plain words why the index can't be described and what to do. Its wording
	// may change.
	Message string `json:"message"`
}

// ReadCapacity represents the read capacity configuration returned from the API.
// [ReadCapacity] is a tagged union: exactly one of [ReadCapacityOnDemand], [ReadCapacityDedicated],
// or [ReadCapacityUnknown] is set.
type ReadCapacity struct {
	// OnDemand is set when the index uses OnDemand read capacity, with its current status.
	OnDemand *ReadCapacityOnDemand `json:"on_demand,omitempty"`
	// Dedicated is set when the index uses Dedicated read capacity, with its current status.
	Dedicated *ReadCapacityDedicated `json:"dedicated,omitempty"`
	// Unknown is set when the index uses a read capacity mode this SDK version doesn't know.
	Unknown *ReadCapacityUnknown `json:"unknown,omitempty"`
}

// ReadCapacityUnknown is read capacity in a mode newer than this SDK version. It keeps what the
// API sent, so the mode and status are still reported.
type ReadCapacityUnknown struct {
	// Mode is the read capacity mode the API reported.
	Mode string `json:"mode"`
	// Status is the current status of the read capacity configuration.
	Status ReadCapacityStatus `json:"status"`
	// Raw is the read capacity object exactly as the API sent it, including any configuration
	// block for the mode.
	Raw json.RawMessage `json:"raw,omitempty"`
}

// ReadCapacityOnDemand represents OnDemand read capacity mode with status information.
type ReadCapacityOnDemand struct {
	// Status is the current status of the read capacity configuration.
	Status ReadCapacityStatus `json:"status"`
}

// ReadCapacityDedicated represents Dedicated read capacity configuration with status information.
type ReadCapacityDedicated struct {
	// NodeType is the type of machines in use.
	NodeType *string `json:"node_type"`
	// Shards is the configured number of shards. Shards determine the storage capacity of an
	// index, with each shard providing 250 GB of storage. Autoscaling never changes it; change it
	// with [Client.ConfigureIndex].
	Shards *int32 `json:"shards,omitempty"`
	// ScalingStrategy is the [ReadCapacityScalingStrategy] the API reports, or nil when it reports
	// none.
	ScalingStrategy *ReadCapacityScalingStrategy `json:"scaling_strategy,omitempty"`
	// Scaling is the [ReadCapacityScaling] configuration for the strategy in ScalingStrategy. It's
	// nil when this version of the SDK doesn't know the strategy, or when the API reports a
	// strategy without its configuration. Otherwise exactly one of Scaling.Manual and Scaling.Auto
	// is set: an autoscaled index has a nil Scaling.Manual.
	Scaling *ReadCapacityScaling `json:"scaling,omitempty"`
	// Status is the current status of the read capacity configuration. For an autoscaled index,
	// Status.CurrentReplicas is the live replica count per shard.
	Status ReadCapacityStatus `json:"status"`
}

// ReadCapacityScalingStrategy is the scaling strategy of dedicated read capacity, as reported in
// ReadCapacityDedicated.ScalingStrategy. The API may add strategies, so don't assume the constants
// below are exhaustive.
type ReadCapacityScalingStrategy string

const (
	// ReadCapacityScalingStrategyManual means a fixed number of replicas per shard.
	ReadCapacityScalingStrategyManual ReadCapacityScalingStrategy = "Manual"
	// ReadCapacityScalingStrategyAuto means Pinecone moves the number of replicas per shard between
	// the bounds in ReadCapacityScaling.Auto.
	ReadCapacityScalingStrategyAuto ReadCapacityScalingStrategy = "Auto"
)

// ReadCapacityScaling represents the scaling strategy for dedicated read capacity. On describe,
// exactly one of Manual or Auto is set. On requests, set at most one; setting neither is the same
// as omitting Scaling.
type ReadCapacityScaling struct {
	// Manual is the manual scaling configuration, with a fixed number of replicas per shard.
	Manual *ReadCapacityManualScaling `json:"manual,omitempty"`
	// Auto is the replica autoscaling configuration: Pinecone moves the number of replicas per
	// shard between MinReplicas and MaxReplicas as load changes. A request over a read node limit
	// fails with a [PineconeError] whose ErrorCode is RESOURCE_EXHAUSTED and whose Reason is
	// [ReasonAllocationQuotaExceeded]. On a plan without dedicated read capacity, the request fails
	// with INVALID_ARGUMENT instead.
	Auto *ReadCapacityAutoScaling `json:"auto,omitempty"`
}

// ReadCapacityManualScaling represents manual scaling configuration.
type ReadCapacityManualScaling struct {
	// Replicas is the number of replicas per shard. Replicas duplicate the compute resources and
	// data of an index, allowing higher query throughput and availability. Setting replicas to 0
	// pauses the index, which can reduce costs while it isn't in use.
	Replicas *int32 `json:"replicas"`
	// Shards is the number of shards to use. On describe, it's set for indexes using manual
	// scaling. On requests, it's sent as [ReadCapacityDedicatedConfig].Shards when that field is
	// nil. When both are set, [ReadCapacityDedicatedConfig].Shards wins and this value is ignored,
	// so a Scaling block copied from describe doesn't undo a shard change.
	//
	// Deprecated: Use [ReadCapacityDedicatedConfig].Shards on requests and
	// [ReadCapacityDedicated].Shards on responses. Pinecone API version 2026-10 moved shards out
	// of the manual scaling configuration.
	Shards *int32 `json:"shards"`
}

// ReadCapacityAutoScaling represents replica autoscaling configuration. Both bounds are per shard
// and required: unlike [ReadCapacityManualScaling].Replicas, you can't change one bound alone.
// MinReplicas must be at least 1, and MaxReplicas must be greater than MinReplicas; the API rejects
// other values. For a fixed replica count, use [ReadCapacityManualScaling]. To pause an autoscaled
// index, switch it to [ReadCapacityManualScaling] with Replicas set to 0.
type ReadCapacityAutoScaling struct {
	// MinReplicas is the lowest number of replicas per shard that Pinecone scales down to.
	MinReplicas int32 `json:"min_replicas"`
	// MaxReplicas is the highest number of replicas per shard that Pinecone scales up to. Read node
	// limits count the index at Shards × MaxReplicas.
	MaxReplicas int32 `json:"max_replicas"`
}

// ReadCapacityStatus represents the current status of factors affecting the read capacity of a serverless or
// BYOC index.
type ReadCapacityStatus struct {
	// State is the overall status state: "Ready", "Scaling", "Migrating", or "Error". The API may
	// add states, so don't assume this list is exhaustive. When it's "Error", ErrorMessage, if set, says why.
	// It stays "Error" until [Client.ConfigureIndex] requests a configuration different from the one
	// the index reports, which is the one that failed; a request that repeats it leaves State as is.
	State string `json:"state"`
	// CurrentReplicas is the current number of replicas per shard. For an autoscaled index, it's
	// the live count the autoscaler has reached; autoscaling changes it without leaving "Ready". The
	// API reports no target count, so "Ready" doesn't mean the count has stopped changing. It's nil
	// for OnDemand and until a Dedicated index finishes provisioning.
	CurrentReplicas *int32 `json:"current_replicas,omitempty"`
	// CurrentShards is the current number of shards. It's nil for OnDemand and until a Dedicated
	// index finishes provisioning.
	CurrentShards *int32 `json:"current_shards,omitempty"`
	// ErrorMessage describes any issues with the read capacity configuration.
	ErrorMessage *string `json:"error_message,omitempty"`
}

// Vector is a [dense or sparse vector object] with optional metadata.
//
// [dense or sparse vector object]: https://docs.pinecone.io/guides/core-concepts/key-terms#dense-vector
type Vector struct {
	// Id is the unique ID of the vector.
	Id string `json:"id"`
	// Values are the dense vector values. On a request, set Values, SparseValues, or both. On a
	// response, Values is nil when the index stores only sparse vectors or values were not requested.
	Values *[]float32 `json:"values,omitempty"`
	// SparseValues are the [SparseValues] of the vector.
	SparseValues *SparseValues `json:"sparse_values,omitempty"`
	// Metadata is the record's [Metadata].
	Metadata *Metadata `json:"metadata,omitempty"`
}

// ScoredVector is a vector with an associated similarity score calculated according to the distance metric of the
// [Index].
type ScoredVector struct {
	// Vector is the matched [Vector]. Its Values and Metadata are populated only when IncludeValues
	// and IncludeMetadata were set on the query.
	Vector *Vector `json:"vector,omitempty"`
	// Score is the similarity score of the vector.
	Score float32 `json:"score"`
}

// SparseValues is a sparse vector object, used on its own in an index that stores only sparse
// vectors, or together with dense values for [hybrid search].
//
// [hybrid search]: https://docs.pinecone.io/guides/search/hybrid-search
type SparseValues struct {
	// Indices are the positions of the non-zero values. Must be the same length as Values.
	Indices []uint32 `json:"indices,omitempty"`
	// Values are the non-zero values, one for each entry in Indices.
	Values []float32 `json:"values,omitempty"`
}

// NamespaceSummary is a summary of stats for a Pinecone [namespace].
//
// [namespace]: https://docs.pinecone.io/guides/index-data/indexing-overview#namespaces
type NamespaceSummary struct {
	// VectorCount is the number of vectors in the namespace.
	VectorCount uint32 `json:"vector_count"`
}

// NamespaceDescription is a description of a Pinecone [namespace].
//
// [namespace]: https://docs.pinecone.io/guides/index-data/indexing-overview#namespaces
type NamespaceDescription struct {
	// Name is the name of the namespace.
	Name string `json:"name"`
	// RecordCount is the number of records in the namespace.
	RecordCount uint64 `json:"record_count"`
	// IndexedFields are the [IndexedFields] of the namespace.
	IndexedFields *IndexedFields `json:"indexed_fields,omitempty"`
	// Schema is the [MetadataSchema] for Pinecone's internal metadata index.
	Schema *MetadataSchema `json:"schema,omitempty"`
	// SizeBytes is the approximate storage size of the namespace in bytes. Data written before
	// size tracking reads as 0, and recently deleted data may still be counted until compaction.
	SizeBytes uint64 `json:"size_bytes"`
}

// IndexedFields is a list of all indexed metadata fields in the namespace.
type IndexedFields struct {
	// Fields are the names of all indexed metadata fields in the namespace.
	Fields []string `json:"fields,omitempty"`
}

// Usage is the usage of a single vector read operation: the [Read Units] it consumed and the
// billed egress of its response.
//
// [Read Units]: https://docs.pinecone.io/guides/manage-cost/understanding-cost#read-units
type Usage struct {
	// ReadUnits is the number of read units consumed by the operation.
	ReadUnits uint32 `json:"read_units"`
	// EgressBytes is the billed egress for the response, in bytes, measured on the encoded
	// response payload.
	EgressBytes *uint32 `json:"egress_bytes,omitempty"`
}

// RerankUsage is the usage stats ([Rerank Units]) for a reranking request.
//
// [Rerank Units]: https://docs.pinecone.io/guides/manage-cost/understanding-cost#reranking
type RerankUsage struct {
	// RerankUnits is the number of rerank units consumed by the request.
	RerankUnits *int `json:"rerank_units,omitempty"`
}

// MetadataFilter represents the [metadata filters] attached to a Pinecone request. It is used by
// query, delete, fetch-by-metadata, update-by-metadata, and filtered stats requests.
//
// [metadata filters]: https://docs.pinecone.io/guides/search/filter-by-metadata
type MetadataFilter = structpb.Struct

// Metadata represents optional, additional information stored as part of a record, which you can
// [filter by]. It can be set on upsert and changed on update.
//
// [filter by]: https://docs.pinecone.io/guides/index-data/indexing-overview#metadata
type Metadata = structpb.Struct

// NewMetadataFilter creates a [MetadataFilter] from a map of key-value pairs representing metadata filter expressions.
// This helper function eliminates the need to import and use [structpb.Struct] directly.
//
// The input map should contain metadata filter expressions using Pinecone's filtering operators
// (e.g., $eq, $ne, $gt, $gte, $lt, $lte, $in, $nin, $exists, $and, $or).
//
// Example:
//
//	filterMap := map[string]interface{}{
//		"genre": map[string]interface{}{
//			"$eq": "documentary",
//		},
//		"year": map[string]interface{}{
//			"$gte": 2020,
//		},
//	}
//	filter, err := pinecone.NewMetadataFilter(filterMap)
//
// [MetadataFilter]: https://docs.pinecone.io/guides/search/filter-by-metadata
func NewMetadataFilter(m map[string]interface{}) (*MetadataFilter, error) {
	s, err := structpb.NewStruct(m)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// NewMetadata creates [Metadata] from a map of key-value pairs representing metadata fields.
// This helper function eliminates the need to import and use [structpb.Struct] directly.
//
// The input map should contain flat key-value pairs where:
//   - Keys must be strings and must not start with a $
//   - Values must be one of: string, integer, floating point, boolean, or a list of strings given as
//     []interface{} (a []string is rejected when the map is converted)
//   - Nested JSON objects are not supported
//   - Null values are not supported (remove keys instead)
//
// Example:
//
//	metadataMap := map[string]interface{}{
//		"genre":        "classical",
//		"year":         2020,
//		"is_public":    true,
//		"tags":         []interface{}{"beginner", "database"},
//	}
//	metadata, err := pinecone.NewMetadata(metadataMap)
//
// [Metadata]: https://docs.pinecone.io/guides/index-data/indexing-overview#metadata
func NewMetadata(m map[string]interface{}) (*Metadata, error) {
	s, err := structpb.NewStruct(m)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// Embedding represents the embedding of a single input which is returned after [generating embeddings].
// [Embedding] is a tagged union which can have either a [SparseEmbedding] or a [DenseEmbedding],
// chosen by the embedding's own vector type. An embedding of a kind this SDK doesn't recognize has
// neither set; the response's Model, VectorType, and Usage are still returned.
//
// [generating embeddings]: https://docs.pinecone.io/reference/api/latest/inference/generate-vectors
type Embedding struct {
	// SparseEmbedding is the [SparseEmbedding] representation of the input.
	SparseEmbedding *SparseEmbedding `json:"sparse_embedding,omitempty"`
	// DenseEmbedding is the [DenseEmbedding] representation of the input.
	DenseEmbedding *DenseEmbedding `json:"dense_embedding,omitempty"`
}

// DenseEmbedding represents a dense numerical embedding of the input.
type DenseEmbedding struct {
	// VectorType is the type of vector embedding ("dense").
	VectorType string `json:"vector_type"`
	// Values are the float32 values of the dense embedding.
	Values []float32 `json:"values"`
}

// SparseEmbedding represents a sparse embedding of the input, where only selected dimensions are populated.
type SparseEmbedding struct {
	// VectorType is the type of vector embedding ("sparse").
	VectorType string `json:"vector_type"`
	// SparseValues are the float32 values of the sparse embedding.
	SparseValues []float32 `json:"sparse_values"`
	// SparseIndices are the embedding indices, one for each entry in SparseValues.
	SparseIndices []int64 `json:"sparse_indices"`
	// SparseTokens are the normalized tokens used to create the sparse embedding. Set when the
	// request's [EmbedParameters] has "return_tokens": true.
	SparseTokens *[]string `json:"sparse_tokens,omitempty"`
}

// Pagination represents the pagination information for a list of resources. A response's
// Pagination is nil when there are no more pages, so a non-nil Pagination always has a Next token.
type Pagination struct {
	// Next is the token to pass to retrieve the next page of results.
	Next string `json:"next"`
}

// ImportStatus represents the status of an [Import] operation.
type ImportStatus string

const (
	// ImportStatusCancelled means the [Import] was canceled.
	ImportStatusCancelled ImportStatus = "Cancelled"
	// ImportStatusCompleted means the [Import] completed successfully.
	ImportStatusCompleted ImportStatus = "Completed"
	// ImportStatusFailed means the [Import] encountered an error and did not complete.
	ImportStatusFailed ImportStatus = "Failed"
	// ImportStatusInProgress means the [Import] is in progress.
	ImportStatusInProgress ImportStatus = "InProgress"
	// ImportStatusPending means the [Import] is pending and has not yet started.
	ImportStatusPending ImportStatus = "Pending"
)

// ImportErrorMode specifies how errors are handled during an [Import]. Pass it to
// [IndexConnection.StartImport] as a string, e.g. string(ImportErrorModeContinue).
type ImportErrorMode string

const (
	// ImportErrorModeAbort stops the [Import] at the first record that fails. This is the default.
	ImportErrorModeAbort ImportErrorMode = "abort"
	// ImportErrorModeContinue skips records that fail and continues the [Import].
	ImportErrorModeContinue ImportErrorMode = "continue"
)

// Import represents the details and status of an import process.
type Import struct {
	// Id is the unique identifier of the import process.
	Id string `json:"id,omitempty"`
	// PercentComplete is the percentage of the import process that has been completed.
	PercentComplete float32 `json:"percent_complete,omitempty"`
	// RecordsImported is the total number of records successfully imported.
	RecordsImported int64 `json:"records_imported,omitempty"`
	// Status is the current [ImportStatus] of the import.
	Status ImportStatus `json:"status,omitempty"`
	// Uri is the URI of the source data for the import.
	Uri string `json:"uri,omitempty"`
	// CreatedAt is the time at which the import process was initiated.
	CreatedAt *time.Time `json:"created_at,omitempty"`
	// FinishedAt is the time at which the import process finished (either successfully or with an error).
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Error is the error message associated with the failure, if the import failed.
	Error *string `json:"error,omitempty"`
	// ValidationResult is the result of the validation run performed on the import data. It is nil
	// until validation has run.
	ValidationResult *ImportValidationResult `json:"validation_result,omitempty"`
}

// ImportValidationResult reports the result of the validation run performed on an [Import]'s data.
type ImportValidationResult struct {
	// ImportSuccesses is the number of records that passed validation.
	ImportSuccesses *int64 `json:"import_successes,omitempty"`
	// ImportErrors is the number of records that failed validation.
	ImportErrors *int64 `json:"import_errors,omitempty"`
}

// IntegratedRecord is a record to upsert into a legacy integrated index via
// [IndexConnection.UpsertRecords] (legacy Records API). It must carry exactly one of an "_id" or
// "id" field plus the index's field_map text field; other fields are stored as metadata.
type IntegratedRecord map[string]interface{}

// DocumentUsage reports the read units consumed by a document read operation and the billed
// egress of its response.
type DocumentUsage struct {
	// ReadUnits is the number of read units consumed by the operation.
	ReadUnits int32 `json:"read_units"`
	// EgressBytes is the billed egress for the response, in bytes, measured on the encoded
	// response payload.
	EgressBytes *int64 `json:"egress_bytes,omitempty"`
	// EmbedTotalTokens is the number of tokens Pinecone embedded for the query of an "embed" or
	// "sparse_embed" [DocumentScoringMethod]. Reported by [IndexConnection.SearchDocuments] only
	// when the search embedded query text; nil otherwise.
	EmbedTotalTokens *int32 `json:"embed_total_tokens,omitempty"`
}

// DocumentWriteUsage reports the embedding tokens consumed by [IndexConnection.UpsertDocuments] or
// [IndexConnection.UpdateDocuments] when the request wrote text to a [StringField] with integrated
// embedding (Embed or SparseEmbed).
type DocumentWriteUsage struct {
	// EmbedTotalTokens is the total number of tokens Pinecone embedded for the request, summed over
	// every dense and sparse embedding call across all fields. Documents aren't deduplicated by
	// "_id" within an upsert, so repeated entries are each embedded and counted.
	EmbedTotalTokens int32 `json:"embed_total_tokens"`
}

// UpsertDocumentsRequest holds the parameters for [IndexConnection.UpsertDocuments].
type UpsertDocumentsRequest struct {
	// Documents (Required) are the documents to upsert. Each [Document] must carry an "_id" field
	// and at least one field declared in the index schema; other fields are stored as filterable
	// metadata. A [StringField] that sets Embed or SparseEmbed takes its text as a string, and a
	// field that sets Embed is required on every document. The API accepts at most 1000 documents
	// per request, or 96 when any field of the index schema sets Embed or SparseEmbed.
	Documents []Document `json:"documents"`
}

// UpsertDocumentsResponse is returned by [IndexConnection.UpsertDocuments].
type UpsertDocumentsResponse struct {
	// UpsertedCount is the number of documents successfully upserted.
	UpsertedCount int32 `json:"upserted_count"`
	// Usage is the [DocumentWriteUsage] of the upsert. Nil unless the request embedded text.
	Usage *DocumentWriteUsage `json:"usage,omitempty"`
}

// Scoring method types for [DocumentScoringMethod].Type.
const (
	// DocumentScoringTypeDenseVector scores by similarity to a dense vector.
	DocumentScoringTypeDenseVector = "dense_vector"
	// DocumentScoringTypeSparseVector scores by similarity to a sparse vector.
	DocumentScoringTypeSparseVector = "sparse_vector"
	// DocumentScoringTypeText scores by BM25 text similarity.
	DocumentScoringTypeText = "text"
	// DocumentScoringTypeQueryString scores using a Lucene query string.
	DocumentScoringTypeQueryString = "query_string"
	// DocumentScoringTypeEmbed scores by dense similarity to query text that Pinecone embeds with
	// the field's [EmbedConfig].
	DocumentScoringTypeEmbed = "embed"
	// DocumentScoringTypeSparseEmbed scores by sparse similarity to query text that Pinecone embeds
	// with the field's [SparseEmbedConfig].
	DocumentScoringTypeSparseEmbed = "sparse_embed"
)

// DocumentScoringMethod defines how documents are scored against a query in
// [IndexConnection.SearchDocuments]. The Type field determines which other fields are used:
//   - "dense_vector": score by dense vector similarity. Requires Fields naming exactly one field, and Values.
//   - "sparse_vector": score by sparse vector similarity. Requires Fields naming exactly one field, and SparseValues.
//   - "text": score by BM25 text similarity. Requires Fields naming one or more fields, and Query.
//   - "query_string": score using a Lucene query string. Requires Query; Fields must be empty
//     (use field qualifiers inside the query string to target fields).
//   - "embed": score by dense similarity to Query, which Pinecone embeds with the field's
//     [EmbedConfig]. Requires Fields naming exactly one [StringField] that sets Embed, and Query.
//   - "sparse_embed": score by sparse similarity to Query, which Pinecone embeds with the field's
//     [SparseEmbedConfig]. Requires Fields naming exactly one [StringField] that sets SparseEmbed,
//     and Query. Only documents that share a term with the query are returned, so a search can
//     return fewer than TopK matches.
//
// The DocumentScoringType constants name each type.
type DocumentScoringMethod struct {
	// Type is the scoring method type: "dense_vector", "sparse_vector", "text", "query_string",
	// "embed", or "sparse_embed".
	Type string `json:"type"`
	// Fields are the names of the fields to score against.
	Fields []string `json:"fields,omitempty"`
	// Query is the query text for the "text", "query_string", "embed", and "sparse_embed" types.
	// At most 10 KB, and must not be empty after trimming whitespace.
	Query *string `json:"query,omitempty"`
	// Values are the dense vector values for the "dense_vector" type.
	Values *[]float32 `json:"values,omitempty"`
	// SparseValues are the [SparseValues] for the "sparse_vector" type.
	SparseValues *SparseValues `json:"sparse_values,omitempty"`
	// Parameters (Optional) are model parameters for embedding the query in this search, for the
	// "embed" type only, e.g. {"task_type": "fact_verification"}. They override the field's
	// [EmbedConfig] ReadParameters. Only "task_type" can be set, and only on a field whose model
	// takes one: look for "task_type" in the model's SupportedParameters from
	// [InferenceService.DescribeModel] or [InferenceService.ListModels]. The task must be compatible
	// with the field's write "task_type"; for example, a field written with "classification" accepts
	// only "classification". The map is sent as given and the server checks it; leave it nil to embed
	// with the field's ReadParameters.
	Parameters map[string]interface{} `json:"parameters,omitempty"`
	// Alias (Optional) names this method so that [DocumentFusion].Clauses can set its weight or
	// window. Set an alias on every method in ScoreBy or on none, and make each one unique. Aliases
	// on more than one method require [SearchDocumentsRequest].Fusion.
	Alias string `json:"alias,omitempty"`
}

// Fusion types for [DocumentFusion].Type.
const (
	// DocumentFusionTypeRRF fuses rankings with reciprocal rank fusion (RRF).
	DocumentFusionTypeRRF = "rrf"
)

// DocumentFusion combines the rankings of several [DocumentScoringMethod] values in
// [SearchDocumentsRequest].ScoreBy into one ranking with reciprocal rank fusion (RRF). Each method
// ranks documents on its own, and the fused ranking orders documents by the sum, over the methods
// that returned them, of weight / (RankConstant + rank), where rank is the document's 1-based
// position in that method's ranking.
//
// Only Type is required: Pinecone then weighs every method equally, uses a RankConstant of 60, and
// clamps the default Window to the range 100–1,000, then raises it to TopK if needed. A fused
// search takes at least 2 methods, and at most 5 on an on-demand index or 10 on a dedicated index
// (a limit Support can raise for an index).
type DocumentFusion struct {
	// Type (Required) is the fusion method. Possible values: [DocumentFusionTypeRRF].
	Type string `json:"type"`
	// Window (Optional) is the number of top-ranked documents taken from each method's ranking,
	// from TopK to 10,000. When nil, Pinecone chooses it. Mutually exclusive with a Window in
	// Clauses.
	Window *int32 `json:"window,omitempty"`
	// RankConstant (Optional) is the constant added to each rank before taking its reciprocal.
	// Larger values flatten the difference between high and low ranks. Must be at least 1;
	// defaults to 60.
	RankConstant *int64 `json:"rank_constant,omitempty"`
	// Clauses (Optional) set the weight and window of each method, keyed by the method's
	// [DocumentScoringMethod].Alias. Every key must name an alias. A setting given for one method
	// must be given for every method.
	Clauses map[string]DocumentFusionClause `json:"clauses,omitempty"`
	// IncludeScores (Optional) returns each match's rank and score in every method, in
	// [DocumentMatch].ClauseScores.
	IncludeScores bool `json:"include_scores,omitempty"`
}

// DocumentFusionClause holds the fusion settings for one clause, in [DocumentFusion].Clauses. A
// clause is a [DocumentScoringMethod] in [SearchDocumentsRequest].ScoreBy.
type DocumentFusionClause struct {
	// Weight (Optional) scales this method's contribution to the fused score. Must be greater than
	// 0 and finite. Defaults to 1 when no method sets a weight.
	Weight *float32 `json:"weight,omitempty"`
	// Window (Optional) is the number of top-ranked documents taken from this method's ranking,
	// from TopK to 10,000. Mutually exclusive with [DocumentFusion].Window.
	Window *int32 `json:"window,omitempty"`
}

// SearchDocumentsRequest holds the parameters for [IndexConnection.SearchDocuments].
type SearchDocumentsRequest struct {
	// TopK (Required) is the number of top-ranked documents to return.
	TopK int32 `json:"top_k"`
	// ScoreBy (Required) are the scoring methods to rank documents by. A single method of any type
	// is valid. Without Fusion, several methods may be combined only when every one is "text" or
	// "query_string", and their BM25 scores are summed into one ranking. With Fusion, methods of
	// any type are ranked separately and their rankings fused.
	ScoreBy []DocumentScoringMethod `json:"score_by"`
	// Filter (Optional) is a metadata filter expression restricting the documents searched.
	Filter map[string]interface{} `json:"filter,omitempty"`
	// IncludeFields (Optional) are the document fields to return on each match alongside "_id" and
	// "_score". When empty, no fields are returned; pass []string{"*"} to return every field. Naming
	// a [StringField] whose StoreText is false is rejected.
	IncludeFields []string `json:"include_fields,omitempty"`
	// Fusion (Optional) fuses the rankings of the methods in ScoreBy into one.
	Fusion *DocumentFusion `json:"fusion,omitempty"`
}

// DocumentMatch is a document returned from [IndexConnection.SearchDocuments], including the
// document ID, similarity score, and any requested fields. Score is nil when the score is not a
// finite number.
type DocumentMatch struct {
	// Id is the ID of the matched document.
	Id string `json:"_id"`
	// Score is the similarity score of the matched document, or nil when it is not a finite number.
	// In a search with [SearchDocumentsRequest].Fusion, it is the fused RRF score instead, not a
	// BM25 or similarity score.
	Score *float32 `json:"_score"`
	// ClauseScores holds the match's rank and score in each method of
	// [SearchDocumentsRequest].ScoreBy: ClauseScores[i] belongs to ScoreBy[i], whatever the aliases.
	// Nil unless [DocumentFusion].IncludeScores is true.
	ClauseScores []DocumentClauseScore `json:"_clauses,omitempty"`
	// Fields are the requested document fields, keyed by field name.
	Fields map[string]interface{} `json:"fields,omitempty"`
}

// DocumentClauseScore is a [DocumentMatch]'s rank and score in one clause of a fused search,
// returned in [DocumentMatch].ClauseScores. A clause is a [DocumentScoringMethod] in
// [SearchDocumentsRequest].ScoreBy.
type DocumentClauseScore struct {
	// Rank is the 1-based position of the document in the method's ranking, or nil when the method
	// didn't rank the document within its fusion window, so it added nothing to the fused score.
	Rank *int32 `json:"rank,omitempty"`
	// Score is the document's score from the method alone, such as a BM25 score or a vector
	// similarity. It is not the method's share of the fused score. Nil when Rank is nil or the score
	// is not a finite number.
	Score *float32 `json:"score,omitempty"`
}

// UnmarshalJSON implements json.Unmarshaler. The wire format carries the requested fields flattened
// alongside "_id", "_score", and "_clauses"; they are collected into Fields.
func (m *DocumentMatch) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw == nil {
		return nil
	}
	*m = DocumentMatch{}
	if id, ok := raw["_id"]; ok {
		if err := json.Unmarshal(id, &m.Id); err != nil {
			return err
		}
		delete(raw, "_id")
	}
	if score, ok := raw["_score"]; ok {
		if err := json.Unmarshal(score, &m.Score); err != nil {
			return err
		}
		delete(raw, "_score")
	}
	if clauses, ok := raw["_clauses"]; ok {
		if err := json.Unmarshal(clauses, &m.ClauseScores); err != nil {
			return err
		}
		delete(raw, "_clauses")
	}
	if len(raw) > 0 {
		m.Fields = make(map[string]interface{}, len(raw))
		for key, value := range raw {
			var decoded interface{}
			if err := json.Unmarshal(value, &decoded); err != nil {
				return err
			}
			m.Fields[key] = decoded
		}
	}
	return nil
}

// MarshalJSON encodes the [DocumentMatch] in the wire format UnmarshalJSON reads: Fields flattened
// alongside "_id", "_score", and "_clauses".
func (m DocumentMatch) MarshalJSON() ([]byte, error) {
	out := make(map[string]interface{}, len(m.Fields)+3)
	for key, value := range m.Fields {
		out[key] = value
	}
	out["_id"] = m.Id
	out["_score"] = m.Score
	if m.ClauseScores != nil {
		out["_clauses"] = m.ClauseScores
	}
	return json.Marshal(out)
}

// SearchDocumentsResponse is returned by [IndexConnection.SearchDocuments].
type SearchDocumentsResponse struct {
	// Matches are the matching documents, ordered from most to least similar.
	Matches []DocumentMatch `json:"matches"`
	// Namespace is the namespace that served the search: the connection's namespace, or the alias's
	// target namespace when the connection names a namespace alias.
	Namespace string `json:"namespace"`
	// Usage is the [DocumentUsage] consumed by the search, including EmbedTotalTokens when the
	// search embedded query text.
	Usage DocumentUsage `json:"usage"`
}

// FetchDocumentsRequest holds the parameters for [IndexConnection.FetchDocuments]. Exactly one of
// Ids or Filter must be provided.
type FetchDocumentsRequest struct {
	// Ids is a list of document IDs to fetch. Mutually exclusive with Filter.
	Ids []string `json:"ids,omitempty"`
	// Filter is a metadata filter expression selecting the documents to fetch. Must not be empty.
	// Mutually exclusive with Ids.
	Filter map[string]interface{} `json:"filter,omitempty"`
	// IncludeFields (Optional) are the document fields to return. When empty, all fields are
	// returned. Naming a [StringField] whose StoreText is false is rejected.
	IncludeFields []string `json:"include_fields,omitempty"`
	// Limit (Optional) is the maximum number of documents per page for a fetch by Filter. Defaults to 100.
	Limit *int32 `json:"limit,omitempty"`
	// PaginationToken (Optional) is a token from a previous response to retrieve the next page.
	// Only valid together with Filter.
	PaginationToken *string `json:"pagination_token,omitempty"`
}

// FetchDocumentsResponse is returned by [IndexConnection.FetchDocuments]. Each fetched [Document]
// carries its "_id" alongside its field values.
type FetchDocumentsResponse struct {
	// Documents maps each document ID to the fetched [Document].
	Documents map[string]Document `json:"documents"`
	// Namespace is the namespace the documents were fetched from: the connection's namespace, or the
	// alias's target namespace when the connection names a namespace alias.
	Namespace string `json:"namespace"`
	// Pagination holds the token for the next page of a fetch by Filter, or is nil when there are no more results.
	Pagination *Pagination `json:"pagination,omitempty"`
	// Usage is the [DocumentUsage] consumed by the fetch.
	Usage DocumentUsage `json:"usage"`
}

// DeleteDocumentsRequest holds the parameters for [IndexConnection.DeleteDocuments]. Exactly one of
// Ids, Filter, or DeleteAll must be provided.
type DeleteDocumentsRequest struct {
	// Ids is a list of document IDs to delete.
	Ids []string `json:"ids,omitempty"`
	// Filter is a metadata filter expression selecting the documents to delete. Must not be empty;
	// to delete every document in the namespace, set DeleteAll. Text-match operators
	// ($match_phrase, $match_all, $match_any) are not supported here.
	Filter map[string]interface{} `json:"filter,omitempty"`
	// DeleteAll deletes all documents in the namespace when true.
	DeleteAll bool `json:"delete_all,omitempty"`
}

// DeleteDocumentsResponse is returned by [IndexConnection.DeleteDocuments].
type DeleteDocumentsResponse struct {
	// MatchedRecords is the point-in-time number of documents that matched Filter when the delete
	// was accepted. It is nil for deletes by Ids or DeleteAll, and also when the count could not be
	// read in time; 0 means the filter matched no documents. Because the delete is applied
	// asynchronously, it doesn't guarantee how many documents are ultimately deleted.
	MatchedRecords *int32 `json:"matched_records,omitempty"`
}

// UpdateDocumentsRequest holds the parameters for [IndexConnection.UpdateDocuments]. Either
// Documents (per-document updates) or Filter with SetFields and/or RemoveFields (a filtered patch)
// must be provided; the two forms are mutually exclusive.
type UpdateDocumentsRequest struct {
	// Documents are partial document updates. Each [Document] must carry "_id"; other entries set
	// the named fields, and an optional "_remove_fields" entry ([]string) deletes fields. Null
	// values are rejected; list the field in "_remove_fields" to delete it. The API accepts at most
	// 1000 updates per request, or 96 when any field of the index schema sets Embed or SparseEmbed.
	Documents []Document `json:"documents,omitempty"`
	// Filter is a metadata filter expression selecting the documents to patch. Must not be empty.
	// Text-match operators ($match_phrase, $match_all, $match_any) are not supported here.
	Filter map[string]interface{} `json:"filter,omitempty"`
	// SetFields are the fields to set on every document matching Filter.
	SetFields map[string]interface{} `json:"set_fields,omitempty"`
	// RemoveFields are the names of the fields to remove from every document matching Filter.
	RemoveFields []string `json:"remove_fields,omitempty"`
}

// UpdateDocumentsResponse is returned by [IndexConnection.UpdateDocuments].
type UpdateDocumentsResponse struct {
	// MatchedRecords is the point-in-time number of documents that matched Filter when the update
	// was accepted. It is nil for per-document updates (Documents), and also when the count could
	// not be read in time; 0 means the filter matched no documents. Because the update is applied
	// asynchronously, it doesn't guarantee how many documents are ultimately updated.
	MatchedRecords *int32 `json:"matched_records,omitempty"`
	// Usage is the [DocumentWriteUsage] of a per-document update. Nil unless the request embedded
	// text.
	Usage *DocumentWriteUsage `json:"usage,omitempty"`
}

// ListDocumentsRequest holds the parameters for [IndexConnection.ListDocuments].
type ListDocumentsRequest struct {
	// Prefix (Optional) is a prefix to filter document IDs.
	Prefix *string `json:"prefix,omitempty"`
	// Limit (Optional) is the maximum number of documents per page. Defaults to 100.
	Limit *int32 `json:"limit,omitempty"`
	// PaginationToken (Optional) is a token from a previous response to retrieve the next page.
	PaginationToken *string `json:"pagination_token,omitempty"`
}

// ListedDocument identifies a document returned by [IndexConnection.ListDocuments].
type ListedDocument struct {
	// Id is the ID of the document.
	Id string `json:"_id"`
}

// ListDocumentsResponse is returned by [IndexConnection.ListDocuments].
type ListDocumentsResponse struct {
	// Documents are the listed documents, in sorted order by ID.
	Documents []ListedDocument `json:"documents"`
	// Namespace is the namespace the documents were listed from: the connection's namespace, or the
	// alias's target namespace when the connection names a namespace alias.
	Namespace string `json:"namespace"`
	// Pagination holds the token for the next page, or is nil when there are no more results.
	Pagination *Pagination `json:"pagination,omitempty"`
	// Usage is the [DocumentUsage] consumed by the list operation.
	Usage DocumentUsage `json:"usage"`
}

// SearchRecordsRequest represents a search request for records in a specific namespace of a legacy
// integrated index, for [IndexConnection.SearchRecords] (legacy Records API).
type SearchRecordsRequest struct {
	// Query is the [SearchRecordsQuery] to search with.
	Query SearchRecordsQuery `json:"query"`
	// Fields are the fields to return in the search results. If not specified, all fields are returned.
	Fields *[]string `json:"fields,omitempty"`
	// Rerank holds the [SearchRecordsRerank] parameters for reranking the initial search results.
	Rerank *SearchRecordsRerank `json:"rerank,omitempty"`
}

// SearchRecordsQuery represents the query parameters for searching records.
type SearchRecordsQuery struct {
	// TopK (Required) is the number of similar records to return, from 1 to 10000.
	TopK int32 `json:"top_k"`
	// Filter is the metadata filter to apply.
	Filter *map[string]interface{} `json:"filter,omitempty"`
	// Id is the unique ID of the vector to be used as a query vector.
	Id *string `json:"id,omitempty"`
	// Inputs is the query input to embed with the embedding model of a legacy integrated index,
	// e.g. {"text": "query text"}. Only supported on legacy integrated indexes.
	Inputs *map[string]interface{} `json:"inputs,omitempty"`
	// Vector is the [SearchRecordsVector] representation of the query.
	Vector *SearchRecordsVector `json:"vector,omitempty"`
	// MatchTerms are the [SearchMatchTerms] that must be present in the text of each search hit.
	MatchTerms *SearchMatchTerms `json:"match_terms,omitempty"`
}

// SearchMatchTerms represents the terms to match in the text of each search hit.
type SearchMatchTerms struct {
	// Strategy is the strategy for matching terms in the text. Currently, only "all" is supported,
	// which means all specified terms must be present. Defaults to "all" when nil.
	Strategy *string `json:"strategy,omitempty"`
	// Terms is a list of terms that must be present in the text of each search hit, based on Strategy.
	Terms *[]string `json:"terms,omitempty"`
}

// SearchRecordsRerank represents the parameters for reranking search results.
// See [reranking models] for the available models, their parameters, and supported rank fields.
//
// [reranking models]: https://docs.pinecone.io/guides/search/rerank-results#reranking-models
type SearchRecordsRerank struct {
	// Model is the name of the reranking model to use.
	Model string `json:"model"`
	// RankFields (Required) are the field(s) to consider for reranking. Must contain at least one
	// field. The number of fields supported is model-specific.
	RankFields []string `json:"rank_fields"`
	// Parameters are additional model-specific parameters.
	Parameters *map[string]interface{} `json:"parameters,omitempty"`
	// Query is the query to rerank documents against. If set, it overrides the query input
	// provided at the top level. Required when the search uses Vector or Id, since there is no
	// query text to rerank against.
	Query *string `json:"query,omitempty"`
	// TopN is the number of top results to return after reranking. Defaults to TopK.
	TopN *int32 `json:"top_n,omitempty"`
}

// Hit represents a record whose vector values are similar to the provided search query.
type Hit struct {
	// Id is the record ID of the search hit.
	Id string `json:"_id"`
	// Score is the similarity score of the returned record.
	Score float32 `json:"_score"`
	// Fields are the selected record fields associated with the search hit.
	Fields map[string]interface{} `json:"fields"`
}

// SearchRecordsResponse represents the response of [IndexConnection.SearchRecords] (legacy Records API).
type SearchRecordsResponse struct {
	// Result contains the [Hit] responses for the search.
	Result struct {
		// Hits are the matching records, ordered from most to least similar.
		Hits []Hit `json:"hits"`
	} `json:"result"`
	// Usage is the [SearchUsage] consumed by the search operation.
	Usage SearchUsage `json:"usage"`
	// Namespace is the namespace that served the search: the connection's namespace, or the
	// alias's target namespace when the connection names a namespace alias.
	Namespace string `json:"namespace"`
}

// SearchRecordsVector represents the vector data used in a search request.
type SearchRecordsVector struct {
	// SparseIndices are the sparse embedding indices.
	SparseIndices *[]int32 `json:"sparse_indices,omitempty"`
	// SparseValues are the sparse embedding values.
	SparseValues *[]float32 `json:"sparse_values,omitempty"`
	// Values are the dense vector values.
	Values *[]float32 `json:"values,omitempty"`
}

// SearchUsage represents the resource usage details of a search operation.
type SearchUsage struct {
	// ReadUnits is the number of read units consumed by the operation.
	ReadUnits int32 `json:"read_units"`
	// EmbedTotalTokens is the number of embedding tokens consumed by the operation.
	EmbedTotalTokens *int32 `json:"embed_total_tokens,omitempty"`
	// RerankUnits is the number of rerank units consumed by the operation.
	RerankUnits *int32 `json:"rerank_units,omitempty"`
	// EgressBytes is the billed egress for the response, in bytes, measured on the encoded
	// response payload.
	EgressBytes *int64 `json:"egress_bytes,omitempty"`
}

// ModelInfoList represents a list of [ModelInfo] objects describing the models hosted by Pinecone.
type ModelInfoList struct {
	// Models are the [ModelInfo] objects describing each model.
	Models *[]ModelInfo `json:"models,omitempty"`
}

// ModelInfo describes a model hosted by Pinecone, including its type, supported parameters, and other details.
type ModelInfo struct {
	// DefaultDimension is the default embedding model dimension (dense embedding models only).
	DefaultDimension *int32 `json:"default_dimension,omitempty"`
	// MaxBatchSize is the maximum batch size (number of sequences) supported by the model.
	MaxBatchSize *int32 `json:"max_batch_size,omitempty"`
	// MaxSequenceLength is the maximum tokens per sequence supported by the model.
	MaxSequenceLength *int32 `json:"max_sequence_length,omitempty"`
	// Modalities are the kinds of input the model accepts, such as "text", "image" or "pdf", in no
	// particular order. Text-only models, including every reranking model, list ["text"]. More values
	// may be added. Nil when the API doesn't report it, as before API version 2026-10.
	Modalities *[]string `json:"modalities,omitempty"`
	// Modality is the modality of the model, such as "text".
	//
	// Deprecated: Use Modalities. API version 2026-10 reports a list of modalities, and the SDK fills
	// Modality from it: "text" when Modalities contains "text", which is what earlier API versions
	// report for a model that also accepts other input; otherwise the only entry; otherwise nil.
	Modality *string `json:"modality,omitempty"`
	// Model is the name of the model.
	Model string `json:"model"`
	// ProviderName is the name of the provider of the model (e.g. "Pinecone", "NVIDIA").
	ProviderName *string `json:"provider_name,omitempty"`
	// ShortDescription is a summary of the model.
	ShortDescription string `json:"short_description"`
	// SupportedDimensions are the dimensions supported by the model (dense embedding models only).
	SupportedDimensions *[]int32 `json:"supported_dimensions,omitempty"`
	// SupportedMetrics are the distance metrics supported by the model for similarity search.
	SupportedMetrics *[]IndexMetric `json:"supported_metrics,omitempty"`
	// SupportedParameters are the parameters supported by the model, including value constraints.
	SupportedParameters *[]SupportedParameter `json:"supported_parameters,omitempty"`
	// SupportedOn are the APIs and index types the model works with:
	//   - "standalone_inference": the Inference API ([InferenceService.Embed], [InferenceService.Rerank]).
	//   - "integrated_index": a legacy integrated index created with [Client.CreateIndexForModel].
	//   - "document_index": an Embed or SparseEmbed field of a document index schema.
	//
	// Nil when the API doesn't report it.
	SupportedOn *[]string `json:"supported_on,omitempty"`
	// Type is the type of model (e.g. "embed" or "rerank").
	Type string `json:"type"`
	// VectorType is whether the embedding model produces "dense" or "sparse" embeddings.
	VectorType *string `json:"vector_type,omitempty"`
}

// SupportedParameter describes a parameter supported by the model, including parameter value constraints.
type SupportedParameter struct {
	// AllowedValues are the allowed parameter values when Type is "one_of". The API can send any
	// JSON value here; see [SupportedParameterValue] for how each is represented.
	AllowedValues *[]SupportedParameterValue `json:"allowed_values,omitempty"`
	// Default is the default value for the parameter when the parameter is optional. It's nil when
	// the API sends no default or null.
	Default *SupportedParameterValue `json:"default,omitempty"`
	// Max is the maximum allowed value (inclusive) when Type is "numeric_range".
	Max *float32 `json:"max,omitempty"`
	// Min is the minimum allowed value (inclusive) when Type is "numeric_range".
	Min *float32 `json:"min,omitempty"`
	// Parameter is the name of the parameter.
	Parameter string `json:"parameter"`
	// Required indicates whether the parameter is required.
	Required bool `json:"required"`
	// Type is the parameter type: "one_of", "numeric_range", or "any". For "one_of", AllowedValues
	// is set and the value must be one of them; "one_of" is only compatible with ValueType "string"
	// or "integer". For "numeric_range", Min and Max are set and the value must adhere to ValueType
	// and fall within [Min, Max]. For "any", any value adhering to ValueType is allowed.
	Type string `json:"type"`
	// ValueType is the type of value the parameter accepts: "string", "integer", or "boolean". The
	// API may add types, so don't assume this list is exhaustive.
	ValueType string `json:"value_type"`
}

// SupportedParameterValue is a tagged union type representing the value of a [SupportedParameter].
// At most one of StringValue, IntValue, FloatValue, and BoolValue is set, and none is set for a
// JSON null.
type SupportedParameterValue struct {
	// StringValue is set if the parameter accepts strings.
	StringValue *string
	// IntValue is set if the parameter accepts integers.
	IntValue *int32
	// FloatValue is set if the parameter accepts floating point numbers. It's also set, to the
	// nearest float32, for an integer outside the int32 range; RawValue then holds the exact value.
	FloatValue *float32
	// BoolValue is set if the parameter accepts true/false input.
	BoolValue *bool
	// RawValue holds the value's JSON text when no other field can hold it exactly: an array, an
	// object, an integer outside the int32 range, or a number outside the float32 range. It's nil
	// otherwise.
	RawValue json.RawMessage
}

// UnmarshalJSON decodes any JSON value into [SupportedParameterValue]. A string, boolean, or number
// sets the matching field, null sets no field, and an array or object is kept in RawValue.
func (spv *SupportedParameterValue) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	*spv = SupportedParameterValue{}
	if len(data) == 0 {
		return fmt.Errorf("unsupported type for SupportedParameterValue: empty input")
	}

	switch data[0] {
	case 'n':
		return nil
	case '"':
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		spv.StringValue = &s
		return nil
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(data, &b); err != nil {
			return err
		}
		spv.BoolValue = &b
		return nil
	case '[', '{':
		spv.RawValue = append(json.RawMessage(nil), data...)
		return nil
	}

	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("unsupported type for SupportedParameterValue: %s", data)
	}
	text := number.String()
	if !strings.ContainsAny(text, ".eE") {
		if i, err := strconv.ParseInt(text, 10, 32); err == nil {
			i32 := int32(i)
			spv.IntValue = &i32
			return nil
		}
		spv.RawValue = append(json.RawMessage(nil), data...)
	}
	f, err := strconv.ParseFloat(text, 32)
	if err != nil {
		spv.RawValue = append(json.RawMessage(nil), data...)
		return nil
	}
	f32 := float32(f)
	spv.FloatValue = &f32
	return nil
}

// MarshalJSON encodes the [SupportedParameterValue] as the plain JSON value it was decoded from:
// RawValue when set, otherwise the field that is set, or null when none is.
func (spv SupportedParameterValue) MarshalJSON() ([]byte, error) {
	switch {
	case spv.RawValue != nil:
		return spv.RawValue, nil
	case spv.StringValue != nil:
		return json.Marshal(*spv.StringValue)
	case spv.IntValue != nil:
		return json.Marshal(*spv.IntValue)
	case spv.FloatValue != nil:
		return json.Marshal(*spv.FloatValue)
	case spv.BoolValue != nil:
		return json.Marshal(*spv.BoolValue)
	default:
		return []byte("null"), nil
	}
}

// Backup describes the configuration and status of a Pinecone backup.
//
// The Dimension and Metric fields are derived from Schema for backward compatibility and are
// deprecated; see the field docs.
type Backup struct {
	// BackupId is the unique identifier of the backup.
	BackupId string `json:"backup_id"`
	// Cloud is the cloud provider where the backup is stored.
	Cloud string `json:"cloud"`
	// CreatedAt is the timestamp when the backup was created.
	CreatedAt *string `json:"created_at,omitempty"`
	// Description is an optional description providing context for the backup.
	Description *string `json:"description,omitempty"`
	// Name is an optional user-defined name for the backup.
	Name *string `json:"name,omitempty"`
	// NamespaceCount is the number of namespaces in the backup.
	NamespaceCount *int64 `json:"namespace_count,omitempty"`
	// RecordCount is the total number of records in the backup.
	RecordCount *int64 `json:"record_count,omitempty"`
	// Region is the cloud region where the backup is stored.
	Region string `json:"region"`
	// Schema is the typed [IndexSchema] of the source index, when reported.
	Schema *IndexSchema `json:"schema,omitempty"`
	// SizeBytes is the size of the backup in bytes.
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	// SourceIndexDeletedAt is the deletion timestamp of the source index, or nil while that index
	// is still active.
	SourceIndexDeletedAt *time.Time `json:"source_index_deleted_at,omitempty"`
	// SourceIndexId is the ID of the index from which the backup was taken.
	SourceIndexId string `json:"source_index_id"`
	// SourceIndexName is the name of the index from which the backup was taken.
	SourceIndexName string `json:"source_index_name"`
	// Status is the current status of the backup: "Initializing", "Ready", or "InitializationFailed".
	Status string `json:"status"`
	// Tags are the custom user [IndexTags] of the backup.
	Tags *IndexTags `json:"tags,omitempty"`

	// Dimension is the dimension of the source index's dense vectors: the Dimension of its
	// [DenseVectorField], or of the Embed config of a [StringField] with dense integrated embedding.
	//
	// Deprecated: Derived from Schema for backward compatibility. Use the [DenseVectorField] or the
	// [StringField] Embed config in Schema instead.
	Dimension *int32 `json:"dimension,omitempty"`
	// Metric is the distance metric of the source index's dense vectors: the Metric of its
	// [DenseVectorField], or of the Embed config of a [StringField] with dense integrated embedding.
	//
	// Deprecated: Derived from Schema for backward compatibility. Use the [DenseVectorField] or the
	// [StringField] Embed config in Schema instead.
	Metric *IndexMetric `json:"metric,omitempty"`
}

// BackupList contains a paginated list of backups.
type BackupList struct {
	// Data is the list of [Backup] records.
	Data []*Backup `json:"data"`
	// Pagination holds the token for fetching the next page of results. It is nil when there are
	// no more results; otherwise pass Pagination.Next as the next request's PaginationToken.
	Pagination *Pagination `json:"pagination,omitempty"`
	// IncompatibleData lists the backups on this page that this SDK's API version can't
	// describe, so they're left out of Data. Each counts toward Limit like a backup in Data, so a
	// page can hold fewer than Limit backups in Data while Pagination still points to more. It is
	// empty when every backup can be described.
	IncompatibleData []*IncompatibleBackup `json:"incompatible_data,omitempty"`
}

// IncompatibleBackup is a backup that exists in the project but uses features this SDK's API
// version can't represent, so [Client.ListBackups] reports it in [BackupList].IncompatibleData
// instead of Data. [Client.DescribeBackup] and [Client.CreateIndexFromBackup] refuse it with a
// [PineconeError] whose error code is FAILED_PRECONDITION and whose Reason is
// [ReasonResourceIncompatibleWithAPIVersion]; [Client.DeleteBackup] still works.
type IncompatibleBackup struct {
	// BackupId is the unique identifier of the backup.
	BackupId string `json:"backup_id"`
	// MinimumAPIVersion is the earliest generally available API version that can describe the backup,
	// such as "2027-04", in the form the X-Pinecone-Api-Version header uses. Every later generally
	// available API version can also describe it. It's nil when no generally available API version can
	// describe the backup yet; PreviewAPIVersion may still be set. Use the two version fields, not
	// Message, to act on the entry.
	MinimumAPIVersion *string `json:"minimum_api_version"`
	// PreviewAPIVersion is the earliest early-access API version that can describe the backup, such as
	// "2027-07.alpha", in the form the X-Pinecone-Api-Version header uses. It's nil when no
	// early-access API version can. It's set independently of MinimumAPIVersion, and both may be set.
	// When both are nil, no public API version can describe the backup yet.
	PreviewAPIVersion *string `json:"preview_api_version"`
	// Message explains in plain words why the backup can't be described and what to do. Its
	// wording may change.
	Message string `json:"message"`
}

// RestoreJob describes the status of a restore job.
type RestoreJob struct {
	// BackupId is the ID of the backup used for the restore.
	BackupId string `json:"backup_id"`
	// CompletedAt is the timestamp when the restore job finished; nil while the job is pending.
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	// CreatedAt is the timestamp when the restore job started.
	CreatedAt time.Time `json:"created_at"`
	// PercentComplete is 100 once the restore job has completed, and nil otherwise. Intermediate
	// progress is not reported; use Status to track the job.
	PercentComplete *float32 `json:"percent_complete,omitempty"`
	// RestoreJobId is the unique identifier of the restore job.
	RestoreJobId string `json:"restore_job_id"`
	// Status is the status of the restore job: "Pending", "Completed", "Failed", or "Cancelled".
	Status string `json:"status"`
	// TargetIndexId is the ID of the index into which data is being restored.
	TargetIndexId string `json:"target_index_id"`
	// TargetIndexName is the name of the index into which data is being restored.
	TargetIndexName string `json:"target_index_name"`
}

// RestoreJobList contains a paginated list of restore jobs.
type RestoreJobList struct {
	// Data is the list of [RestoreJob] records.
	Data []*RestoreJob `json:"data"`
	// Pagination holds the token for fetching the next page of results. It is nil when there are
	// no more results; otherwise pass Pagination.Next as the next request's PaginationToken.
	Pagination *Pagination `json:"pagination,omitempty"`
	// IncompatibleData lists the restore jobs on this page that this SDK's API version
	// can't describe, so they're left out of Data. Each counts toward Limit like a restore job in
	// Data, so a page can hold fewer than Limit restore jobs in Data while Pagination still points
	// to more. It is empty when every restore job can be described.
	IncompatibleData []*IncompatibleRestoreJob `json:"incompatible_data,omitempty"`
}

// IncompatibleRestoreJob is a restore job that uses features this SDK's API version can't
// represent, so [Client.ListRestoreJobs] reports it in [RestoreJobList].IncompatibleData
// instead of Data. [Client.DescribeRestoreJob] refuses it with a [PineconeError] whose error code
// is FAILED_PRECONDITION and whose Reason is [ReasonResourceIncompatibleWithAPIVersion].
type IncompatibleRestoreJob struct {
	// RestoreJobId is the unique identifier of the restore job.
	RestoreJobId string `json:"restore_job_id"`
	// MinimumAPIVersion is the earliest generally available API version that can describe the restore
	// job, such as "2027-04", in the form the X-Pinecone-Api-Version header uses. Every later
	// generally available API version can also describe it. It's nil when no generally available API
	// version can describe the restore job yet; PreviewAPIVersion may still be set. Use the two
	// version fields, not Message, to act on the entry.
	MinimumAPIVersion *string `json:"minimum_api_version"`
	// PreviewAPIVersion is the earliest early-access API version that can describe the restore job,
	// such as "2027-07.alpha", in the form the X-Pinecone-Api-Version header uses. It's nil when no
	// early-access API version can. It's set independently of MinimumAPIVersion, and both may be set.
	// When both are nil, no public API version can describe the restore job yet.
	PreviewAPIVersion *string `json:"preview_api_version"`
	// Message explains in plain words why the restore job can't be described and what to do. Its
	// wording may change.
	Message string `json:"message"`
}

// Project represents the details of a project.
type Project struct {
	// The name of the project.
	Name string `json:"name"`

	// The unique ID of the project.
	Id string `json:"id"`

	// The unique ID of the organization that the project belongs to.
	OrganizationId string `json:"organization_id"`

	// The date and time when the project was created.
	CreatedAt *time.Time `json:"created_at,omitempty"`

	// Whether to force encryption with a customer-managed encryption key (CMEK).
	ForceEncryptionWithCmek bool `json:"force_encryption_with_cmek"`

	// The maximum number of Pods that can be created in the project.
	MaxPods int `json:"max_pods"`
}

// Organization represents the details of an organization.
type Organization struct {
	// The name of the organization.
	Name string `json:"name"`

	// The unique ID of the organization.
	Id string `json:"id"`

	// The date and time when the organization was created.
	CreatedAt time.Time `json:"created_at"`

	// The current payment status of the organization.
	PaymentStatus string `json:"payment_status"`

	// The current plan the organization is on.
	Plan string `json:"plan"`

	// The support tier of the organization.
	SupportTier string `json:"support_tier"`
}

// APIKey represents the details of an API key without the secret.
type APIKey struct {
	// The name of the API key. Empty for some keys created before API keys had names.
	Name string `json:"name"`

	// The unique ID of the API key.
	Id string `json:"id"`

	// The ID of the project containing the API key.
	ProjectId string `json:"project_id"`

	// The roles assigned to the API key.
	Roles []string `json:"roles"`

	// The date and time when the API key was created, or nil when the API doesn't report it.
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// APIKeyWithSecret represents an API key together with its secret value. The secret is returned only
// when the key is created and cannot be retrieved later; store it securely and never log it.
type APIKeyWithSecret struct {
	// The details of an [APIKey], without the secret.
	Key APIKey `json:"key"`

	// The value to use as an API key. New keys will have the format `"pckey_<public-label>_<unique-key>"`.
	// The entire string should be used when authenticating.
	Value string `json:"value"`
}

// PrincipalType is the kind of principal that receives permissions from a [RoleBinding].
type PrincipalType string

const (
	// PrincipalTypeUser is a user who is a member of the organization.
	PrincipalTypeUser PrincipalType = "user"
	// PrincipalTypeServiceAccount is a service account.
	PrincipalTypeServiceAccount PrincipalType = "service_account"
	// PrincipalTypeAPIKey is a project API key.
	PrincipalTypeAPIKey PrincipalType = "api_key"
	// PrincipalTypeInvite is a pending invite; its bindings apply once the invite is accepted.
	PrincipalTypeInvite PrincipalType = "invite"
)

// ResourceType is the kind of resource scope a [RoleBinding] applies to.
type ResourceType string

const (
	// ResourceTypeOrganization scopes a binding to the organization.
	ResourceTypeOrganization ResourceType = "organization"
	// ResourceTypeProject scopes a binding to a single project.
	ResourceTypeProject ResourceType = "project"
)

// RoleBinding grants a role to a principal (a user, service account, API key,
// or invite) at an organization or project scope.
type RoleBinding struct {
	// The unique ID of the role binding.
	Id string `json:"id"`

	// The principal's ID. A UUID for all principal types.
	PrincipalId string `json:"principal_id"`

	// The kind of principal that receives permissions from the role binding.
	PrincipalType PrincipalType `json:"principal_type"`

	// The unique ID of the organization or project that the binding is scoped to.
	ResourceId string `json:"resource_id"`

	// The kind of resource scope the role binding applies to.
	ResourceType ResourceType `json:"resource_type"`

	// The role assigned to the principal at the resource scope.
	Role string `json:"role"`

	// The date and time when the role binding was created.
	CreatedAt time.Time `json:"created_at"`
}

// RoleBindingInput describes a role to grant to a principal when creating a
// resource such as an invite or service account. ResourceType selects the binding
// scope: for "organization" scope, omit ResourceId; for "project" scope, ResourceId
// is required and must be the project's ID.
type RoleBindingInput struct {
	// The kind of resource scope the role binding applies to.
	ResourceType ResourceType `json:"resource_type"`

	// The role to assign to the principal at the resource scope.
	// Expected "organization"-scoped values: "OrgOwner", "OrgManager", "OrgBillingAdmin", "OrgMember".
	// Expected "project"-scoped values: "ProjectOwner", "ProjectManager", "ProjectMember", "ProjectEditor", "ProjectViewer", "ControlPlaneEditor", "ControlPlaneViewer", "DataPlaneEditor", "DataPlaneViewer".
	Role string `json:"role"`

	// (Optional) The ID of the project the binding applies to. Required when
	// ResourceType is "project"; omit for "organization" scope.
	ResourceId *string `json:"resource_id,omitempty"`
}

// RoleBindingList contains a paginated list of role bindings.
type RoleBindingList struct {
	// Data is the list of [RoleBinding] records.
	Data []*RoleBinding `json:"data"`
	// Pagination holds the token for fetching the next page of results. It is nil when there are
	// no more results; otherwise pass Pagination.Next as the next request's PaginationToken.
	Pagination *Pagination `json:"pagination,omitempty"`
}

// ServiceAccount represents a service account. The OAuth client secret is not included;
// it is returned only once, at creation or secret rotation, as a [ServiceAccountWithSecret].
type ServiceAccount struct {
	// The unique ID of the service account. Use this as the principal ID when
	// creating or querying role bindings for the service account.
	Id string `json:"id"`

	// A short human-readable name, set by the caller at creation time.
	Name string `json:"name"`

	// The OAuth client ID used by the service account to obtain access tokens.
	ClientId string `json:"client_id"`

	// The date and time the service account was created.
	CreatedAt time.Time `json:"created_at"`

	// The date and time of the service account's most recent metadata update.
	UpdatedAt time.Time `json:"updated_at"`
}

// ServiceAccountWithSecret represents a service account together with a newly issued
// OAuth client secret. The secret is returned only once — at creation or secret
// rotation — and cannot be retrieved later. Treat ClientSecret as a credential: store
// it securely and never log it.
type ServiceAccountWithSecret struct {
	// The details of the service account, without the secret.
	ServiceAccount ServiceAccount `json:"service_account"`

	// The OAuth client secret. Returned exactly once. Store it securely and never log it.
	ClientSecret string `json:"client_secret"`
}

// ServiceAccountList contains a paginated list of service accounts.
type ServiceAccountList struct {
	// Data is the list of [ServiceAccount] records.
	Data []*ServiceAccount `json:"data"`
	// Pagination holds the token for fetching the next page of results. It is nil when there are
	// no more results; otherwise pass Pagination.Next as the next request's PaginationToken.
	Pagination *Pagination `json:"pagination,omitempty"`
}

// InviteStatus is the lifecycle status of an [Invite].
type InviteStatus string

const (
	// InviteStatusPending means the invite has not been accepted and has not expired.
	InviteStatusPending InviteStatus = "pending"
	// InviteStatusExpired means the invite expired without being accepted; it can be resent.
	InviteStatusExpired InviteStatus = "expired"
	// InviteStatusProcessed means the invite has been accepted.
	InviteStatusProcessed InviteStatus = "processed"
)

// Invite represents an invitation to join the organization.
type Invite struct {
	// The unique ID of the invite.
	Id string `json:"id"`

	// The email address the invite was sent to.
	Email string `json:"email"`

	// The lifecycle status of the invite. List endpoints return only "pending" and
	// "expired" invites; "processed" is returned only when fetching a single invite by ID.
	Status InviteStatus `json:"status"`

	// The date and time the invite was created.
	CreatedAt time.Time `json:"created_at"`

	// (Optional) When the invite expires if not accepted. The default TTL is 7 days,
	// and resending the invite extends it. Nil if the invite does not expire.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`

	// (Optional) The date and time the invite was accepted. Nil while the invite is
	// still pending or expired.
	ProcessedAt *time.Time `json:"processed_at,omitempty"`
}

// InviteList contains a paginated list of invites.
type InviteList struct {
	// Data is the list of [Invite] records.
	Data []*Invite `json:"data"`
	// Pagination holds the token for fetching the next page of results. It is nil when there are
	// no more results; otherwise pass Pagination.Next as the next request's PaginationToken.
	Pagination *Pagination `json:"pagination,omitempty"`
}

// User represents a user who is a member of the organization.
type User struct {
	// The unique ID of the user. Use this as the principal ID when creating or
	// querying role bindings for the user.
	Id string `json:"id"`

	// The user's email address.
	Email string `json:"email"`

	// (Optional) The user's display name. Nil if the user has not set one.
	Name *string `json:"name,omitempty"`

	// Accounts are the accounts the user can log in with: one with Type "sso" for each account on
	// the organization's SSO connection, and one with Type "personal" if the user has a personal
	// account. Nil when the organization has no SSO connection.
	Accounts *[]UserAccount `json:"accounts,omitempty"`
}

// UserAccount is an account a [User] can log in with.
type UserAccount struct {
	// Type is the kind of account: "personal" for any account not tied to an SSO connection, such as
	// email, Google or GitHub login, or "sso" for an account on the organization's SSO connection.
	Type string `json:"type"`

	// NameId is the SAML NameID the identity provider sends for this account. Set only when Type is
	// "sso".
	NameId *string `json:"name_id,omitempty"`
}

// UserList contains a paginated list of users.
type UserList struct {
	// Data is the list of [User] records.
	Data []*User `json:"data"`
	// Pagination holds the token for fetching the next page of results. It is nil when there are
	// no more results; otherwise pass Pagination.Next as the next request's PaginationToken.
	Pagination *Pagination `json:"pagination,omitempty"`
}

// MetadataSchema configures which metadata fields Pinecone's metadata index covers: when a schema is
// present, only the fields in Fields (each with Filterable true) are indexed. What happens when no
// schema is given depends on where it is used; see the field that takes it. Filterable false is not
// supported.
type MetadataSchema struct {
	// Fields maps each metadata field name to its [MetadataSchemaField] configuration. Each name
	// must be a valid metadata field name.
	Fields map[string]MetadataSchemaField `json:"fields"`
}

// MetadataSchemaField is the configuration of a single metadata field in a [MetadataSchema].
type MetadataSchemaField struct {
	// Filterable reports whether the field is indexed and can be used in filters. Only true is
	// supported.
	Filterable bool `json:"filterable,omitempty"`
}
