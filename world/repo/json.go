package repo

import "encoding/json"

func mustJSON(v any) []byte {
	data, _ := json.Marshal(v)
	return data
}
