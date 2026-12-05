package markdown

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/murosan/local-kanban/pkg/cache"
	"github.com/murosan/local-kanban/pkg/lexorank"
	"github.com/murosan/local-kanban/pkg/model"

	"gopkg.in/yaml.v3"
)

type Store struct {
	dir   string
	cache *cache.SQLiteCache
	mu    sync.RWMutex
}

func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create cards directory: %w", err)
	}
	return &Store{dir: dir}, nil
}

func (s *Store) SetCache(c *cache.SQLiteCache) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache = c
}

func (s *Store) SyncCache() error {
	s.mu.RLock()
	c := s.cache
	s.mu.RUnlock()

	if c == nil {
		return nil
	}

	cards, err := s.GetAllCards()
	if err != nil {
		return err
	}
	return c.SyncAll(cards)
}

// GetBoardConfig reads .kanban_config.json or returns default columns.
// If the config file is from a previous version, it automatically migrates the config and saves it back to disk.
func (s *Store) GetBoardConfig() (*model.BoardConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, needsMigration, err := s.readBoardConfigUnlocked()
	if err != nil {
		return nil, err
	}
	if needsMigration {
		if saveErr := s.saveBoardConfigLocked(cfg); saveErr != nil {
			_ = saveErr
		}
	}
	return cfg, nil
}

func (s *Store) readBoardConfigUnlocked() (*model.BoardConfig, bool, error) {
	configPath := filepath.Clean(filepath.Join(s.dir, ".kanban_config.json"))
	data, err := os.ReadFile(
		configPath,
	) // #nosec G304 -- configPath is restricted to store directory
	if err != nil {
		if os.IsNotExist(err) {
			return &model.BoardConfig{
				Version: model.CurrentBoardConfigVersion,
				Columns: []model.Column{
					{ID: "col-todo", Name: "Todo", Visible: true, Color: "#3b82f6", Order: 1},
					{
						ID:      "col-in-progress",
						Name:    "In Progress",
						Visible: true,
						Color:   "#f59e0b",
						Order:   2,
					},
					{ID: "col-review", Name: "Review", Visible: true, Color: "#8b5cf6", Order: 3},
					{ID: "col-done", Name: "Done", Visible: true, Color: "#10b981", Order: 4},
				},
				Language: "ja",
			}, false, nil
		}
		return nil, false, err
	}

	type legacyColumn struct {
		ID         string                `json:"id"`
		Name       string                `json:"name"`
		Title      string                `json:"title"`
		Visible    bool                  `json:"visible"`
		Archived   bool                  `json:"archived,omitempty"`
		ArchivedAt *time.Time            `json:"archived_at,omitempty"`
		Color      string                `json:"color,omitempty"`
		Order      int                   `json:"order,omitempty"`
		Settings   *model.ColumnSettings `json:"settings,omitempty"`
	}

	type legacyBoardConfig struct {
		Version      int                    `json:"version"`
		Columns      []legacyColumn         `json:"columns"`
		Lanes        []model.BoardLane      `json:"lanes,omitempty"`
		CustomFields []model.CustomFieldDef `json:"custom_fields,omitempty"`
		Theme        *model.ThemeConfig     `json:"theme,omitempty"`
		Language     string                 `json:"language,omitempty"`
	}

	var legCfg legacyBoardConfig
	if err := json.Unmarshal(data, &legCfg); err != nil {
		return nil, false, fmt.Errorf("failed to parse board config: %w", err)
	}

	needsMigration := legCfg.Version < model.CurrentBoardConfigVersion

	columns := make([]model.Column, 0, len(legCfg.Columns))
	for _, col := range legCfg.Columns {
		name := col.Name
		if name == "" && col.Title != "" {
			name = col.Title
			needsMigration = true
		}
		columns = append(columns, model.Column{
			ID:         col.ID,
			Name:       name,
			Visible:    col.Visible,
			Archived:   col.Archived,
			ArchivedAt: col.ArchivedAt,
			Color:      col.Color,
			Order:      col.Order,
			Settings:   col.Settings,
		})
	}

	var normalizedLanes []model.BoardLane
	if len(legCfg.Lanes) > 0 {
		normalizedLanes = model.NormalizeBoardLanes(columns, legCfg.Lanes)
	}

	cfg := &model.BoardConfig{
		Version:      model.CurrentBoardConfigVersion,
		Columns:      columns,
		Lanes:        normalizedLanes,
		CustomFields: legCfg.CustomFields,
		Theme:        legCfg.Theme,
		Language:     legCfg.Language,
	}

	if cfg.CustomFields == nil {
		cfg.CustomFields = []model.CustomFieldDef{}
	}
	if cfg.Language == "" {
		cfg.Language = "ja"
	}

	return cfg, needsMigration, nil
}

