package cache

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/murosan/local-kanban/pkg/model"

	_ "modernc.org/sqlite"
)

type SQLiteCache struct {
	db *sql.DB
	mu sync.RWMutex
}

func NewSQLiteCache(dbPath string) (*SQLiteCache, error) {
	if dir := filepath.Dir(dbPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("failed to create db directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite db: %w", err)
	}

	// SQLite handles concurrent writers best with a single connection and busy timeout.
	db.SetMaxOpenConns(1)
	_, _ = db.Exec("PRAGMA busy_timeout=5000;")
	// Enable WAL mode
	_, _ = db.Exec("PRAGMA journal_mode=WAL;")

	cache := &SQLiteCache{db: db}
	if err := cache.initSchema(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize schema: %w", err)
	}

	return cache, nil
}

func (c *SQLiteCache) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

func (c *SQLiteCache) initSchema() error {
	schema := `
	CREATE TABLE IF NOT EXISTS cards (
		id TEXT PRIMARY KEY,
		parent_id TEXT,
		title TEXT NOT NULL,
		column_id TEXT NOT NULL,
		rank TEXT NOT NULL,
		tags TEXT,
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL,
		file_path TEXT UNIQUE NOT NULL,
		custom_fields TEXT,
		summary TEXT,
		subcards TEXT
	);

	CREATE INDEX IF NOT EXISTS idx_cards_column_rank ON cards(column_id, rank);
	CREATE INDEX IF NOT EXISTS idx_cards_updated_at ON cards(updated_at DESC);

	CREATE VIRTUAL TABLE IF NOT EXISTS cards_fts USING fts5(
		id UNINDEXED,
		title,
		content,
		tags,
		custom_fields,
		tokenize = 'trigram'
	);

	CREATE TABLE IF NOT EXISTS tags (
		name TEXT PRIMARY KEY,
		last_used_at DATETIME NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_tags_last_used_at ON tags(last_used_at DESC);
	`
	if _, err := c.db.Exec(schema); err != nil {
		return err
	}
	// Migrate existing tables if summary, parent_id, or subcards column is missing
	_, _ = c.db.Exec("ALTER TABLE cards ADD COLUMN summary TEXT;")
	_, _ = c.db.Exec("ALTER TABLE cards ADD COLUMN parent_id TEXT;")
	_, _ = c.db.Exec("ALTER TABLE cards ADD COLUMN subcards TEXT;")
	_, _ = c.db.Exec("CREATE INDEX IF NOT EXISTS idx_cards_parent_id ON cards(parent_id);")

	if err := c.migrateCardsFTSSchema(); err != nil {
		return err
	}
	return nil
}

