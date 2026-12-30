package douyin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

const (
	CreatorHomeURL          = "https://creator.douyin.com/"
	CreatorDashURL          = "https://creator.douyin.com/creator-micro/home"
	CreatorStatsOverviewURL = "https://creator.douyin.com/creator-micro/data/stats/overview"
	CreatorFollowerStatsURL = "https://creator.douyin.com/creator-micro/data/stats/follower/portrait"
	CreatorManageURL        = "https://creator.douyin.com/creator-micro/content/manage"
	CreatorCommentURL       = "https://creator.douyin.com/creator-micro/interactive/comment"
	CreatorUploadURL        = "https://creator.douyin.com/creator-micro/content/upload"
)

var allowedHosts = map[string]bool{
	"creator.douyin.com": true,
	"www.douyin.com":     true,
}

type RodEngine struct {
	UserDataDir  string
	ChromiumPath string
	Headless     bool
	browserMu    sync.Mutex
}

func (e *RodEngine) acquireBrowserLock() (func(), error) {
	if !e.browserMu.TryLock() {
		return nil, errors.New("当前已有扫码、同步或发布任务正在使用本机浏览器，请等待完成后再试")
	}
	return func() { e.browserMu.Unlock() }, nil
}

type PublishPayload struct {
	VideoPath       string
	CoverVertical   string
	CoverHorizontal string
	Title           string
	Description     string
	Tags            []string
}

type SyncedCreatorResult struct {
	Nickname         string
	DouyinID         string
	Avatar           string
	Signature        string
	VerifiedLabel    string
	Followers        int64
	FollowersDelta7d int64
	Following        int64
	TotalLikes       int64
	VideoCount       int64
	CookieCount      int
	DailyTrend       []map[string]any
	Videos           []map[string]any
	Comments         []map[string]any
	Diagnostic       map[string]any
}

func NewRodEngine(dataDir, chromiumPath string, headless bool) *RodEngine {
	return &RodEngine{
		UserDataDir:  filepath.Join(dataDir, "chromium-profile"),
		ChromiumPath: chromiumPath,
		Headless:     headless,
	}
}

func validateDouyinURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "https" || !allowedHosts[u.Hostname()] {
		return fmt.Errorf("disallowed target host: %s", u.Hostname())
	}
	return nil
}

func (e *RodEngine) launchBrowser(headless bool) (*rod.Browser, error) {
	if err := os.MkdirAll(e.UserDataDir, 0o750); err != nil {
		return nil, err
	}
	l := launcher.New().
		UserDataDir(e.UserDataDir).
		Headless(headless).
		Delete("enable-automation").
		Set("disable-blink-features", "AutomationControlled").
		Set("window-size", "1280,860").
		Set("lang", "zh-CN")

	binPath := strings.TrimSpace(e.ChromiumPath)
	if binPath == "" {
		// Prefer system Chrome/Edge on Windows/macOS so Douyin trusts the browser environment
		if found, ok := launcher.LookPath(); ok && found != "" {
			binPath = found
		}
	}
	if binPath != "" {
		l = l.Bin(binPath)
	}

	controlURL, err := l.Launch()
	if err != nil {
		return nil, fmt.Errorf("启动本机浏览器失败: %w", err)
	}
	browser := rod.New().ControlURL(controlURL)
	if err := browser.Connect(); err != nil {
		return nil, fmt.Errorf("连接本机浏览器失败: %w", err)
	}
	return browser, nil
}

func applyStealth(page *rod.Page) {
	// EvalOnNewDocument runs raw JS before any page script executes (must be an IIFE).
	// Also installs a passive read-only fetch/XHR JSON response tap so Douyin's own
	// signed frontend API responses are captured reliably without altering requests.
	_, _ = page.EvalOnNewDocument(`(() => {
		try {
			Object.defineProperty(navigator, 'webdriver', { get: () => undefined });
		} catch (_) {}
		try {
			if (!window.__dpTapInstalled) {
				window.__dpTapInstalled = true;
				window.__dpCaptured = [];
				const pushEntry = (url, status, body) => {
					try {
						if (!body || typeof body !== 'string') return;
						const trimmed = body.trim();
						if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return;
						window.__dpCaptured.push({
							url: String(url || ''),
							status: Number(status || 0),
							body: trimmed.slice(0, 350000)
						});
						if (window.__dpCaptured.length > 60) {
							window.__dpCaptured.shift();
						}
					} catch (_) {}
				};
				const origFetch = window.fetch;
				if (typeof origFetch === 'function') {
					window.fetch = function(...args) {
						const reqUrl = typeof args[0] === 'string' ? args[0] : (args[0] && args[0].url ? args[0].url : '');
						return origFetch.apply(this, args).then((res) => {
							try {
								const clone = res.clone();
								clone.text().then((txt) => pushEntry(res.url || reqUrl, res.status, txt)).catch(() => {});
							} catch (_) {}
							return res;
						});
					};
				}
				const origOpen = XMLHttpRequest.prototype.open;
				const origSend = XMLHttpRequest.prototype.send;
				XMLHttpRequest.prototype.open = function(method, url, ...rest) {
					this.__dpUrl = String(url || '');
					return origOpen.call(this, method, url, ...rest);
				};
				XMLHttpRequest.prototype.send = function(...args) {
					this.addEventListener('load', function() {
						try {
							if (!this.responseType || this.responseType === 'text') {
								pushEntry(this.responseURL || this.__dpUrl, this.status, this.responseText);
							}
						} catch (_) {}
					});
					return origSend.apply(this, args);
				};
			}
		} catch (_) {}
	})();`)
}

func (e *RodEngine) openStealthPage(ctx context.Context, browser *rod.Browser, targetURL string) (*rod.Page, error) {
	page, err := browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return nil, err
	}
	page = page.Context(ctx)
	applyStealth(page)
	if err := page.Navigate(targetURL); err != nil {
		return nil, err
	}
	_ = page.WaitLoad()
	return page, nil
}

func hasAuthSessionCookie(browser *rod.Browser) (bool, int) {
	cookies, err := browser.GetCookies()
	if err != nil {
		return false, 0
	}
	douyinCount := 0
	hasSession := false
	for _, c := range cookies {
		if strings.Contains(c.Domain, "douyin.com") {
			douyinCount++
			name := strings.ToLower(c.Name)
			if (name == "sessionid" ||
				name == "sessionid_ss" ||
				name == "sid_tt" ||
				name == "sid_guard" ||
				name == "uid_tt" ||
				name == "uid_tt_ss") && strings.TrimSpace(c.Value) != "" {
				hasSession = true
			}
		}
	}
	return hasSession, douyinCount
}

func findLoggedInCreatorPage(browser *rod.Browser, fallback *rod.Page) (*rod.Page, bool) {
	hasCookie, _ := hasAuthSessionCookie(browser)
	if !hasCookie {
		return nil, false
	}
	pages, err := browser.Pages()
	if err == nil {
		for _, p := range pages {
			info, infoErr := p.Info()
			if infoErr != nil {
				continue
			}
			urlLower := strings.ToLower(info.URL)
			if strings.Contains(urlLower, "creator.douyin.com/creator-micro/") && !strings.Contains(urlLower, "login") {
				return p, true
			}
		}
	}
	if fallback != nil {
		if info, infoErr := fallback.Info(); infoErr == nil {
			urlLower := strings.ToLower(info.URL)
			if strings.Contains(urlLower, "creator.douyin.com/creator-micro/") && !strings.Contains(urlLower, "login") {
				return fallback, true
			}
		}
	}
	return nil, false
}

// OpenQRLoginAndSync opens a visible browser window to creator.douyin.com,
// waits for the user to finish scanning QR code, and automatically scrapes
// real UP主 profile, published videos, and comments before closing.
func (e *RodEngine) OpenQRLoginAndSync(
	ctx context.Context,
	onProgress func(status, message string),
) (*SyncedCreatorResult, error) {
	if err := validateDouyinURL(CreatorHomeURL); err != nil {
		return nil, err
	}
	release, err := e.acquireBrowserLock()
	if err != nil {
		return nil, err
	}
	defer release()
	if onProgress != nil {
		onProgress("waiting", "正在拉起本机浏览器，打开抖音创作者中心...")
	}

	browser, err := e.launchBrowser(false)
	if err != nil {
		return nil, err
	}
	defer browser.Close()

	hadCookieBefore, _ := hasAuthSessionCookie(browser)
	page, err := e.openStealthPage(ctx, browser, CreatorHomeURL)
	if err != nil {
		return nil, fmt.Errorf("打开抖音创作者中心页面失败: %w", err)
	}

	if onProgress != nil {
		onProgress("waiting", "请在弹出的浏览器窗口中使用抖音 App 扫码登录（登录成功后会自动读取 UP 主资料与视频，无需手动填写昵称）")
	}

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	activePage := page
	loggedIn := false
	triedExistingRedirect := false
	startAt := time.Now()

	for !loggedIn {
		select {
		case <-ctx.Done():
			return nil, errors.New("扫码登录超时（超过 3 分钟未完成），请重新点击扫码登录")
		case <-ticker.C:
			if matchedPage, ok := findLoggedInCreatorPage(browser, page); ok {
				activePage = matchedPage.Context(ctx)
				loggedIn = true
				break
			}
			hasNow, _ := hasAuthSessionCookie(browser)
			// Case 1: Fresh auth cookie appeared after user scanned QR code
			if !hadCookieBefore && hasNow {
				if onProgress != nil {
					onProgress("syncing", "检测到抖音已下发登录凭证，正在等待页面跳转完成...")
				}
				time.Sleep(3500 * time.Millisecond)
				if matchedPage, ok := findLoggedInCreatorPage(browser, page); ok {
					activePage = matchedPage.Context(ctx)
					loggedIn = true
					break
				}
				_ = page.Navigate(CreatorDashURL)
				_ = page.WaitLoad()
				time.Sleep(2500 * time.Millisecond)
				if matchedPage, ok := findLoggedInCreatorPage(browser, page); ok {
					activePage = matchedPage.Context(ctx)
					loggedIn = true
					break
				}
				// If still bounced back (e.g. secondary SMS check), keep waiting without looping reloads
				hadCookieBefore = true
			}
			// Case 2: Already had valid cookies from a previous login — try entering dashboard once
			if hadCookieBefore && hasNow && !triedExistingRedirect && time.Since(startAt) > 3*time.Second {
				triedExistingRedirect = true
				_ = page.Navigate(CreatorDashURL)
				_ = page.WaitLoad()
				time.Sleep(2 * time.Second)
				if matchedPage, ok := findLoggedInCreatorPage(browser, page); ok {
					activePage = matchedPage.Context(ctx)
					loggedIn = true
				}
			}
		}
	}

	log.Printf("[douyin] QR login confirmed, waiting for Douyin cookies to settle...")
	if onProgress != nil {
		onProgress("syncing", "已检测到扫码登录成功，正在自动读取 UP 主昵称、粉丝、已发布视频与评论...")
	}
	// Let Douyin finish async redirects and flush cookies/localStorage into UserDataDir
	time.Sleep(3 * time.Second)

	return e.scrapeCreatorWorkspace(ctx, browser, activePage, onProgress)
}

