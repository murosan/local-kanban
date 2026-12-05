package cache

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/murosan/local-kanban/pkg/model"
)

func TestSQLiteCache(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "kanban_cache_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	dbPath := filepath.Join(tmpDir, "test.db")
	cache, err := NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to init SQLiteCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	card1 := &model.Card{
		ID:        "card-1",
		Title:     "認証ミドルウェアの実装",
		ColumnID:  "col-todo",
		Rank:      "0|i00001:",
		Tags:      []string{"backend", "go"},
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
		FilePath:  "/tmp/card-1.md",
		Content:   "JWT認証ロジックをテストします。",
	}

	card2 := &model.Card{
		ID:        "card-2",
		Title:     "dnd-kit のドラッグ＆ドロップ調整",
		ColumnID:  "col-in-progress",
		Rank:      "0|i00002:",
		Tags:      []string{"frontend", "react"},
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
		FilePath:  "/tmp/card-2.md",
		Content:   "LexoRank順序並び替えの動作検証",
	}

	// Test Upsert
	if err := cache.UpsertCard(card1); err != nil {
		t.Fatalf("failed to upsert card1: %v", err)
	}
	if err := cache.UpsertCard(card2); err != nil {
		t.Fatalf("failed to upsert card2: %v", err)
	}

	// Test GetCardByID
	fetched1, err := cache.GetCardByID("card-1")
	if err != nil {
		t.Fatalf("failed to get card-1 by id: %v", err)
	}
	if fetched1.Title != "認証ミドルウェアの実装" {
		t.Errorf("expected title '認証ミドルウェアの実装', got %q", fetched1.Title)
	}

	// Test Search FTS
	results, err := cache.SearchFTS("認証")
	if err != nil {
		t.Fatalf("failed to search fts: %v", err)
	}
	if len(results) != 1 || results[0] != "card-1" {
		t.Errorf("expected ['card-1'], got %v", results)
	}

	resultsContent, err := cache.SearchFTS("LexoRank")
	if err != nil {
		t.Fatalf("failed to search fts for content: %v", err)
	}
	if len(resultsContent) != 1 || resultsContent[0] != "card-2" {
		t.Errorf("expected ['card-2'], got %v", resultsContent)
	}

	// Test Delete
	if err := cache.DeleteCard("card-1"); err != nil {
		t.Fatalf("failed to delete card1: %v", err)
	}

	resultsAfterDelete, err := cache.SearchFTS("認証")
	if err != nil {
		t.Fatalf("failed to search after delete: %v", err)
	}
	if len(resultsAfterDelete) != 0 {
		t.Errorf("expected 0 results after delete, got %v", resultsAfterDelete)
	}
}

