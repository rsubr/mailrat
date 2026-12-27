package desktop

import (
	"testing"
)

func TestCheckAttachmentsAndEqual(t *testing.T) {
	small := []OutAttachment{{Filename: "a", Data: []byte("x")}}
	if err := CheckAttachments(small, 100); err != nil {
		t.Fatal(err)
	}
	if err := CheckAttachments(append(small, OutAttachment{Data: make([]byte, 20<<20)}), 0); err == nil {
		t.Fatal("over limit accepted")
	}
	a, b := OutboundMsg{To: "x", Attachments: small}, OutboundMsg{To: "x", Attachments: []OutAttachment{{Filename: "a", Data: []byte("x")}}}
	if !a.Equal(b) {
		t.Error("equal msgs differ")
	}
	b.Attachments[0].Data = []byte("y")
	if a.Equal(b) || a.Equal(OutboundMsg{To: "x"}) {
		t.Error("different msgs equal")
	}
}