// SyncWithSavedSession reuses the persisted UserDataDir chromium profile to pull fresh creator data.
func (e *RodEngine) SyncWithSavedSession(
	ctx context.Context,
	onProgress func(status, message string),
) (*SyncedCreatorResult, error) {
	release, err := e.acquireBrowserLock()
	if err != nil {
		return nil, err
	}
	defer release()

	browser, err := e.launchBrowser(e.Headless)
	if err != nil {
		return nil, err
	}
	defer browser.Close()

	page, err := e.openStealthPage(ctx, browser, CreatorDashURL)
	if err != nil {
		return nil, err
	}
	time.Sleep(2500 * time.Millisecond)

	matchedPage, ok := findLoggedInCreatorPage(browser, page)
	if !ok {
		return nil, errors.New("本地抖音登录态已失效或尚未登录，请重新点击「扫码登录」")
	}
	return e.scrapeCreatorWorkspace(ctx, browser, matchedPage.Context(ctx), onProgress)
}

// ImportCookieAndSync injects user-supplied Douyin creator cookies into the Rod profile
// and immediately fetches the real UP主 profile, videos, and comments.
func (e *RodEngine) ImportCookieAndSync(
	ctx context.Context,
	rawCookie string,
) (*SyncedCreatorResult, error) {
	pairs := strings.Split(rawCookie, ";")
	var params []*proto.NetworkCookieParam
	for _, p := range pairs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		idx := strings.Index(p, "=")
		if idx <= 0 {
			continue
		}
		name := strings.TrimSpace(p[:idx])
		val := strings.TrimSpace(p[idx+1:])
		if name == "" {
			continue
		}
		params = append(params, &proto.NetworkCookieParam{
			Name:   name,
			Value:  val,
			Domain: ".douyin.com",
			Path:   "/",
			Secure: true,
		})
	}
	if len(params) == 0 {
		return nil, errors.New("未解析到有效 Cookie 键值对")
	}
	release, err := e.acquireBrowserLock()
	if err != nil {
		return nil, err
	}
	defer release()

	browser, err := e.launchBrowser(e.Headless)
	if err != nil {
		return nil, err
	}
	defer browser.Close()

	if err := browser.SetCookies(params); err != nil {
		return nil, fmt.Errorf("写入浏览器 Cookie 失败: %w", err)
	}

	page, err := e.openStealthPage(ctx, browser, CreatorDashURL)
	if err != nil {
		return nil, err
	}
	time.Sleep(3 * time.Second)

	matchedPage, ok := findLoggedInCreatorPage(browser, page)
	if !ok {
		return nil, errors.New("导入的 Cookie 无法通过抖音创作者中心校验（可能已过期或缺少 sessionid），建议直接使用扫码登录")
	}
	return e.scrapeCreatorWorkspace(ctx, browser, matchedPage.Context(ctx), nil)
}