func (s *Store) saveBoardConfigLocked(cfg *model.BoardConfig) error {
	cfg.Version = model.CurrentBoardConfigVersion
	if len(cfg.Lanes) > 0 {
		cfg.Lanes = model.NormalizeBoardLanes(cfg.Columns, cfg.Lanes)
	}
	configPath := filepath.Join(s.dir, ".kanban_config.json")
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal board config: %w", err)
	}

	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		return fmt.Errorf("failed to write board config: %w", err)
	}

	return nil
}

// SaveBoardConfig writes BoardConfig to .kanban_config.json.
func (s *Store) SaveBoardConfig(cfg *model.BoardConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveBoardConfigLocked(cfg)
}

func (s *Store) getFilteredColumnIDsUnlocked(
	includeHidden bool,
	includeArchived bool,
) ([]string, error) {
	cfg, _, err := s.readBoardConfigUnlocked()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(cfg.Columns))
	for _, col := range cfg.Columns {
		if !includeArchived && col.Archived {
			continue
		}
		if !includeHidden && !col.Visible {
			continue
		}
		ids = append(ids, col.ID)
	}
	return ids, nil
}

func (s *Store) getVisibleColumnIDsUnlocked() ([]string, error) {
	return s.getFilteredColumnIDsUnlocked(false, false)
}

func (s *Store) getActiveColumnIDsUnlocked() ([]string, error) {
	return s.getFilteredColumnIDsUnlocked(true, false)
}

// GetVisibleColumnIDs returns column IDs that are active (not archived) and visible on the board.
func (s *Store) GetVisibleColumnIDs() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getVisibleColumnIDsUnlocked()
}

// GetActiveColumnIDs returns column IDs that are active (not archived), regardless of board visibility.
func (s *Store) GetActiveColumnIDs() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getActiveColumnIDsUnlocked()
}

func sortCardsByRank(cards []*model.Card) {
	sort.Slice(cards, func(i, j int) bool {
		if cards[i].Rank == cards[j].Rank {
			return cards[i].ID < cards[j].ID
		}
		return cards[i].Rank < cards[j].Rank
	})
}

func (s *Store) readCardsFromDirUnlocked(filter func(*model.Card) bool) ([]*model.Card, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	cards := make([]*model.Card, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(s.dir, entry.Name())
		card, err := s.readCardFile(path)
		if err != nil {
			// Skip corrupted or invalid non-card md files safely
			continue
		}
		if filter == nil || filter(card) {
			cards = append(cards, card)
		}
	}

	sortCardsByRank(cards)
	return cards, nil
}

func (s *Store) getCardsByAllowedColumnIDsUnlocked(
	columnIDs []string,
	allowedIDs []string,
) ([]*model.Card, error) {
	if len(columnIDs) == 0 || len(allowedIDs) == 0 {
		return []*model.Card{}, nil
	}

	allowedMap := make(map[string]bool, len(allowedIDs))
	for _, id := range allowedIDs {
		allowedMap[id] = true
	}

	targetIDs := make([]string, 0, len(columnIDs))
	for _, id := range columnIDs {
		if allowedMap[id] {
			targetIDs = append(targetIDs, id)
		}
	}

	if len(targetIDs) == 0 {
		return []*model.Card{}, nil
	}

	colMap := make(map[string]bool, len(targetIDs))
	for _, id := range targetIDs {
		colMap[id] = true
	}

	if s.cache != nil {
		cachedCards, err := s.cache.GetCardsByColumnIDs(targetIDs)
		if err == nil && len(cachedCards) > 0 {
			cards := make([]*model.Card, 0, len(cachedCards))
			for _, card := range cachedCards {
				if colMap[card.ColumnID] {
					cards = append(cards, card)
				}
			}
			sortCardsByRank(cards)
			return cards, nil
		}
	}

	// Fallback when cache is disabled or empty
	return s.readCardsFromDirUnlocked(func(card *model.Card) bool {
		return colMap[card.ColumnID]
	})
}

