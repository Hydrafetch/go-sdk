package hydrafetch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

type capture struct {
	requests []*http.Request
	bodies   []map[string]any
}

func newServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*Client, *capture) {
	t.Helper()
	cap := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		cap.requests = append(cap.requests, r.Clone(r.Context()))
		cap.bodies = append(cap.bodies, body)
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	c, err := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c, cap
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func TestSendsAPIKeyHeaderAndNeverBearer(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"markdown":"# hi"}}`)
	})
	if _, err := c.Scrape(context.Background(), "https://example.com", nil); err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	got := cap.requests[0]
	if got.Header.Get("X-API-Key") != "hf_test" {
		t.Errorf("X-API-Key = %q, want hf_test", got.Header.Get("X-API-Key"))
	}
	if auth := got.Header.Get("Authorization"); auth != "" {
		t.Errorf("Authorization must not be sent, got %q", auth)
	}
}

func TestNewRequiresAKey(t *testing.T) {
	t.Setenv("HYDRAFETCH_API_KEY", "")
	if _, err := New(""); err == nil {
		t.Fatal("expected an error without a key")
	}
}

func TestNewReadsTheEnvironment(t *testing.T) {
	t.Setenv("HYDRAFETCH_API_KEY", "hf_from_env")
	c, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.apiKey != "hf_from_env" {
		t.Errorf("apiKey = %q", c.apiKey)
	}
}

func TestUnwrapsDataEnvelope(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"markdown":"# hi","status":200}}`)
	})
	page, err := c.Scrape(context.Background(), "https://example.com", nil)
	if err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if page.Markdown == nil || *page.Markdown != "# hi" || page.Status != 200 {
		t.Errorf("got %+v", page)
	}
}

func TestOptionsRideAlongsideTheURL(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{}}`)
	})
	_, err := c.Scrape(context.Background(), "https://example.com", &ScrapeOptions{
		Formats:         []Format{FormatMarkdown, FormatLinks},
		PreferStructure: true,
	})
	if err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	body := cap.bodies[0]
	if body["url"] != "https://example.com" || body["preferStructure"] != true {
		t.Errorf("body = %+v", body)
	}
	if formats, ok := body["formats"].([]any); !ok || len(formats) != 2 {
		t.Errorf("formats = %+v", body["formats"])
	}
}

func TestExtractSendsLocationAndHeaders(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"results":[]}}`)
	})
	_, err := c.Extract(context.Background(), []string{"https://shop.example/s?q=ghee"}, &ExtractOptions{
		Prompt:   "products and prices",
		Location: &Location{Country: "in", Languages: []string{"en-IN"}},
		Headers:  map[string]string{"Cookie": "store_id=42"},
	})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	body := cap.bodies[0]
	loc, ok := body["location"].(map[string]any)
	if !ok || loc["country"] != "in" {
		t.Errorf("location = %+v", body["location"])
	}
	headers, ok := body["headers"].(map[string]any)
	if !ok || headers["Cookie"] != "store_id=42" {
		t.Errorf("headers = %+v", body["headers"])
	}
}

func TestZeroValuedOptionsAreOmitted(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{}}`)
	})
	if _, err := c.Scrape(context.Background(), "https://example.com", &ScrapeOptions{BlockAds: Bool(true)}); err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if _, present := cap.bodies[0]["timeout"]; present {
		t.Error("unset timeout must not be serialised")
	}
}

func TestADefaultTrueOptionCanBeTurnedOff(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{}}`)
	})
	if _, err := c.Scrape(context.Background(), "https://example.com", &ScrapeOptions{OnlyMainContent: Bool(false)}); err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if v, present := cap.bodies[0]["onlyMainContent"]; !present || v != false {
		t.Errorf("onlyMainContent = %v, present %v", v, present)
	}
	if _, present := cap.bodies[0]["blockAds"]; present {
		t.Error("an unset default-true option must not be serialised")
	}
}

