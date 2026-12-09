package pinecone

import (
	"bytes"
	"encoding/json"
	"fmt"

	db_control "github.com/pinecone-io/go-pinecone/v8/internal/gen/db_control"
)

// Reserved schema field names the vector operations address vector data by. A schema whose fields
// are exactly these names (and nothing else) creates a vector index used with the vector operations —
// the same index earlier API versions created from dimension/metric/vector_type.
const (
	reservedDenseFieldName  = "_values"
	reservedSparseFieldName = "_sparse_values"
)

// classicVectorSchema builds the schema equivalent of the legacy dimension/metric/vector_type
// index declaration, addressing the vector by the reserved field name for the given vector type.
func classicVectorSchema(vectorType string, dimension *int32, metric *IndexMetric) (db_control.CreateIndexSchema, error) {
	if vectorType == "sparse" {
		// A sparse field takes no dimension and no metric; both were implied by vector_type="sparse".
		return toDbCreateIndexSchema(IndexSchema{Fields: map[string]IndexSchemaField{
			reservedSparseFieldName: {SparseVector: &SparseVectorField{}},
		}})
	}

	if vectorType != "dense" {
		// A vector type this SDK doesn't know becomes the type of the reserved dense field, with the
		// dimension and metric the caller set, so the API decides whether it accepts it.
		field, err := rawSchemaField(struct {
			Type      string       `json:"type"`
			Dimension *int32       `json:"dimension,omitempty"`
			Metric    *IndexMetric `json:"metric,omitempty"`
		}{vectorType, dimension, metric})
		if err != nil {
			return db_control.CreateIndexSchema{}, err
		}
		return db_control.CreateIndexSchema{Fields: map[string]db_control.CreateIndexSchemaField{reservedDenseFieldName: field}}, nil
	}

	if dimension == nil {
		return db_control.CreateIndexSchema{}, fmt.Errorf("dimension is required for dense indexes")
	}
	return toDbCreateIndexSchema(IndexSchema{Fields: map[string]IndexSchemaField{
		reservedDenseFieldName: {DenseVector: &DenseVectorField{Dimension: *dimension, Metric: derefOrDefault(metric, IndexMetricCosine)}},
	}})
}

// rawSchemaField builds a CreateIndexSchemaField union value from the JSON encoding of value. Callers
// pass the public field types rather than the generated ones because the generated types send unset
// optional properties (e.g. description) as null instead of omitting them.
func rawSchemaField(value any) (db_control.CreateIndexSchemaField, error) {
	var field db_control.CreateIndexSchemaField
	raw, err := json.Marshal(value)
	if err != nil {
		return field, fmt.Errorf("failed to marshal schema field: %w", err)
	}
	if err := field.UnmarshalJSON(raw); err != nil {
		return field, fmt.Errorf("failed to build schema field: %w", err)
	}
	return field, nil
}

// toDbCreateIndexSchema converts a public IndexSchema into the generated create-request schema.
// Only dense_vector, sparse_vector, and string fields with full-text search or integrated embedding
// may be declared at creation time; other field types are rejected before any request is sent.
func toDbCreateIndexSchema(schema IndexSchema) (db_control.CreateIndexSchema, error) {
	fields := make(map[string]db_control.CreateIndexSchemaField, len(schema.Fields))
	for name, field := range schema.Fields {
		set := countSet(field.DenseVector != nil, field.SparseVector != nil, field.SemanticText != nil,
			field.String != nil, field.StringList != nil, field.Boolean != nil, field.Float != nil,
			field.Integer != nil, field.LegacyMetadata != nil)
		if set != 1 {
			return db_control.CreateIndexSchema{}, fmt.Errorf("field %q: exactly one field type must be set on IndexSchemaField", name)
		}

		var wire any
		switch {
		case field.DenseVector != nil:
			wire = struct {
				Type string `json:"type"`
				*DenseVectorField
			}{"dense_vector", field.DenseVector}
		case field.SparseVector != nil:
			wire = struct {
				Type string `json:"type"`
				*SparseVectorField
			}{"sparse_vector", field.SparseVector}
		case field.String != nil:
			if field.String.FullTextSearch == nil && field.String.Embed == nil && field.String.SparseEmbed == nil {
				return db_control.CreateIndexSchema{}, fmt.Errorf("field %q: a StringField can only be declared with at least one of FullTextSearch, Embed, or SparseEmbed set; other metadata fields are indexed automatically when you upsert data", name)
			}
			str := *field.String
			str.Filterable = nil // Filterable is only reported in responses.
			wire = struct {
				Type string `json:"type"`
				*StringField
			}{"string", &str}
		case field.SemanticText != nil:
			return db_control.CreateIndexSchema{}, fmt.Errorf("field %q: SemanticText fields can't be declared with CreateIndex; declare a StringField with Embed or SparseEmbed to use integrated embedding", name)
		default:
			return db_control.CreateIndexSchema{}, fmt.Errorf("field %q: metadata fields don't need to be declared; they are indexed automatically when you upsert data", name)
		}

		dbField, err := rawSchemaField(wire)
		if err != nil {
			return db_control.CreateIndexSchema{}, err
		}
		fields[name] = dbField
	}
	return db_control.CreateIndexSchema{Fields: fields}, nil
}

