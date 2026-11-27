package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// Profile is a named generation-parameters preset. Fields holds per-request
// generation values (temperature, top_p, …, reasoning_effort); an absent or
// empty value means "omit — engine/client default applies". The relay injects
// a profile's fields into requests for models assigned to it.
type Profile struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Fields map[string]any `json:"fields"`
}

// ProfileFieldSpecs describes the editable profile fields (label, key, kind,
// bounds) for the UI editor and validation. Kinds: number | text | select.
type ProfileFieldSpec struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"` // number | select
	Min     float64  `json:"min,omitempty"`
	Max     float64  `json:"max,omitempty"`
	Step    float64  `json:"step,omitempty"`
	Options []string `json:"options,omitempty"`
}

// ProfileFieldSpecs lists the v1 generation fields (docs/model-parameters.md
// request fields). Order is the editor's row order.
var ProfileFieldSpecs = []ProfileFieldSpec{
	{Key: "temperature", Label: "Temperature", Kind: "number", Min: 0, Max: 2, Step: 0.05},
	{Key: "top_p", Label: "Top P", Kind: "number", Min: 0, Max: 1, Step: 0.05},
	{Key: "top_k", Label: "Top K", Kind: "number", Min: -1, Max: 200, Step: 1},
	{Key: "min_p", Label: "Min P", Kind: "number", Min: 0, Max: 1, Step: 0.05},
	{Key: "presence_penalty", Label: "Presence penalty", Kind: "number", Min: -2, Max: 2, Step: 0.1},
	{Key: "frequency_penalty", Label: "Frequency penalty", Kind: "number", Min: -2, Max: 2, Step: 0.1},
	{Key: "repetition_penalty", Label: "Repetition penalty", Kind: "number", Min: 0.1, Max: 2, Step: 0.05},
	{Key: "seed", Label: "Seed", Kind: "number", Min: -1, Max: 9223372036854775807, Step: 1},
	{Key: "reasoning_effort", Label: "Reasoning effort", Kind: "select", Options: ProfileEfforts},
}

// ProfileEfforts are the accepted reasoning_effort values.
var ProfileEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// ProfileByID returns one profile or sql.ErrNoRows.
func (s *Store) ProfileByID(id string) (Profile, error) {
	row := s.db.QueryRow("select id, name, fields from profiles where id = ?", id)
	return scanProfile(row)
}

func scanProfile(row *sql.Row) (Profile, error) {
	var p Profile
	var raw string
	if err := row.Scan(&p.ID, &p.Name, &raw); err != nil {
		return Profile{}, err
	}
	p.Fields = map[string]any{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &p.Fields)
	}
	return p, nil
}

// Profiles lists every profile ordered by name.
func (s *Store) Profiles() ([]Profile, error) {
	rows, err := s.db.Query("select id, name, fields from profiles order by name collate nocase")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		var raw string
		if err := rows.Scan(&p.ID, &p.Name, &raw); err != nil {
			return nil, err
		}
		p.Fields = map[string]any{}
		if raw != "" {
			_ = json.Unmarshal([]byte(raw), &p.Fields)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveProfile inserts or updates a profile (id kept stable across renames by
// the caller). Validates fields against ProfileFieldSpecs ranges.
func (s *Store) SaveProfile(p Profile) error {
	if p.Name == "" {
		return fmt.Errorf("profile name is required")
	}
	if p.ID == "" {
		return fmt.Errorf("profile id is required")
	}
	if p.Fields == nil {
		p.Fields = map[string]any{}
	}
	if err := validateProfileFields(p.Fields); err != nil {
		return err
	}
	raw, err := json.Marshal(p.Fields)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`insert into profiles (id, name, fields) values (?, ?, ?)
		on conflict(id) do update set name = excluded.name, fields = excluded.fields`,
		p.ID, p.Name, string(raw))
	return err
}

// DeleteProfile removes a profile and clears its assignments (models fall
// back to the default profile). The default-profile pointer is cleared too.
func (s *Store) DeleteProfile(id string) error {
	if _, err := s.db.Exec("delete from profiles where id = ?", id); err != nil {
		return err
	}
	assigns, err := s.ModelProfiles()
	if err != nil {
		return err
	}
	changed := false
	for m, pid := range assigns {
		if pid == id {
			delete(assigns, m)
			changed = true
		}
	}
	if changed {
		if err := s.SetModelProfiles(assigns); err != nil {
			return err
		}
	}
	if cur, _ := s.GetSetting("default_profile"); cur == id {
		return s.SetSetting("default_profile", "")
	}
	return nil
}

// validateProfileFields checks numeric ranges and the effort vocabulary.
func validateProfileFields(fields map[string]any) error {
	for _, spec := range ProfileFieldSpecs {
		if spec.Key == "" {
			continue
		}
		v, ok := fields[spec.Key]
		if !ok || v == nil || v == "" {
			continue
		}
		switch spec.Kind {
		case "select":
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("%s must be a string", spec.Key)
			}
			found := false
			for _, e := range ProfileEfforts {
				if e == s {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%s must be one of %v", spec.Key, ProfileEfforts)
			}
		default:
			n, ok := toFloat(v)
			if !ok {
				return fmt.Errorf("%s must be a number", spec.Key)
			}
			if n < spec.Min || n > spec.Max {
				return fmt.Errorf("%s must be between %g and %g", spec.Key, spec.Min, spec.Max)
			}
		}
	}
	return nil
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		var f float64
		if _, err := fmt.Sscanf(t, "%g", &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

// ---- assignments + default profile ----

// ModelProfiles returns {modelID: profileID} assignments.
func (s *Store) ModelProfiles() (map[string]string, error) {
	raw, err := s.GetSetting("model_profiles")
	if err != nil || raw == "" {
		return map[string]string{}, err
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}, nil // corrupt map = no assignments
	}
	return out, nil
}

// SetModelProfiles replaces the assignment map.
func (s *Store) SetModelProfiles(m map[string]string) error {
	if m == nil {
		m = map[string]string{}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return s.SetSetting("model_profiles", string(raw))
}

// SetModelProfile assigns one model ("" or "general" clears it).
func (s *Store) SetModelProfile(modelID, profileID string) error {
	assigns, err := s.ModelProfiles()
	if err != nil {
		return err
	}
	if profileID == "" || profileID == "general" {
		delete(assigns, modelID)
	} else {
		assigns[modelID] = profileID
	}
	return s.SetModelProfiles(assigns)
}

// ProfileForModel resolves the profile a model uses: its assignment, else the
// default profile, else none ("" = no injection). An assignment of "__none"
// means "explicitly no profile for this model" — it wins over the default.
func (s *Store) ProfileForModel(modelID string) (Profile, error) {
	assigns, err := s.ModelProfiles()
	if err != nil {
		return Profile{}, err
	}
	if pid := assigns[modelID]; pid != "" {
		if pid == ProfileNone {
			return Profile{}, sql.ErrNoRows
		}
		return s.ProfileByID(pid)
	}
	if pid, _ := s.GetSetting("default_profile"); pid != "" {
		return s.ProfileByID(pid)
	}
	return Profile{}, sql.ErrNoRows
}

// ProfileNone is the assignment sentinel for "explicitly no profile".
const ProfileNone = "__none"
