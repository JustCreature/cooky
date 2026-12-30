package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/JustCreature/cooky/internal/journal"
)

// pageHeader is how the screens say which page they show, such as "#cook/12".
const pageHeader = "X-Page"

const longestPage = 100 // bytes

// inJournal lets everything that a request leads to write into the journal.
func inJournal(j *journal.Journal, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(journal.WithRequest(j.Into(r.Context()), journal.Kitchen)))
	})
}

// noteChanges writes down what people change by hand, because that shows best where the assistant has failed. A GET request changes nothing, and the
// address of one can have the code of a sign-in in it. Of the headers, only the page is of interest.
func noteChanges(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if ctx.Method() == http.MethodGet || ctx.Context().Value(byAssistant{}) != nil {
			next(ctx)
			return
		}
		began, noted := time.Now(), &notedContext{plainContext: ctx}
		next(noted)
		address, status, page := ctx.URL(), ctx.Status(), ctx.Header(pageHeader)
		var problem huma.ErrorModel
		if status >= http.StatusBadRequest {
			_ = json.Unmarshal(noted.answer.Bytes(), &problem) // or there is nothing to say about it
		}
		journal.Write(ctx.Context(), journal.Changed, "operation", ctx.Operation().OperationID, "method", ctx.Method(), "path", address.RequestURI(),
			"page", page[:min(len(page), longestPage)], "body", withoutFiles(ctx, api, noted.body.Bytes()), "status", status, "error", problem.Detail,
			"ms", time.Since(began).Milliseconds())
	}
}

type plainContext huma.Context // embedded under this name, it leaves the method Context alone

// notedContext keeps the body of a request, and the answer.
type notedContext struct {
	plainContext
	body, answer bytes.Buffer
}

func (c *notedContext) Unwrap() huma.Context { return c.plainContext }

func (c *notedContext) BodyReader() io.Reader {
	return io.TeeReader(c.plainContext.BodyReader(), &c.body)
}

func (c *notedContext) BodyWriter() io.Writer {
	return io.MultiWriter(c.plainContext.BodyWriter(), &c.answer)
}

// withoutFiles returns the body of a request for the journal. Photos are stored next to it, and of a recording only its size is left.
func withoutFiles(ctx huma.Context, api huma.API, body []byte) any {
	input := ctx.Operation().RequestBody
	if len(body) == 0 || input == nil || input.Content["application/json"] == nil {
		return nil
	}
	schema := input.Content["application/json"].Schema
	if schema.Ref != "" {
		schema = api.OpenAPI().Components.Schemas.SchemaFromRef(schema.Ref)
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil { // anything can be in it
		return fmt.Sprintf("%d bytes that are not a JSON object", len(body))
	}
	for name, value := range fields {
		property, known := schema.Properties[name]
		if text, ok := value.(string); ok && (!known || property.ContentEncoding != "") {
			fields[name] = fmt.Sprintf("%d characters", len(text))
			if file, err := base64.StdEncoding.DecodeString(text); err == nil {
				if photo := journal.Photo(ctx.Context(), file); photo != "" {
					fields[name] = photo
				}
			}
		}
	}
	return fields
}
