package models_test

import (
	"context"
	"os"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
)

// Test integrasi database staging; jalan hanya bila JUGOBLOG_TEST_DB=1
// dan env DB_* menunjuk database staging (bukan WordPress live).
func TestStoreIntegrationStaging(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_DB") != "1" {
		t.Skip("JUGOBLOG_TEST_DB != 1")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, config.Load())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	store := models.NewStore(db)
	posts, err := store.PublishedPostsCtx(ctx, 5)
	if err != nil {
		t.Fatalf("PublishedPostsCtx: %v", err)
	}
	t.Logf("artikel tampil publik: %d", len(posts))
	cats, err := store.Categories(ctx)
	if err != nil || len(cats) == 0 {
		t.Fatalf("Categories: %v (%d)", err, len(cats))
	}
}
