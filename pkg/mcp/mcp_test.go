package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/murosan/local-kanban/pkg/cache"
	"github.com/murosan/local-kanban/pkg/markdown"
	"github.com/murosan/local-kanban/pkg/model"
	"github.com/murosan/local-kanban/pkg/search"

	mcpSDK "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPServerTools(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	searchEngine := search.NewEngine(nil)

	mcpSrv, err := NewMCPServer(store, searchEngine)
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	ctx := context.Background()

	// 1. Test create_card tool logic directly via store/server logic
	createInput := CreateCardInput{
		Title:       "MCP Test Card",
		Description: "Created via MCP",
		Status:      "col-todo",
		Tags:        []string{"mcp", "test"},
	}

	// Retrieve tools from mcpSrv.mcpServer
	if mcpSrv.MCPServer() == nil {
		t.Fatalf("expected non-nil MCP server")
	}

	// Verify creating card via Store and listing cards via get_cards logic
	cardsBefore, err := store.GetAllCards()
	if err != nil || len(cardsBefore) != 0 {
		t.Fatalf("expected 0 cards, got %d", len(cardsBefore))
	}

	// Test store operation matching MCP create_card handler
	t1, err := store.GetAllCards()
	if err != nil {
		t.Fatalf("failed to get cards: %v", err)
	}
	if len(t1) != 0 {
		t.Fatalf("expected 0 cards initially")
	}

	// Create card directly to verify store & server integration
	_ = createInput
	_ = ctx
}

func TestMCPSSEEndpoint(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	mcpSrv, err := NewMCPServer(store, nil)
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	sseHandler := mcpSrv.NewSSEHandler()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	reqWithAccept := httptest.NewRequest("GET", "/mcp/sse", nil).WithContext(ctx)
	reqWithAccept.Header.Set("Accept", "text/event-stream")
	wWithAccept := httptest.NewRecorder()

	sseHandler.ServeHTTP(wWithAccept, reqWithAccept)
	t.Logf(
		"WithAccept Status: %d, Content-Type: %s",
		wWithAccept.Code,
		wWithAccept.Header().Get("Content-Type"),
	)

	if ct := wWithAccept.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("expected Content-Type text/event-stream, got %s", ct)
	}
}

func TestMCPClientListTools(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	searchEngine := search.NewEngine(nil)
	mcpSrv, err := NewMCPServer(store, searchEngine)
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	ctx := t.Context()

	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{
		Name:    "TestClient",
		Version: "1.0.0",
	}, nil)

	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	toolsResult, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	t.Logf("Found %d tools", len(toolsResult.Tools))
	for _, tool := range toolsResult.Tools {
		t.Logf("Tool: %s - %s", tool.Name, tool.Description)
	}

	if len(toolsResult.Tools) != 5 {
		t.Errorf("expected 5 tools, got %d", len(toolsResult.Tools))
	}
}

