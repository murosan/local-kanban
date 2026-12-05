package markdown

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/murosan/local-kanban/pkg/cache"
	"github.com/murosan/local-kanban/pkg/model"
)

func TestStoreCRUD(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "kanban_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	card := &model.Card{
		Title:    "Test Card 1",
		ColumnID: "col-todo",
		Rank:     "0|m",
		Tags:     []string{"go", "test"},
		Content:  "## Details\n- Test item",
	}

	// 1. Create
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	if card.ID == "" {
		t.Errorf("expected generated ID, got empty string")
	}

	// 2. Read
	cards, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("failed to get cards: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("expected 1 card, got %d", len(cards))
	}
	if cards[0].Title != "Test Card 1" {
		t.Errorf("expected Title 'Test Card 1', got '%s'", cards[0].Title)
	}
	if cards[0].Content != "## Details\n- Test item" {
		t.Errorf("content mismatch")
	}

	// 3. Update
	cards[0].ColumnID = "col-in-progress"
	cards[0].Rank = "0|t"
	if err := store.SaveCard(cards[0]); err != nil {
		t.Fatalf("failed to update card: %v", err)
	}

	updatedCard, err := store.GetCardByID(card.ID)
	if err != nil {
		t.Fatalf("failed to get card by ID: %v", err)
	}
	if updatedCard.ColumnID != "col-in-progress" {
		t.Errorf("expected ColumnID 'col-in-progress', got '%s'", updatedCard.ColumnID)
	}

	// 4. Delete
	if err := store.DeleteCard(card.ID); err != nil {
		t.Fatalf("failed to delete card: %v", err)
	}

	cardsAfterDelete, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("failed to list cards after delete: %v", err)
	}
	if len(cardsAfterDelete) != 0 {
		t.Errorf("expected 0 cards after delete, got %d", len(cardsAfterDelete))
	}
}

func TestBoardConfigMigration(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	legacyConfigJSON := `{
  "columns": [
    {
      "id": "col-todo",
      "title": "Todo Legacy",
      "visible": true,
      "order": 1
    },
    {
      "id": "col-done",
      "title": "Done Legacy",
      "visible": true,
      "order": 2
    }
  ],
  "language": "ja"
}`

	configPath := tmpDir + "/.kanban_config.json"
	if err := os.WriteFile(configPath, []byte(legacyConfigJSON), 0o644); err != nil {
		t.Fatalf("failed to write legacy config: %v", err)
	}

	cfg, err := store.GetBoardConfig()
	if err != nil {
		t.Fatalf("GetBoardConfig failed: %v", err)
	}

	if cfg.Version != model.CurrentBoardConfigVersion {
		t.Errorf("expected version %d, got %d", model.CurrentBoardConfigVersion, cfg.Version)
	}

	if len(cfg.Columns) != 2 {
		t.Fatalf("expected 2 columns, got %d", len(cfg.Columns))
	}

	if cfg.Columns[0].Name != "Todo Legacy" {
		t.Errorf("expected Name 'Todo Legacy', got '%s'", cfg.Columns[0].Name)
	}
	if cfg.Columns[1].Name != "Done Legacy" {
		t.Errorf("expected Name 'Done Legacy', got '%s'", cfg.Columns[1].Name)
	}

	// Verify migrated file content on disk
	cleanConfigPath := filepath.Clean(configPath)
	diskData, err := os.ReadFile(cleanConfigPath) // #nosec G304
	if err != nil {
		t.Fatalf("failed to read migrated config file: %v", err)
	}

	diskStr := string(diskData)
	if diskStr == legacyConfigJSON {
		t.Errorf("expected disk file to be updated with migrated JSON")
	}
}

func TestBoardConfigColumnSettingsRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	boolPtr := func(v bool) *bool { return &v }

	cfg := &model.BoardConfig{
		Version: model.CurrentBoardConfigVersion,
		Columns: []model.Column{
			{
				ID:      "col-todo",
				Name:    "Todo",
				Visible: true,
				Order:   1,
			},
			{
				ID:      "col-done",
				Name:    "Done",
				Visible: true,
				Order:   2,
				Settings: &model.ColumnSettings{
					ShowCards:       boolPtr(false),
					ShowCardDetails: boolPtr(false),
				},
			},
			{
				ID:      "col-template",
				Name:    "Template",
				Visible: true,
				Order:   3,
				Settings: &model.ColumnSettings{
					ShowCards:       boolPtr(true),
					ShowCardDetails: boolPtr(false),
				},
			},
		},
		Language: "ja",
	}

	if err := store.SaveBoardConfig(cfg); err != nil {
		t.Fatalf("SaveBoardConfig failed: %v", err)
	}

	loaded, err := store.GetBoardConfig()
	if err != nil {
		t.Fatalf("GetBoardConfig failed: %v", err)
	}

	if len(loaded.Columns) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(loaded.Columns))
	}

	if !loaded.Columns[0].Settings.IsShowCards() ||
		!loaded.Columns[0].Settings.IsShowCardDetails() {
		t.Errorf("expected nil settings to default to true, got %+v", loaded.Columns[0].Settings)
	}
	if loaded.Columns[1].Settings == nil ||
		loaded.Columns[1].Settings.IsShowCards() ||
		loaded.Columns[1].Settings.IsShowCardDetails() {
		t.Errorf(
			"expected col-done settings to preserve false values, got %+v",
			loaded.Columns[1].Settings,
		)
	}
	if loaded.Columns[2].Settings == nil ||
		!loaded.Columns[2].Settings.IsShowCards() ||
		loaded.Columns[2].Settings.IsShowCardDetails() {
		t.Errorf(
			"expected col-template settings to preserve show_cards=true, show_card_details=false, got %+v",
			loaded.Columns[2].Settings,
		)
	}

	// Ensure columns with show_cards=false remain visible to card queries so counts & search work
	doneCard := &model.Card{Title: "Finished Card", ColumnID: "col-done", Rank: "0|a"}
	if err := store.SaveCard(doneCard); err != nil {
		t.Fatalf("SaveCard failed: %v", err)
	}
	visibleCards, err := store.GetVisibleCards()
	if err != nil {
		t.Fatalf("GetVisibleCards failed: %v", err)
	}
	if len(visibleCards) != 1 || visibleCards[0].ID != doneCard.ID {
		t.Errorf(
			"expected card in column with show_cards=false to remain in GetVisibleCards, got %+v",
			visibleCards,
		)
	}
}

func TestGetAllCardsEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	cards, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("GetAllCards failed: %v", err)
	}
	if cards == nil {
		t.Errorf("expected non-nil cards slice, got nil")
	}
	if len(cards) != 0 {
		t.Errorf("expected 0 cards, got %d", len(cards))
	}

	data, err := json.Marshal(cards)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if string(data) != "[]" {
		t.Errorf("expected JSON '[]', got '%s'", string(data))
	}
}

func TestGetVisibleCardsAndColumnFiltering(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	// 1. Setup board config with visible and hidden columns
	cfg := &model.BoardConfig{
		Version: model.CurrentBoardConfigVersion,
		Columns: []model.Column{
			{ID: "col-todo", Name: "Todo", Visible: true},
			{ID: "col-hidden", Name: "Hidden", Visible: false},
			{ID: "col-done", Name: "Done", Visible: true},
		},
	}
	if err := store.SaveBoardConfig(cfg); err != nil {
		t.Fatalf("failed to save board config: %v", err)
	}

	// 2. Create cards in various columns
	t1 := &model.Card{Title: "Card Todo", ColumnID: "col-todo", Rank: "0|a"}
	t2 := &model.Card{Title: "Card Hidden", ColumnID: "col-hidden", Rank: "0|b"}
	t3 := &model.Card{Title: "Card Deleted Col", ColumnID: "col-deleted", Rank: "0|c"}
	t4 := &model.Card{Title: "Card Done", ColumnID: "col-done", Rank: "0|d"}

	for _, card := range []*model.Card{t1, t2, t3, t4} {
		if err := store.SaveCard(card); err != nil {
			t.Fatalf("failed to save card %s: %v", card.Title, err)
		}
	}

	// 3. Test GetVisibleCards without cache
	visCards, err := store.GetVisibleCards()
	if err != nil {
		t.Fatalf("GetVisibleCards failed: %v", err)
	}
	if len(visCards) != 2 {
		t.Fatalf("expected 2 visible cards, got %d", len(visCards))
	}
	expectedTitles := map[string]bool{"Card Todo": true, "Card Done": true}
	for _, vt := range visCards {
		if !expectedTitles[vt.Title] {
			t.Errorf("unexpected card in visible list: %s", vt.Title)
		}
	}

	// 4. Set SQLite cache and sync
	dbPath := filepath.Join(tmpDir, "cache.db")
	c, err := cache.NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = c.Close() }()
	store.SetCache(c)

	if err := store.SyncCache(); err != nil {
		t.Fatalf("failed to sync cache: %v", err)
	}

	// 5. Test GetVisibleCards with cache
	visCardsCache, err := store.GetVisibleCards()
	if err != nil {
		t.Fatalf("GetVisibleCards with cache failed: %v", err)
	}
	if len(visCardsCache) != 2 {
		t.Fatalf("expected 2 visible cards with cache, got %d", len(visCardsCache))
	}
	for _, vt := range visCardsCache {
		if !expectedTitles[vt.Title] {
			t.Errorf("unexpected card in visible list with cache: %s", vt.Title)
		}
	}

	// 6. Test GetCardsByColumnID with cache
	todoCards, err := store.GetCardsByColumnID("col-todo")
	if err != nil {
		t.Fatalf("GetCardsByColumnID failed: %v", err)
	}
	if len(todoCards) != 1 || todoCards[0].Title != "Card Todo" {
		t.Errorf("expected 1 card ('Card Todo') for col-todo, got %v", todoCards)
	}

	// 7. Hidden/deleted column direct query should return empty
	hiddenCards, err := store.GetCardsByColumnID("col-deleted")
	if err != nil {
		t.Fatalf("GetCardsByColumnID for deleted col failed: %v", err)
	}
	if len(hiddenCards) != 0 {
		t.Errorf("expected 0 cards for deleted col, got %d", len(hiddenCards))
	}
}

