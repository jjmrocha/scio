package outputs

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jjmrocha/go-algo/bag"
	"github.com/jjmrocha/go-algo/fn"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/uri"
)

const (
	detailURI           = "uri"
	detailEntityType    = "entity_type"
	detailEntityURI     = "entity_uri"
	detailSourceType    = "source_type"
	detailHref          = "href"
	detailTagURI        = "tag_uri"
	detailRelation      = "relation_uri"
	detailReferences    = "reference_count"
	detailReferExamples = "example_references"
	detailTarget        = "target_uri"
	detailConstraint    = "constraint_type"
	detailExpected      = "expected_types"
	detailActual        = "actual_type"
)

type AppError struct {
	Message         string         `json:"error"`
	ErrorCode       string         `json:"error_code"`
	Details         map[string]any `json:"details"`
	SuggestedAction string         `json:"suggested_action"`
	Recoverable     bool           `json:"recoverable"`
}

func (e *AppError) Error() string {
	data, err := json.Marshal(e)
	if err != nil {
		return e.ErrorCode
	}

	return string(data)
}

func InvalidURIFormat(value, expectedPattern string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%q is not a valid address: it must match %s", value, expectedPattern),
		ErrorCode: ErrInvalidURIFormat,
		Details: map[string]any{
			detailURI:          value,
			"expected_pattern": expectedPattern,
		},
		SuggestedAction: "Use an address that matches " + expectedPattern,
	}
}

func ValidationFailed(field string, value any, constraint string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("invalid %s: %s", field, constraint),
		ErrorCode: ErrValidationFailed,
		Details: map[string]any{
			"field":      field,
			"value":      value,
			"constraint": constraint,
		},
		SuggestedAction: fmt.Sprintf("Change %s so that it meets the constraint, then retry", field),
	}
}

func AlreadyExists(entityType, uri string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the %s %s already exists", entityType, uri),
		ErrorCode: ErrAlreadyExists,
		Details: map[string]any{
			detailEntityType: entityType,
			detailURI:        uri,
		},
		SuggestedAction: fmt.Sprintf("Read %s to use the existing %s, or choose another address", uri, entityType),
	}
}

func NotFound(entityType, uri string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the %s %s does not exist", entityType, uri),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: entityType,
			detailURI:        uri,
		},
		SuggestedAction: fmt.Sprintf("Check the address, or create the %s first", entityType),
	}
}

func VersionConflict(uri string, expected, current int) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s has version %d, not the expected version %d", uri, current, expected),
		ErrorCode: ErrVersionConflict,
		Details: map[string]any{
			"expected_version": expected,
			"current_version":  current,
			detailEntityURI:    uri,
		},
		SuggestedAction: fmt.Sprintf("Read %s again, merge your changes, then retry with its current version", uri),
		Recoverable:     true,
	}
}

func SchemaUnsupported(schema, supported int) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the file has schema %d, but the server supports only schema %d", schema, supported),
		ErrorCode: ErrSchemaUnsupported,
		Details: map[string]any{
			"schema":             schema,
			"supported_versions": []int{supported},
		},
		SuggestedAction: fmt.Sprintf("Ask the user to convert the file to schema %d", supported),
	}
}

func InvalidSourceFormat(source model.Source, expectedFormat string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%q is not a valid %s source: it must be %s", source.Href, source.Type, expectedFormat),
		ErrorCode: ErrInvalidSourceFormat,
		Details: map[string]any{
			detailSourceType:  source.Type,
			detailHref:        source.Href,
			"expected_format": expectedFormat,
		},
		SuggestedAction: "Use " + expectedFormat,
	}
}

func DuplicateSource(conceptURI string, source model.Source) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s already has the %s source %q", conceptURI, source.Type, source.Href),
		ErrorCode: ErrDuplicateSource,
		Details: map[string]any{
			detailSourceType: source.Type,
			detailHref:       source.Href,
			detailEntityURI:  conceptURI,
		},
		SuggestedAction: "Nothing to do: the source is already on the concept",
	}
}

// FailedItem is one wrong item in a list of a create call. URI identifies it, such as the href of a source.
type FailedItem struct {
	Type   string `json:"type"`
	URI    string `json:"uri"`
	Reason string `json:"reason"`
}

