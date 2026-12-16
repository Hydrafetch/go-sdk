package hydrafetch

type Format string

const (
	FormatMarkdown   Format = "markdown"
	FormatHTML       Format = "html"
	FormatRawHTML    Format = "rawHtml"
	FormatLinks      Format = "links"
	FormatStructured Format = "structured"
	FormatSummary    Format = "summary"
	FormatJSON       Format = "json"
	FormatBrand      Format = "brand"
)

type ScrapeOptions struct {
	Formats            []Format          `json:"formats,omitempty"`
	MaxAge             int               `json:"maxAge,omitempty"`
	CacheOnly          bool              `json:"cacheOnly,omitempty"`
	StoreInCache       *bool             `json:"storeInCache,omitempty"`
	PreferStructure    bool              `json:"preferStructure,omitempty"`
	OnlyMainContent    *bool             `json:"onlyMainContent,omitempty"`
	IncludeTags        []string          `json:"includeTags,omitempty"`
	ExcludeTags        []string          `json:"excludeTags,omitempty"`
	RemoveBase64Images *bool             `json:"removeBase64Images,omitempty"`
	BlockAds           *bool             `json:"blockAds,omitempty"`
	DismissCookies     *bool             `json:"dismissCookies,omitempty"`
	DismissPopups      *bool             `json:"dismissPopups,omitempty"`
	Render             bool              `json:"render,omitempty"`
	IncludeLinks       *bool             `json:"includeLinks,omitempty"`
	WaitFor            int               `json:"waitFor,omitempty"`
	WaitForSelector    string            `json:"waitForSelector,omitempty"`
	Mobile             bool              `json:"mobile,omitempty"`
	Timeout            int               `json:"timeout,omitempty"`
	Location           *Location         `json:"location,omitempty"`
	Headers            map[string]string `json:"headers,omitempty"`
	Method             string            `json:"method,omitempty"`
	Body               string            `json:"body,omitempty"`
	JSONOptions        map[string]any    `json:"jsonOptions,omitempty"`
}

type MapOptions struct {
	IncludeLinks          bool   `json:"includeLinks,omitempty"`
	Limit                 int    `json:"limit,omitempty"`
	Search                string `json:"search,omitempty"`
	Sitemap               string `json:"sitemap,omitempty"`
	SitemapInclude        string `json:"sitemapInclude,omitempty"`
	SitemapExclude        string `json:"sitemapExclude,omitempty"`
	IncludeSubdomains     bool   `json:"includeSubdomains,omitempty"`
	IgnoreQueryParameters bool   `json:"ignoreQueryParameters,omitempty"`
	Order                 string `json:"order,omitempty"`
	Before                string `json:"before,omitempty"`
	Offset                int    `json:"offset,omitempty"`
}

type SearchOptions struct {
	Limit          int            `json:"limit,omitempty"`
	ScrapeResults  bool           `json:"scrapeResults,omitempty"`
	ScrapeOptions  *ScrapeOptions `json:"scrapeOptions,omitempty"`
	TimeRange      string         `json:"timeRange,omitempty"`
	Country        string         `json:"country,omitempty"`
	IncludeDomains []string       `json:"includeDomains,omitempty"`
	ExcludeDomains []string       `json:"excludeDomains,omitempty"`
}