func (c *SQLiteCache) migrateCardsFTSSchema() error {
	rows, err := c.db.Query("PRAGMA table_info(cards_fts)")
	if err != nil {
		return fmt.Errorf("failed to inspect cards_fts schema: %w", err)
	}

	hasCustomFields := false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dfltValue sql.NullString
		var pk int
		if scanErr := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); scanErr != nil {
			_ = rows.Close()
			return fmt.Errorf("failed to scan cards_fts column info: %w", scanErr)
		}
		if name == "custom_fields" {
			hasCustomFields = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("error iterating cards_fts column info: %w", err)
	}
	_ = rows.Close()

	if hasCustomFields {
		return nil
	}

	type ftsMigrationRow struct {
		id           string
		title        string
		content      string
		tags         string
		customFields string
	}

	existingRows, err := c.db.Query(`
		SELECT f.id, COALESCE(f.title, ''), COALESCE(f.content, ''), COALESCE(f.tags, ''), COALESCE(t.custom_fields, '')
		FROM cards_fts f
		LEFT JOIN cards t ON f.id = t.id
	`)
	if err != nil {
		return fmt.Errorf("failed to read existing cards_fts rows for migration: %w", err)
	}

	var migrated []ftsMigrationRow
	for existingRows.Next() {
		var row ftsMigrationRow
		var cfJSON string
		if scanErr := existingRows.Scan(
			&row.id,
			&row.title,
			&row.content,
			&row.tags,
			&cfJSON,
		); scanErr != nil {
			_ = existingRows.Close()
			return fmt.Errorf("failed to scan existing cards_fts row: %w", scanErr)
		}
		if cfJSON != "" {
			var cfs []model.CustomFieldValue
			if unmarshalErr := json.Unmarshal([]byte(cfJSON), &cfs); unmarshalErr == nil {
				row.customFields = model.ExtractCustomFieldsSearchText(cfs)
			}
		}
		migrated = append(migrated, row)
	}
	if err := existingRows.Err(); err != nil {
		_ = existingRows.Close()
		return fmt.Errorf("error iterating existing cards_fts rows: %w", err)
	}
	_ = existingRows.Close()

	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin cards_fts migration tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec("DROP TABLE cards_fts;"); err != nil {
		return fmt.Errorf("failed to drop legacy cards_fts table: %w", err)
	}

	createFTSSQL := `
	CREATE VIRTUAL TABLE cards_fts USING fts5(
		id UNINDEXED,
		title,
		content,
		tags,
		custom_fields,
		tokenize = 'trigram'
	);
	`
	if _, err := tx.Exec(createFTSSQL); err != nil {
		return fmt.Errorf("failed to recreate cards_fts table: %w", err)
	}

	insertSQL := "INSERT INTO cards_fts (id, title, content, tags, custom_fields) VALUES (?, ?, ?, ?, ?)"
	for _, row := range migrated {
		if _, err := tx.Exec(
			insertSQL,
			row.id,
			row.title,
			row.content,
			row.tags,
			row.customFields,
		); err != nil {
			return fmt.Errorf("failed to migrate cards_fts row %s: %w", row.id, err)
		}
	}

	return tx.Commit()
}

func (c *SQLiteCache) UpsertCard(card *model.Card) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if card.Summary == "" && card.Content != "" {
		card.Summary = model.GenerateSummary(card.Content)
	}

	tagsJSON, err := json.Marshal(card.Tags)
	if err != nil {
		tagsJSON = []byte("[]")
	}

	customFieldsJSON, err := json.Marshal(card.CustomFields)
	if err != nil {
		customFieldsJSON = []byte("[]")
	}

	subcardsJSON, err := json.Marshal(card.Subcards)
	if err != nil {
		subcardsJSON = []byte("[]")
	}

	// Check previous tags to determine if any tag was removed (avoids full-table prune on every save)
	var prevTagsJSON sql.NullString
	err = tx.QueryRow("SELECT tags FROM cards WHERE id = ?", card.ID).Scan(&prevTagsJSON)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("failed to query previous tags: %w", err)
	}
	tagsRemoved := hasRemovedTags(prevTagsJSON.String, card.Tags)

	upsertSQL := `
	INSERT INTO cards (id, parent_id, title, column_id, rank, tags, created_at, updated_at, file_path, custom_fields, summary, subcards)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		parent_id=excluded.parent_id,
		title=excluded.title,
		column_id=excluded.column_id,
		rank=excluded.rank,
		tags=excluded.tags,
		created_at=excluded.created_at,
		updated_at=excluded.updated_at,
		file_path=excluded.file_path,
		custom_fields=excluded.custom_fields,
		summary=excluded.summary,
		subcards=excluded.subcards;
	`
	_, err = tx.Exec(upsertSQL,
		card.ID,
		card.ParentID,
		card.Title,
		card.ColumnID,
		card.Rank,
		string(tagsJSON),
		card.CreatedAt,
		card.UpdatedAt,
		card.FilePath,
		string(customFieldsJSON),
		card.Summary,
		string(subcardsJSON),
	)
	if err != nil {
		return fmt.Errorf("failed to upsert card into cards table: %w", err)
	}

	// Update FTS5 table
	tagsStr := strings.Join(card.Tags, " ")
	customFieldsText := model.ExtractCustomFieldsSearchText(card.CustomFields)
	_, _ = tx.Exec("DELETE FROM cards_fts WHERE id = ?", card.ID)
	_, err = tx.Exec(
		"INSERT INTO cards_fts (id, title, content, tags, custom_fields) VALUES (?, ?, ?, ?, ?)",
		card.ID,
		card.Title,
		card.Content,
		tagsStr,
		customFieldsText,
	)
	if err != nil {
		return fmt.Errorf("failed to insert into cards_fts: %w", err)
	}

	// Update tags table
	upsertTagSQL := `
	INSERT INTO tags (name, last_used_at)
	VALUES (?, ?)
	ON CONFLICT(name) DO UPDATE SET last_used_at = excluded.last_used_at;
	`
	for _, tag := range card.Tags {
		trimmed := strings.TrimSpace(tag)
		if trimmed != "" {
			_, err = tx.Exec(upsertTagSQL, trimmed, card.UpdatedAt)
			if err != nil {
				return fmt.Errorf("failed to upsert tag into tags table: %w", err)
			}
		}
	}

	if tagsRemoved {
		if err := pruneUnusedTagsTx(tx); err != nil {
			return fmt.Errorf("failed to prune unused tags: %w", err)
		}
	}

	return tx.Commit()
}

