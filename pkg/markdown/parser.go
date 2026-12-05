package markdown

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/murosan/local-kanban/pkg/model"

	"gopkg.in/yaml.v3"
)

// writeFileAtomic writes data to a temporary file in the same directory and atomically renames it
// into place, preventing partial or corrupted files if the process crashes mid-write.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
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
