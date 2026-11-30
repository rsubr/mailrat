package ui

import (
	"strings"
	"testing"
)

// Gmail renders <p> with a default margin, so blank lines looked double-spaced.
// Lines must serialise as <div> and a blank line as <div><br></div>, like Gmail's own compose.
func TestToHTMLUsesDivPerLine(t *testing.T) {
	out := parseHTML("<div>one</div><div>two</div><div><br></div><div>three</div>").toHTML()
	if strings.Contains(out, "<p") {
		t.Fatalf("paragraph tags would get Gmail's default margins: %s", out)
	}
	want := "<div>one</div><div>two</div><div><br/></div><div>three</div>"
	if out != want {
		t.Errorf("got %s\nwant %s", out, want)
	}
}

// Lists and quotes carry the inline styles Gmail's own compose emits, so spacing matches.
func TestToHTMLGmailListAndQuoteStyles(t *testing.T) {
	out := parseHTML("<ul><li>a</li><li>b</li></ul><ol><li>c</li></ol><blockquote><div>q</div></blockquote>").toHTML()
	for _, want := range []string{
		`<ul style="margin-top: 0; margin-bottom: 0"><li style="margin-left: 15px">a</li>`,
		`<ol style="margin-top: 0; margin-bottom: 0"><li style="margin-left: 15px">c</li></ol>`,
		`<blockquote style="margin: 0 0 0 0.8ex; border-left: 1px solid #ccc; padding-left: 1ex">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

// The signature has no "-- " separator line in the HTML or plain-text parts.
func TestSignatureHasNoSeparator(t *testing.T) {
	d := parseHTML(composeHTML("<div>- Raja</div>", ""))
	if strings.Contains(d.toHTML(), "--") && strings.Contains(d.toHTML(), "<div>--") {
		t.Errorf("separator in html: %s", d.toHTML())
	}
	if got := d.plainText(); got != "\n- Raja" {
		t.Errorf("plain text %q", got)
	}
	if !strings.Contains(d.toHTML(), `<div class="gmail_signature"><div>- Raja</div></div>`) {
		t.Errorf("signature block lost: %s", d.toHTML())
	}
}

func TestSignatureGetsOneBlankLine(t *testing.T) {
	const sig = `<div class="gmail_signature">Me</div>`
	const want = `<div>hi</div><div><br/></div><div class="gmail_signature"><div>Me</div></div>`
	for name, tc := range map[string]struct{ in, want string }{
		"adds gap":    {"<div>hi</div>" + sig, want},
		"keeps blank": {"<div>hi</div><div><br></div>" + sig, want},
	} {
		got := parseHTML(tc.in).toHTML()
		if got != tc.want {
			t.Errorf("%s: got %q want %q", name, got, tc.want)
		}
	}
}
