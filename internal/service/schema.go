package service

// Small helpers to write the JSON schemas for Gemini.

func text() map[string]any { return map[string]any{"type": "string"} }

func choice(values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values}
}

func list(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func object(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required}
}