func TestLegacyCardCustomFieldsMigration(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	legacyCardMD := `---
id: card-legacy-1
title: Legacy Card
column_id: col-todo
rank: 0|a
custom_fields:
  cf-priority:
    field_id: cf-priority
    value: High
    enabled: true
---

Body content
`
	cardPath := filepath.Join(tmpDir, "legacy_card.md")
	if err := os.WriteFile(cardPath, []byte(legacyCardMD), 0o644); err != nil {
		t.Fatalf("failed to write legacy card file: %v", err)
	}

	card, err := store.GetCardByID("card-legacy-1")
	if err != nil {
		t.Fatalf("failed to read legacy card: %v", err)
	}

	if card.Version != model.CurrentCardVersion {
		t.Errorf("expected card version %d, got %d", model.CurrentCardVersion, card.Version)
	}

	if len(card.CustomFields) != 1 {
		t.Fatalf("expected 1 custom field in array, got %d", len(card.CustomFields))
	}

	cf := card.CustomFields[0]
	if cf.ID != "cf-priority" || cf.Value != "High" {
		t.Errorf("unexpected custom field migrated: %+v", cf)
	}
}

func TestChecklistCustomField(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	checklistItems := []map[string]any{
		{"id": "item-1", "text": "Design API", "completed": true},
		{"id": "item-2", "text": "Implement backend", "completed": false},
	}

	card := &model.Card{
		Title:    "Checklist Test Card",
		ColumnID: "col-todo",
		Rank:     "0|m",
		CustomFields: []model.CustomFieldValue{
			{
				ID:      "cf-checklist-1",
				Name:    "Subcards",
				Type:    model.FieldTypeChecklist,
				Value:   checklistItems,
				Enabled: true,
			},
		},
		Content: "Card with checklist field",
	}

	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card with checklist: %v", err)
	}

	loadedCard, err := store.GetCardByID(card.ID)
	if err != nil {
		t.Fatalf("failed to get card: %v", err)
	}

	if len(loadedCard.CustomFields) != 1 {
		t.Fatalf("expected 1 custom field, got %d", len(loadedCard.CustomFields))
	}

	cf := loadedCard.CustomFields[0]
	if cf.Type != model.FieldTypeChecklist {
		t.Errorf("expected type %s, got %s", model.FieldTypeChecklist, cf.Type)
	}

	// Verify items survived roundtrip
	items, ok := cf.Value.([]any)
	if !ok {
		t.Fatalf("expected []any for checklist value, got %T (%+v)", cf.Value, cf.Value)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
}