func (s *Store) getCardsByColumnIDsUnlocked(columnIDs []string) ([]*model.Card, error) {
	visibleIDs, err := s.getVisibleColumnIDsUnlocked()
	if err != nil {
		return nil, err
	}
	return s.getCardsByAllowedColumnIDsUnlocked(columnIDs, visibleIDs)
}

// GetColumnCards returns all cards belonging to a column ID regardless of column visibility,
// sorted by rank ascending. Intended for internal rank calculation and column rebalancing.
func (s *Store) GetColumnCards(columnID string) ([]*model.Card, error) {
	if columnID == "" {
		return []*model.Card{}, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.cache != nil {
		cachedCards, err := s.cache.GetCardsByColumnIDs([]string{columnID})
		if err == nil && len(cachedCards) > 0 {
			sortCardsByRank(cachedCards)
			return cachedCards, nil
		}
	}

	return s.readCardsFromDirUnlocked(func(card *model.Card) bool {
		return card.ColumnID == columnID
	})
}

// GetCardsByColumnIDs reads and parses card markdown files matching the specified column IDs.
// It leverages SQLite cache index when available and excludes non-visible, archived, and deleted column cards.
func (s *Store) GetCardsByColumnIDs(columnIDs []string) ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getCardsByColumnIDsUnlocked(columnIDs)
}

// GetVisibleCards returns cards belonging to board-visible, active (non-archived), and non-deleted columns.
func (s *Store) GetVisibleCards() ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	colIDs, err := s.getVisibleColumnIDsUnlocked()
	if err != nil {
		return nil, err
	}
	return s.getCardsByAllowedColumnIDsUnlocked(colIDs, colIDs)
}

// GetActiveCards returns cards belonging to all active (non-archived) columns, including temporarily hidden columns.
func (s *Store) GetActiveCards() ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	colIDs, err := s.getActiveColumnIDsUnlocked()
	if err != nil {
		return nil, err
	}
	return s.getCardsByAllowedColumnIDsUnlocked(colIDs, colIDs)
}

// GetActiveCardsByColumnID returns cards belonging to a single active (non-archived) column ID.
func (s *Store) GetActiveCardsByColumnID(columnID string) ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	activeIDs, err := s.getActiveColumnIDsUnlocked()
	if err != nil {
		return nil, err
	}
	return s.getCardsByAllowedColumnIDsUnlocked([]string{columnID}, activeIDs)
}

// GetCardsByColumnFilter returns cards belonging to columns matching the visibility/archive filter.
func (s *Store) GetCardsByColumnFilter(
	includeHidden bool,
	includeArchived bool,
) ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	colIDs, err := s.getFilteredColumnIDsUnlocked(includeHidden, includeArchived)
	if err != nil {
		return nil, err
	}
	return s.getCardsByAllowedColumnIDsUnlocked(colIDs, colIDs)
}

// GetCardsByColumnID returns cards belonging to a single board-visible, active column ID.
func (s *Store) GetCardsByColumnID(columnID string) ([]*model.Card, error) {
	return s.GetCardsByColumnIDs([]string{columnID})
}

// GetAllCards reads all .md files in the store directory and parses them into Card structs.
func (s *Store) GetAllCards() ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getAllCardsUnlocked()
}

func (s *Store) getAllCardsUnlocked() ([]*model.Card, error) {
	return s.readCardsFromDirUnlocked(nil)
}

// GetSubcardsByParentID returns all subcards belonging to the given parent card ID.
func (s *Store) GetSubcardsByParentID(parentID string) ([]*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getSubcardsByParentIDUnlocked(parentID)
}

