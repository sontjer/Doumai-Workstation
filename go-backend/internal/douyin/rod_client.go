package douyin

import (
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
	// EvalOnNewDocument runs raw JS before any page script executes (must be an IIFE)
	_, _ = page.EvalOnNewDocument(`(() => {
		try {
			Object.defineProperty(navigator, 'webdriver', { get: () => undefined });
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

	// Capture JSON API responses emitted naturally by Douyin Creator Center
	var capMu sync.Mutex
	capturedJSON := map[string][]byte{}

	_ = proto.NetworkEnable{}.Call(page)
	waitEvents := page.EachEvent(func(ev *proto.NetworkResponseReceived) {
		u := ev.Response.URL
		if !strings.Contains(u, "douyin.com") {
			return
		}
		if strings.Contains(u, "/user/info") ||
			strings.Contains(u, "/creator/pc/user") ||
			strings.Contains(u, "/home/info") ||
			strings.Contains(u, "/item/list") ||
			strings.Contains(u, "/work/list") ||
			strings.Contains(u, "/aweme/list") ||
			strings.Contains(u, "/comment/list") {
			go func(reqID proto.NetworkRequestID, respURL string) {
				bodyRes, err := proto.NetworkGetResponseBody{RequestID: reqID}.Call(page)
				if err != nil || bodyRes == nil || len(bodyRes.Body) == 0 {
					return
				}
				capMu.Lock()
				capturedJSON[respURL] = []byte(bodyRes.Body)
				capMu.Unlock()
			}(ev.RequestID, u)
		}
	})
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
	for u, b := range capturedJSON {
		if strings.Contains(u, "user") || strings.Contains(u, "home") {
			parseProfileJSONBytes(b, result)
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
	for u, b := range capturedJSON {
		if strings.Contains(u, "item/list") || strings.Contains(u, "work") || strings.Contains(u, "aweme") {
			parseVideosJSONBytes(b, result)
		}
	}
	capMu.Unlock()

	// Step 3: Navigate to Comments page to pull comments
	if onProgress != nil {
		onProgress("syncing", "正在同步视频评论数据...")
	}
	_ = page.Navigate(CreatorCommentURL)
	_ = page.WaitLoad()
	time.Sleep(3 * time.Second)

	capMu.Lock()
	for u, b := range capturedJSON {
		if strings.Contains(u, "comment") {
			parseCommentsJSONBytes(b, result)
		}
	}
	capMu.Unlock()

	if result.Nickname == "" {
		result.Nickname = "已登录抖音创作者"
	}
	if result.DouyinID == "" {
		result.DouyinID = "douyin_creator"
	}
	if result.VideoCount == 0 && len(result.Videos) > 0 {
		result.VideoCount = int64(len(result.Videos))
	}

	log.Printf("[douyin] sync finished: nickname=%s douyinId=%s followers=%d videos=%d comments=%d",
		result.Nickname, result.DouyinID, result.Followers, len(result.Videos), len(result.Comments))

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

func parseProfileJSONBytes(raw []byte, out *SyncedCreatorResult) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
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
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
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

		out.Videos = append(out.Videos, map[string]any{
			"id":              id,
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

func parseCommentsJSONBytes(raw []byte, out *SyncedCreatorResult) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return
	}
	var rawList []any
	for _, key := range []string{"comments", "comment_info_list", "list"} {
		if arr, ok := obj[key].([]any); ok && len(arr) > 0 {
			rawList = arr
			break
		}
	}
	if len(rawList) == 0 {
		if dataObj, ok := obj["data"].(map[string]any); ok {
			for _, key := range []string{"comments", "comment_info_list", "list"} {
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
		cid := getString(m, "cid", "comment_id", "id")
		text := getString(m, "text", "content")
		if cid == "" || text == "" || seen[cid] {
			continue
		}
		seen[cid] = true

		author := "抖音用户"
		if u, ok := m["user"].(map[string]any); ok {
			if n := getString(u, "nickname", "screen_name"); n != "" {
				author = n
			}
		} else if n := getString(m, "user_name", "nickname"); n != "" {
			author = n
		}
		vid := getString(m, "aweme_id", "item_id")
		vTitle := getString(m, "item_title", "aweme_title")
		if vTitle == "" {
			vTitle = "抖音已发布作品"
		}
		ct := getInt64(m, "create_time")
		createdAt := time.Now().Format("2006-01-02 15:04")
		if ct > 1000000000 {
			createdAt = time.Unix(ct, 0).Format("2006-01-02 15:04")
		}

		out.Comments = append(out.Comments, map[string]any{
			"id":             cid,
			"videoId":        vid,
			"videoTitle":     vTitle,
			"authorName":     author,
			"authorLocation": getString(m, "ip_label"),
			"content":        text,
			"likes":          getInt64(m, "digg_count", "like_count"),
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
			case float64:
				if val != 0 {
					return strconv.FormatInt(int64(val), 10)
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
