package api

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/auth"
)

const (
	maxBody  = 64 << 10
	gzipFrom = 1024 // smaller answers are not worth compressing

	codeUnauthorized = "unauthorized"
	codeInternal     = "internal"
)

// httpError is an answer with a status that the code alone does not give.
type httpError struct {
	status        int
	code, message string
}

func (e *httpError) Error() string { return e.code + ": " + e.message }

// statuses gives the HTTP status for each code of app.Error. Trouble at a shop is 422
// and not 502, because Cloudflare replaces a 502 with a page of its own.
var statuses = map[string]int{
	app.CodeInvalid:     http.StatusBadRequest,
	app.CodeNotFound:    http.StatusNotFound,
	app.CodeConflict:    http.StatusConflict,
	app.CodeBlocked:     http.StatusUnprocessableEntity,
	app.CodeNotProduct:  http.StatusUnprocessableEntity,
	app.CodeNeedsKey:    http.StatusUnprocessableEntity,
	app.CodeUnreachable: http.StatusUnprocessableEntity,
	app.CodeRateLimited: http.StatusTooManyRequests,
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var known *app.Error
	var direct *httpError
	var limited *auth.LimitedError
	var pending *app.PendingError
	out := httpError{http.StatusInternalServerError, codeInternal, "Something went wrong in Shopcom. Try again."}
	switch {
	case errors.As(err, &known):
		out = httpError{statuses[known.Code], known.Code, known.Message}
	case errors.As(err, &direct):
		out = *direct
	case errors.As(err, &limited):
		retryAfter(w, limited.Wait)
		out = httpError{http.StatusTooManyRequests, app.CodeRateLimited, "Too many attempts. Wait a little before trying again."}
	case errors.As(err, &pending):
		retryAfter(w, pending.Wait)
		out = httpError{http.StatusServiceUnavailable, app.CodeUnreachable, "The picture is still being fetched from the shop."}
	case r.Context().Err() != nil:
		return // the browser is gone
	default:
		s.Log.Error("request failed", "method", r.Method, "path", logged(r), "error", err)
	}
	body := map[string]any{"error": map[string]string{"code": out.code, "message": out.message}}
	if err := writeJSON(w, r, out.status, body); err != nil {
		s.Log.Error("an error could not be written", "error", err)
	}
}

func retryAfter(w http.ResponseWriter, d time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(d.Seconds()))))
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Add("Vary", "Accept-Encoding")
	if len(b) < gzipFrom || !takesGzip(r) {
		h.Set("Content-Length", strconv.Itoa(len(b)))
		w.WriteHeader(status)
		_, _ = w.Write(b) // the browser may be gone, which is no error of ours
		return nil
	}
	h.Set("Content-Encoding", "gzip")
	w.WriteHeader(status)
	z := gzip.NewWriter(w)
	_, _ = z.Write(b)
	_ = z.Close()
	return nil
}

func takesGzip(r *http.Request) bool {
	for part := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if name == "gzip" {
			q := strings.TrimPrefix(strings.ReplaceAll(params, " ", ""), "q=")
			weight, err := strconv.ParseFloat(q, 64)
			return err != nil || weight > 0
		}
	}
	return false
}

// readJSON reads the body of r into v. Unknown fields, extra data and large bodies are
// refused.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	bad := func(message string) error { return &app.Error{Code: app.CodeInvalid, Message: message} }
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		return &httpError{http.StatusUnsupportedMediaType, app.CodeInvalid, "The request must be JSON."}
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	err := d.Decode(v)
	var tooLarge *http.MaxBytesError
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		return &httpError{http.StatusRequestEntityTooLarge, app.CodeInvalid, "The request is too large."}
	case errors.As(err, &wrongType):
		return bad("The field " + wrongType.Field + " has the wrong type.")
	case err != nil:
		if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return bad("The field " + strings.Trim(field, `"`) + " is not known.")
		}
		return bad("The request is not valid JSON.")
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return bad("The request has more than one JSON value.")
	}
	return nil
}

// field tells a missing field from one that is null.
type field[T any] struct {
	set bool
	v   *T
}

func (f *field[T]) UnmarshalJSON(b []byte) error {
	f.set = true
	return json.Unmarshal(b, &f.v)
}

func (f field[T]) value() app.Value[T] { return app.Value[T]{Set: f.set, V: f.v} }

// cleared returns the value of a field, where null means the empty text or 0.
func cleared[T any](f field[T]) *T {
	if f.set && f.v == nil {
		return new(T)
	}
	return f.v
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, &app.Error{Code: app.CodeNotFound, Message: "This was not found."}
	}
	return id, nil
}