func TestLinkListCustomField(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	linkItems := []model.LinkItem{
		{ID: "link-1", URL: "https://example.com/spec", Label: "仕様書"},
		{ID: "link-2", URL: "vscode://file/workspace/app.go"},
	}

	card := &model.Card{
		Title:    "Link List Test Card",
		ColumnID: "col-todo",
		Rank:     "0|m",
		CustomFields: []model.CustomFieldValue{
			{
				ID:      "cf-link-1",
				Name:    "関連リンク",
				Type:    model.FieldTypeLink,
				Value:   linkItems,
				Enabled: true,
			},
		},
		Content: "Card with multiple links",
	}

	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card with link list: %v", err)
	}

	loadedCard, err := store.GetCardByID(card.ID)
	if err != nil {
		t.Fatalf("failed to get card: %v", err)
	}

	if len(loadedCard.CustomFields) != 1 {
		t.Fatalf("expected 1 custom field, got %d", len(loadedCard.CustomFields))
	}

	cf := loadedCard.CustomFields[0]
	if cf.Type != model.FieldTypeLink {
		t.Errorf("expected type %s, got %s", model.FieldTypeLink, cf.Type)
	}

	items, ok := cf.Value.([]any)
	if !ok {
		t.Fatalf("expected []any for link list value, got %T (%+v)", cf.Value, cf.Value)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 link items, got %d", len(items))
	}
	first, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any for first link item, got %T", items[0])
	}
	if first["label"] != "仕様書" || first["url"] != "https://example.com/spec" {
		t.Errorf("unexpected first link item: %+v", first)
	}
	second, ok := items[1].(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any for second link item, got %T", items[1])
	}
	if second["url"] != "vscode://file/workspace/app.go" {
		t.Errorf("unexpected second link item: %+v", second)
	}
}

func TestSubcardsCRUDAndCascade(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	cacheDBPath := filepath.Join(tmpDir, "cache.db")
	c, err := cache.NewSQLiteCache(cacheDBPath)
	if err != nil {
		t.Fatalf("failed to init cache: %v", err)
	}
	defer func() { _ = c.Close() }()
	store.SetCache(c)

	parent := &model.Card{
		Title:    "Parent Card",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Content:  "Parent content",
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}

	sub1 := &model.Card{
		ParentID: parent.ID,
		Title:    "Subcard 1",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Content:  "Subcard 1 content",
	}
	if err := store.SaveCard(sub1); err != nil {
		t.Fatalf("failed to save sub1: %v", err)
	}

	sub2 := &model.Card{
		ParentID: parent.ID,
		Title:    "Subcard 2",
		ColumnID: "col-done",
		Rank:     "0|b",
		Content:  "Subcard 2 content",
	}
	if err := store.SaveCard(sub2); err != nil {
		t.Fatalf("failed to save sub2: %v", err)
	}

	// Verify GetSubcardsByParentID
	subcards, err := store.GetSubcardsByParentID(parent.ID)
	if err != nil {
		t.Fatalf("failed to get subcards: %v", err)
	}
	if len(subcards) != 2 {
		t.Fatalf("expected 2 subcards, got %d", len(subcards))
	}

	// Verify subcard markdown file contains parent_id
	loadedSub1, err := store.GetCardByID(sub1.ID)
	if err != nil {
		t.Fatalf("failed to get sub1: %v", err)
	}
	if loadedSub1.ParentID != parent.ID {
		t.Errorf("expected parent_id %s, got %s", parent.ID, loadedSub1.ParentID)
	}

	// Cascade delete parent
	if err := store.DeleteCard(parent.ID); err != nil {
		t.Fatalf("failed to delete parent: %v", err)
	}

	// Verify parent and all subcards are deleted
	allCards, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("failed to get all cards: %v", err)
	}
	if len(allCards) != 0 {
		t.Errorf("expected 0 cards after cascade delete, got %d", len(allCards))
	}
}