// toDbDeploymentRequest converts a public IndexDeployment into the generated create-request
// deployment union. Managed and BYOC are the only deployment types the create request
// accepts; the backend rejects pod creation on this API version.
func toDbDeploymentRequest(deployment *IndexDeployment) (*db_control.IndexDeploymentRequest, error) {
	if deployment == nil {
		return nil, nil
	}

	if deployment.Unknown != nil {
		return nil, fmt.Errorf("IndexDeployment.Unknown is only reported on responses; set Managed or Byoc instead")
	}
	if countSet(deployment.Managed != nil, deployment.Pod != nil, deployment.Byoc != nil) != 1 {
		return nil, fmt.Errorf("exactly one of Managed, Pod, or Byoc must be set on IndexDeployment")
	}

	var request db_control.IndexDeploymentRequest
	switch {
	case deployment.Managed != nil:
		err := request.FromManagedDeployment(db_control.ManagedDeployment{
			DeploymentType: "managed",
			Cloud:          string(deployment.Managed.Cloud),
			Region:         deployment.Managed.Region,
		})
		if err != nil {
			return nil, err
		}
	case deployment.Byoc != nil:
		err := request.FromByocDeployment(db_control.ByocDeployment{
			DeploymentType: "byoc",
			Environment:    deployment.Byoc.Environment,
		})
		if err != nil {
			return nil, err
		}
	case deployment.Pod != nil:
		return nil, fmt.Errorf("creating pod-based indexes is not supported by Pinecone API versions 2026-07 and later; use a Managed or Byoc deployment instead. Existing pod-based indexes can still be used and scaled") // api-version-literal: ok (the version that removed this)
	}
	return &request, nil
}

// toDbRestoreDeploymentRequest converts a public IndexDeployment into the generated create-from-backup
// deployment union. It accepts the same managed and BYOC variants as toDbDeploymentRequest, so it
// reuses that conversion and copies the encoded union across.
func toDbRestoreDeploymentRequest(deployment *IndexDeployment) (*db_control.RestoreDeploymentRequest, error) {
	request, err := toDbDeploymentRequest(deployment)
	if err != nil || request == nil {
		return nil, err
	}
	encoded, err := request.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var restore db_control.RestoreDeploymentRequest
	if err := restore.UnmarshalJSON(encoded); err != nil {
		return nil, err
	}
	return &restore, nil
}

// schemaFieldTargets maps each schema field type this SDK knows to a function that sets the matching
// pointer on an IndexSchemaField and returns it as the decode target. The empty type is a legacy
// metadata field, which carries only "filterable" and no "type".
var schemaFieldTargets = map[string]func(*IndexSchemaField) any{
	"dense_vector":  func(f *IndexSchemaField) any { f.DenseVector = &DenseVectorField{}; return f.DenseVector },
	"sparse_vector": func(f *IndexSchemaField) any { f.SparseVector = &SparseVectorField{}; return f.SparseVector },
	"semantic_text": func(f *IndexSchemaField) any { f.SemanticText = &SemanticTextField{}; return f.SemanticText },
	"string":        func(f *IndexSchemaField) any { f.String = &StringField{}; return f.String },
	"string_list":   func(f *IndexSchemaField) any { f.StringList = &StringListField{}; return f.StringList },
	"boolean":       func(f *IndexSchemaField) any { f.Boolean = &BooleanField{}; return f.Boolean },
	"float":         func(f *IndexSchemaField) any { f.Float = &FloatField{}; return f.Float },
	"integer":       func(f *IndexSchemaField) any { f.Integer = &IntegerField{}; return f.Integer },
	"":              func(f *IndexSchemaField) any { f.LegacyMetadata = &LegacyMetadataField{}; return f.LegacyMetadata },
}

// knownDeploymentTypes are the deployment types toIndexDeployment converts.
var knownDeploymentTypes = map[string]bool{"managed": true, "pod": true, "byoc": true}