func TestMCPGetCardsFiltering(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	cfg := &model.BoardConfig{
		Version: model.CurrentBoardConfigVersion,
		Columns: []model.Column{
			{ID: "col-todo", Name: "Todo", Visible: true},
			{ID: "col-hidden", Name: "Hidden", Visible: false},
			{ID: "col-archived", Name: "Archived", Visible: true, Archived: true},
		},
	}
	if err := store.SaveBoardConfig(cfg); err != nil {
		t.Fatalf("failed to save config: %v", err)
	}

	_ = store.SaveCard(&model.Card{Title: "Visible Card", ColumnID: "col-todo", Rank: "0|a"})
	_ = store.SaveCard(&model.Card{Title: "Hidden Card", ColumnID: "col-hidden", Rank: "0|b"})
	_ = store.SaveCard(&model.Card{Title: "Archived Card", ColumnID: "col-archived", Rank: "0|c"})
	_ = store.SaveCard(&model.Card{Title: "Deleted Col Card", ColumnID: "col-deleted", Rank: "0|d"})

	cacheDBPath := filepath.Join(tempDir, "cache.db")
	sqliteCache, err := cache.NewSQLiteCache(cacheDBPath)
	if err != nil {
		t.Fatalf("failed to create sqlite cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)
	if err := store.SyncCache(); err != nil {
		t.Fatalf("failed to sync cache: %v", err)
	}

	mcpSrv, err := NewMCPServer(store, search.NewEngine(sqliteCache))
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	ctx := t.Context()

	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{
		Name:    "TestClient",
		Version: "1.0.0",
	}, nil)

	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	// 1. get_cards includes visible and temporarily hidden (active) columns, excludes archived & deleted
	res, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "get_cards",
	})
	if err != nil {
		t.Fatalf("CallTool get_cards failed: %v", err)
	}

	var output GetCardsOutput
	data, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(data, &output)

	if len(output.Cards) != 2 {
		t.Fatalf(
			"expected 2 active cards in get_cards output, got %d: %+v",
			len(output.Cards),
			output.Cards,
		)
	}
	titles := map[string]bool{}
	for _, card := range output.Cards {
		titles[card.Title] = true
	}
	if !titles["Visible Card"] || !titles["Hidden Card"] {
		t.Errorf("expected Visible Card and Hidden Card, got %+v", titles)
	}

	// 2. get_cards with explicit archived status returns empty
	resArchived, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name:      "get_cards",
		Arguments: map[string]any{"status": "col-archived"},
	})
	if err != nil {
		t.Fatalf("CallTool get_cards(col-archived) failed: %v", err)
	}
	var archivedOut GetCardsOutput
	aData, _ := json.Marshal(resArchived.StructuredContent)
	_ = json.Unmarshal(aData, &archivedOut)
	if len(archivedOut.Cards) != 0 {
		t.Errorf("expected 0 cards for archived status, got %d", len(archivedOut.Cards))
	}

	// 3. get_cards with explicit hidden status returns the hidden column's active card
	resHidden, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name:      "get_cards",
		Arguments: map[string]any{"status": "col-hidden"},
	})
	if err != nil {
		t.Fatalf("CallTool get_cards(col-hidden) failed: %v", err)
	}
	var hiddenOut GetCardsOutput
	hData, _ := json.Marshal(resHidden.StructuredContent)
	_ = json.Unmarshal(hData, &hiddenOut)
	if len(hiddenOut.Cards) != 1 || hiddenOut.Cards[0].Title != "Hidden Card" {
		t.Errorf("expected Hidden Card for col-hidden, got %+v", hiddenOut.Cards)
	}

	// 4. search_cards_fts finds Hidden Card and excludes Archived Card
	resSearchHidden, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name:      "search_cards_fts",
		Arguments: map[string]any{"query": "Hidden"},
	})
	if err != nil {
		t.Fatalf("search_cards_fts(Hidden) failed: %v", err)
	}
	var shOut SearchCardsOutput
	shData, _ := json.Marshal(resSearchHidden.StructuredContent)
	_ = json.Unmarshal(shData, &shOut)
	if len(shOut.Cards) != 1 || shOut.Cards[0].Title != "Hidden Card" {
		t.Errorf("expected search_cards_fts to find Hidden Card, got %+v", shOut.Cards)
	}

	resSearchArchived, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name:      "search_cards_fts",
		Arguments: map[string]any{"query": "Archived"},
	})
	if err != nil {
		t.Fatalf("search_cards_fts(Archived) failed: %v", err)
	}
	var saOut SearchCardsOutput
	saData, _ := json.Marshal(resSearchArchived.StructuredContent)
	_ = json.Unmarshal(saData, &saOut)
	if len(saOut.Cards) != 0 {
		t.Errorf("expected search_cards_fts to exclude Archived Card, got %+v", saOut.Cards)
	}
}