func (s *Store) getSubcardsByParentIDUnlocked(parentID string) ([]*model.Card, error) {
	parentCard, err := s.getCardMetaByIDUnlocked(parentID)
	if err != nil {
		return nil, err
	}

	var subcards []*model.Card
	seenIDs := make(map[string]bool)

	// 1. If parent card has Subcards defined (SSOT), retrieve each subcard directly
	if len(parentCard.Subcards) > 0 {
		for _, ref := range parentCard.Subcards {
			sub, err := s.getCardMetaByIDUnlocked(ref.ID)
			if err == nil && sub != nil {
				subCopy := *sub
				subCopy.Completed = ref.Completed
				subcards = append(subcards, &subCopy)
				seenIDs[ref.ID] = true
			}
		}
	}

	// 2. Also retrieve any subcards that have t.ParentID == parentID but were not in parentCard.Subcards
	if s.cache != nil {
		cached, err := s.cache.GetSubcardsByParentID(parentID)
		if err == nil {
			for _, t := range cached {
				if !seenIDs[t.ID] {
					subcards = append(subcards, t)
					seenIDs[t.ID] = true
				}
			}
		}
	} else {
		allCards, err := s.getAllCardsUnlocked()
		if err == nil {
			for _, t := range allCards {
				if t.ParentID == parentID && !seenIDs[t.ID] {
					subcards = append(subcards, t)
					seenIDs[t.ID] = true
				}
			}
		}
	}

	return subcards, nil
}

// ValidateParentID verifies that setting parentID on cardID is valid.
// It checks parent existence, prevents self-parenting, prevents cycles, and ensures 1-level hierarchy.
func (s *Store) ValidateParentID(cardID string, parentID string) error {
	if parentID == "" {
		return nil
	}
	if cardID != "" && parentID == cardID {
		return fmt.Errorf("card cannot be its own parent")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	parentCard, err := s.getCardMetaByIDUnlocked(parentID)
	if err != nil || parentCard == nil {
		return fmt.Errorf("parent card with ID %q not found", parentID)
	}

	if parentCard.ParentID != "" {
		return fmt.Errorf(
			"parent card is already a subcard of another card (multi-level nesting is not supported)",
		)
	}

	if cardID != "" {
		card, err := s.getCardMetaByIDUnlocked(cardID)
		if err == nil && card != nil && len(card.Subcards) > 0 {
			return fmt.Errorf("card already has subcards and cannot become a subcard")
		}
		subs, err := s.getSubcardsByParentIDUnlocked(cardID)
		if err == nil && len(subs) > 0 {
			return fmt.Errorf("card already has subcards and cannot become a subcard")
		}

		// Detect cycles by traversing ancestors
		currID := parentID
		visited := make(map[string]bool)
		for currID != "" {
			if currID == cardID {
				return fmt.Errorf("circular parent-child relationship detected")
			}
			if visited[currID] {
				break
			}
			visited[currID] = true

			p, err := s.getCardMetaByIDUnlocked(currID)
			if err != nil || p == nil {
				break
			}
			currID = p.ParentID
		}
	}

	return nil
}

// GetCardByID finds a card by its ID.
func (s *Store) GetCardByID(id string) (*model.Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getCardByIDUnlocked(id)
}

// GetAllTags returns all unique tags sorted by last_used_at DESC (if cached) or alphabetically across all cards.
func (s *Store) GetAllTags() ([]string, error) {
	s.mu.RLock()
	c := s.cache
	s.mu.RUnlock()

	if c != nil {
		cachedTags, err := c.GetAllTags()
		if err == nil {
			return cachedTags, nil
		}
	}

	cards, err := s.GetAllCards()
	if err != nil {
		return nil, err
	}
	tagSet := make(map[string]bool)
	for _, t := range cards {
		for _, tag := range t.Tags {
			trimmed := strings.TrimSpace(tag)
			if trimmed != "" {
				tagSet[trimmed] = true
			}
		}
	}
	tags := make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags, nil
}

// SaveCard writes a Card struct to its corresponding Markdown file.
func (s *Store) SaveCard(card *model.Card) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveCardUnlocked(card)
}

// UpdateCardRanks updates only the Rank field of the specified cards on disk and in cache,
// preserving each card's Markdown body content and UpdatedAt timestamp.
func (s *Store) UpdateCardRanks(ranks map[string]string) error {
	if len(ranks) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for cardID, newRank := range ranks {
		card, err := s.getCardByIDUnlocked(cardID)
		if err != nil || card == nil {
			continue
		}

		if card.Rank == newRank {
			continue
		}
		card.Rank = newRank

		content, err := serializeCard(card)
		if err != nil {
			return fmt.Errorf("failed to serialize card %s: %w", cardID, err)
		}
		if err := os.WriteFile(card.FilePath, []byte(content), 0o644); err != nil {
			return fmt.Errorf("failed to write card file %s: %w", card.FilePath, err)
		}
		if s.cache != nil {
			_ = s.cache.UpsertCard(card)
		}
	}

	return nil
}

