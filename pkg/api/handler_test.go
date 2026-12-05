package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/murosan/local-kanban/pkg/cache"
	"github.com/murosan/local-kanban/pkg/markdown"
	"github.com/murosan/local-kanban/pkg/model"
	"github.com/murosan/local-kanban/pkg/search"
)

func TestConfigRoutes(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. GET /api/config (Initial default)
	reqGet := httptest.NewRequest("GET", "/api/config", nil)
	wGet := httptest.NewRecorder()
	mux.ServeHTTP(wGet, reqGet)

	if wGet.Code != http.StatusOK {
		t.Fatalf("expected status 200 GET /api/config, got %d", wGet.Code)
	}

	var cfg model.BoardConfig
	if err := json.NewDecoder(wGet.Body).Decode(&cfg); err != nil {
		t.Fatalf("failed to decode config: %v", err)
	}
	if cfg.Version != model.CurrentBoardConfigVersion {
		t.Errorf("expected version %d, got %d", model.CurrentBoardConfigVersion, cfg.Version)
	}
	if len(cfg.Columns) != 4 {
		t.Errorf("expected 4 default columns, got %d", len(cfg.Columns))
	}
	if cfg.Columns[0].Name != "Todo" {
		t.Errorf("expected column name 'Todo', got '%s'", cfg.Columns[0].Name)
	}

	// 2. PUT /api/config (Save theme, custom columns, column settings & custom fields)
	falseVal := false
	trueVal := true
	cfg.Columns[0].Settings = &model.ColumnSettings{
		ShowCards:       &falseVal,
		ShowCardDetails: &trueVal,
	}
	cfg.Columns[1].Settings = &model.ColumnSettings{
		ShowCards:       &trueVal,
		ShowCardDetails: &falseVal,
	}
	updatedCfg := model.BoardConfig{
		Columns: cfg.Columns,
		CustomFields: []model.CustomFieldDef{
			{
				ID:   "cf-priority",
				Name: "Priority",
				Type: model.FieldTypeDropdown,
				Options: []model.CustomFieldOption{
					{ID: "opt-1", Value: "High"},
					{ID: "opt-2", Value: "Low"},
				},
			},
		},
		Theme: &model.ThemeConfig{
			Name:        "midnight",
			PrimaryBg:   "#0a0e1a",
			CardBg:      "#1e293b",
			AccentColor: "#6366f1",
			TextColor:   "#f1f5f9",
		},
	}

	bodyBytes, _ := json.Marshal(updatedCfg)
	reqPut := httptest.NewRequest("PUT", "/api/config", bytes.NewReader(bodyBytes))
	wPut := httptest.NewRecorder()
	mux.ServeHTTP(wPut, reqPut)

	if wPut.Code != http.StatusOK {
		t.Fatalf("expected status 200 PUT /api/config, got %d", wPut.Code)
	}

	// 3. GET /api/config after PUT
	reqGet2 := httptest.NewRequest("GET", "/api/config", nil)
	wGet2 := httptest.NewRecorder()
	mux.ServeHTTP(wGet2, reqGet2)

	var cfg2 model.BoardConfig
	if err := json.NewDecoder(wGet2.Body).Decode(&cfg2); err != nil {
		t.Fatalf("failed to decode config: %v", err)
	}

	if cfg2.Theme == nil || cfg2.Theme.Name != "midnight" {
		t.Errorf("expected theme name 'midnight', got %+v", cfg2.Theme)
	}
	if len(cfg2.CustomFields) != 1 || cfg2.CustomFields[0].Name != "Priority" {
		t.Errorf("expected 1 custom field 'Priority', got %+v", cfg2.CustomFields)
	}
	if cfg2.Columns[0].Settings == nil || cfg2.Columns[0].Settings.IsShowCards() ||
		!cfg2.Columns[0].Settings.IsShowCardDetails() {
		t.Errorf(
			"expected column 0 settings show_cards=false, show_card_details=true, got %+v",
			cfg2.Columns[0].Settings,
		)
	}
	if cfg2.Columns[1].Settings == nil || !cfg2.Columns[1].Settings.IsShowCards() ||
		cfg2.Columns[1].Settings.IsShowCardDetails() {
		t.Errorf(
			"expected column 1 settings show_cards=true, show_card_details=false, got %+v",
			cfg2.Columns[1].Settings,
		)
	}
	if !cfg2.Columns[2].Settings.IsShowCards() || !cfg2.Columns[2].Settings.IsShowCardDetails() {
		t.Errorf("expected column 2 default settings to be true, got %+v", cfg2.Columns[2].Settings)
	}
}

