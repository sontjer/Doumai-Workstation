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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

const (
	CreatorHomeURL    = "https://creator.douyin.com/"
	CreatorDashURL    = "https://creator.douyin.com/creator-micro/home"
	CreatorManageURL  = "https://creator.douyin.com/creator-micro/content/manage"
	CreatorCommentURL = "https://creator.douyin.com/creator-micro/interactive/comment"
	CreatorUploadURL  = "https://creator.douyin.com/creator-micro/content/upload"
)

var allowedHosts = map[string]bool{
	"creator.douyin.com": true,
	"www.douyin.com":     true,
}

type RodEngine struct {
	UserDataDir  string
	ChromiumPath string
	Headless     bool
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
	Nickname      string
	DouyinID      string
	Avatar        string
	Signature     string
	VerifiedLabel string
	Followers     int64
	Following     int64
	TotalLikes    int64
	VideoCount    int64
	CookieCount   int
	Videos        []map[string]any
	Comments      []map[string]any
	Diagnostic    map[string]any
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
		if !strings.Contains(ul, "douyin.com") {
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
			strings.Contains(ul, "comment")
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

	capMu.Lock()
	for _, item := range capturedList {
		if strings.Contains(item.URL, "user") || strings.Contains(item.URL, "home") {
			parseProfileJSONBytes(item.Body, result)
		}
	}
	capMu.Unlock()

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

	// Step 3: Navigate to Comments page and pull comments via passive fetch/XHR tap + CDP + UI trigger + per-video API + DOM fallback
	if onProgress != nil {
		onProgress("syncing", "正在同步视频评论数据...")
	}
	_, _ = page.Eval(`() => { window.__dpCaptured = []; return true; }`)
	_ = page.Navigate(CreatorCommentURL)
	_ = page.WaitLoad()
	time.Sleep(4500 * time.Millisecond)

	// Build prioritized list of top videos (those with commentsCount > 0 first)
	type videoRef struct {
		ID            string `json:"id"`
		RawItemID     string `json:"rawItemId"`
		Title         string `json:"title"`
		CommentsCount int64  `json:"commentsCount"`
	}
	videoRefs := make([]videoRef, 0, 8)
	for _, v := range result.Videos {
		cc := getInt64(v, "commentsCount")
		if cc > 0 {
			videoRefs = append(videoRefs, videoRef{
				ID:            getString(v, "id"),
				RawItemID:     getString(v, "rawItemId"),
				Title:         getString(v, "title"),
				CommentsCount: cc,
			})
		}
		if len(videoRefs) >= 8 {
			break
		}
	}
	if len(videoRefs) == 0 {
		for _, v := range result.Videos {
			videoRefs = append(videoRefs, videoRef{
				ID:            getString(v, "id"),
				RawItemID:     getString(v, "rawItemId"),
				Title:         getString(v, "title"),
				CommentsCount: getInt64(v, "commentsCount"),
			})
			if len(videoRefs) >= 5 {
				break
			}
		}
	}
	refsJSON, _ := json.Marshal(videoRefs)

	// Step 3a: Ensure we are on the comment management view and trigger video selection if Douyin requires picking a work
	triggerCommentUIJS := `async (refsStr) => {
		const sleep = (ms) => new Promise(r => setTimeout(r, ms));
		const refs = JSON.parse(refsStr || '[]');
		const actions = [];

		// If redirected away from comment page, try clicking sidebar "互动管理" -> "评论管理"
		if (!location.href.includes('comment')) {
			const navItems = Array.from(document.querySelectorAll('a, li, div, span'));
			const interact = navItems.find(el => (el.innerText || '').trim() === '互动管理');
			if (interact) { try { interact.click(); actions.push('click:互动管理'); } catch (_) {} await sleep(800); }
			const cmtNav = Array.from(document.querySelectorAll('a, li, div, span')).find(el => (el.innerText || '').trim() === '评论管理');
			if (cmtNav) { try { cmtNav.click(); actions.push('click:评论管理'); } catch (_) {} await sleep(2500); }
		}

		// Click "选择作品" / "选择视频" / "切换作品" / "去选择" if present
		const btns = Array.from(document.querySelectorAll('button, [role="button"], span, div'));
		for (const el of btns) {
			if (el.children.length > 2) continue;
			const txt = (el.innerText || '').trim();
			if (txt === '选择作品' || txt === '切换作品' || txt === '选择视频' || txt === '去选择' || txt === '请选择作品') {
				try { el.click(); actions.push('click:' + txt); } catch (_) {}
				await sleep(1500);
				break;
			}
		}

		// Try clicking a video item matching one of our synced video titles (especially ones with comments)
		let clickedVideo = false;
		for (const ref of refs.slice(0, 4)) {
			const prefix = (ref.title || '').trim().slice(0, 10);
			if (prefix.length < 3) continue;
			const allEls = Array.from(document.querySelectorAll('div, li, span, p, td'));
			const match = allEls.find(el => {
				if (el.children.length > 4) return false;
				const t = (el.innerText || '').trim();
				return t.length >= prefix.length && t.length <= 160 && t.includes(prefix);
			});
			if (match) {
				try { match.click(); actions.push('clickVideoTitle:' + prefix); clickedVideo = true; } catch (_) {}
				await sleep(2200);
				break;
			}
		}

		// Fallback: click first selectable item inside any modal/popover/semi-select/video list
		if (!clickedVideo) {
			const candidates = Array.from(document.querySelectorAll(
				'[class*="semi-modal"] [class*="item"], [class*="semi-popover"] [class*="item"], [class*="modal"] [class*="item"], [class*="popover"] [class*="item"], [class*="video-list"] [class*="item"], [class*="work-list"] [class*="item"], [class*="semi-table-row"]'
			));
			if (candidates.length > 0) {
				try { candidates[0].click(); actions.push('clickFirstCandidate'); } catch (_) {}
				await sleep(2200);
			}
		}

		// Confirm button in modal if needed ("确定" / "确认")
		const confirmBtn = Array.from(document.querySelectorAll('button')).find(b => {
			const t = (b.innerText || '').trim();
			return t === '确定' || t === '确认';
		});
		if (confirmBtn) {
			try { confirmBtn.click(); actions.push('clickConfirm'); } catch (_) {}
			await sleep(2000);
		}

		return JSON.stringify({ url: location.href, title: document.title, actions });
	}`
	uiInfoRaw := ""
	if evalRes, err := page.Timeout(15*time.Second).Eval(triggerCommentUIJS, string(refsJSON)); err == nil {
		uiInfoRaw = evalRes.Value.Str()
	}
	time.Sleep(2 * time.Second)

	// Step 3b: Drain passive in-page fetch/XHR captures from the comment page (ALL JSON responses!)
	type tappedResp struct {
		URL    string `json:"url"`
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	diagAPIs := []map[string]any{}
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

	if tapRes, err := page.Timeout(8 * time.Second).Eval(`() => JSON.stringify(window.__dpCaptured || [])`); err == nil {
		var tapped []tappedResp
		if json.Unmarshal([]byte(tapRes.Value.Str()), &tapped) == nil {
			for _, item := range tapped {
				b := []byte(item.Body)
				diagAPIs = append(diagAPIs, summarizeAPI(item.URL, item.Status, b))
				parseCommentsJSONBytes(b, result, "", "")
			}
		}
	}

	// Also parse any CDP-captured comment responses
	capMu.Lock()
	commentURLCount := 0
	for _, item := range capturedList {
		if strings.Contains(strings.ToLower(item.URL), "comment") {
			commentURLCount++
			log.Printf("[douyin] captured comment API (%d bytes): %s", len(item.Body), item.URL)
			parseCommentsJSONBytes(item.Body, result, "", "")
		}
	}
	capMu.Unlock()

	// Step 3c: If still empty, call creator comment APIs in-page for top videos (trying both aweme_id and rawItemId)
	if len(result.Comments) == 0 && len(videoRefs) > 0 {
		commentFetchJS := `async (refsStr) => {
			const refs = JSON.parse(refsStr);
			const out = [];
			const globalEndpoints = [
				'/aweme/v1/creator/comment/list/?count=20&cursor=0&sort=0',
				'/web/api/media/comment/list/?count=20&cursor=0&sort=0',
				'/janus/douyin/creator/pc/comment/list?count=20&cursor=0&sort=0'
			];
			for (const ep of globalEndpoints) {
				try {
					const r = await fetch(ep, { credentials: 'include' });
					const txt = await r.text();
					if (r.ok && txt && txt.startsWith('{')) {
						out.push({ videoId: '', videoTitle: '', ep, status: r.status, body: txt });
					}
				} catch (_) {}
			}
			for (const ref of refs) {
				const ids = [ref.rawItemId, ref.id].filter((x, i, a) => x && a.indexOf(x) === i);
				let got = false;
				for (const rawId of ids) {
					const id = encodeURIComponent(rawId);
					const eps = [
						'/aweme/v1/creator/comment/list/?item_id=' + id + '&count=20&cursor=0&sort=0',
						'/aweme/v1/creator/comment/list/?aweme_id=' + id + '&count=20&cursor=0&sort=0',
						'/web/api/media/comment/list/?item_id=' + id + '&count=20&cursor=0',
						'/janus/douyin/creator/pc/comment/list?item_id=' + id + '&count=20&cursor=0'
					];
					for (const ep of eps) {
						try {
							const r = await fetch(ep, { credentials: 'include' });
							const txt = await r.text();
							if (r.ok && txt && txt.startsWith('{') && (txt.includes('comment') || txt.includes('text'))) {
								out.push({ videoId: ref.id, videoTitle: ref.title, ep, status: r.status, body: txt });
								if (txt.length > 200) { got = true; break; }
							}
						} catch (_) {}
					}
					if (got) break;
				}
			}
			return JSON.stringify(out);
		}`

		if evalRes, err := page.Timeout(18*time.Second).Eval(commentFetchJS, string(refsJSON)); err == nil {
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
					diagAPIs = append(diagAPIs, summarizeAPI("fetch:"+item.EP, item.Status, b))
					parseCommentsJSONBytes(b, result, item.VideoID, item.VideoTitle)
				}
			}
		}
	}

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

	// Safe diagnostic snapshot (no cookies or tokens) exposed at /api/account/sync/debug
	result.Diagnostic = map[string]any{
		"syncedAt":            time.Now().UTC().Format(time.RFC3339),
		"videosCount":         len(result.Videos),
		"commentsCount":       len(result.Comments),
		"cdpCommentAPICount":  commentURLCount,
		"commentPageUI":       uiInfoRaw,
		"capturedCommentAPIs": diagAPIs,
		"commentDomPreview":   domPreview,
	}

	log.Printf("[douyin] sync finished: nickname=%s douyinId=%s followers=%d videos=%d comments=%d (cdpCommentAPIs=%d tappedAPIs=%d)",
		result.Nickname, result.DouyinID, result.Followers, len(result.Videos), len(result.Comments), commentURLCount, len(diagAPIs))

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
	for _, key := range []string{"aweme_list", "item_list", "items", "list", "work_list"} {
		if arr, ok := obj[key].([]any); ok && len(arr) > 0 {
			rawList = arr
			break
		}
	}
	if len(rawList) == 0 {
		if dataObj, ok := obj["data"].(map[string]any); ok {
			for _, key := range []string{"aweme_list", "item_list", "items", "list", "work_list"} {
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

// PublishVideo uploads video + dual covers + metadata via Douyin Creator Center.
func (e *RodEngine) PublishVideo(ctx context.Context, payload PublishPayload) error {
	if err := validateDouyinURL(CreatorUploadURL); err != nil {
		return err
	}
	if _, err := os.Stat(payload.VideoPath); err != nil {
		return fmt.Errorf("video file not found: %w", err)
	}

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
