package terminalconfig

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
)

type clipboardRecord struct {
	Previous     json.RawMessage   `json:"previous,omitempty"`
	Applied      string            `json:"applied"`
	FileExisted  bool              `json:"file_existed"`
	SettingsPath string            `json:"settings_path"`
	Original     []byte            `json:"original,omitempty"`
	AppliedHash  [sha256.Size]byte `json:"applied_hash"`
}

func (p paths) readClipboardRecord() (fileState, clipboardRecord, error) {
	stored, err := readFile(p.state, 0600)
	if err != nil {
		return stored, clipboardRecord{}, err
	}
	var record clipboardRecord
	if stored.Exists && (json.Unmarshal(stored.Body, &record) != nil || !clipboardModeValid(record.Applied) ||
		!filepath.IsAbs(record.SettingsPath) || filepath.Base(record.SettingsPath) != "settings.json") {
		return stored, record, fmt.Errorf("invalid Micro rollback state: %s", p.state)
	}
	return stored, record, nil
}

func (p paths) planClipboard(enable bool, mode string) ([]Change, error) {
	stored, record, err := p.readClipboardRecord()
	if err != nil {
		return nil, err
	}
	if !enable && !stored.Exists {
		return nil, nil
	}
	settings, err := readFile(p.settings, 0600)
	if err != nil {
		return nil, err
	}
	if len(settings.Body) > 1<<20 {
		return nil, fmt.Errorf("Micro settings exceed 1 MiB: %s", p.settings)
	}
	values := map[string]json.RawMessage{}
	if settings.Exists && (json.Unmarshal(settings.Body, &values) != nil || values == nil) {
		return nil, fmt.Errorf("Micro settings must be a JSON object: %s", p.settings)
	}
	var previousMode string
	_ = json.Unmarshal(values["clipboard"], &previousMode)
	var changes []Change
	if enable {
		if !clipboardModeValid(mode) {
			return nil, fmt.Errorf("unsupported Micro clipboard setting %q", mode)
		}
		if !stored.Exists {
			record.Previous, record.FileExisted, record.SettingsPath, record.Original = values["clipboard"], settings.Exists, p.settings, settings.Body
		}
		if !stored.Exists || record.Applied != mode || !settings.Exists || previousMode != mode {
			originalUnchanged := !stored.Exists || sha256.Sum256(settings.Body) == record.AppliedHash
			record.Applied = mode
			after := settings
			if !settings.Exists || previousMode != mode {
				values["clipboard"], _ = json.Marshal(mode)
				after = fileState{true, settings.Mode, encodeJSON(values)}
				changes = append(changes, Change{p.settings, settings, after})
			}
			if originalUnchanged {
				record.AppliedHash = sha256.Sum256(after.Body)
			}
			state := fileState{true, stored.Mode, encodeJSON(record)}
			if !same(stored, state) {
				changes = append(changes, Change{p.state, stored, state})
			}
		}
		return changes, nil
	}
	if settings.Exists && previousMode == record.Applied {
		var changed fileState
		if sha256.Sum256(settings.Body) == record.AppliedHash {
			changed = fileState{record.FileExisted, settings.Mode, record.Original}
		} else if len(record.Previous) == 0 {
			delete(values, "clipboard")
			changed = fileState{record.FileExisted || len(values) != 0, settings.Mode, encodeJSON(values)}
		} else {
			values["clipboard"] = record.Previous
			changed = fileState{true, settings.Mode, encodeJSON(values)}
		}
		if !same(settings, changed) {
			changes = append(changes, Change{p.settings, settings, changed})
		}
	}
	return append(changes, Change{p.state, stored, fileState{}}), nil
}

func clipboardModeValid(mode string) bool {
	return mode == "external" || mode == "terminal" || mode == "internal"
}

func encodeJSON(value interface{}) []byte {
	data, _ := json.MarshalIndent(value, "", "    ")
	return append(data, '\n')
}