func BatchValidationFailed(entity *uri.URI, items []FailedItem) *AppError {
	problem := "1 item is not valid"
	if len(items) > 1 {
		problem = fmt.Sprintf("%d items are not valid", len(items))
	}

	return &AppError{
		Message:   fmt.Sprintf("%s was not created, because %s", entity.Raw, problem),
		ErrorCode: ErrBatchValidationFailed,
		Details: map[string]any{
			"failed_items":  items,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Fix the items in failed_items, then retry",
		Recoverable:     true,
	}
}

func SourceNotFound(conceptURI string, source model.Source) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s does not have the %s source %q", conceptURI, source.Type, source.Href),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: "source",
			detailSourceType: source.Type,
			detailHref:       source.Href,
			detailEntityURI:  conceptURI,
		},
		SuggestedAction: fmt.Sprintf("Read %s and use the exact type and href of one of its sources", conceptURI),
	}
}

func TagNotFound(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the tag %s does not exist", tag),
		ErrorCode: ErrTagNotFound,
		Details: map[string]any{
			detailTagURI:    tag,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Create the tag first with tag_create, or use an existing tag",
		Recoverable:     true,
	}
}

func TagTypeMismatch(entity *uri.URI, tag string, allowed []string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the tag %s cannot be used on a %s", tag, entity.Entity),
		ErrorCode: ErrTypeMismatch,
		Details: map[string]any{
			detailTagURI:    tag,
			detailExpected:  allowed,
			detailActual:    entity.Entity,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Use another tag. This one allows only: %s", strings.Join(allowed, ", ")),
	}
}

func ScopeViolation(entity *uri.URI, tag string) *AppError {
	problem := fmt.Sprintf("%s belongs to another context than %s", tag, entity.Raw)
	if entity.Entity == model.EntityTypeTag && entity.Context == nil {
		problem = fmt.Sprintf("%s belongs to a context, but %s is global", tag, entity.Raw)
	}

	return &AppError{
		Message:   problem,
		ErrorCode: ErrScopeViolation,
		Details: map[string]any{
			"tag_or_relation_uri": tag,
			detailEntityURI:       entity.Raw,
		},
		SuggestedAction: "Use a global one, or one from the same context",
	}
}

func DuplicateTag(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s already has the tag %s", entity.Raw, tag),
		ErrorCode: ErrDuplicateTag,
		Details: map[string]any{
			detailTagURI:    tag,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Nothing to do: the entity already has the tag",
	}
}

func TagNotOnEntity(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s does not have the tag %q", entity.Raw, tag),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: "tag",
			detailURI:        tag,
			detailEntityURI:  entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Read %s and use one of its tags", entity.Raw),
	}
}

func RelationTypeNotFound(entity *uri.URI, relation string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the relation type %s does not exist", relation),
		ErrorCode: ErrRelationTypeNotFound,
		Details: map[string]any{
			detailRelation:  relation,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Create the relation type first with relation_create, or use an existing one",
		Recoverable:     true,
	}
}

func TargetNotFound(entity *uri.URI, ref model.RelationRef) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the target %s does not exist", ref.Target),
		ErrorCode: ErrTargetNotFound,
		Details: map[string]any{
			detailRelation: ref.Type,
			detailTarget:   ref.Target,
			"source_uri":   entity.Raw,
		},
		SuggestedAction: "Check the address of the target, or create the target first",
		Recoverable:     true,
	}
}

func RelationSourceMismatch(entity *uri.URI, relation string, allowed []string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the relation type %s cannot start from a %s", relation, entity.Entity),
		ErrorCode: ErrTypeMismatch,
		Details: map[string]any{
			detailRelation:   relation,
			detailConstraint: "allowed-source-entities",
			detailExpected:   allowed,
			detailActual:     entity.Entity,
			detailEntityURI:  entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Use another relation type. This one can start only from: %s", strings.Join(allowed, ", ")),
	}
}