func hasRemovedTags(prevTagsJSON string, nextTags []string) bool {
	if prevTagsJSON == "" || prevTagsJSON == "[]" || prevTagsJSON == "null" {
		return false
	}
	var prevTags []string
	if err := json.Unmarshal([]byte(prevTagsJSON), &prevTags); err != nil {
		return true
	}
	if len(prevTags) == 0 {
		return false
	}
	nextSet := make(map[string]struct{}, len(nextTags))
	for _, tag := range nextTags {
		if trimmed := strings.TrimSpace(tag); trimmed != "" {
			nextSet[trimmed] = struct{}{}
		}
	}
	for _, tag := range prevTags {
		if trimmed := strings.TrimSpace(tag); trimmed != "" {
			if _, exists := nextSet[trimmed]; !exists {
				return true
			}
		}
	}
	return false
}

func (c *SQLiteCache) DeleteCard(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	_, err = tx.Exec("DELETE FROM cards WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to delete from cards: %w", err)
	}

	_, err = tx.Exec("DELETE FROM cards_fts WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to delete from cards_fts: %w", err)
	}

	if err := pruneUnusedTagsTx(tx); err != nil {
		return fmt.Errorf("failed to prune unused tags: %w", err)
	}

	return tx.Commit()
}

func pruneUnusedTagsTx(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT tags FROM cards WHERE tags IS NOT NULL AND tags != ''")
	if err != nil {
		return err
	}

	activeTags := make(map[string]struct{})
	for rows.Next() {
		var tagsJSON sql.NullString
		if scanErr := rows.Scan(&tagsJSON); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		if !tagsJSON.Valid || tagsJSON.String == "" {
			continue
		}
		var cardTags []string
		if unmarshalErr := json.Unmarshal([]byte(tagsJSON.String), &cardTags); unmarshalErr != nil {
			continue
		}
		for _, tag := range cardTags {
			if trimmed := strings.TrimSpace(tag); trimmed != "" {
				activeTags[trimmed] = struct{}{}
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if len(activeTags) == 0 {
		_, err = tx.Exec("DELETE FROM tags")
		return err
	}

	tagRows, err := tx.Query("SELECT name FROM tags")
	if err != nil {
		return err
	}
	var staleTags []string
	for tagRows.Next() {
		var name string
		if scanErr := tagRows.Scan(&name); scanErr != nil {
			_ = tagRows.Close()
			return scanErr
		}
		if _, exists := activeTags[name]; !exists {
			staleTags = append(staleTags, name)
		}
	}
	if err := tagRows.Err(); err != nil {
		_ = tagRows.Close()
		return err
	}
	_ = tagRows.Close()

	for _, stale := range staleTags {
		if _, err := tx.Exec("DELETE FROM tags WHERE name = ?", stale); err != nil {
			return err
		}
	}
	return nil
}

func (c *SQLiteCache) SyncAll(cards []*model.Card) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Clear current cache
	if _, err := tx.Exec("DELETE FROM cards"); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM cards_fts"); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM tags"); err != nil {
		return err
	}

	upsertSQL := `
	INSERT INTO cards (id, parent_id, title, column_id, rank, tags, created_at, updated_at, file_path, custom_fields, summary, subcards)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
	`
	ftsSQL := `INSERT INTO cards_fts (id, title, content, tags, custom_fields) VALUES (?, ?, ?, ?, ?);`
	upsertTagSQL := `
	INSERT INTO tags (name, last_used_at)
	VALUES (?, ?)
	ON CONFLICT(name) DO UPDATE SET last_used_at = excluded.last_used_at;
	`

	tagLastUsed := make(map[string]time.Time)

	for _, card := range cards {
		if card.Summary == "" && card.Content != "" {
			card.Summary = model.GenerateSummary(card.Content)
		}
		tagsJSON, _ := json.Marshal(card.Tags)
		customFieldsJSON, _ := json.Marshal(card.CustomFields)
		subcardsJSON, _ := json.Marshal(card.Subcards)

		_, err := tx.Exec(upsertSQL,
			card.ID,
			card.ParentID,
			card.Title,
			card.ColumnID,
			card.Rank,
			string(tagsJSON),
			card.CreatedAt,
			card.UpdatedAt,
			card.FilePath,
			string(customFieldsJSON),
			card.Summary,
			string(subcardsJSON),
		)
		if err != nil {
			return err
		}

		tagsStr := strings.Join(card.Tags, " ")
		customFieldsText := model.ExtractCustomFieldsSearchText(card.CustomFields)
		_, err = tx.Exec(ftsSQL, card.ID, card.Title, card.Content, tagsStr, customFieldsText)
		if err != nil {
			return err
		}

		for _, tag := range card.Tags {
			trimmed := strings.TrimSpace(tag)
			if trimmed != "" {
				if last, exists := tagLastUsed[trimmed]; !exists || card.UpdatedAt.After(last) {
					tagLastUsed[trimmed] = card.UpdatedAt
				}
			}
		}
	}

	for tag, lastUsed := range tagLastUsed {
		_, err = tx.Exec(upsertTagSQL, tag, lastUsed)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// GetAllTags returns all unique tag names sorted by last_used_at DESC, name ASC.
func (c *SQLiteCache) GetAllTags() ([]string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	rows, err := c.db.Query("SELECT name FROM tags ORDER BY last_used_at DESC, name ASC")
	if err != nil {
		return nil, fmt.Errorf("failed to query tags: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tags []string
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, fmt.Errorf("failed to scan tag: %w", err)
		}
		tags = append(tags, tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error during tags iteration: %w", err)
	}
	return tags, nil
}

func (c *SQLiteCache) SearchFTS(query string) ([]string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		return nil, nil
	}

	// Try double-quoted substring query for trigram index first
	escaped := fmt.Sprintf(`"%s"`, strings.ReplaceAll(cleanQuery, `"`, `""`))
	rows, err := c.db.Query("SELECT id FROM cards_fts WHERE cards_fts MATCH ?", escaped)
	if err != nil {
		// Fallback to raw query
		var errFallback error
		rows, errFallback = c.db.Query(
			"SELECT id FROM cards_fts WHERE cards_fts MATCH ?",
			cleanQuery,
		)
		if errFallback != nil {
			return nil, fmt.Errorf("fts5 search failed: %w", errFallback)
		}
	}
	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()

	// If escaped query yielded no results, retry with raw query only when all terms are >= 3 runes
	// (FTS5 trigram silently ignores unquoted terms shorter than 3 characters).
	if len(ids) == 0 && err == nil && allTermsAtLeastThreeRunes(cleanQuery) {
		rawRows, errRaw := c.db.Query(
			"SELECT id FROM cards_fts WHERE cards_fts MATCH ?",
			cleanQuery,
		)
		if errRaw == nil {
			for rawRows.Next() {
				var id string
				if scanErr := rawRows.Scan(&id); scanErr == nil {
					ids = append(ids, id)
				}
			}
			_ = rawRows.Close()
		}
	}

	// Fallback to LIKE query if FTS5 yields no results (e.g. for short 1-2 char Japanese queries)
	if len(ids) == 0 {
		terms := strings.Fields(cleanQuery)
		if len(terms) == 0 {
			terms = []string{cleanQuery}
		}
		conditions := make([]string, len(terms))
		args := make([]any, 0, len(terms)*4)
		for i, term := range terms {
			likePattern := "%" + escapeLikePattern(term) + "%"
			conditions[i] = `(f.title LIKE ? ESCAPE '\' OR f.content LIKE ? ESCAPE '\' OR f.tags LIKE ? ESCAPE '\' OR f.custom_fields LIKE ? ESCAPE '\')`
			args = append(args, likePattern, likePattern, likePattern, likePattern)
		}
		likeSQL := fmt.Sprintf(
			"SELECT t.id FROM cards t JOIN cards_fts f ON t.id = f.id WHERE %s ORDER BY t.updated_at DESC",
			strings.Join(conditions, " AND "),
		) // #nosec G201 -- conditions uses static parameterized predicates joined by AND
		likeRows, err := c.db.Query(likeSQL, args...)
		if err == nil {
			defer func() { _ = likeRows.Close() }()
			for likeRows.Next() {
				var id string
				if err := likeRows.Scan(&id); err == nil {
					ids = append(ids, id)
				}
			}
		}
	}

	return ids, nil
}

func allTermsAtLeastThreeRunes(query string) bool {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return false
	}
	for _, f := range fields {
		if utf8.RuneCountInString(f) < 3 {
			return false
		}
	}
	return true
}

func escapeLikePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

const cardSelectColumns = "id, parent_id, title, column_id, rank, tags, created_at, updated_at, file_path, custom_fields, summary, subcards"

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCard(s rowScanner) (*model.Card, error) {
	var t model.Card
	var parentID, tagsJSON, customFieldsJSON, summary, subcardsJSON sql.NullString
	err := s.Scan(
		&t.ID,
		&parentID,
		&t.Title,
		&t.ColumnID,
		&t.Rank,
		&tagsJSON,
		&t.CreatedAt,
		&t.UpdatedAt,
		&t.FilePath,
		&customFieldsJSON,
		&summary,
		&subcardsJSON,
	)
	if err != nil {
		return nil, err
	}
	if parentID.Valid {
		t.ParentID = parentID.String
	}
	if tagsJSON.Valid && tagsJSON.String != "" {
		_ = json.Unmarshal([]byte(tagsJSON.String), &t.Tags)
	}
	if customFieldsJSON.Valid && customFieldsJSON.String != "" {
		_ = json.Unmarshal([]byte(customFieldsJSON.String), &t.CustomFields)
	}
	if summary.Valid {
		t.Summary = summary.String
	}
	if subcardsJSON.Valid && subcardsJSON.String != "" {
		_ = json.Unmarshal([]byte(subcardsJSON.String), &t.Subcards)
	}
	return &t, nil
}

// GetCardsByColumnIDs returns card summaries in specified column IDs directly from SQLite cache, ordered by rank ASC.
func (c *SQLiteCache) GetCardsByColumnIDs(columnIDs []string) ([]*model.Card, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var cards []*model.Card
	err := c.queryCardsByInClause(
		"column_id",
		" ORDER BY rank ASC, id ASC",
		columnIDs,
		func(card *model.Card) {
			cards = append(cards, card)
		},
	)
	if err != nil {
		return nil, err
	}
	if len(columnIDs) > sqliteInClauseChunkSize {
		slices.SortFunc(cards, func(a, b *model.Card) int {
			if a.Rank != b.Rank {
				return cmp.Compare(a.Rank, b.Rank)
			}
			return cmp.Compare(a.ID, b.ID)
		})
	}
	return cards, nil
}

// GetSubcardsByParentID returns all subcards belonging to the specified parent card ID from SQLite cache.
func (c *SQLiteCache) GetSubcardsByParentID(parentID string) ([]*model.Card, error) {
	if parentID == "" {
		return nil, nil
	}
	subsByParent, err := c.GetSubcardsByParentIDs([]string{parentID})
	if err != nil {
		return nil, err
	}
	return subsByParent[parentID], nil
}

// GetCardByID returns a single card by its ID from SQLite cache.
func (c *SQLiteCache) GetCardByID(id string) (*model.Card, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	query := "SELECT " + cardSelectColumns + " FROM cards WHERE id = ? LIMIT 1"
	row := c.db.QueryRow(query, id)

	t, err := scanCard(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("failed to scan card by id: %w", err)
	}
	return t, nil
}

const sqliteInClauseChunkSize = 500

func uniqueNonEmptyStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	unique := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, exists := seen[item]; !exists {
			seen[item] = struct{}{}
			unique = append(unique, item)
		}
	}
	return unique
}