func (e *RodEngine) scrapeCreatorWorkspace(
	ctx context.Context,
	browser *rod.Browser,
	page *rod.Page,
	onProgress func(status, message string),
) (*SyncedCreatorResult, error) {
	result := &SyncedCreatorResult{
		VerifiedLabel: "抖音创作者",
		Videos:        []map[string]any{},
		Comments:      []map[string]any{},
	}
	_, cookieCount := hasAuthSessionCookie(browser)
	result.CookieCount = cookieCount

	// Capture JSON API responses emitted naturally by Douyin Creator Center.
	// Track matching URLs on NetworkResponseReceived and read bodies on NetworkLoadingFinished
	// so Chromium has finished buffering the full payload.
	type capturedResponse struct {
		URL  string
		Body []byte
	}
	var capMu sync.Mutex
	pendingURLs := map[proto.NetworkRequestID]string{}
	capturedList := []capturedResponse{}

	isInterestingAPI := func(u string) bool {
		ul := strings.ToLower(u)
		if !strings.Contains(ul, "douyin.com") && !strings.Contains(ul, "amemv.com") {
			return false
		}
		// Skip static assets
		if strings.HasSuffix(ul, ".js") || strings.HasSuffix(ul, ".css") || strings.HasSuffix(ul, ".png") || strings.HasSuffix(ul, ".jpg") || strings.HasSuffix(ul, ".svg") {
			return false
		}
		return strings.Contains(ul, "/user/info") ||
			strings.Contains(ul, "/creator/pc/user") ||
			strings.Contains(ul, "/home/info") ||
			strings.Contains(ul, "/item/list") ||
			strings.Contains(ul, "/work/list") ||
			strings.Contains(ul, "/work_list") ||
			strings.Contains(ul, "/aweme/list") ||
			strings.Contains(ul, "/aweme/post") ||
			strings.Contains(ul, "comment") ||
			strings.Contains(ul, "/data/") ||
			strings.Contains(ul, "overview") ||
			strings.Contains(ul, "fans") ||
			strings.Contains(ul, "follower") ||
			strings.Contains(ul, "trend") ||
			strings.Contains(ul, "billboard") ||
			strings.Contains(ul, "portrait")
	}

	_ = proto.NetworkEnable{}.Call(page)
	waitEvents := page.EachEvent(
		func(ev *proto.NetworkResponseReceived) {
			if !isInterestingAPI(ev.Response.URL) {
				return
			}
			capMu.Lock()
			pendingURLs[ev.RequestID] = ev.Response.URL
			capMu.Unlock()
		},
		func(ev *proto.NetworkLoadingFinished) {
			capMu.Lock()
			respURL, ok := pendingURLs[ev.RequestID]
			if ok {
				delete(pendingURLs, ev.RequestID)
			}
			capMu.Unlock()
			if !ok {
				return
			}
			go func(reqID proto.NetworkRequestID, u string) {
				bodyRes, err := proto.NetworkGetResponseBody{RequestID: reqID}.Call(page)
				if err != nil || bodyRes == nil || len(bodyRes.Body) == 0 {
					return
				}
				capMu.Lock()
				capturedList = append(capturedList, capturedResponse{
					URL:  u,
					Body: []byte(bodyRes.Body),
				})
				capMu.Unlock()
			}(ev.RequestID, respURL)
		},
	)
	go waitEvents()

	// Step 1: Load Creator Home & extract profile
	if info, err := page.Info(); err != nil || !strings.Contains(info.URL, "creator-micro/home") {
		_ = page.Navigate(CreatorDashURL)
		_ = page.WaitLoad()
	}
	time.Sleep(3 * time.Second)

	// Try in-page authenticated fetch for official creator user info APIs
	profileJS := `async () => {
		const endpoints = [
			'/web/api/media/user/info/',
			'/janus/douyin/creator/pc/user/info',
			'/web/api/media/creator/user/info/'
		];
		const apiData = [];
		for (const ep of endpoints) {
			try {
				const r = await fetch(ep, { credentials: 'include' });
				if (r.ok) {
					const j = await r.json();
					apiData.push({ ep, j });
				}
			} catch (_) {}
		}
		// DOM fallback extraction from creator-micro/home
		const bodyText = (document.body && document.body.innerText) ? document.body.innerText : '';
		const imgs = Array.from(document.querySelectorAll('img'))
			.map(i => ({ src: i.src || '', w: i.naturalWidth || i.width || 0, cls: String(i.className || '') }))
			.filter(i => i.src.startsWith('http') && (i.src.includes('douyinpic') || i.src.includes('bytedance') || i.cls.toLowerCase().includes('avatar')));
		const nameEl = document.querySelector('[class*="name"], [class*="nickname"], [class*="user-name"], h1, h2');
		return JSON.stringify({
			apiData,
			domName: nameEl ? nameEl.textContent.trim() : '',
			domAvatar: imgs.length > 0 ? imgs[0].src : '',
			bodySnippet: bodyText.slice(0, 3000)
		});
	}`

	if evalRes, err := page.Timeout(12 * time.Second).Eval(profileJS); err == nil {
		parseProfilePayload(evalRes.Value.Str(), result)
	}

	type tappedResp struct {
		URL    string `json:"url"`
		Status int    `json:"status"`
		Body   string `json:"body"`
	}

	summarizeAPI := func(rawURL string, status int, body []byte) map[string]any {
		cleanPath := rawURL
		if parsed, err := url.Parse(rawURL); err == nil {
			cleanPath = parsed.Host + parsed.Path
		}
		topKeys := []string{}
		if obj, err := decodeJSONMap(body); err == nil {
			for k := range obj {
				topKeys = append(topKeys, k)
				if len(topKeys) >= 12 {
					break
				}
			}
		}
		return map[string]any{
			"path":    cleanPath,
			"status":  status,
			"bytes":   len(body),
			"topKeys": topKeys,
		}
	}

	drainTapped := func() []tappedResp {
		tapRes, err := page.Timeout(8 * time.Second).Eval(`() => {
			const arr = window.__dpCaptured || [];
			window.__dpCaptured = [];
			return JSON.stringify(arr);
		}`)
		if err != nil {
			return nil
		}
		var tapped []tappedResp
		if json.Unmarshal([]byte(tapRes.Value.Str()), &tapped) != nil {
			return nil
		}
		return tapped
	}

	trendMap := map[string]*dailyPointAcc{}
	trendAPIs := []map[string]any{}
	var summaryDelta7d int64

	ingestTrendResp := func(rawURL string, status int, body []byte) {
		if !isTrendCandidateURL(rawURL) {
			return
		}
		if len(trendAPIs) < 40 {
			trendAPIs = append(trendAPIs, summarizeAPI(rawURL, status, body))
		}
		parseDailyTrendJSONBytes(body, trendMap, &summaryDelta7d)
	}

	// Drain initial /creator-micro/home API responses for profile & home overview trends
	for _, item := range drainTapped() {
		b := []byte(item.Body)
		if strings.Contains(strings.ToLower(item.URL), "user") || strings.Contains(strings.ToLower(item.URL), "home") {
			parseProfileJSONBytes(b, result)
		}
		ingestTrendResp(item.URL, item.Status, b)
	}

	capMu.Lock()
	for _, item := range capturedList {
		if strings.Contains(item.URL, "user") || strings.Contains(item.URL, "home") {
			parseProfileJSONBytes(item.Body, result)
		}
		ingestTrendResp(item.URL, 200, item.Body)
	}
	capMu.Unlock()

	// Step 1.5: Navigate to Data Stats Overview (and Follower Portrait if needed) to pull real daily new followers, views, and likes
	if onProgress != nil {
		onProgress("syncing", fmt.Sprintf("已识别账号「%s」，正在同步近 7/14 日涨粉与播放趋势...", fallbackName(result.Nickname)))
	}
	_, _ = page.Eval(`() => { window.__dpCaptured = []; return true; }`)
	_ = page.Navigate(CreatorStatsOverviewURL)
	_ = page.WaitLoad()
	time.Sleep(3500 * time.Millisecond)

	for _, item := range drainTapped() {
		ingestTrendResp(item.URL, item.Status, []byte(item.Body))
	}

	// Fallback DOM check on Data Overview for 7-day net followers summary if API keys differ
	if evalRes, err := page.Timeout(6 * time.Second).Eval(`() => (document.body && document.body.innerText) ? document.body.innerText.slice(0, 4000) : ''`); err == nil {
		if domDelta, ok := parseNetFollowersFromText(evalRes.Value.Str()); ok && summaryDelta7d == 0 {
			summaryDelta7d = domDelta
		}
	}

	if !hasFollowerTrendData(trendMap) {
		_, _ = page.Eval(`() => { window.__dpCaptured = []; return true; }`)
		_ = page.Navigate(CreatorFollowerStatsURL)
		_ = page.WaitLoad()
		time.Sleep(3500 * time.Millisecond)
		for _, item := range drainTapped() {
			ingestTrendResp(item.URL, item.Status, []byte(item.Body))
		}
		if evalRes, err := page.Timeout(6 * time.Second).Eval(`() => (document.body && document.body.innerText) ? document.body.innerText.slice(0, 4000) : ''`); err == nil {
			if domDelta, ok := parseNetFollowersFromText(evalRes.Value.Str()); ok && summaryDelta7d == 0 {
				summaryDelta7d = domDelta
			}
		}
	}

	capMu.Lock()
	for _, item := range capturedList {
		ingestTrendResp(item.URL, 200, item.Body)
	}
	capMu.Unlock()

	result.DailyTrend, result.FollowersDelta7d = buildDailyTrendSlice(trendMap, summaryDelta7d)

	// Step 2: Navigate to Content Manage page to pull published videos
	if onProgress != nil {
		onProgress("syncing", fmt.Sprintf("已识别账号「%s」，正在同步已发布作品数据...", fallbackName(result.Nickname)))
	}
	_ = page.Navigate(CreatorManageURL)
	_ = page.WaitLoad()
	time.Sleep(3500 * time.Millisecond)

	// Also attempt in-page authenticated item list fetch
	videoJS := `async () => {
		const endpoints = [
			'/janus/douyin/creator/pc/work_list?status=0&count=20&max_cursor=0&scene=star_atlas&device_platform=android&aid=1128',
			'/web/api/media/aweme/post/?status=0&count=20&max_cursor=0'
		];
		const apiData = [];
		for (const ep of endpoints) {
			try {
				const r = await fetch(ep, { credentials: 'include' });
				if (r.ok) {
					const j = await r.json();
					apiData.push(j);
				}
			} catch (_) {}
		}
		return JSON.stringify(apiData);
	}`
	if evalRes, err := page.Timeout(12 * time.Second).Eval(videoJS); err == nil {
		var arr []json.RawMessage
		if json.Unmarshal([]byte(evalRes.Value.Str()), &arr) == nil {
			for _, raw := range arr {
				parseVideosJSONBytes(raw, result)
			}
		}
	}

	capMu.Lock()
	for _, item := range capturedList {
		if strings.Contains(item.URL, "item/list") || strings.Contains(item.URL, "work") || strings.Contains(item.URL, "aweme") {
			parseVideosJSONBytes(item.Body, result)
		}
	}
	capMu.Unlock()

	// Step 3: Navigate to Comments page and capture Douyin's real comment APIs + notice comments + multi-video select
	if onProgress != nil {
		onProgress("syncing", "正在同步视频评论数据...")
	}
	_, _ = page.Eval(`() => { window.__dpCaptured = []; return true; }`)
	_ = page.Navigate(CreatorCommentURL)
	_ = page.WaitLoad()
	time.Sleep(4500 * time.Millisecond)

	diagAPIs := []map[string]any{}
	selectTemplateURL := ""
	selectQueryKeys := []string{}
	noticeParsedCount := 0
	selectFetchCount := 0
	extraItemIDs := map[string]string{} // titlePrefix or id -> exact item_id from /aweme/v1/creator/item/list/

	processTapped := func(tapped []tappedResp) {
		for _, item := range tapped {
			b := []byte(item.Body)
			ul := strings.ToLower(item.URL)
			diagAPIs = append(diagAPIs, summarizeAPI(item.URL, item.Status, b))

			// Capture the real comment select endpoint URL template & query parameter names
			if strings.Contains(ul, "/comment/list/select") && selectTemplateURL == "" {
				selectTemplateURL = item.URL
				if parsed, err := url.Parse(item.URL); err == nil {
					for k := range parsed.Query() {
						selectQueryKeys = append(selectQueryKeys, k)
					}
				}
			}

			// Extract comment-page item_info_list (contains exact item_id used by comment/list/select)
			if strings.Contains(ul, "/creator/item/list") {
				extractCreatorItemIDs(b, extraItemIDs, result)
			}

			// Parse recent comment notifications from /aweme/v1/notice/ (16KB+ cross-video recent comments)
			if strings.Contains(ul, "/aweme/v1/notice/") {
				before := len(result.Comments)
				parseNoticeCommentsJSONBytes(b, result)
				noticeParsedCount += len(result.Comments) - before
			}

			// Parse standard comment list responses
			parseCommentsJSONBytes(b, result, "", "")
		}
	}

	// Step 3a: Drain initial page load captures (/aweme/v1/notice/, /creator/item/list/, first /comment/list/select/)
	processTapped(drainTapped())

	// Build prioritized list of top videos (those with commentsCount > 0 first)
	type videoRef struct {
		ID            string `json:"id"`
		RawItemID     string `json:"rawItemId"`
		Title         string `json:"title"`
		CommentsCount int64  `json:"commentsCount"`
	}
	videoRefs := make([]videoRef, 0, 12)
	videosWithComments := 0
	for _, v := range result.Videos {
		cc := getInt64(v, "commentsCount")
		vid := getString(v, "id")
		rawID := getString(v, "rawItemId")
		title := getString(v, "title")
		if mapped, ok := extraItemIDs[vid]; ok && mapped != "" {
			rawID = mapped
		} else if len([]rune(title)) >= 6 {
			key := string([]rune(title)[:6])
			if mapped, ok := extraItemIDs[key]; ok && mapped != "" {
				rawID = mapped
			}
		}
		if cc > 0 {
			videosWithComments++
			if len(videoRefs) < 12 {
				videoRefs = append(videoRefs, videoRef{
					ID:            vid,
					RawItemID:     rawID,
					Title:         title,
					CommentsCount: cc,
				})
			}
		}
	}
	if len(videoRefs) < 6 {
		seenRef := map[string]bool{}
		for _, r := range videoRefs {
			seenRef[r.ID] = true
		}
		for _, v := range result.Videos {
			vid := getString(v, "id")
			if seenRef[vid] {
				continue
			}
			rawID := getString(v, "rawItemId")
			title := getString(v, "title")
			if mapped, ok := extraItemIDs[vid]; ok && mapped != "" {
				rawID = mapped
			} else if len([]rune(title)) >= 6 {
				key := string([]rune(title)[:6])
				if mapped, ok := extraItemIDs[key]; ok && mapped != "" {
					rawID = mapped
				}
			}
			videoRefs = append(videoRefs, videoRef{
				ID:            vid,
				RawItemID:     rawID,
				Title:         title,
				CommentsCount: getInt64(v, "commentsCount"),
			})
			seenRef[vid] = true
			if len(videoRefs) >= 10 {
				break
			}
		}
	}
	refsJSON, _ := json.Marshal(videoRefs)

	// Step 3b: Query Douyin's REAL /web/api/third_party/aweme/api/comment/read/aweme/v1/web/comment/list/select/ across top videos
	if len(videoRefs) > 0 {
		commentFetchJS := `async (refsStr, templateUrl) => {
			const refs = JSON.parse(refsStr || '[]');
			const out = [];
			const buildUrls = (rawId) => {
				const urls = [];
				if (templateUrl) {
					try {
						const u = new URL(templateUrl, location.origin);
						// Preserve Douyin's exact query parameters, swapping only item_id / aweme_id and resetting cursor
						const hasItemId = u.searchParams.has('item_id');
						const hasAwemeId = u.searchParams.has('aweme_id');
						if (hasItemId) u.searchParams.set('item_id', rawId);
						if (hasAwemeId) u.searchParams.set('aweme_id', rawId);
						if (!hasItemId && !hasAwemeId) u.searchParams.set('item_id', rawId);
						u.searchParams.set('cursor', '0');
						u.searchParams.set('count', '20');
						urls.push(u.pathname + u.search);
					} catch (_) {}
				}
				const enc = encodeURIComponent(rawId);
				urls.push('/web/api/third_party/aweme/api/comment/read/aweme/v1/web/comment/list/select/?item_id=' + enc + '&cursor=0&count=20&sort_type=0');
				urls.push('/web/api/third_party/aweme/api/comment/read/aweme/v1/web/comment/list/select/?aweme_id=' + enc + '&cursor=0&count=20&sort_type=0');
				return Array.from(new Set(urls));
			};

			for (const ref of refs) {
				const ids = [ref.rawItemId, ref.id].filter((x, i, a) => x && a.indexOf(x) === i);
				let gotComments = false;
				for (const rawId of ids) {
					const eps = buildUrls(rawId);
					for (const ep of eps) {
						try {
							const r = await fetch(ep, { credentials: 'include' });
							const txt = await r.text();
							if (r.ok && txt && txt.startsWith('{')) {
								out.push({ videoId: ref.id, videoTitle: ref.title, ep, status: r.status, body: txt });
								if (txt.includes('"cid"') || txt.includes('"comment_id"') || txt.includes('"text"')) {
									gotComments = true;
									break;
								}
							}
						} catch (_) {}
					}
					if (gotComments) break;
				}
			}
			return JSON.stringify(out);
		}`

		if evalRes, err := page.Timeout(22*time.Second).Eval(commentFetchJS, string(refsJSON), selectTemplateURL); err == nil {
			var fetched []struct {
				VideoID    string `json:"videoId"`
				VideoTitle string `json:"videoTitle"`
				EP         string `json:"ep"`
				Status     int    `json:"status"`
				Body       string `json:"body"`
			}
			if json.Unmarshal([]byte(evalRes.Value.Str()), &fetched) == nil {
				for _, item := range fetched {
					b := []byte(item.Body)
					before := len(result.Comments)
					parseCommentsJSONBytes(b, result, item.VideoID, item.VideoTitle)
					added := len(result.Comments) - before
					selectFetchCount += added
					if added > 0 || len(diagAPIs) < 70 {
						diagAPIs = append(diagAPIs, summarizeAPI("select:"+item.EP, item.Status, b))
					}
				}
			}
		}
	}

	// Step 3c: If direct fetch got 0 comments (e.g. Douyin requires per-item UI signature), use UI "选择作品" picker to select videos with comments
	uiInfoRaw := ""
	if len(result.Comments) == 0 || selectFetchCount == 0 {
		triggerCommentUIJS := `async (refsStr) => {
			const sleep = (ms) => new Promise(r => setTimeout(r, ms));
			const refs = JSON.parse(refsStr || '[]');
			const actions = [];

			const clickSelectWorkBtn = async () => {
				const btns = Array.from(document.querySelectorAll('button, [role="button"], span, div'));
				for (const el of btns) {
					if (el.children.length > 2) continue;
					const txt = (el.innerText || '').trim();
					if (txt === '选择作品' || txt === '切换作品' || txt === '选择视频' || txt === '去选择') {
						try { el.click(); actions.push('click:' + txt); } catch (_) {}
						await sleep(1800);
						return true;
					}
				}
				return false;
			};

			// Pick up to 3 videos with comments inside the "选择作品" dialog so Douyin's own signed JS loads their comments
			const targetRefs = refs.filter(r => r.commentsCount > 0).slice(0, 3);
			const listToTry = targetRefs.length > 0 ? targetRefs : refs.slice(0, 2);

			for (const ref of listToTry) {
				const opened = await clickSelectWorkBtn();
				if (!opened) break;

				const prefix = (ref.title || '').trim().slice(0, 10);
				let clicked = false;
				if (prefix.length >= 3) {
					// Search deepest elements inside modal/drawer/dialog first, then whole document
					const roots = Array.from(document.querySelectorAll('[role="dialog"], [class*="modal"], [class*="drawer"], [class*="popover"]'));
					const searchScope = roots.length > 0 ? roots[roots.length - 1] : document.body;
					const els = Array.from(searchScope.querySelectorAll('*'));
					// Find deepest matching node containing video title prefix
					const matches = els.filter(el => {
						const t = (el.innerText || '').trim();
						return t.length >= prefix.length && t.length <= 220 && t.includes(prefix);
					});
					matches.sort((a, b) => a.innerText.length - b.innerText.length);
					if (matches.length > 0) {
						try {
							matches[0].click();
							if (matches[0].parentElement) matches[0].parentElement.click();
							actions.push('pickTitle:' + prefix);
							clicked = true;
						} catch (_) {}
					}
				}

				if (!clicked) {
					// Fallback: click the 2nd visible video card inside dialog (since 1st is already selected by default)
					const roots = Array.from(document.querySelectorAll('[role="dialog"], [class*="modal"], [class*="drawer"]'));
					const scope = roots.length > 0 ? roots[roots.length - 1] : document.body;
					const imgs = Array.from(scope.querySelectorAll('img')).filter(img => (img.width || img.naturalWidth || 0) >= 40);
					const pickImg = imgs.length > 1 ? imgs[1] : imgs[0];
					if (pickImg) {
						try {
							pickImg.click();
							if (pickImg.parentElement) pickImg.parentElement.click();
							actions.push('pickModalImg');
							clicked = true;
						} catch (_) {}
					}
				}

				await sleep(1200);
				const confirmBtn = Array.from(document.querySelectorAll('button')).find(b => {
					const t = (b.innerText || '').trim();
					return t === '确定' || t === '确认';
				});
				if (confirmBtn) {
					try { confirmBtn.click(); actions.push('clickConfirm'); } catch (_) {}
				}
				await sleep(2500);
			}

			return JSON.stringify({ url: location.href, title: document.title, actions });
		}`
		if evalRes, err := page.Timeout(25*time.Second).Eval(triggerCommentUIJS, string(refsJSON)); err == nil {
			uiInfoRaw = evalRes.Value.Str()
		}
		time.Sleep(1500 * time.Millisecond)
		// Drain all comments triggered by UI selection
		processTapped(drainTapped())
	}

	// Also parse any CDP-captured comment responses
	capMu.Lock()
	commentURLCount := 0
	for _, item := range capturedList {
		ul := strings.ToLower(item.URL)
		if strings.Contains(ul, "comment") {
			commentURLCount++
			log.Printf("[douyin] captured comment API (%d bytes): %s", len(item.Body), item.URL)
			parseCommentsJSONBytes(item.Body, result, "", "")
		} else if strings.Contains(ul, "/aweme/v1/notice/") {
			parseNoticeCommentsJSONBytes(item.Body, result)
		}
	}
	capMu.Unlock()

	// Step 3d: Structural DOM fallback on /creator-micro/interactive/comment (anchors on "回复" buttons, immune to hashed CSS classes)
	domPreview := ""
	if len(result.Comments) == 0 {
		domCommentJS := `() => {
			const items = [];
			const seen = new Set();
			const parseCard = (raw) => {
				if (!raw || raw.length < 4 || seen.has(raw)) return;
				seen.add(raw);
				const lines = raw.split('\n').map(s => s.trim()).filter(Boolean);
				if (lines.length < 2) return;
				const actionRe = /^(回复|删除|置顶|举报|隐藏|拉黑|私信|赞|点赞|展开|收起|\d+)$/;
				const timeRe = /(\d+分钟前|\d+小时前|\d+天前|刚刚|昨天|\d{4}[-/年]\d{1,2}[-/月]\d{1,2}|\d{1,2}-\d{1,2})/;
				const contentLines = lines.filter(l => !actionRe.test(l) && !timeRe.test(l) && l !== '暂无评论' && l !== '全部评论');
				if (contentLines.length >= 2) {
					const author = contentLines[0].slice(0, 32);
					const content = contentLines[1].slice(0, 300);
					const timeLine = lines.find(l => timeRe.test(l)) || '';
					if (content && author !== '评论管理' && author !== '互动管理') {
						items.push({ author, content, createdAt: timeLine });
					}
				}
			};

			// Strategy 1: Anchor on visible "回复" action buttons in comment rows
			const replyTriggers = Array.from(document.querySelectorAll('button, span, a, div')).filter(el => {
				if (el.children.length > 0) return false;
				const t = (el.innerText || '').trim();
				return t === '回复';
			});
			for (const btn of replyTriggers) {
				let cur = btn.parentElement;
				for (let depth = 0; depth < 6 && cur; depth++) {
					const txt = (cur.innerText || '').trim();
					if (txt.length >= 12 && txt.length <= 600 && txt.includes('\n')) {
						parseCard(txt);
						break;
					}
					cur = cur.parentElement;
				}
				if (items.length >= 30) break;
			}

			// Strategy 2: Class-name fallback
			if (items.length === 0) {
				const nodes = Array.from(document.querySelectorAll('[class*="comment-item"], [class*="commentItem"], [class*="comment_item"], [class*="comment-card"], [class*="comment-row"]'));
				for (const el of nodes) {
					parseCard((el.innerText || '').trim());
					if (items.length >= 30) break;
				}
			}

			const bodyText = (document.body && document.body.innerText) ? document.body.innerText.trim().slice(0, 600) : '';
			return JSON.stringify({ items, bodyPreview: bodyText });
		}`
		if evalRes, err := page.Timeout(8 * time.Second).Eval(domCommentJS); err == nil {
			var domPayload struct {
				Items []struct {
					Author    string `json:"author"`
					Content   string `json:"content"`
					CreatedAt string `json:"createdAt"`
				} `json:"items"`
				BodyPreview string `json:"bodyPreview"`
			}
			if json.Unmarshal([]byte(evalRes.Value.Str()), &domPayload) == nil {
				domPreview = domPayload.BodyPreview
				fallbackVid := ""
				fallbackTitle := "抖音已发布作品"
				if len(result.Videos) > 0 {
					fallbackVid = getString(result.Videos[0], "id")
					fallbackTitle = getString(result.Videos[0], "title")
				}
				for idx, it := range domPayload.Items {
					if strings.TrimSpace(it.Content) == "" {
						continue
					}
					created := strings.TrimSpace(it.CreatedAt)
					if created == "" {
						created = time.Now().Format("2006-01-02 15:04")
					}
					author := strings.TrimSpace(it.Author)
					if author == "" {
						author = "抖音用户"
					}
					result.Comments = append(result.Comments, map[string]any{
						"id":             fmt.Sprintf("dom_cmt_%d_%d", time.Now().Unix(), idx),
						"videoId":        fallbackVid,
						"videoTitle":     fallbackTitle,
						"authorName":     author,
						"authorLocation": "",
						"content":        strings.TrimSpace(it.Content),
						"likes":          int64(0),
						"createdAt":      created,
						"sentiment":      classifyCommentSentiment(it.Content),
						"replyStatus":    "pending",
						"draftReply":     "",
					})
				}
			}
		}
	}

	if result.Nickname == "" {
		result.Nickname = "已登录抖音创作者"
	}
	if result.DouyinID == "" {
		result.DouyinID = "douyin_creator"
	}
	if result.VideoCount == 0 && len(result.Videos) > 0 {
		result.VideoCount = int64(len(result.Videos))
	}

	// Safe diagnostic snapshot (no cookies, tokens, or raw dashboard text) exposed at loopback /api/account/sync/debug
	result.Diagnostic = map[string]any{
		"syncedAt":             time.Now().UTC().Format(time.RFC3339),
		"videosCount":          len(result.Videos),
		"videosWithComments":   videosWithComments,
		"commentsCount":        len(result.Comments),
		"noticeParsedCount":    noticeParsedCount,
		"selectFetchCount":     selectFetchCount,
		"selectQueryKeys":      selectQueryKeys,
		"cdpCommentAPICount":   commentURLCount,
		"commentPageUI":        uiInfoRaw,
		"capturedCommentAPIs":  diagAPIs,
		"commentDomPreviewLen": len([]rune(domPreview)),
		"dailyTrendCount":      len(result.DailyTrend),
		"followersDelta7d":     result.FollowersDelta7d,
		"dailyTrendSample":     result.DailyTrend,
		"capturedTrendAPIs":    trendAPIs,
	}

	log.Printf("[douyin] sync finished: nickname=%s douyinId=%s followers=%d delta7d=%d trendDays=%d videos=%d (withComments=%d) comments=%d (notice=%d select=%d)",
		result.Nickname, result.DouyinID, result.Followers, result.FollowersDelta7d, len(result.DailyTrend), len(result.Videos), videosWithComments, len(result.Comments), noticeParsedCount, selectFetchCount)

	return result, nil
}