func TestGetCardsSearchEngine(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	card1 := &model.Card{
		Title:    "検索エンジン検証カード alpha",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Tags:     []string{"alpha"},
		Content:  "アルファのテストコンテンツです",
	}
	card2 := &model.Card{
		Title:    "検索エンジン検証カード beta",
		ColumnID: "col-in-progress",
		Rank:     "0|b",
		Tags:     []string{"beta"},
		Content:  "ベータのテストコンテンツです",
	}
	if err := store.SaveCard(card1); err != nil {
		t.Fatalf("failed to save card1: %v", err)
	}
	if err := store.SaveCard(card2); err != nil {
		t.Fatalf("failed to save card2: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// GET /api/cards?q=alpha
	req := httptest.NewRequest("GET", "/api/cards?q=alpha", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var cards []*model.Card
	if err := json.NewDecoder(w.Body).Decode(&cards); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if len(cards) != 1 || cards[0].Title != "検索エンジン検証カード alpha" {
		t.Errorf("expected 1 card matching 'alpha', got %d", len(cards))
	}
}

func TestRebuildCache(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	card := &model.Card{
		Title:    "Rebuild test card",
		ColumnID: "col-todo",
		Rank:     "0|a",
	}
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	req := httptest.NewRequest("POST", "/api/rebuild", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var res map[string]any
	if err := json.NewDecoder(w.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if count, ok := res["count"].(float64); !ok || count != 1 {
		t.Errorf("expected count 1, got %v", res["count"])
	}
}

func TestGetCardsEmpty(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	req := httptest.NewRequest("GET", "/api/cards", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	body := strings.TrimSpace(w.Body.String())
	if body != "[]" {
		t.Errorf("expected body '[]', got '%s'", body)
	}
}

func TestGetCardsLightweightAndGetCardByID(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	card := &model.Card{
		Title:    "Detailed Card",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Content:  "# Header\n\nThis is a long description for the detailed card.",
	}
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. GET /api/cards should return lightweight card without content
	reqList := httptest.NewRequest("GET", "/api/cards", nil)
	wList := httptest.NewRecorder()
	mux.ServeHTTP(wList, reqList)

	if wList.Code != http.StatusOK {
		t.Fatalf("expected status 200 GET /api/cards, got %d", wList.Code)
	}

	var listCards []*model.Card
	if err := json.NewDecoder(wList.Body).Decode(&listCards); err != nil {
		t.Fatalf("failed to decode list response: %v", err)
	}

	if len(listCards) != 1 {
		t.Fatalf("expected 1 card, got %d", len(listCards))
	}
	if listCards[0].Content != "" {
		t.Errorf("expected empty content in list view, got %q", listCards[0].Content)
	}
	if listCards[0].Summary == "" {
		t.Errorf("expected non-empty summary in list view")
	}

	// 2. GET /api/cards/{id} should return full card with content
	reqDetail := httptest.NewRequest("GET", "/api/cards/"+card.ID, nil)
	wDetail := httptest.NewRecorder()
	mux.ServeHTTP(wDetail, reqDetail)

	if wDetail.Code != http.StatusOK {
		t.Fatalf("expected status 200 GET /api/cards/{id}, got %d", wDetail.Code)
	}

	var detailCard model.Card
	if err := json.NewDecoder(wDetail.Body).Decode(&detailCard); err != nil {
		t.Fatalf("failed to decode detail response: %v", err)
	}

	if detailCard.Content != card.Content {
		t.Errorf("expected full content %q, got %q", card.Content, detailCard.Content)
	}
}

func TestGetTags(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. Initial GET /api/tags (empty)
	reqEmpty := httptest.NewRequest("GET", "/api/tags", nil)
	wEmpty := httptest.NewRecorder()
	mux.ServeHTTP(wEmpty, reqEmpty)

	if wEmpty.Code != http.StatusOK {
		t.Fatalf("expected status 200 GET /api/tags, got %d", wEmpty.Code)
	}

	var tagsEmpty []string
	if err := json.NewDecoder(wEmpty.Body).Decode(&tagsEmpty); err != nil {
		t.Fatalf("failed to decode tags response: %v", err)
	}
	if len(tagsEmpty) != 0 {
		t.Errorf("expected 0 tags, got %d", len(tagsEmpty))
	}

	// 2. Add cards with tags (including duplicates, empty strings, spaces)
	card1 := &model.Card{
		Title:    "Card 1",
		ColumnID: "col-todo",
		Rank:     "0|a",
		Tags:     []string{"frontend", "react", "ui"},
	}
	card2 := &model.Card{
		Title:    "Card 2",
		ColumnID: "col-in-progress",
		Rank:     "0|b",
		Tags:     []string{"backend", "go", "react", "  "},
	}
	if err := store.SaveCard(card1); err != nil {
		t.Fatalf("failed to save card1: %v", err)
	}
	if err := store.SaveCard(card2); err != nil {
		t.Fatalf("failed to save card2: %v", err)
	}

	// 3. GET /api/tags after cards added
	req := httptest.NewRequest("GET", "/api/tags", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 GET /api/tags, got %d", w.Code)
	}

	var tags []string
	if err := json.NewDecoder(w.Body).Decode(&tags); err != nil {
		t.Fatalf("failed to decode tags response: %v", err)
	}

	expectedTags := []string{"backend", "frontend", "go", "react", "ui"}
	if len(tags) != len(expectedTags) {
		t.Fatalf("expected %d unique tags, got %d: %+v", len(expectedTags), len(tags), tags)
	}

	for i, expected := range expectedTags {
		if tags[i] != expected {
			t.Errorf("expected tag[%d]=%q, got %q", i, expected, tags[i])
		}
	}
}

func TestSubcardsAPI(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. Create Parent Card via POST /api/cards
	parentPayload := map[string]any{
		"title":     "Parent Card",
		"column_id": "col-todo",
	}
	bodyBytes, _ := json.Marshal(parentPayload)
	reqParent := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(bodyBytes))
	wParent := httptest.NewRecorder()
	mux.ServeHTTP(wParent, reqParent)

	if wParent.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for parent, got %d", wParent.Code)
	}

	var parentCard model.Card
	if err := json.NewDecoder(wParent.Body).Decode(&parentCard); err != nil {
		t.Fatalf("failed to decode parent: %v", err)
	}

	// 2. Create Subcard 1 via POST /api/cards
	sub1Payload := map[string]any{
		"parent_id": parentCard.ID,
		"title":     "Subcard 1",
		"column_id": "col-todo",
	}
	sub1Bytes, _ := json.Marshal(sub1Payload)
	reqSub1 := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(sub1Bytes))
	wSub1 := httptest.NewRecorder()
	mux.ServeHTTP(wSub1, reqSub1)

	if wSub1.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for sub1, got %d", wSub1.Code)
	}

	var createdSub1 model.Card
	_ = json.NewDecoder(wSub1.Body).Decode(&createdSub1)

	// 3. Create Subcard 2 via POST /api/cards
	sub2Payload := map[string]any{
		"parent_id": parentCard.ID,
		"title":     "Subcard 2 Done",
		"column_id": "col-todo",
	}
	sub2Bytes, _ := json.Marshal(sub2Payload)
	reqSub2 := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(sub2Bytes))
	wSub2 := httptest.NewRecorder()
	mux.ServeHTTP(wSub2, reqSub2)

	if wSub2.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for sub2, got %d", wSub2.Code)
	}
	var createdSub2 model.Card
	_ = json.NewDecoder(wSub2.Body).Decode(&createdSub2)

	// 3.5 Mark sub2 as completed on parent card via PUT /api/cards/{parentCard.ID}
	updateParentPayload := map[string]any{
		"subcards": []model.SubcardRef{
			{ID: createdSub1.ID, Completed: false},
			{ID: createdSub2.ID, Completed: true},
		},
	}
	upBytes, _ := json.Marshal(updateParentPayload)
	reqUpdateParent := httptest.NewRequest(
		"PUT",
		"/api/cards/"+parentCard.ID,
		bytes.NewReader(upBytes),
	)
	wUpdateParent := httptest.NewRecorder()
	mux.ServeHTTP(wUpdateParent, reqUpdateParent)
	if wUpdateParent.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for parent update, got %d", wUpdateParent.Code)
	}

	// 4. GET /api/cards (verify parent has subcards count 2, completed 1, and only root card returned)
	reqGetCards := httptest.NewRequest("GET", "/api/cards", nil)
	wGetCards := httptest.NewRecorder()
	mux.ServeHTTP(wGetCards, reqGetCards)

	if wGetCards.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wGetCards.Code)
	}

	var cards []*model.Card
	if err := json.NewDecoder(wGetCards.Body).Decode(&cards); err != nil {
		t.Fatalf("failed to decode cards: %v", err)
	}

	if len(cards) != 1 {
		t.Fatalf("expected 1 root card, got %d", len(cards))
	}
	if cards[0].ID != parentCard.ID {
		t.Errorf("expected parent card ID %s, got %s", parentCard.ID, cards[0].ID)
	}
	if cards[0].SubcardsCount != 2 {
		t.Errorf("expected subcards count 2, got %d", cards[0].SubcardsCount)
	}
	if cards[0].SubcardsCompletedCount != 1 {
		t.Errorf("expected subcards completed count 1, got %d", cards[0].SubcardsCompletedCount)
	}
	subsSlice, ok := cards[0].SubcardDetails.([]any)
	if !ok || len(subsSlice) != 2 {
		t.Errorf("expected 2 subcard details attached, got %+v", cards[0].SubcardDetails)
	}

	// 5. Search query matching subcard title returns parent card
	reqSearch := httptest.NewRequest("GET", "/api/cards?q=Done", nil)
	wSearch := httptest.NewRecorder()
	mux.ServeHTTP(wSearch, reqSearch)

	if wSearch.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for search, got %d", wSearch.Code)
	}
	var searchResults []*model.Card
	if err := json.NewDecoder(wSearch.Body).Decode(&searchResults); err != nil {
		t.Fatalf("failed to decode search results: %v", err)
	}
	if len(searchResults) != 1 || searchResults[0].ID != parentCard.ID {
		t.Errorf("expected parent card to match subcard query, got %+v", searchResults)
	}

	// 6. Test subcard reordering via parent subcards array (move sub2 before sub1)
	reorderParentPayload := map[string]any{
		"subcards": []model.SubcardRef{
			{ID: createdSub2.ID, Completed: true},
			{ID: createdSub1.ID, Completed: false},
		},
	}
	reorderBytes, _ := json.Marshal(reorderParentPayload)
	reqReorder := httptest.NewRequest(
		"PUT",
		"/api/cards/"+parentCard.ID,
		bytes.NewReader(reorderBytes),
	)
	wReorder := httptest.NewRecorder()
	mux.ServeHTTP(wReorder, reqReorder)

	if wReorder.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for reorder, got %d", wReorder.Code)
	}

	subcardsAfter, _ := store.GetSubcardsByParentID(parentCard.ID)
	if len(subcardsAfter) != 2 || subcardsAfter[0].ID != createdSub2.ID {
		t.Errorf(
			"expected subcard %s to be first after reordering, got %s",
			createdSub2.ID,
			subcardsAfter[0].ID,
		)
	}

	// 7. Test parent validation: create with invalid parent returns 400
	invalidCreatePayload := map[string]any{
		"parent_id": "non-existent-parent",
		"title":     "Invalid Subcard",
	}
	icBytes, _ := json.Marshal(invalidCreatePayload)
	reqInvalidCreate := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(icBytes))
	wInvalidCreate := httptest.NewRecorder()
	mux.ServeHTTP(wInvalidCreate, reqInvalidCreate)
	if wInvalidCreate.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for non-existent parent, got %d", wInvalidCreate.Code)
	}

	// 8. Test parent validation: update parent to self returns 400
	selfParentPayload := map[string]any{
		"parent_id": parentCard.ID,
	}
	spBytes, _ := json.Marshal(selfParentPayload)
	reqSelfParent := httptest.NewRequest(
		"PUT",
		"/api/cards/"+parentCard.ID,
		bytes.NewReader(spBytes),
	)
	wSelfParent := httptest.NewRecorder()
	mux.ServeHTTP(wSelfParent, reqSelfParent)
	if wSelfParent.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for self-parent update, got %d", wSelfParent.Code)
	}

	// 9. Test linking existing card as subcard to parent with existing subcards
	standalonePayload := map[string]any{
		"title":     "Standalone Card",
		"column_id": "col-todo",
	}
	stBytes, _ := json.Marshal(standalonePayload)
	reqSt := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(stBytes))
	wSt := httptest.NewRecorder()
	mux.ServeHTTP(wSt, reqSt)
	if wSt.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for standalone card, got %d", wSt.Code)
	}
	var standaloneCard model.Card
	_ = json.NewDecoder(wSt.Body).Decode(&standaloneCard)

	// Update standalone card to link it as subcard of parentCard (which already has sub1 and sub2)
	linkPayload := map[string]any{
		"parent_id": parentCard.ID,
	}
	lpBytes, _ := json.Marshal(linkPayload)
	reqLink := httptest.NewRequest("PUT", "/api/cards/"+standaloneCard.ID, bytes.NewReader(lpBytes))
	wLink := httptest.NewRecorder()
	mux.ServeHTTP(wLink, reqLink)
	if wLink.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for linking subcard, got %d", wLink.Code)
	}

	// Verify parent card now has 3 subcards
	reqGetParent := httptest.NewRequest("GET", "/api/cards/"+parentCard.ID, nil)
	wGetParent := httptest.NewRecorder()
	mux.ServeHTTP(wGetParent, reqGetParent)
	if wGetParent.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wGetParent.Code)
	}
	var loadedParent model.Card
	_ = json.NewDecoder(wGetParent.Body).Decode(&loadedParent)
	if loadedParent.SubcardsCount != 3 {
		t.Errorf(
			"expected 3 subcards on parent after linking existing card, got %d",
			loadedParent.SubcardsCount,
		)
	}
}

