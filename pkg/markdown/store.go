package markdown

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/murosan/local-kanban/pkg/cache"
	"github.com/murosan/local-kanban/pkg/lexorank"
	"github.com/murosan/local-kanban/pkg/model"
)

type Store struct {
	dir         string
	cache       *cache.SQLiteCache
	cacheSynced bool
	mu          sync.RWMutex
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
	s.cacheSynced = false
}

// IsCacheSynced reports whether the SQLite cache is attached and synchronized with disk.
func (s *Store) IsCacheSynced() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.canUseCacheUnlocked()
}

func (s *Store) canUseCacheUnlocked() bool {
	return s.cache != nil && s.cacheSynced
}

func (s *Store) upsertCacheUnlocked(card *model.Card) {
	if s.cache != nil {
		if err := s.cache.UpsertCard(card); err != nil {
			s.cacheSynced = false
		}
	}
}

func (s *Store) deleteFromCacheUnlocked(id string) {
	if s.cache != nil {
		if err := s.cache.DeleteCard(id); err != nil {
			s.cacheSynced = false
		}
	}
}

func (s *Store) SyncCache() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		return nil
	}

	cards, err := s.getAllCardsUnlocked()
	if err != nil {
		s.cacheSynced = false
		return err
	}
	if err := s.cache.SyncAll(cards); err != nil {
		s.cacheSynced = false
		return err
	}
	s.cacheSynced = true
	return nil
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

	if s.canUseCacheUnlocked() {
		cachedCards, err := s.cache.GetCardsByColumnIDs(targetIDs)
		if err == nil {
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

	if s.canUseCacheUnlocked() {
		cachedCards, err := s.cache.GetCardsByColumnIDs([]string{columnID})
		if err == nil {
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

// SearchCardsByQuery scans all cards on disk and returns those matching query
// across title, content, summary, tags, and enabled custom fields.
func (s *Store) SearchCardsByQuery(query string) ([]*model.Card, error) {
	lowerQuery := strings.ToLower(strings.TrimSpace(query))
	if lowerQuery == "" {
		return nil, nil
	}
	allCards, err := s.GetAllCards()
	if err != nil {
		return nil, err
	}
	var matched []*model.Card
	for _, card := range allCards {
		if model.MatchesCardQuery(card, lowerQuery) {
			matched = append(matched, card)
		}
	}
	return matched, nil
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
	return s.getSubcardsByParentsUnlocked([]*model.Card{parentCard})[parentID], nil
}

// GetSubcardsByParentIDs batch-resolves subcards for the given parent cards in at most
// two SQLite queries (or a single directory scan when cache is disabled), avoiding N+1 lookups.
func (s *Store) GetSubcardsByParentIDs(parents []*model.Card) map[string][]*model.Card {
	if len(parents) == 0 {
		return map[string][]*model.Card{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getSubcardsByParentsUnlocked(parents)
}

func (s *Store) getSubcardsByParentsUnlocked(parents []*model.Card) map[string][]*model.Card {
	result := make(map[string][]*model.Card, len(parents))
	if len(parents) == 0 {
		return result
	}

	var byID map[string]*model.Card
	var byParent map[string][]*model.Card

	if s.canUseCacheUnlocked() {
		parentIDs := make([]string, 0, len(parents))
		refIDs := make([]string, 0)
		for _, p := range parents {
			if p == nil {
				continue
			}
			parentIDs = append(parentIDs, p.ID)
			for _, ref := range p.Subcards {
				refIDs = append(refIDs, ref.ID)
			}
		}

		if refCards, refErr := s.cache.GetCardsByIDs(refIDs); refErr == nil {
			if subsByParent, subErr := s.cache.GetSubcardsByParentIDs(parentIDs); subErr == nil {
				byID = refCards
				byParent = subsByParent
			}
		}
	}

	if byID == nil {
		allCards, err := s.getAllCardsUnlocked()
		if err != nil {
			return result
		}
		byID = make(map[string]*model.Card, len(allCards))
		byParent = make(map[string][]*model.Card)
		for _, c := range allCards {
			if c == nil {
				continue
			}
			byID[c.ID] = c
			if c.ParentID != "" {
				byParent[c.ParentID] = append(byParent[c.ParentID], c)
			}
		}
	}

	for _, p := range parents {
		if p == nil {
			continue
		}
		result[p.ID] = resolveSubcards(p, byID, byParent)
	}
	return result
}

func resolveSubcards(
	parent *model.Card,
	byID map[string]*model.Card,
	byParent map[string][]*model.Card,
) []*model.Card {
	seen := make(map[string]bool, len(parent.Subcards)+len(byParent[parent.ID]))
	var subs []*model.Card
	for _, ref := range parent.Subcards {
		if seen[ref.ID] {
			continue
		}
		if sub := byID[ref.ID]; sub != nil {
			subCopy := *sub
			subCopy.Completed = ref.Completed
			subs = append(subs, &subCopy)
			seen[ref.ID] = true
		}
	}
	for _, sub := range byParent[parent.ID] {
		if sub != nil && !seen[sub.ID] {
			subs = append(subs, sub)
			seen[sub.ID] = true
		}
	}
	return subs
}

// NextRankForColumn returns a LexoRank placing a new card at the end of columnID.
func (s *Store) NextRankForColumn(columnID string) string {
	colCards, err := s.GetColumnCards(columnID)
	if err != nil || len(colCards) == 0 {
		return lexorank.Between("", "")
	}
	return lexorank.Between(colCards[len(colCards)-1].Rank, "")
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
	defer s.mu.RUnlock()

	if s.canUseCacheUnlocked() {
		cachedTags, err := s.cache.GetAllTags()
		if err == nil {
			return cachedTags, nil
		}
	}

	cards, err := s.getAllCardsUnlocked()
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
		if err := writeFileAtomic(card.FilePath, []byte(content), 0o644); err != nil {
			return fmt.Errorf("failed to write card file %s: %w", card.FilePath, err)
		}
		s.upsertCacheUnlocked(card)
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
			if err := writeFileAtomic(card.FilePath, []byte(content), 0o644); err != nil {
				return fmt.Errorf("failed to write card file %s: %w", card.FilePath, err)
			}
			s.cacheSynced = false
		}
	}

	if s.cache != nil {
		if err := s.cache.SyncAll(cards); err != nil {
			s.cacheSynced = false
			return err
		}
		s.cacheSynced = true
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

	if err := writeFileAtomic(filename, []byte(content), 0o644); err != nil {
		return fmt.Errorf("failed to write card file: %w", err)
	}

	s.upsertCacheUnlocked(card)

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

	// 1. Delete all child subcards (both SSOT Subcards refs and legacy ParentID links)
	for _, child := range s.getSubcardsByParentsUnlocked([]*model.Card{card})[card.ID] {
		if child.ID == id {
			continue
		}
		_ = os.Remove(child.FilePath)
		s.deleteFromCacheUnlocked(child.ID)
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

	s.deleteFromCacheUnlocked(id)

	return nil
}

// getCardMetaByIDUnlocked returns card metadata from SQLite cache when available (without reading
// Markdown body content from disk), falling back to a directory scan when cache is disabled or missed.
func (s *Store) getCardMetaByIDUnlocked(id string) (*model.Card, error) {
	if s.canUseCacheUnlocked() {
		card, err := s.cache.GetCardByID(id)
		if err == nil && card != nil {
			return card, nil
		}
	}
	return s.findCardInDirUnlocked(id)
}

// getCardByIDUnlocked returns the full card including Markdown body content from disk.
// When SQLite cache is synced, it uses the cached FilePath for O(1) file lookup.
func (s *Store) getCardByIDUnlocked(id string) (*model.Card, error) {
	if s.canUseCacheUnlocked() {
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
