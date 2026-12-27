package gmail

import (
	"testing"

	gmailv1 "google.golang.org/api/gmail/v1"
)

func TestParseMessageMetaHeaderCase(t *testing.T) {
	var hs []*gmailv1.MessagePartHeader
	for name, v := range map[string]string{"FROM": "a@x", "TO": "b@x", "CC": "c@x", "bcc": "d@x", "reply-to": "e@x"} {
		hs = append(hs, &gmailv1.MessagePartHeader{Name: name, Value: v})
	}
	m := parseMessageMeta(&gmailv1.Message{Payload: &gmailv1.MessagePart{Headers: hs}})
	if m.From != "a@x" || m.To != "b@x" || m.Cc != "c@x" || m.Bcc != "d@x" || m.ReplyTo != "e@x" {
		t.Fatalf("%+v", m)
	}
}
