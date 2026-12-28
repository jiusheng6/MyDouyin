package companion

import (
	"encoding/json"
	"strings"
)

// SettingsForSync keeps the remote server address and its sync consent on
// the originating machine. Both exporters and clients of older peers use it.
func SettingsForSync(raw []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	before := len(doc)
	for key := range doc {
		if strings.EqualFold(key, "remoteServer") {
			delete(doc, key)
		}
	}
	if len(doc) == before {
		return raw, nil
	}
	return json.Marshal(doc)
}
