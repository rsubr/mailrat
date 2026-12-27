package accounts

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RevokeURL is Google's token revocation endpoint. Tests replace it.
var RevokeURL = "https://oauth2.googleapis.com/revoke"

const revokeTimeout = 10 * time.Second

// Revoke withdraws the grant behind a stored token. Google applies it to the
// whole Cloud project: every token this user gave any of its clients dies.
func Revoke(ctx context.Context, tokenJSON string) error {
	t, err := tokenFromJSON(tokenJSON)
	if err != nil {
		return fmt.Errorf("parse token: %w", err)
	}
	token := t.RefreshToken
	if token == "" {
		token = t.AccessToken
	}
	if token == "" {
		return fmt.Errorf("no stored token")
	}
	ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, RevokeURL,
		strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("revoke: %s", resp.Status)
	}
	return nil
}