func (c *SQLiteCache) queryCardsByInClause(
	whereCol string,
	orderBy string,
	values []string,
	visit func(*model.Card),
) error {
	uniqueVals := uniqueNonEmptyStrings(values)
	if len(uniqueVals) == 0 {
		return nil
	}

	for start := 0; start < len(uniqueVals); start += sqliteInClauseChunkSize {
		end := min(start+sqliteInClauseChunkSize, len(uniqueVals))
		chunk := uniqueVals[start:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, val := range chunk {
			placeholders[i] = "?"
			args[i] = val
		}

		query := fmt.Sprintf(
			"SELECT %s FROM cards WHERE %s IN (%s)%s",
			cardSelectColumns,
			whereCol,
			strings.Join(placeholders, ","),
			orderBy,
		) // #nosec G201 -- cardSelectColumns, whereCol, and orderBy are internal constants; placeholders are '?'

		rows, err := c.db.Query(query, args...)
		if err != nil {
			return fmt.Errorf("failed to query cards by %s: %w", whereCol, err)
		}

		for rows.Next() {
			card, scanErr := scanCard(rows)
			if scanErr != nil {
				_ = rows.Close()
				return fmt.Errorf("failed to scan card: %w", scanErr)
			}
			visit(card)
		}
		iterErr := rows.Err()
		_ = rows.Close()
		if iterErr != nil {
			return fmt.Errorf("error during cards by %s iteration: %w", whereCol, iterErr)
		}
	}
	return nil
}

// GetCardsByIDs returns a map of cards by their IDs from SQLite cache in chunked queries.
func (c *SQLiteCache) GetCardsByIDs(ids []string) (map[string]*model.Card, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make(map[string]*model.Card, len(ids))
	err := c.queryCardsByInClause("id", "", ids, func(card *model.Card) {
		result[card.ID] = card
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetSubcardsByParentIDs returns subcards grouped by parent_id in chunked queries.
func (c *SQLiteCache) GetSubcardsByParentIDs(parentIDs []string) (map[string][]*model.Card, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make(map[string][]*model.Card, len(parentIDs))
	err := c.queryCardsByInClause(
		"parent_id",
		" ORDER BY rank ASC, id ASC",
		parentIDs,
		func(card *model.Card) {
			result[card.ParentID] = append(result[card.ParentID], card)
		},
	)
	if err != nil {
		return nil, err
	}
	return result, nil
}