func TestBrandSendsIncludeAndMaxAge(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{}}`)
	})
	if _, err := c.Brand(context.Background(), "stripe.com"); err != nil {
		t.Fatalf("Brand: %v", err)
	}
	fresh := 0
	if _, err := c.Brand(context.Background(), "stripe.com", BrandOptions{Include: []BrandInclude{BrandIncludeStyleguide}, MaxAge: &fresh}); err != nil {
		t.Fatalf("Brand: %v", err)
	}
	if q := cap.requests[0].URL.Query(); q.Get("domain") != "stripe.com" || q.Has("include") || q.Has("maxAge") {
		t.Errorf("plain query = %v", q)
	}
	q := cap.requests[1].URL.Query()
	if q.Get("domain") != "stripe.com" || q.Get("include") != "styleguide" || q.Get("maxAge") != "0" {
		t.Errorf("styleguide query = %v", q)
	}
}

func TestScrapeAcceptsTheImagesFormat(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"images":[{"src":"https://a.example/x.png","alt":"x","width":10,"height":20}]}}`)
	})
	page, err := c.Scrape(context.Background(), "https://a.example", &ScrapeOptions{Formats: []Format{FormatImages}})
	if err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if got := cap.bodies[0]["formats"]; !reflect.DeepEqual(got, []any{"images"}) {
		t.Errorf("formats = %v", got)
	}
	if page.Images == nil || len(*page.Images) != 1 || (*page.Images)[0].Src != "https://a.example/x.png" {
		t.Errorf("images = %+v", page.Images)
	}
}

func TestErrorCarriesCodeStatusAndRequestID(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 401, `{"success":false,"error":{"code":"UNAUTHORIZED","message":"Invalid API key"},"meta":{"requestId":"abc"}}`)
	})
	_, err := c.Scrape(context.Background(), "https://example.com", nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *Error, got %T", err)
	}
	if apiErr.Code != "UNAUTHORIZED" || apiErr.Status != 401 || apiErr.RequestID != "abc" {
		t.Errorf("got %+v", apiErr)
	}
	if !apiErr.IsAuth() {
		t.Error("401 should classify as auth")
	}
}

func TestStatusClassification(t *testing.T) {
	cases := []struct {
		status int
		check  func(*Error) bool
		name   string
	}{
		{401, (*Error).IsAuth, "auth"},
		{402, (*Error).IsOutOfCredits, "credits"},
		{422, (*Error).IsInvalidRequest, "invalid"},
		{429, (*Error).IsRetryable, "retryable"},
		{503, (*Error).IsRetryable, "retryable"},
	}
	for _, tc := range cases {
		c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, tc.status, `{"success":false,"error":{"message":"x"}}`)
		})
		_, err := c.Scrape(context.Background(), "https://example.com", nil)
		var apiErr *Error
		if !errors.As(err, &apiErr) || !tc.check(apiErr) {
			t.Errorf("status %d should classify as %s", tc.status, tc.name)
		}
	}
}