func fallbackName(n string) string {
	if strings.TrimSpace(n) == "" {
		return "抖音创作者"
	}
	return n
}

func parseProfilePayload(raw string, out *SyncedCreatorResult) {
	var envelope struct {
		APIData []struct {
			EP string          `json:"ep"`
			J  json.RawMessage `json:"j"`
		} `json:"apiData"`
		DOMName     string `json:"domName"`
		DOMAvatar   string `json:"domAvatar"`
		BodySnippet string `json:"bodySnippet"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return
	}
	for _, entry := range envelope.APIData {
		parseProfileJSONBytes(entry.J, out)
	}
	if out.Nickname == "" && envelope.DOMName != "" && !strings.Contains(envelope.DOMName, "抖音创作者") {
		out.Nickname = strings.TrimSpace(envelope.DOMName)
	}
	if out.Avatar == "" && envelope.DOMAvatar != "" {
		out.Avatar = envelope.DOMAvatar
	}
	// Parse visible Chinese counters from DOM text if API fields were absent
	parseMetricsFromText(envelope.BodySnippet, out)
}

func decodeJSONMap(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func parseProfileJSONBytes(raw []byte, out *SyncedCreatorResult) {
	obj, err := decodeJSONMap(raw)
	if err != nil {
		return
	}
	walkMapForProfile(obj, out, 0)
}

func walkMapForProfile(m map[string]any, out *SyncedCreatorResult, depth int) {
	if depth > 6 || m == nil {
		return
	}
	if v := getString(m, "nickname", "nick_name", "screen_name"); v != "" && out.Nickname == "" {
		out.Nickname = v
	}
	if v := getString(m, "unique_id", "short_id", "douyin_id"); v != "" && out.DouyinID == "" {
		out.DouyinID = v
	}
	if v := getString(m, "signature", "desc", "bio"); v != "" && out.Signature == "" {
		out.Signature = v
	}
	if v := getString(m, "avatar_url", "avatar"); v != "" && strings.HasPrefix(v, "http") && out.Avatar == "" {
		out.Avatar = v
	}
	if av, ok := m["avatar_thumb"].(map[string]any); ok && out.Avatar == "" {
		if urls, ok := av["url_list"].([]any); ok && len(urls) > 0 {
			if s, ok := urls[0].(string); ok && strings.HasPrefix(s, "http") {
				out.Avatar = s
			}
		}
	}
	if n := getInt64(m, "follower_count", "fans_count", "mplatform_followers_count"); n > 0 && out.Followers == 0 {
		out.Followers = n
	}
	if n := getInt64(m, "following_count", "follow_count"); n > 0 && out.Following == 0 {
		out.Following = n
	}
	if n := getInt64(m, "total_favorited", "favorited_count", "like_count"); n > 0 && out.TotalLikes == 0 {
		out.TotalLikes = n
	}
	if n := getInt64(m, "aweme_count", "item_count", "work_count"); n > 0 && out.VideoCount == 0 {
		out.VideoCount = n
	}
	for _, val := range m {
		if sub, ok := val.(map[string]any); ok {
			walkMapForProfile(sub, out, depth+1)
		}
	}
}

func parseMetricsFromText(text string, out *SyncedCreatorResult) {
	if text == "" {
		return
	}
	if out.DouyinID == "" {
		re := regexp.MustCompile(`抖音号[：:\s]*([A-Za-z0-9_.-]{3,32})`)
		if m := re.FindStringSubmatch(text); len(m) > 1 {
			out.DouyinID = m[1]
		}
	}
	extractCNNum := func(label string) int64 {
		re := regexp.MustCompile(label + `[\s：:]*([0-9]+(?:\.[0-9]+)?)\s*(万|亿)?`)
		m := re.FindStringSubmatch(text)
		if len(m) < 2 {
			reAlt := regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*(万|亿)?\s*` + label)
			m = reAlt.FindStringSubmatch(text)
		}
		if len(m) < 2 {
			return 0
		}
		f, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0
		}
		if len(m) > 2 {
			if m[2] == "万" {
				f *= 10000
			} else if m[2] == "亿" {
				f *= 100000000
			}
		}
		return int64(f)
	}
	if out.Followers == 0 {
		out.Followers = extractCNNum("粉丝")
	}
	if out.TotalLikes == 0 {
		out.TotalLikes = extractCNNum("获赞")
	}
	if out.Following == 0 {
		out.Following = extractCNNum("关注")
	}
}

