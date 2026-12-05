package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/murosan/local-kanban/pkg/lexorank"
	"github.com/murosan/local-kanban/pkg/markdown"
	"github.com/murosan/local-kanban/pkg/mcp"
	"github.com/murosan/local-kanban/pkg/model"
	"github.com/murosan/local-kanban/pkg/search"
)

type Server struct {
	store        *markdown.Store
	searchEngine *search.Engine
	mcpServer    *mcp.Server
}

func NewServer(
	store *markdown.Store,
	searchEngine *search.Engine,
	mcpServers ...*mcp.Server,
) *Server {
	var mcpSrv *mcp.Server
	if len(mcpServers) > 0 {
		mcpSrv = mcpServers[0]
	}
	return &Server{
		store:        store,
		searchEngine: searchEngine,
		mcpServer:    mcpSrv,
	}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PUT /api/config", s.handleSaveConfig)
	mux.HandleFunc("POST /api/rebuild", s.handleRebuildCache)
	mux.HandleFunc("GET /api/cards", s.handleGetCards)
	mux.HandleFunc("GET /api/cards/{id}", s.handleGetCard)
	mux.HandleFunc("POST /api/cards", s.handleCreateCard)
	mux.HandleFunc("POST /api/cards/{id}/duplicate", s.handleDuplicateCard)
	mux.HandleFunc("PUT /api/cards/{id}", s.handleUpdateCard)
	mux.HandleFunc("DELETE /api/cards/{id}", s.handleDeleteCard)
	mux.HandleFunc("GET /api/tags", s.handleGetTags)

	if s.mcpServer != nil {
		sseHandler := s.mcpServer.NewSSEHandler()
		mux.Handle("/mcp/sse", sseHandler)
		mux.Handle("/mcp/", sseHandler)
		mux.Handle("/sse", sseHandler)
	}
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetBoardConfig()
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.BoardConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	if err := s.store.SaveBoardConfig(&cfg); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetCards(w http.ResponseWriter, r *http.Request) {
	rawQuery := strings.TrimSpace(r.URL.Query().Get("q"))
	query := strings.ToLower(rawQuery)
	includeHidden := r.URL.Query().Get("include_hidden") == "true"
	includeArchived := r.URL.Query().Get("include_archived") == "true"

	var (
		cards []*model.Card
		err   error
	)
	if !includeHidden && !includeArchived {
		cards, err = s.store.GetVisibleCards()
	} else {
		cards, err = s.store.GetCardsByColumnFilter(includeHidden, includeArchived)
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cards == nil {
		cards = make([]*model.Card, 0)
	}

	cardByID := make(map[string]*model.Card, len(cards))
	childIDs := make(map[string]bool)
	parentsByChildID := make(map[string][]string)
	for _, t := range cards {
		cardByID[t.ID] = t
		for _, ref := range t.Subcards {
			childIDs[ref.ID] = true
			parentsByChildID[ref.ID] = append(parentsByChildID[ref.ID], t.ID)
		}
		if t.ParentID != "" {
			childIDs[t.ID] = true
			parentsByChildID[t.ID] = append(parentsByChildID[t.ID], t.ParentID)
		}
	}

	markMatchedCard := func(matchedRootIDs map[string]bool, cardID string, parentID string) {
		if childIDs[cardID] {
			for _, pid := range parentsByChildID[cardID] {
				if _, exists := cardByID[pid]; exists {
					matchedRootIDs[pid] = true
				}
			}
			return
		}
		if _, exists := cardByID[cardID]; exists {
			matchedRootIDs[cardID] = true
			return
		}
		// Handle subcards with empty/hidden column_id not present in visible cards
		if parentID == "" {
			if sub, err := s.store.GetCardByID(cardID); err == nil && sub != nil {
				parentID = sub.ParentID
			}
		}
		if parentID != "" {
			if _, exists := cardByID[parentID]; exists {
				matchedRootIDs[parentID] = true
			}
		}
	}

	// Filter cards if query exists
	var matchedRootIDs map[string]bool
	if query != "" {
		matchedRootIDs = make(map[string]bool)
		usedSearchEngine := false
		if s.searchEngine != nil && s.searchEngine.Available() && s.store.IsCacheSynced() {
			if matchedIDs, err := s.searchEngine.Search(rawQuery); err == nil {
				usedSearchEngine = true
				for _, id := range matchedIDs {
					markMatchedCard(matchedRootIDs, id, "")
				}
			}
		}
		if !usedSearchEngine {
			// Scan full cards on disk so Markdown body content (omitted from SQLite cards cache)
			// and empty-column subcards are searched accurately.
			if matchedCards, err := s.store.SearchCardsByQuery(rawQuery); err == nil {
				for _, c := range matchedCards {
					markMatchedCard(matchedRootIDs, c.ID, c.ParentID)
				}
			} else {
				for _, t := range cards {
					if model.MatchesCardQuery(t, query) {
						markMatchedCard(matchedRootIDs, t.ID, t.ParentID)
					}
				}
			}
		}
	}

	// Build root cards list with batch-attached subcards (avoids N+1 queries)
	selectedRoots := make([]*model.Card, 0)
	for _, t := range cards {
		if childIDs[t.ID] {
			// Subcards are attached to root cards
			continue
		}
		if matchedRootIDs != nil && !matchedRootIDs[t.ID] {
			continue
		}
		selectedRoots = append(selectedRoots, t)
	}

	subcardsMap := s.store.GetSubcardsByParentIDs(selectedRoots)
	rootCards := make([]*model.Card, 0, len(selectedRoots))
	for _, t := range selectedRoots {
		applySubcardDetails(t, subcardsMap[t.ID])
		rootCards = append(rootCards, toLightweightCard(t))
	}

	respondJSON(w, http.StatusOK, rootCards)
}

func applySubcardDetails(card *model.Card, subs []*model.Card) {
	card.SubcardsCount = len(subs)
	completed := 0
	lightweightSubs := make([]*model.Card, len(subs))
	for i, sub := range subs {
		if sub.Completed {
			completed++
		}
		lightweightSubs[i] = toLightweightCard(sub)
	}
	card.SubcardsCompletedCount = completed
	card.SubcardDetails = lightweightSubs
}

func (s *Server) attachSubcardDetails(card *model.Card) {
	subs, _ := s.store.GetSubcardsByParentID(card.ID)
	applySubcardDetails(card, subs)
}

func (s *Server) handleGetCard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		respondError(w, http.StatusBadRequest, "Card ID required")
		return
	}

	card, err := s.store.GetCardByID(id)
	if err != nil {
		respondError(w, http.StatusNotFound, "Card not found")
		return
	}

	if card.Summary == "" && card.Content != "" {
		card.Summary = model.GenerateSummary(card.Content)
	}

	s.attachSubcardDetails(card)

	respondJSON(w, http.StatusOK, card)
}