func TestDoesNotRetryValidationFailures(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		writeJSON(w, 422, `{"success":false,"error":{"message":"bad url"}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(3))
	if _, err := c.Scrape(context.Background(), "nope", nil); err == nil {
		t.Fatal("expected an error")
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestRetriesServerErrors(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls < 3 {
			writeJSON(w, 503, `{"success":false,"error":{"message":"upstream"}}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":{"markdown":"ok"}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(3))
	page, err := c.Scrape(context.Background(), "https://example.com", nil)
	if err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if page.Markdown == nil || *page.Markdown != "ok" || calls != 3 {
		t.Errorf("markdown=%v calls=%d", page.Markdown, calls)
	}
}

func TestCancelSendsDeleteOnTheJobID(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"status":"cancelled"}}`)
	})
	crawl, err := c.CancelCrawl(context.Background(), "c 1")
	if err != nil {
		t.Fatalf("CancelCrawl: %v", err)
	}
	batch, err := c.CancelBatch(context.Background(), "b_1")
	if err != nil {
		t.Fatalf("CancelBatch: %v", err)
	}
	got := []string{
		cap.requests[0].Method + " " + cap.requests[0].URL.EscapedPath(),
		cap.requests[1].Method + " " + cap.requests[1].URL.EscapedPath(),
		string(crawl.Status), string(batch.Status),
	}
	want := []string{"DELETE /v1/web/crawl/c%201", "DELETE /v1/web/batch/b_1", "cancelled", "cancelled"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSubmitBatchSaysWhichURLsWereSkipped(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, `{"batchId":"b_1","status":"queued","invalidUrls":["htps//a"]}`)
	})
	accepted, err := c.SubmitBatch(context.Background(), []string{"https://a.example", "htps//a"}, nil)
	if err != nil {
		t.Fatalf("SubmitBatch: %v", err)
	}
	if accepted.BatchID != "b_1" || accepted.InvalidUrls == nil || strings.Join(*accepted.InvalidUrls, ",") != "htps//a" {
		t.Errorf("got %+v", accepted)
	}
}

func TestBatchIDComesFromTopLevel(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, `{"batchId":"b_1","status":"pending"}`)
	})
	id, err := c.StartBatch(context.Background(), []string{"https://a.example"}, nil)
	if err != nil {
		t.Fatalf("StartBatch: %v", err)
	}
	if id != "b_1" {
		t.Errorf("id = %q", id)
	}
}

func TestPerPageOptionsNestUnderScrapeOptions(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, `{"batchId":"b_1"}`)
	})
	_, err := c.StartBatch(context.Background(), []string{"https://a.example"}, &BatchOptions{
		ScrapeOptions: &ScrapeOptions{Formats: []Format{FormatMarkdown}},
	})
	if err != nil {
		t.Fatalf("StartBatch: %v", err)
	}
	body := cap.bodies[0]
	if _, nested := body["scrapeOptions"]; !nested {
		t.Error("scrapeOptions must be nested")
	}
	if _, flat := body["formats"]; flat {
		t.Error("formats must not appear at the top level")
	}
}

func TestPollsProgressOnlyThenCollectsEveryPage(t *testing.T) {
	statuses := []string{"pending", "running", "completed"}
	i := 0
	var reads []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			writeJSON(w, 201, `{"batchId":"b_1"}`)
			return
		}
		q := r.URL.Query()
		reads = append(reads, q)
		if q.Get("limit") == "0" {
			s := statuses[min(i, len(statuses)-1)]
			i++
			writeJSON(w, 200, `{"success":true,"data":{"id":"b_1","status":"`+s+`","pages":[]}}`)
			return
		}
		if q.Get("offset") == "2" {
			writeJSON(w, 200, `{"success":true,"data":{"id":"b_1","status":"completed","pages":[{"url":"https://c.example"}],"nextOffset":null}}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":{"id":"b_1","status":"completed","pages":[{"url":"https://a.example"},{"url":"https://b.example"}],"nextOffset":2}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(0))
	var seen []string
	job, err := c.Batch(context.Background(), []string{"https://a.example"}, nil, &WaitOptions{
		PollInterval: time.Millisecond,
		OnProgress:   func(j *Job) { seen = append(seen, string(j.Status)) },
	})
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	var urls []string
	for _, p := range job.Pages {
		urls = append(urls, p.URL)
	}
	if strings.Join(urls, ",") != "https://a.example,https://b.example,https://c.example" {
		t.Errorf("pages = %v", urls)
	}
	if job.NextOffset != nil || len(seen) != 3 {
		t.Errorf("nextOffset=%v seen=%v", job.NextOffset, seen)
	}
	if reads[0].Get("limit") != "0" || reads[3].Get("offset") != "0" || reads[4].Get("offset") != "2" {
		t.Errorf("reads = %v", reads)
	}
}

func TestJobPollingTimesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			writeJSON(w, 201, `{"batchId":"b_1"}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":{"id":"b_1","status":"running"}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(0))
	_, err := c.Batch(context.Background(), []string{"https://a.example"}, nil, &WaitOptions{
		PollInterval: time.Millisecond,
		Timeout:      5 * time.Millisecond,
	})
	var apiErr *Error
	if !errors.As(err, &apiErr) || !apiErr.IsTimeout() {
		t.Fatalf("want a timeout error, got %v", err)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestRateResultPostsTheRatingForTheLastRequest(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/web/feedback" {
			writeJSON(w, 200, `{"success":true,"data":{"id":"f1","requestId":"r1","rating":"bad"}}`)
			return
		}
		w.Header().Set("X-Request-Id", "r1")
		writeJSON(w, 200, `{"success":true,"data":{"markdown":"# hi"}}`)
	})
	if _, err := c.Scrape(context.Background(), "https://example.com", nil); err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if c.LastRequestID() != "r1" {
		t.Fatalf("LastRequestID = %q, want r1", c.LastRequestID())
	}
	out, err := c.RateResult(context.Background(), RateResultInput{
		RequestID: c.LastRequestID(),
		Rating:    RatingBad,
		Reasons:   []string{"missing_content"},
		Note:      "no prices",
	})
	if err != nil {
		t.Fatalf("RateResult: %v", err)
	}
	if out.ID != "f1" || out.Rating != RatingBad {
		t.Errorf("unexpected response %+v", out)
	}
	body := cap.bodies[1]
	if body["requestId"] != "r1" || body["rating"] != "bad" || body["note"] != "no prices" {
		t.Errorf("unexpected body %v", body)
	}
	if _, ok := body["url"]; ok {
		t.Errorf("url should be omitted, got %v", body["url"])
	}
}

func TestRateResultNeedsATarget(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{}}`)
	})
	if _, err := c.RateResult(context.Background(), RateResultInput{Rating: RatingGood}); err == nil {
		t.Fatal("expected an error without RequestID or URL")
	}
}

func TestSearchJobsPostsTheQueryAndReturnsTheList(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":[{"title":"Data Engineer","domain":"acme.com","board":"greenhouse","firstSeenAt":"2026-11-01T00:00:00Z"}]}`)
	})
	jobs, err := c.SearchJobs(context.Background(), "data engineer", &SearchJobsOptions{Location: "Berlin", Limit: 20})
	if err != nil {
		t.Fatalf("SearchJobs: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Title != "Data Engineer" || jobs[0].Company != nil {
		t.Errorf("unexpected jobs %+v", jobs)
	}
	if cap.requests[0].URL.Path != "/v1/web/index/jobs/search" {
		t.Errorf("path = %s", cap.requests[0].URL.Path)
	}
	body := cap.bodies[0]
	if body["query"] != "data engineer" || body["location"] != "Berlin" || body["limit"] != float64(20) {
		t.Errorf("unexpected body %v", body)
	}
	if _, ok := body["remoteOnly"]; ok {
		t.Errorf("remoteOnly should be left out when false: %v", body)
	}
}

func TestHiringChangesSendsDomainsAndAnRFC3339Time(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":[{"domain":"stripe.com","totals":{"open":4,"opened":2,"closed":1}}]}`)
	})
	since := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	out, err := c.HiringChanges(context.Background(), []string{"stripe.com"}, since, nil)
	if err != nil {
		t.Fatalf("HiringChanges: %v", err)
	}
	if len(out) != 1 || out[0].Totals.Opened != 2 {
		t.Errorf("unexpected changes %+v", out)
	}
	if cap.requests[0].URL.Path != "/v1/web/index/jobs/changes" {
		t.Errorf("path = %s", cap.requests[0].URL.Path)
	}
	if cap.bodies[0]["since"] != "2026-10-01T00:00:00Z" {
		t.Errorf("since = %v", cap.bodies[0]["since"])
	}
}

