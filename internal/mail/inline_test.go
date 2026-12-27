package mail

import (
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"strings"
	"testing"
)

func TestDataImagesBecomeRelatedParts(t *testing.T) {
	msg := OutboundMessage{From: "a@x.com", To: "b@x.com", Subject: "s",
		Body:        `<div>hi<img src="data:image/png;base64,iVBORw0KGgo=" width="10"></div>`,
		Attachments: []Attachment{{Filename: "f.txt", Data: []byte("x")}}}
	raw, err := buildMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	m, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	var htmlPart, cid string
	var walk func(ctype string, r io.Reader)
	walk = func(ctype string, r io.Reader) {
		mt, params, err := mime.ParseMediaType(ctype)
		if err != nil {
			t.Fatal(err)
		}
		types = append(types, mt)
		if !strings.HasPrefix(mt, "multipart/") {
			if mt == "text/html" {
				b, _ := io.ReadAll(r)
				htmlPart = string(b)
			}
			return
		}
		mr := multipart.NewReader(r, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if id := p.Header.Get("Content-ID"); id != "" {
				cid = strings.Trim(id, "<>")
			}
			walk(p.Header.Get("Content-Type"), p)
		}
	}
	walk(m.Header.Get("Content-Type"), m.Body)
	want := "multipart/mixed multipart/alternative text/plain multipart/related text/html image/png text/plain"
	if got := strings.Join(types, " "); got != want {
		t.Fatalf("parts = %s", got)
	}
	if cid == "" || !strings.Contains(htmlPart, `src="cid:`+cid+`"`) || strings.Contains(htmlPart, "data:image") {
		t.Fatalf("cid %q not referenced by %q", cid, htmlPart)
	}
}

func TestSanitizeKeepsTableSizing(t *testing.T) {
	out := SanitizeHTML(`<table width="100%" cellpadding="0" bgcolor="#ffffff" onclick="x()"><tr><td colspan="2" width="x&quot;y" style="width: 10px; position: fixed">a</td></tr></table>`)
	for _, want := range []string{`width="100%"`, `cellpadding="0"`, `bgcolor="#ffffff"`, `colspan="2"`, `style="width: 10px"`} {
		if !strings.Contains(out, want) {
			t.Errorf("lost %s in %s", want, out)
		}
	}
	for _, bad := range []string{"onclick", "position", `x&#34;y`} {
		if strings.Contains(out, bad) {
			t.Errorf("kept %s in %s", bad, out)
		}
	}
}
