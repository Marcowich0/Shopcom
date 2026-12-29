package api

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/auth"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

func (s *Server) health(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "revision": s.Revision})
}

// --- Signing in ---

func (s *Server) session(w http.ResponseWriter, r *http.Request) error {
	err := s.Auth.Check(r)
	if err != nil && !errors.Is(err, auth.ErrNoSession) {
		return err
	}
	return writeJSON(w, r, http.StatusOK, map[string]any{"authenticated": err == nil, "method": s.method()})
}

// method is how one signs in.
func (s *Server) method() string {
	if s.Auth.WithGoogle() {
		return "google"
	}
	return "password"
}

func (s *Server) startGoogle(w http.ResponseWriter, r *http.Request) error {
	address, cookie, err := s.Auth.StartGoogle(r, r.URL.Query().Get("to"))
	if err != nil {
		return s.loginError(r, err)
	}
	http.SetCookie(w, cookie)
	return redirect(w, address)
}

// finishGoogle always ends on a page of the web app, since a person is looking.
func (s *Server) finishGoogle(w http.ResponseWriter, r *http.Request) error {
	cookies, to, err := s.Auth.FinishGoogle(r)
	if errors.Is(err, auth.ErrGoogleOff) {
		return s.loginError(r, err)
	}
	for _, c := range cookies {
		http.SetCookie(w, c)
	}
	switch {
	case err == nil, errors.Is(err, auth.ErrCancelled):
	case errors.Is(err, auth.ErrStranger):
		s.Log.Warn("a Google account other than SHOPCOM_GOOGLE_EMAIL tried to sign in", "client", s.client(r))
		to = withResult(to, "refused")
	default:
		s.Log.Warn("signing in with Google failed", "client", s.client(r), "error", err)
		to = withResult(to, "failed")
	}
	return redirect(w, to)
}

// withResult tells the login screen what went wrong.
func withResult(to, result string) string {
	u, err := url.Parse(to)
	if err != nil {
		return "/?google=" + result
	}
	q := u.Query()
	q.Set("google", result)
	u.RawQuery = q.Encode()
	return u.String()
}

func redirect(w http.ResponseWriter, to string) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusSeeOther)
	return nil
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	cookie, err := s.Auth.SignIn(r.Context(), s.client(r), in.Password)
	if err != nil {
		return s.loginError(r, err)
	}
	http.SetCookie(w, cookie)
	return writeJSON(w, r, http.StatusOK, map[string]any{"authenticated": true, "method": s.method()})
}

func (s *Server) loginError(r *http.Request, err error) error {
	var limited *auth.LimitedError
	switch {
	case errors.Is(err, auth.ErrWrong):
		s.Log.Warn("wrong password", "client", s.client(r))
		return &httpError{http.StatusUnauthorized, codeUnauthorized, "The password is wrong."}
	case errors.As(err, &limited):
		s.Log.Warn("too many wrong passwords", "client", s.client(r))
	case errors.Is(err, auth.ErrPasswordOff):
		return &app.Error{Code: app.CodeNotFound, Message: "Shopcom has no password. Sign in with Google."}
	case errors.Is(err, auth.ErrGoogleOff):
		return &app.Error{Code: app.CodeNotFound, Message: "Signing in with Google is not set up."}
	case errors.Is(err, auth.ErrWeak):
		return &app.Error{Code: app.CodeInvalid, Message: "The new password must have 12 to 256 characters."}
	}
	return err
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) error {
	cookie, err := s.Auth.SignOut(r)
	if err != nil {
		return err
	}
	http.SetCookie(w, cookie)
	// The pictures in the browser's cache show what is on the list.
	w.Header().Set("Clear-Site-Data", `"cache"`)
	return done(w)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.Auth.ChangePassword(r, s.client(r), in.Current, in.Next); err != nil {
		return s.loginError(r, err)
	}
	return done(w)
}