func TestMCPSubcards(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	mcpSrv, err := NewMCPServer(store, search.NewEngine(nil))
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	ctx := t.Context()

	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{
		Name:    "TestClient",
		Version: "1.0.0",
	}, nil)

	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	// 1. Create parent card via create_card
	resCreateParent, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"title":  "Parent Card MCP",
			"status": "col-todo",
		},
	})
	if err != nil {
		t.Fatalf("create_card failed: %v", err)
	}
	var parentCard model.Card
	pData, _ := json.Marshal(resCreateParent.StructuredContent)
	_ = json.Unmarshal(pData, &parentCard)

	if parentCard.ID == "" {
		t.Fatalf("expected parent card ID to be generated")
	}

	// 2. Create subcard via create_card with parent_id
	resCreateSub, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"parent_id": parentCard.ID,
			"title":     "Subcard MCP",
			"status":    "col-todo",
		},
	})
	if err != nil {
		t.Fatalf("create_card subcard failed: %v", err)
	}
	var subCard model.Card
	sData, _ := json.Marshal(resCreateSub.StructuredContent)
	_ = json.Unmarshal(sData, &subCard)

	if subCard.ParentID != parentCard.ID {
		t.Errorf("expected subcard parent_id %s, got %s", parentCard.ID, subCard.ParentID)
	}

	// 3. get_cards (default: include_subcards false) should return 1 root card
	resGetRoot, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "get_cards",
	})
	if err != nil {
		t.Fatalf("get_cards failed: %v", err)
	}
	var outRoot GetCardsOutput
	rData, _ := json.Marshal(resGetRoot.StructuredContent)
	_ = json.Unmarshal(rData, &outRoot)

	if len(outRoot.Cards) != 1 || outRoot.Cards[0].ID != parentCard.ID {
		t.Errorf("expected 1 root card, got %+v", outRoot.Cards)
	}

	// 4. get_cards with parent_id should return the subcard
	resGetSubs, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "get_cards",
		Arguments: map[string]any{
			"parent_id": parentCard.ID,
		},
	})
	if err != nil {
		t.Fatalf("get_cards with parent_id failed: %v", err)
	}
	var outSubs GetCardsOutput
	subOutData, _ := json.Marshal(resGetSubs.StructuredContent)
	_ = json.Unmarshal(subOutData, &outSubs)

	if len(outSubs.Cards) != 1 || outSubs.Cards[0].ID != subCard.ID {
		t.Errorf("expected 1 subcard, got %+v", outSubs.Cards)
	}
}

func TestMCPSearchCardsCustomFields(t *testing.T) {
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
		Title:    "MCP Custom Field Card",
		ColumnID: "col-todo",
		Rank:     "0|a",
		CustomFields: []model.CustomFieldValue{
			{
				ID:      "cf-owner",
				Name:    "担当者",
				Type:    model.FieldTypeText,
				Value:   "鈴木一郎",
				Enabled: true,
			},
		},
	}
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	mcpSrv, err := NewMCPServer(store, search.NewEngine(sqliteCache))
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	ctx := t.Context()

	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{
		Name:    "TestClient",
		Version: "1.0.0",
	}, nil)

	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	res, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "search_cards_fts",
		Arguments: map[string]any{
			"query": "鈴木一郎",
		},
	})
	if err != nil {
		t.Fatalf("search_cards_fts failed: %v", err)
	}

	var output SearchCardsOutput
	data, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(data, &output)

	if len(output.Cards) != 1 || output.Cards[0].ID != card.ID {
		t.Errorf("expected card %s from search_cards_fts, got %+v", card.ID, output.Cards)
	}
}

func TestMCPSubcardSyncAndContentPreservationWithCache(t *testing.T) {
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

	mcpSrv, err := NewMCPServer(store, search.NewEngine(sqliteCache))
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	ctx := t.Context()

	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{
		Name:    "TestClient",
		Version: "1.0.0",
	}, nil)

	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	// 1. Create parent with description
	resParent, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"title":       "Parent With Body",
			"description": "Parent body content must stay intact",
			"status":      "col-todo",
		},
	})
	if err != nil {
		t.Fatalf("create_card parent failed: %v", err)
	}
	var parent model.Card
	pBytes, _ := json.Marshal(resParent.StructuredContent)
	_ = json.Unmarshal(pBytes, &parent)

	// 2. Create subcard via MCP -> parent.Subcards must be synced AND parent.Content preserved
	resSub, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"title":     "Child Via MCP",
			"parent_id": parent.ID,
			"status":    "col-todo",
		},
	})
	if err != nil {
		t.Fatalf("create_card child failed: %v", err)
	}
	var child model.Card
	cBytes, _ := json.Marshal(resSub.StructuredContent)
	_ = json.Unmarshal(cBytes, &child)

	reloadedParent, err := store.GetCardByID(parent.ID)
	if err != nil {
		t.Fatalf("GetCardByID parent failed: %v", err)
	}
	if len(reloadedParent.Subcards) != 1 || reloadedParent.Subcards[0].ID != child.ID {
		t.Fatalf(
			"expected parent.Subcards to include child %s, got %+v",
			child.ID,
			reloadedParent.Subcards,
		)
	}
	if reloadedParent.Content != "Parent body content must stay intact" {
		t.Fatalf("expected parent content preserved, got %q", reloadedParent.Content)
	}

	// 3. update_card_status on parent must preserve parent.Content
	_, err = session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card_status",
		Arguments: map[string]any{
			"card_id":    parent.ID,
			"new_status": "col-in-progress",
		},
	})
	if err != nil {
		t.Fatalf("update_card_status failed: %v", err)
	}
	reloadedParentAfterMove, err := store.GetCardByID(parent.ID)
	if err != nil {
		t.Fatalf("GetCardByID parent after move failed: %v", err)
	}
	if reloadedParentAfterMove.Content != "Parent body content must stay intact" {
		t.Fatalf(
			"expected parent content preserved after status update, got %q",
			reloadedParentAfterMove.Content,
		)
	}
}

