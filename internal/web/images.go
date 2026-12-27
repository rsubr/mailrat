package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/mailrat/mailrat/internal/desktop"
	"github.com/mailrat/mailrat/internal/imageproxy"
)

// openWait is the longest opening a message waits for images not yet cached.
const openWait = 2500 * time.Millisecond

// imageLevel is how to fetch under a setting; asked means the user clicked to
// load. Only the Always setting uses original addresses. Zero: do not load.
func imageLevel(mode string, asked bool) imageproxy.Level {
	switch {
	case mode == desktop.ImagesAlways:
		return imageproxy.Original
	case mode == desktop.ImagesOff && !asked:
		return 0
	}
	return imageproxy.Secure
}

// loadWait outlasts the fetcher's limit for one image.
const loadWait = 12 * time.Second

type messageBody struct {
	HTML   string `json:"html"`
	Held   int    `json:"held"`   // images blocked or not yet loaded
	Action string `json:"action"` // the button to offer: "" or "load"
	Junk   bool   `json:"junk"`   // Spam or Trash: images are never loaded
}

// imageEpoch is taken before fetching a message's images. For a removed account
// it returns one the proxy refuses, so nothing is cached for it again.
func (s *Server) imageEpoch(accountID string) uint64 {
	epoch := s.images.Epoch()
	if !s.app.HasAccount(accountID) {
		return epoch - 1
	}
	return epoch
}

// imageStatus is what to show for an address fetched at level (0: not loading).
func (s *Server) imageStatus(u string, level imageproxy.Level) imageproxy.Status {
	if level != 0 {
		if st := s.images.Status(u); st != imageproxy.Held {
			return st
		}
	}
	switch {
	case level == imageproxy.Original && s.images.Failed(u, imageproxy.Original):
		return imageproxy.Failed
	case level != imageproxy.Original && s.images.Failed(u, imageproxy.Secure):
		return imageproxy.Insecure
	}
	return imageproxy.Held
}

// loadImage fetches one image of a stored message, on the user's click.
func (s *Server) loadImage(w http.ResponseWriter, r *http.Request) (any, error) {
	req, err := body[struct {
		AccountID string `json:"accountId"`
		MessageID string `json:"messageId"`
		Key       string `json:"k"`
	}](w, r, jsonLimit)
	if err != nil {
		return nil, err
	}
	m, err := s.app.GetMessage(req.AccountID, req.MessageID)
	if err != nil {
		return nil, err
	}
	if s.app.ImagesForbidden(m.AccountID, m.ID) {
		return nil, httpError{http.StatusForbidden, "images are blocked for this message"}
	}
	doc, err := imageproxy.Parse(m.Body)
	if err != nil {
		return nil, err
	}
	u, ok := doc.Find(req.Key)
	if !ok {
		return nil, httpError{http.StatusNotFound, "no such image"}
	}
	gs, _ := s.app.GetGlobalSettings()
	level := imageLevel(gs.ImageMode, true)
	s.images.Load(s.imageEpoch(m.AccountID), []string{u}, level, s.app.Recipients(m.AccountID, m.ID), loadWait)
	state := map[imageproxy.Status]string{imageproxy.Held: "click", imageproxy.Cached: "ok", imageproxy.Blank: "blank",
		imageproxy.Insecure: "insecure", imageproxy.Failed: "failed"}
	return map[string]string{"state": state[s.imageStatus(u, level)]}, nil
}

// withImages points the external images of a message body at the cache,
// fetching what the setting allows. On any failure the images are left out.
func (s *Server) withImages(m desktop.MessageItem, html string, asked bool) (messageBody, error) {
	doc, err := imageproxy.Parse(html)
	if err != nil {
		return messageBody{}, err
	}
	gs, _ := s.app.GetGlobalSettings()
	out := messageBody{Junk: s.app.ImagesForbidden(m.AccountID, m.ID)}
	level := imageLevel(gs.ImageMode, asked)
	if out.Junk {
		level = 0
	}
	if level != 0 && len(doc.URLs) > 0 {
		s.images.Load(s.imageEpoch(m.AccountID), doc.URLs, level, s.app.Recipients(m.AccountID, m.ID), openWait)
	}
	out.HTML, out.Held, err = doc.Render(func(u string) imageproxy.Status {
		if out.Junk {
			return imageproxy.Blocked
		}
		return s.imageStatus(u, level)
	})
	if out.Held > 0 && !out.Junk && !asked && gs.ImageMode == desktop.ImagesOff {
		out.Action = "load"
	}
	return out, err
}

// image serves a cached image. It never fetches, and only the body and
// prefetch paths, which read stored messages, fill the cache.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	data, ctype, ok := s.images.Read(r.URL.Query().Get("k"))
	if !ok {
		writeError(w, http.StatusNotFound, "no such image")
		return
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

// wakePrefetch asks for a prefetch pass without waiting for it.
func (s *Server) wakePrefetch() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// prefetchLoop fetches the images of new mail apart from sync, so that the
// sender's "opened" signal does not follow the user's opening it.
func (s *Server) prefetchLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			s.prefetch(ctx)
		}
	}
}

func (s *Server) prefetch(ctx context.Context) {
	if s.app.Ready() != nil {
		return
	}
	msgs, err := s.app.ImagePrefetchQueue(500)
	if err != nil {
		return
	}
	for _, m := range msgs {
		if ctx.Err() != nil {
			return
		}
		epoch := s.imageEpoch(m.AccountID)
		gs, _ := s.app.GetGlobalSettings()
		level := imageLevel(gs.ImageMode, false)
		// Skipped mail leaves the queue too: it loads when opened, if allowed then.
		if level != 0 && !s.app.ImagesForbidden(m.AccountID, m.ID) && !s.app.IsOutgoing(m.AccountID, m.ID) {
			full, err := s.app.GetMessage(m.AccountID, m.ID) // downloads the body if needed
			if err != nil {
				continue // try again after the next sync
			}
			if desktop.IsHTML(full.Body) {
				// Checked again: the download takes long enough to be moved to Spam.
				if doc, err := imageproxy.Parse(full.Body); err == nil && !s.app.ImagesForbidden(m.AccountID, m.ID) {
					s.images.Prefetch(ctx, epoch, doc.URLs, level, s.app.Recipients(m.AccountID, m.ID))
				}
			}
		}
		if ctx.Err() == nil && epoch == s.images.Epoch() { // else not fetched: retry
			_ = s.app.MarkImagesPrefetched(m.AccountID, m.ID)
		}
	}
}