func TestTagsCache(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "kanban_tags_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	dbPath := filepath.Join(tmpDir, "tags_test.db")
	cache, err := NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to init SQLiteCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	now := time.Now().UTC()
	t1Time := now.Add(-10 * time.Minute)
	t2Time := now.Add(-5 * time.Minute)
	t3Time := now

	card1 := &model.Card{
		ID:        "card-1",
		Title:     "Old card",
		ColumnID:  "col-todo",
		Rank:      "0|a",
		Tags:      []string{"old-tag", "shared-tag"},
		CreatedAt: t1Time,
		UpdatedAt: t1Time,
		FilePath:  "/tmp/card-1.md",
	}

	card2 := &model.Card{
		ID:        "card-2",
		Title:     "Medium card",
		ColumnID:  "col-todo",
		Rank:      "0|b",
		Tags:      []string{"medium-tag", "shared-tag"},
		CreatedAt: t2Time,
		UpdatedAt: t2Time,
		FilePath:  "/tmp/card-2.md",
	}

	if err := cache.UpsertCard(card1); err != nil {
		t.Fatalf("failed to upsert card1: %v", err)
	}
	if err := cache.UpsertCard(card2); err != nil {
		t.Fatalf("failed to upsert card2: %v", err)
	}

	// 1. Check GetAllTags order (shared-tag updated at t2Time, medium-tag at t2Time, old-tag at t1Time)
	tags, err := cache.GetAllTags()
	if err != nil {
		t.Fatalf("failed to GetAllTags: %v", err)
	}
	if len(tags) != 3 {
		t.Fatalf("expected 3 tags, got %d: %v", len(tags), tags)
	}
	// 'medium-tag' and 'shared-tag' both have t2Time, alphabetical ties resolved by name ASC
	// 'old-tag' has t1Time (oldest) so must be last
	if tags[2] != "old-tag" {
		t.Errorf("expected last tag to be 'old-tag', got %s", tags[2])
	}

	// 2. Update card1 to t3Time (newest) with 'new-tag' and 'old-tag'
	card1Updated := &model.Card{
		ID:        "card-1",
		Title:     "Updated card",
		ColumnID:  "col-todo",
		Rank:      "0|a",
		Tags:      []string{"new-tag", "old-tag"},
		CreatedAt: t1Time,
		UpdatedAt: t3Time,
		FilePath:  "/tmp/card-1.md",
	}
	if err := cache.UpsertCard(card1Updated); err != nil {
		t.Fatalf("failed to update card1: %v", err)
	}

	tagsAfterUpdate, err := cache.GetAllTags()
	if err != nil {
		t.Fatalf("failed to GetAllTags after update: %v", err)
	}
	// 'new-tag' and 'old-tag' now have t3Time, so they must be first
	topTwo := map[string]bool{tagsAfterUpdate[0]: true, tagsAfterUpdate[1]: true}
	if !topTwo["new-tag"] || !topTwo["old-tag"] {
		t.Errorf("expected top two tags to be 'new-tag' and 'old-tag', got %v", tagsAfterUpdate)
	}

	// 3. Test SyncAll rebuilds tags table properly from active cards
	allCards := []*model.Card{
		{
			ID:        "card-a",
			Title:     "Card A",
			ColumnID:  "col-todo",
			Rank:      "0|a",
			Tags:      []string{"synced-a", "shared"},
			CreatedAt: t1Time,
			UpdatedAt: t1Time,
			FilePath:  "/tmp/a.md",
		},
		{
			ID:        "card-b",
			Title:     "Card B",
			ColumnID:  "col-todo",
			Rank:      "0|b",
			Tags:      []string{"synced-b", "shared"},
			CreatedAt: t3Time,
			UpdatedAt: t3Time,
			FilePath:  "/tmp/b.md",
		},
	}
	if err := cache.SyncAll(allCards); err != nil {
		t.Fatalf("failed to SyncAll: %v", err)
	}

	tagsAfterSync, err := cache.GetAllTags()
	if err != nil {
		t.Fatalf("failed to GetAllTags after SyncAll: %v", err)
	}
	if len(tagsAfterSync) != 3 {
		t.Fatalf("expected 3 tags after sync, got %d: %v", len(tagsAfterSync), tagsAfterSync)
	}
	// 'shared' has max(t1Time, t3Time) = t3Time
	// 'synced-b' has t3Time
	// 'synced-a' has t1Time (should be last)
	if tagsAfterSync[2] != "synced-a" {
		t.Errorf("expected last tag to be 'synced-a', got %s", tagsAfterSync[2])
	}
}

