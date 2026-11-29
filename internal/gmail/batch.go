package gmail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	gmailv1 "google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"
)

const (
	batchURL     = "https://www.googleapis.com/batch/gmail/v1"
	batchSize    = 50 // Google recommends at most 50 calls per batch
	batchWorkers = 4  // concurrent batch requests; the limiter paces the inner calls
	fullWorkers  = 8  // concurrent format=full fetches
)

// batchResult is the outcome of one call inside a batch.
type batchResult struct {
	msg        *gmailv1.Message
	err        error
	retryAfter time.Duration
}

// batchGetMetas fetches metadata for ids in one batch request. The result
// slice is parallel to ids.
func (c *Client) batchGetMetas(ctx context.Context, ids []string) ([]batchResult, error) {
	q := url.Values{"format": {"metadata"}, "metadataHeaders": metaHeaderNames, "fields": {metaFields}}.Encode()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for i, id := range ids {
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type": {"application/http"},
			"Content-Id":   {fmt.Sprintf("<item-%d>", i)},
		})
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(pw, "GET /gmail/v1/users/me/messages/%s?%s\r\n\r\n", url.PathEscape(id), q)
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	endpoint := c.batch
	if endpoint == "" {
		endpoint = batchURL
	}
	// The transport charged one token; the rest of the inner calls are charged here.
	if err := c.lim.wait(ctx, len(ids)-1); err != nil {
		return nil, err
	}
	return withRetry(ctx, &c.pause, func() ([]batchResult, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body.Bytes()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if err := googleapi.CheckResponse(resp); err != nil {
			return nil, err
		}
		return parseBatchResponse(resp, len(ids))
	})
}

// parseBatchResponse splits a multipart/mixed batch response into n results,
// matched to requests by Content-ID. Items missing from the response get an error.
func parseBatchResponse(resp *http.Response, n int) ([]batchResult, error) {
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		return nil, fmt.Errorf("batch response: bad content type %q", resp.Header.Get("Content-Type"))
	}
	out := make([]batchResult, n)
	seen := make([]bool, n)
	mr := multipart.NewReader(resp.Body, params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("batch response: %w", err)
		}
		i, ok := batchIndex(part.Header.Get("Content-Id"), n)
		pr, rerr := http.ReadResponse(bufio.NewReader(part), nil)
		if !ok || rerr != nil {
			continue
		}
		seen[i] = true
		out[i] = decodeBatchItem(pr)
		pr.Body.Close()
	}
	for i := range out {
		if !seen[i] {
			out[i].err = fmt.Errorf("batch response: missing item %d", i)
		}
	}
	return out, nil
}

// batchIndex extracts i from "<response-item-i>".
func batchIndex(contentID string, n int) (int, bool) {
	s := strings.TrimSuffix(strings.TrimPrefix(contentID, "<"), ">")
	s = strings.TrimPrefix(s, "response-")
	s = strings.TrimPrefix(s, "item-")
	i, err := strconv.Atoi(s)
	return i, err == nil && i >= 0 && i < n
}

func decodeBatchItem(r *http.Response) batchResult {
	if err := googleapi.CheckResponse(r); err != nil {
		_, after := retryable(err)
		return batchResult{err: err, retryAfter: after}
	}
	var m gmailv1.Message
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		return batchResult{err: fmt.Errorf("batch item: %w", err)}
	}
	return batchResult{msg: &m}
}