// toIndexSchema converts the generated response schema into the public IndexSchema. Each field is
// re-encoded and decoded straight into the matching public type, whose JSON tags mirror the wire
// names. Fields with an unknown type are skipped rather than failing the whole response, so the SDK
// keeps working when the API introduces new field types. The API reports the dimension of a
// semantic_text field whose model produces sparse vectors as 0 (or null on some older indexes); both
// become a nil Dimension.
func toIndexSchema(schema *db_control.IndexSchema) *IndexSchema {
	if schema == nil {
		return nil
	}

	fields := make(map[string]IndexSchemaField, len(schema.Fields))
	for name, field := range schema.Fields {
		newTarget, ok := schemaFieldTargets[derefOrDefault(field.Type, "")]
		if !ok {
			continue
		}
		raw, err := json.Marshal(field)
		if err != nil {
			continue
		}

		var publicField IndexSchemaField
		if err := json.Unmarshal(raw, newTarget(&publicField)); err != nil {
			continue
		}
		if semantic := publicField.SemanticText; semantic != nil && semantic.Dimension != nil && *semantic.Dimension == 0 {
			semantic.Dimension = nil
		}
		fields[name] = publicField
	}
	return &IndexSchema{Fields: fields}
}

// indexModel decodes a generated IndexModel after dropping the parts of an open object the
// generated struct can't hold; see dropUnknownSchemaFields and reduceUnknownDeployment. It records
// what was dropped so toIndex can report it instead of losing it.
type indexModel struct {
	db_control.IndexModel
	// skippedDenseField reports that the dropped schema fields include one named "_values", the
	// index's dense vector field.
	skippedDenseField bool
	// rawDeployment and rawReadCapacity are the deployment and read capacity exactly as the API sent
	// them, kept for the types and modes this SDK doesn't know.
	rawDeployment   json.RawMessage
	rawReadCapacity json.RawMessage
}

// UnmarshalJSON implements json.Unmarshaler.
func (m *indexModel) UnmarshalJSON(data []byte) error {
	m.skippedDenseField, m.rawDeployment, m.rawReadCapacity = false, nil, nil
	data = rewriteObjectKeys(data, map[string]func(json.RawMessage) json.RawMessage{
		"schema": func(schema json.RawMessage) json.RawMessage {
			return dropUnknownSchemaFieldsReporting(schema, func(name string) {
				if name == reservedDenseFieldName {
					m.skippedDenseField = true
				}
			})
		},
		"deployment": func(deployment json.RawMessage) json.RawMessage {
			m.rawDeployment = append(json.RawMessage(nil), deployment...)
			return reduceUnknownDeployment(deployment)
		},
		"read_capacity": func(readCapacity json.RawMessage) json.RawMessage {
			m.rawReadCapacity = append(json.RawMessage(nil), readCapacity...)
			return readCapacity
		},
	})
	return json.Unmarshal(data, &m.IndexModel)
}

// backupModel decodes a generated BackupModel after dropping schema fields the generated struct
// can't hold; see dropUnknownSchemaFields.
type backupModel struct {
	db_control.BackupModel
}

// UnmarshalJSON implements json.Unmarshaler.
func (m *backupModel) UnmarshalJSON(data []byte) error {
	data = rewriteObjectKeys(data, map[string]func(json.RawMessage) json.RawMessage{
		"schema": dropUnknownSchemaFields,
	})
	return json.Unmarshal(data, &m.BackupModel)
}

// rewriteObjectKeys applies a rewrite to each listed key of a JSON object and returns the re-encoded
// object. Anything that isn't a JSON object, or has none of the keys, is returned unchanged for the
// generated decode to accept or reject.
func rewriteObjectKeys(data []byte, rewrites map[string]func(json.RawMessage) json.RawMessage) []byte {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return data
	}
	changed := false
	for key, rewrite := range rewrites {
		if value, ok := object[key]; ok {
			object[key] = rewrite(value)
			changed = true
		}
	}
	if !changed {
		return data
	}
	rewritten, err := json.Marshal(object)
	if err != nil {
		return data
	}
	return rewritten
}

// dropUnknownSchemaFields removes the schema fields whose "type" this SDK doesn't know, including a
// "type" that isn't a string. The generated IndexSchemaField holds every type's properties in one
// struct with fixed Go types, so a new field type that reuses a property name with another JSON
// shape would otherwise fail the whole response before toIndexSchema could skip it.
func dropUnknownSchemaFields(schema json.RawMessage) json.RawMessage {
	return dropUnknownSchemaFieldsReporting(schema, nil)
}

