package web

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mailrat/mailrat/internal/desktop"
)

const uploadMaxAge = 24 * time.Hour

type upload struct {
	Filename, MIMEType string
	Size               int64
	Account            string // whose mail or draft uses it; "" until known
}

// uploads holds attachment files sent ahead of a message. The index lives in
// memory: after a restart the browser is told to upload again.
type uploads struct {
	dir string
	mu  sync.Mutex
	m   map[string]upload
}

func newUploads(dataDir string) (*uploads, error) {
	u := &uploads{dir: filepath.Join(dataDir, "uploads"), m: map[string]upload{}}
	if err := os.MkdirAll(u.dir, 0700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(u.dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > uploadMaxAge {
			_ = os.Remove(filepath.Join(u.dir, e.Name()))
		}
	}
	return u, nil
}

// attachment is an uploaded file in a compose message. Requests use UploadID
// only; there is deliberately no way to name a file on the server.
type attachment struct {
	UploadID string
	Filename string
	MIMEType string
	Size     int64
}

func (u *uploads) add(account, filename, mimeType string, data []byte) (attachment, error) {
	id := randomHex(16)
	filename = filepath.Base(strings.ReplaceAll(filename, `\`, "/"))
	if filename == "." || filename == "/" {
		filename = "attachment"
	}
	if mt, _, err := mime.ParseMediaType(mimeType); err != nil || mt == "application/octet-stream" {
		if byExt := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); byExt != "" {
			mimeType = byExt
		}
	}
	up := upload{filename, mimeType, int64(len(data)), account}
	u.mu.Lock()
	defer u.mu.Unlock() // purge must not see the file before its index entry
	if err := os.WriteFile(filepath.Join(u.dir, id), data, 0600); err != nil {
		return attachment{}, err
	}
	u.m[id] = up
	return attachment{id, up.Filename, up.MIMEType, up.Size}, nil
}

// read loads an upload for account, which then owns it. Only IDs in the index
// reach the file system.
func (u *uploads) read(account, id string) (desktop.OutAttachment, error) {
	u.mu.Lock()
	up, ok := u.m[id]
	if ok {
		up.Account = account
		u.m[id] = up
	}
	u.mu.Unlock()
	gone := httpError{http.StatusConflict, "an attachment is no longer on the server; add it again"}
	if !ok {
		return desktop.OutAttachment{}, gone
	}
	data, err := os.ReadFile(filepath.Join(u.dir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return desktop.OutAttachment{}, gone
	}
	return desktop.OutAttachment{Filename: up.Filename, MIMEType: up.MIMEType, Size: up.Size, Data: data}, err
}

func (u *uploads) remove(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, ok := u.m[id]; ok {
		delete(u.m, id)
		_ = os.Remove(filepath.Join(u.dir, id))
	}
}

// purge deletes the account's files, and those left by an earlier run, whose
// owner is unknown and which can no longer be read.
func (u *uploads) purge(account string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	entries, err := os.ReadDir(u.dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if up, ok := u.m[e.Name()]; ok && up.Account != account {
			continue
		}
		delete(u.m, e.Name())
		if err := os.Remove(filepath.Join(u.dir, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// composeMsg is desktop.OutboundMsg as the browser sees it. Requests are never
// decoded into OutboundMsg itself, whose attachments may name server files.
type composeMsg struct {
	AccountID   string
	To          string
	Cc          string
	Bcc         string
	Subject     string
	Body        string
	InReplyTo   string
	References  string
	ThreadID    string
	DraftID     string
	Attachments []attachment
}

func (s *Server) outbound(m composeMsg) (desktop.OutboundMsg, error) {
	out := desktop.OutboundMsg{AccountID: m.AccountID, To: m.To, Cc: m.Cc, Bcc: m.Bcc, Subject: m.Subject,
		Body: m.Body, InReplyTo: m.InReplyTo, References: m.References, ThreadID: m.ThreadID, DraftID: m.DraftID}
	var total int64
	for _, a := range m.Attachments {
		att, err := s.uploads.read(m.AccountID, a.UploadID)
		if err != nil {
			return out, err
		}
		if total += att.Size; total > desktop.MaxAttachmentBytes { // also stops one file listed many times
			return out, httpError{http.StatusRequestEntityTooLarge, "attachments are too large"}
		}
		out.Attachments = append(out.Attachments, att)
	}
	return out, nil
}

// compose turns a prefill or reopened draft into the browser's form, turning
// attachment bytes into uploads.
func (s *Server) compose(m desktop.OutboundMsg) (composeMsg, error) {
	out := composeMsg{AccountID: m.AccountID, To: m.To, Cc: m.Cc, Bcc: m.Bcc, Subject: m.Subject,
		Body: m.Body, InReplyTo: m.InReplyTo, References: m.References, ThreadID: m.ThreadID, DraftID: m.DraftID,
		Attachments: []attachment{}}
	for _, a := range m.Attachments {
		up, err := s.uploads.add(m.AccountID, a.Filename, a.MIMEType, a.Data)
		if err != nil {
			return out, err
		}
		out.Attachments = append(out.Attachments, up)
	}
	return out, nil
}

// ownAddresses are the user's account and send-as addresses.
func (s *Server) ownAddresses() ([]string, error) {
	accs, err := s.app.GetAccounts()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, acc := range accs {
		out = append(append(out, acc.Email), s.app.Aliases(acc.ID)...)
	}
	return out, nil
}

func (s *Server) prefill(_ http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	mode := q.Get("mode")
	if mode != "reply" && mode != "reply-all" && mode != "forward" {
		return nil, badRequest("mode must be reply, reply-all or forward")
	}
	m, err := s.app.GetMessage(q.Get("accountId"), q.Get("messageId"))
	if err != nil {
		return nil, err
	}
	var inlined map[string]bool
	if desktop.IsHTML(m.Body) {
		m.Body, inlined = s.app.InlineCIDImages(m.AccountID, m.ID, m.Body)
	}
	var d desktop.OutboundMsg
	if mode == "forward" {
		d = desktop.ForwardDraft(m)
		for _, at := range m.Attachments {
			if inlined[at.AttachmentID] {
				continue
			}
			data, err := s.app.GetAttachmentData(m.AccountID, m.ID, at.AttachmentID)
			if err != nil {
				return nil, err
			}
			d.Attachments = append(d.Attachments, desktop.OutAttachment{Filename: at.Name, MIMEType: at.MimeType, Data: data.Data})
		}
	} else {
		own, err := s.ownAddresses()
		if err != nil {
			return nil, err
		}
		d = desktop.ReplyDraft(m, mode == "reply-all", own...)
	}
	return s.compose(d)
}

func (s *Server) routeCompose(mux *http.ServeMux) {
	a := s.app
	handle(mux, "POST /api/uploads", func(w http.ResponseWriter, r *http.Request) (any, error) {
		data, name, ctype, err := formFile(w, r, desktop.MaxAttachmentBytes)
		if err != nil {
			return nil, err
		}
		if err := desktop.CheckAttachments([]desktop.OutAttachment{{Data: data}}, 0); err != nil {
			return nil, httpError{http.StatusRequestEntityTooLarge, err.Error()}
		}
		return s.uploads.add("", name, ctype, data)
	})
	handle(mux, "DELETE /api/uploads", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		s.uploads.remove(r.URL.Query().Get("id"))
		return nil, nil
	})
	handle(mux, "GET /api/compose/prefill", s.prefill)

	handle(mux, "POST /api/drafts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			LocalID string     `json:"localId"`
			Msg     composeMsg `json:"msg"`
		}](w, r, draftLimit)
		if err != nil {
			return nil, err
		}
		msg, err := s.outbound(req.Msg)
		if err != nil {
			return nil, err
		}
		id, err := a.SaveDraft(req.LocalID, msg)
		if err != nil {
			return nil, err
		}
		return map[string]string{"localId": id}, nil
	})
	handle(mux, "POST /api/drafts/open", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[messageRef](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if err := s.needCredentials(); err != nil {
			return nil, err
		}
		d, err := a.OpenDraft(req.AccountID, req.MessageID)
		if err != nil {
			return nil, err
		}
		return s.compose(d)
	})
	handle(mux, "DELETE /api/drafts", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return nil, a.DiscardDraft(q.Get("accountId"), q.Get("localId"))
	})
	handle(mux, "POST /api/send", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[composeMsg](w, r, draftLimit)
		if err != nil {
			return nil, err
		}
		msg, err := s.outbound(req)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(msg.To+msg.Cc+msg.Bcc) == "" {
			return nil, badRequest("add at least one recipient")
		}
		if err := desktop.CheckAttachments(msg.Attachments, 0); err != nil {
			return nil, httpError{http.StatusRequestEntityTooLarge, err.Error()}
		}
		if err := s.needCredentials(); err != nil {
			return nil, err
		}
		if err := a.SendMessage(msg); err != nil {
			return nil, err
		}
		if msg.DraftID != "" {
			_ = a.DiscardDraft(msg.AccountID, msg.DraftID) // the mail is sent: never report failure now
		}
		for _, att := range req.Attachments {
			s.uploads.remove(att.UploadID)
		}
		return nil, nil
	})
}