func parseVideosJSONBytes(raw []byte, out *SyncedCreatorResult) {
	obj, err := decodeJSONMap(raw)
	if err != nil {
		return
	}
	var rawList []any
	for _, key := range []string{"aweme_list", "item_list", "item_info_list", "items", "list", "work_list"} {
		if arr, ok := obj[key].([]any); ok && len(arr) > 0 {
			rawList = arr
			break
		}
	}
	if len(rawList) == 0 {
		if dataObj, ok := obj["data"].(map[string]any); ok {
			for _, key := range []string{"aweme_list", "item_list", "item_info_list", "items", "list", "work_list"} {
				if arr, ok := dataObj[key].([]any); ok && len(arr) > 0 {
					rawList = arr
					break
				}
			}
		}
	}
	if len(rawList) == 0 {
		return
	}

	seen := map[string]bool{}
	for _, v := range out.Videos {
		if id, ok := v["id"].(string); ok {
			seen[id] = true
		}
	}

	for _, item := range rawList {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := getString(m, "aweme_id", "item_id", "id")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		title := getString(m, "desc", "title", "item_title")
		if title == "" {
			title = "抖音已发布作品"
		}

		stats, _ := m["statistics"].(map[string]any)
		if stats == nil {
			stats, _ = m["metrics"].(map[string]any)
		}
		if stats == nil {
			stats = m
		}
		views := getInt64(stats, "play_count", "view_count")
		likes := getInt64(stats, "digg_count", "like_count")
		comments := getInt64(stats, "comment_count")
		favorites := getInt64(stats, "collect_count", "favorite_count")
		shares := getInt64(stats, "share_count")

		cover := ""
		if vidObj, ok := m["video"].(map[string]any); ok {
			if covObj, ok := vidObj["cover"].(map[string]any); ok {
				if urls, ok := covObj["url_list"].([]any); ok && len(urls) > 0 {
					cover, _ = urls[0].(string)
				}
			}
		}

		createTime := getInt64(m, "create_time")
		pubAt := time.Now().Format("2006-01-02 15:04")
		if createTime > 1000000000 {
			pubAt = time.Unix(createTime, 0).Format("2006-01-02 15:04")
		}
		durMs := getInt64(m, "duration")
		durSec := durMs / 1000
		if durSec <= 0 {
			durSec = 30
		}

		rawItemID := getString(m, "item_id", "sec_item_id", "item_id_plain")
		out.Videos = append(out.Videos, map[string]any{
			"id":              id,
			"rawItemId":       rawItemID,
			"title":           title,
			"description":     title,
			"tags":            extractHashtags(title),
			"coverVertical":   cover,
			"coverHorizontal": cover,
			"durationSec":     durSec,
			"publishedAt":     pubAt,
			"views":           views,
			"likes":           likes,
			"commentsCount":   comments,
			"favorites":       favorites,
			"shares":          shares,
			"completionRate":  0.0,
			"avgWatchSec":     0.0,
			"category":        "抖音同步",
		})
	}
}