func TestSubcardsCache(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "kanban_subcards_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	dbPath := filepath.Join(tmpDir, "subcards_test.db")
	cache, err := NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to init SQLiteCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	now := time.Now().UTC()
	parent := &model.Card{
		ID:       "parent-1",
		Title:    "Parent Card",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Subcards: []model.SubcardRef{
			{ID: "sub-1", Completed: false},
			{ID: "sub-2", Completed: true},
		},
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/parent.md",
	}

	sub1 := &model.Card{
		ID:        "sub-1",
		ParentID:  "parent-1",
		Title:     "Subcard 1",
		ColumnID:  "col-todo",
		Rank:      "0|a",
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/sub1.md",
	}

	sub2 := &model.Card{
		ID:        "sub-2",
		ParentID:  "parent-1",
		Title:     "Subcard 2",
		ColumnID:  "col-done",
		Rank:      "0|b",
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/sub2.md",
	}

	if err := cache.UpsertCard(parent); err != nil {
		t.Fatalf("failed to upsert parent: %v", err)
	}
	if err := cache.UpsertCard(sub1); err != nil {
		t.Fatalf("failed to upsert sub1: %v", err)
	}
	if err := cache.UpsertCard(sub2); err != nil {
		t.Fatalf("failed to upsert sub2: %v", err)
	}

	subcards, err := cache.GetSubcardsByParentID("parent-1")
	if err != nil {
		t.Fatalf("failed to get subcards: %v", err)
	}
	if len(subcards) != 2 {
		t.Fatalf("expected 2 subcards, got %d", len(subcards))
	}
	if subcards[0].ID != "sub-1" || subcards[0].ParentID != "parent-1" {
		t.Errorf("unexpected subcard 0: %+v", subcards[0])
	}
	if subcards[1].ID != "sub-2" || subcards[1].ParentID != "parent-1" {
		t.Errorf("unexpected subcard 1: %+v", subcards[1])
	}

	// Verify parent card has Subcards correctly retrieved
	parentCards, err := cache.GetCardsByColumnIDs([]string{"col-todo"})
	if err != nil {
		t.Fatalf("failed to get parent cards: %v", err)
	}
	var foundParent *model.Card
	for _, pt := range parentCards {
		if pt.ID == "parent-1" {
			foundParent = pt
			break
		}
	}
	if foundParent == nil {
		t.Fatalf("expected to find parent-1 in col-todo")
	}
	if len(foundParent.Subcards) != 2 {
		t.Fatalf("expected parent to have 2 subcard refs, got %d", len(foundParent.Subcards))
	}
	if foundParent.Subcards[0].ID != "sub-1" || foundParent.Subcards[0].Completed != false {
		t.Errorf("unexpected subcard ref 0: %+v", foundParent.Subcards[0])
	}
	if foundParent.Subcards[1].ID != "sub-2" || foundParent.Subcards[1].Completed != true {
		t.Errorf("unexpected subcard ref 1: %+v", foundParent.Subcards[1])
	}

	// Test GetCardsByColumnIDs retrieves parent_id correctly
	cardsInTodo, err := cache.GetCardsByColumnIDs([]string{"col-todo"})
	if err != nil {
		t.Fatalf("failed to get cards by column: %v", err)
	}
	if len(cardsInTodo) != 2 {
		t.Fatalf("expected 2 cards in col-todo, got %d", len(cardsInTodo))
	}
}

