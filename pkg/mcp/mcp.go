package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/murosan/local-kanban/pkg/lexorank"
	"github.com/murosan/local-kanban/pkg/markdown"
	"github.com/murosan/local-kanban/pkg/model"
	"github.com/murosan/local-kanban/pkg/search"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Server struct {
	mcpServer    *mcp.Server
	store        *markdown.Store
	searchEngine *search.Engine
}

type GetCardsInput struct {
	Status          string `json:"status,omitempty"           jsonschema:"Filter cards by column status ID (e.g. col-todo, col-in-progress, col-done)"`
	Tag             string `json:"tag,omitempty"              jsonschema:"Filter cards by tag"`
	ParentID        string `json:"parent_id,omitempty"        jsonschema:"Filter cards by parent card ID"`
	IncludeSubcards bool   `json:"include_subcards,omitempty" jsonschema:"Whether to include subcards when parent_id is empty (default false)"`
	Limit           int    `json:"limit,omitempty"            jsonschema:"Maximum number of cards to return"`
}

type CreateCardInput struct {
	Title       string   `json:"title"                 jsonschema:"Card title"`
	Description string   `json:"description,omitempty" jsonschema:"Card markdown description"`
	Status      string   `json:"status,omitempty"      jsonschema:"Status column ID (required for root cards; optional for subcards, empty by default)"`
	ParentID    string   `json:"parent_id,omitempty"   jsonschema:"Optional parent card ID to create as a subcard"`
	Tags        []string `json:"tags,omitempty"        jsonschema:"Tags list"`
}

type UpdateCardStatusInput struct {
	CardID     string `json:"card_id"               jsonschema:"Card ID to update"`
	NewStatus  string `json:"new_status"            jsonschema:"New status column ID"`
	TargetRank string `json:"target_rank,omitempty" jsonschema:"Optional target LexoRank string"`
}

type UpdateCardInput struct {
	CardID       string                   `json:"card_id"                 jsonschema:"Card ID to update"`
	ParentID     *string                  `json:"parent_id,omitempty"     jsonschema:"Optional new parent card ID"`
	Title        string                   `json:"title,omitempty"         jsonschema:"Optional new title"`
	Description  string                   `json:"description,omitempty"   jsonschema:"Optional new markdown content/description"`
	Status       string                   `json:"status,omitempty"        jsonschema:"Optional new status column ID"`
	Tags         []string                 `json:"tags,omitempty"          jsonschema:"Optional new list of tags"`
	TargetRank   string                   `json:"target_rank,omitempty"   jsonschema:"Optional new LexoRank string"`
	CustomFields []model.CustomFieldValue `json:"custom_fields,omitempty" jsonschema:"Optional custom field values"`
}

type SearchCardsInput struct {
	Query string `json:"query" jsonschema:"Search query keyword"`
}

type GetCardsOutput struct {
	Cards []*model.Card `json:"cards" jsonschema:"List of cards"`
}

type SearchCardsOutput struct {
	Cards []*model.Card `json:"cards" jsonschema:"List of cards matching query"`
}

func NewMCPServer(store *markdown.Store, searchEngine *search.Engine) (*Server, error) {
	impl := &mcp.Implementation{
		Name:    "LocalKanban MCP Server",
		Version: "1.0.0",
	}

	mcpSrv := mcp.NewServer(impl, nil)
	s := &Server{
		mcpServer:    mcpSrv,
		store:        store,
		searchEngine: searchEngine,
	}

	s.registerTools()
	return s, nil
}