func extractCreatorItemIDs(raw []byte, mapping map[string]string, out *SyncedCreatorResult) {
	obj, err := decodeJSONMap(raw)
	if err != nil {
		return
	}
	arr, ok := obj["item_info_list"].([]any)
	if !ok || len(arr) == 0 {
		if dataObj, ok2 := obj["data"].(map[string]any); ok2 {
			arr, _ = dataObj["item_info_list"].([]any)
		}
	}
	if len(arr) == 0 {
		return
	}
	for _, entry := range arr {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		itemID := getString(m, "item_id", "sec_item_id")
		awemeID := getString(m, "aweme_id", "item_id_plain", "id")
		title := getString(m, "title", "desc", "item_title")
		if itemID != "" {
			if awemeID != "" {
				mapping[awemeID] = itemID
			}
			runes := []rune(strings.TrimSpace(title))
			if len(runes) >= 6 {
				mapping[string(runes[:6])] = itemID
			}
		}
		cc := getInt64(m, "comment_count")
		if cc == 0 {
			if stats, ok := m["statistics"].(map[string]any); ok {
				cc = getInt64(stats, "comment_count")
			} else if metrics, ok := m["metrics"].(map[string]any); ok {
				cc = getInt64(metrics, "comment_count")
			}
		}
		if cc > 0 && out != nil {
			for _, v := range out.Videos {
				vid := getString(v, "id")
				vt := getString(v, "title")
				if (awemeID != "" && vid == awemeID) || (title != "" && vt == title) {
					if getInt64(v, "commentsCount") == 0 {
						v["commentsCount"] = cc
					}
					if itemID != "" && getString(v, "rawItemId") == "" {
						v["rawItemId"] = itemID
					}
				}
			}
		}
	}
}

func parseNoticeCommentsJSONBytes(raw []byte, out *SyncedCreatorResult) {
	obj, err := decodeJSONMap(raw)
	if err != nil {
		return
	}
	var allNotices []any
	for _, key := range []string{"notice_list_v2", "notice_list"} {
		if arr, ok := obj[key].([]any); ok && len(arr) > 0 {
			allNotices = append(allNotices, arr...)
		}
	}
	if len(allNotices) == 0 {
		return
	}

	videoTitleByID := map[string]string{}
	for _, v := range out.Videos {
		if vid := getString(v, "id"); vid != "" {
			videoTitleByID[vid] = getString(v, "title")
		}
	}

	seen := map[string]bool{}
	for _, c := range out.Comments {
		if id, ok := c["id"].(string); ok {
			seen[id] = true
		}
	}

	for _, entry := range allNotices {
		n, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		cmtWrap, ok := n["comment"].(map[string]any)
		if !ok || cmtWrap == nil {
			continue
		}
		cmtObj, _ := cmtWrap["comment"].(map[string]any)
		if cmtObj == nil {
			cmtObj = cmtWrap
		}

		text := getString(cmtObj, "text", "content")
		if text == "" {
			text = getString(cmtWrap, "content", "text")
		}
		if text == "" {
			continue
		}
		cid := getString(cmtObj, "cid", "comment_id", "id")
		if cid == "" {
			cid = getString(n, "nid_str", "nid")
		}
		if cid == "" || seen[cid] {
			continue
		}
		seen[cid] = true

		author := "抖音用户"
		location := getString(cmtObj, "ip_label", "location")
		if u, ok := cmtObj["user"].(map[string]any); ok {
			if name := getString(u, "nickname", "screen_name"); name != "" {
				author = name
			}
			if location == "" {
				location = getString(u, "ip_label", "location")
			}
		} else if u, ok := cmtWrap["user"].(map[string]any); ok {
			if name := getString(u, "nickname", "screen_name"); name != "" {
				author = name
			}
		}

		vid := getString(cmtObj, "aweme_id", "item_id")
		vTitle := ""
		if awemeObj, ok := cmtWrap["aweme"].(map[string]any); ok {
			if vid == "" {
				vid = getString(awemeObj, "aweme_id", "item_id")
			}
			vTitle = getString(awemeObj, "desc", "title")
		}
		if vTitle == "" && vid != "" {
			vTitle = videoTitleByID[vid]
		}
		if vTitle == "" {
			vTitle = "抖音已发布作品"
		}

		ct := getInt64(cmtObj, "create_time")
		if ct == 0 {
			ct = getInt64(n, "create_time")
		}
		createdAt := time.Now().Format("2006-01-02 15:04")
		if ct > 1000000000000 {
			createdAt = time.UnixMilli(ct).Format("2006-01-02 15:04")
		} else if ct > 1000000000 {
			createdAt = time.Unix(ct, 0).Format("2006-01-02 15:04")
		}

		out.Comments = append(out.Comments, map[string]any{
			"id":             cid,
			"videoId":        vid,
			"videoTitle":     vTitle,
			"authorName":     author,
			"authorLocation": location,
			"content":        text,
			"likes":          getInt64(cmtObj, "digg_count", "like_count"),
			"createdAt":      createdAt,
			"sentiment":      classifyCommentSentiment(text),
			"replyStatus":    "pending",
			"draftReply":     "",
		})
	}
}

func findCommentListRecursive(m map[string]any, depth int) []any {
	if depth > 4 || m == nil {
		return nil
	}
	for _, key := range []string{"comment_info_list", "comment_list", "comments", "item_comment_list", "list"} {
		if arr, ok := m[key].([]any); ok && len(arr) > 0 {
			// Verify the first element looks like a comment object
			if first, ok := arr[0].(map[string]any); ok {
				if getString(first, "text", "content", "cid", "comment_id") != "" {
					return arr
				}
				if ci, ok := first["comment_info"].(map[string]any); ok {
					if getString(ci, "text", "content", "cid", "comment_id") != "" {
						return arr
					}
				}
			}
		}
	}
	for _, subKey := range []string{"data", "result", "payload", "extra"} {
		if sub, ok := m[subKey].(map[string]any); ok {
			if found := findCommentListRecursive(sub, depth+1); len(found) > 0 {
				return found
			}
		}
	}
	return nil
}

func parseCommentsJSONBytes(raw []byte, out *SyncedCreatorResult, fallbackVideoID, fallbackVideoTitle string) {
	obj, err := decodeJSONMap(raw)
	if err != nil {
		return
	}
	rawList := findCommentListRecursive(obj, 0)
	if len(rawList) == 0 {
		return
	}

	videoTitleByID := map[string]string{}
	for _, v := range out.Videos {
		if vid := getString(v, "id"); vid != "" {
			videoTitleByID[vid] = getString(v, "title")
		}
	}

	seen := map[string]bool{}
	for _, c := range out.Comments {
		if id, ok := c["id"].(string); ok {
			seen[id] = true
		}
	}

	for _, item := range rawList {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		// Unwrap nested comment_info if present in Douyin Creator Center payloads
		cm := m
		if nested, ok := m["comment_info"].(map[string]any); ok {
			cm = nested
		}

		cid := getString(cm, "cid", "comment_id", "id")
		if cid == "" {
			cid = getString(m, "cid", "comment_id", "id")
		}
		text := getString(cm, "text", "content", "comment_text")
		if text == "" {
			text = getString(m, "text", "content", "comment_text")
		}
		if text == "" {
			continue
		}
		if cid == "" {
			cid = fmt.Sprintf("cmt_%d_%d", time.Now().UnixNano(), len(out.Comments))
		}
		if seen[cid] {
			continue
		}
		seen[cid] = true

		author := "抖音用户"
		location := getString(cm, "ip_label", "location")
		for _, userKey := range []string{"user_info", "user", "author"} {
			if u, ok := cm[userKey].(map[string]any); ok {
				if n := getString(u, "screen_name", "nickname", "nick_name", "user_name"); n != "" {
					author = n
				}
				if location == "" {
					location = getString(u, "ip_label", "location")
				}
				break
			}
			if u, ok := m[userKey].(map[string]any); ok {
				if n := getString(u, "screen_name", "nickname", "nick_name", "user_name"); n != "" {
					author = n
				}
				if location == "" {
					location = getString(u, "ip_label", "location")
				}
				break
			}
		}
		if author == "抖音用户" {
			if n := getString(cm, "user_name", "screen_name", "nickname"); n != "" {
				author = n
			} else if n := getString(m, "user_name", "screen_name", "nickname"); n != "" {
				author = n
			}
		}

		vid := getString(cm, "aweme_id", "item_id")
		if vid == "" {
			vid = getString(m, "aweme_id", "item_id")
		}
		if vid == "" {
			if itemInfo, ok := m["item_info"].(map[string]any); ok {
				vid = getString(itemInfo, "item_id", "aweme_id", "id")
			}
		}
		if vid == "" {
			vid = fallbackVideoID
		}

		vTitle := getString(cm, "item_title", "aweme_title", "title")
		if vTitle == "" {
			vTitle = getString(m, "item_title", "aweme_title")
		}
		if vTitle == "" {
			if itemInfo, ok := m["item_info"].(map[string]any); ok {
				vTitle = getString(itemInfo, "title", "desc", "item_title")
			}
		}
		if vTitle == "" && vid != "" {
			vTitle = videoTitleByID[vid]
		}
		if vTitle == "" && fallbackVideoTitle != "" {
			vTitle = fallbackVideoTitle
		}
		if vTitle == "" {
			vTitle = "抖音已发布作品"
		}

		ct := getInt64(cm, "create_time", "create_timestamp")
		if ct == 0 {
			ct = getInt64(m, "create_time", "create_timestamp")
		}
		createdAt := time.Now().Format("2006-01-02 15:04")
		if ct > 1000000000000 {
			createdAt = time.UnixMilli(ct).Format("2006-01-02 15:04")
		} else if ct > 1000000000 {
			createdAt = time.Unix(ct, 0).Format("2006-01-02 15:04")
		}

		out.Comments = append(out.Comments, map[string]any{
			"id":             cid,
			"videoId":        vid,
			"videoTitle":     vTitle,
			"authorName":     author,
			"authorLocation": location,
			"content":        text,
			"likes":          getInt64(cm, "digg_count", "like_count"),
			"createdAt":      createdAt,
			"sentiment":      classifyCommentSentiment(text),
			"replyStatus":    "pending",
			"draftReply":     "",
		})
	}
}