func TestSearchFTSCustomFields(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "cf_search_test.db")
	c, err := NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to init SQLiteCache: %v", err)
	}
	defer func() { _ = c.Close() }()

	now := time.Now().UTC()
	card1 := &model.Card{
		ID:        "card-cf-1",
		Title:     "デザイン調整",
		ColumnID:  "col-todo",
		Rank:      "0|a",
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/cf-1.md",
		CustomFields: []model.CustomFieldValue{
			{
				ID:    "cf-1",
				Name:  "優先度",
				Type:  model.FieldTypeDropdown,
				Value: "高",
				Options: []model.CustomFieldOption{
					{ID: "opt-1", Value: "高", Color: "#ef4444"},
					{ID: "opt-2", Value: "低", Color: "#6366f1"},
				},
				Enabled: true,
			},
			{
				ID:      "cf-2",
				Name:    "期限",
				Type:    model.FieldTypeDate,
				Value:   "2026-08-28",
				Enabled: true,
			},
			{
				ID:      "cf-3",
				Name:    "リンク",
				Type:    model.FieldTypeLink,
				Value:   "https://example.com/design-doc",
				Enabled: true,
			},
			{
				ID:      "cf-4",
				Name:    "緊急フラグ",
				Type:    model.FieldTypeCheckbox,
				Value:   true,
				Enabled: true,
			},
			{
				ID:      "cf-5",
				Name:    "非表示メモ",
				Type:    model.FieldTypeText,
				Value:   "シークレットワード",
				Enabled: false,
			},
		},
	}

	card2 := &model.Card{
		ID:        "card-cf-2",
		Title:     "備品調達",
		ColumnID:  "col-todo",
		Rank:      "0|b",
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/cf-2.md",
		CustomFields: []model.CustomFieldValue{
			{
				ID:      "cf-6",
				Name:    "見積",
				Type:    model.FieldTypeNumber,
				Value:   "42",
				Enabled: true,
			},
			{
				ID:      "cf-7",
				Name:    "未チェック",
				Type:    model.FieldTypeCheckbox,
				Value:   false,
				Enabled: true,
			},
			{
				ID:   "cf-8",
				Name: "買い物リスト",
				Type: model.FieldTypeChecklist,
				Value: []any{
					map[string]any{"id": "item-1", "text": "牛乳", "completed": false},
					map[string]any{"id": "item-2", "text": "電動ドライバー", "completed": true},
				},
				Options: []model.CustomFieldOption{
					{ID: "opt-old", Value: "不要アイテム"},
				},
				Enabled: true,
			},
			{
				ID:   "cf-9",
				Name: "参考リンク",
				Type: model.FieldTypeLink,
				Value: []any{
					map[string]any{
						"id":    "link-1",
						"label": "調達カタログ",
						"url":   "https://example.com/catalog",
					},
					map[string]any{
						"id":  "link-2",
						"url": "https://example.com/vendor-portal",
					},
				},
				Enabled: true,
			},
		},
	}

	if err := c.UpsertCard(card1); err != nil {
		t.Fatalf("failed to upsert card1: %v", err)
	}
	if err := c.UpsertCard(card2); err != nil {
		t.Fatalf("failed to upsert card2: %v", err)
	}

	testCases := []struct {
		name    string
		query   string
		wantIDs []string
	}{
		{"dropdown short 1-char LIKE", "高", []string{"card-cf-1"}},
		{"dropdown field name FTS5", "優先度", []string{"card-cf-1"}},
		{"dropdown field name + value", "優先度 高", []string{"card-cf-1"}},
		{"dropdown field name + unselected value excluded", "優先度 低", nil},
		{"dropdown unselected option excluded", "低", nil},
		{"date full FTS5", "2026-08-28", []string{"card-cf-1"}},
		{"link URL FTS5", "https://example.com/design-doc", []string{"card-cf-1"}},
		{"checkbox true matches name", "緊急フラグ", []string{"card-cf-1"}},
		{"checkbox false excluded", "未チェック", nil},
		{"disabled field excluded", "シークレットワード", nil},
		{"number short 2-char LIKE", "42", []string{"card-cf-2"}},
		{"checklist short 2-char LIKE", "牛乳", []string{"card-cf-2"}},
		{"checklist long FTS5", "電動ドライバー", []string{"card-cf-2"}},
		{"checklist unselected options excluded", "不要アイテム", nil},
		{"link list label FTS5", "調達カタログ", []string{"card-cf-2"}},
		{"link list URL FTS5", "vendor-portal", []string{"card-cf-2"}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.SearchFTS(tc.query)
			if err != nil {
				t.Fatalf("SearchFTS(%q) failed: %v", tc.query, err)
			}
			if len(got) != len(tc.wantIDs) {
				t.Fatalf("SearchFTS(%q): want %v, got %v", tc.query, tc.wantIDs, got)
			}
			for i := range tc.wantIDs {
				if got[i] != tc.wantIDs[i] {
					t.Errorf(
						"SearchFTS(%q)[%d]: want %q, got %q",
						tc.query,
						i,
						tc.wantIDs[i],
						got[i],
					)
				}
			}
		})
	}

	// Verify SyncAll preserves custom field indexing as well
	if err := c.SyncAll([]*model.Card{card1, card2}); err != nil {
		t.Fatalf("SyncAll failed: %v", err)
	}
	gotAfterSync, err := c.SearchFTS("電動ドライバー")
	if err != nil {
		t.Fatalf("SearchFTS after SyncAll failed: %v", err)
	}
	if len(gotAfterSync) != 1 || gotAfterSync[0] != "card-cf-2" {
		t.Errorf("expected ['card-cf-2'] after SyncAll, got %v", gotAfterSync)
	}
}

