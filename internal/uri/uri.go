package uri

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jjmrocha/scio/internal/model"
)

type URI struct {
	Raw     string
	Entity  string
	Context *string
	Domain  *string
	Slug    string
}

func Parse(raw string) (*URI, error) {
	for _, p := range uriPatterns {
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

		slug := m[len(m)-1]

		uri := URI{
			Raw:     raw,
			Entity:  p.entityType,
			Context: context,
			Domain:  domain,
			Slug:    slug,
		}

		return &uri, nil
	}

	return nil, fmt.Errorf("%q does not match any known scio:// URI pattern", raw)
}

func (uri *URI) String() string {
	return uri.Raw
}

// Contains says whether address is this entity or lies inside it. It ignores the case of address.
func (uri *URI) Contains(address string) bool {
	address = strings.ToLower(address)

	return address == uri.Raw || strings.HasPrefix(address, uri.Raw+"/")
}

func (uri *URI) ParentURI() (string, error) {
	if uri.Context == nil {
		return "", errors.New("entity doesn't have a parent")
	}

	if uri.Entity == model.EntityTypeConcept {
		return fmt.Sprintf("scio://contexts/%s/domains/%s", *uri.Context, *uri.Domain), nil
	}

	return fmt.Sprintf("scio://contexts/%s", *uri.Context), nil
}