func TestValidateParentID(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	// Empty parentID is always valid
	if err := store.ValidateParentID("any-id", ""); err != nil {
		t.Errorf("expected empty parent_id to be valid, got %v", err)
	}

	// 1. Non-existent parent
	if err := store.ValidateParentID("card-1", "non-existent-id"); err == nil {
		t.Error("expected error for non-existent parent, got nil")
	}

	// 2. Self parent
	if err := store.ValidateParentID("card-1", "card-1"); err == nil {
		t.Error("expected error for self-parent, got nil")
	}

	// Create root cards A and B
	cardA := &model.Card{Title: "Card A", ColumnID: "col-todo", Rank: "0|a"}
	if err := store.SaveCard(cardA); err != nil {
		t.Fatalf("failed to save cardA: %v", err)
	}
	cardB := &model.Card{Title: "Card B", ColumnID: "col-todo", Rank: "0|b"}
	if err := store.SaveCard(cardB); err != nil {
		t.Fatalf("failed to save cardB: %v", err)
	}

	// Valid parent setting: B is parent of A
	if err := store.ValidateParentID(cardA.ID, cardB.ID); err != nil {
		t.Errorf("expected valid parent setting, got %v", err)
	}

	// Make sub1 a subcard of cardA
	sub1 := &model.Card{ParentID: cardA.ID, Title: "Sub 1", ColumnID: "col-todo", Rank: "0|a"}
	if err := store.SaveCard(sub1); err != nil {
		t.Fatalf("failed to save sub1: %v", err)
	}

	// 3. Multi-level nesting: setting sub1 as parent of cardB should fail (sub1 is already a subcard)
	if err := store.ValidateParentID(cardB.ID, sub1.ID); err == nil {
		t.Error("expected error when setting a subcard as parent, got nil")
	}

	// 4. Card with existing subcards cannot become a subcard of another card: cardA has sub1, so cardA cannot have parent cardB
	if err := store.ValidateParentID(cardA.ID, cardB.ID); err == nil {
		t.Error("expected error when card with subcards tries to become a subcard, got nil")
	}
}

func TestGetSubcardsByParentID_UnlistedSubcards(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	cacheDBPath := filepath.Join(tmpDir, "cache.db")
	c, err := cache.NewSQLiteCache(cacheDBPath)
	if err != nil {
		t.Fatalf("failed to init cache: %v", err)
	}
	defer func() { _ = c.Close() }()
	store.SetCache(c)

	parent := &model.Card{
		Title:    "Parent Card",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Content:  "Parent content",
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}

	sub1 := &model.Card{
		ParentID: parent.ID,
		Title:    "Subcard 1",
		ColumnID: "col-todo",
		Rank:     "0|a",
	}
	if err := store.SaveCard(sub1); err != nil {
		t.Fatalf("failed to save sub1: %v", err)
	}

	// Register sub1 in parent.Subcards
	parent.Subcards = []model.SubcardRef{
		{ID: sub1.ID, Completed: false},
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to update parent with sub1: %v", err)
	}

	// sub2 has parent_id set, but is not yet in parent.Subcards (e.g. linked via existing card)
	sub2 := &model.Card{
		ParentID: parent.ID,
		Title:    "Subcard 2 (linked existing)",
		ColumnID: "col-todo",
		Rank:     "0|b",
	}
	if err := store.SaveCard(sub2); err != nil {
		t.Fatalf("failed to save sub2: %v", err)
	}

	subcards, err := store.GetSubcardsByParentID(parent.ID)
	if err != nil {
		t.Fatalf("failed to get subcards: %v", err)
	}
	if len(subcards) != 2 {
		t.Fatalf(
			"expected 2 subcards even when sub2 is not yet listed in parent.Subcards, got %d",
			len(subcards),
		)
	}
}

func TestGetCardByIDPreservesContentWithCache(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	c, err := cache.NewSQLiteCache(filepath.Join(tmpDir, "cache.db"))
	if err != nil {
		t.Fatalf("failed to init cache: %v", err)
	}
	defer func() { _ = c.Close() }()
	store.SetCache(c)

	card := &model.Card{
		Title:    "Body Preservation Card",
		ColumnID: "col-todo",
		Rank:     "0|i0000i",
		Content:  "# Details\n\nImportant markdown body that must never be lost.",
	}
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	loaded, err := store.GetCardByID(card.ID)
	if err != nil {
		t.Fatalf("GetCardByID failed: %v", err)
	}
	if loaded.Content != card.Content {
		t.Fatalf("expected content %q, got %q", card.Content, loaded.Content)
	}

	// Simulate partial update (e.g. moving column without touching Content)
	loaded.ColumnID = "col-done"
	if err := store.SaveCard(loaded); err != nil {
		t.Fatalf("failed to save updated card: %v", err)
	}

	reloaded, err := store.GetCardByID(card.ID)
	if err != nil {
		t.Fatalf("GetCardByID after update failed: %v", err)
	}
	if reloaded.Content != card.Content {
		t.Fatalf(
			"expected content preserved after update %q, got %q",
			card.Content,
			reloaded.Content,
		)
	}

	// Clearing content must also clear summary in cache
	reloaded.Content = ""
	if err := store.SaveCard(reloaded); err != nil {
		t.Fatalf("failed to save cleared content: %v", err)
	}
	cachedCards, err := store.GetVisibleCards()
	if err != nil {
		t.Fatalf("GetVisibleCards failed: %v", err)
	}
	if len(cachedCards) != 1 || cachedCards[0].Summary != "" {
		t.Fatalf("expected cleared summary after clearing content, got %+v", cachedCards)
	}
}

