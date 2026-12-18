package pinecone

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/status"
)

// PineconeError is the error returned when a Pinecone REST API request (control plane, admin,
// inference, or REST data plane) receives a non-success HTTP response. It is returned as a
// *PineconeError; use errors.As to read Code, ErrorCode and Reason.
//
// Data-plane calls made over gRPC (vector upsert, query, fetch, update, delete, stats, and namespace
// operations) return gRPC status errors instead; inspect them with status.Code(err) from
// google.golang.org/grpc/status. [ErrorInfoFrom] reads the reason from either kind of error.
// Network and response-decoding failures are returned as plain errors.
type PineconeError struct {
	// Code is the HTTP status code of the response.
	Code int
	// ErrorCode is the API's error code from the response body, such as "ABORTED" when a read
	// capacity change is still in progress, or "ALREADY_EXISTS". It's empty when the body isn't
	// an API error response. Branch on it rather than on the message text. Bulk import errors
	// carry a numeric gRPC status code, which ErrorCode holds by its canonical name, such as
	// "NOT_FOUND" for code 5; a code the SDK doesn't recognize is "UNKNOWN".
	ErrorCode string
	// Reason is the exact cause of the error, such as "TOO_MANY_DOCUMENTS", when the API names one.
	// Only some errors set it, and only on API version 2026-10 and later. Each reason belongs to one
	// ErrorCode. For a body in the google.rpc.Status shape, such as a bulk import error, it's the
	// reason of the first google.rpc.ErrorInfo in the body's details. New reasons may be added:
	// treat a value you don't recognize as if Reason were empty, and act on ErrorCode.
	Reason string
	// Message is the error message from the response body, prefixed with the operation that
	// failed. When the body isn't JSON, such as the plain-text body the API sends for a request it
	// can't read or an HTML error page from a proxy, Message holds an excerpt of the body: runs of
	// whitespace become single spaces, and when the collapsed text is longer than 512 bytes it is
	// cut at 512 bytes on a UTF-8 boundary and ends with "…". ErrorCode and Reason are then empty,
	// and Msg holds the full body.
	// When the body has no message, such as an empty body or JSON that isn't an API error response,
	// Message is the operation followed by the HTTP status, such as
	// "failed to list indexes: 503 Service Unavailable". A message that isn't a JSON string is kept
	// as its JSON text.
	Message string
	// Msg holds a JSON-encoded summary of the response: the status code, the raw body, and the
	// error code, reason, message, and details decoded from the body when available. Details is
	// JSON: an object for an API error response, left out when the body's details aren't an
	// object, or the list of details of a google.rpc.Status body, such as a bulk import error.
	Msg error

	// details is a pointer so that PineconeError stays comparable with ==.
	details *map[string]any
}

// ReasonResourceIncompatibleWithAPIVersion is the [PineconeError.Reason] the API sets, with the
// error code FAILED_PRECONDITION and HTTP status 412, when a call names an index, collection,
// backup, or restore job that uses features this SDK's API version can't represent. Retrying with
// the same API version fails.
//
// [PineconeError.Details], when the API sends details, holds "api_version", the API version of the
// request, and the string keys "minimum_api_version" and "preview_api_version", which mean the same
// as MinimumAPIVersion and PreviewAPIVersion on [IncompatibleIndex]. A version key is left out when
// there's no such version; when both are left out, no public API version can act on the resource
// yet. The resource's entry in [Client.ListIncompatibleIndexes],
// [Client.ListIncompatibleCollections], [BackupList].IncompatibleData, or
// [RestoreJobList].IncompatibleData carries the same versions. [PineconeError.TypedDetails]
// reads the details keys as typed fields.
const ReasonResourceIncompatibleWithAPIVersion = "RESOURCE_INCOMPATIBLE_WITH_API_VERSION"