// RebalanceAllRanks reassigns clean, evenly spaced LexoRanks to all cards per column
// while preserving each column's current order, Markdown body content, and UpdatedAt.
func (s *Store) RebalanceAllRanks() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cards, err := s.getAllCardsUnlocked()
	if err != nil {
		return err
	}

	byColumn := make(map[string][]*model.Card)
	columnOrder := make([]string, 0)
	for _, card := range cards {
		if _, exists := byColumn[card.ColumnID]; !exists {
			columnOrder = append(columnOrder, card.ColumnID)
		}
		byColumn[card.ColumnID] = append(byColumn[card.ColumnID], card)
	}

	for _, colID := range columnOrder {
		colCards := byColumn[colID]
		newRanks := lexorank.GenerateRanks(len(colCards))
		for i, card := range colCards {
			if card.Rank == newRanks[i] {
				continue
			}
			card.Rank = newRanks[i]

			content, err := serializeCard(card)
			if err != nil {
				return fmt.Errorf("failed to serialize card %s: %w", card.ID, err)
			}
			if err := os.WriteFile(card.FilePath, []byte(content), 0o644); err != nil {
				return fmt.Errorf("failed to write card file %s: %w", card.FilePath, err)
			}
		}
	}

	if s.cache != nil {
		return s.cache.SyncAll(cards)
	}
	return nil
}

func (s *Store) saveCardUnlocked(card *model.Card) error {
	now := time.Now().UTC()
	if card.Version < model.CurrentCardVersion {
		card.Version = model.CurrentCardVersion
	}
	if card.CreatedAt.IsZero() {
		card.CreatedAt = now
	}
	card.UpdatedAt = now
	card.Summary = model.GenerateSummary(card.Content)

	if card.ID == "" {
		card.ID = generateUUID()
	}

	for i := range card.CustomFields {
		if card.CustomFields[i].ID == "" {
			card.CustomFields[i].ID = generateUUID()
		}
	}

	filename := card.FilePath
	if filename == "" {
		// YYYYMMDD_HHMMSS_[id_short].md
		idShort := card.ID
		if len(idShort) > 8 {
			idShort = idShort[:8]
		}
		filename = filepath.Join(
			s.dir,
			fmt.Sprintf("%s_%s.md", now.Format("20060102_150405"), idShort),
		)
		card.FilePath = filename
	}

	content, err := serializeCard(card)
	if err != nil {
		return fmt.Errorf("failed to serialize card: %w", err)
	}

	if err := os.WriteFile(filename, []byte(content), 0o644); err != nil {
		return fmt.Errorf("failed to write card file: %w", err)
	}

	if s.cache != nil {
		_ = s.cache.UpsertCard(card)
	}

	return nil
}

