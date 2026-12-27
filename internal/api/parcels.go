package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/auth"
)

const (
	// maxMail is the largest mail that Cloudflare hands over.
	maxMail = 25 << 20
	// mailTime is how long one may take to arrive. Other requests get less.
	mailTime = time.Minute
)

// --- Parcels ---

func (s *Server) parcels(w http.ResponseWriter, r *http.Request) error {
	v, err := s.App.Parcels(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, v)
}

func (s *Server) changeParcel(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.App.SetParcelStatus(r.Context(), id, in.Status); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) deleteParcel(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.App.DeleteParcel(r.Context(), id); err != nil {
		return err
	}
	return done(w)
}

// receiveMail takes a mail as it was sent, from the service that it was forwarded to.
func (s *Server) receiveMail(w http.ResponseWriter, r *http.Request) error {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "message/rfc822" {
		return &httpError{http.StatusUnsupportedMediaType, app.CodeInvalid, "The request must be a mail, with the type message/rfc822."}
	}
	// Not every ResponseWriter can do this. The usual time limit then counts.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(mailTime))
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMail))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &httpError{http.StatusRequestEntityTooLarge, app.CodeInvalid, "The mail is too large."}
	}
	if err != nil {
		return &app.Error{Code: app.CodeInvalid, Message: "The mail did not arrive whole."}
	}
	if err := s.App.ReceiveMail(r.Context(), raw); err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusAccepted, map[string]bool{"accepted": true})
}

func (s *Server) mail(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	v, err := s.App.Mail(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, v)
}

func (s *Server) retryMail(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.App.RetryMail(r.Context(), id); err != nil {
		return err
	}
	return done(w)
}

// --- Tokens for programs ---

// withToken lets only requests through that carry the token with that name.
func (s *Server) withToken(name string, next handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		err := s.Auth.CheckToken(r, name)
		if errors.Is(err, auth.ErrNoToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			return &httpError{http.StatusUnauthorized, codeUnauthorized, "The token is missing or wrong. Make one in Shopcom's settings."}
		}
		if err != nil {
			return err
		}
		return next(w, r)
	}
}

type tokenView struct {
	Set       bool       `json:"set"`
	CreatedAt *time.Time `json:"createdAt"`
	UsedAt    *time.Time `json:"usedAt"`
}

func (s *Server) tokens(w http.ResponseWriter, r *http.Request) error {
	have, err := s.Auth.Tokens(r.Context())
	if err != nil {
		return err
	}
	out := map[string]tokenView{}
	for _, name := range auth.TokenNames {
		var v tokenView
		if t, ok := have[name]; ok {
			v = tokenView{Set: true, CreatedAt: &t.CreatedAt}
			if !t.UsedAt.IsZero() {
				v.UsedAt = &t.UsedAt
			}
		}
		out[name] = v
	}
	return writeJSON(w, r, http.StatusOK, map[string]any{"tokens": out})
}

func (s *Server) makeToken(w http.ResponseWriter, r *http.Request) error {
	token, err := s.Auth.NewToken(r.Context(), r.PathValue("name"))
	if err != nil {
		return tokenError(err)
	}
	return writeJSON(w, r, http.StatusCreated, map[string]string{"token": token})
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.Auth.DeleteToken(r.Context(), r.PathValue("name")); err != nil {
		return tokenError(err)
	}
	return done(w)
}

func tokenError(err error) error {
	if errors.Is(err, auth.ErrNoToken) {
		return &app.Error{Code: app.CodeNotFound, Message: "There is no such token."}
	}
	return err
}
