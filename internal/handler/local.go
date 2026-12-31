package handler

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/domain"
)

// notForTheAssistant lists endpoints that need a file or a browser, or that would let the assistant talk to itself.
var notForTheAssistant = []string{
	"/api/events", "/api/health", "/api/voice", "/api/voice/live", "/api/home/background", "/api/home/background/version", "/api/uploads", "/api/uploads/{name}", "/api/fridge/scan",
	"/api/recipes/{id}/lock",                                                                                                        // people lock what the assistant must not change
	"DELETE /api/improvisations/{id}",                                                                                               // nothing brings one back
	"PUT /api/fridge/products/{id}",                                                                                                 // it leaves fields out, and then they are gone
	"/api/fridge/products/{id}/photos", "/api/fridge/products/{id}/photos/{photo}", "/api/fridge/products/{id}/photos/{photo}/main", // it sees none of them, and gives a photo with PATCH
	"/api/admin/backup", "/api/feedback/transcript", "/api/media/{id}/video", "/api/memories/photo", "/api/music/login", "/api/music/callback", "/api/recipes/{id}/ask", "/api/recipes/{id}/prompt",
}

// easyToUndo lists what the assistant may delete without asking.
var easyToUndo = []string{"/api/shopping/{id}", "/api/cooking/used/{id}", "/api/timers/{id}"}

// confirm says when the assistant has to ask first.
func confirm(method, path string) string {
	switch {
	case path == "/api/cooking/finish": // the timers and the products used so far are lost
		return domain.SessionAbandoned
	case method == http.MethodDelete && !slices.Contains(easyToUndo, path):
		return domain.Always
	}
	return ""
}

// area is the part of the app that an endpoint belongs to, as the assistant names it. People change their names and goals as they change a setting.
func area(tag, path string) string {
	switch {
	case strings.HasPrefix(path, "/api/household"), tag == "Feedback":
		return "settings"
	case tag == "Assistant":
		return "recipes"
	}
	return strings.ToLower(tag)
}

// onlyApp are fields that the app fills in, and that the assistant does not know.
var onlyApp = []string{"confirmed", "photos"}

// Local lets the assistant use the endpoints without a network. Every call goes through the same validation as one from a screen.
type Local struct{ Handler http.Handler }

// Endpoints returns what the assistant may call. New endpoints are part of it without any further work.
func (Local) Endpoints() []domain.Endpoint { return endpoints() }

var endpoints = sync.OnceValue(func() []domain.Endpoint {
	spec := newAPI(http.NewServeMux(), Deps{}).OpenAPI()
	var list []domain.Endpoint
	for path, item := range spec.Paths {
		if slices.Contains(notForTheAssistant, path) {
			continue
		}
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op != nil && !slices.Contains(notForTheAssistant, method+" "+path) {
				e := domain.Endpoint{Method: method, Path: path, Summary: op.Summary, Input: describeInput(op, spec.Components.Schemas), Confirm: confirm(method, path), Area: area(op.Tags[0], path)}
				if e.Action() != "" {
					e.Schema = plainSchema(op.RequestBody.Content["application/json"].Schema, spec.Components.Schemas)
				}
				list = append(list, e)
			}
		}
	}
	slices.SortFunc(list, func(a, b domain.Endpoint) int { return strings.Compare(a.Path+a.Method, b.Path+b.Method) })
	return list
})

func describeInput(op *huma.Operation, schemas huma.Registry) string {
	var parts []string
	input := ""
	for _, p := range op.Parameters {
		switch {
		case p.In == "query":
			parts = append(parts, field(p.Name, p.Schema, p.Required, schemas))
		case len(p.Schema.Enum) > 0:
			input += p.Name + ": " + describeSchema(p.Schema, schemas) + " "
		}
	}
	if len(parts) > 0 {
		input += "query: {" + strings.Join(parts, ", ") + "} "
	}
	if op.RequestBody != nil {
		if body := op.RequestBody.Content["application/json"]; body != nil {
			input += "body: " + describeSchema(body.Schema, schemas)
		}
	}
	return strings.TrimSpace(input)
}

func field(name string, s *huma.Schema, required bool, schemas huma.Registry) string {
	if !required {
		name += "?"
	}
	name += ": " + describeSchema(s, schemas)
	if s.Description != "" {
		name += " (" + s.Description + ")"
	}
	return name
}

// describeSchema writes a schema like a TypeScript type, which is much shorter than JSON.
func describeSchema(s *huma.Schema, schemas huma.Registry) string {
	if s.Ref != "" {
		s = schemas.SchemaFromRef(s.Ref)
	}
	switch {
	case len(s.Enum) > 0:
		values := make([]string, 0, len(s.Enum))
		for _, v := range s.Enum {
			if text, ok := v.(string); ok {
				values = append(values, `"`+text+`"`)
			}
		}
		return strings.Join(values, "|")
	case s.Type == huma.TypeArray:
		return "[" + describeSchema(s.Items, schemas) + "]"
	case s.Type == huma.TypeObject:
		names := make([]string, 0, len(s.Properties))
		for name, property := range s.Properties {
			if property.ContentEncoding == "" && !property.ReadOnly && !slices.Contains(onlyApp, name) { // no files, and nothing that only the app can set
				names = append(names, name)
			}
		}
		slices.SortFunc(names, func(a, b string) int { // what is required goes first
			if x, y := slices.Contains(s.Required, a), slices.Contains(s.Required, b); x != y {
				return map[bool]int{true: -1, false: 1}[x]
			}
			return strings.Compare(a, b)
		})
		for i, name := range names {
			names[i] = field(name, s.Properties[name], slices.Contains(s.Required, name), schemas)
		}
		return "{" + strings.Join(names, ", ") + "}"
	case s.Format != "" && s.Type == huma.TypeString:
		return s.Format
	}
	return s.Type
}

// plainSchema is what Gemini needs to know about a schema: how an answer has to look. What the fields mean is in the description.
func plainSchema(s *huma.Schema, schemas huma.Registry) map[string]any {
	if s.Ref != "" {
		s = schemas.SchemaFromRef(s.Ref)
	}
	plain := map[string]any{"type": s.Type}
	switch {
	case len(s.Enum) > 0:
		plain["enum"] = s.Enum
	case s.Type == huma.TypeArray:
		plain["items"] = plainSchema(s.Items, schemas)
	case s.Type == huma.TypeObject:
		properties := map[string]any{}
		for name, property := range s.Properties {
			if !slices.Contains(onlyApp, name) {
				properties[name] = plainSchema(property, schemas)
			}
		}
		plain["properties"] = properties
		if len(s.Required) > 0 {
			plain["required"] = s.Required
		}
	}
	return plain
}

// byAssistant marks the calls of the assistant in their context. It writes them into the journal itself, with everything around them.
type byAssistant struct{}

// Call sends a request to an endpoint and returns its answer.
func (l Local) Call(ctx context.Context, method, path string, body []byte) (int, []byte) {
	req, err := http.NewRequestWithContext(context.WithValue(ctx, byAssistant{}, true), method, "http://kitchen"+path, bytes.NewReader(body))
	if err != nil {
		return http.StatusBadRequest, []byte(err.Error())
	}
	req.RequestURI = req.URL.RequestURI()
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	answer := answer{status: http.StatusOK, header: http.Header{}}
	l.Handler.ServeHTTP(&answer, req)
	return answer.status, answer.Bytes()
}

// answer keeps a response in memory.
type answer struct {
	bytes.Buffer
	status int
	header http.Header
}

func (a *answer) Header() http.Header    { return a.header }
func (a *answer) WriteHeader(status int) { a.status = status }
