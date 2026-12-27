package mail

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
)

// inlineImage is an image referenced from the HTML body by Content-ID.
type inlineImage struct {
	cid, mimeType string
	data          []byte
}

// dataImageRe matches a base64 data: image source as SanitizeHTML renders it.
var dataImageRe = regexp.MustCompile(`(<img\b[^>]*?\ssrc=")data:(image/(?:png|jpeg|gif|webp|bmp));base64,([A-Za-z0-9+/=\s]+)"`)

func isHTMLBody(body string) bool { return strings.HasPrefix(strings.TrimSpace(body), "<") }

// extractImages replaces data: image sources in sanitised HTML with cid:
// references and returns the images. One that does not decode stays as it is.
func extractImages(body string) (string, []inlineImage) {
	var images []inlineImage
	seen := map[string]string{} // payload -> cid
	out := dataImageRe.ReplaceAllStringFunc(body, func(m string) string {
		p := dataImageRe.FindStringSubmatch(m)
		cid := seen[p[3]]
		if cid == "" {
			data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(p[3]), ""))
			if err != nil {
				return m
			}
			cid = fmt.Sprintf("img%x@mailrat", randSuffix())
			seen[p[3]] = cid
			images = append(images, inlineImage{cid: cid, mimeType: p[2], data: data})
		}
		return p[1] + "cid:" + cid + `"`
	})
	return out, images
}

// writeRelated writes a multipart/related part (with its opening boundary line)
// holding the HTML and the images it refers to. The images carry no filename,
// so readers do not list them as attachments.
func writeRelated(b *strings.Builder, outer, htmlBody string, images []inlineImage) {
	boundary := fmt.Sprintf("mailrat_related_%x", randSuffix())
	b.WriteString("--" + outer + "\r\n")
	b.WriteString(fmt.Sprintf("Content-Type: multipart/related; boundary=%q\r\n\r\n", boundary))
	writePart(b, boundary, "text/html", htmlBody)
	for _, img := range images {
		b.WriteString("--" + boundary + "\r\n")
		writeHeader(b, "Content-Type", img.mimeType)
		writeHeader(b, "Content-ID", "<"+img.cid+">")
		writeHeader(b, "Content-Disposition", "inline")
		writeHeader(b, "Content-Transfer-Encoding", "base64")
		b.WriteString("\r\n")
		writeBase64(b, img.data)
	}
	b.WriteString("--" + boundary + "--\r\n")
}
