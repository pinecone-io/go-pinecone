package pinecone

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"
)

// Client-side bounds matching what the server enforces. Rejecting locally means a call the server
// was going to refuse fails before any request is sent. These are deployment settings rather than
// constants of the API: a deployment configured lower can still reject values these checks let
// through.
const (
	minTopK                 = 1
	maxTopK                 = 10000
	maxVectorIdLength       = 512
	minListLimit            = 1
	maxListLimit            = 100
	maxFetchByMetadataLimit = 10000
)

// validateTopK bounds query top_k at both ends before any request is made.
func validateTopK(topK uint32) error {
	if topK < minTopK || topK > maxTopK {
		return fmt.Errorf("TopK must be between %d and %d, got %d", minTopK, maxTopK, topK)
	}
	return nil
}

// validateVectorId enforces the shared vector ID / prefix shape: 1-512 characters with no NUL byte.
func validateVectorId(label string, id string) error {
	if id == "" {
		return fmt.Errorf("%s must not be empty", label)
	}
	if len(id) > maxVectorIdLength {
		return fmt.Errorf("%s exceeds the maximum length of %d characters, got %d", label, maxVectorIdLength, len(id))
	}
	if strings.ContainsRune(id, 0) {
		return fmt.Errorf("%s must not contain a NUL byte", label)
	}
	return nil
}

// validateNonEmptyFilter rejects a metadata filter with no conditions locally. The server has always
// refused an empty filter; delete is the one operation with a true match-everything mode, spelled
// DeleteAllVectorsInNamespace rather than an empty filter.
func validateNonEmptyFilter(filter *MetadataFilter) error {
	if filter == nil || len(filter.Fields) == 0 {
		return fmt.Errorf("filter must contain at least one condition")
	}
	return nil
}

// validateMetadata checks each metadata value before the request is sent: a value must be a string,
// number, boolean, or list of strings. Null values are rejected, as the server refuses them on
// write.
func validateMetadata(metadata *Metadata) error {
	if metadata == nil {
		return nil
	}
	for field, value := range metadata.Fields {
		if err := validateMetadataValue(field, value); err != nil {
			return err
		}
	}
	return nil
}

func validateMetadataValue(field string, value *structpb.Value) error {
	switch kind := value.GetKind().(type) {
	case *structpb.Value_StringValue, *structpb.Value_NumberValue, *structpb.Value_BoolValue:
		return nil
	case *structpb.Value_ListValue:
		for _, entry := range kind.ListValue.GetValues() {
			if _, ok := entry.GetKind().(*structpb.Value_StringValue); !ok {
				return fmt.Errorf("metadata value must be a string, number, boolean or list of strings for field %q", field)
			}
		}
		return nil
	default:
		return fmt.Errorf("metadata value must be a string, number, boolean or list of strings for field %q", field)
	}
}

// isVectorScoringType reports whether a [DocumentScoringMethod] type ranks by a vector, which the
// API combines with other methods only under rank fusion. An unknown type is left for the API to
// reject by name.
func isVectorScoringType(scoringType string) bool {
	switch scoringType {
	case DocumentScoringTypeDenseVector, DocumentScoringTypeSparseVector, DocumentScoringTypeEmbed, DocumentScoringTypeSparseEmbed:
		return true
	}
	return false
}

const maxDocumentFusionWindow = 10000

// validateDocumentFusion rejects fusion settings that no index accepts: a missing Type, a window
// outside TopK to 10,000, a rank constant below 1, a weight that isn't a finite number greater than
// 0, and an empty Clauses key, which can't name a method because an empty Alias isn't sent. The API
// checks every other fusion rule, including the limits configured per index.
func validateDocumentFusion(fusion *DocumentFusion, topK int32) error {
	if fusion.Type == "" {
		return fmt.Errorf("Fusion.Type is required; set it to pinecone.DocumentFusionTypeRRF")
	}
	if fusion.RankConstant != nil && *fusion.RankConstant < 1 {
		return fmt.Errorf("Fusion.RankConstant must be at least 1, got %d; leave it nil for the default of 60", *fusion.RankConstant)
	}
	if fusion.Window != nil && *fusion.Window < topK {
		return fmt.Errorf("Fusion.Window must be at least TopK (%d), got %d; leave it nil to let Pinecone choose", topK, *fusion.Window)
	}
	if fusion.Window != nil && *fusion.Window > maxDocumentFusionWindow {
		return fmt.Errorf("Fusion.Window must be at most %d, got %d; leave it nil to let Pinecone choose", maxDocumentFusionWindow, *fusion.Window)
	}
	aliases := make([]string, 0, len(fusion.Clauses))
	for alias := range fusion.Clauses {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
		if alias == "" {
			return fmt.Errorf(`Fusion.Clauses has an empty key ""; key each entry by the Alias of a method in ScoreBy`)
		}
		clause := fusion.Clauses[alias]
		if clause.Weight != nil && !(*clause.Weight > 0 && !math.IsInf(float64(*clause.Weight), 1)) {
			return fmt.Errorf("Fusion.Clauses[%q].Weight must be a finite number greater than 0, got %v", alias, *clause.Weight)
		}
		if clause.Window != nil && *clause.Window < topK {
			return fmt.Errorf("Fusion.Clauses[%q].Window must be at least TopK (%d), got %d", alias, topK, *clause.Window)
		}
		if clause.Window != nil && *clause.Window > maxDocumentFusionWindow {
			return fmt.Errorf("Fusion.Clauses[%q].Window must be at most %d, got %d", alias, maxDocumentFusionWindow, *clause.Window)
		}
	}
	return nil
}
