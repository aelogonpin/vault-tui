package vault

import (
	"encoding/json"
	"fmt"
)

// LooksLikeJSON reports whether s would itself be reinterpreted as
// something other than a plain string by ParseValue.
func LooksLikeJSON(s string) bool {
	var v interface{}
	return json.Unmarshal([]byte(s), &v) == nil
}

// DisplayValue renders a stored secret value for editing. Vault KV
// values are usually strings but the API allows any JSON scalar/object;
// non-string values are rendered as their JSON text so they round-trip
// through ParseValue exactly. A string value that happens to already look
// like JSON (e.g. a secret whose literal value is "12345" or "true") is
// quoted on display for the same reason — otherwise saving without any
// edits would silently turn it into a number/bool.
func DisplayValue(v interface{}) string {
	if s, ok := v.(string); ok {
		if LooksLikeJSON(s) {
			if q, err := json.Marshal(s); err == nil {
				return string(q)
			}
		}
		return s
	}
	if b, err := json.Marshal(v); err == nil {
		return string(b)
	}
	return fmt.Sprintf("%v", v)
}

// ParseValue turns user input back into a Vault secret value. If it
// parses as JSON (a number, bool, null, quoted string, object, or array)
// that's what gets stored; otherwise the raw text is stored as-is. This
// means ordinary text (passwords, tokens, URLs...) round-trips unchanged,
// while typing real JSON — or wrapping a JSON-looking value in "quotes" to
// force it to stay a string — is also honored.
func ParseValue(s string) interface{} {
	var decoded interface{}
	if err := json.Unmarshal([]byte(s), &decoded); err == nil {
		return decoded
	}
	return s
}