func toLightweightCard(t *model.Card) *model.Card {
	summary := t.Summary
	if summary == "" && t.Content != "" {
		summary = model.GenerateSummary(t.Content)
	}
	copyCard := *t
	copyCard.Content = ""
	copyCard.Summary = summary
	return &copyCard
}

type CreateCardPayload struct {
	ParentID     string                   `json:"parent_id,omitempty"`
	Title        string                   `json:"title"`
	ColumnID     string                   `json:"column_id"`
	Tags         []string                 `json:"tags"`
	CustomFields []model.CustomFieldValue `json:"custom_fields,omitempty"`
	Subcards     []model.SubcardRef       `json:"subcards,omitempty"`
	Content      string                   `json:"content"`
	PrevID       string                   `json:"prev_id"`
	NextID       string                   `json:"next_id"`
}

func (s *Server) handleCreateCard(w http.ResponseWriter, r *http.Request) {
	var payload CreateCardPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	if strings.TrimSpace(payload.Title) == "" {
		respondError(w, http.StatusBadRequest, "Title is required")
		return
	}

	if payload.ParentID != "" {
		if err := s.store.ValidateParentID("", payload.ParentID); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	colID := strings.TrimSpace(payload.ColumnID)
	if payload.ParentID == "" && colID == "" {
		respondError(w, http.StatusBadRequest, "column_id is required")
		return
	}

	// Calculate LexoRank
	var rank string
	if payload.ParentID != "" && payload.PrevID == "" && payload.NextID == "" {
		if subcards, err := s.store.GetSubcardsByParentID(
			payload.ParentID,
		); err == nil &&
			len(subcards) > 0 {
			rank = lexorank.Between(subcards[len(subcards)-1].Rank, "")
		} else {
			rank = lexorank.Between("", "")
		}
	} else {
		var err error
		rank, err = s.calculateRank(colID, "", payload.PrevID, payload.NextID)
		if err != nil {
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	card := &model.Card{
		ParentID:     payload.ParentID,
		Title:        strings.TrimSpace(payload.Title),
		ColumnID:     colID,
		Rank:         rank,
		Tags:         payload.Tags,
		CustomFields: payload.CustomFields,
		Subcards:     payload.Subcards,
		Content:      payload.Content,
	}

	if err := s.store.SaveCard(card); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// If parent_id is specified, add this card to parent's Subcards
	if payload.ParentID != "" {
		_ = s.store.SyncParentSubcardLinks(card.ID, "", payload.ParentID, false)
	}

	respondJSON(w, http.StatusCreated, card)
}

type DuplicateCardPayload struct {
	Title           string  `json:"title,omitempty"`
	ColumnID        *string `json:"column_id,omitempty"`
	IncludeSubcards *bool   `json:"include_subcards,omitempty"`
}

func (s *Server) handleDuplicateCard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		respondError(w, http.StatusBadRequest, "Card ID required")
		return
	}

	original, err := s.store.GetCardByID(id)
	if err != nil {
		respondError(w, http.StatusNotFound, "Card not found")
		return
	}

	var payload DuplicateCardPayload
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
			respondError(w, http.StatusBadRequest, "Invalid payload")
			return
		}
	}

	newTitle := strings.TrimSpace(payload.Title)
	if newTitle == "" {
		newTitle = original.Title + " (Copy)"
	}

	targetColumnID := original.ColumnID
	if payload.ColumnID != nil {
		trimmed := strings.TrimSpace(*payload.ColumnID)
		if trimmed != "" || original.ParentID != "" {
			targetColumnID = trimmed
		}
	}

	includeSubcards := true
	if payload.IncludeSubcards != nil {
		includeSubcards = *payload.IncludeSubcards
	}

	var rank string
	originalCompleted := false
	if original.ParentID != "" {
		siblings, _ := s.store.GetSubcardsByParentID(original.ParentID)
		foundIdx := -1
		for i, sib := range siblings {
			if sib.ID == original.ID {
				foundIdx = i
				originalCompleted = sib.Completed
				break
			}
		}
		switch {
		case foundIdx != -1:
			nextRank := ""
			if foundIdx+1 < len(siblings) {
				nextRank = siblings[foundIdx+1].Rank
			}
			rank = lexorank.Between(original.Rank, nextRank)
		case len(siblings) > 0:
			rank = lexorank.Between(siblings[len(siblings)-1].Rank, "")
		default:
			rank = lexorank.InitialRank
		}
	} else {
		prevID := ""
		nextID := ""
		if targetColumnID == original.ColumnID && targetColumnID != "" {
			colCards, _ := s.store.GetColumnCards(targetColumnID)
			for i, colCard := range colCards {
				if colCard.ID == original.ID {
					prevID = original.ID
					if i+1 < len(colCards) {
						nextID = colCards[i+1].ID
					}
					break
				}
			}
		}
		rank, err = s.calculateRank(targetColumnID, "", prevID, nextID)
		if err != nil {
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	duplicated := &model.Card{
		ParentID:     original.ParentID,
		Title:        newTitle,
		ColumnID:     targetColumnID,
		Rank:         rank,
		Tags:         slices.Clone(original.Tags),
		CustomFields: model.CloneCustomFields(original.CustomFields),
		Content:      original.Content,
	}

	if err := s.store.SaveCard(duplicated); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if original.ParentID != "" {
		if err := s.store.InsertSubcardLinkAfter(
			original.ParentID,
			original.ID,
			duplicated.ID,
			originalCompleted,
		); err != nil {
			_ = s.store.DeleteCard(duplicated.ID)
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		duplicated.Completed = originalCompleted
	} else if includeSubcards {
		if origSubcards, subErr := s.store.GetSubcardsByParentID(
			original.ID,
		); subErr == nil && len(origSubcards) > 0 {
			subRanks := lexorank.GenerateRanks(len(origSubcards))
			newSubRefs := make([]model.SubcardRef, 0, len(origSubcards))
			createdSubIDs := make([]string, 0, len(origSubcards))

			cleanup := func() {
				for _, subID := range createdSubIDs {
					_ = s.store.DeleteCard(subID)
				}
				_ = s.store.DeleteCard(duplicated.ID)
			}

			for i, subMeta := range origSubcards {
				fullSub, loadErr := s.store.GetCardByID(subMeta.ID)
				if loadErr != nil || fullSub == nil {
					continue
				}
				dupSub := &model.Card{
					ParentID:     duplicated.ID,
					Title:        fullSub.Title,
					ColumnID:     fullSub.ColumnID,
					Rank:         subRanks[i],
					Tags:         slices.Clone(fullSub.Tags),
					CustomFields: model.CloneCustomFields(fullSub.CustomFields),
					Content:      fullSub.Content,
				}
				if saveErr := s.store.SaveCard(dupSub); saveErr != nil {
					cleanup()
					respondError(w, http.StatusInternalServerError, saveErr.Error())
					return
				}
				createdSubIDs = append(createdSubIDs, dupSub.ID)
				newSubRefs = append(newSubRefs, model.SubcardRef{
					ID:        dupSub.ID,
					Completed: subMeta.Completed,
				})
			}

			if len(newSubRefs) > 0 {
				duplicated.Subcards = newSubRefs
				if saveErr := s.store.SaveCard(duplicated); saveErr != nil {
					cleanup()
					respondError(w, http.StatusInternalServerError, saveErr.Error())
					return
				}
			}
		}
	}

	s.attachSubcardDetails(duplicated)

	respondJSON(w, http.StatusCreated, duplicated)
}

type UpdateCardPayload struct {
	ParentID     *string                  `json:"parent_id,omitempty"`
	Title        *string                  `json:"title"`
	ColumnID     *string                  `json:"column_id"`
	Tags         []string                 `json:"tags"`
	CustomFields []model.CustomFieldValue `json:"custom_fields,omitempty"`
	Subcards     *[]model.SubcardRef      `json:"subcards,omitempty"`
	Content      *string                  `json:"content"`
	Rank         *string                  `json:"rank"`
	PrevID       string                   `json:"prev_id"`
	NextID       string                   `json:"next_id"`
}

func (s *Server) handleUpdateCard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		respondError(w, http.StatusBadRequest, "Card ID required")
		return
	}

	card, err := s.store.GetCardByID(id)
	if err != nil {
		respondError(w, http.StatusNotFound, "Card not found")
		return
	}

	var payload UpdateCardPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	var oldParentID string
	var newParentID string
	parentChanged := false

	if payload.ParentID != nil {
		if err := s.store.ValidateParentID(card.ID, *payload.ParentID); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		oldParentID = card.ParentID
		newParentID = *payload.ParentID
		if oldParentID != newParentID {
			parentChanged = true
			card.ParentID = newParentID
		}
	}
	if payload.Title != nil {
		trimmedTitle := strings.TrimSpace(*payload.Title)
		if trimmedTitle == "" {
			respondError(w, http.StatusBadRequest, "Title cannot be empty")
			return
		}
		card.Title = trimmedTitle
	}
	// Save old column ID before update to correctly detect column change
	oldColumnID := card.ColumnID
	if payload.ColumnID != nil {
		card.ColumnID = strings.TrimSpace(*payload.ColumnID)
	}
	if card.ParentID == "" && card.ColumnID == "" {
		respondError(w, http.StatusBadRequest, "column_id cannot be empty for root cards")
		return
	}
	if payload.Tags != nil {
		card.Tags = payload.Tags
	}
	if payload.CustomFields != nil {
		card.CustomFields = payload.CustomFields
	}
	if payload.Subcards != nil {
		card.Subcards = *payload.Subcards
	}
	if payload.Content != nil {
		card.Content = *payload.Content
	}

	targetColumnID := card.ColumnID
	columnChanged := payload.ColumnID != nil && card.ColumnID != oldColumnID

	// Calculate new Rank if explicit rank, or prev_id / next_id provided, or moved into a non-empty column
	if payload.Rank != nil {
		card.Rank = *payload.Rank
	} else if payload.PrevID != "" || payload.NextID != "" || (columnChanged && targetColumnID != "") {
		newRank, err := s.calculateRank(targetColumnID, card.ID, payload.PrevID, payload.NextID)
		if err != nil {
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		card.Rank = newRank
	}

	if err := s.store.SaveCard(card); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if parentChanged {
		_ = s.store.SyncParentSubcardLinks(card.ID, oldParentID, newParentID, card.Completed)
	}

	s.attachSubcardDetails(card)

	respondJSON(w, http.StatusOK, card)
}

func (s *Server) handleDeleteCard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		respondError(w, http.StatusBadRequest, "Card ID required")
		return
	}

	if err := s.store.DeleteCard(id); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRebuildCache(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RebalanceAllRanks(); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cards, err := s.store.GetAllCards()
	count := 0
	if err == nil {
		count = len(cards)
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"message": "Database rebuilt successfully",
		"count":   count,
	})
}