func RelationTargetMismatch(entity *uri.URI, ref model.RelationRef, targetType string, allowed []string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the relation type %s cannot point to a %s", ref.Type, targetType),
		ErrorCode: ErrTypeMismatch,
		Details: map[string]any{
			detailRelation:   ref.Type,
			detailConstraint: "allowed-target-entities",
			detailExpected:   allowed,
			detailActual:     targetType,
			detailTarget:     ref.Target,
			detailEntityURI:  entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Use another relation type or target. This one can point only to: %s", strings.Join(allowed, ", ")),
	}
}

func DuplicateRelation(entity *uri.URI, ref model.RelationRef) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s already has the relation %s to %s", entity.Raw, ref.Type, ref.Target),
		ErrorCode: ErrDuplicateRelation,
		Details: map[string]any{
			detailRelation:  ref.Type,
			detailTarget:    ref.Target,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Nothing to do: the entity already has the relation",
	}
}

func RelationNotOnEntity(entity *uri.URI, ref model.RelationRef) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s does not have the relation %q to %q", entity.Raw, ref.Type, ref.Target),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: "relation",
			detailURI:        ref.Type,
			detailTarget:     ref.Target,
			detailEntityURI:  entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Read %s and use the type and target of one of its relations", entity.Raw),
	}
}

func TagInUse(tag *uri.URI, count int, examples []string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the tag %s cannot be deleted, because it is still in use (entities: %d)", tag.Raw, count),
		ErrorCode: ErrTagInUse,
		Details: map[string]any{
			detailTagURI:        tag.Raw,
			detailReferences:    count,
			detailReferExamples: examples,
		},
		SuggestedAction: "Remove the tag from these entities first. find_by_tag lists all of them",
	}
}

func RelationInUse(relation *uri.URI, count int, examples []string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the relation type %s cannot be deleted, because it is still in use (entities: %d)", relation.Raw, count),
		ErrorCode: ErrRelationInUse,
		Details: map[string]any{
			detailRelation:      relation.Raw,
			detailReferences:    count,
			detailReferExamples: examples,
		},
		SuggestedAction: "Remove the relations of this type from the entities in example_references first, then retry",
	}
}

type childKind struct {
	entityType string
	label      string
	detail     string
}

var domainChildren = []childKind{{model.EntityTypeConcept, "concepts", "child_concepts"}}

var contextChildren = []childKind{
	{model.EntityTypeDomain, "domains", "child_domains"},
	{model.EntityTypeConcept, "concepts", "child_concepts"},
	{model.EntityTypeTag, "tags", "child_tags"},
	{model.EntityTypeRelation, "relation types", "child_relations"},
}

// ConfirmationRequired is for the delete of a domain or a context. inside has every entity that would be deleted with it.
func ConfirmationRequired(u *uri.URI, inside []*uri.URI) *AppError {
	kinds := domainChildren
	if u.Entity == model.EntityTypeContext {
		kinds = contextChildren
	}

	counts := bag.Of(fn.Map(inside, func(child *uri.URI) string { return child.Entity }))
	details := map[string]any{detailEntityURI: u.Raw}
	summary := make([]string, 0, len(kinds))

	for _, kind := range kinds {
		count := counts.Count(kind.entityType)
		details[kind.detail] = count
		summary = append(summary, fmt.Sprintf("%s: %d", kind.label, count))
	}

	return &AppError{
		Message:         fmt.Sprintf("the %s %s was not deleted, because it is not empty (%s)", u.Entity, u.Raw, strings.Join(summary, ", ")),
		ErrorCode:       ErrConfirmationRequired,
		Details:         details,
		SuggestedAction: fmt.Sprintf("Retry with confirm=true to delete %s and everything inside it", u.Raw),
		Recoverable:     true,
	}
}

func ParentNotFound(child *uri.URI) *AppError {
	parentURI, _ := child.ParentURI()

	parentType := ""
	if parent, err := uri.Parse(parentURI); err == nil {
		parentType = parent.Entity
	}

	return &AppError{
		Message:   fmt.Sprintf("the %s %s does not exist, so %s cannot be created", parentType, parentURI, child.Raw),
		ErrorCode: ErrParentNotFound,
		Details: map[string]any{
			"parent_type": parentType,
			"parent_uri":  parentURI,
			"child_uri":   child.Raw,
		},
		SuggestedAction: fmt.Sprintf("Create the %s %s first, then retry", parentType, parentURI),
		Recoverable:     true,
	}
}