func classifyCommentSentiment(text string) string {
	if strings.ContainsAny(text, "?？") || strings.Contains(text, "请问") || strings.Contains(text, "怎么") || strings.Contains(text, "求") {
		return "question"
	}
	for _, kw := range []string{"太差", "难看", "看不清", "太小", "踩坑", "不好", "垃圾", "失望"} {
		if strings.Contains(text, kw) {
			return "negative"
		}
	}
	for _, kw := range []string{"好看", "赞", "厉害", "实用", "喜欢", "感谢", "收藏", "三连", "干货"} {
		if strings.Contains(text, kw) {
			return "positive"
		}
	}
	return "neutral"
}

func extractHashtags(text string) []string {
	re := regexp.MustCompile(`#([^\s#]{1,24})`)
	matches := re.FindAllStringSubmatch(text, 6)
	tags := []string{}
	for _, m := range matches {
		if len(m) > 1 {
			tags = append(tags, m[1])
		}
	}
	return tags
}

func getString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case string:
				if strings.TrimSpace(val) != "" {
					return strings.TrimSpace(val)
				}
			case json.Number:
				if s := strings.TrimSpace(val.String()); s != "" && s != "0" {
					return s
				}
			case float64:
				if val != 0 {
					return strconv.FormatInt(int64(val), 10)
				}
			case int64:
				if val != 0 {
					return strconv.FormatInt(val, 10)
				}
			}
		}
	}
	return ""
}

func getInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case json.Number:
				if n, err := val.Int64(); err == nil {
					return n
				}
				if f, err := val.Float64(); err == nil {
					return int64(f)
				}
			case float64:
				return int64(val)
			case int64:
				return val
			case int:
				return int64(val)
			case string:
				if n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

type dailyPointAcc struct {
	Views           int64
	HasViews        bool
	NewFollowers    int64
	HasNewFollowers bool
	AddFollowers    int64
	HasAddFollowers bool
	CancelFollowers int64
	HasCancel       bool
	Likes           int64
	HasLikes        bool
}

func isTrendCandidateURL(rawURL string) bool {
	ul := strings.ToLower(rawURL)
	if !strings.Contains(ul, "douyin.com") && !strings.Contains(ul, "amemv.com") {
		return false
	}
	for _, skip := range []string{"monitor_web", "abtest", "comment", "/notice/", "im/token", "starlight", "mcn/", "ai_creation", "vmok", "browser-settings", "vc/setting"} {
		if strings.Contains(ul, skip) {
			return false
		}
	}
	for _, kw := range []string{"/data/", "stat", "overview", "fans", "follower", "trend", "metric", "portrait", "billboard", "home", "analysis", "report", "dashboard", "index"} {
		if strings.Contains(ul, kw) {
			return true
		}
	}
	return false
}