// SyncParentSubcardLinks removes cardID from oldParentID's Subcards (if changed)
// and appends cardID to newParentID's Subcards (if non-empty and not already present).
func (s *Store) SyncParentSubcardLinks(
	cardID string,
	oldParentID string,
	newParentID string,
	completed bool,
) error {
	if oldParentID == newParentID {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if oldParentID != "" {
		if oldParent, err := s.getCardByIDUnlocked(oldParentID); err == nil && oldParent != nil {
			var newSubs []model.SubcardRef
			modified := false
			for _, ref := range oldParent.Subcards {
				if ref.ID == cardID {
					modified = true
				} else {
					newSubs = append(newSubs, ref)
				}
			}
			if modified {
				oldParent.Subcards = newSubs
				if err := s.saveCardUnlocked(oldParent); err != nil {
					return err
				}
			}
		}
	}

	if newParentID != "" {
		if newParent, err := s.getCardByIDUnlocked(newParentID); err == nil && newParent != nil {
			alreadyExists := false
			for _, ref := range newParent.Subcards {
				if ref.ID == cardID {
					alreadyExists = true
					break
				}
			}
			if !alreadyExists {
				newParent.Subcards = append(newParent.Subcards, model.SubcardRef{
					ID:        cardID,
					Completed: completed,
				})
				if err := s.saveCardUnlocked(newParent); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// InsertSubcardLinkAfter inserts newSubcardID into parentID's Subcards slice immediately after
// afterSubcardID (or appends it if afterSubcardID is not present).
func (s *Store) InsertSubcardLinkAfter(
	parentID string,
	afterSubcardID string,
	newSubcardID string,
	completed bool,
) error {
	if parentID == "" || newSubcardID == "" {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	parent, err := s.getCardByIDUnlocked(parentID)
	if err != nil || parent == nil {
		return err
	}

	for _, ref := range parent.Subcards {
		if ref.ID == newSubcardID {
			return nil
		}
	}

	newRef := model.SubcardRef{
		ID:        newSubcardID,
		Completed: completed,
	}

	inserted := false
	updated := make([]model.SubcardRef, 0, len(parent.Subcards)+1)
	for _, ref := range parent.Subcards {
		updated = append(updated, ref)
		if !inserted && afterSubcardID != "" && ref.ID == afterSubcardID {
			updated = append(updated, newRef)
			inserted = true
		}
	}
	if !inserted {
		updated = append(updated, newRef)
	}

	parent.Subcards = updated
	return s.saveCardUnlocked(parent)
}

// DeleteCard removes the card file with the given ID and any child subcards.
func (s *Store) DeleteCard(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	card, err := s.getCardByIDUnlocked(id)
	if err != nil {
		return err
	}

	deletedChildIDs := make(map[string]bool)

	// 1. If this card has subcards, delete child subcards directly
	for _, ref := range card.Subcards {
		if child, err := s.getCardMetaByIDUnlocked(ref.ID); err == nil && child != nil {
			_ = os.Remove(child.FilePath)
			if s.cache != nil {
				_ = s.cache.DeleteCard(child.ID)
			}
			deletedChildIDs[child.ID] = true
		}
	}
	// Fallback for any other child cards with parent_id == id
	if s.cache != nil {
		if legacySubs, err := s.cache.GetSubcardsByParentID(id); err == nil {
			for _, sub := range legacySubs {
				if !deletedChildIDs[sub.ID] {
					_ = os.Remove(sub.FilePath)
					_ = s.cache.DeleteCard(sub.ID)
					deletedChildIDs[sub.ID] = true
				}
			}
		}
	} else {
		if allCards, err := s.getAllCardsUnlocked(); err == nil {
			for _, sub := range allCards {
				if sub.ParentID == id && !deletedChildIDs[sub.ID] {
					_ = os.Remove(sub.FilePath)
					deletedChildIDs[sub.ID] = true
				}
			}
		}
	}

	// 2. If this card is a subcard of another parent, remove it from that parent's Subcards
	if card.ParentID != "" {
		if parent, err := s.getCardByIDUnlocked(card.ParentID); err == nil && parent != nil {
			modified := false
			var newSubs []model.SubcardRef
			for _, ref := range parent.Subcards {
				if ref.ID == id {
					modified = true
				} else {
					newSubs = append(newSubs, ref)
				}
			}
			if modified {
				parent.Subcards = newSubs
				_ = s.saveCardUnlocked(parent)
			}
		}
	}

	if err := os.Remove(card.FilePath); err != nil {
		return fmt.Errorf("failed to remove card file: %w", err)
	}

	if s.cache != nil {
		_ = s.cache.DeleteCard(id)
	}

	return nil
}

// getCardMetaByIDUnlocked returns card metadata from SQLite cache when available (without reading
// Markdown body content from disk), falling back to a directory scan when cache is disabled or missed.
func (s *Store) getCardMetaByIDUnlocked(id string) (*model.Card, error) {
	if s.cache != nil {
		card, err := s.cache.GetCardByID(id)
		if err == nil && card != nil {
			return card, nil
		}
	}
	return s.findCardInDirUnlocked(id)
}

// getCardByIDUnlocked returns the full card including Markdown body content from disk.
// When SQLite cache is enabled, it uses the cached FilePath for O(1) file lookup.
func (s *Store) getCardByIDUnlocked(id string) (*model.Card, error) {
	if s.cache != nil {
		cachedCard, err := s.cache.GetCardByID(id)
		if err == nil && cachedCard != nil && cachedCard.FilePath != "" {
			if diskCard, readErr := s.readCardFile(
				cachedCard.FilePath,
			); readErr == nil &&
				diskCard != nil &&
				diskCard.ID == id {
				return diskCard, nil
			}
		}
	}
	return s.findCardInDirUnlocked(id)
}

func (s *Store) findCardInDirUnlocked(id string) (*model.Card, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(s.dir, entry.Name())
		card, err := s.readCardFile(path)
		if err == nil && card.ID == id {
			return card, nil
		}
	}
	return nil, os.ErrNotExist
}

func (s *Store) readCardFile(path string) (*model.Card, error) {
	cleanPath := filepath.Clean(path)
	data, err := os.ReadFile(cleanPath) // #nosec G304 -- cleanPath is restricted to card file path
	if err != nil {
		return nil, err
	}

	card, err := parseCardContent(string(data))
	if err != nil {
		return nil, err
	}
	card.FilePath = path
	return card, nil
}

type legacyCardV1 struct {
	Version      int                               `yaml:"version"`
	ID           string                            `yaml:"id"`
	ParentID     string                            `yaml:"parent_id,omitempty"`
	Title        string                            `yaml:"title"`
	ColumnID     string                            `yaml:"column_id,omitempty"`
	Rank         string                            `yaml:"rank"`
	Tags         []string                          `yaml:"tags,omitempty"`
	CreatedAt    time.Time                         `yaml:"created_at"`
	UpdatedAt    time.Time                         `yaml:"updated_at"`
	CustomFields map[string]model.CustomFieldValue `yaml:"custom_fields,omitempty"`
}

func parseCardContent(raw string) (*model.Card, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return nil, fmt.Errorf("invalid markdown header: missing frontmatter start '---'")
	}

	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
	}

	if endIdx == -1 {
		return nil, fmt.Errorf("invalid markdown header: missing frontmatter end '---'")
	}

	yamlContent := strings.Join(lines[1:endIdx], "\n")
	bodyContent := strings.Join(lines[endIdx+1:], "\n")

	var card model.Card
	err := yaml.Unmarshal([]byte(yamlContent), &card)
	if err != nil {
		// Attempt parsing as legacy v1 (map-based custom fields)
		var legCard legacyCardV1
		if legErr := yaml.Unmarshal(
			[]byte(yamlContent),
			&legCard,
		); legErr == nil &&
			legCard.ID != "" {
			card = model.Card{
				Version:   model.CurrentCardVersion,
				ID:        legCard.ID,
				ParentID:  legCard.ParentID,
				Title:     legCard.Title,
				ColumnID:  legCard.ColumnID,
				Rank:      legCard.Rank,
				Tags:      legCard.Tags,
				CreatedAt: legCard.CreatedAt,
				UpdatedAt: legCard.UpdatedAt,
			}
			for key, cf := range legCard.CustomFields {
				id := cf.ID
				if id == "" {
					id = key
				}
				fieldID := cf.FieldID
				if fieldID == "" {
					fieldID = key
				}
				name := cf.Name
				if name == "" {
					name = key
				}
				cType := cf.Type
				if cType == "" {
					cType = model.FieldTypeText
				}
				card.CustomFields = append(card.CustomFields, model.CustomFieldValue{
					ID:      id,
					FieldID: fieldID,
					Name:    name,
					Type:    cType,
					Value:   cf.Value,
					Options: cf.Options,
					Enabled: cf.Enabled,
				})
			}
		} else {
			return nil, fmt.Errorf("failed to unmarshal yaml frontmatter: %w", err)
		}
	}

	if card.Version < model.CurrentCardVersion {
		card.Version = model.CurrentCardVersion
	}

	card.Content = strings.TrimPrefix(bodyContent, "\n")
	card.Summary = model.GenerateSummary(card.Content)
	return &card, nil
}

func serializeCard(t *model.Card) (string, error) {
	if t.Version < model.CurrentCardVersion {
		t.Version = model.CurrentCardVersion
	}
	frontmatterBytes, err := yaml.Marshal(t)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	buf.WriteString("---\n")
	buf.Write(frontmatterBytes)
	buf.WriteString("---\n\n")
	buf.WriteString(t.Content)

	return buf.String(), nil
}

func generateUUID() string {
	return uuid.New().String()
}
