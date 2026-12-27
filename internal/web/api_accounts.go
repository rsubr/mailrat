package web

import (
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/mailrat/mailrat/internal/desktop"
)

const credentialsLimit = 64 << 10

type accountRef struct {
	AccountID string `json:"accountId"`
}

// formFile reads the "file" field of a multipart request into memory.
func formFile(w http.ResponseWriter, r *http.Request, limit int64) (data []byte, name, ctype string, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit+64<<10) // room for the multipart envelope
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return nil, "", "", badRequest("missing file: %v", err)
	}
	defer func() {
		_ = f.Close()
		_ = r.MultipartForm.RemoveAll()
	}()
	if hdr.Size > limit {
		return nil, "", "", httpError{http.StatusRequestEntityTooLarge, "file is too large"}
	}
	data, err = io.ReadAll(f)
	return data, hdr.Filename, hdr.Header.Get("Content-Type"), err
}

// redirectURL completes a pasted redirect address. A bare code is refused: its
// state cannot be checked.
func redirectURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "127.0.0.1:") || strings.HasPrefix(s, "localhost:") {
		s = "http://" + s
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return "", badRequest("paste the whole address from the browser, starting with http://127.0.0.1")
	}
	return s, nil
}

func (s *Server) routeAccounts(mux *http.ServeMux) {
	a := s.app
	handle(mux, "GET /api/credentials", func(http.ResponseWriter, *http.Request) (any, error) {
		return map[string]bool{"hasCredentials": a.HasCredentials()}, nil
	})
	handle(mux, "POST /api/credentials", func(w http.ResponseWriter, r *http.Request) (any, error) {
		data, _, _, err := formFile(w, r, credentialsLimit)
		if err != nil {
			return nil, err
		}
		f, err := os.CreateTemp("", "mailrat-credentials-*.json")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		if err := a.ImportCredentials(f.Name()); err != nil {
			return nil, badRequest("%v", err)
		}
		return nil, nil
	})

	handle(mux, "POST /api/login", func(http.ResponseWriter, *http.Request) (any, error) {
		u, err := a.BeginLogin()
		if err != nil {
			return nil, badRequest("%v", err)
		}
		return map[string]string{"authUrl": u}, nil
	})
	handle(mux, "POST /api/login/code", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			RedirectURL string `json:"redirectUrl"`
		}](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		u, err := redirectURL(req.RedirectURL)
		if err != nil {
			return nil, err
		}
		if err := a.SubmitLoginCode(u); err != nil {
			return nil, badRequest("%v", err)
		}
		return nil, nil
	})
	handle(mux, "DELETE /api/login", func(http.ResponseWriter, *http.Request) (any, error) {
		a.CancelLogin()
		return nil, nil
	})

	handle(mux, "GET /api/accounts", func(http.ResponseWriter, *http.Request) (any, error) {
		return a.GetAccounts()
	})
	handle(mux, "PATCH /api/accounts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			AccountID string `json:"accountId"`
			Name      string `json:"name"`
		}](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		return nil, a.RenameAccount(req.AccountID, req.Name)
	})
	handle(mux, "DELETE /api/accounts", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id := r.URL.Query().Get("accountId")
		if id == "" {
			return nil, badRequest("accountId is required")
		}
		revoke := r.URL.Query().Get("revoke") == "1"
		var revoked bool
		var err error
		if revoke {
			revoked, err = a.RemoveAccountAndRevoke(id)
		} else {
			err = a.RemoveAccount(id)
		}
		if err == nil {
			err = s.uploads.purge(id)
		}
		if err != nil {
			return nil, err
		}
		return map[string]bool{"revokeFailed": revoke && !revoked}, nil
	})
	handle(mux, "POST /api/accounts/refetch", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[accountRef](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if req.AccountID == "" {
			return nil, badRequest("accountId is required")
		}
		return nil, a.RefetchAccount(req.AccountID)
	})
	handle(mux, "GET /api/accounts/settings", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.GetAccountSettings(r.URL.Query().Get("accountId"))
	})
	handle(mux, "PUT /api/accounts/settings", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[desktop.AccountSettingsItem](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		return nil, a.SetAccountSettings(req)
	})
	handle(mux, "GET /api/accounts/signature", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return map[string]string{"signature": a.Signature(q.Get("accountId"), q.Get("from"))}, nil
	})
	handle(mux, "GET /api/accounts/aliases", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Aliases(r.URL.Query().Get("accountId")), nil
	})

	handle(mux, "GET /api/settings", func(http.ResponseWriter, *http.Request) (any, error) {
		return a.GetGlobalSettings()
	})
	handle(mux, "PUT /api/settings", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[desktop.GlobalSettingsItem](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		return nil, a.SetGlobalSettings(req)
	})
	handle(mux, "GET /api/sync-configs", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		v, err := a.GetSyncConfigs(r.URL.Query().Get("accountId"))
		return v, err
	})
	handle(mux, "PUT /api/sync-configs", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			AccountID string                 `json:"accountId"`
			Item      desktop.SyncConfigItem `json:"item"`
		}](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if err := a.SetSyncConfig(req.AccountID, req.Item); err != nil {
			return nil, badRequest("%v", err)
		}
		return nil, nil
	})
}
