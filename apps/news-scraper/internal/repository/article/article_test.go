package article

import (
	"context"
	"testing"
)

func TestBulkInsertWithoutArticlesSkipsTheDatabase(t *testing.T) {
	// No pool is passed: an empty batch must return before any statement runs.
	repo := New(nil, nil)

	inserted, err := repo.BulkInsert(context.Background(), nil)
	if err != nil {
		t.Fatalf("BulkInsert() error = %v, want nil", err)
	}
	if inserted != 0 {
		t.Fatalf("BulkInsert() inserted = %d, want 0", inserted)
	}
}