func TestDeleteCardCascadeWithoutCache(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	parent := &model.Card{Title: "Parent", ColumnID: "col-todo", Rank: "0|a"}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}

	// Subcard only linked via ParentID (not listed in parent.Subcards)
	unlistedChild := &model.Card{
		ParentID: parent.ID,
		Title:    "Unlisted Child",
		ColumnID: "col-todo",
		Rank:     "0|b",
	}
	if err := store.SaveCard(unlistedChild); err != nil {
		t.Fatalf("failed to save child: %v", err)
	}

	if err := store.DeleteCard(parent.ID); err != nil {
		t.Fatalf("DeleteCard failed: %v", err)
	}

	remaining, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("GetAllCards failed: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf(
			"expected 0 remaining cards after cascade delete without cache, got %d",
			len(remaining),
		)
	}
}

func TestParseCardContentCRLFAndUnversionedSubcards(t *testing.T) {
	raw := "---\r\nid: card-unversioned\r\ntitle: Unversioned\r\ncolumn_id: col-todo\r\nrank: 0|a\r\nsubcards:\r\n  - id: sub-1\r\n    completed: true\r\n---\r\n\r\nLine 1\r\nLine 2"
	card, err := parseCardContent(raw)
	if err != nil {
		t.Fatalf("parseCardContent failed: %v", err)
	}
	if len(card.Subcards) != 1 || card.Subcards[0].ID != "sub-1" || !card.Subcards[0].Completed {
		t.Errorf("expected subcards preserved on unversioned card, got %+v", card.Subcards)
	}
	if card.Content != "Line 1\nLine 2" {
		t.Errorf("expected normalized content 'Line 1\\nLine 2', got %q", card.Content)
	}
}

func TestConcurrentGetVisibleColumnIDsWithLegacyConfig(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	legacyConfigJSON := `{"columns":[{"id":"col-todo","title":"Todo","visible":true}]}`
	if err := os.WriteFile(
		filepath.Join(tmpDir, ".kanban_config.json"),
		[]byte(legacyConfigJSON),
		0o644,
	); err != nil {
		t.Fatalf("failed to write legacy config: %v", err)
	}

	done := make(chan struct{})
	for range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 20 {
				ids, err := store.GetVisibleColumnIDs()
				if err != nil || len(ids) != 1 || ids[0] != "col-todo" {
					t.Errorf("unexpected visible column IDs: %v, err=%v", ids, err)
					return
				}
			}
		}()
	}
	for range 8 {
		<-done
	}
}

func TestInsertSubcardLinkAfter(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	parent := &model.Card{
		Title:    "Parent",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Subcards: []model.SubcardRef{
			{ID: "sub-1", Completed: true},
			{ID: "sub-2", Completed: false},
		},
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}

	if err := store.InsertSubcardLinkAfter(parent.ID, "sub-1", "sub-1-copy", true); err != nil {
		t.Fatalf("InsertSubcardLinkAfter failed: %v", err)
	}

	reloaded, err := store.GetCardByID(parent.ID)
	if err != nil {
		t.Fatalf("GetCardByID failed: %v", err)
	}
	if len(reloaded.Subcards) != 3 {
		t.Fatalf("expected 3 subcards, got %d", len(reloaded.Subcards))
	}
	if reloaded.Subcards[0].ID != "sub-1" ||
		reloaded.Subcards[1].ID != "sub-1-copy" ||
		!reloaded.Subcards[1].Completed ||
		reloaded.Subcards[2].ID != "sub-2" {
		t.Errorf("unexpected subcard order: %+v", reloaded.Subcards)
	}
}

func TestArchivedColumnsAndBoardLanesPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	archivedAt := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	cfg := &model.BoardConfig{
		Version: model.CurrentBoardConfigVersion,
		Columns: []model.Column{
			{ID: "col-todo", Name: "Todo", Visible: true, Order: 1},
			{ID: "col-hidden", Name: "Hidden", Visible: false, Order: 2},
			{
				ID:         "col-archived",
				Name:       "Archived",
				Visible:    true,
				Archived:   true,
				ArchivedAt: &archivedAt,
				Order:      3,
			},
			{ID: "col-done", Name: "Done", Visible: true, Order: 4},
		},
		Lanes: []model.BoardLane{
			{ID: "lane-1", ColumnIDs: []string{"col-todo", "col-archived", "col-hidden"}},
		},
	}
	if err := store.SaveBoardConfig(cfg); err != nil {
		t.Fatalf("SaveBoardConfig failed: %v", err)
	}

	loaded, err := store.GetBoardConfig()
	if err != nil {
		t.Fatalf("GetBoardConfig failed: %v", err)
	}
	if !loaded.Columns[2].Archived || loaded.Columns[2].ArchivedAt == nil ||
		!loaded.Columns[2].ArchivedAt.Equal(archivedAt) {
		t.Errorf("expected archived metadata to persist, got %+v", loaded.Columns[2])
	}
	// Lanes should be normalized: archived col removed, unplaced active col-done appended
	if len(loaded.Lanes) != 2 {
		t.Fatalf("expected 2 normalized lanes, got %d: %+v", len(loaded.Lanes), loaded.Lanes)
	}
	if len(loaded.Lanes[0].ColumnIDs) != 2 ||
		loaded.Lanes[0].ColumnIDs[0] != "col-todo" ||
		loaded.Lanes[0].ColumnIDs[1] != "col-hidden" {
		t.Errorf("unexpected first lane: %+v", loaded.Lanes[0])
	}
	if len(loaded.Lanes[1].ColumnIDs) != 1 || loaded.Lanes[1].ColumnIDs[0] != "col-done" {
		t.Errorf("unexpected second lane: %+v", loaded.Lanes[1])
	}

	_ = store.SaveCard(&model.Card{Title: "T-Todo", ColumnID: "col-todo", Rank: "0|a"})
	_ = store.SaveCard(&model.Card{Title: "T-Hidden", ColumnID: "col-hidden", Rank: "0|b"})
	_ = store.SaveCard(&model.Card{Title: "T-Archived", ColumnID: "col-archived", Rank: "0|c"})
	_ = store.SaveCard(&model.Card{Title: "T-Done", ColumnID: "col-done", Rank: "0|d"})

	visibleCards, err := store.GetVisibleCards()
	if err != nil {
		t.Fatalf("GetVisibleCards failed: %v", err)
	}
	if len(visibleCards) != 2 {
		t.Fatalf("expected 2 board-visible cards, got %d", len(visibleCards))
	}

	activeCards, err := store.GetActiveCards()
	if err != nil {
		t.Fatalf("GetActiveCards failed: %v", err)
	}
	if len(activeCards) != 3 {
		t.Fatalf(
			"expected 3 active cards (including hidden, excluding archived), got %d",
			len(activeCards),
		)
	}

	allDefinedCards, err := store.GetCardsByColumnFilter(true, true)
	if err != nil {
		t.Fatalf("GetCardsByColumnFilter failed: %v", err)
	}
	if len(allDefinedCards) != 4 {
		t.Fatalf(
			"expected 4 cards when including hidden and archived, got %d",
			len(allDefinedCards),
		)
	}
}

