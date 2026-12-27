package web

import (
	"net/http"
	"strconv"

	"github.com/mailrat/mailrat/internal/desktop"
)

func queryLimit(r *http.Request, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return def
	}
	return min(n, maxThreadLimit)
}

func (s *Server) routeContacts(mux *http.ServeMux) {
	a := s.app
	handle(mux, "GET /api/contacts", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.ListContacts(r.URL.Query().Get("accountId"))
	})
	handle(mux, "GET /api/contacts/search", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return a.SearchContacts(q.Get("accountId"), q.Get("q"), queryLimit(r, 8))
	})
	handle(mux, "GET /api/contacts/frequent", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.FrequentAddresses(r.URL.Query().Get("accountId"), queryLimit(r, 200))
	})
	handle(mux, "POST /api/contacts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[desktop.ContactItem](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if err := s.needCredentials(); err != nil {
			return nil, err
		}
		c, err := a.SaveContact(req)
		if err != nil {
			return nil, err
		}
		return c, nil
	})
	handle(mux, "DELETE /api/contacts", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := s.needCredentials(); err != nil {
			return nil, err
		}
		q := r.URL.Query()
		return nil, a.DeleteContact(q.Get("accountId"), q.Get("id"))
	})
}
