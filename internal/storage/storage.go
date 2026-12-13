package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/uri"
)

const folderPermissions = 0o755
const filePermissions = 0o644

func ensureParentDirs(rootDir string, u *uri.URI) error {
	return os.MkdirAll(FileDir(rootDir, u), folderPermissions)
}

func SaveFile(rootDir string, u *uri.URI, content []byte) error {
	if err := ensureParentDirs(rootDir, u); err != nil {
		return fmt.Errorf("failed to create parent directories: %w", err)
	}

	return replaceFile(FileName(rootDir, u), content)
}

func replaceFile(fileName string, content []byte) error {
	tempName := fileName + ".tmp"

	if err := writeSynced(tempName, content); err != nil {
		_ = os.Remove(tempName)
		return fmt.Errorf("failed to write the temporary file: %w", err)
	}

	if err := os.Rename(tempName, fileName); err != nil {
		_ = os.Remove(tempName)
		return fmt.Errorf("failed to replace the file: %w", err)
	}

	return nil
}

func writeSynced(fileName string, content []byte) error {
	file, err := os.OpenFile(fileName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, filePermissions) //nolint:gosec // the path is built from a parsed scio URI, whose slugs allow only a-z, 0-9 and '-'
	if err != nil {
		return err
	}

	_, writeErr := file.Write(content)
	syncErr := file.Sync()

	return errors.Join(writeErr, syncErr, file.Close())
}

func ReadFile(rootDir string, u *uri.URI) ([]byte, error) {
	fileName := FileName(rootDir, u)
	return os.ReadFile(fileName) //nolint:gosec // the path is built from a parsed scio URI, whose slugs allow only a-z, 0-9 and '-'
}

func DeleteFile(rootDir string, u *uri.URI) error {
	fileName := FileName(rootDir, u)

	if err := os.Remove(fileName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to delete file: %w", err)
	}

	if u.Entity == model.EntityTypeDomain || u.Entity == model.EntityTypeContext {
		parentDir := FileDir(rootDir, u)

		if err := os.RemoveAll(parentDir); err != nil {
			return fmt.Errorf("failed to remove parent directory: %w", err)
		}
	}

	return nil
}

func InitRootDirs(rootDir string) error {
	for _, dir := range []string{"tags", "relations", "contexts"} {
		if err := os.MkdirAll(filepath.Join(rootDir, dir), folderPermissions); err != nil {
			return err
		}
	}

	return nil
}

func FindFiles(folder string, recursive bool, handler func(filename string)) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}

	for _, e := range entries {
		fullName := filepath.Join(folder, e.Name())

		if recursive && e.IsDir() {
			if err := FindFiles(fullName, recursive, handler); err != nil {
				return err
			}

			continue
		}

		handler(fullName)
	}

	return nil
}
