package gmail

import (
	"testing"

	gmailv1 "google.golang.org/api/gmail/v1"
)

func TestCollectInlineImages(t *testing.T) {
	cid := []*gmailv1.MessagePartHeader{{Name: "Content-Id", Value: "<a@b>"}}
	got := extractAttachments(&gmailv1.MessagePart{Parts: []*gmailv1.MessagePart{
		{MimeType: "text/html", Headers: cid, Body: &gmailv1.MessagePartBody{}},
		{MimeType: "image/png", Headers: cid, Body: &gmailv1.MessagePartBody{Data: "UE5H"}},
		{MimeType: "image/png", Body: &gmailv1.MessagePartBody{Data: "UE5H"}},
	}})
	if len(got) != 1 || got[0].ContentID != "a@b" || got[0].AttachmentID != "cid:a@b" || got[0].Name != "" || string(got[0].InlineData) != "PNG" {
		t.Fatalf("%+v", got)
	}
}