func TestNewsPostsTheQueryAndWindow(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"query":"acme raises","status":"ok","results":[{"title":"Acme raises $10M","url":"https://example.com/a","publishedAt":"2026-11-04T10:00:00Z"}]}}`)
	})
	out, err := c.News(context.Background(), "acme raises", &NewsOptions{TimeRange: "day", Limit: 5})
	if err != nil {
		t.Fatalf("News: %v", err)
	}
	if out.Status != "ok" || len(out.Results) != 1 || out.Results[0].Source != nil {
		t.Errorf("unexpected news %+v", out)
	}
	if cap.requests[0].URL.Path != "/v1/web/news" {
		t.Errorf("path = %s", cap.requests[0].URL.Path)
	}
	body := cap.bodies[0]
	if body["query"] != "acme raises" || body["timeRange"] != "day" || body["limit"] != float64(5) {
		t.Errorf("unexpected body %v", body)
	}
	if _, ok := body["scrapeResults"]; ok {
		t.Errorf("scrapeResults should be left out when false: %v", body)
	}
}

func TestMapReadsEachLinkWithItsLastmod(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"url":"https://example.com","links":[{"url":"https://example.com/a","lastmod":"2026-10-20T00:00:00.000Z"},{"url":"https://example.com/b","lastmod":null}],"count":2,"total":53,"truncated":false}}`)
	})
	out, err := c.Map(context.Background(), "https://example.com", nil)
	if err != nil {
		t.Fatalf("Map: %v", err)
	}
	if len(out.Links) != 2 || out.Links[0].URL != "https://example.com/a" || out.Links[0].Lastmod == nil || out.Links[1].Lastmod != nil {
		t.Errorf("unexpected links %+v", out.Links)
	}
	if out.Total != 53 || cap.requests[0].URL.Path != "/v1/web/map" {
		t.Errorf("unexpected map %+v path %s", out, cap.requests[0].URL.Path)
	}
}

func TestA202IsFollowedUntilTheJobCompletes(t *testing.T) {
	callJobPoll = time.Millisecond
	polls := 0
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/web/scrape" {
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"jobId":"j-1","status":"running","poll":"/v1/web/jobs/j-1"}`)
			return
		}
		polls++
		if polls < 2 {
			_, _ = io.WriteString(w, `{"jobId":"j-1","status":"running"}`)
			return
		}
		_, _ = io.WriteString(w, `{"jobId":"j-1","status":"completed","result":{"data":{"url":"https://example.com","markdown":"# Hi"}}}`)
	})
	page, err := c.Scrape(context.Background(), "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if page.Markdown == nil || *page.Markdown != "# Hi" {
		t.Fatalf("got %+v", page)
	}
}

func TestAFailedJobReturnsTheErrorTheCallWouldHave(t *testing.T) {
	callJobPoll = time.Millisecond
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/web/scrape" {
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"jobId":"j-1","status":"running","poll":"/v1/web/jobs/j-1"}`)
			return
		}
		_, _ = io.WriteString(w, `{"jobId":"j-1","status":"failed","error":{"code":"SERVICE_UNAVAILABLE","message":"walled","status":503}}`)
	})
	_, err := c.Scrape(context.Background(), "https://example.com", nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "SERVICE_UNAVAILABLE" || apiErr.Status != 503 {
		t.Fatalf("got %v", err)
	}
}

func TestWaitsForRetryAfter(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			w.Header().Set("Retry-After", "1")
			writeJSON(w, 429, `{"success":false,"error":{"message":"slow"}}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":{"markdown":"ok"}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(2))
	started := time.Now()
	if _, err := c.Scrape(context.Background(), "https://example.com", nil); err != nil {
		t.Fatalf("Scrape: %v", err)
	}
	if elapsed := time.Since(started); elapsed < 950*time.Millisecond || calls != 2 {
		t.Errorf("elapsed=%v calls=%d", elapsed, calls)
	}
}

func TestReturnsAtOnceWhenAskedToWaitTooLong(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		writeJSON(w, 503, `{"success":false,"error":{"message":"later","details":{"retryAfterSeconds":900}}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(3))
	_, err := c.Scrape(context.Background(), "https://example.com", nil)
	apiErr, ok := err.(*Error)
	if !ok || apiErr.RetryAfter != 900 || calls != 1 {
		t.Errorf("err=%v calls=%d", err, calls)
	}
}

func TestReusesOneIdempotencyKeyAcrossRetries(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.Header().Set("Content-Type", "application/json")
		if len(keys) == 1 {
			writeJSON(w, 503, `{"success":false,"error":{"message":"busy"}}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":{"markdown":"ok"}}`)
	}))
	defer srv.Close()

	c, _ := New("hf_test", WithBaseURL(srv.URL), WithMaxRetries(2))
	for i := 0; i < 2; i++ {
		if _, err := c.Scrape(context.Background(), "https://example.com", nil); err != nil {
			t.Fatalf("Scrape: %v", err)
		}
	}
	if len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[1] == keys[2] {
		t.Errorf("keys = %v", keys)
	}
}