func (s *Server) handleGetTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.store.GetAllTags()
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tags == nil {
		tags = make([]string, 0)
	}
	respondJSON(w, http.StatusOK, tags)
}

func (s *Server) calculateRank(
	columnID string,
	movingCardID string,
	prevID string,
	nextID string,
) (string, error) {
	var prevRank, nextRank string
	if prevID != "" {
		if prevCard, err := s.store.GetCardByID(prevID); err == nil && prevCard != nil {
			prevRank = prevCard.Rank
		}
	}
	if nextID != "" {
		if nextCard, err := s.store.GetCardByID(nextID); err == nil && nextCard != nil {
			nextRank = nextCard.Rank
		}
	}

	if prevID == "" && nextID == "" && columnID != "" {
		cards, err := s.store.GetColumnCards(columnID)
		if err == nil {
			for _, card := range slices.Backward(cards) {
				if card.ID != movingCardID {
					prevRank = card.Rank
					break
				}
			}
		}
	}

	if rank, ok := lexorank.TryBetween(prevRank, nextRank); ok {
		return rank, nil
	}

	return s.rebalanceColumnAndResolveRank(
		columnID,
		movingCardID,
		prevID,
		nextID,
		prevRank,
		nextRank,
	)
}

func (s *Server) rebalanceColumnAndResolveRank(
	columnID string,
	movingCardID string,
	prevID string,
	nextID string,
	prevRank string,
	nextRank string,
) (string, error) {
	if columnID == "" {
		return lexorank.Between(prevRank, nextRank), nil
	}

	cards, err := s.store.GetColumnCards(columnID)
	if err != nil {
		return lexorank.Between(prevRank, nextRank), nil
	}

	existing := make([]*model.Card, 0, len(cards))
	for _, t := range cards {
		if t.ID != movingCardID {
			existing = append(existing, t)
		}
	}

	prevIdx := -1
	nextIdx := -1
	for i, t := range existing {
		if prevID != "" && t.ID == prevID {
			prevIdx = i
		}
		if nextID != "" && t.ID == nextID {
			nextIdx = i
		}
	}

	insertIdx := len(existing)
	switch {
	case prevIdx != -1:
		insertIdx = prevIdx + 1
	case nextIdx != -1:
		insertIdx = nextIdx
	case prevID == "" && nextID != "":
		insertIdx = 0
	}

	newRanks := lexorank.GenerateRanks(len(existing) + 1)
	updates := make(map[string]string, len(existing))
	for i, t := range existing {
		rankIdx := i
		if i >= insertIdx {
			rankIdx = i + 1
		}
		updates[t.ID] = newRanks[rankIdx]
	}

	if err := s.store.UpdateCardRanks(updates); err != nil {
		return "", err
	}

	return newRanks[insertIdx], nil
}

func respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{"error": message})
}