// Reasons the 2026-10 API documents for [PineconeError.Reason]. New reasons may be added: treat a
// value you don't recognize as if Reason were empty, and act on ErrorCode.
const (
	// ReasonTooManyDocuments is the Reason, with the error code INVALID_ARGUMENT, when a documents
	// request has more documents than the operation takes. [ErrorDetails].LimitDocuments and
	// ActualDocuments give the limit and the count sent.
	ReasonTooManyDocuments = "TOO_MANY_DOCUMENTS"
	// ReasonRateLimitExceeded is the Reason, with the error code RESOURCE_EXHAUSTED, when a
	// per-second or per-minute limit was hit. The same request can succeed after backing off. Today
	// embedding limits set it, with [ErrorDetails].Field and Model.
	ReasonRateLimitExceeded = "RATE_LIMIT_EXCEEDED"
	// ReasonMonthlyLimitExceeded is the Reason, with the error code RESOURCE_EXHAUSTED, when a limit
	// for the current month was hit. Retrying fails until the limit resets or the plan changes. Today
	// embedding limits set it, with [ErrorDetails].Field and Model.
	ReasonMonthlyLimitExceeded = "MONTHLY_LIMIT_EXCEEDED"
)

// Reasons the 2026-10 API documents for control plane requests, such as creating or configuring an
// index. New reasons may be added: treat a value you don't recognize as if Reason were empty, and
// act on ErrorCode.
const (
	// ReasonFieldRequired is the Reason, with the error code INVALID_ARGUMENT, when a required
	// request field or block is missing or null. [ErrorDetails].FieldPath names the first one
	// missing; the message names them all.
	ReasonFieldRequired = "FIELD_REQUIRED"
	// ReasonInvalidFieldType is the Reason, with the error code INVALID_ARGUMENT, when a request
	// field holds the wrong JSON type. [ErrorDetails].FieldPath, ExpectedType, and ActualType
	// describe it.
	ReasonInvalidFieldType = "INVALID_FIELD_TYPE"
	// ReasonFieldValueOutOfRange is the Reason, with the error code INVALID_ARGUMENT, when a request
	// field holds a value outside its allowed range. [ErrorDetails].FieldPath and ActualValue
	// describe it, with Minimum, Maximum, or both.
	ReasonFieldValueOutOfRange = "FIELD_VALUE_OUT_OF_RANGE"
	// ReasonFieldValuesConflict is the Reason, with the error code INVALID_ARGUMENT, when two request
	// fields are each valid but not together, such as a MaxReplicas that isn't greater than
	// MinReplicas. [ErrorDetails].FieldPath, RelatedFieldPath, and Relation describe it, with
	// ActualValue and RelatedValue where the fields have values.
	ReasonFieldValuesConflict = "FIELD_VALUES_CONFLICT"
	// ReasonAllocationQuotaExceeded is the Reason, with the error code RESOURCE_EXHAUSTED and HTTP
	// status 403, when a request would take a capacity allocation, such as dedicated read nodes,
	// over its quota. Retrying the same request fails until it asks for less, other usage is
	// released, or the quota is raised. [ErrorDetails].Quota, Limit, Requested, and Index describe
	// it.
	ReasonAllocationQuotaExceeded = "ALLOCATION_QUOTA_EXCEEDED"
	// ReasonFeatureNotEnabled is the Reason, with the error code FORBIDDEN, when the organization
	// isn't entitled to a feature the request uses. Retrying the same request fails; send one that
	// doesn't use the feature, or contact support to enable it. [ErrorDetails].Feature names it.
	ReasonFeatureNotEnabled = "FEATURE_NOT_ENABLED"
)

