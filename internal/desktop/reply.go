package desktop

import (
	"html"
	netmail "net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/mailrat/mailrat/internal/mail"
)

// QuoteOpen starts every reply/forward quote block.
const QuoteOpen = `<div class="gmail_quote">`

// GmailQuoteStyle is the blockquote style Gmail gives quoted text.
const GmailQuoteStyle = "margin:0 0 0 0.8ex;border-left:1px solid #ccc;padding-left:1ex"

// htmlTagRe matches real HTML markup, so plain text that merely contains "<"
// (like "a <b@c.com>") is not mistaken for HTML.
var htmlTagRe = regexp.MustCompile(`(?i)</?(html|head|body|div|p|br|span|table|tbody|tr|td|th|a|b|i|u|strong|em|ul|ol|li|h[1-6]|blockquote|img|font|center|pre|hr|style|meta)(\s[^>]*)?/?>|<!doctype|<!--`)

// IsHTML reports whether a message body is HTML rather than plain text.
func IsHTML(s string) bool { return htmlTagRe.MatchString(s) }

func prefixed(subject, prefix string) string {
	if strings.HasPrefix(strings.ToLower(subject), strings.ToLower(prefix)) {
		return subject
	}
	return prefix + subject
}

// quotedBody is the original message as sanitized HTML; plain text is escaped.
func quotedBody(m MessageItem) string {
	if IsHTML(m.Body) {
		return mail.SanitizeHTML(m.Body)
	}
	body := strings.TrimSpace(m.Body)
	if body == "" {
		body = m.Snippet
	}
	return strings.ReplaceAll(html.EscapeString(body), "\n", "<br>")
}

func quoteDate(m MessageItem) string {
	return time.UnixMilli(m.Date).Format("Mon, Jan 2, 2006 at 3:04 PM")
}

// QuoteHTML builds the Gmail-style quoted original used by reply.
func QuoteHTML(m MessageItem) string {
	attr := html.EscapeString(m.FromAddr) + " wrote:"
	if m.Date != 0 {
		attr = "On " + quoteDate(m) + ", " + attr
	}
	return QuoteOpen + `<div class="gmail_attr">` + attr + `</div><blockquote style="` + GmailQuoteStyle + `">` + quotedBody(m) + `</blockquote></div>`
}

// ForwardHTML builds the "Forwarded message" block used by forward.
func ForwardHTML(m MessageItem) string {
	var b strings.Builder
	b.WriteString(QuoteOpen + `<div class="gmail_attr">---------- Forwarded message ---------<br>`)
	b.WriteString("From: " + html.EscapeString(m.FromAddr) + "<br>")
	if m.Date != 0 {
		b.WriteString("Date: " + quoteDate(m) + "<br>")
	}
	b.WriteString("Subject: " + html.EscapeString(m.Subject) + "<br>")
	b.WriteString("To: " + html.EscapeString(m.ToAddr))
	if m.CcAddr != "" {
		b.WriteString("<br>Cc: " + html.EscapeString(m.CcAddr))
	}
	b.WriteString(`</div><br>` + quotedBody(m) + `</div>`)
	return b.String()
}

// ReplyDraft prefills a reply. own are the user's addresses (accounts and
// send-as aliases): they are never replied to, and replying to a message the
// user sent goes to its original recipients. With all, the other recipients
// of the original (To and Cc) are copied. The reply goes to the message's
// Reply-To when it has a usable one, else to its sender, and carries the
// thread's References chain.
func ReplyDraft(m MessageItem, all bool, own ...string) OutboundMsg {
	d := OutboundMsg{
		AccountID: m.AccountID,
		To:        m.FromAddr,
		Subject:   prefixed(m.Subject, "Re: "),
		Body:      QuoteHTML(m),
		InReplyTo: m.MessageID, // the RFC Message-ID, not Gmail's internal id; Gmail still threads by ThreadID
		ThreadID:  m.ThreadID,
	}
	d.References = strings.Join(mail.ReferencesFor(m.References, m.InReplyTo, m.MessageID), " ")
	mine := map[string]bool{}
	for _, o := range own {
		mine[addrKey(o)] = true
	}
	others := func(lists ...string) (out []string) {
		seen := map[string]bool{}
		for _, l := range lists {
			for _, a := range SplitAddrs(l) {
				if k := addrKey(a); !mine[k] && !seen[k] {
					seen[k] = true
					out = append(out, a)
				}
			}
		}
		return out
	}
	cc := m.ToAddr + "," + m.CcAddr
	if sentByMe := len(others(m.FromAddr)) == 0; sentByMe {
		d.To = joinComma(others(m.ToAddr))
		cc = m.CcAddr
		if d.To == "" { // a message to myself
			d.To = m.ToAddr
		}
	} else if rt := others(mail.ParseAddressList(m.ReplyTo)...); len(rt) > 0 {
		d.To = joinComma(rt) // a missing, malformed or all-mine Reply-To falls back to From
	}
	if all {
		for _, a := range others(d.To) {
			mine[addrKey(a)] = true // already addressed in To
		}
		d.Cc = joinComma(others(cc))
	}
	return d
}

// addrKey is the lower-cased bare address of a header address.
func addrKey(a string) string {
	if p, err := netmail.ParseAddress(a); err == nil {
		return strings.ToLower(p.Address)
	}
	return strings.ToLower(strings.TrimSpace(a))
}

// ForwardDraft prefills a forward of m, without its attachments.
func ForwardDraft(m MessageItem) OutboundMsg {
	return OutboundMsg{
		AccountID: m.AccountID,
		Subject:   prefixed(m.Subject, "Fwd: "),
		Body:      ForwardHTML(m),
	}
}

// SplitAddrs splits a header address list on commas that are outside quotes/brackets.
func SplitAddrs(s string) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	for i, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '<':
			depth++
		case r == '>':
			depth--
		case r == ',' && depth <= 0:
			if p := strings.TrimSpace(s[start:i]); p != "" {
				out = append(out, p)
			}
			start = i + 1
		}
	}
	if p := strings.TrimSpace(s[start:]); p != "" {
		out = append(out, p)
	}
	return out
}

func joinComma(p []string) string { return strings.Join(p, ", ") }