func (s *Server) registerTools() {
	// 1. get_cards
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_cards",
		Description: "Get list of cards from active (non-archived) columns with optional filtering by status and tag.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, input GetCardsInput) (*mcp.CallToolResult, *GetCardsOutput, error) {
		activeIDs, err := s.store.GetActiveColumnIDs()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to fetch active columns: %w", err)
		}

		activeMap := make(map[string]bool, len(activeIDs))
		for _, id := range activeIDs {
			activeMap[id] = true
		}

		var cards []*model.Card
		if input.ParentID != "" {
			cards, err = s.store.GetSubcardsByParentID(input.ParentID)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to fetch subcards: %w", err)
			}
		} else if input.Status != "" {
			if activeMap[input.Status] {
				cards, err = s.store.GetActiveCardsByColumnID(input.Status)
				if err != nil {
					return nil, nil, fmt.Errorf("failed to fetch cards: %w", err)
				}
			}
		} else {
			cards, err = s.store.GetActiveCards()
			if err != nil {
				return nil, nil, fmt.Errorf("failed to fetch cards: %w", err)
			}
			if input.IncludeSubcards {
				seen := make(map[string]bool, len(cards))
				for _, t := range cards {
					seen[t.ID] = true
				}
				activeParents := cards
				for _, t := range activeParents {
					if subs, subErr := s.store.GetSubcardsByParentID(t.ID); subErr == nil {
						for _, sub := range subs {
							if !seen[sub.ID] {
								cards = append(cards, sub)
								seen[sub.ID] = true
							}
						}
					}
				}
			}
		}

		filtered := make([]*model.Card, 0, len(cards))
		for _, t := range cards {
			if input.ParentID == "" && !input.IncludeSubcards && t.ParentID != "" {
				continue
			}
			if input.Tag != "" {
				hasTag := false
				for _, tag := range t.Tags {
					if strings.EqualFold(tag, input.Tag) {
						hasTag = true
						break
					}
				}
				if !hasTag {
					continue
				}
			}
			filtered = append(filtered, t)
		}

		if input.Limit > 0 && len(filtered) > input.Limit {
			filtered = filtered[:input.Limit]
		}

		return nil, &GetCardsOutput{Cards: filtered}, nil
	})

	// 2. create_card
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "create_card",
		Description: "Create a new kanban card markdown file.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, input CreateCardInput) (*mcp.CallToolResult, *model.Card, error) {
		if strings.TrimSpace(input.Title) == "" {
			return nil, nil, fmt.Errorf("card title cannot be empty")
		}

		if input.ParentID != "" {
			if err := s.store.ValidateParentID("", input.ParentID); err != nil {
				return nil, nil, fmt.Errorf("invalid parent_id: %w", err)
			}
		}

		status := strings.TrimSpace(input.Status)
		if input.ParentID == "" && status == "" {
			return nil, nil, fmt.Errorf("status is required for root cards")
		}

		var newRank string
		if input.ParentID != "" && status == "" {
			if subcards, err := s.store.GetSubcardsByParentID(
				input.ParentID,
			); err == nil && len(subcards) > 0 {
				newRank = lexorank.Between(subcards[len(subcards)-1].Rank, "")
			} else {
				newRank = lexorank.Between("", "")
			}
		} else {
			colCards, _ := s.store.GetColumnCards(status)
			if len(colCards) == 0 {
				newRank = lexorank.Between("", "")
			} else {
				lastRank := colCards[len(colCards)-1].Rank
				newRank = lexorank.Between(lastRank, "")
			}
		}

		newCard := &model.Card{
			ParentID: input.ParentID,
			Title:    strings.TrimSpace(input.Title),
			ColumnID: status,
			Rank:     newRank,
			Tags:     input.Tags,
			Content:  input.Description,
		}

		if err := s.store.SaveCard(newCard); err != nil {
			return nil, nil, fmt.Errorf("failed to save card: %w", err)
		}

		if input.ParentID != "" {
			_ = s.store.SyncParentSubcardLinks(newCard.ID, "", input.ParentID, false)
		}

		return nil, newCard, nil
	})

	// 3. update_card_status
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_card_status",
		Description: "Update the status column and optional rank of a kanban card.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, input UpdateCardStatusInput) (*mcp.CallToolResult, *model.Card, error) {
		if input.CardID == "" {
			return nil, nil, fmt.Errorf("card_id is required")
		}
		if input.NewStatus == "" {
			return nil, nil, fmt.Errorf("new_status is required")
		}

		card, err := s.store.GetCardByID(input.CardID)
		if err != nil {
			return nil, nil, fmt.Errorf("card not found: %w", err)
		}

		columnChanged := card.ColumnID != input.NewStatus
		card.ColumnID = input.NewStatus
		if input.TargetRank != "" {
			card.Rank = input.TargetRank
		} else if columnChanged {
			colCards, _ := s.store.GetColumnCards(input.NewStatus)
			if len(colCards) == 0 {
				card.Rank = lexorank.Between("", "")
			} else {
				card.Rank = lexorank.Between(colCards[len(colCards)-1].Rank, "")
			}
		}

		if err := s.store.SaveCard(card); err != nil {
			return nil, nil, fmt.Errorf("failed to update card: %w", err)
		}

		return nil, card, nil
	})

	// 4. search_cards_fts
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "search_cards_fts",
		Description: "Search cards in active (non-archived) columns by title, content, tags, and custom fields using SQLite FTS5 full-text search.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, input SearchCardsInput) (*mcp.CallToolResult, *SearchCardsOutput, error) {
		if strings.TrimSpace(input.Query) == "" {
			return nil, nil, fmt.Errorf("query is required")
		}

		cardIDs, err := s.searchEngine.Search(input.Query)
		if err != nil {
			return nil, nil, fmt.Errorf("search failed: %w", err)
		}

		activeCards, err := s.store.GetActiveCards()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to load cards: %w", err)
		}

		cardMap := make(map[string]*model.Card, len(activeCards))
		for _, t := range activeCards {
			cardMap[t.ID] = t
		}

		matched := make([]*model.Card, 0)
		for _, id := range cardIDs {
			if t, ok := cardMap[id]; ok {
				matched = append(matched, t)
			} else if t, err := s.store.GetCardByID(id); err == nil && t != nil && t.ParentID != "" {
				if _, parentActive := cardMap[t.ParentID]; parentActive {
					matched = append(matched, t)
				}
			}
		}

		return nil, &SearchCardsOutput{Cards: matched}, nil
	})

	// 5. update_card
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_card",
		Description: "Update card fields such as title, description, status, tags, rank, or custom fields.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, input UpdateCardInput) (*mcp.CallToolResult, *model.Card, error) {
		if strings.TrimSpace(input.CardID) == "" {
			return nil, nil, fmt.Errorf("card_id is required")
		}

		card, err := s.store.GetCardByID(input.CardID)
		if err != nil {
			return nil, nil, fmt.Errorf("card not found: %w", err)
		}

		var oldParentID, newParentID string
		parentChanged := false
		if input.ParentID != nil {
			if err := s.store.ValidateParentID(card.ID, *input.ParentID); err != nil {
				return nil, nil, fmt.Errorf("invalid parent_id: %w", err)
			}
			oldParentID = card.ParentID
			newParentID = *input.ParentID
			if oldParentID != newParentID {
				parentChanged = true
				card.ParentID = newParentID
			}
		}
		if strings.TrimSpace(input.Title) != "" {
			card.Title = strings.TrimSpace(input.Title)
		}
		if input.Description != "" {
			card.Content = input.Description
		}
		if input.Status != "" {
			card.ColumnID = input.Status
		}
		if input.Tags != nil {
			card.Tags = input.Tags
		}
		if input.TargetRank != "" {
			card.Rank = input.TargetRank
		}
		if input.CustomFields != nil {
			card.CustomFields = input.CustomFields
		}

		if err := s.store.SaveCard(card); err != nil {
			return nil, nil, fmt.Errorf("failed to update card: %w", err)
		}

		if parentChanged {
			_ = s.store.SyncParentSubcardLinks(card.ID, oldParentID, newParentID, card.Completed)
		}

		return nil, card, nil
	})
}

func (s *Server) RunStdio(ctx context.Context) error {
	transport := &mcp.StdioTransport{}
	return s.mcpServer.Run(ctx, transport)
}

func (s *Server) NewSSEHandler() http.Handler {
	return mcp.NewSSEHandler(func(req *http.Request) *mcp.Server {
		return s.mcpServer
	}, &mcp.SSEOptions{
		DisableLocalhostProtection: true,
	})
}

func (s *Server) MCPServer() *mcp.Server {
	return s.mcpServer
}