// Reasons the 2026-10 API documents for namespace aliases, read with [ErrorInfoFrom]. New reasons
// may be added: treat a value you don't recognize as if there were no reason, and act on the gRPC
// status code.
const (
	// ReasonAliasAlreadyExists is the reason, with codes.AlreadyExists, when
	// [NamespaceAliasService.Create] names an alias that already exists. [ErrorInfo].Metadata
	// "target_namespace" names its current target.
	ReasonAliasAlreadyExists = "ALIAS_ALREADY_EXISTS"
	// ReasonNameInUseByNamespace is the reason, with codes.AlreadyExists, when
	// [NamespaceAliasService.Create] names an alias with the name of an existing namespace.
	ReasonNameInUseByNamespace = "NAME_IN_USE_BY_NAMESPACE"
	// ReasonAliasNameInvalid is the reason, with codes.InvalidArgument, when an alias name breaks the
	// naming rules on [CreateNamespaceAliasParams].Name.
	ReasonAliasNameInvalid = "ALIAS_NAME_INVALID"
	// ReasonTargetNamespaceRequired is the reason, with codes.InvalidArgument, when a create or update
	// of an alias has an empty TargetNamespace.
	ReasonTargetNamespaceRequired = "TARGET_NAMESPACE_REQUIRED"
	// ReasonTargetNamespaceNotFound is the reason, with codes.FailedPrecondition, when a create or
	// update of an alias names a target namespace that doesn't exist.
	ReasonTargetNamespaceNotFound = "TARGET_NAMESPACE_NOT_FOUND"
	// ReasonTargetNamespaceNotActive is the reason, with codes.FailedPrecondition, when a create or
	// update of an alias names a target namespace that isn't active yet. The same request succeeds
	// once it is.
	ReasonTargetNamespaceNotActive = "TARGET_NAMESPACE_NOT_ACTIVE"
	// ReasonTargetIsAlias is the reason, with codes.FailedPrecondition, when a create or update of an
	// alias names another alias as its target.
	ReasonTargetIsAlias = "TARGET_IS_ALIAS"
	// ReasonAliasesPerIndexExceeded is the reason, with codes.FailedPrecondition, when
	// [NamespaceAliasService.Create] would take the index over its alias limit.
	ReasonAliasesPerIndexExceeded = "ALIASES_PER_INDEX_EXCEEDED"
	// ReasonWriteToAlias is the reason, with codes.FailedPrecondition, when a vector update or delete
	// names an alias.
	ReasonWriteToAlias = "WRITE_TO_ALIAS"
	// ReasonNameInUseByAlias is the reason, with codes.AlreadyExists, when
	// [IndexConnection.CreateNamespace], or a vector upsert that would create a namespace, uses the
	// name of an alias.
	ReasonNameInUseByAlias = "NAME_IN_USE_BY_ALIAS"
	// ReasonNamespaceOperationOnAlias is the reason, with codes.FailedPrecondition, when
	// [IndexConnection.DescribeNamespace] or [IndexConnection.DeleteNamespace] names an alias. Use
	// [NamespaceAliasService.Describe] or [NamespaceAliasService.Delete].
	ReasonNamespaceOperationOnAlias = "NAMESPACE_OPERATION_ON_ALIAS"
	// ReasonNamespaceTargetedByAlias is the reason, with codes.FailedPrecondition, when
	// [IndexConnection.DeleteNamespace] names a namespace that an alias resolves to.
	ReasonNamespaceTargetedByAlias = "NAMESPACE_TARGETED_BY_ALIAS"
)

// ErrorInfo is the reason an API error names, and the facts that go with it. [ErrorInfoFrom]
// returns it for an error from any SDK method, whichever transport the method uses.
type ErrorInfo struct {
	// Reason is the exact cause of the error, such as [ReasonAliasAlreadyExists]. New reasons may be
	// added: treat a value you don't recognize as if there were no reason.
	Reason string
	// Metadata holds the facts the reason documents, such as "target_namespace" for
	// [ReasonAliasAlreadyExists], or is nil when there are none. Ignore keys you don't recognize.
	Metadata map[string]string
}

// ErrorInfoFrom returns the reason and metadata of an API error, or false when err names no
// reason. It reads a gRPC status error, from the first google.rpc.ErrorInfo in its details, or a
// [PineconeError], from its Reason and [PineconeError.Details]; non-string detail values are given
// as JSON text. It looks through wrapped errors.
//
// Example:
//
//	err := idxConnection.DeleteNamespace(ctx, "catalog-v1")
//	if info, ok := pinecone.ErrorInfoFrom(err); ok && info.Reason == pinecone.ReasonNamespaceTargetedByAlias {
//		fmt.Println("repoint or delete the aliases that point to this namespace first")
//	}
func ErrorInfoFrom(err error) (*ErrorInfo, bool) {
	if err == nil {
		return nil, false
	}
	var pcErr *PineconeError
	if errors.As(err, &pcErr) {
		if pcErr.Reason == "" {
			return nil, false
		}
		return &ErrorInfo{Reason: pcErr.Reason, Metadata: stringMetadata(pcErr.details)}, true
	}
	st, ok := status.FromError(err)
	if !ok {
		return nil, false
	}
	for _, d := range st.Details() {
		info, ok := d.(*errdetails.ErrorInfo)
		if !ok || info.GetReason() == "" {
			continue
		}
		var md map[string]string
		if len(info.GetMetadata()) > 0 {
			md = make(map[string]string, len(info.GetMetadata()))
			for k, v := range info.GetMetadata() {
				md[k] = v
			}
		}
		return &ErrorInfo{Reason: info.GetReason(), Metadata: md}, true
	}
	return nil, false
}