// dropUnknownSchemaFieldsReporting is dropUnknownSchemaFields, calling onDrop, when it's not nil,
// with the name of each field it drops.
func dropUnknownSchemaFieldsReporting(schema json.RawMessage, onDrop func(name string)) json.RawMessage {
	return rewriteObjectKeys(schema, map[string]func(json.RawMessage) json.RawMessage{
		"fields": func(raw json.RawMessage) json.RawMessage {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
				return raw
			}
			for name, field := range fields {
				var props map[string]json.RawMessage
				if err := json.Unmarshal(field, &props); err != nil || props == nil {
					continue
				}
				var fieldType string
				known := true
				if typeValue, ok := props["type"]; ok {
					known = json.Unmarshal(typeValue, &fieldType) == nil
				}
				if _, ok := schemaFieldTargets[fieldType]; !known || !ok {
					delete(fields, name)
					if onDrop != nil {
						onDrop(name)
					}
				}
			}
			rewritten, err := json.Marshal(fields)
			if err != nil {
				return raw
			}
			return rewritten
		},
	})
}

// reduceUnknownDeployment reduces a deployment whose "deployment_type" this SDK doesn't know to that
// type alone, for the same reason as dropUnknownSchemaFields. A "deployment_type" that isn't a string
// becomes empty. toIndexDeployment reports the type with the raw deployment.
func reduceUnknownDeployment(deployment json.RawMessage) json.RawMessage {
	var props map[string]json.RawMessage
	if err := json.Unmarshal(deployment, &props); err != nil || props == nil {
		return deployment
	}
	var deploymentType string
	if err := json.Unmarshal(props["deployment_type"], &deploymentType); err == nil && knownDeploymentTypes[deploymentType] {
		return deployment
	}
	reduced, err := json.Marshal(map[string]string{"deployment_type": deploymentType})
	if err != nil {
		return json.RawMessage(`{"deployment_type": ""}`)
	}
	return reduced
}

// toIndexDeployment converts the generated response deployment into the public IndexDeployment. A
// deployment of an unknown type is reported as an [UnknownDeployment] carrying raw, the deployment as
// the API sent it, rather than failing the whole response, matching how toIndexSchema treats fields
// it can't read.
func toIndexDeployment(deployment db_control.IndexDeployment, raw json.RawMessage) *IndexDeployment {
	switch deployment.DeploymentType {
	case "managed":
		return &IndexDeployment{Managed: &ManagedDeployment{
			Cloud:       Cloud(derefOrDefault(deployment.Cloud, "")),
			Region:      derefOrDefault(deployment.Region, ""),
			Environment: deployment.Environment,
		}}
	case "pod":
		return &IndexDeployment{Pod: &PodDeployment{
			Environment: derefOrDefault(deployment.Environment, ""),
			PodType:     derefOrDefault(deployment.PodType, ""),
			Replicas:    deployment.Replicas,
			Shards:      deployment.Shards,
		}}
	case "byoc":
		return &IndexDeployment{Byoc: &ByocDeployment{Environment: derefOrDefault(deployment.Environment, "")}}
	default:
		if isAbsentJSON(raw) {
			return nil
		}
		return &IndexDeployment{Unknown: &UnknownDeployment{DeploymentType: deployment.DeploymentType, Raw: raw}}
	}
}

// isAbsentJSON reports whether raw holds no JSON value or a JSON null.
func isAbsentJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// denseSlot is the dimension and metric of an index's dense vector slot.
type denseSlot struct {
	dimension *int32
	metric    *IndexMetric
}

// denseSlotOf returns the dense slot a field occupies: a dense vector field, or a string field with
// dense integrated embedding (Embed). It returns nil for any other field.
func denseSlotOf(field IndexSchemaField) *denseSlot {
	switch {
	case field.DenseVector != nil:
		dimension, metric := field.DenseVector.Dimension, field.DenseVector.Metric
		return &denseSlot{dimension: &dimension, metric: &metric}
	case field.String != nil && field.String.Embed != nil:
		slot := &denseSlot{}
		if field.String.Embed.Dimension != nil {
			dimension := *field.String.Embed.Dimension
			slot.dimension = &dimension
		}
		if field.String.Embed.Metric != nil {
			metric := *field.String.Embed.Metric
			slot.metric = &metric
		}
		return slot
	default:
		return nil
	}
}

// denseSlotForCompat picks the dense slot the deprecated Dimension/Metric/VectorType accessors
// resolve to: the reserved "_values" field when present, otherwise the sole field occupying the
// dense slot. found reports whether any field occupies the dense slot, even when slot is nil because
// several do.
func denseSlotForCompat(schema *IndexSchema) (slot *denseSlot, found bool) {
	if schema == nil {
		return nil, false
	}
	if field, ok := schema.Fields[reservedDenseFieldName]; ok && field.DenseVector != nil {
		return denseSlotOf(field), true
	}
	for _, field := range schema.Fields {
		if candidate := denseSlotOf(field); candidate != nil {
			if found {
				return nil, true // ambiguous: more than one dense field, no single compat answer
			}
			slot, found = candidate, true
		}
	}
	return slot, found
}