func TestMoveCardToTopOfAnotherColumnAndRebalance(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	// Reproduce legacy Done column ranks that previously broke head insertion:
	// 0|a, 0|aa, 0|aam, 0|aam, 0|b
	done1 := &model.Card{Title: "Done 1", ColumnID: "col-done", Rank: "0|a", Content: "Body Done 1"}
	done2 := &model.Card{
		Title:    "Done 2",
		ColumnID: "col-done",
		Rank:     "0|aa",
		Content:  "Body Done 2",
	}
	done3 := &model.Card{
		Title:    "Done 3",
		ColumnID: "col-done",
		Rank:     "0|aam",
		Content:  "Body Done 3",
	}
	done4 := &model.Card{
		Title:    "Done 4",
		ColumnID: "col-done",
		Rank:     "0|aam",
		Content:  "Body Done 4",
	}
	done5 := &model.Card{Title: "Done 5", ColumnID: "col-done", Rank: "0|b", Content: "Body Done 5"}
	moving1 := &model.Card{
		Title:    "Moving 1",
		ColumnID: "col-in-progress",
		Rank:     "0|m",
		Content:  "Body Moving 1",
	}
	moving2 := &model.Card{
		Title:    "Moving 2",
		ColumnID: "col-in-progress",
		Rank:     "0|n",
		Content:  "Body Moving 2",
	}
	moving3 := &model.Card{
		Title:    "Moving 3",
		ColumnID: "col-todo",
		Rank:     "0|m",
		Content:  "Body Moving 3",
	}

	for _, card := range []*model.Card{done1, done2, done3, done4, done5, moving1, moving2, moving3} {
		if err := store.SaveCard(card); err != nil {
			t.Fatalf("failed to save card %s: %v", card.Title, err)
		}
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	getDoneIDs := func() []string {
		req := httptest.NewRequest("GET", "/api/cards", nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/cards failed with %d", w.Code)
		}
		var all []*model.Card
		if err := json.NewDecoder(w.Body).Decode(&all); err != nil {
			t.Fatalf("failed to decode cards: %v", err)
		}
		var ids []string
		for _, card := range all {
			if card.ColumnID == "col-done" {
				ids = append(ids, card.ID)
			}
		}
		return ids
	}

	moveCard := func(cardID, columnID, prevID, nextID string) {
		payload := map[string]any{
			"column_id": columnID,
			"prev_id":   prevID,
			"next_id":   nextID,
		}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest("PUT", "/api/cards/"+cardID, bytes.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("PUT /api/cards/%s failed with %d: %s", cardID, w.Code, w.Body.String())
		}
	}

	// 1. Move moving1 from another column to the top of col-done (before 0|a)
	moveCard(moving1.ID, "col-done", "", done1.ID)
	ids := getDoneIDs()
	if len(ids) != 6 || ids[0] != moving1.ID || ids[1] != done1.ID {
		t.Fatalf("expected moving1 at index 0 before done1, got %v", ids)
	}

	// 2. Move moving2 between done1 (0|a) and done2 (0|aa)
	moveCard(moving2.ID, "col-done", done1.ID, done2.ID)
	ids = getDoneIDs()
	if len(ids) != 7 || ids[0] != moving1.ID || ids[1] != done1.ID || ids[2] != moving2.ID ||
		ids[3] != done2.ID {
		t.Fatalf("expected moving2 between done1 and done2, got %v", ids)
	}

	// 3. Move moving3 between duplicate ranks done3 (0|aam) and done4 (0|aam) -> triggers rebalance
	// Identify current order of done3 & done4 first (tie-broken by ID)
	idsBeforeDupInsert := getDoneIDs()
	var dupFirstID, dupSecondID string
	for i := 0; i < len(idsBeforeDupInsert)-1; i++ {
		a, b := idsBeforeDupInsert[i], idsBeforeDupInsert[i+1]
		if (a == done3.ID && b == done4.ID) || (a == done4.ID && b == done3.ID) {
			dupFirstID, dupSecondID = a, b
			break
		}
	}
	if dupFirstID == "" || dupSecondID == "" {
		t.Fatalf("could not find duplicate rank neighbors in %v", idsBeforeDupInsert)
	}

	done2UpdatedBefore := done2.UpdatedAt
	moveCard(moving3.ID, "col-done", dupFirstID, dupSecondID)
	ids = getDoneIDs()
	expectedOrder := []string{
		moving1.ID,
		done1.ID,
		moving2.ID,
		done2.ID,
		dupFirstID,
		moving3.ID,
		dupSecondID,
		done5.ID,
	}
	if len(ids) != len(expectedOrder) {
		t.Fatalf("expected %d done cards, got %d (%v)", len(expectedOrder), len(ids), ids)
	}
	for i := range expectedOrder {
		if ids[i] != expectedOrder[i] {
			t.Fatalf(
				"at index %d: expected %s, got %s (full order: %v)",
				i,
				expectedOrder[i],
				ids[i],
				ids,
			)
		}
	}

	// Verify rebalance preserved Markdown body content and UpdatedAt of untouched cards
	allFromDisk, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("GetAllCards failed: %v", err)
	}
	var diskDone2 *model.Card
	for _, card := range allFromDisk {
		if card.ID == done2.ID {
			diskDone2 = card
			break
		}
	}
	if diskDone2 == nil {
		t.Fatalf("done2 not found on disk")
	}
	if diskDone2.Content != "Body Done 2" {
		t.Errorf("expected done2 content preserved after rebalance, got %q", diskDone2.Content)
	}
	if !diskDone2.UpdatedAt.Equal(done2UpdatedBefore) {
		t.Errorf(
			"expected done2 UpdatedAt preserved after rebalance (%v vs %v)",
			diskDone2.UpdatedAt,
			done2UpdatedBefore,
		)
	}
}

func TestMoveCardBeforeMinRankRebalances(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	minCard := &model.Card{
		Title:    "At Min",
		ColumnID: "col-done",
		Rank:     "0|0",
		Content:  "Min content",
	}
	secondCard := &model.Card{
		Title:    "Second",
		ColumnID: "col-done",
		Rank:     "0|a",
		Content:  "Second content",
	}
	incoming := &model.Card{
		Title:    "Incoming",
		ColumnID: "col-todo",
		Rank:     "0|m",
		Content:  "Incoming content",
	}
	for _, card := range []*model.Card{minCard, secondCard, incoming} {
		if err := store.SaveCard(card); err != nil {
			t.Fatalf("failed to save card: %v", err)
		}
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	body, _ := json.Marshal(map[string]any{
		"column_id": "col-done",
		"prev_id":   "",
		"next_id":   minCard.ID,
	})
	req := httptest.NewRequest("PUT", "/api/cards/"+incoming.ID, bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT failed with %d: %s", w.Code, w.Body.String())
	}

	doneCards, err := store.GetCardsByColumnID("col-done")
	if err != nil {
		t.Fatalf("GetCardsByColumnID failed: %v", err)
	}
	if len(doneCards) != 3 {
		t.Fatalf("expected 3 cards in col-done, got %d", len(doneCards))
	}
	if doneCards[0].ID != incoming.ID || doneCards[1].ID != minCard.ID ||
		doneCards[2].ID != secondCard.ID {
		t.Fatalf(
			"unexpected order after rebalance before 0|0: %v, %v, %v",
			doneCards[0].ID,
			doneCards[1].ID,
			doneCards[2].ID,
		)
	}
}

func TestRebuildCacheRebalancesAllRanks(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	t1 := &model.Card{Title: "D1", ColumnID: "col-done", Rank: "0|a", Content: "Content D1"}
	t2 := &model.Card{Title: "D2", ColumnID: "col-done", Rank: "0|aa", Content: "Content D2"}
	t3 := &model.Card{Title: "D3", ColumnID: "col-done", Rank: "0|aam", Content: "Content D3"}
	t4 := &model.Card{Title: "D4", ColumnID: "col-done", Rank: "0|aam", Content: "Content D4"}
	t5 := &model.Card{Title: "T1", ColumnID: "col-todo", Rank: "0|lum", Content: "Content T1"}

	for _, card := range []*model.Card{t1, t2, t3, t4, t5} {
		if err := store.SaveCard(card); err != nil {
			t.Fatalf("failed to save card %s: %v", card.Title, err)
		}
	}
	t1UpdatedBefore := t1.UpdatedAt

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	req := httptest.NewRequest("POST", "/api/rebuild", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/rebuild failed with %d: %s", w.Code, w.Body.String())
	}

	doneCards, err := store.GetCardsByColumnID("col-done")
	if err != nil {
		t.Fatalf("GetCardsByColumnID failed: %v", err)
	}
	if len(doneCards) != 4 {
		t.Fatalf("expected 4 cards in col-done, got %d", len(doneCards))
	}

	// Verify all ranks are strictly increasing, unique, and 6-char fixed-width Base36 ("0|xxxxxx")
	for i, card := range doneCards {
		if len(card.Rank) != 8 || !strings.HasPrefix(card.Rank, "0|") {
			t.Errorf("card[%d] expected 6-char base36 rank with 0| prefix, got %q", i, card.Rank)
		}
		if i > 0 && doneCards[i-1].Rank >= card.Rank {
			t.Errorf(
				"expected strictly ascending ranks, got %q >= %q",
				doneCards[i-1].Rank,
				card.Rank,
			)
		}
	}

	// Verify original order for distinct ranks (t1, t2 before t3/t4)
	if doneCards[0].ID != t1.ID || doneCards[1].ID != t2.ID {
		t.Fatalf("expected t1, t2 at head, got %s, %s", doneCards[0].ID, doneCards[1].ID)
	}

	// Verify Markdown body and UpdatedAt were preserved on disk
	allDisk, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("GetAllCards failed: %v", err)
	}
	for _, card := range allDisk {
		if card.ID == t1.ID {
			if card.Content != "Content D1" {
				t.Errorf("expected Content D1 preserved, got %q", card.Content)
			}
			if !card.UpdatedAt.Equal(t1UpdatedBefore) {
				t.Errorf(
					"expected UpdatedAt preserved (%v vs %v)",
					card.UpdatedAt,
					t1UpdatedBefore,
				)
			}
		}
	}

	// Verify moving t5 from col-todo to top of col-done puts it at index 0
	moveBody, _ := json.Marshal(map[string]any{
		"column_id": "col-done",
		"prev_id":   "",
		"next_id":   doneCards[0].ID,
	})
	moveReq := httptest.NewRequest("PUT", "/api/cards/"+t5.ID, bytes.NewReader(moveBody))
	moveW := httptest.NewRecorder()
	mux.ServeHTTP(moveW, moveReq)
	if moveW.Code != http.StatusOK {
		t.Fatalf("PUT move failed with %d: %s", moveW.Code, moveW.Body.String())
	}

	afterMove, err := store.GetCardsByColumnID("col-done")
	if err != nil {
		t.Fatalf("GetCardsByColumnID after move failed: %v", err)
	}
	if len(afterMove) != 5 || afterMove[0].ID != t5.ID || afterMove[1].ID != t1.ID {
		t.Fatalf("expected t5 at index 0 before t1, got %v", afterMove)
	}
}