func done(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Items ---

func (s *Server) items(w http.ResponseWriter, r *http.Request) error {
	items, err := s.App.Items(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, map[string]any{"items": items, "refresh": s.App.Refreshing()})
}

func (s *Server) addItem(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		URL         string  `json:"url"`
		Name        string  `json:"name"`
		Brand       string  `json:"brand"`
		EAN         string  `json:"ean"`
		MPN         string  `json:"mpn"`
		ImageURL    string  `json:"imageUrl"`
		ShopID      string  `json:"shopId"`
		ShopName    string  `json:"shopName"`
		PriceDKK    *int64  `json:"priceDkk"`
		ShippingDKK *int64  `json:"shippingDkk"`
		Quantity    *int64  `json:"quantity"`
		Priority    *string `json:"priority"`
		Notes       string  `json:"notes"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	item, created, err := s.App.Add(r.Context(), app.NewItem{
		URL: in.URL, Name: in.Name, Brand: in.Brand, EAN: in.EAN, MPN: in.MPN, ImageURL: in.ImageURL, ShopID: in.ShopID, ShopName: in.ShopName,
		PriceDKK: in.PriceDKK, ShippingDKK: in.ShippingDKK, Quantity: in.Quantity, Priority: in.Priority, Notes: in.Notes,
	})
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return writeJSON(w, r, status, item)
}

// withItem answers with the item that fn returns for the ID in the path.
func (s *Server) withItem(w http.ResponseWriter, r *http.Request, status int, fn func(id int64) (app.Item, error)) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	item, err := fn(id)
	if err != nil {
		return err
	}
	return writeJSON(w, r, status, item)
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) error {
	return s.withItem(w, r, http.StatusOK, func(id int64) (app.Item, error) { return s.App.Item(r.Context(), id) })
}

func (s *Server) changeItem(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name     *string       `json:"name"`
		Brand    field[string] `json:"brand"`
		EAN      field[string] `json:"ean"`
		MPN      field[string] `json:"mpn"`
		ImageURL field[string] `json:"imageUrl"`
		Quantity *int64        `json:"quantity"`
		Priority *string       `json:"priority"`
		Notes    *string       `json:"notes"`
		Buyer    *string       `json:"buyer"`
		Project  field[int64]  `json:"projectId"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	change := app.ItemChange{
		Name: in.Name, Brand: cleared(in.Brand), EAN: cleared(in.EAN), MPN: cleared(in.MPN), ImageURL: cleared(in.ImageURL),
		Quantity: in.Quantity, Priority: in.Priority, Notes: in.Notes, Buyer: in.Buyer, ProjectID: cleared(in.Project),
	}
	return s.withItem(w, r, http.StatusOK, func(id int64) (app.Item, error) { return s.App.ChangeItem(r.Context(), id, change) })
}

func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.App.DeleteItem(r.Context(), id); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) chooseVariant(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		VariantID string `json:"variantId"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.withItem(w, r, http.StatusOK, func(id int64) (app.Item, error) {
		return s.App.ChooseVariant(r.Context(), id, in.VariantID)
	})
}

func (s *Server) searchItem(w http.ResponseWriter, r *http.Request) error {
	return s.withItem(w, r, http.StatusAccepted, func(id int64) (app.Item, error) { return s.App.SearchItem(r.Context(), id) })
}

func (s *Server) copyItem(w http.ResponseWriter, r *http.Request) error {
	return s.withItem(w, r, http.StatusCreated, func(id int64) (app.Item, error) { return s.App.CopyItem(r.Context(), id) })
}

func (s *Server) refreshItem(w http.ResponseWriter, r *http.Request) error {
	return s.withItem(w, r, http.StatusAccepted, func(id int64) (app.Item, error) { return s.App.RefreshItem(r.Context(), id) })
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) error {
	refresh, err := s.App.RefreshAll(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusAccepted, map[string]any{"refresh": refresh})
}

// --- Offers ---

func (s *Server) addOffer(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		URL         string  `json:"url"`
		ShopID      string  `json:"shopId"`
		ShopName    string  `json:"shopName"`
		PriceDKK    *int64  `json:"priceDkk"`
		ShippingDKK *int64  `json:"shippingDkk"`
		Stock       *string `json:"stock"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.withItem(w, r, http.StatusCreated, func(id int64) (app.Item, error) {
		return s.App.AddOffer(r.Context(), id, app.NewOffer(in))
	})
}

func (s *Server) changeOffer(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		State         *string      `json:"state"`
		PriceDKK      field[int64] `json:"priceDkk"`
		ShippingDKK   field[int64] `json:"shippingDkk"`
		Stock         *string      `json:"stock"`
		UseFoundPrice *bool        `json:"useFoundPrice"`
		Automatic     *bool        `json:"automatic"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	change := app.OfferChange{
		State: in.State, PriceDKK: in.PriceDKK.value(), ShippingDKK: in.ShippingDKK.value(), Stock: in.Stock,
		UseFoundPrice: in.UseFoundPrice, Automatic: in.Automatic,
	}
	return s.withItem(w, r, http.StatusOK, func(id int64) (app.Item, error) { return s.App.ChangeOffer(r.Context(), id, change) })
}

func (s *Server) deleteOffer(w http.ResponseWriter, r *http.Request) error {
	return s.withItem(w, r, http.StatusOK, func(id int64) (app.Item, error) { return s.App.DeleteOffer(r.Context(), id) })
}

// --- Plan and purchases ---

func (s *Server) plan(w http.ResponseWriter, r *http.Request) error {
	p, err := s.App.Plan(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, p)
}

// readOrder reads an order in the plan as it was on screen.
func readOrder(w http.ResponseWriter, r *http.Request) (order app.Order, err error) {
	var in struct {
		ShopID      string     `json:"shopId"`
		Buyer       string     `json:"buyer"`
		Group       shop.Group `json:"group"`
		ShippingDKK *int64     `json:"shippingDkk"`
		Lines       []struct {
			ItemID   int64 `json:"itemId"`
			OfferID  int64 `json:"offerId"`
			Quantity int64 `json:"quantity"`
			UnitDKK  int64 `json:"unitDkk"`
		} `json:"lines"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return order, err
	}
	if in.ShippingDKK == nil {
		return order, &app.Error{Code: app.CodeInvalid, Message: "The order needs shippingDkk."}
	}
	order = app.Order{ShopID: in.ShopID, Buyer: in.Buyer, Group: in.Group, ShippingDKK: *in.ShippingDKK}
	for _, l := range in.Lines {
		order.Lines = append(order.Lines, app.OrderLine(l))
	}
	return order, nil
}