func TestCreateMonitorSendsFlatTargetsAsTheAPINamesThem(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, `{"success":true,"data":{"id":"mon_1","targets":[{"id":"t1","type":"site","url":"https://acme.com/blog","readNewPages":true}]}}`)
	})
	readNew := true
	m, err := c.CreateMonitor(context.Background(), MonitorInput{
		Name:     "Competitors",
		Schedule: MonitorSchedule{Every: "1h"},
		Targets: []MonitorTarget{
			{Type: "pages", URLs: []string{"https://acme.com/pricing"}, Goal: "a plan gets cheaper"},
			{Type: "site", URL: "https://acme.com/blog", ReadNewPages: &readNew},
			{Type: "search", Query: "acme funding"},
		},
		Email: "daily",
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	if cap.requests[0].Method+" "+cap.requests[0].URL.Path != "POST /v1/web/monitors" {
		t.Fatalf("sent %s %s", cap.requests[0].Method, cap.requests[0].URL.Path)
	}
	body := cap.bodies[0]
	targets := body["targets"].([]any)
	got := []string{
		targets[0].(map[string]any)["type"].(string), targets[0].(map[string]any)["goal"].(string),
		targets[1].(map[string]any)["url"].(string), targets[2].(map[string]any)["query"].(string),
		body["schedule"].(map[string]any)["every"].(string), body["email"].(string),
		m.Targets[0].Type, m.Targets[0].URL,
	}
	want := []string{"pages", "a plan gets cheaper", "https://acme.com/blog", "acme funding", "1h", "daily", "site", "https://acme.com/blog"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, has := targets[2].(map[string]any)["urls"]; has {
		t.Errorf("a search target carried an empty urls field: %v", targets[2])
	}
}

func TestMonitorRoutes(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/monitors") || strings.HasSuffix(r.URL.Path, "/checks") {
			writeJSON(w, 200, `{"success":true,"data":[]}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":{"id":"x","status":"completed","changes":[{"url":"u","status":"new","judge":{"match":true,"reason":"r"}}]}}`)
	})
	ctx := context.Background()
	if _, err := c.ListMonitors(ctx, &MonitorPage{Limit: 10, Offset: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateMonitor(ctx, "mon_1", MonitorChanges{Status: "paused"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RunMonitor(ctx, "mon_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListMonitorChecks(ctx, "mon_1", &MonitorPage{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	check, err := c.GetMonitorCheck(ctx, "mon_1", "chk 1")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMonitor(ctx, "mon_1"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range cap.requests {
		got = append(got, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery)
	}
	want := []string{
		"GET /v1/web/monitors?limit=10&offset=20",
		"PATCH /v1/web/monitors/mon_1?",
		"POST /v1/web/monitors/mon_1/run?",
		"GET /v1/web/monitors/mon_1/checks?limit=5",
		"GET /v1/web/monitors/mon_1/checks/chk%201?",
		"DELETE /v1/web/monitors/mon_1?",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v, want %v", got, want)
	}
	if check.Changes[0].Status != "new" || !check.Changes[0].Judge.Match {
		t.Errorf("check decoded as %+v", check.Changes[0])
	}
}

func TestEnrichCompanyByDomainOrLinkedinPage(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"company":{"id":"org_1","domain":"stripe.com","name":"Stripe","headquarters":{"country":"US"}},"enriching":false}}`)
	})
	got, err := c.EnrichCompany(context.Background(), "stripe.com")
	if err != nil {
		t.Fatalf("EnrichCompany: %v", err)
	}
	if got == nil || got.Company.Domain != "stripe.com" || got.Company.Headquarters.Country == nil || *got.Company.Headquarters.Country != "US" {
		t.Errorf("unexpected company %+v", got)
	}
	if _, err := c.EnrichCompanyByLinkedin(context.Background(), "https://www.linkedin.com/company/stripe/"); err != nil {
		t.Fatalf("EnrichCompanyByLinkedin: %v", err)
	}
	if q := cap.requests[0].URL.Query(); cap.requests[0].Method != http.MethodGet || q.Get("domain") != "stripe.com" {
		t.Errorf("enrich by domain sent %s %s", cap.requests[0].Method, cap.requests[0].URL)
	}
	if q := cap.requests[1].URL.Query(); q.Get("linkedin") != "https://www.linkedin.com/company/stripe/" || q.Has("domain") {
		t.Errorf("enrich by LinkedIn sent %s", cap.requests[1].URL)
	}
}

func TestANullDataAnswerIsNilNotAnEmptyValue(t *testing.T) {
	c, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":null,"meta":{"requestId":"req_1"}}`)
	})
	company, err := c.EnrichCompany(context.Background(), "nobody.example")
	if err != nil || company != nil {
		t.Errorf("EnrichCompany = %+v, %v; want nil, nil", company, err)
	}
	brand, err := c.Brand(context.Background(), "nobody.example")
	if err != nil || brand != nil {
		t.Errorf("Brand = %+v, %v; want nil, nil", brand, err)
	}
}