func TestCustomFieldsReorderPersistence(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. Reorder preset custom fields via PUT /api/config
	cfg, err := store.GetBoardConfig()
	if err != nil {
		t.Fatalf("GetBoardConfig failed: %v", err)
	}
	cfg.CustomFields = []model.CustomFieldDef{
		{ID: "preset-1", Name: "Priority", Type: model.FieldTypeDropdown},
		{ID: "preset-2", Name: "Assignee", Type: model.FieldTypeText},
		{ID: "preset-3", Name: "Due Date", Type: model.FieldTypeDate},
	}
	cfgBytes, _ := json.Marshal(cfg)
	reqPutCfg := httptest.NewRequest("PUT", "/api/config", bytes.NewReader(cfgBytes))
	wPutCfg := httptest.NewRecorder()
	mux.ServeHTTP(wPutCfg, reqPutCfg)
	if wPutCfg.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/config, got %d", wPutCfg.Code)
	}

	cfg.CustomFields = []model.CustomFieldDef{
		cfg.CustomFields[2],
		cfg.CustomFields[0],
		cfg.CustomFields[1],
	}
	reorderedCfgBytes, _ := json.Marshal(cfg)
	reqPutCfg2 := httptest.NewRequest("PUT", "/api/config", bytes.NewReader(reorderedCfgBytes))
	wPutCfg2 := httptest.NewRecorder()
	mux.ServeHTTP(wPutCfg2, reqPutCfg2)
	if wPutCfg2.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/config reorder, got %d", wPutCfg2.Code)
	}

	reqGetCfg := httptest.NewRequest("GET", "/api/config", nil)
	wGetCfg := httptest.NewRecorder()
	mux.ServeHTTP(wGetCfg, reqGetCfg)
	var loadedCfg model.BoardConfig
	if err := json.NewDecoder(wGetCfg.Body).Decode(&loadedCfg); err != nil {
		t.Fatalf("failed to decode config: %v", err)
	}
	expectedPresetOrder := []string{"preset-3", "preset-1", "preset-2"}
	if len(loadedCfg.CustomFields) != len(expectedPresetOrder) {
		t.Fatalf(
			"expected %d preset custom fields, got %d",
			len(expectedPresetOrder),
			len(loadedCfg.CustomFields),
		)
	}
	for i, wantID := range expectedPresetOrder {
		if loadedCfg.CustomFields[i].ID != wantID {
			t.Errorf(
				"config custom_fields[%d]: want %q, got %q",
				i,
				wantID,
				loadedCfg.CustomFields[i].ID,
			)
		}
	}

	// 2. Create card with 3 custom fields, then reorder them via PUT /api/cards/{id}
	initialFields := []model.CustomFieldValue{
		{ID: "cf-1", Name: "Priority", Type: model.FieldTypeText, Value: "High", Enabled: true},
		{ID: "cf-2", Name: "Assignee", Type: model.FieldTypeText, Value: "Alice", Enabled: true},
		{
			ID:      "cf-3",
			Name:    "Due Date",
			Type:    model.FieldTypeDate,
			Value:   "2026-12-01",
			Enabled: true,
		},
	}
	createPayload, _ := json.Marshal(map[string]any{
		"title":         "Reorder Fields Card",
		"column_id":     "col-todo",
		"custom_fields": initialFields,
	})
	reqCreate := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(createPayload))
	wCreate := httptest.NewRecorder()
	mux.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 POST /api/cards, got %d", wCreate.Code)
	}
	var createdCard model.Card
	if err := json.NewDecoder(wCreate.Body).Decode(&createdCard); err != nil {
		t.Fatalf("failed to decode created card: %v", err)
	}

	reorderedFields := []model.CustomFieldValue{
		initialFields[2],
		initialFields[0],
		initialFields[1],
	}
	updatePayload, _ := json.Marshal(map[string]any{
		"custom_fields": reorderedFields,
	})
	reqUpdate := httptest.NewRequest(
		"PUT",
		"/api/cards/"+createdCard.ID,
		bytes.NewReader(updatePayload),
	)
	wUpdate := httptest.NewRecorder()
	mux.ServeHTTP(wUpdate, reqUpdate)
	if wUpdate.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/cards/{id}, got %d", wUpdate.Code)
	}

	expectedFieldOrder := []string{"cf-3", "cf-1", "cf-2"}

	// Verify via GET /api/cards/{id} (SQLite cache)
	reqGetOne := httptest.NewRequest("GET", "/api/cards/"+createdCard.ID, nil)
	wGetOne := httptest.NewRecorder()
	mux.ServeHTTP(wGetOne, reqGetOne)
	var loadedCard model.Card
	if err := json.NewDecoder(wGetOne.Body).Decode(&loadedCard); err != nil {
		t.Fatalf("failed to decode card: %v", err)
	}
	if len(loadedCard.CustomFields) != len(expectedFieldOrder) {
		t.Fatalf(
			"expected %d card custom fields, got %d",
			len(expectedFieldOrder),
			len(loadedCard.CustomFields),
		)
	}
	for i, wantID := range expectedFieldOrder {
		if loadedCard.CustomFields[i].ID != wantID {
			t.Errorf(
				"GET /api/cards/{id} custom_fields[%d]: want %q, got %q",
				i,
				wantID,
				loadedCard.CustomFields[i].ID,
			)
		}
	}

	// Verify via GET /api/cards (board list)
	reqGetAll := httptest.NewRequest("GET", "/api/cards", nil)
	wGetAll := httptest.NewRecorder()
	mux.ServeHTTP(wGetAll, reqGetAll)
	var listCards []*model.Card
	if err := json.NewDecoder(wGetAll.Body).Decode(&listCards); err != nil {
		t.Fatalf("failed to decode card list: %v", err)
	}
	if len(listCards) != 1 || len(listCards[0].CustomFields) != len(expectedFieldOrder) {
		t.Fatalf(
			"expected 1 card with %d custom fields, got %+v",
			len(expectedFieldOrder),
			listCards,
		)
	}
	for i, wantID := range expectedFieldOrder {
		if listCards[0].CustomFields[i].ID != wantID {
			t.Errorf(
				"GET /api/cards custom_fields[%d]: want %q, got %q",
				i,
				wantID,
				listCards[0].CustomFields[i].ID,
			)
		}
	}

	// Verify directly from Markdown file on disk
	diskCards, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("GetAllCards failed: %v", err)
	}
	if len(diskCards) != 1 || len(diskCards[0].CustomFields) != len(expectedFieldOrder) {
		t.Fatalf("expected 1 disk card with %d custom fields", len(expectedFieldOrder))
	}
	for i, wantID := range expectedFieldOrder {
		if diskCards[0].CustomFields[i].ID != wantID {
			t.Errorf(
				"disk custom_fields[%d]: want %q, got %q",
				i,
				wantID,
				diskCards[0].CustomFields[i].ID,
			)
		}
	}
}

func TestGetCardsSearchCustomFields(t *testing.T) {
	runSearchCases := func(t *testing.T, mode string) {
		t.Helper()
		tempDir := t.TempDir()
		store, err := markdown.NewStore(tempDir)
		if err != nil {
			t.Fatalf("failed to create store: %v", err)
		}

		var engine *search.Engine
		switch mode {
		case "sqlite":
			sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
			if err != nil {
				t.Fatalf("failed to create sqlite cache: %v", err)
			}
			defer func() { _ = sqliteCache.Close() }()
			store.SetCache(sqliteCache)
			engine = search.NewEngine(sqliteCache)
		case "unavailable":
			engine = search.NewEngine(nil)
		}

		parentCard := &model.Card{
			Title:    "親カード",
			ColumnID: "col-todo",
			Rank:     "0|a",
			CustomFields: []model.CustomFieldValue{
				{
					ID:    "cf-priority",
					Name:  "優先度",
					Type:  model.FieldTypeDropdown,
					Value: "高",
					Options: []model.CustomFieldOption{
						{ID: "opt-1", Value: "高"},
						{ID: "opt-2", Value: "低"},
					},
					Enabled: true,
				},
				{
					ID:      "cf-hidden",
					Name:    "非公開メモ",
					Type:    model.FieldTypeText,
					Value:   "非表示テキスト",
					Enabled: false,
				},
			},
		}
		if err := store.SaveCard(parentCard); err != nil {
			t.Fatalf("failed to save parentCard: %v", err)
		}

		subCard := &model.Card{
			ParentID: parentCard.ID,
			Title:    "子カード",
			ColumnID: "col-todo",
			Rank:     "0|b",
			CustomFields: []model.CustomFieldValue{
				{
					ID:      "cf-sub-link",
					Name:    "仕様書",
					Type:    model.FieldTypeLink,
					Value:   "https://example.com/subcard-spec",
					Enabled: true,
				},
			},
		}
		if err := store.SaveCard(subCard); err != nil {
			t.Fatalf("failed to save subCard: %v", err)
		}
		parentCard.Subcards = []model.SubcardRef{{ID: subCard.ID, Completed: false}}
		if err := store.SaveCard(parentCard); err != nil {
			t.Fatalf("failed to update parentCard subcards: %v", err)
		}

		otherCard := &model.Card{
			Title:    "別カード",
			ColumnID: "col-in-progress",
			Rank:     "0|c",
			CustomFields: []model.CustomFieldValue{
				{
					ID:      "cf-date",
					Name:    "期限",
					Type:    model.FieldTypeDate,
					Value:   "2026-12-31",
					Enabled: true,
				},
			},
		}
		if err := store.SaveCard(otherCard); err != nil {
			t.Fatalf("failed to save otherCard: %v", err)
		}

		server := NewServer(store, engine)
		mux := http.NewServeMux()
		server.RegisterRoutes(mux)

		queryCards := func(q string) []*model.Card {
			req := httptest.NewRequest("GET", "/api/cards?q="+url.QueryEscape(q), nil)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("GET /api/cards?q=%s returned %d", q, w.Code)
			}
			var cards []*model.Card
			if err := json.NewDecoder(w.Body).Decode(&cards); err != nil {
				t.Fatalf("failed to decode cards for query %q: %v", q, err)
			}
			return cards
		}

		// 1. Short dropdown value matches parentCard
		resHigh := queryCards("高")
		if len(resHigh) != 1 || resHigh[0].ID != parentCard.ID {
			t.Errorf("query '高': expected parentCard, got %+v", resHigh)
		}

		// 2. Unselected dropdown option does not match
		resLow := queryCards("低")
		if len(resLow) != 0 {
			t.Errorf("query '低': expected 0 cards, got %+v", resLow)
		}

		// 3. Disabled custom field does not match
		resHidden := queryCards("非表示テキスト")
		if len(resHidden) != 0 {
			t.Errorf("query '非表示テキスト': expected 0 cards, got %+v", resHidden)
		}

		// 4. Date custom field matches otherCard
		resDate := queryCards("2026-12-31")
		if len(resDate) != 1 || resDate[0].ID != otherCard.ID {
			t.Errorf("query '2026-12-31': expected otherCard, got %+v", resDate)
		}

		// 5. Subcard custom field match surfaces parentCard
		resSub := queryCards("subcard-spec")
		if len(resSub) != 1 || resSub[0].ID != parentCard.ID {
			t.Errorf("query 'subcard-spec': expected parentCard, got %+v", resSub)
		}
	}

	t.Run("with_search_engine", func(t *testing.T) {
		runSearchCases(t, "sqlite")
	})
	t.Run("without_search_engine_fallback", func(t *testing.T) {
		runSearchCases(t, "nil")
	})
	t.Run("with_unavailable_search_engine_fallback", func(t *testing.T) {
		runSearchCases(t, "unavailable")
	})
}