func TestLegacyCardsFTSMigration(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "legacy.db")

	// Create a legacy DB without parent_id/subcards in cards and without custom_fields in cards_fts
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to open raw sqlite db: %v", err)
	}
	legacySchema := `
	CREATE TABLE cards (
		id TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		column_id TEXT NOT NULL,
		rank TEXT NOT NULL,
		tags TEXT,
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL,
		file_path TEXT UNIQUE NOT NULL,
		custom_fields TEXT,
		summary TEXT
	);
	CREATE VIRTUAL TABLE cards_fts USING fts5(
		id UNINDEXED,
		title,
		content,
		tags,
		tokenize = 'trigram'
	);
	`
	if _, err := rawDB.Exec(legacySchema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("failed to create legacy schema: %v", err)
	}

	cfJSON, _ := json.Marshal([]model.CustomFieldValue{
		{
			ID:      "cf-legacy",
			Name:    "担当者",
			Type:    model.FieldTypeText,
			Value:   "佐藤太郎",
			Enabled: true,
		},
	})
	now := time.Now().UTC()
	if _, err := rawDB.Exec(
		`INSERT INTO cards (id, title, column_id, rank, tags, created_at, updated_at, file_path, custom_fields, summary)
		 VALUES (?, ?, 'col-todo', '0|a', '["backend"]', ?, ?, '/tmp/legacy.md', ?, '')`,
		"legacy-1",
		"レガシーカード",
		now,
		now,
		string(cfJSON),
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("failed to insert legacy card: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO cards_fts (id, title, content, tags) VALUES (?, ?, ?, ?)`,
		"legacy-1",
		"レガシーカード",
		"本文に含まれる重要キーワード",
		"backend",
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("failed to insert legacy fts row: %v", err)
	}
	_ = rawDB.Close()

	// Re-open with NewSQLiteCache to trigger automatic FTS migration
	c, err := NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteCache migration failed: %v", err)
	}
	defer func() { _ = c.Close() }()

	// Custom field value must be searchable immediately after migration
	idsCF, err := c.SearchFTS("佐藤太郎")
	if err != nil {
		t.Fatalf("SearchFTS custom field after migration failed: %v", err)
	}
	if len(idsCF) != 1 || idsCF[0] != "legacy-1" {
		t.Errorf("expected ['legacy-1'] for custom field after migration, got %v", idsCF)
	}

	// Existing body content must also be preserved after migration
	idsContent, err := c.SearchFTS("重要キーワード")
	if err != nil {
		t.Fatalf("SearchFTS content after migration failed: %v", err)
	}
	if len(idsContent) != 1 || idsContent[0] != "legacy-1" {
		t.Errorf("expected ['legacy-1'] for content after migration, got %v", idsContent)
	}
}