func (s *Server) buy(w http.ResponseWriter, r *http.Request) error {
	order, err := readOrder(w, r)
	if err != nil {
		return err
	}
	p, err := s.App.Buy(r.Context(), order)
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusCreated, map[string]any{"purchase": p})
}

// --- Sharing an order ---

func (s *Server) share(w http.ResponseWriter, r *http.Request) error {
	order, err := readOrder(w, r)
	if err != nil {
		return err
	}
	made, err := s.App.Share(r.Context(), order)
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusCreated, map[string]any{"share": made})
}

func (s *Server) shares(w http.ResponseWriter, r *http.Request) error {
	shares, err := s.App.Shares(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, map[string]any{"shares": shares})
}

func (s *Server) stopSharing(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.App.StopSharing(r.Context(), id); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) sharedOrder(w http.ResponseWriter, r *http.Request) error {
	order, err := s.App.SharedOrder(r.Context(), r.PathValue("token"))
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, order)
}

func (s *Server) sharedImage(w http.ResponseWriter, r *http.Request) error {
	line, err := strconv.Atoi(r.PathValue("line"))
	if err != nil {
		return &app.Error{Code: app.CodeNotFound, Message: "This was not found."}
	}
	contentType, data, err := s.App.SharedImage(r.Context(), r.PathValue("token"), line)
	if err != nil {
		return err
	}
	writeImage(w, contentType, data, "private, max-age=3600")
	return nil
}

func (s *Server) purchases(w http.ResponseWriter, r *http.Request) error {
	ps, err := s.App.Purchases(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, map[string]any{"purchases": ps})
}

func (s *Server) changePurchase(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Buyer *string `json:"buyer"`
		Lines []struct {
			ItemID  int64  `json:"itemId"`
			Project *int64 `json:"projectId"`
		} `json:"lines"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	change := app.PurchaseChange{Buyer: in.Buyer, Projects: map[int64]int64{}}
	for _, l := range in.Lines {
		change.Projects[l.ItemID] = 0
		if l.Project != nil {
			change.Projects[l.ItemID] = *l.Project
		}
	}
	p, err := s.App.ChangePurchase(r.Context(), id, change)
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, map[string]any{"purchase": p})
}

func (s *Server) undoPurchase(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.App.UndoPurchase(r.Context(), id); err != nil {
		return err
	}
	return done(w)
}

// --- Projects ---

func (s *Server) projects(w http.ResponseWriter, r *http.Request) error {
	ps, err := s.App.Projects(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, ps)
}

func (s *Server) addProject(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	p, created, err := s.App.AddProject(r.Context(), in.Name)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return writeJSON(w, r, status, p)
}

func (s *Server) renameProject(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.App.RenameProject(r.Context(), id, in.Name)
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.App.DeleteProject(r.Context(), id); err != nil {
		return err
	}
	return done(w)
}

// --- Settings ---

func (s *Server) settings(w http.ResponseWriter, r *http.Request) error {
	v, err := s.App.Settings(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, v)
}

func (s *Server) setShipping(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Fee      field[int64] `json:"shippingFeeDkk"`
		FreeFrom field[int64] `json:"freeShippingFromDkk"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if !in.Fee.set || !in.FreeFrom.set {
		return &app.Error{Code: app.CodeInvalid, Message: "Both shippingFeeDkk and freeShippingFromDkk are needed."}
	}
	v, err := s.App.SetShipping(r.Context(), r.PathValue("id"), in.Fee.v, in.FreeFrom.v)
	if err != nil {
		return err
	}
	return writeJSON(w, r, http.StatusOK, v)
}

func (s *Server) setKey(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Value string `json:"value"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Value == "" {
		return &app.Error{Code: app.CodeInvalid, Message: "The key is empty."}
	}
	if err := s.App.SetKey(r.Context(), r.PathValue("name"), in.Value); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) error {
	if err := s.App.SetKey(r.Context(), r.PathValue("name"), ""); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	contentType, data, err := s.App.Image(r.Context(), id)
	if err != nil {
		return err
	}
	// The picture behind an ID never changes. Only this browser may keep it.
	writeImage(w, contentType, data, "private, max-age=31536000, immutable")
	return nil
}

func writeImage(w http.ResponseWriter, contentType string, data []byte, cache string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", cache)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}
