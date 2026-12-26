package gmailapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultBaseURL is the Gmail REST API v1 base endpoint.
	DefaultBaseURL = "https://gmail.googleapis.com/gmail/v1"
	maxWorkers     = 5
	maxRetries     = 3
)

// Client defines the consumer-side interface for Gmail operations.
type Client interface {
	GetProfile(ctx context.Context) (Profile, error)
	ListMessages(ctx context.Context, query, labelID string, maxResults int) (MessageListResult, error)
	GetMessage(ctx context.Context, id string) (Message, error)
	GetMessagesBatch(ctx context.Context, ids []string) ([]Message, error)
	GetThread(ctx context.Context, id string) (Thread, error)
	ListLabels(ctx context.Context) ([]Label, error)
	CreateLabel(ctx context.Context, name string) (Label, error)
	ModifyMessageLabels(ctx context.Context, id string, addIDs, removeIDs []string) (Message, error)
	CreateDraft(ctx context.Context, in SendInput) (Draft, error)
	SendDraft(ctx context.Context, draftID string) (Message, error)
	SendMessage(ctx context.Context, in SendInput) (Message, error)
}

// HTTPClient calls the Gmail REST API v1 directly over net/http.
type HTTPClient struct {
	baseURL    string
	httpClient *http.Client
	sleep      func(time.Duration)
}

// NewHTTPClient constructs an HTTPClient with optional custom baseURL and http.Client.
func NewHTTPClient(httpClient *http.Client, baseURL string) *HTTPClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	return &HTTPClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: httpClient,
		sleep:      time.Sleep,
	}
}

func (c *HTTPClient) doJSON(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request body: %w", err)
		}
	}

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		var bodyReader io.Reader
		if payload != nil {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil || attempt == maxRetries {
				return fmt.Errorf("gmail api %s %s: %w", method, path, err)
			}
			c.backoff(attempt)
			continue
		}

		respBody, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("read gmail response: %w", readErr)
		}

		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < maxRetries {
			lastErr = fmt.Errorf("gmail api status %d", resp.StatusCode)
			c.backoff(attempt)
			continue
		}

		if resp.StatusCode >= 300 {
			return fmt.Errorf("gmail api %s %s failed (%d): %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
		if out != nil && len(respBody) > 0 {
			if err := json.Unmarshal(respBody, out); err != nil {
				return fmt.Errorf("decode gmail response: %w", err)
			}
		}
		return nil
	}
	return lastErr
}

func (c *HTTPClient) backoff(attempt int) {
	if c.sleep != nil {
		c.sleep(time.Duration(1<<attempt) * 150 * time.Millisecond)
	}
}

// GetProfile retrieves the authenticated user's profile.
func (c *HTTPClient) GetProfile(ctx context.Context) (Profile, error) {
	var p Profile
	err := c.doJSON(ctx, http.MethodGet, "/users/me/profile", nil, nil, &p)
	return p, err
}

// ListMessages returns up to maxResults message IDs matching query/labelID.
func (c *HTTPClient) ListMessages(ctx context.Context, query, labelID string, maxResults int) (MessageListResult, error) {
	if maxResults <= 0 {
		maxResults = 25
	}
	var ids []string
	pageToken := ""
	truncated := false

	for len(ids) < maxResults {
		remaining := maxResults - len(ids)
		q := url.Values{}
		q.Set("maxResults", strconv.Itoa(remaining))
		if strings.TrimSpace(query) != "" {
			q.Set("q", query)
		}
		if strings.TrimSpace(labelID) != "" {
			q.Add("labelIds", labelID)
		}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}

		var res apiMessageList
		if err := c.doJSON(ctx, http.MethodGet, "/users/me/messages", q, nil, &res); err != nil {
			return MessageListResult{}, err
		}
		for _, m := range res.Messages {
			ids = append(ids, m.ID)
			if len(ids) >= maxResults {
				break
			}
		}
		if res.NextPageToken == "" {
			break
		}
		if len(ids) >= maxResults {
			truncated = true
			break
		}
		pageToken = res.NextPageToken
	}

	return MessageListResult{IDs: ids, Truncated: truncated}, nil
}

// GetMessage fetches and decodes a single Gmail message.
func (c *HTTPClient) GetMessage(ctx context.Context, id string) (Message, error) {
	q := url.Values{"format": {"full"}}
	var raw apiMessage
	err := c.doJSON(ctx, http.MethodGet, "/users/me/messages/"+url.PathEscape(id), q, nil, &raw)
	if err != nil {
		return Message{}, err
	}
	return ParseMessage(&raw), nil
}