func stringMetadata(details *map[string]any) map[string]string {
	if details == nil || len(*details) == 0 {
		return nil
	}
	md := make(map[string]string, len(*details))
	for k, v := range *details {
		if s, ok := v.(string); ok {
			md[k] = s
			continue
		}
		if b, err := json.Marshal(v); err == nil {
			md[k] = string(b)
		}
	}
	return md
}

// ErrorDetails is a typed view of the keys the API documents for [PineconeError.Details]. Each
// field is nil when its key is absent or its value isn't of the documented type. Which keys are set
// depends on the Reason.
type ErrorDetails struct {
	// APIVersion is "api_version", the API version of the request. Set with
	// [ReasonResourceIncompatibleWithAPIVersion].
	APIVersion *string
	// MinimumAPIVersion is "minimum_api_version", the earliest generally available API version
	// that can act on the resource; every later one can too. Set with
	// [ReasonResourceIncompatibleWithAPIVersion] when there is such a version.
	MinimumAPIVersion *string
	// PreviewAPIVersion is "preview_api_version", the earliest early-access API version that can
	// act on the resource. Set with [ReasonResourceIncompatibleWithAPIVersion] when there is such a
	// version.
	PreviewAPIVersion *string
	// LimitDocuments is "limit_documents", the most documents one request takes. Set with
	// [ReasonTooManyDocuments].
	LimitDocuments *int
	// ActualDocuments is "actual_documents", how many documents the request sent. Set with
	// [ReasonTooManyDocuments].
	ActualDocuments *int
	// Field is "field", the name of the field being embedded. Set with [ReasonRateLimitExceeded]
	// and [ReasonMonthlyLimitExceeded] for embedding limits.
	Field *string
	// Model is "model", the name of the embedding model. Set with [ReasonRateLimitExceeded] and
	// [ReasonMonthlyLimitExceeded] for embedding limits.
	Model *string
	// FieldPath is "field_path", the dotted JSON path of the request field the error is about, such
	// as "read_capacity.dedicated.auto.max_replicas". Set with [ReasonFieldRequired],
	// [ReasonInvalidFieldType], [ReasonFieldValueOutOfRange], and [ReasonFieldValuesConflict].
	FieldPath *string
	// ExpectedType is "expected_type", the JSON type the field takes: "string", "integer",
	// "number", "boolean", "array", "object", or "null". Set with [ReasonInvalidFieldType].
	ExpectedType *string
	// ActualType is "actual_type", the JSON type the request sent, named as in ExpectedType. Set
	// with [ReasonInvalidFieldType].
	ActualType *string
	// ActualValue is "actual_value", the value the request sent in FieldPath, decoded as with
	// [PineconeError.Details]. Set with [ReasonFieldValueOutOfRange], and with
	// [ReasonFieldValuesConflict] when the field has a value.
	ActualValue any
	// Minimum is "minimum", the smallest value the field takes, inclusive. Set with
	// [ReasonFieldValueOutOfRange] when the field has a minimum.
	Minimum *float64
	// Maximum is "maximum", the largest value the field takes, inclusive. Set with
	// [ReasonFieldValueOutOfRange] when the field has a maximum.
	Maximum *float64
	// RelatedFieldPath is "related_field_path", the dotted JSON path of the field that FieldPath
	// conflicts with. Set with [ReasonFieldValuesConflict].
	RelatedFieldPath *string
	// Relation is "relation", how FieldPath must relate to RelatedFieldPath: "greater_than", or
	// "excluded_by" when the value of RelatedFieldPath rules FieldPath out. More may be added. Set
	// with [ReasonFieldValuesConflict].
	Relation *string
	// RelatedValue is "related_value", the value of RelatedFieldPath, decoded as with
	// [PineconeError.Details]. Set with [ReasonFieldValuesConflict] when the field has a value.
	RelatedValue any
	// Quota is "quota", the name of the quota, such as "dedicated_read_nodes_per_project". Set with
	// [ReasonAllocationQuotaExceeded].
	Quota *string
	// Limit is "limit", the quota's limit, in the unit Quota counts. Set with
	// [ReasonAllocationQuotaExceeded].
	Limit *int
	// Requested is "requested", the total Quota would count once the request is applied, in the
	// same unit as Limit. For a per-project quota, it includes the project's other indexes. Set
	// with [ReasonAllocationQuotaExceeded].
	Requested *int
	// Index is "index", the name of the index the request creates or changes. Set with
	// [ReasonAllocationQuotaExceeded].
	Index *string
	// Feature is "feature", the name of the feature the organization isn't entitled to. Set with
	// [ReasonFeatureNotEnabled].
	Feature *string
}