func TestPartialUpdateWithCachePreservesContentAndWhitespaceSearch(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	card := &model.Card{
		Title:    "Keep Body Card",
		ColumnID: "col-todo",
		Rank:     "0|i0000i",
		Content:  "## Body\nDo not erase this content on drag-and-drop!",
	}
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	server := NewServer(store, search.NewEngine(sqliteCache))
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. GET /api/cards/{id} must return full Content even with SQLite cache enabled
	reqDetail := httptest.NewRequest("GET", "/api/cards/"+card.ID, nil)
	wDetail := httptest.NewRecorder()
	mux.ServeHTTP(wDetail, reqDetail)
	if wDetail.Code != http.StatusOK {
		t.Fatalf("GET /api/cards/{id} failed with %d", wDetail.Code)
	}
	var detail model.Card
	if err := json.NewDecoder(wDetail.Body).Decode(&detail); err != nil {
		t.Fatalf("failed to decode detail: %v", err)
	}
	if detail.Content != card.Content {
		t.Fatalf(
			"expected full content %q from GET /api/cards/{id}, got %q",
			card.Content,
			detail.Content,
		)
	}

	// 2. PUT /api/cards/{id} with only column_id (like card drag) must preserve Content on disk
	moveBody, _ := json.Marshal(map[string]any{"column_id": "col-done"})
	reqMove := httptest.NewRequest("PUT", "/api/cards/"+card.ID, bytes.NewReader(moveBody))
	wMove := httptest.NewRecorder()
	mux.ServeHTTP(wMove, reqMove)
	if wMove.Code != http.StatusOK {
		t.Fatalf("PUT /api/cards/{id} failed with %d: %s", wMove.Code, wMove.Body.String())
	}

	reloaded, err := store.GetCardByID(card.ID)
	if err != nil {
		t.Fatalf("GetCardByID failed: %v", err)
	}
	if reloaded.Content != card.Content {
		t.Fatalf(
			"expected content preserved after column move: want %q, got %q",
			card.Content,
			reloaded.Content,
		)
	}

	// 3. GET /api/cards?q=%20%20%20 (whitespace only) must return all cards
	reqSpace := httptest.NewRequest("GET", "/api/cards?q=%20%20%20", nil)
	wSpace := httptest.NewRecorder()
	mux.ServeHTTP(wSpace, reqSpace)
	if wSpace.Code != http.StatusOK {
		t.Fatalf("GET /api/cards?q=spaces failed with %d", wSpace.Code)
	}
	var spaceResults []*model.Card
	if err := json.NewDecoder(wSpace.Body).Decode(&spaceResults); err != nil {
		t.Fatalf("failed to decode cards: %v", err)
	}
	if len(spaceResults) != 1 || spaceResults[0].ID != card.ID {
		t.Fatalf("expected whitespace-only query to return all cards, got %+v", spaceResults)
	}
}

func TestSubcardEmptyColumnBehavior(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := markdown.NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. Root card without column_id returns 400 Bad Request
	rootNoColBody, _ := json.Marshal(map[string]any{"title": "No Column Root"})
	reqRootNoCol := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(rootNoColBody))
	wRootNoCol := httptest.NewRecorder()
	mux.ServeHTTP(wRootNoCol, reqRootNoCol)
	if wRootNoCol.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for root card without column_id, got %d", wRootNoCol.Code)
	}

	// 2. Create parent card with explicit column_id
	parentBody, _ := json.Marshal(map[string]any{
		"title":     "Parent Card",
		"column_id": "col-todo",
	})
	reqParent := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(parentBody))
	wParent := httptest.NewRecorder()
	mux.ServeHTTP(wParent, reqParent)
	if wParent.Code != http.StatusCreated {
		t.Fatalf("expected 201 for parent, got %d", wParent.Code)
	}
	var parent model.Card
	_ = json.NewDecoder(wParent.Body).Decode(&parent)

	// 3. Create subcard without column_id -> succeeds with empty column_id
	subBody, _ := json.Marshal(map[string]any{
		"parent_id": parent.ID,
		"title":     "UniqueEmptyColSubcard",
	})
	reqSub := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(subBody))
	wSub := httptest.NewRecorder()
	mux.ServeHTTP(wSub, reqSub)
	if wSub.Code != http.StatusCreated {
		t.Fatalf(
			"expected 201 for subcard without column_id, got %d: %s",
			wSub.Code,
			wSub.Body.String(),
		)
	}
	var sub model.Card
	_ = json.NewDecoder(wSub.Body).Decode(&sub)
	if sub.ColumnID != "" {
		t.Fatalf("expected empty column_id for subcard, got %q", sub.ColumnID)
	}

	// 4. GET /api/cards returns parent with subcard attached (and subcard not as root)
	reqList := httptest.NewRequest("GET", "/api/cards", nil)
	wList := httptest.NewRecorder()
	mux.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 GET /api/cards, got %d", wList.Code)
	}
	var list []*model.Card
	_ = json.NewDecoder(wList.Body).Decode(&list)
	if len(list) != 1 || list[0].ID != parent.ID || list[0].SubcardsCount != 1 {
		t.Fatalf("unexpected card list: %+v", list)
	}

	// 5. Fallback search (no FTS) still finds parent via empty-column subcard title
	reqSearch := httptest.NewRequest("GET", "/api/cards?q=UniqueEmptyColSubcard", nil)
	wSearch := httptest.NewRecorder()
	mux.ServeHTTP(wSearch, reqSearch)
	if wSearch.Code != http.StatusOK {
		t.Fatalf("expected 200 GET /api/cards?q=..., got %d", wSearch.Code)
	}
	var searchList []*model.Card
	_ = json.NewDecoder(wSearch.Body).Decode(&searchList)
	if len(searchList) != 1 || searchList[0].ID != parent.ID {
		t.Fatalf("expected search to match parent via empty-column subcard, got %+v", searchList)
	}

	// 6. Unlink subcard with explicit column_id -> appears on board as standalone card
	unlinkBody, _ := json.Marshal(map[string]any{
		"parent_id": "",
		"column_id": "col-in-progress",
	})
	reqUnlink := httptest.NewRequest("PUT", "/api/cards/"+sub.ID, bytes.NewReader(unlinkBody))
	wUnlink := httptest.NewRecorder()
	mux.ServeHTTP(wUnlink, reqUnlink)
	if wUnlink.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT unlink, got %d", wUnlink.Code)
	}

	reqListAfter := httptest.NewRequest("GET", "/api/cards", nil)
	wListAfter := httptest.NewRecorder()
	mux.ServeHTTP(wListAfter, reqListAfter)
	var listAfter []*model.Card
	_ = json.NewDecoder(wListAfter.Body).Decode(&listAfter)
	if len(listAfter) != 2 {
		t.Fatalf("expected 2 root cards after unlink with column_id, got %d", len(listAfter))
	}
}