// GetMessagesBatch fetches messages concurrently with a bounded worker pool
// and preserves the input ID order.
func (c *HTTPClient) GetMessagesBatch(ctx context.Context, ids []string) ([]Message, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]Message, len(ids))
	errs := make([]error, len(ids))

	workers := maxWorkers
	if len(ids) < workers {
		workers = len(ids)
	}

	type job struct {
		idx int
		id  string
	}
	jobs := make(chan job, len(ids))
	for i, id := range ids {
		jobs <- job{idx: i, id: id}
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := range jobs {
				msg, err := c.GetMessage(ctx, j.id)
				if err != nil {
					errs[j.idx] = err
					continue
				}
				out[j.idx] = msg
			}
		}()
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GetThread fetches and decodes all messages in a thread.
func (c *HTTPClient) GetThread(ctx context.Context, id string) (Thread, error) {
	q := url.Values{"format": {"full"}}
	var raw apiThread
	err := c.doJSON(ctx, http.MethodGet, "/users/me/threads/"+url.PathEscape(id), q, nil, &raw)
	if err != nil {
		return Thread{}, err
	}
	msgs := make([]Message, len(raw.Messages))
	for i := range raw.Messages {
		msgs[i] = ParseMessage(&raw.Messages[i])
	}
	return Thread{ID: raw.ID, Messages: msgs}, nil
}

// ListLabels returns all system and user labels.
func (c *HTTPClient) ListLabels(ctx context.Context) ([]Label, error) {
	var res apiLabelsResponse
	err := c.doJSON(ctx, http.MethodGet, "/users/me/labels", nil, nil, &res)
	return res.Labels, err
}

// CreateLabel creates a new Gmail user label.
func (c *HTTPClient) CreateLabel(ctx context.Context, name string) (Label, error) {
	body := map[string]string{
		"name":                  name,
		"labelListVisibility":   "labelShow",
		"messageListVisibility": "show",
	}
	var lbl Label
	err := c.doJSON(ctx, http.MethodPost, "/users/me/labels", nil, body, &lbl)
	return lbl, err
}

// ModifyMessageLabels adds and/or removes label IDs on a message.
func (c *HTTPClient) ModifyMessageLabels(ctx context.Context, id string, addIDs, removeIDs []string) (Message, error) {
	body := map[string][]string{
		"addLabelIds":    addIDs,
		"removeLabelIds": removeIDs,
	}
	var raw apiMessage
	err := c.doJSON(ctx, http.MethodPost, "/users/me/messages/"+url.PathEscape(id)+"/modify", nil, body, &raw)
	if err != nil {
		return Message{}, err
	}
	return ParseMessage(&raw), nil
}

// CreateDraft creates a Gmail draft from in.
func (c *HTTPClient) CreateDraft(ctx context.Context, in SendInput) (Draft, error) {
	raw, err := BuildRawMessage(in)
	if err != nil {
		return Draft{}, err
	}
	msgObj := map[string]string{"raw": raw}
	if in.ThreadID != "" {
		msgObj["threadId"] = in.ThreadID
	}
	body := map[string]any{"message": msgObj}
	var d apiDraft
	if err := c.doJSON(ctx, http.MethodPost, "/users/me/drafts", nil, body, &d); err != nil {
		return Draft{}, err
	}
	return Draft{ID: d.ID, Message: ParseMessage(&d.Message)}, nil
}

// SendDraft sends an existing Gmail draft by ID.
func (c *HTTPClient) SendDraft(ctx context.Context, draftID string) (Message, error) {
	body := map[string]string{"id": draftID}
	var raw apiMessage
	err := c.doJSON(ctx, http.MethodPost, "/users/me/drafts/send", nil, body, &raw)
	if err != nil {
		return Message{}, err
	}
	return ParseMessage(&raw), nil
}

// SendMessage sends an email directly via Gmail API.
func (c *HTTPClient) SendMessage(ctx context.Context, in SendInput) (Message, error) {
	raw, err := BuildRawMessage(in)
	if err != nil {
		return Message{}, err
	}
	body := map[string]string{"raw": raw}
	if in.ThreadID != "" {
		body["threadId"] = in.ThreadID
	}
	var resp apiMessage
	if err := c.doJSON(ctx, http.MethodPost, "/users/me/messages/send", nil, body, &resp); err != nil {
		return Message{}, err
	}
	return ParseMessage(&resp), nil
}