type ExtractOptions struct {
	Schema          map[string]any    `json:"schema,omitempty"`
	Prompt          string            `json:"prompt,omitempty"`
	PreferStructure bool              `json:"preferStructure,omitempty"`
	EnableWebSearch bool              `json:"enableWebSearch,omitempty"`
	ShowSources     bool              `json:"showSources,omitempty"`
	ShowConfidence  bool              `json:"showConfidence,omitempty"`
	MergeEntities   bool              `json:"mergeEntities,omitempty"`
	MaxAge          int               `json:"maxAge,omitempty"`
	Location        *Location         `json:"location,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
}

type CrawlOptions struct {
	Limit                 int            `json:"limit,omitempty"`
	MaxDepth              int            `json:"maxDepth,omitempty"`
	IncludePaths          []string       `json:"includePaths,omitempty"`
	ExcludePaths          []string       `json:"excludePaths,omitempty"`
	CrawlEntireDomain     bool           `json:"crawlEntireDomain,omitempty"`
	AllowSubdomains       bool           `json:"allowSubdomains,omitempty"`
	AllowExternalLinks    bool           `json:"allowExternalLinks,omitempty"`
	IgnoreQueryParameters bool           `json:"ignoreQueryParameters,omitempty"`
	Sitemap               string         `json:"sitemap,omitempty"`
	Webhook               *Webhook       `json:"webhook,omitempty"`
	ScrapeOptions         *ScrapeOptions `json:"scrapeOptions,omitempty"`
}

type BatchOptions struct {
	Webhook       *Webhook       `json:"webhook,omitempty"`
	ScrapeOptions *ScrapeOptions `json:"scrapeOptions,omitempty"`
}

type LogoOptions struct {
	Theme string
	Type  string
}

type StyleguideOptions struct {
	MaxAge *int
}

type ScreenshotOptions struct {
	FullPage       bool   `json:"fullPage,omitempty"`
	WaitFor        int    `json:"waitFor,omitempty"`
	Timeout        int    `json:"timeout,omitempty"`
	MaxAge         int    `json:"maxAge,omitempty"`
	Viewport       string `json:"viewport,omitempty"`
	ViewportWidth  int    `json:"viewportWidth,omitempty"`
	ViewportHeight int    `json:"viewportHeight,omitempty"`
	DismissCookies *bool  `json:"dismissCookies,omitempty"`
	DismissPopups  *bool  `json:"dismissPopups,omitempty"`
}

type RateResultInput struct {
	RequestID string   `json:"requestId,omitempty"`
	URL       string   `json:"url,omitempty"`
	Rating    Rating   `json:"rating"`
	Reasons   []string `json:"reasons,omitempty"`
	Note      string   `json:"note,omitempty"`
}

// SearchJobsOptions narrows a jobs search. Each 10 jobs returned cost 1 credit.
type SearchJobsOptions struct {
	Location            string `json:"location,omitempty"`
	Country             string `json:"country,omitempty"`
	RemoteOnly          bool   `json:"remoteOnly,omitempty"`
	VisaSponsorship     *bool  `json:"visaSponsorship,omitempty"`
	MaxExperienceYears  *int   `json:"maxExperienceYears,omitempty"`
	MaxEducation        string `json:"maxEducation,omitempty"`
	PostedWithinDays    int    `json:"postedWithinDays,omitempty"`
	Limit               int    `json:"limit,omitempty"`
	IncludeDescriptions bool   `json:"includeDescriptions,omitempty"`
}

type HiringChangesOptions struct {
	IncludeDescriptions bool `json:"includeDescriptions,omitempty"`
}

// CompanySearchOptions narrows a company search. Each company returned costs 1 credit; the total is free.
// Since takes a date like 2026-11-01. Pass a page's NextCursor back as Cursor, with the same filters.
type CompanySearchOptions struct {
	Query                string   `json:"query,omitempty"`
	Domain               string   `json:"domain,omitempty"`
	Countries            []string `json:"countries,omitempty"`
	IndustryGroups       []string `json:"industryGroups,omitempty"`
	EmployeeCountBuckets []string `json:"employeeCountBuckets,omitempty"`
	NaicsCode            string   `json:"naicsCode,omitempty"`
	FoundedYearMin       int      `json:"foundedYearMin,omitempty"`
	FoundedYearMax       int      `json:"foundedYearMax,omitempty"`
	Since                string   `json:"since,omitempty"`
	Cursor               string   `json:"cursor,omitempty"`
	Limit                int      `json:"limit,omitempty"`
	IncludeTotal         bool     `json:"includeTotal,omitempty"`
}

// CompanyResolveHints are what else you know about the company you are matching by name.
type CompanyResolveHints struct {
	Domain   string `json:"domain,omitempty"`
	Country  string `json:"country,omitempty"`
	Linkedin string `json:"linkedin,omitempty"`
}

// InvestorSearchOptions narrows an investor search. Each investor returned costs 1 credit; the total is free.
// Types are vc, pe, cvc, growth, family_office, accelerator, syndicate, angel_network, angel and other.
// Sort is changed (the default), portfolioSize or lastInvested. LastInvestedAfter and Since take a date like 2026-11-01.
// Pass a page's NextCursor back as Cursor, with the same filters and sort.
type InvestorSearchOptions struct {
	Query             string   `json:"query,omitempty"`
	Domain            string   `json:"domain,omitempty"`
	Types             []string `json:"types,omitempty"`
	Stages            []string `json:"stages,omitempty"`
	Countries         []string `json:"countries,omitempty"`
	LastInvestedAfter string   `json:"lastInvestedAfter,omitempty"`
	MinPortfolioSize  int      `json:"minPortfolioSize,omitempty"`
	Sort              string   `json:"sort,omitempty"`
	Since             string   `json:"since,omitempty"`
	Cursor            string   `json:"cursor,omitempty"`
	Limit             int      `json:"limit,omitempty"`
	IncludeTotal      bool     `json:"includeTotal,omitempty"`
}

// InvestorPortfolioOptions pages a portfolio. Each 10 companies returned cost 1 credit.
type InvestorPortfolioOptions struct {
	Cursor string
	Limit  int
}

// NewsOptions narrows a news search. A search costs 1 credit, and one that finds nothing is free.
type NewsOptions struct {
	Limit          int            `json:"limit,omitempty"`
	TimeRange      string         `json:"timeRange,omitempty"`
	Country        string         `json:"country,omitempty"`
	IncludeDomains []string       `json:"includeDomains,omitempty"`
	ExcludeDomains []string       `json:"excludeDomains,omitempty"`
	ScrapeResults  bool           `json:"scrapeResults,omitempty"`
	ScrapeOptions  *ScrapeOptions `json:"scrapeOptions,omitempty"`
	MaxAge         int            `json:"maxAge,omitempty"`
}

type Usage = WebUsageDto

type Metadata = WebScrapeMetadataDto

type Location struct {
	Country   string   `json:"country,omitempty"`
	Languages []string `json:"languages,omitempty"`
}

type ScrapeResult = WebScrapeDataDto

type MapLink = MapURLEntryDto

type MapResult = MapResultDto

type SearchItem = SearchResultItemDto

type SearchResult = SearchResultDto

type ExtractItem = ExtractItemResultDto

type ExtractResult = ExtractResultDto

type Webhook = WebhookDto

type JobPage = CrawlPageResultDto

type Job = CrawlStatusPageDto

// StatusPage picks which pages a status call returns: Limit 0 reads only the progress.
type StatusPage struct {
	Offset *int
	Limit  *int
}

type BatchAccepted = BatchAcceptedDto

func (j *CrawlStatusPageDto) Done() bool {
	switch string(j.Status) {
	case "completed", "failed", "cancelled":
		return true
	}
	return false
}

type BrandResult = WebBrandDataDto

type LogoResult = LogoDescriptionDto

type StyleguideResult = WebStyleguideDataDto

type ScreenshotResult = WebScreenshotDataDto

type PageImage = WebImageDto

type ImagesResult = WebImagesDataDto

type Rating = ResultFeedbackDataDtoRating

const (
	RatingGood Rating = "good"
	RatingBad  Rating = "bad"
)

type RateResultResponse = ResultFeedbackDataDto

type JobPay = JobsIndexPayDto

type OpenJob = JobsIndexJobDto

type HiringCounts = JobsIndexCountsDto

type HiringChangePosting = JobsIndexChangePostingDto

type CompanyHiringChanges = JobsIndexCompanyChangesDto

type Company = CompanyDto

type CompanyHeadquarters = CompanyHeadquartersDto

type CompanyFieldSource = CompanyFieldSourceDto

type CompanyData = CompanyDataDto

type CompanySearchPage = CompanySearchDataDto

type CompanyCandidate = CompanyCandidateDto

type Investor = InvestorDto

type InvestorPortfolioSummary = InvestorPortfolioSummaryDto

type InvestorData = InvestorDataDto

type InvestorSearchPage = InvestorSearchDataDto

type Investment = InvestmentDto

type InvestedCompany = InvestedCompanyDto

type InvestorPortfolioPage = InvestorPortfolioDataDto

type NewsArticle = NewsResultItemDto

type NewsResult = NewsResultDto

type MonitorTarget struct {
	ID             string         `json:"id,omitempty"`
	Type           string         `json:"type"`
	URLs           []string       `json:"urls,omitempty"`
	Selector       []string       `json:"selector,omitempty"`
	Ignore         []string       `json:"ignore,omitempty"`
	TriggerOn      []string       `json:"triggerOn,omitempty"`
	ScrapeOptions  *ScrapeOptions `json:"scrapeOptions,omitempty"`
	URL            string         `json:"url,omitempty"`
	IncludePaths   []string       `json:"includePaths,omitempty"`
	ExcludePaths   []string       `json:"excludePaths,omitempty"`
	ReadNewPages   *bool          `json:"readNewPages,omitempty"`
	Query          string         `json:"query,omitempty"`
	TimeRange      string         `json:"timeRange,omitempty"`
	Country        string         `json:"country,omitempty"`
	IncludeDomains []string       `json:"includeDomains,omitempty"`
	ExcludeDomains []string       `json:"excludeDomains,omitempty"`
	Limit          *int           `json:"limit,omitempty"`
	Goal           string         `json:"goal,omitempty"`
}

type MonitorSchedule = MonitorScheduleDto

type MonitorWebhook = MonitorWebhookDto

type MonitorInput struct {
	Name          string          `json:"name"`
	Schedule      MonitorSchedule `json:"schedule"`
	Targets       []MonitorTarget `json:"targets"`
	Webhook       *MonitorWebhook `json:"webhook,omitempty"`
	RetentionDays *int            `json:"retentionDays,omitempty"`
	Email         string          `json:"email,omitempty"`
}

type MonitorChanges struct {
	Name          string           `json:"name,omitempty"`
	Schedule      *MonitorSchedule `json:"schedule,omitempty"`
	Targets       []MonitorTarget  `json:"targets,omitempty"`
	Webhook       *MonitorWebhook  `json:"webhook,omitempty"`
	RetentionDays *int             `json:"retentionDays,omitempty"`
	Email         string           `json:"email,omitempty"`
	Status        string           `json:"status,omitempty"`
}

type MonitorCheckSummary = MonitorCheckSummaryDto

type MonitorJudge = MonitorJudgeDto

type MonitorFieldChange = MonitorFieldChangeDto

type Monitor struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name"`
	Status        string                     `json:"status"`
	PausedReason  *string                    `json:"pausedReason"`
	Schedule      MonitorScheduleResponseDto `json:"schedule"`
	Targets       []MonitorTarget            `json:"targets"`
	Webhook       *MonitorWebhookResponseDto `json:"webhook"`
	RetentionDays int                        `json:"retentionDays"`
	Email         string                     `json:"email"`
	NextRunAt     *string                    `json:"nextRunAt"`
	LastRunAt     *string                    `json:"lastRunAt"`
	LastCheck     *MonitorCheckSummary       `json:"lastCheck"`
	CreatedAt     string                     `json:"createdAt"`
}

type MonitorChange struct {
	URL          string               `json:"url"`
	TargetID     string               `json:"targetId"`
	Status       string               `json:"status"`
	Title        *string              `json:"title"`
	Excerpt      *string              `json:"excerpt"`
	Judge        *MonitorJudge        `json:"judge"`
	Diff         *string              `json:"diff"`
	FieldChanges []MonitorFieldChange `json:"fieldChanges"`
	Error        *string              `json:"error"`
	DetectedAt   string               `json:"detectedAt"`
}

type MonitorCheck struct {
	MonitorCheckSummary
	MonitorID string          `json:"monitorId"`
	Changes   []MonitorChange `json:"changes"`
}

type MonitorPage struct {
	Limit  int
	Offset int
}