func TestChecklistReorderPersistence(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. Reorder preset checklist options via PUT /api/config
	cfg, err := store.GetBoardConfig()
	if err != nil {
		t.Fatalf("GetBoardConfig failed: %v", err)
	}
	cfg.CustomFields = []model.CustomFieldDef{
		{
			ID:   "preset-chk",
			Name: "Release Checklist",
			Type: model.FieldTypeChecklist,
			Options: []model.CustomFieldOption{
				{ID: "opt-1", Value: "Design", Color: "#3b82f6"},
				{ID: "opt-2", Value: "Implement", Color: "#10b981"},
				{ID: "opt-3", Value: "Test", Color: "#f59e0b"},
			},
		},
	}
	cfgBytes, _ := json.Marshal(cfg)
	reqPutCfg := httptest.NewRequest("PUT", "/api/config", bytes.NewReader(cfgBytes))
	wPutCfg := httptest.NewRecorder()
	mux.ServeHTTP(wPutCfg, reqPutCfg)
	if wPutCfg.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/config, got %d", wPutCfg.Code)
	}

	cfg.CustomFields[0].Options = []model.CustomFieldOption{
		cfg.CustomFields[0].Options[2],
		cfg.CustomFields[0].Options[0],
		cfg.CustomFields[0].Options[1],
	}
	reorderedCfgBytes, _ := json.Marshal(cfg)
	reqPutCfg2 := httptest.NewRequest("PUT", "/api/config", bytes.NewReader(reorderedCfgBytes))
	wPutCfg2 := httptest.NewRecorder()
	mux.ServeHTTP(wPutCfg2, reqPutCfg2)
	if wPutCfg2.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/config reorder, got %d", wPutCfg2.Code)
	}

	reqGetCfg := httptest.NewRequest("GET", "/api/config", nil)
	wGetCfg := httptest.NewRecorder()
	mux.ServeHTTP(wGetCfg, reqGetCfg)
	var loadedCfg model.BoardConfig
	if err := json.NewDecoder(wGetCfg.Body).Decode(&loadedCfg); err != nil {
		t.Fatalf("failed to decode config: %v", err)
	}
	expectedOptOrder := []string{"opt-3", "opt-1", "opt-2"}
	if len(loadedCfg.CustomFields) != 1 ||
		len(loadedCfg.CustomFields[0].Options) != len(expectedOptOrder) {
		t.Fatalf("unexpected preset checklist options: %+v", loadedCfg.CustomFields)
	}
	for i, wantID := range expectedOptOrder {
		if loadedCfg.CustomFields[0].Options[i].ID != wantID {
			t.Errorf(
				"preset options[%d]: want %q, got %q",
				i,
				wantID,
				loadedCfg.CustomFields[0].Options[i].ID,
			)
		}
	}

	// 2. Reorder checklist items on a card via PUT /api/cards/{id}
	initialItems := []map[string]any{
		{"id": "item-1", "text": "Spec", "completed": true},
		{"id": "item-2", "text": "Code", "completed": false},
		{"id": "item-3", "text": "Review", "completed": true},
	}
	createPayload, _ := json.Marshal(map[string]any{
		"title":     "Checklist Reorder Card",
		"column_id": "col-todo",
		"custom_fields": []model.CustomFieldValue{
			{
				ID:      "cf-chk-1",
				Name:    "Steps",
				Type:    model.FieldTypeChecklist,
				Value:   initialItems,
				Enabled: true,
			},
		},
	})
	reqCreate := httptest.NewRequest("POST", "/api/cards", bytes.NewReader(createPayload))
	wCreate := httptest.NewRecorder()
	mux.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 POST /api/cards, got %d", wCreate.Code)
	}
	var createdCard model.Card
	if err := json.NewDecoder(wCreate.Body).Decode(&createdCard); err != nil {
		t.Fatalf("failed to decode created card: %v", err)
	}

	reorderedItems := []map[string]any{
		initialItems[2],
		initialItems[0],
		initialItems[1],
	}
	updatePayload, _ := json.Marshal(map[string]any{
		"custom_fields": []model.CustomFieldValue{
			{
				ID:      "cf-chk-1",
				Name:    "Steps",
				Type:    model.FieldTypeChecklist,
				Value:   reorderedItems,
				Enabled: true,
			},
		},
	})
	reqUpdate := httptest.NewRequest(
		"PUT",
		"/api/cards/"+createdCard.ID,
		bytes.NewReader(updatePayload),
	)
	wUpdate := httptest.NewRecorder()
	mux.ServeHTTP(wUpdate, reqUpdate)
	if wUpdate.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/cards/{id}, got %d", wUpdate.Code)
	}

	assertChecklistOrder := func(source string, fields []model.CustomFieldValue) {
		t.Helper()
		if len(fields) != 1 {
			t.Fatalf("%s: expected 1 custom field, got %d", source, len(fields))
		}
		rawItems, ok := fields[0].Value.([]any)
		if !ok {
			t.Fatalf("%s: expected []any checklist value, got %T", source, fields[0].Value)
		}
		wantOrder := []struct {
			id        string
			text      string
			completed bool
		}{
			{"item-3", "Review", true},
			{"item-1", "Spec", true},
			{"item-2", "Code", false},
		}
		if len(rawItems) != len(wantOrder) {
			t.Fatalf(
				"%s: expected %d checklist items, got %d",
				source,
				len(wantOrder),
				len(rawItems),
			)
		}
		for i, want := range wantOrder {
			m, ok := rawItems[i].(map[string]any)
			if !ok {
				t.Fatalf("%s: checklist[%d] want map[string]any, got %T", source, i, rawItems[i])
			}
			if m["id"] != want.id || m["text"] != want.text || m["completed"] != want.completed {
				t.Errorf("%s: checklist[%d] = %+v, want %+v", source, i, m, want)
			}
		}
	}

	// Verify GET /api/cards/{id} (SQLite cache)
	reqGetOne := httptest.NewRequest("GET", "/api/cards/"+createdCard.ID, nil)
	wGetOne := httptest.NewRecorder()
	mux.ServeHTTP(wGetOne, reqGetOne)
	var loadedCard model.Card
	if err := json.NewDecoder(wGetOne.Body).Decode(&loadedCard); err != nil {
		t.Fatalf("failed to decode card: %v", err)
	}
	assertChecklistOrder("GET /api/cards/{id}", loadedCard.CustomFields)

	// Verify GET /api/cards (board list)
	reqGetAll := httptest.NewRequest("GET", "/api/cards", nil)
	wGetAll := httptest.NewRecorder()
	mux.ServeHTTP(wGetAll, reqGetAll)
	var listCards []*model.Card
	if err := json.NewDecoder(wGetAll.Body).Decode(&listCards); err != nil {
		t.Fatalf("failed to decode card list: %v", err)
	}
	if len(listCards) != 1 {
		t.Fatalf("expected 1 card in list, got %d", len(listCards))
	}
	assertChecklistOrder("GET /api/cards", listCards[0].CustomFields)

	// Verify directly from Markdown file on disk
	diskCards, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("GetAllCards failed: %v", err)
	}
	if len(diskCards) != 1 {
		t.Fatalf("expected 1 disk card, got %d", len(diskCards))
	}
	assertChecklistOrder("disk", diskCards[0].CustomFields)
}

