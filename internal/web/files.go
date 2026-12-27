package web

import (
	"image/color"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

func rgb(r, g, b uint8) color.Color { return color.NRGBA{r, g, b, 0xff} }

// inlineTypes may be shown in the page; anything else is only downloaded, so
// that mail cannot run HTML or SVG on this origin.
var inlineTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "application/pdf": true,
}

func (s *Server) attachment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	account, message, id := q.Get("accountId"), q.Get("messageId"), q.Get("attachmentId")
	info, ok := s.app.AttachmentInfo(account, message, id)
	if !ok {
		writeError(w, http.StatusNotFound, "no such attachment")
		return
	}
	data, err := s.app.GetAttachmentData(account, message, id)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	ctype, _, err := mime.ParseMediaType(info.MimeType)
	if err != nil || strings.Contains(ctype, "html") || strings.Contains(ctype, "svg") || strings.Contains(ctype, "xml") {
		ctype = "application/octet-stream"
	}
	disposition := "attachment"
	csp := "default-src 'none'; sandbox"
	if q.Get("disposition") == "inline" && inlineTypes[ctype] {
		disposition = "inline"
		csp = "default-src 'none'; frame-ancestors 'self'"
		if ctype == "application/pdf" { // the browser's PDF viewer breaks under default-src
			csp = "frame-ancestors 'self'"
		}
	}
	name := info.Name
	if name == "" {
		name = "image"
	}
	cd := mime.FormatMediaType(disposition, map[string]string{"filename": name})
	if cd == "" {
		cd = disposition
	}
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", cd)
	h.Set("Content-Length", strconv.Itoa(len(data.Data)))
	_, _ = w.Write(data.Data)
}