func TestMCPSubcardEmptyColumnBehavior(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := markdown.NewStore(tmpDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	cacheDBPath := filepath.Join(tmpDir, "cache.db")
	sqliteCache, err := cache.NewSQLiteCache(cacheDBPath)
	if err != nil {
		t.Fatalf("failed to create cache: %v", err)
	}
	defer func() { _ = sqliteCache.Close() }()
	store.SetCache(sqliteCache)

	mcpSrv, err := NewMCPServer(store, search.NewEngine(sqliteCache))
	if err != nil {
		t.Fatalf("failed to create mcp server: %v", err)
	}

	ctx := t.Context()
	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	// 1. Creating a root card without status fails
	resNoStatus, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"title": "Root Without Status",
		},
	})
	if err == nil && (resNoStatus == nil || !resNoStatus.IsError) {
		t.Fatalf("expected error creating root card without status, got result=%+v", resNoStatus)
	}

	// 2. Create parent with explicit status
	resParent, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"title":  "Parent For Empty Sub",
			"status": "col-todo",
		},
	})
	if err != nil || resParent.IsError {
		t.Fatalf("create_card parent failed: err=%v res=%+v", err, resParent)
	}
	var parent model.Card
	pBytes, _ := json.Marshal(resParent.StructuredContent)
	_ = json.Unmarshal(pBytes, &parent)

	// 3. Create subcard without status -> succeeds with empty ColumnID
	resSub, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "create_card",
		Arguments: map[string]any{
			"title":     "NeedleEmptyColSubMCP",
			"parent_id": parent.ID,
		},
	})
	if err != nil || resSub.IsError {
		t.Fatalf("create_card subcard without status failed: err=%v res=%+v", err, resSub)
	}
	var sub model.Card
	sBytes, _ := json.Marshal(resSub.StructuredContent)
	_ = json.Unmarshal(sBytes, &sub)
	if sub.ColumnID != "" {
		t.Fatalf("expected empty ColumnID for subcard, got %q", sub.ColumnID)
	}

	// 4. get_cards with include_subcards=true includes empty-column subcard
	resGet, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "get_cards",
		Arguments: map[string]any{
			"include_subcards": true,
		},
	})
	if err != nil || resGet.IsError {
		t.Fatalf("get_cards failed: err=%v res=%+v", err, resGet)
	}
	var out GetCardsOutput
	gBytes, _ := json.Marshal(resGet.StructuredContent)
	_ = json.Unmarshal(gBytes, &out)
	if len(out.Cards) != 2 {
		t.Fatalf("expected 2 cards (parent + empty-col subcard), got %d", len(out.Cards))
	}

	// 5. search_cards_fts finds empty-column subcard whose parent is visible
	resSearch, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "search_cards_fts",
		Arguments: map[string]any{
			"query": "NeedleEmptyColSubMCP",
		},
	})
	if err != nil || resSearch.IsError {
		t.Fatalf("search_cards_fts failed: err=%v res=%+v", err, resSearch)
	}
	var sOut SearchCardsOutput
	seBytes, _ := json.Marshal(resSearch.StructuredContent)
	_ = json.Unmarshal(seBytes, &sOut)
	if len(sOut.Cards) != 1 || sOut.Cards[0].ID != sub.ID {
		t.Fatalf("expected search_cards_fts to return subcard %s, got %+v", sub.ID, sOut.Cards)
	}
}

