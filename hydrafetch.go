package hydrafetch

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	defaultBaseURL    = "https://api.hydrafetch.com"
	defaultTimeout    = 120 * time.Second
	defaultMaxRetries = 2
	callJobTimeout    = 330 * time.Second
)

var callJobPoll = 2 * time.Second

type Client struct {
	apiKey        string
	baseURL       string
	httpClient    *http.Client
	maxRetries    int
	lastRequestID atomic.Value
}

type Option func(*Client)

func WithBaseURL(u string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") }
}

func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) { c.httpClient = h }
}

func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.httpClient.Timeout = d }
}

func WithMaxRetries(n int) Option {
	return func(c *Client) { c.maxRetries = n }
}

func Bool(v bool) *bool {
	return &v
}

func New(apiKey string, opts ...Option) (*Client, error) {
	if apiKey == "" {
		apiKey = os.Getenv("HYDRAFETCH_API_KEY")
	}
	if apiKey == "" {
		return nil, &Error{
			Code:    "MISSING_API_KEY",
			Status:  401,
			Message: "no API key: pass one to New or set HYDRAFETCH_API_KEY (https://app.hydrafetch.com)",
		}
	}
	c := &Client{
		apiKey:     apiKey,
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Timeout: defaultTimeout},
		maxRetries: defaultMaxRetries,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

type envelope struct {
	Success *bool           `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details any    `json:"details"`
	} `json:"error"`
	Meta *struct {
		RequestID string `json:"requestId"`
	} `json:"meta"`
	JobID string `json:"jobId"`
	Poll  string `json:"poll"`
}

type callJob struct {
	JobID  string          `json:"jobId"`
	Status string          `json:"status"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Status  int    `json:"status"`
		Details any    `json:"details"`
	} `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path string, body any, query url.Values, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return &Error{Code: "ENCODE", Status: 400, Message: err.Error()}
		}
	}

	idempotencyKey := ""
	if method == http.MethodPost {
		idempotencyKey = newIdempotencyKey()
	}
	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
		if err != nil {
			return &Error{Code: "REQUEST", Status: 400, Message: err.Error()}
		}
		req.Header.Set("X-API-Key", c.apiKey)
		req.Header.Set("Accept", "application/json")
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		res, err := c.httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return &Error{Code: "TIMEOUT", Status: 408, Message: ctx.Err().Error()}
			}
			lastErr = &Error{Code: "TRANSPORT", Status: 500, Message: err.Error()}
			if attempt == c.maxRetries {
				return lastErr
			}
			sleep(ctx, attempt)
			continue
		}

		if id := res.Header.Get("X-Request-Id"); id != "" {
			c.lastRequestID.Store(id)
		}
		raw, readErr := io.ReadAll(res.Body)
		res.Body.Close()
		if readErr != nil {
			return &Error{Code: "READ", Status: res.StatusCode, Message: readErr.Error()}
		}

		var env envelope
		_ = json.Unmarshal(raw, &env)

		failed := res.StatusCode >= 400 || (env.Success != nil && !*env.Success)
		if failed {
			apiErr := &Error{Code: "HTTP_" + strconv.Itoa(res.StatusCode), Status: res.StatusCode}
			if env.Error != nil {
				if env.Error.Code != "" {
					apiErr.Code = env.Error.Code
				}
				apiErr.Message = env.Error.Message
				apiErr.Details = env.Error.Details
			}
			if apiErr.Message == "" {
				apiErr.Message = strings.TrimSpace(string(raw))
			}
			if env.Meta != nil {
				apiErr.RequestID = env.Meta.RequestID
			}
			apiErr.RetryAfter = retryAfter(res.Header.Get("Retry-After"), apiErr.Details)
			if !apiErr.IsRetryable() || attempt == c.maxRetries || apiErr.RetryAfter > maxRetryWaitSeconds {
				return apiErr
			}
			lastErr = apiErr
			if apiErr.RetryAfter > 0 {
				wait(ctx, time.Duration(apiErr.RetryAfter)*time.Second)
			} else {
				sleep(ctx, attempt)
			}
			continue
		}

		if res.StatusCode == http.StatusAccepted && env.Poll != "" {
			return c.followCallJob(ctx, env.Poll, out)
		}
		if out == nil {
			return nil
		}
		target := env.Data
		if len(target) == 0 {
			target = raw
		}
		if err := json.Unmarshal(target, out); err != nil {
			return &Error{Code: "DECODE", Status: res.StatusCode, Message: err.Error()}
		}
		return nil
	}
	return lastErr
}

func (c *Client) followCallJob(ctx context.Context, poll string, out any) error {
	deadline := time.Now().Add(callJobTimeout)
	for {
		select {
		case <-ctx.Done():
			return &Error{Code: "TIMEOUT", Status: 408, Message: ctx.Err().Error()}
		case <-time.After(callJobPoll):
		}
		var job callJob
		if err := c.do(ctx, http.MethodGet, poll, nil, nil, &job); err != nil {
			return err
		}
		switch job.Status {
		case "completed":
			if out == nil {
				return nil
			}
			var body struct {
				Data json.RawMessage `json:"data"`
			}
			target := job.Result
			if json.Unmarshal(job.Result, &body) == nil && len(body.Data) > 0 {
				target = body.Data
			}
			if err := json.Unmarshal(target, out); err != nil {
				return &Error{Code: "DECODE", Status: 200, Message: err.Error()}
			}
			return nil
		case "failed":
			apiErr := &Error{Code: "JOB_FAILED", Status: 500, Message: "The job failed.", RequestID: job.JobID}
			if job.Error != nil {
				apiErr.Code, apiErr.Message, apiErr.Details = job.Error.Code, job.Error.Message, job.Error.Details
				if job.Error.Status != 0 {
					apiErr.Status = job.Error.Status
				}
			}
			return apiErr
		}
		if time.Now().Add(callJobPoll).After(deadline) {
			return &Error{Code: "TIMEOUT", Status: 408, Message: "The job did not finish in time; poll " + poll + " for its result."}
		}
	}
}

func (c *Client) LastRequestID() string {
	id, _ := c.lastRequestID.Load().(string)
	return id
}

func (c *Client) RateResult(ctx context.Context, in RateResultInput) (*RateResultResponse, error) {
	if in.RequestID == "" && in.URL == "" {
		return nil, &Error{Code: "VALIDATION_ERROR", Status: 400, Message: "pass RequestID or URL to say which result you are rating"}
	}
	var out RateResultResponse
	if err := c.do(ctx, http.MethodPost, "/v1/web/feedback", in, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

const (
	maxRetryWaitSeconds = 30
	backoffCap          = 8 * time.Second
)

func sleep(ctx context.Context, attempt int) {
	ceiling := time.Duration(1<<min(attempt, 5)) * 500 * time.Millisecond
	if ceiling > backoffCap {
		ceiling = backoffCap
	}
	wait(ctx, time.Duration(rand.Int63n(int64(ceiling)+1)))
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func newIdempotencyKey() string {
	var b [16]byte
	if _, err := crand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.FormatInt(rand.Int63(), 36)
	}
	return hex.EncodeToString(b[:])
}

func retryAfter(header string, details any) int {
	if n, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && n > 0 {
		return n
	}
	fields, ok := details.(map[string]any)
	if !ok {
		return 0
	}
	for _, key := range []string{"retryAfterSeconds", "retryAfter"} {
		if v, ok := fields[key].(float64); ok && v > 0 && v == float64(int(v)) {
			return int(v)
		}
	}
	return 0
}

func scrapeBody(rawURL string, opts *ScrapeOptions) map[string]any {
	body := map[string]any{"url": rawURL}
	if opts == nil {
		return body
	}
	encoded, _ := json.Marshal(opts)
	var fields map[string]any
	_ = json.Unmarshal(encoded, &fields)
	for k, v := range fields {
		body[k] = v
	}
	return body
}

func (c *Client) Scrape(ctx context.Context, rawURL string, opts *ScrapeOptions) (*ScrapeResult, error) {
	var out ScrapeResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/scrape", scrapeBody(rawURL, opts), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Markdown(ctx context.Context, rawURL string) (string, error) {
	page, err := c.Scrape(ctx, rawURL, &ScrapeOptions{Formats: []Format{FormatMarkdown}})
	if err != nil {
		return "", err
	}
	if page.Markdown == nil {
		return "", nil
	}
	return *page.Markdown, nil
}

func (c *Client) Map(ctx context.Context, rawURL string, opts *MapOptions) (*MapResult, error) {
	body := map[string]any{"url": rawURL}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out MapResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/map", body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// News finds recent news articles about a query, newest first.
func (c *Client) News(ctx context.Context, query string, opts *NewsOptions) (*NewsResult, error) {
	body := map[string]any{"query": query}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out NewsResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/news", body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchJobs finds open jobs by the words in the job title, newest first.
func (c *Client) SearchJobs(ctx context.Context, query string, opts *SearchJobsOptions) ([]OpenJob, error) {
	body := map[string]any{"query": query}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out []OpenJob
	if err := c.do(ctx, http.MethodPost, "/v1/web/index/jobs/search", body, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// HiringChanges reports what each company opened and closed since a time.
func (c *Client) HiringChanges(ctx context.Context, domains []string, since time.Time, opts *HiringChangesOptions) ([]CompanyHiringChanges, error) {
	body := map[string]any{"domains": domains, "since": since.UTC().Format(time.RFC3339)}
	if opts != nil && opts.IncludeDescriptions {
		body["includeDescriptions"] = true
	}
	var out []CompanyHiringChanges
	if err := c.do(ctx, http.MethodPost, "/v1/web/index/jobs/changes", body, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Search(ctx context.Context, query string, opts *SearchOptions) (*SearchResult, error) {
	body := map[string]any{"query": query}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out SearchResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/search", body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Extract(ctx context.Context, urls []string, opts *ExtractOptions) (*ExtractResult, error) {
	body := map[string]any{"urls": urls}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out ExtractResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/extract", body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EnrichCompany returns one company by its domain, or nil when we cannot find it.
func (c *Client) EnrichCompany(ctx context.Context, domain string) (*CompanyData, error) {
	return c.enrichCompany(ctx, url.Values{"domain": {domain}})
}

// EnrichCompanyByLinkedin returns one company by its LinkedIn page, or nil when we cannot find it.
func (c *Client) EnrichCompanyByLinkedin(ctx context.Context, linkedinURL string) (*CompanyData, error) {
	return c.enrichCompany(ctx, url.Values{"linkedin": {linkedinURL}})
}

func (c *Client) enrichCompany(ctx context.Context, q url.Values) (*CompanyData, error) {
	var out *CompanyData
	if err := c.do(ctx, http.MethodGet, "/v1/web/companies/enrich", nil, q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SearchCompanies returns one page of companies that match the filters.
func (c *Client) SearchCompanies(ctx context.Context, opts *CompanySearchOptions) (*CompanySearchPage, error) {
	if opts == nil {
		opts = &CompanySearchOptions{}
	}
	var out CompanySearchPage
	if err := c.do(ctx, http.MethodPost, "/v1/web/companies/search", opts, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ResolveCompany matches a company name to the companies it most likely is, best first.
func (c *Client) ResolveCompany(ctx context.Context, name string, hints *CompanyResolveHints) ([]CompanyCandidate, error) {
	body := struct {
		Name string `json:"name"`
		*CompanyResolveHints
	}{Name: name, CompanyResolveHints: hints}
	var out CompanyResolveDataDto
	if err := c.do(ctx, http.MethodPost, "/v1/web/companies/resolve", body, nil, &out); err != nil {
		return nil, err
	}
	return out.Candidates, nil
}

// SearchInvestors returns one page of investors that match the filters: firms and funds, and companies that also invest.
func (c *Client) SearchInvestors(ctx context.Context, opts *InvestorSearchOptions) (*InvestorSearchPage, error) {
	if opts == nil {
		opts = &InvestorSearchOptions{}
	}
	var out InvestorSearchPage
	if err := c.do(ctx, http.MethodPost, "/v1/web/investors/search", opts, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetInvestor returns one investor with a summary of its portfolio, or nil for an id we do not hold.
func (c *Client) GetInvestor(ctx context.Context, id string) (*InvestorData, error) {
	var out *InvestorData
	if err := c.do(ctx, http.MethodGet, "/v1/web/investors/"+url.PathEscape(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// InvestorPortfolio returns one page of the companies an investor backed, most recent round first, or nil for an id we do not hold.
func (c *Client) InvestorPortfolio(ctx context.Context, id string, opts *InvestorPortfolioOptions) (*InvestorPortfolioPage, error) {
	q := url.Values{}
	if opts != nil {
		if opts.Cursor != "" {
			q.Set("cursor", opts.Cursor)
		}
		if opts.Limit > 0 {
			q.Set("limit", strconv.Itoa(opts.Limit))
		}
	}
	var out *InvestorPortfolioPage
	if err := c.do(ctx, http.MethodGet, "/v1/web/investors/"+url.PathEscape(id)+"/portfolio", nil, q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Brand(ctx context.Context, domain string) (*BrandResult, error) {
	var out *BrandResult
	if err := c.do(ctx, http.MethodGet, "/v1/web/brand", nil, url.Values{"domain": {domain}}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Logo(ctx context.Context, domain string, opts *LogoOptions) (*LogoResult, error) {
	q := url.Values{"domain": {domain}}
	if opts != nil {
		if opts.Theme != "" {
			q.Set("theme", opts.Theme)
		}
		if opts.Type != "" {
			q.Set("type", opts.Type)
		}
	}
	var out *LogoResult
	if err := c.do(ctx, http.MethodGet, "/v1/web/brand/logo", nil, q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Styleguide(ctx context.Context, domainOrURL string, opts ...StyleguideOptions) (*StyleguideResult, error) {
	q := url.Values{}
	lower := strings.ToLower(domainOrURL)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		q.Set("url", domainOrURL)
	} else {
		q.Set("domain", domainOrURL)
	}
	for _, o := range opts {
		if o.MaxAge != nil {
			q.Set("maxAge", strconv.Itoa(*o.MaxAge))
		}
	}
	var out *StyleguideResult
	if err := c.do(ctx, http.MethodGet, "/v1/web/styleguide", nil, q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Screenshot(ctx context.Context, rawURL string, opts *ScreenshotOptions) (*ScreenshotResult, error) {
	body := map[string]any{"url": rawURL}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out ScreenshotResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/screenshot", body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Images(ctx context.Context, rawURL string) (*ImagesResult, error) {
	var out ImagesResult
	if err := c.do(ctx, http.MethodPost, "/v1/web/images", map[string]any{"url": rawURL}, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) StartCrawl(ctx context.Context, rawURL string, opts *CrawlOptions) (string, error) {
	body := map[string]any{"url": rawURL}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	return c.startJob(ctx, "/v1/web/crawl", body, "crawlId")
}

func (c *Client) StartBatch(ctx context.Context, urls []string, opts *BatchOptions) (string, error) {
	accepted, err := c.SubmitBatch(ctx, urls, opts)
	if err != nil {
		return "", err
	}
	return accepted.BatchID, nil
}

func (c *Client) SubmitBatch(ctx context.Context, urls []string, opts *BatchOptions) (*BatchAccepted, error) {
	body := map[string]any{"urls": urls}
	if opts != nil {
		encoded, _ := json.Marshal(opts)
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		for k, v := range fields {
			body[k] = v
		}
	}
	var out struct {
		BatchAccepted
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/web/batch", body, nil, &out); err != nil {
		return nil, err
	}
	if out.BatchID == "" {
		out.BatchID = out.ID
	}
	if out.BatchID == "" {
		return nil, &Error{Code: "NO_JOB_ID", Status: 502, Message: "job accepted but returned no id"}
	}
	return &out.BatchAccepted, nil
}

func (c *Client) startJob(ctx context.Context, path string, body map[string]any, idKey string) (string, error) {
	var out map[string]any
	if err := c.do(ctx, http.MethodPost, path, body, nil, &out); err != nil {
		return "", err
	}
	for _, key := range []string{idKey, "id"} {
		if v, ok := out[key].(string); ok && v != "" {
			return v, nil
		}
	}
	return "", &Error{Code: "NO_JOB_ID", Status: 502, Message: "job accepted but returned no id"}
}

func (c *Client) CrawlStatus(ctx context.Context, id string) (*Job, error) {
	return c.CrawlStatusPage(ctx, id, StatusPage{})
}

func (c *Client) CrawlStatusPage(ctx context.Context, id string, page StatusPage) (*Job, error) {
	return c.jobStatus(ctx, "/v1/web/crawl/"+url.PathEscape(id), page)
}

func (c *Client) BatchStatus(ctx context.Context, id string) (*Job, error) {
	return c.BatchStatusPage(ctx, id, StatusPage{})
}

func (c *Client) BatchStatusPage(ctx context.Context, id string, page StatusPage) (*Job, error) {
	return c.jobStatus(ctx, "/v1/web/batch/"+url.PathEscape(id), page)
}

func (c *Client) CancelCrawl(ctx context.Context, id string) (*Job, error) {
	return c.jobCall(ctx, http.MethodDelete, "/v1/web/crawl/"+url.PathEscape(id))
}

func (c *Client) CancelBatch(ctx context.Context, id string) (*Job, error) {
	return c.jobCall(ctx, http.MethodDelete, "/v1/web/batch/"+url.PathEscape(id))
}

func monitorPath(id string, rest ...string) string {
	path := "/v1/web/monitors/" + url.PathEscape(id)
	for _, part := range rest {
		path += "/" + url.PathEscape(part)
	}
	return path
}

func (p *MonitorPage) query() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	return q
}

func (c *Client) CreateMonitor(ctx context.Context, input MonitorInput) (*Monitor, error) {
	var out Monitor
	if err := c.do(ctx, http.MethodPost, "/v1/web/monitors", input, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListMonitors(ctx context.Context, page *MonitorPage) ([]Monitor, error) {
	var out []Monitor
	if err := c.do(ctx, http.MethodGet, "/v1/web/monitors", nil, page.query(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetMonitor(ctx context.Context, id string) (*Monitor, error) {
	var out Monitor
	if err := c.do(ctx, http.MethodGet, monitorPath(id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateMonitor(ctx context.Context, id string, changes MonitorChanges) (*Monitor, error) {
	var out Monitor
	if err := c.do(ctx, http.MethodPatch, monitorPath(id), changes, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteMonitor(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, monitorPath(id), nil, nil, nil)
}

func (c *Client) RunMonitor(ctx context.Context, id string) (*MonitorCheckSummary, error) {
	var out MonitorCheckSummary
	if err := c.do(ctx, http.MethodPost, monitorPath(id, "run"), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListMonitorChecks(ctx context.Context, id string, page *MonitorPage) ([]MonitorCheckSummary, error) {
	var out []MonitorCheckSummary
	if err := c.do(ctx, http.MethodGet, monitorPath(id, "checks"), nil, page.query(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) GetMonitorCheck(ctx context.Context, id, checkID string) (*MonitorCheck, error) {
	var out MonitorCheck
	if err := c.do(ctx, http.MethodGet, monitorPath(id, "checks", checkID), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) jobStatus(ctx context.Context, path string, page StatusPage) (*Job, error) {
	query := url.Values{}
	if page.Offset != nil {
		query.Set("offset", strconv.Itoa(*page.Offset))
	}
	if page.Limit != nil {
		query.Set("limit", strconv.Itoa(*page.Limit))
	}
	var out Job
	if err := c.do(ctx, http.MethodGet, path, nil, query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) jobCall(ctx context.Context, method, path string) (*Job, error) {
	var out Job
	if err := c.do(ctx, method, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type WaitOptions struct {
	PollInterval time.Duration
	Timeout      time.Duration
	OnProgress   func(*Job)
}

func (c *Client) Crawl(ctx context.Context, rawURL string, opts *CrawlOptions, wait *WaitOptions) (*Job, error) {
	id, err := c.StartCrawl(ctx, rawURL, opts)
	if err != nil {
		return nil, err
	}
	return c.wait(ctx, func(ctx context.Context, page StatusPage) (*Job, error) {
		return c.CrawlStatusPage(ctx, id, page)
	}, wait)
}

func (c *Client) Batch(ctx context.Context, urls []string, opts *BatchOptions, wait *WaitOptions) (*Job, error) {
	id, err := c.StartBatch(ctx, urls, opts)
	if err != nil {
		return nil, err
	}
	return c.wait(ctx, func(ctx context.Context, page StatusPage) (*Job, error) {
		return c.BatchStatusPage(ctx, id, page)
	}, wait)
}

func (c *Client) wait(ctx context.Context, status func(context.Context, StatusPage) (*Job, error), wait *WaitOptions) (*Job, error) {
	interval := 2 * time.Second
	timeout := 5 * time.Minute
	var onProgress func(*Job)
	if wait != nil {
		if wait.PollInterval > 0 {
			interval = wait.PollInterval
		}
		if wait.Timeout > 0 {
			timeout = wait.Timeout
		}
		onProgress = wait.OnProgress
	}

	deadline := time.Now().Add(timeout)
	progressOnly := 0
	for {
		job, err := status(ctx, StatusPage{Limit: &progressOnly})
		if err != nil {
			return nil, err
		}
		if onProgress != nil {
			onProgress(job)
		}
		if job.Done() {
			return everyPage(ctx, status)
		}
		if time.Now().Add(interval).After(deadline) {
			return nil, &Error{
				Code:    "TIMEOUT",
				Status:  408,
				Message: fmt.Sprintf("job did not finish within %s; it is still running server-side, so poll its status or pass a webhook", timeout),
			}
		}
		select {
		case <-ctx.Done():
			return nil, &Error{Code: "TIMEOUT", Status: 408, Message: ctx.Err().Error()}
		case <-time.After(interval):
		}
	}
}

func everyPage(ctx context.Context, status func(context.Context, StatusPage) (*Job, error)) (*Job, error) {
	var pages []CrawlPageResultDto
	offset := 0
	for {
		at := offset
		job, err := status(ctx, StatusPage{Offset: &at})
		if err != nil {
			return nil, err
		}
		pages = append(pages, job.Pages...)
		if job.NextOffset == nil || *job.NextOffset <= offset {
			job.Pages = pages
			job.Offset = 0
			job.NextOffset = nil
			return job, nil
		}
		offset = *job.NextOffset
	}
}