func getSignedInt64(v any) (int64, bool) {
	if v == nil {
		return 0, false
	}
	switch val := v.(type) {
	case json.Number:
		if n, err := val.Int64(); err == nil {
			return n, true
		}
		if f, err := val.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(val), true
	case int64:
		return val, true
	case int:
		return int64(val), true
	case string:
		s := strings.TrimSpace(strings.ReplaceAll(val, ",", ""))
		if s == "" || s == "-" || s == "--" {
			return 0, false
		}
		mult := float64(1)
		if strings.HasSuffix(s, "万") {
			mult = 10000
			s = strings.TrimSuffix(s, "万")
		} else if strings.HasSuffix(s, "亿") {
			mult = 100000000
			s = strings.TrimSuffix(s, "亿")
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && mult == 1 {
			return n, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(f * mult), true
		}
	}
	return 0, false
}

var (
	reYYYYMMDD   = regexp.MustCompile(`^(20\d{2})[-/.年]?(\d{1,2})[-/.月]?(\d{1,2})日?$`)
	reMMDD       = regexp.MustCompile(`^(\d{1,2})[-/.月](\d{1,2})日?$`)
	reNetFansDOM = regexp.MustCompile(`(?:净增粉丝|新增粉丝|粉丝净增|涨粉)[\s：:]*([+-]?[0-9]+(?:\.[0-9]+)?)\s*(万|亿)?`)
)

func normalizeDateKey(raw any) string {
	now := time.Now()
	var t time.Time
	var ok bool

	switch val := raw.(type) {
	case string:
		s := strings.TrimSpace(val)
		if s == "" || len(s) > 24 {
			return ""
		}
		// Strip trailing time part if present (e.g. "2026-12-24 00:00:00")
		if idx := strings.IndexAny(s, " T"); idx > 0 {
			s = s[:idx]
		}
		if len(s) == 8 {
			if parsed, err := time.Parse("20060102", s); err == nil {
				t, ok = parsed, true
			}
		}
		if !ok {
			if m := reYYYYMMDD.FindStringSubmatch(s); len(m) == 4 {
				yr, _ := strconv.Atoi(m[1])
				mo, _ := strconv.Atoi(m[2])
				dy, _ := strconv.Atoi(m[3])
				if mo >= 1 && mo <= 12 && dy >= 1 && dy <= 31 {
					t, ok = time.Date(yr, time.Month(mo), dy, 0, 0, 0, 0, now.Location()), true
				}
			} else if m := reMMDD.FindStringSubmatch(s); len(m) == 3 {
				mo, _ := strconv.Atoi(m[1])
				dy, _ := strconv.Atoi(m[2])
				if mo >= 1 && mo <= 12 && dy >= 1 && dy <= 31 {
					yr := now.Year()
					cand := time.Date(yr, time.Month(mo), dy, 0, 0, 0, 0, now.Location())
					if cand.After(now.AddDate(0, 0, 2)) {
						cand = time.Date(yr-1, time.Month(mo), dy, 0, 0, 0, 0, now.Location())
					}
					t, ok = cand, true
				}
			}
		}
	default:
		if n, valid := getSignedInt64(raw); valid {
			if n >= 20200101 && n <= 20991231 {
				if parsed, err := time.Parse("20060102", strconv.FormatInt(n, 10)); err == nil {
					t, ok = parsed, true
				}
			} else if n > 1600000000000 && n < 2500000000000 {
				t, ok = time.UnixMilli(n), true
			} else if n > 1600000000 && n < 2500000000 {
				t, ok = time.Unix(n, 0), true
			}
		}
	}
	if !ok {
		return ""
	}
	// Accept only recent daily analytics dates (within last 60 days and not > 2 days in future)
	if t.Before(now.AddDate(0, 0, -60)) || t.After(now.AddDate(0, 0, 2)) {
		return ""
	}
	return t.Format("2006-01-02")
}

func classifyTrendMetric(rawKey string) string {
	k := strings.ToLower(strings.TrimSpace(rawKey))
	if k == "" {
		return ""
	}
	// Exclude ratios, portraits, and cumulative totals
	for _, ex := range []string{"rate", "ratio", "percent", "portrait", "gender", "age", "province", "city", "total_fans", "total_follower", "fans_total", "follower_total", "total_favorited", "avg_"} {
		if strings.Contains(k, ex) {
			return ""
		}
	}
	// Cancel / lost followers
	for _, kw := range []string{"cancel_fan", "cancel_follow", "unfollow", "lost_fan", "fans_cancel", "掉粉", "取关", "流失粉丝"} {
		if strings.Contains(k, kw) {
			return "cancelFollowers"
		}
	}
	// Net / new followers (highest priority for net_*)
	for _, kw := range []string{
		"net_fan", "net_follow", "net_increase", "fans_net", "follower_net",
		"净增粉丝", "粉丝净增", "净涨粉",
	} {
		if strings.Contains(k, kw) {
			return "netFollowers"
		}
	}
	for _, kw := range []string{
		"fans_inc", "fan_inc", "increase_fan", "inc_fan", "new_fan", "new_follow",
		"add_fan", "fans_add", "fans_delta", "fans_diff", "fans_change",
		"follow_inc", "follower_inc", "follower_add", "follower_delta", "fans_growth",
		"新增粉丝", "涨粉", "粉丝增量", "粉丝增长",
	} {
		if strings.Contains(k, kw) {
			return "addFollowers"
		}
	}
	// Views / Plays
	for _, kw := range []string{"play_cnt", "play_count", "item_play", "video_play", "play_num", "view_cnt", "view_count", "vv", "播放量", "作品播放", "视频播放"} {
		if strings.Contains(k, kw) {
			return "views"
		}
	}
	// Likes / Diggs
	for _, kw := range []string{"digg_cnt", "digg_count", "like_cnt", "like_count", "item_digg", "digg_num", "点赞", "获赞"} {
		if strings.Contains(k, kw) {
			return "likes"
		}
	}
	return ""
}

func recordDailyMetric(trendMap map[string]*dailyPointAcc, dateKey, metric string, val int64) {
	if dateKey == "" || metric == "" {
		return
	}
	acc, ok := trendMap[dateKey]
	if !ok {
		acc = &dailyPointAcc{}
		trendMap[dateKey] = acc
	}
	switch metric {
	case "netFollowers":
		if !acc.HasNewFollowers || (acc.NewFollowers == 0 && val != 0) {
			acc.NewFollowers = val
			acc.HasNewFollowers = true
		}
	case "addFollowers":
		if !acc.HasAddFollowers || (acc.AddFollowers == 0 && val != 0) {
			acc.AddFollowers = val
			acc.HasAddFollowers = true
		}
	case "cancelFollowers":
		if !acc.HasCancel || (acc.CancelFollowers == 0 && val != 0) {
			acc.CancelFollowers = val
			acc.HasCancel = true
		}
	case "views":
		if !acc.HasViews || (acc.Views == 0 && val != 0) {
			acc.Views = val
			acc.HasViews = true
		}
	case "likes":
		if !acc.HasLikes || (acc.Likes == 0 && val != 0) {
			acc.Likes = val
			acc.HasLikes = true
		}
	}
}

func parseDailyTrendJSONBytes(raw []byte, trendMap map[string]*dailyPointAcc, summaryDelta7d *int64) {
	obj, err := decodeJSONMap(raw)
	if err != nil {
		return
	}
	walkTrendNode(obj, "", trendMap, summaryDelta7d, 0)
}

func walkTrendNode(node any, metricCtx string, trendMap map[string]*dailyPointAcc, summaryDelta7d *int64, depth int) {
	if depth > 7 || node == nil {
		return
	}
	switch cur := node.(type) {
	case []any:
		for _, elem := range cur {
			walkTrendNode(elem, metricCtx, trendMap, summaryDelta7d, depth+1)
		}
	case map[string]any:
		// 1. Check if this map carries a descriptor label identifying the metric for its child arrays
		localCtx := metricCtx
		for _, descKey := range []string{"metric_name", "metric_key", "indicator", "key", "name", "title", "metric", "label", "type"} {
			if s, ok := cur[descKey].(string); ok {
				if c := classifyTrendMetric(s); c != "" {
					localCtx = c
					break
				}
			}
		}

		// 2. Check if this map itself is a single daily data point {date: "...", value/net_fans_cnt/...: N}
		dateKey := ""
		for _, dk := range []string{"date", "date_str", "stat_date", "day", "dt", "date_time", "time", "timestamp", "x", "label"} {
			if v, exists := cur[dk]; exists {
				if norm := normalizeDateKey(v); norm != "" {
					dateKey = norm
					break
				}
			}
		}
		if dateKey != "" {
			matchedField := false
			for k, v := range cur {
				if m := classifyTrendMetric(k); m != "" {
					if n, ok := getSignedInt64(v); ok {
						recordDailyMetric(trendMap, dateKey, m, n)
						matchedField = true
					}
				}
			}
			if !matchedField && localCtx != "" {
				for _, vk := range []string{"value", "val", "count", "cnt", "num", "metric_value", "y", "number", "score", "total"} {
					if v, exists := cur[vk]; exists {
						if n, ok := getSignedInt64(v); ok {
							recordDailyMetric(trendMap, dateKey, localCtx, n)
							break
						}
					}
				}
			}
		}

		// 3. Check for parallel date_list + value_list arrays
		var dateArr []string
		for _, dak := range []string{"date_list", "dates", "x_axis", "days", "time_list", "dt_list", "xAxis"} {
			if rawArr, ok := cur[dak].([]any); ok && len(rawArr) >= 2 {
				parsedDates := make([]string, 0, len(rawArr))
				validCount := 0
				for _, item := range rawArr {
					dk := normalizeDateKey(item)
					parsedDates = append(parsedDates, dk)
					if dk != "" {
						validCount++
					}
				}
				if validCount >= 2 {
					dateArr = parsedDates
					break
				}
			}
		}
		if len(dateArr) >= 2 {
			for k, v := range cur {
				valArr, ok := v.([]any)
				if !ok || len(valArr) != len(dateArr) {
					continue
				}
				m := classifyTrendMetric(k)
				if m == "" && localCtx != "" {
					kl := strings.ToLower(k)
					if kl == "value_list" || kl == "values" || kl == "data" || kl == "y_axis" || kl == "yaxis" || kl == "list" || kl == "series" {
						m = localCtx
					}
				}
				if m != "" {
					for i, item := range valArr {
						if dateArr[i] != "" {
							if n, ok := getSignedInt64(item); ok {
								recordDailyMetric(trendMap, dateArr[i], m, n)
							}
						}
					}
				}
			}
		}

		// 4. Capture summary 7-day net followers if present outside daily rows
		if dateKey == "" && summaryDelta7d != nil {
			for k, v := range cur {
				m := classifyTrendMetric(k)
				if m == "netFollowers" || m == "addFollowers" {
					if n, ok := getSignedInt64(v); ok && n != 0 {
						if *summaryDelta7d == 0 || m == "netFollowers" {
							*summaryDelta7d = n
						}
					}
				}
			}
		}

		// 5. Recurse into child maps/arrays, passing key-derived metric context
		for k, v := range cur {
			switch v.(type) {
			case map[string]any, []any:
				nextCtx := localCtx
				if km := classifyTrendMetric(k); km != "" {
					nextCtx = km
				}
				walkTrendNode(v, nextCtx, trendMap, summaryDelta7d, depth+1)
			}
		}
	}
}

func parseNetFollowersFromText(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}
	m := reNetFansDOM.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if len(m) > 2 {
		if m[2] == "万" {
			f *= 10000
		} else if m[2] == "亿" {
			f *= 100000000
		}
	}
	return int64(f), true
}

func hasFollowerTrendData(trendMap map[string]*dailyPointAcc) bool {
	for _, acc := range trendMap {
		if acc.HasNewFollowers || acc.HasAddFollowers {
			return true
		}
	}
	return false
}

func buildDailyTrendSlice(trendMap map[string]*dailyPointAcc, summaryDelta7d int64) ([]map[string]any, int64) {
	if len(trendMap) == 0 {
		return nil, summaryDelta7d
	}
	keys := make([]string, 0, len(trendMap))
	for k := range trendMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 14 {
		keys = keys[len(keys)-14:]
	}

	points := make([]map[string]any, 0, len(keys))
	var delta7d int64
	start7 := len(keys) - 7
	if start7 < 0 {
		start7 = 0
	}

	for idx, dk := range keys {
		acc := trendMap[dk]
		netFans := acc.NewFollowers
		if !acc.HasNewFollowers && acc.HasAddFollowers {
			netFans = acc.AddFollowers
			if acc.HasCancel {
				netFans -= acc.CancelFollowers
			}
		}
		if idx >= start7 {
			delta7d += netFans
		}
		shortDate := dk
		if len(dk) == 10 {
			shortDate = dk[5:] // "MM-DD"
		}
		points = append(points, map[string]any{
			"date":         shortDate,
			"views":        acc.Views,
			"newFollowers": netFans,
			"likes":        acc.Likes,
		})
	}

	if delta7d == 0 && summaryDelta7d != 0 {
		delta7d = summaryDelta7d
	}
	return points, delta7d
}

// PublishVideo uploads video + dual covers + metadata via Douyin Creator Center.
func (e *RodEngine) PublishVideo(ctx context.Context, payload PublishPayload) error {
	if err := validateDouyinURL(CreatorUploadURL); err != nil {
		return err
	}
	if _, err := os.Stat(payload.VideoPath); err != nil {
		return fmt.Errorf("video file not found: %w", err)
	}
	release, err := e.acquireBrowserLock()
	if err != nil {
		return err
	}
	defer release()

	browser, err := e.launchBrowser(e.Headless)
	if err != nil {
		return err
	}
	defer browser.Close()

	page, err := e.openStealthPage(ctx, browser, CreatorUploadURL)
	if err != nil {
		return err
	}

	fileInput, err := page.Timeout(20 * time.Second).Element(`input[type="file"][accept*="video"]`)
	if err != nil {
		return fmt.Errorf("creator upload input not found (please verify login session): %w", err)
	}
	if err := fileInput.SetFiles([]string{payload.VideoPath}); err != nil {
		return fmt.Errorf("upload video file: %w", err)
	}

	titleInput, err := page.Timeout(45 * time.Second).Element(`input[placeholder*="标题"]`)
	if err == nil {
		_ = titleInput.Input(payload.Title)
	}

	descEditor, err := page.Timeout(10 * time.Second).Element(`.zone-container, [contenteditable="true"]`)
	if err == nil {
		fullBody := payload.Description
		for _, tag := range payload.Tags {
			cleaned := strings.TrimPrefix(strings.TrimSpace(tag), "#")
			if cleaned != "" {
				fullBody += " #" + cleaned
			}
		}
		_ = descEditor.Input(fullBody)
	}

	if payload.CoverVertical != "" {
		if _, statErr := os.Stat(payload.CoverVertical); statErr == nil {
			if coverInput, elErr := page.Timeout(8 * time.Second).Element(`input[type="file"][accept*="image"]`); elErr == nil {
				_ = coverInput.SetFiles([]string{payload.CoverVertical})
			}
		}
	}
	return nil
}