func TestDuplicateCardRootWithFieldsAndPosition(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	card1 := &model.Card{
		Title:    "First Card",
		ColumnID: "col-todo",
		Rank:     "0|i0000i",
		Tags:     []string{"backend", "go"},
		Content:  "# Details\n\nOriginal markdown body.",
		CustomFields: []model.CustomFieldValue{
			{
				ID:      "cf-priority-orig",
				FieldID: "preset-priority",
				Name:    "Priority",
				Type:    model.FieldTypeDropdown,
				Value:   "High",
				Options: []model.CustomFieldOption{
					{ID: "opt-1", Value: "High", Color: "#ef4444"},
				},
				Enabled: true,
			},
			{
				ID:   "cf-checklist-orig",
				Name: "Checklist",
				Type: model.FieldTypeChecklist,
				Value: []any{
					map[string]any{"id": "item-1", "text": "Step 1", "completed": true},
					map[string]any{"id": "item-2", "text": "Step 2", "completed": false},
				},
				Enabled: true,
			},
		},
	}
	card2 := &model.Card{
		Title:    "Second Card",
		ColumnID: "col-todo",
		Rank:     "0|i0010i",
	}
	if err := store.SaveCard(card1); err != nil {
		t.Fatalf("failed to save card1: %v", err)
	}
	if err := store.SaveCard(card2); err != nil {
		t.Fatalf("failed to save card2: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// 1. Duplicate with custom title
	body := bytes.NewBufferString(`{"title":"First Card (コピー)"}`)
	req := httptest.NewRequest("POST", "/api/cards/"+card1.ID+"/duplicate", body)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	var dup model.Card
	if err := json.NewDecoder(w.Body).Decode(&dup); err != nil {
		t.Fatalf("failed to decode duplicated card: %v", err)
	}

	if dup.ID == "" || dup.ID == card1.ID {
		t.Fatalf("expected new unique ID, got %q", dup.ID)
	}
	if dup.Title != "First Card (コピー)" {
		t.Errorf("expected title 'First Card (コピー)', got %q", dup.Title)
	}
	if dup.ColumnID != "col-todo" {
		t.Errorf("expected column 'col-todo', got %q", dup.ColumnID)
	}
	if dup.Content != card1.Content {
		t.Errorf("expected content %q, got %q", card1.Content, dup.Content)
	}
	if len(dup.Tags) != 2 || dup.Tags[0] != "backend" || dup.Tags[1] != "go" {
		t.Errorf("expected tags [backend go], got %v", dup.Tags)
	}
	if len(dup.CustomFields) != 2 {
		t.Fatalf("expected 2 custom fields, got %d", len(dup.CustomFields))
	}
	if dup.CustomFields[0].ID == "" || dup.CustomFields[0].ID == "cf-priority-orig" {
		t.Errorf("expected fresh custom field ID, got %q", dup.CustomFields[0].ID)
	}
	if dup.CustomFields[0].FieldID != "preset-priority" || dup.CustomFields[0].Value != "High" {
		t.Errorf("unexpected cloned dropdown field: %+v", dup.CustomFields[0])
	}

	// Verify position: immediately after card1 and before card2
	if card1.Rank >= dup.Rank || dup.Rank >= card2.Rank {
		t.Errorf(
			"expected duplicated rank strictly between card1 (%q) and card2 (%q), got %q",
			card1.Rank,
			card2.Rank,
			dup.Rank,
		)
	}

	// Verify GET /api/cards returns order: card1, dup, card2
	reqList := httptest.NewRequest("GET", "/api/cards", nil)
	wList := httptest.NewRecorder()
	mux.ServeHTTP(wList, reqList)
	var list []*model.Card
	if err := json.NewDecoder(wList.Body).Decode(&list); err != nil {
		t.Fatalf("failed to decode list: %v", err)
	}
	if len(list) != 3 || list[0].ID != card1.ID || list[1].ID != dup.ID || list[2].ID != card2.ID {
		t.Errorf("unexpected card order after duplicate: %+v", list)
	}

	// 2. Duplicate with empty body uses default "(Copy)" suffix
	reqDefault := httptest.NewRequest("POST", "/api/cards/"+card2.ID+"/duplicate", nil)
	wDefault := httptest.NewRecorder()
	mux.ServeHTTP(wDefault, reqDefault)
	if wDefault.Code != http.StatusCreated {
		t.Fatalf(
			"expected 201 Created for empty body, got %d: %s",
			wDefault.Code,
			wDefault.Body.String(),
		)
	}
	var dup2 model.Card
	if err := json.NewDecoder(wDefault.Body).Decode(&dup2); err != nil {
		t.Fatalf("failed to decode dup2: %v", err)
	}
	if dup2.Title != "Second Card (Copy)" {
		t.Errorf("expected default title 'Second Card (Copy)', got %q", dup2.Title)
	}
	if card2.Rank >= dup2.Rank {
		t.Errorf("expected dup2 rank (%q) > card2 rank (%q)", dup2.Rank, card2.Rank)
	}

	// 3. Duplicate with custom title and target column places card at the end of target column
	existingDoing := &model.Card{
		Title:    "Existing Doing Card",
		ColumnID: "col-doing",
		Rank:     "0|i0000i",
	}
	if err := store.SaveCard(existingDoing); err != nil {
		t.Fatalf("failed to save existingDoing: %v", err)
	}

	bodyCrossCol := bytes.NewBufferString(
		`{"title":"Moved Copy","column_id":"col-doing"}`,
	)
	reqCrossCol := httptest.NewRequest(
		"POST",
		"/api/cards/"+card1.ID+"/duplicate",
		bodyCrossCol,
	)
	wCrossCol := httptest.NewRecorder()
	mux.ServeHTTP(wCrossCol, reqCrossCol)
	if wCrossCol.Code != http.StatusCreated {
		t.Fatalf(
			"expected 201 Created for cross-column duplicate, got %d: %s",
			wCrossCol.Code,
			wCrossCol.Body.String(),
		)
	}
	var dupCrossCol model.Card
	if err := json.NewDecoder(wCrossCol.Body).Decode(&dupCrossCol); err != nil {
		t.Fatalf("failed to decode dupCrossCol: %v", err)
	}
	if dupCrossCol.Title != "Moved Copy" {
		t.Errorf("expected title 'Moved Copy', got %q", dupCrossCol.Title)
	}
	if dupCrossCol.ColumnID != "col-doing" {
		t.Errorf("expected column 'col-doing', got %q", dupCrossCol.ColumnID)
	}
	if existingDoing.Rank >= dupCrossCol.Rank {
		t.Errorf(
			"expected dupCrossCol rank (%q) > existingDoing rank (%q)",
			dupCrossCol.Rank,
			existingDoing.Rank,
		)
	}
}

func TestDuplicateCardWithSubcardsAndIsolation(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	sqliteCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, ".local_cache.db"))
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	parent := &model.Card{
		Title:    "Parent Card",
		ColumnID: "col-todo",
		Rank:     "0|i0000i",
		Content:  "Parent body",
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}

	sub1 := &model.Card{
		ParentID: parent.ID,
		Title:    "Subcard A",
		ColumnID: "",
		Rank:     "0|a",
		Tags:     []string{"sub-tag"},
		Content:  "Full markdown body for subcard A",
	}
	sub2 := &model.Card{
		ParentID: parent.ID,
		Title:    "Subcard B",
		ColumnID: "",
		Rank:     "0|b",
		Content:  "Full markdown body for subcard B",
	}
	if err := store.SaveCard(sub1); err != nil {
		t.Fatalf("failed to save sub1: %v", err)
	}
	if err := store.SaveCard(sub2); err != nil {
		t.Fatalf("failed to save sub2: %v", err)
	}
	parent.Subcards = []model.SubcardRef{
		{ID: sub1.ID, Completed: true},
		{ID: sub2.ID, Completed: false},
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to update parent subcards: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// Duplicate parent (default include_subcards=true)
	req := httptest.NewRequest("POST", "/api/cards/"+parent.ID+"/duplicate", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	var dupParent model.Card
	if err := json.NewDecoder(w.Body).Decode(&dupParent); err != nil {
		t.Fatalf("failed to decode duplicated parent: %v", err)
	}

	if dupParent.SubcardsCount != 2 || dupParent.SubcardsCompletedCount != 1 {
		t.Fatalf(
			"expected 2 subcards (1 completed), got count=%d completed=%d",
			dupParent.SubcardsCount,
			dupParent.SubcardsCompletedCount,
		)
	}
	if len(dupParent.Subcards) != 2 {
		t.Fatalf("expected 2 subcard refs on duplicated parent, got %d", len(dupParent.Subcards))
	}
	if dupParent.Subcards[0].ID == sub1.ID || dupParent.Subcards[1].ID == sub2.ID {
		t.Fatalf("duplicated parent must not share subcard IDs with original")
	}
	if !dupParent.Subcards[0].Completed || dupParent.Subcards[1].Completed {
		t.Errorf("expected subcard completion states [true, false], got %+v", dupParent.Subcards)
	}

	// Verify duplicated subcard content is preserved on disk even with SQLite cache enabled
	dupSub1, err := store.GetCardByID(dupParent.Subcards[0].ID)
	if err != nil {
		t.Fatalf("failed to load duplicated subcard 1: %v", err)
	}
	if dupSub1.ParentID != dupParent.ID ||
		dupSub1.Title != "Subcard A" ||
		dupSub1.Content != "Full markdown body for subcard A" {
		t.Errorf("unexpected duplicated subcard 1: %+v", dupSub1)
	}

	// Deleting duplicated parent must NOT affect original parent or original subcards
	reqDel := httptest.NewRequest("DELETE", "/api/cards/"+dupParent.ID, nil)
	wDel := httptest.NewRecorder()
	mux.ServeHTTP(wDel, reqDel)
	if wDel.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", wDel.Code)
	}

	origSubs, err := store.GetSubcardsByParentID(parent.ID)
	if err != nil || len(origSubs) != 2 {
		t.Fatalf(
			"expected original 2 subcards intact after deleting duplicate, got %v (err=%v)",
			origSubs,
			err,
		)
	}

	// Duplicate with include_subcards=false
	reqNoSubs := httptest.NewRequest(
		"POST",
		"/api/cards/"+parent.ID+"/duplicate",
		bytes.NewBufferString(`{"include_subcards":false}`),
	)
	wNoSubs := httptest.NewRecorder()
	mux.ServeHTTP(wNoSubs, reqNoSubs)
	if wNoSubs.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d", wNoSubs.Code)
	}
	var dupNoSubs model.Card
	if err := json.NewDecoder(wNoSubs.Body).Decode(&dupNoSubs); err != nil {
		t.Fatalf("failed to decode dupNoSubs: %v", err)
	}
	if len(dupNoSubs.Subcards) != 0 || dupNoSubs.SubcardsCount != 0 {
		t.Errorf("expected 0 subcards when include_subcards=false, got %+v", dupNoSubs.Subcards)
	}
}

func TestDuplicateSubcardAndErrors(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	parent := &model.Card{Title: "Parent", ColumnID: "col-todo", Rank: "0|i0000i"}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}
	sub1 := &model.Card{ParentID: parent.ID, Title: "Sub 1", Rank: "0|a", Content: "Sub 1 body"}
	sub2 := &model.Card{ParentID: parent.ID, Title: "Sub 2", Rank: "0|z", Content: "Sub 2 body"}
	if err := store.SaveCard(sub1); err != nil {
		t.Fatalf("failed to save sub1: %v", err)
	}
	if err := store.SaveCard(sub2); err != nil {
		t.Fatalf("failed to save sub2: %v", err)
	}
	parent.Subcards = []model.SubcardRef{
		{ID: sub1.ID, Completed: true},
		{ID: sub2.ID, Completed: false},
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent subcards: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	// Duplicate sub1 -> becomes sibling immediately after sub1 in parent's Subcards
	req := httptest.NewRequest(
		"POST",
		"/api/cards/"+sub1.ID+"/duplicate",
		bytes.NewBufferString(`{"title":"Sub 1 (Copy)"}`),
	)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	var dupSub model.Card
	if err := json.NewDecoder(w.Body).Decode(&dupSub); err != nil {
		t.Fatalf("failed to decode duplicated subcard: %v", err)
	}
	if dupSub.ParentID != parent.ID {
		t.Errorf("expected duplicated subcard ParentID %q, got %q", parent.ID, dupSub.ParentID)
	}
	if !dupSub.Completed {
		t.Errorf("expected duplicated subcard to preserve completed=true")
	}

	reloadedParent, err := store.GetCardByID(parent.ID)
	if err != nil {
		t.Fatalf("failed to reload parent: %v", err)
	}
	if len(reloadedParent.Subcards) != 3 ||
		reloadedParent.Subcards[0].ID != sub1.ID ||
		reloadedParent.Subcards[1].ID != dupSub.ID ||
		!reloadedParent.Subcards[1].Completed ||
		reloadedParent.Subcards[2].ID != sub2.ID {
		t.Errorf("unexpected parent subcards after duplicating sub1: %+v", reloadedParent.Subcards)
	}

	// Error: 404 Not Found
	req404 := httptest.NewRequest("POST", "/api/cards/nonexistent-id/duplicate", nil)
	w404 := httptest.NewRecorder()
	mux.ServeHTTP(w404, req404)
	if w404.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unknown card ID, got %d", w404.Code)
	}

	// Error: 400 Bad Request for malformed JSON
	req400 := httptest.NewRequest(
		"POST",
		"/api/cards/"+parent.ID+"/duplicate",
		bytes.NewBufferString(`{invalid json`),
	)
	w400 := httptest.NewRecorder()
	mux.ServeHTTP(w400, req400)
	if w400.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for malformed JSON, got %d", w400.Code)
	}
}

func TestArchivedColumnsAndLanesAPI(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	server := NewServer(store, nil)
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	cfg := model.BoardConfig{
		Version: model.CurrentBoardConfigVersion,
		Columns: []model.Column{
			{ID: "col-todo", Name: "Todo", Visible: true, Order: 1},
			{ID: "col-hidden", Name: "Hidden", Visible: false, Order: 2},
			{ID: "col-archived", Name: "Archived", Visible: true, Archived: true, Order: 3},
		},
		Lanes: []model.BoardLane{
			{ID: "lane-main", ColumnIDs: []string{"col-todo", "col-hidden", "col-archived"}},
		},
	}

	body, _ := json.Marshal(cfg)
	reqPut := httptest.NewRequest("PUT", "/api/config", bytes.NewReader(body))
	wPut := httptest.NewRecorder()
	mux.ServeHTTP(wPut, reqPut)
	if wPut.Code != http.StatusOK {
		t.Fatalf("expected 200 PUT /api/config, got %d: %s", wPut.Code, wPut.Body.String())
	}

	var savedCfg model.BoardConfig
	if err := json.NewDecoder(wPut.Body).Decode(&savedCfg); err != nil {
		t.Fatalf("failed to decode saved config: %v", err)
	}
	if len(savedCfg.Lanes) != 1 || len(savedCfg.Lanes[0].ColumnIDs) != 2 {
		t.Fatalf(
			"expected archived column to be stripped from saved lanes, got %+v",
			savedCfg.Lanes,
		)
	}

	_ = store.SaveCard(&model.Card{Title: "Visible Card", ColumnID: "col-todo", Rank: "0|a"})
	_ = store.SaveCard(&model.Card{Title: "Hidden Card", ColumnID: "col-hidden", Rank: "0|b"})
	_ = store.SaveCard(&model.Card{Title: "Archived Card", ColumnID: "col-archived", Rank: "0|c"})

	// Default GET /api/cards returns only visible & non-archived cards
	reqDefault := httptest.NewRequest("GET", "/api/cards", nil)
	wDefault := httptest.NewRecorder()
	mux.ServeHTTP(wDefault, reqDefault)
	var defaultCards []*model.Card
	_ = json.NewDecoder(wDefault.Body).Decode(&defaultCards)
	if len(defaultCards) != 1 || defaultCards[0].Title != "Visible Card" {
		t.Fatalf("expected only Visible Card from default GET /api/cards, got %+v", defaultCards)
	}

	// GET /api/cards?include_hidden=true&include_archived=true returns all 3
	reqAll := httptest.NewRequest(
		"GET",
		"/api/cards?include_hidden=true&include_archived=true",
		nil,
	)
	wAll := httptest.NewRecorder()
	mux.ServeHTTP(wAll, reqAll)
	var allCards []*model.Card
	_ = json.NewDecoder(wAll.Body).Decode(&allCards)
	if len(allCards) != 3 {
		t.Fatalf("expected 3 cards with include_hidden & include_archived, got %d", len(allCards))
	}
}

