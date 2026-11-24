package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/anasdeyra/huginn/store"
	"github.com/anasdeyra/huginn/store/storetest"
)

func openAt(t *testing.T, path string) store.Storage {
	s, err := store.OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSQLiteFile(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Storage {
		return openAt(t, filepath.Join(t.TempDir(), "huginn.db"))
	})
}

func TestSQLiteMemory(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Storage { return openAt(t, ":memory:") })
}