func TestGetSubcardsByParentIDsUnsyncedCacheFallback(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}

	parent := &model.Card{Title: "Parent", ColumnID: "col-todo", Rank: "0|a"}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}
	// Subcard linked only via ParentID (not in parent.Subcards)
	sub := &model.Card{Title: "Legacy Subcard", ParentID: parent.ID, Rank: "0|a"}
	if err := store.SaveCard(sub); err != nil {
		t.Fatalf("failed to save subcard: %v", err)
	}

	dbPath := filepath.Join(tmpDir, "cache.db")
	c, err := cache.NewSQLiteCache(dbPath)
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = c.Close() }()

	// Attach cache without calling SyncCache yet -> must fall back to disk scan
	store.SetCache(c)
	if store.IsCacheSynced() {
		t.Fatalf("expected IsCacheSynced() to be false before SyncCache")
	}
	unsynced := store.GetSubcardsByParentIDs([]*model.Card{parent})
	if len(unsynced[parent.ID]) != 1 || unsynced[parent.ID][0].ID != sub.ID {
		t.Fatalf(
			"expected disk fallback to find subcard %s before SyncCache, got %+v",
			sub.ID,
			unsynced[parent.ID],
		)
	}
	unsyncedSingle, err := store.GetSubcardsByParentID(parent.ID)
	if err != nil || len(unsyncedSingle) != 1 || unsyncedSingle[0].ID != sub.ID {
		t.Fatalf(
			"expected GetSubcardsByParentID disk fallback to find subcard %s, got %+v (err=%v)",
			sub.ID,
			unsyncedSingle,
			err,
		)
	}

	// After SyncCache, cache path must also return the subcard, skip orphan refs, and deduplicate refs
	if err := store.SyncCache(); err != nil {
		t.Fatalf("SyncCache failed: %v", err)
	}
	if !store.IsCacheSynced() {
		t.Fatalf("expected IsCacheSynced() to be true after SyncCache")
	}
	parentWithOrphanAndDup := *parent
	parentWithOrphanAndDup.Subcards = []model.SubcardRef{
		{ID: "missing-orphan-id", Completed: false},
		{ID: sub.ID, Completed: true},
		{ID: sub.ID, Completed: false},
	}
	synced := store.GetSubcardsByParentIDs([]*model.Card{&parentWithOrphanAndDup})
	if len(synced[parent.ID]) != 1 || synced[parent.ID][0].ID != sub.ID ||
		!synced[parent.ID][0].Completed {
		t.Fatalf(
			"expected synced cache to return 1 deduplicated subcard %s, got %+v",
			sub.ID,
			synced[parent.ID],
		)
	}

	// Unsynced cache with stale rows must fall back to disk for column/visible/tags queries
	staleCard := &model.Card{
		ID:       "stale-only-in-cache",
		Title:    "Stale Card",
		ColumnID: "col-todo",
		Rank:     "0|z",
		Tags:     []string{"stale-tag"},
	}
	if err := c.UpsertCard(staleCard); err != nil {
		t.Fatalf("failed to seed stale cache row: %v", err)
	}
	store.SetCache(c) // marks cacheSynced = false
	if store.IsCacheSynced() {
		t.Fatalf("expected IsCacheSynced() to be false after SetCache")
	}
	colCards, err := store.GetColumnCards("col-todo")
	if err != nil {
		t.Fatalf("GetColumnCards failed: %v", err)
	}
	if len(colCards) != 1 || colCards[0].ID != parent.ID {
		t.Fatalf("expected disk fallback to ignore stale cache row, got %+v", colCards)
	}
	tags, err := store.GetAllTags()
	if err != nil {
		t.Fatalf("GetAllTags failed: %v", err)
	}
	if len(tags) != 0 {
		t.Fatalf("expected disk fallback tags to exclude stale-tag, got %v", tags)
	}

	// Unsynced cache with stale FilePath must be ignored by GetCardByID
	otherDir := t.TempDir()
	staleFilePath := filepath.Join(otherDir, "stale_parent.md")
	staleContent, serErr := serializeCard(&model.Card{
		ID:       parent.ID,
		Title:    "Stale External Copy",
		ColumnID: "col-todo",
		Rank:     "0|a",
	})
	if serErr != nil {
		t.Fatalf("serializeCard failed: %v", serErr)
	}
	if writeErr := os.WriteFile(staleFilePath, []byte(staleContent), 0o644); writeErr != nil {
		t.Fatalf("failed to write stale external card file: %v", writeErr)
	}
	if err := c.UpsertCard(&model.Card{
		ID:       parent.ID,
		Title:    "Stale External Copy",
		ColumnID: "col-todo",
		Rank:     "0|a",
		FilePath: staleFilePath,
	}); err != nil {
		t.Fatalf("failed to seed stale path cache row: %v", err)
	}
	store.SetCache(c) // marks cacheSynced = false
	loadedParent, err := store.GetCardByID(parent.ID)
	if err != nil {
		t.Fatalf("GetCardByID failed: %v", err)
	}
	if loadedParent.Title != parent.Title {
		t.Fatalf(
			"expected GetCardByID to read from store dir (%q), got stale file (%q)",
			parent.Title,
			loadedParent.Title,
		)
	}

	// Unsynced cache DeleteCard must still cascade-delete legacy subcards
	if err := store.DeleteCard(parent.ID); err != nil {
		t.Fatalf("DeleteCard failed: %v", err)
	}
	if _, err := store.GetCardByID(sub.ID); err == nil {
		t.Fatalf("expected legacy subcard %s to be deleted with parent before SyncCache", sub.ID)
	}
}
