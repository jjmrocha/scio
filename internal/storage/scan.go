package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/jjmrocha/scio/internal/entity"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/uri"
)

type EntityFile struct {
	URI       *uri.URI
	Name      string
	Tags      []string
	Relations []model.RelationRef
	Path      string
}

type entityHeader struct {
	Entity    string              `yaml:"entity"`
	URI       string              `yaml:"uri"`
	Name      string              `yaml:"name"`
	Tags      []string            `yaml:"tags"`
	Relations []model.RelationRef `yaml:"relations"`
}

var entityFolders = []string{"tags", "relations", "contexts"}

func ScanEntities(rootDir string) ([]EntityFile, error) {
	entities := []EntityFile{}
	var problems []error

	for _, folder := range entityFolders {
		err := FindFiles(filepath.Join(rootDir, folder), true, func(fileName string) {
			if filepath.Ext(fileName) != ".md" {
				return
			}

			entityFile, err := readEntityFile(rootDir, fileName)
			if err != nil {
				problems = append(problems, err)
				return
			}

			entities = append(entities, *entityFile)
		})

		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, fmt.Errorf("%s: cannot be listed: %w", folder, err))
		}
	}

	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}

	return entities, nil
}

func readEntityFile(rootDir, fileName string) (*EntityFile, error) {
	relPath := relativePath(rootDir, fileName)

	content, err := os.ReadFile(fileName) //nolint:gosec // fileName comes from walking the root's entity folders
	if err != nil {
		return nil, fmt.Errorf("%s: cannot be read: %w", relPath, err)
	}

	parsed, err := entity.ParseContent(string(content))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", relPath, err)
	}

	var header entityHeader
	if yaml.Unmarshal([]byte(parsed.Metadata), &header) != nil {
		return nil, fmt.Errorf("%s: invalid YAML header", relPath)
	}

	if !isEntityType(header.Entity) {
		return nil, fmt.Errorf("%s: unknown entity type", relPath)
	}

	u, err := uri.Parse(header.URI)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid address in the uri field", relPath)
	}

	if u.Entity != header.Entity {
		return nil, fmt.Errorf("%s: the address is for a %s, but the entity field says %s", relPath, u.Entity, header.Entity)
	}

	if expected := FileName(rootDir, u); expected != fileName {
		return nil, fmt.Errorf("%s: the address belongs in %s", relPath, relativePath(rootDir, expected))
	}

	if needsName(u.Entity) && strings.TrimSpace(header.Name) == "" {
		return nil, fmt.Errorf("%s: missing name", relPath)
	}

	return &EntityFile{URI: u, Name: header.Name, Tags: header.Tags, Relations: header.Relations, Path: relPath}, nil
}

func relativePath(rootDir, fileName string) string {
	rel, err := filepath.Rel(rootDir, fileName)
	if err != nil {
		return filepath.ToSlash(fileName)
	}

	return filepath.ToSlash(rel)
}

func isEntityType(value string) bool {
	switch value {
	case model.EntityTypeTag, model.EntityTypeRelation, model.EntityTypeContext,
		model.EntityTypeDomain, model.EntityTypeConcept:
		return true
	default:
		return false
	}
}

func needsName(entityType string) bool {
	return entityType == model.EntityTypeContext ||
		entityType == model.EntityTypeDomain ||
		entityType == model.EntityTypeConcept
}