func TestSearchCompaniesPostsTheFiltersAndReturnsThePage(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"results":[{"id":"org_1","domain":"acme.de"}],"nextCursor":"eyJvIjoxfQ","total":184,"totalIsLowerBound":false}}`)
	})
	page, err := c.SearchCompanies(context.Background(), &CompanySearchOptions{
		Query:                "payroll",
		Countries:            []string{"DE"},
		EmployeeCountBuckets: []string{"11-50"},
		IncludeTotal:         true,
	})
	if err != nil {
		t.Fatalf("SearchCompanies: %v", err)
	}
	if len(page.Results) != 1 || page.NextCursor == nil || *page.NextCursor != "eyJvIjoxfQ" || page.Total == nil || *page.Total != 184 {
		t.Errorf("unexpected page %+v", page)
	}
	if cap.requests[0].URL.Path != "/v1/web/companies/search" {
		t.Errorf("path = %s", cap.requests[0].URL.Path)
	}
	body := cap.bodies[0]
	if body["query"] != "payroll" || body["includeTotal"] != true || len(body) != 4 {
		t.Errorf("unexpected body %v", body)
	}
}

func TestResolveCompanySendsTheNameWithItsHints(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"candidates":[{"company":{"id":"org_1","domain":"stripe.com"},"score":1,"matchedOn":["domain"]}]}}`)
	})
	candidates, err := c.ResolveCompany(context.Background(), "Stripe", &CompanyResolveHints{Country: "US"})
	if err != nil {
		t.Fatalf("ResolveCompany: %v", err)
	}
	if len(candidates) != 1 || candidates[0].Company.Domain != "stripe.com" || candidates[0].Score != 1 {
		t.Errorf("unexpected candidates %+v", candidates)
	}
	if body := cap.bodies[0]; body["name"] != "Stripe" || body["country"] != "US" || len(body) != 2 {
		t.Errorf("unexpected body %v", body)
	}
	if _, err := c.ResolveCompany(context.Background(), "Stripe", nil); err != nil {
		t.Fatalf("ResolveCompany without hints: %v", err)
	}
	if body := cap.bodies[1]; len(body) != 1 || body["name"] != "Stripe" {
		t.Errorf("unexpected body without hints %v", body)
	}
}