// TypedDetails returns the documented keys of [PineconeError.Details] as an [ErrorDetails], or nil
// when the response has no details. Use Details for keys ErrorDetails doesn't name.
//
// Example:
//
//	var pcErr *pinecone.PineconeError
//	if errors.As(err, &pcErr) && pcErr.Reason == pinecone.ReasonResourceIncompatibleWithAPIVersion {
//		if d := pcErr.TypedDetails(); d != nil && d.MinimumAPIVersion != nil {
//			fmt.Println("use API version", *d.MinimumAPIVersion, "or later")
//		}
//	}
func (pe *PineconeError) TypedDetails() *ErrorDetails {
	if pe == nil || pe.details == nil {
		return nil
	}
	d := *pe.details
	return &ErrorDetails{
		APIVersion:        detailString(d, "api_version"),
		MinimumAPIVersion: detailString(d, "minimum_api_version"),
		PreviewAPIVersion: detailString(d, "preview_api_version"),
		LimitDocuments:    detailInt(d, "limit_documents"),
		ActualDocuments:   detailInt(d, "actual_documents"),
		Field:             detailString(d, "field"),
		Model:             detailString(d, "model"),
		FieldPath:         detailString(d, "field_path"),
		ExpectedType:      detailString(d, "expected_type"),
		ActualType:        detailString(d, "actual_type"),
		ActualValue:       deepCopyJSONValue(d["actual_value"]),
		Minimum:           detailFloat(d, "minimum"),
		Maximum:           detailFloat(d, "maximum"),
		RelatedFieldPath:  detailString(d, "related_field_path"),
		Relation:          detailString(d, "relation"),
		RelatedValue:      deepCopyJSONValue(d["related_value"]),
		Quota:             detailString(d, "quota"),
		Limit:             detailInt(d, "limit"),
		Requested:         detailInt(d, "requested"),
		Index:             detailString(d, "index"),
		Feature:           detailString(d, "feature"),
	}
}

func detailString(d map[string]any, key string) *string {
	if v, ok := d[key].(string); ok {
		return &v
	}
	return nil
}

func detailFloat(d map[string]any, key string) *float64 {
	if v, ok := d[key].(float64); ok {
		return &v
	}
	return nil
}

func detailInt(d map[string]any, key string) *int {
	v, ok := d[key].(float64)
	if !ok || v != math.Trunc(v) || math.Abs(v) > 1<<53 {
		return nil
	}
	i := int(v)
	return &i
}

// Details returns a copy of the machine-readable facts about the error, keyed as its Reason
// documents, or nil when the response has none or its details aren't a JSON object. For a body in
// the google.rpc.Status shape, it's the metadata of the google.rpc.ErrorInfo that sets Reason, or
// nil when no ErrorInfo sets it. Values are decoded as with encoding/json: strings, float64
// numbers, booleans, or nested map[string]any and []any values. The API never sends null; a key
// with no value is left out. Ignore keys you don't recognize, since more may be added.
func (pe *PineconeError) Details() map[string]any {
	if pe == nil || pe.details == nil {
		return nil
	}
	return deepCopyJSONObject(*pe.details)
}

func deepCopyJSONObject(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepCopyJSONValue(v)
	}
	return out
}

func deepCopyJSONValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		return deepCopyJSONObject(v)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = deepCopyJSONValue(e)
		}
		return out
	default:
		return v
	}
}

// Error returns the formatted Msg.
func (pe *PineconeError) Error() string {
	return fmt.Sprintf("%+v", pe.Msg)
}
