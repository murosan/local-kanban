package markdown

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/murosan/local-kanban/pkg/model"
)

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
			log.Printf("Warning: failed to persist migrated board config: %v", saveErr)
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

	if err := writeFileAtomic(configPath, data, 0o644); err != nil {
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