func TestSearchInvestorsPostsTheFiltersAndReturnsThePage(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"results":[{"id":"inv_1","kind":"investor","name":"Acme Ventures","type":"vc","headquarters":{"country":"IN"},"portfolio":{"companies":214,"stages":["seed"]}}],"nextCursor":"eyJvIjoxfQ","total":96,"totalIsLowerBound":false}}`)
	})
	page, err := c.SearchInvestors(context.Background(), &InvestorSearchOptions{
		Types:             []string{"vc"},
		Stages:            []string{"seed"},
		LastInvestedAfter: "2026-01-01",
		Sort:              "portfolioSize",
	})
	if err != nil {
		t.Fatalf("SearchInvestors: %v", err)
	}
	if len(page.Results) != 1 || page.Results[0].Kind != InvestorDtoKindInvestor || page.Results[0].Portfolio.Companies != 214 || page.NextCursor == nil || *page.NextCursor != "eyJvIjoxfQ" {
		t.Errorf("unexpected page %+v", page)
	}
	if cap.requests[0].Method != http.MethodPost || cap.requests[0].URL.Path != "/v1/web/investors/search" {
		t.Errorf("sent %s %s", cap.requests[0].Method, cap.requests[0].URL.Path)
	}
	if body := cap.bodies[0]; body["sort"] != "portfolioSize" || body["lastInvestedAfter"] != "2026-01-01" || len(body) != 4 {
		t.Errorf("unexpected body %v", body)
	}
}

func TestGetInvestorReadsOneInvestorAndNilForAnUnknownId(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/inv_1") {
			writeJSON(w, 200, `{"success":true,"data":{"investor":{"id":"inv_1","kind":"company","name":"Acme Corp","portfolio":{"companies":3,"stages":[]}}}}`)
			return
		}
		writeJSON(w, 200, `{"success":true,"data":null}`)
	})
	found, err := c.GetInvestor(context.Background(), "inv_1")
	if err != nil {
		t.Fatalf("GetInvestor: %v", err)
	}
	if found == nil || found.Investor.ID != "inv_1" || found.Investor.Kind != InvestorDtoKindCompany || found.Investor.Portfolio.Companies != 3 {
		t.Errorf("unexpected investor %+v", found)
	}
	missing, err := c.GetInvestor(context.Background(), "nobody")
	if err != nil || missing != nil {
		t.Errorf("GetInvestor(nobody) = %+v, %v; want nil, nil", missing, err)
	}
	if cap.requests[0].Method != http.MethodGet || cap.requests[0].URL.Path != "/v1/web/investors/inv_1" {
		t.Errorf("sent %s %s", cap.requests[0].Method, cap.requests[0].URL.Path)
	}
}

func TestInvestorPortfolioSendsTheCursorAndLimit(t *testing.T) {
	c, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"companies":[{"company":{"id":"org_1","name":"Northwind","domain":"northwind.ai"},"rounds":2,"stages":["seed","series-a"],"lastInvestedAt":"2026-03-03T00:00:00.000Z"}],"nextCursor":null,"total":1}}`)
	})
	page, err := c.InvestorPortfolio(context.Background(), "inv_1", &InvestorPortfolioOptions{Cursor: "eyJvIjoxMH0", Limit: 25})
	if err != nil {
		t.Fatalf("InvestorPortfolio: %v", err)
	}
	if page == nil || len(page.Companies) != 1 || page.Companies[0].Rounds != 2 || page.Companies[0].Company.Domain == nil || *page.Companies[0].Company.Domain != "northwind.ai" || page.NextCursor != nil {
		t.Errorf("unexpected page %+v", page)
	}
	req := cap.requests[0]
	if req.URL.Path != "/v1/web/investors/inv_1/portfolio" || req.URL.Query().Get("cursor") != "eyJvIjoxMH0" || req.URL.Query().Get("limit") != "25" {
		t.Errorf("sent %s", req.URL)
	}
	if _, err := c.InvestorPortfolio(context.Background(), "inv_1", nil); err != nil {
		t.Fatalf("InvestorPortfolio without options: %v", err)
	}
	if cap.requests[1].URL.RawQuery != "" {
		t.Errorf("sent a query without options: %s", cap.requests[1].URL.RawQuery)
	}
}