func TestPruneUnusedTagsOnUpdateAndDelete(t *testing.T) {
	tmpDir := t.TempDir()
	c, err := NewSQLiteCache(filepath.Join(tmpDir, "tags_prune.db"))
	if err != nil {
		t.Fatalf("failed to init SQLiteCache: %v", err)
	}
	defer func() { _ = c.Close() }()

	now := time.Now().UTC()
	card1 := &model.Card{
		ID:        "card-1",
		Title:     "Card 1",
		ColumnID:  "col-todo",
		Rank:      "0|a",
		Tags:      []string{"keep", "remove-me"},
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/card-1.md",
	}
	card2 := &model.Card{
		ID:        "card-2",
		Title:     "Card 2",
		ColumnID:  "col-todo",
		Rank:      "0|b",
		Tags:      []string{"keep", "only-card2"},
		CreatedAt: now,
		UpdatedAt: now,
		FilePath:  "/tmp/card-2.md",
	}
	if err := c.UpsertCard(card1); err != nil {
		t.Fatalf("UpsertCard card1 failed: %v", err)
	}
	if err := c.UpsertCard(card2); err != nil {
		t.Fatalf("UpsertCard card2 failed: %v", err)
	}

	// Remove "remove-me" from card1
	card1.Tags = []string{"keep"}
	if err := c.UpsertCard(card1); err != nil {
		t.Fatalf("UpsertCard card1 update failed: %v", err)
	}

	tags, err := c.GetAllTags()
	if err != nil {
		t.Fatalf("GetAllTags failed: %v", err)
	}
	for _, tag := range tags {
		if tag == "remove-me" {
			t.Errorf("expected 'remove-me' to be pruned after update, got %v", tags)
		}
	}

	// Delete card2 -> "only-card2" should be pruned, "keep" should remain
	if err := c.DeleteCard("card-2"); err != nil {
		t.Fatalf("DeleteCard card2 failed: %v", err)
	}
	tagsAfterDelete, err := c.GetAllTags()
	if err != nil {
		t.Fatalf("GetAllTags after delete failed: %v", err)
	}
	if len(tagsAfterDelete) != 1 || tagsAfterDelete[0] != "keep" {
		t.Errorf("expected only ['keep'] remaining after delete, got %v", tagsAfterDelete)
	}
}

func TestBatchLookupChunkingAndDeduplication(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "chunk_test.db")
	c, err := NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to init SQLiteCache: %v", err)
	}
	defer func() { _ = c.Close() }()

	now := time.Now().UTC()
	parentID := "parent-chunk-1"
	subID := "sub-chunk-1"
	if err := c.SyncAll([]*model.Card{
		{
			ID:        parentID,
			Title:     "Parent",
			ColumnID:  "col-todo",
			Rank:      "0|a",
			CreatedAt: now,
			UpdatedAt: now,
			FilePath:  "/tmp/parent.md",
		},
		{
			ID:        subID,
			ParentID:  parentID,
			Title:     "Sub",
			Rank:      "0|a",
			CreatedAt: now,
			UpdatedAt: now,
			FilePath:  "/tmp/sub.md",
		},
	}); err != nil {
		t.Fatalf("SyncAll failed: %v", err)
	}

	// Build a slice exceeding sqliteInClauseChunkSize with duplicate target IDs across chunks
	manyIDs := make([]string, 0, sqliteInClauseChunkSize+10)
	manyIDs = append(manyIDs, parentID, subID)
	for i := range sqliteInClauseChunkSize + 5 {
		manyIDs = append(manyIDs, fmt.Sprintf("missing-%d", i))
	}
	manyIDs = append(manyIDs, parentID, subID)

	cardsByID, err := c.GetCardsByIDs(manyIDs)
	if err != nil {
		t.Fatalf("GetCardsByIDs failed: %v", err)
	}
	if len(cardsByID) != 2 || cardsByID[parentID] == nil || cardsByID[subID] == nil {
		t.Fatalf("expected 2 matched cards across chunks, got %+v", cardsByID)
	}

	subsByParent, err := c.GetSubcardsByParentIDs(manyIDs)
	if err != nil {
		t.Fatalf("GetSubcardsByParentIDs failed: %v", err)
	}
	if len(subsByParent[parentID]) != 1 || subsByParent[parentID][0].ID != subID {
		t.Fatalf(
			"expected 1 deduplicated subcard for %s, got %+v",
			parentID,
			subsByParent[parentID],
		)
	}
}
