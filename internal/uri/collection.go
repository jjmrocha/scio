package uri

import (
	"fmt"
	"regexp"

	"github.com/jjmrocha/scio/internal/model"
)

type Collection struct {
	Raw     string
	Entity  string
	Context *string
	Domain  *string
}

var collectionPatterns = []uriPattern{
	{
		re:         regexp.MustCompile(`^scio://tags$`),
		entityType: model.EntityTypeTag,
	},
	{
		re:         regexp.MustCompile(`^scio://relations$`),
		entityType: model.EntityTypeRelation,
	},
	{
		re:         regexp.MustCompile(`^scio://contexts$`),
		entityType: model.EntityTypeContext,
	},
	{
		re:         regexp.MustCompile(`^scio://contexts/([a-z0-9][a-z0-9-]*)/tags$`),
		entityType: model.EntityTypeTag,
		hasContext: true,
	},
	{
		re:         regexp.MustCompile(`^scio://contexts/([a-z0-9][a-z0-9-]*)/relations$`),
		entityType: model.EntityTypeRelation,
		hasContext: true,
	},
	{
		re:         regexp.MustCompile(`^scio://contexts/([a-z0-9][a-z0-9-]*)/domains$`),
		entityType: model.EntityTypeDomain,
		hasContext: true,
	},
	{
		re:         regexp.MustCompile(`^scio://contexts/([a-z0-9][a-z0-9-]*)/domains/([a-z0-9][a-z0-9-]*)/concepts$`),
		entityType: model.EntityTypeConcept,
		hasContext: true,
		hasDomain:  true,
	},
}

func ParseCollection(raw string) (*Collection, error) {
	for _, p := range collectionPatterns {
		m := p.re.FindStringSubmatch(raw)
		if m == nil {
			continue
		}

		var context, domain *string

		if p.hasContext {
			context = &m[1]

			if p.hasDomain {
				domain = &m[2]
			}
		}

		return &Collection{
			Raw:     raw,
			Entity:  p.entityType,
			Context: context,
			Domain:  domain,
		}, nil
	}

	return nil, fmt.Errorf("%q does not match any known scio:// collection pattern", raw)
}

func (c *Collection) Parent() *URI {
	switch {
	case c.Domain != nil:
		return &URI{
			Raw:     fmt.Sprintf("scio://contexts/%s/domains/%s", *c.Context, *c.Domain),
			Entity:  model.EntityTypeDomain,
			Context: c.Context,
			Slug:    *c.Domain,
		}
	case c.Context != nil:
		return &URI{
			Raw:    "scio://contexts/" + *c.Context,
			Entity: model.EntityTypeContext,
			Slug:   *c.Context,
		}
	default:
		return nil
	}
}

func (c *Collection) MemberPrefix() string {
	return c.Raw + "/"
}
