package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/mailrat/mailrat/internal/desktop"
	"github.com/mailrat/mailrat/internal/mail/darkmode"
)

const maxThreadLimit = 5000

type messageRef struct {
	AccountID string `json:"accountId"`
	MessageID string `json:"messageId"`
}

type threadRef struct {
	AccountID string `json:"accountId"`
	ThreadID  string `json:"threadId"`
}

// needCredentials guards the backend calls that talk to Google.
func (s *Server) needCredentials() error {
	if !s.app.HasCredentials() {
		return badRequest("no accounts configured")
	}
	return nil
}

// action registers a POST whose body is T and that returns nothing.
func action[T any](mux *http.ServeMux, pattern string, fn func(T) error) {
	handle(mux, pattern, func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[T](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		return nil, fn(req)
	})
}

func (s *Server) threads(_ http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	account, label, search, filter := q.Get("accountId"), q.Get("labelId"), strings.TrimSpace(q.Get("q")), q.Get("filter")
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, offset = min(max(limit, 0), maxThreadLimit), max(offset, 0)
	if label == "" {
		label = "INBOX"
	}
	switch filter {
	case "", "all":
	case "unread", "starred", "attachments":
		return s.app.FilterThreads(filter, account, label, search, limit, offset)
	default:
		return nil, badRequest("unknown filter %q", filter)
	}
	if search != "" {
		return s.app.SearchInbox(search, limit)
	}
	if limit == 0 {
		limit = 60
	}
	if label == "INBOX" {
		return s.app.GetInbox(account, limit, offset)
	}
	return s.app.GetLabelThreads(account, label, limit, offset)
}

var linkRe = regexp.MustCompile(`https?://[^\s<>"]+`)

// plainHTML renders a plain-text body: escaped, line breaks kept, links made.
func plainHTML(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<div style="white-space:pre-wrap;overflow-wrap:anywhere">`)
	last := 0
	for _, m := range linkRe.FindAllStringIndex(text, -1) {
		link := strings.TrimRight(text[m[0]:m[1]], ".,;:!?)]}'")
		esc := html.EscapeString(link)
		b.WriteString(html.EscapeString(text[last:m[0]]) + `<a href="` + esc + `">` + esc + `</a>`)
		last = m[0] + len(link)
	}
	b.WriteString(html.EscapeString(text[last:]) + `</div>`)
	return b.String()
}

// displayBody is a message body ready for the client to sanitise and frame.
func (s *Server) displayBody(m desktop.MessageItem, dark, loadImages bool) (messageBody, error) {
	out, images := m.Body, messageBody{}
	if !desktop.IsHTML(out) {
		out = plainHTML(out)
	} else {
		ids := s.app.ContentIDs(m.AccountID, m.ID, out)
		out = desktop.RewriteCIDs(out, func(cid string) string {
			if ids[cid] == "" {
				return ""
			}
			return "/api/attachment?" + url.Values{"accountId": {m.AccountID}, "messageId": {m.ID},
				"attachmentId": {ids[cid]}, "disposition": {"inline"}}.Encode()
		})
		var err error
		if images, err = s.withImages(m, out, loadImages); err != nil {
			return images, err
		}
		out = images.HTML
	}
	if dark && out != "" {
		res, err := darkmode.Adapt(out, darkmode.Theme{
			Background: rgb(0x2d, 0x2e, 0x30), Foreground: rgb(0xe3, 0xe3, 0xe3), Accent: rgb(0x5a, 0xa9, 0xff),
		})
		if err == nil {
			out = res.HTML
		}
	}
	images.HTML = out
	return images, nil
}

func (s *Server) routeMail(mux *http.ServeMux) {
	a := s.app
	handle(mux, "GET /api/threads", s.threads)
	handle(mux, "POST /api/threads/older", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			AccountID string `json:"accountId"`
			LabelID   string `json:"labelId"`
		}](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if req.LabelID == "" {
			req.LabelID = "INBOX"
		}
		n, err := a.LoadOlder(req.AccountID, req.LabelID)
		if err != nil {
			return nil, err
		}
		return map[string]int{"added": n}, nil
	})
	handle(mux, "GET /api/thread", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return a.GetThread(q.Get("accountId"), q.Get("threadId"))
	})
	handle(mux, "GET /api/message", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return a.GetMessage(q.Get("accountId"), q.Get("messageId"))
	})
	handle(mux, "GET /api/message/headers", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return a.GetMessageHeaders(q.Get("accountId"), q.Get("messageId"))
	})
	handle(mux, "GET /api/message/body", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		m, err := a.GetMessage(q.Get("accountId"), q.Get("messageId"))
		if err != nil {
			return nil, err
		}
		return s.displayBody(m, q.Get("theme") == "dark", q.Get("load") == "1")
	})

	action(mux, "POST /api/messages/read", func(m messageRef) error { return a.MarkMessageRead(m.AccountID, m.MessageID) })
	action(mux, "POST /api/messages/unread", func(m messageRef) error { return a.MarkMessageUnread(m.AccountID, m.MessageID) })
	action(mux, "POST /api/threads/trash", func(t threadRef) error { return a.TrashThread(t.AccountID, t.ThreadID) })
	action(mux, "POST /api/threads/untrash", func(t threadRef) error { return a.UndoTrashThread(t.AccountID, t.ThreadID) })
	action(mux, "POST /api/threads/archive", func(t threadRef) error { return a.ArchiveThread(t.AccountID, t.ThreadID) })
	action(mux, "POST /api/threads/spam", func(t threadRef) error { return a.MarkThreadSpam(t.AccountID, t.ThreadID) })
	action(mux, "POST /api/threads/not-spam", func(t threadRef) error { return a.MarkThreadNotSpam(t.AccountID, t.ThreadID) })
	action(mux, "POST /api/threads/label", func(req struct {
		AccountID string `json:"accountId"`
		ThreadID  string `json:"threadId"`
		LabelID   string `json:"labelId"`
		On        bool   `json:"on"`
	}) error {
		if req.LabelID == "" {
			return badRequest("labelId is required")
		}
		return a.SetThreadLabel(req.AccountID, req.ThreadID, req.LabelID, req.On)
	})

	handle(mux, "GET /api/labels", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.GetLabels(r.URL.Query().Get("accountId"))
	})
	handle(mux, "POST /api/labels", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			AccountID string `json:"accountId"`
			Name      string `json:"name"`
		}](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Name) == "" {
			return nil, badRequest("name is required")
		}
		if err := s.needCredentials(); err != nil {
			return nil, err
		}
		return a.CreateLabel(req.AccountID, strings.TrimSpace(req.Name))
	})
	handle(mux, "GET /api/labels/unread", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.GetLabelUnreadCounts(r.URL.Query().Get("accountId"))
	})

	handle(mux, "POST /api/sync", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[accountRef](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		go func() { _ = a.Sync(req.AccountID) }() // progress and errors arrive as events
		return accepted{}, nil
	})
	handle(mux, "GET /api/errors", func(http.ResponseWriter, *http.Request) (any, error) {
		return a.GetAPIErrors(), nil
	})
	handle(mux, "DELETE /api/errors", func(http.ResponseWriter, *http.Request) (any, error) {
		a.ClearAPIErrors()
		return nil, nil
	})
}
