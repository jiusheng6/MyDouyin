package plugin

import (
	"context"
	"strings"
)

const (
	SettingKindToggle = "toggle"
	SettingKindSelect = "select"
	SettingKindText   = "text"
	SettingKindButton = "button"
	SettingKindList   = "list"
)

type SettingListItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
	Badge     string `json:"badge,omitempty"`
	Enabled   bool   `json:"enabled,omitempty"`
	HasToggle bool   `json:"has_toggle,omitempty"`
	Removable bool   `json:"removable,omitempty"`
}

type SettingField struct {
	Key         string            `json:"key"`
	Kind        string            `json:"kind"` // "toggle", "select", "text", "button", "list"
	Label       string            `json:"label"`
	Description string            `json:"description,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Value       string            `json:"value,omitempty"`
	BoolValue   bool              `json:"bool_value,omitempty"`
	Options     []FilterOption    `json:"options,omitempty"`
	ActionID    string            `json:"action_id,omitempty"`
	ButtonLabel string            `json:"button_label,omitempty"`
	Items       []SettingListItem `json:"items,omitempty"`
}

type SettingsSection struct {
	ID          string         `json:"id,omitempty"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Fields      []SettingField `json:"fields"`
}

type SettingsSchema struct {
	Title    string            `json:"title,omitempty"`
	Sections []SettingsSection `json:"sections"`
}

type ActionResult struct {
	Message string          `json:"message,omitempty"`
	Reload  bool            `json:"reload,omitempty"` // true tells UI to refresh plugin channels & feed
	Schema  *SettingsSchema `json:"schema,omitempty"` // optional updated schema snapshot
}

// Configurable is optionally implemented by plugin runtimes that expose
// declarative settings forms and action handlers (manifest capability "settings").
type Configurable interface {
	SettingsSchema(ctx context.Context) (SettingsSchema, error)
	CallAction(ctx context.Context, actionID string, payload map[string]string) (ActionResult, error)
}

func cloneSettingListItems(in []SettingListItem) []SettingListItem {
	if len(in) == 0 {
		return nil
	}
	out := make([]SettingListItem, len(in))
	for i, it := range in {
		out[i] = SettingListItem{
			ID:        strings.Clone(it.ID),
			Title:     strings.Clone(it.Title),
			Subtitle:  strings.Clone(it.Subtitle),
			Badge:     strings.Clone(it.Badge),
			Enabled:   it.Enabled,
			HasToggle: it.HasToggle,
			Removable: it.Removable,
		}
	}
	return out
}

func cloneSettingFields(in []SettingField) []SettingField {
	if len(in) == 0 {
		return nil
	}
	out := make([]SettingField, len(in))
	for i, f := range in {
		out[i] = SettingField{
			Key:         strings.Clone(f.Key),
			Kind:        strings.Clone(f.Kind),
			Label:       strings.Clone(f.Label),
			Description: strings.Clone(f.Description),
			Placeholder: strings.Clone(f.Placeholder),
			Value:       strings.Clone(f.Value),
			BoolValue:   f.BoolValue,
			Options:     cloneFilterOptions(f.Options),
			ActionID:    strings.Clone(f.ActionID),
			ButtonLabel: strings.Clone(f.ButtonLabel),
			Items:       cloneSettingListItems(f.Items),
		}
	}
	return out
}

func cloneSettingsSchema(in SettingsSchema) SettingsSchema {
	out := SettingsSchema{
		Title: strings.Clone(in.Title),
	}
	if len(in.Sections) > 0 {
		out.Sections = make([]SettingsSection, len(in.Sections))
		for i, sec := range in.Sections {
			out.Sections[i] = SettingsSection{
				ID:          strings.Clone(sec.ID),
				Title:       strings.Clone(sec.Title),
				Description: strings.Clone(sec.Description),
				Fields:      cloneSettingFields(sec.Fields),
			}
		}
	}
	return out
}

func cloneActionResult(in ActionResult) ActionResult {
	out := ActionResult{
		Message: strings.Clone(in.Message),
		Reload:  in.Reload,
	}
	if in.Schema != nil {
		cp := cloneSettingsSchema(*in.Schema)
		out.Schema = &cp
	}
	return out
}