func TestUpdateCardValidationAndSubcardDetails(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	parent := &model.Card{Title: "Parent Card", ColumnID: "col-todo", Rank: "0|i0000i"}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}
	sub := &model.Card{Title: "Child Card", ParentID: parent.ID, Rank: "0|i0000i"}
	if err := store.SaveCard(sub); err != nil {
		t.Fatalf("failed to save sub: %v", err)
	}
	_ = store.SyncParentSubcardLinks(sub.ID, "", parent.ID, false)

	srv := NewServer(store, search.NewEngine(nil))
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	// 1. Clearing column_id on a root card must be rejected with 400
	emptyColReq := httptest.NewRequest(
		"PUT",
		"/api/cards/"+parent.ID,
		bytes.NewBufferString(`{"column_id":""}`),
	)
	wEmptyCol := httptest.NewRecorder()
	mux.ServeHTTP(wEmptyCol, emptyColReq)
	if wEmptyCol.Code != http.StatusBadRequest {
		t.Fatalf(
			"expected 400 when clearing root card column_id, got %d: %s",
			wEmptyCol.Code,
			wEmptyCol.Body.String(),
		)
	}

	// 2. Updating a parent card returns attached subcard_details and subcards_count
	updateReq := httptest.NewRequest(
		"PUT",
		"/api/cards/"+parent.ID,
		bytes.NewBufferString(`{"title":"Parent Card Updated"}`),
	)
	wUpdate := httptest.NewRecorder()
	mux.ServeHTTP(wUpdate, updateReq)
	if wUpdate.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid update, got %d: %s", wUpdate.Code, wUpdate.Body.String())
	}
	var updated model.Card
	if err := json.NewDecoder(wUpdate.Body).Decode(&updated); err != nil {
		t.Fatalf("failed to decode updated card: %v", err)
	}
	if updated.SubcardsCount != 1 {
		t.Errorf("expected SubcardsCount=1 in PUT response, got %d", updated.SubcardsCount)
	}
	subsSlice, ok := updated.SubcardDetails.([]any)
	if !ok || len(subsSlice) != 1 {
		t.Errorf(
			"expected 1 subcard in PUT response SubcardDetails, got %+v",
			updated.SubcardDetails,
		)
	}

	// 3. Unlinking an empty-column subcard without specifying column_id must be rejected with 400
	unlinkNoColReq := httptest.NewRequest(
		"PUT",
		"/api/cards/"+sub.ID,
		bytes.NewBufferString(`{"parent_id":""}`),
	)
	wUnlinkNoCol := httptest.NewRecorder()
	mux.ServeHTTP(wUnlinkNoCol, unlinkNoColReq)
	if wUnlinkNoCol.Code != http.StatusBadRequest {
		t.Fatalf(
			"expected 400 when unlinking subcard without column_id, got %d: %s",
			wUnlinkNoCol.Code,
			wUnlinkNoCol.Body.String(),
		)
	}

	// 4. Whitespace-padded same column_id must not trigger a rank change
	second := &model.Card{Title: "Second Todo", ColumnID: "col-todo", Rank: "0|m0000i"}
	if err := store.SaveCard(second); err != nil {
		t.Fatalf("failed to save second card: %v", err)
	}
	sameColReq := httptest.NewRequest(
		"PUT",
		"/api/cards/"+parent.ID,
		bytes.NewBufferString(`{"column_id":" col-todo "}`),
	)
	wSameCol := httptest.NewRecorder()
	mux.ServeHTTP(wSameCol, sameColReq)
	if wSameCol.Code != http.StatusOK {
		t.Fatalf(
			"expected 200 on trimmed same column_id, got %d: %s",
			wSameCol.Code,
			wSameCol.Body.String(),
		)
	}
	var sameColUpdated model.Card
	if err := json.NewDecoder(wSameCol.Body).Decode(&sameColUpdated); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if sameColUpdated.Rank != parent.Rank {
		t.Errorf("expected rank to remain %q, got %q", parent.Rank, sameColUpdated.Rank)
	}

	// 5. Clearing column_id on a subcard preserves its rank
	setSubColReq := httptest.NewRequest(
		"PUT",
		"/api/cards/"+sub.ID,
		bytes.NewBufferString(`{"column_id":"col-todo","rank":"0|z0000i"}`),
	)
	wSetSubCol := httptest.NewRecorder()
	mux.ServeHTTP(wSetSubCol, setSubColReq)
	if wSetSubCol.Code != http.StatusOK {
		t.Fatalf(
			"expected 200 when setting subcard column_id, got %d: %s",
			wSetSubCol.Code,
			wSetSubCol.Body.String(),
		)
	}

	clearSubColReq := httptest.NewRequest(
		"PUT",
		"/api/cards/"+sub.ID,
		bytes.NewBufferString(`{"column_id":""}`),
	)
	wClearSubCol := httptest.NewRecorder()
	mux.ServeHTTP(wClearSubCol, clearSubColReq)
	if wClearSubCol.Code != http.StatusOK {
		t.Fatalf(
			"expected 200 when clearing subcard column_id, got %d: %s",
			wClearSubCol.Code,
			wClearSubCol.Body.String(),
		)
	}
	var clearedSub model.Card
	if err := json.NewDecoder(wClearSubCol.Body).Decode(&clearedSub); err != nil {
		t.Fatalf("failed to decode cleared subcard response: %v", err)
	}
	if clearedSub.ColumnID != "" {
		t.Errorf("expected subcard column_id to be empty, got %q", clearedSub.ColumnID)
	}
	if clearedSub.Rank != "0|z0000i" {
		t.Errorf(
			"expected subcard rank to remain %q when clearing column_id, got %q",
			"0|z0000i",
			clearedSub.Rank,
		)
	}
}

func TestSearchFallbackSearchesFullBodyWithSyncedCache(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	c, err := cache.NewSQLiteCache(filepath.Join(tempDir, "cache.db"))
	if err != nil {
		t.Fatalf("failed to create cache: %v", err)
	}
	defer func() { _ = c.Close() }()
	store.SetCache(c)

	longPrefix := strings.Repeat("padding text line\n", 40)
	parent := &model.Card{
		Title:    "Parent Card",
		ColumnID: "col-todo",
		Rank:     "0|i0000i",
		Content:  longPrefix + "DeepParentBodyToken",
	}
	if err := store.SaveCard(parent); err != nil {
		t.Fatalf("failed to save parent: %v", err)
	}
	sub := &model.Card{
		Title:    "Sub Card",
		ParentID: parent.ID,
		Rank:     "0|i0000i",
		Content:  longPrefix + "DeepSubcardBodyToken",
	}
	if err := store.SaveCard(sub); err != nil {
		t.Fatalf("failed to save sub: %v", err)
	}
	_ = store.SyncParentSubcardLinks(sub.ID, "", parent.ID, false)

	if err := store.SyncCache(); err != nil {
		t.Fatalf("SyncCache failed: %v", err)
	}

	// Synced cache enabled on store, but searchEngine disabled -> forces in-memory fallback
	srv := NewServer(store, search.NewEngine(nil))
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	for _, q := range []string{"DeepParentBodyToken", "DeepSubcardBodyToken"} {
		req := httptest.NewRequest("GET", "/api/cards?q="+q, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/cards?q=%s failed with %d: %s", q, w.Code, w.Body.String())
		}
		var results []*model.Card
		if err := json.NewDecoder(w.Body).Decode(&results); err != nil {
			t.Fatalf("failed to decode results for %s: %v", q, err)
		}
		if len(results) != 1 || results[0].ID != parent.ID {
			t.Fatalf(
				"expected query %q to match parent %s via full body fallback, got %+v",
				q,
				parent.ID,
				results,
			)
		}
	}

	// Unsynced cache with non-nil searchEngine must also fall back to disk search instead of querying stale FTS5
	emptyCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, "unsynced.db"))
	if err != nil {
		t.Fatalf("failed to create unsynced cache: %v", err)
	}
	defer func() { _ = emptyCache.Close() }()
	store.SetCache(emptyCache) // cacheSynced = false

	srvUnsynced := NewServer(store, search.NewEngine(emptyCache))
	muxUnsynced := http.NewServeMux()
	srvUnsynced.RegisterRoutes(muxUnsynced)

	for _, q := range []string{"DeepParentBodyToken", "DeepSubcardBodyToken"} {
		req := httptest.NewRequest("GET", "/api/cards?q="+q, nil)
		w := httptest.NewRecorder()
		muxUnsynced.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf(
				"GET /api/cards?q=%s with unsynced cache failed with %d: %s",
				q,
				w.Code,
				w.Body.String(),
			)
		}
		var results []*model.Card
		if err := json.NewDecoder(w.Body).Decode(&results); err != nil {
			t.Fatalf("failed to decode results for %s: %v", q, err)
		}
		if len(results) != 1 || results[0].ID != parent.ID {
			t.Fatalf(
				"expected query %q with unsynced cache to fall back and match parent %s, got %+v",
				q,
				parent.ID,
				results,
			)
		}
	}
}