// semanticTextFieldForCompat returns the name and config of the schema's semantic_text field, if any.
// Only a legacy integrated index has one: CreateIndexForModel creates it from a single field_map entry.
func semanticTextFieldForCompat(schema *IndexSchema) (string, *SemanticTextField) {
	if schema == nil {
		return "", nil
	}
	for name, field := range schema.Fields {
		if field.SemanticText != nil {
			return name, field.SemanticText
		}
	}
	return "", nil
}

// hasSparseSlot reports whether any field occupies the sparse slot: a sparse vector field, or a
// string field with sparse integrated embedding (SparseEmbed).
func hasSparseSlot(schema *IndexSchema) bool {
	if schema == nil {
		return false
	}
	for _, field := range schema.Fields {
		if field.SparseVector != nil || (field.String != nil && field.String.SparseEmbed != nil) {
			return true
		}
	}
	return false
}

// applyIndexCompatFields populates the deprecated computed fields (Metric, VectorType, Dimension,
// Spec, Embed) on an Index from its Schema and Deployment.
//
// Vector-type resolution: an index has one dense slot (a dense vector field, or a string field with
// Embed) and one sparse slot (a sparse vector field, or a string field with SparseEmbed). Indexes
// that store dense vectors always report both "_values" and "_sparse_values" regardless of how they
// were created, so the dense slot wins over the sparse one. A schema with only a sparse slot
// resolves to "sparse" with the implied "dotproduct" metric. A full-text-search index with no vector
// field, or a schema with several dense fields, leaves all three unset. So does skippedDenseField,
// which reports that the response had a "_values" field of a type this SDK doesn't know, when no
// known field holds the dense slot: the remaining fields can't say whether the index stores dense
// vectors. Unknown-type fields under other names are ignored.
func applyIndexCompatFields(index *Index, skippedDenseField bool) {
	semanticName, semantic := semanticTextFieldForCompat(index.Schema)
	if semantic != nil {
		index.Embed = &IndexEmbed{
			Model:           semantic.Model,
			Dimension:       semantic.Dimension,
			Metric:          semantic.Metric,
			FieldMap:        &map[string]interface{}{"text": semanticName},
			ReadParameters:  semantic.ReadParameters,
			WriteParameters: semantic.WriteParameters,
		}
	}

	dense, hasDense := denseSlotForCompat(index.Schema)
	if dense != nil {
		index.VectorType = "dense"
		index.Dimension = dense.dimension
		if dense.metric != nil {
			index.Metric = *dense.metric
		}
	} else if hasDense || skippedDenseField {
		// Several dense fields, or a dense field this SDK can't read: no single answer.
	} else if hasSparseSlot(index.Schema) {
		index.VectorType = "sparse"
		index.Metric = IndexMetricDotproduct
	} else if semantic != nil {
		index.Dimension = semantic.Dimension
		if semantic.Metric != nil {
			index.Metric = *semantic.Metric
		}
		if semantic.Dimension != nil {
			index.VectorType = "dense"
		} else {
			index.VectorType = "sparse"
		}
	}

	if index.Deployment != nil && index.Deployment.Unknown == nil {
		spec := &IndexSpec{}
		switch {
		case index.Deployment.Managed != nil:
			spec.Serverless = &ServerlessSpec{
				Cloud:            index.Deployment.Managed.Cloud,
				Region:           index.Deployment.Managed.Region,
				SourceCollection: index.SourceCollection,
				ReadCapacity:     index.ReadCapacity,
			}
		case index.Deployment.Pod != nil:
			replicas := derefOrDefault(index.Deployment.Pod.Replicas, 1)
			shards := derefOrDefault(index.Deployment.Pod.Shards, 1)
			spec.Pod = &PodSpec{
				Environment:      index.Deployment.Pod.Environment,
				PodType:          index.Deployment.Pod.PodType,
				PodCount:         int(replicas * shards),
				Replicas:         replicas,
				ShardCount:       shards,
				SourceCollection: index.SourceCollection,
			}
		case index.Deployment.Byoc != nil:
			spec.BYOC = &BYOCSpec{
				Environment:  index.Deployment.Byoc.Environment,
				ReadCapacity: index.ReadCapacity,
			}
		}
		index.Spec = spec
	}
}

func countSet(values ...bool) int {
	count := 0
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}