// getMetaChunk fetches up to batchSize messages via the batch endpoint,
// retrying items that failed retryably. It fills metas/ok at offset base and
// returns the first non-retryable error. If the batch endpoint itself fails,
// it falls back to individual requests.
func (c *Client) getMetaChunk(ctx context.Context, ids []string, base int, metas []MessageMeta, ok []bool) error {
	if c.http == nil {
		return c.getMetasEach(ctx, ids, base, metas, ok)
	}
	var firstErr error
	idx := make([]int, len(ids)) // chunk positions still to fetch
	for i := range idx {
		idx[i] = i
	}
	for attempt := range maxAttempts {
		if len(idx) == 0 {
			return firstErr
		}
		sub := make([]string, len(idx))
		for j, i := range idx {
			sub[j] = ids[i]
		}
		res, err := c.batchGetMetas(ctx, sub)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			tm, tok := make([]MessageMeta, len(sub)), make([]bool, len(sub))
			err := c.getMetasEach(ctx, sub, 0, tm, tok)
			for j, i := range idx {
				metas[base+i], ok[base+i] = tm[j], tok[j]
			}
			if firstErr != nil {
				return firstErr
			}
			return err
		}
		var next []int
		var wait time.Duration
		for j, r := range res {
			i := idx[j]
			switch {
			case r.err == nil:
				metas[base+i], ok[base+i] = parseMessageMeta(r.msg), true
			case IsNotFound(r.err): // deleted since listed
			default:
				if retry, _ := retryable(r.err); retry {
					next = append(next, i)
					wait = max(wait, r.retryAfter)
				} else if firstErr == nil {
					firstErr = fmt.Errorf("get message %s: %w", ids[i], r.err)
				}
			}
		}
		idx = next
		if len(idx) > 0 {
			if attempt == maxAttempts-1 && firstErr == nil {
				firstErr = fmt.Errorf("get message %s: max retries exceeded", ids[idx[0]])
			}
			c.pause.extend(time.Now().Add(backoff(attempt, wait)))
			if err := c.pause.wait(ctx); err != nil {
				return err
			}
		}
	}
	return firstErr
}

// getMetasEach fetches ids one request at a time with a worker pool, writing
// into metas/ok from offset base. The first non-404 error is returned.
func (c *Client) getMetasEach(ctx context.Context, ids []string, base int, metas []MessageMeta, ok []bool) error {
	var firstErr error
	var mu sync.Mutex
	sem := make(chan struct{}, metaWorkers)
	var wg sync.WaitGroup
	for i, id := range ids {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			meta, err := c.GetMessageMeta(ctx, id)
			if IsNotFound(err) { // deleted since it was listed: skip it
				return
			}
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			metas[base+i], ok[base+i] = meta, true
		}()
	}
	wg.Wait()
	return firstErr
}

// GetMessageMetas fetches metadata for many messages using batch requests. It
// returns every message it could fetch plus the first error, so callers can
// keep partial progress.
func (c *Client) GetMessageMetas(ctx context.Context, ids []string) ([]MessageMeta, error) {
	metas := make([]MessageMeta, len(ids))
	ok := make([]bool, len(ids))
	var firstErr error
	var mu sync.Mutex
	sem := make(chan struct{}, batchWorkers)
	var wg sync.WaitGroup
	for base := 0; base < len(ids); base += batchSize {
		chunk := ids[base:min(base+batchSize, len(ids))]
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			if err := c.getMetaChunk(ctx, chunk, base, metas, ok); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	out := metas[:0]
	for i := range metas {
		if ok[i] {
			out = append(out, metas[i])
		}
	}
	return out, firstErr
}

// GetMessages fetches full messages (headers, body, attachments) for ids
// concurrently, in one request each. It is for new mail the caller wants to
// cache in full, skipping the metadata round trip. Deleted messages are
// skipped. Like GetMessageMetas it returns what it fetched plus the first error.
func (c *Client) GetMessages(ctx context.Context, ids []string) ([]Message, error) {
	msgs := make([]Message, len(ids))
	ok := make([]bool, len(ids))
	var firstErr error
	var mu sync.Mutex
	sem := make(chan struct{}, fullWorkers)
	var wg sync.WaitGroup
	for i, id := range ids {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			m, err := c.GetMessage(ctx, id)
			if IsNotFound(err) {
				return
			}
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			msgs[i], ok[i] = m, true
		}()
	}
	wg.Wait()
	out := msgs[:0]
	for i := range msgs {
		if ok[i] {
			out = append(out, msgs[i])
		}
	}
	return out, firstErr
}

// ListMessageIDsMulti runs ListMessageIDs for each query concurrently. The
// result is parallel to queries; a failed query has a nil entry and the first
// error is returned.
func (c *Client) ListMessageIDsMulti(ctx context.Context, queries []string, limit int64) ([][]string, error) {
	out := make([][]string, len(queries))
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Go(func() {
			ids, err := c.ListMessageIDs(ctx, q, limit)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			out[i] = ids
		})
	}
	wg.Wait()
	return out, firstErr
}