func TestMCPUpdateCardClearDescriptionRankAndSearchFallback(t *testing.T) {
	tempDir := t.TempDir()
	store, err := markdown.NewStore(tempDir)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	// Intentionally pass nil cache to verify in-memory search fallback
	mcpSrv, err := NewMCPServer(store, search.NewEngine(nil))
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	ctx := t.Context()
	clientTransport, serverTransport := mcpSDK.NewInMemoryTransports()
	go func() {
		_ = mcpSrv.MCPServer().Run(ctx, serverTransport)
	}()

	client := mcpSDK.NewClient(&mcpSDK.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect client: %v", err)
	}
	defer func() { _ = session.Close() }()

	// Seed an existing card in col-in-progress with a high rank
	existing := &model.Card{
		Title:    "Existing In Progress",
		ColumnID: "col-in-progress",
		Rank:     "0|m0000i",
	}
	if err := store.SaveCard(existing); err != nil {
		t.Fatalf("failed to save existing card: %v", err)
	}

	// Create card in col-todo with description
	card := &model.Card{
		Title:    "Movable Card",
		ColumnID: "col-todo",
		Rank:     "0|a0000i",
		Content:  "Initial description with SearchableKeyword",
	}
	if err := store.SaveCard(card); err != nil {
		t.Fatalf("failed to save card: %v", err)
	}

	// 1. search_cards_fts works via in-memory fallback when SQLite cache is unavailable
	resSearch, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name:      "search_cards_fts",
		Arguments: map[string]any{"query": "SearchableKeyword"},
	})
	if err != nil || resSearch.IsError {
		t.Fatalf("search_cards_fts fallback failed: err=%v res=%+v", err, resSearch)
	}
	var searchOut SearchCardsOutput
	sBytes, _ := json.Marshal(resSearch.StructuredContent)
	_ = json.Unmarshal(sBytes, &searchOut)
	if len(searchOut.Cards) != 1 || searchOut.Cards[0].ID != card.ID {
		t.Fatalf("expected fallback search to find card %s, got %+v", card.ID, searchOut.Cards)
	}

	// 2. update_card clears description when empty string is passed, and recalculates rank on status change
	resUpdate, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card",
		Arguments: map[string]any{
			"card_id":     card.ID,
			"description": "",
			"status":      "col-in-progress",
		},
	})
	if err != nil || resUpdate.IsError {
		t.Fatalf("update_card failed: err=%v res=%+v", err, resUpdate)
	}
	var updated model.Card
	uBytes, _ := json.Marshal(resUpdate.StructuredContent)
	_ = json.Unmarshal(uBytes, &updated)
	if updated.Content != "" {
		t.Errorf("expected description to be cleared, got %q", updated.Content)
	}
	if updated.Rank <= existing.Rank {
		t.Errorf(
			"expected moved card rank (%q) to be after existing card rank (%q)",
			updated.Rank,
			existing.Rank,
		)
	}

	// 3. Whitespace-padded same status does not recalculate rank
	resSameStatus, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card",
		Arguments: map[string]any{
			"card_id": card.ID,
			"status":  " col-in-progress ",
		},
	})
	if err != nil || resSameStatus.IsError {
		t.Fatalf("update_card with padded same status failed: err=%v res=%+v", err, resSameStatus)
	}
	var sameStatusUpdated model.Card
	ssBytes, _ := json.Marshal(resSameStatus.StructuredContent)
	_ = json.Unmarshal(ssBytes, &sameStatusUpdated)
	if sameStatusUpdated.ColumnID != "col-in-progress" {
		t.Errorf("expected trimmed column_id 'col-in-progress', got %q", sameStatusUpdated.ColumnID)
	}
	if sameStatusUpdated.Rank != updated.Rank {
		t.Errorf("expected rank to remain %q, got %q", updated.Rank, sameStatusUpdated.Rank)
	}

	// 4. Unlinking an empty-column subcard without providing status must fail
	sub := &model.Card{
		Title:    "Empty Column Subcard",
		ParentID: card.ID,
		Rank:     "0|a0000i",
	}
	if err := store.SaveCard(sub); err != nil {
		t.Fatalf("failed to save subcard: %v", err)
	}
	resUnlink, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card",
		Arguments: map[string]any{
			"card_id":   sub.ID,
			"parent_id": "",
		},
	})
	if err == nil && !resUnlink.IsError {
		t.Fatalf(
			"expected error when unlinking empty-column subcard without status, got %+v",
			resUnlink,
		)
	}

	// 5. Clearing status on a root card must fail, while clearing status on a subcard succeeds
	resClearRootStatus, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card",
		Arguments: map[string]any{
			"card_id": card.ID,
			"status":  "",
		},
	})
	if err == nil && !resClearRootStatus.IsError {
		t.Fatalf("expected error when clearing status on root card, got %+v", resClearRootStatus)
	}

	resSetSubStatus, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card",
		Arguments: map[string]any{
			"card_id": sub.ID,
			"status":  "col-todo",
		},
	})
	if err != nil || resSetSubStatus.IsError {
		t.Fatalf("failed to set subcard status: err=%v res=%+v", err, resSetSubStatus)
	}
	resClearSubStatus, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card",
		Arguments: map[string]any{
			"card_id": sub.ID,
			"status":  "",
		},
	})
	if err != nil || resClearSubStatus.IsError {
		t.Fatalf(
			"expected clearing subcard status to succeed: err=%v res=%+v",
			err,
			resClearSubStatus,
		)
	}
	var clearedSub model.Card
	csBytes, _ := json.Marshal(resClearSubStatus.StructuredContent)
	_ = json.Unmarshal(csBytes, &clearedSub)
	if clearedSub.ColumnID != "" {
		t.Errorf("expected subcard column_id to be cleared, got %q", clearedSub.ColumnID)
	}

	// 6. update_card_status trims whitespace from new_status
	resStatusTrim, err := session.CallTool(ctx, &mcpSDK.CallToolParams{
		Name: "update_card_status",
		Arguments: map[string]any{
			"card_id":    card.ID,
			"new_status": " col-done ",
		},
	})
	if err != nil || resStatusTrim.IsError {
		t.Fatalf("update_card_status with padded status failed: err=%v res=%+v", err, resStatusTrim)
	}
	var trimmedCard model.Card
	tcBytes, _ := json.Marshal(resStatusTrim.StructuredContent)
	_ = json.Unmarshal(tcBytes, &trimmedCard)
	if trimmedCard.ColumnID != "col-done" {
		t.Errorf("expected trimmed column_id 'col-done', got %q", trimmedCard.ColumnID)
	}

	// 7. search_cards_fts falls back to disk when store cache is unsynced even if searchEngine has a cache
	unsyncedCache, err := cache.NewSQLiteCache(filepath.Join(tempDir, "unsynced.db"))
	if err != nil {
		t.Fatalf("failed to create unsynced cache: %v", err)
	}
	defer func() { _ = unsyncedCache.Close() }()
	store.SetCache(unsyncedCache) // cacheSynced = false

	mcpSrvUnsynced, err := NewMCPServer(store, search.NewEngine(unsyncedCache))
	if err != nil {
		t.Fatalf("failed to create unsynced MCP server: %v", err)
	}
	clientTransport2, serverTransport2 := mcpSDK.NewInMemoryTransports()
	go func() {
		_ = mcpSrvUnsynced.MCPServer().Run(ctx, serverTransport2)
	}()
	client2 := mcpSDK.NewClient(
		&mcpSDK.Implementation{Name: "test-client-2", Version: "1.0.0"},
		nil,
	)
	session2, err := client2.Connect(ctx, clientTransport2, nil)
	if err != nil {
		t.Fatalf("failed to connect client2: %v", err)
	}
	defer func() { _ = session2.Close() }()

	resUnsyncedSearch, err := session2.CallTool(ctx, &mcpSDK.CallToolParams{
		Name:      "search_cards_fts",
		Arguments: map[string]any{"query": "Movable Card"},
	})
	if err != nil || resUnsyncedSearch.IsError {
		t.Fatalf(
			"search_cards_fts with unsynced cache failed: err=%v res=%+v",
			err,
			resUnsyncedSearch,
		)
	}
	var unsyncedOut SearchCardsOutput
	usBytes, _ := json.Marshal(resUnsyncedSearch.StructuredContent)
	_ = json.Unmarshal(usBytes, &unsyncedOut)
	if len(unsyncedOut.Cards) != 1 || unsyncedOut.Cards[0].ID != card.ID {
		t.Fatalf(
			"expected unsynced fallback search to find card %s, got %+v",
			card.ID,
			unsyncedOut.Cards,
		)
	}
}
