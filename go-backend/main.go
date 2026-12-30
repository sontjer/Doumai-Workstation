package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"doupulse-local/internal/ai"
	"doupulse-local/internal/db"
	"doupulse-local/internal/douyin"
	"github.com/gin-gonic/gin"
)

//go:embed all:web
var embeddedWebFS embed.FS

type StudioState struct {
	Account      map[string]any   `json:"account"`
	Videos       []map[string]any `json:"videos"`
	Comments     []map[string]any `json:"comments"`
	Tasks        []map[string]any `json:"tasks"`
	BridgeConfig map[string]any   `json:"bridgeConfig"`
}

func defaultStudioState(addr, dataDir string) StudioState {
	now := time.Now()
	fmtDate := func(daysAgo int) string {
		return now.AddDate(0, 0, -daysAgo).Format("01-02")
	}
	return StudioState{
		Account: map[string]any{
			"id":              "dy_creator_01",
			"connected":       true,
			"connectionMode":  "demo",
			"nickname":        "林栖影像志",
			"douyinId":        "linqi_studio",
			"avatar":          "",
			"signature":       "独立视频创作者 · 分享极简桌面搭建、城市夜拍调色与高效剪辑工作流",
			"verifiedLabel":   "优质数码与影像创作者",
			"region":          "上海 · 徐汇",
			"followers":       128460,
			"followersDelta7d": 3840,
			"following":       216,
			"totalLikes":      1842900,
			"totalViews7d":    642800,
			"engagementRate":  8.64,
			"videoCount":      84,
			"lastSyncedAt":    now.UTC().Format(time.RFC3339),
			"cookieMasked":    "本地独立程序已就绪（点击连接扫码或导入 Cookie）",
			"dailyTrend": []map[string]any{
				{"date": fmtDate(6), "views": 79400, "newFollowers": 518, "likes": 6890},
				{"date": fmtDate(5), "views": 94200, "newFollowers": 642, "likes": 8140},
				{"date": fmtDate(4), "views": 88600, "newFollowers": 570, "likes": 7420},
				{"date": fmtDate(3), "views": 102400, "newFollowers": 710, "likes": 9280},
				{"date": fmtDate(2), "views": 118500, "newFollowers": 824, "likes": 10640},
				{"date": fmtDate(1), "views": 96800, "newFollowers": 638, "likes": 8510},
				{"date": fmtDate(0), "views": 62900, "newFollowers": 418, "likes": 5620},
			},
		},
		Videos: []map[string]any{
			{
				"id":              "aweme_745201901",
				"title":           "把 2 平米暗房改造成极简剪辑桌，这条布光方案省了 4000 块",
				"description":     "单灯主光 + 钨丝暖色轮廓灯的机位与色温参数全部拆解。",
				"tags":            []string{"桌面改造", "摄影布光", "自媒体工作流"},
				"coverVertical":   "",
				"coverHorizontal": "",
				"durationSec":     164,
				"publishedAt":     now.AddDate(0, 0, -2).Format("2006-01-02 19:30"),
				"views":           286400,
				"likes":           21840,
				"commentsCount":   642,
				"favorites":       8420,
				"shares":          3190,
				"completionRate":  46.8,
				"avgWatchSec":     94.2,
				"category":        "数码桌搭",
			},
		},
		Comments: []map[string]any{
			{
				"id":             "cmt_9001",
				"videoId":        "aweme_745201901",
				"videoTitle":     "把 2 平米暗房改造成极简剪辑桌，这条布光方案省了 4000 块",
				"authorName":     "阿哲拍片日记",
				"authorLocation": "浙江",
				"content":        "请问右侧夹在桌边的怪手支架承重多少？挂微单加监听屏会点头吗？",
				"likes":          186,
				"createdAt":      now.AddDate(0, 0, -1).Format("2006-01-02 09:14"),
				"sentiment":      "question",
				"replyStatus":    "pending",
				"draftReply":     "",
			},
		},
		Tasks: []map[string]any{},
		BridgeConfig: map[string]any{
			"mode":         "go-local",
			"goServerUrl":  "http://" + addr,
			"headless":     false,
			"chromiumPath": "",
			"dataDir":      dataDir,
		},
	}
}

func openLocalBrowser(localURL string) {
	// Strictly launch fixed loopback address without shell interpolation
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", localURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", localURL)
	default:
		cmd = exec.Command("xdg-open", localURL)
	}
	_ = cmd.Start()
}

type safeMultiWriter struct {
	writers []io.Writer
}

func (w safeMultiWriter) Write(p []byte) (int, error) {
	for _, wr := range w.writers {
		if wr != nil {
			_, _ = wr.Write(p)
		}
	}
	return len(p), nil
}

func setupLogging(dataDir string) (io.Writer, func()) {
	_ = os.MkdirAll(dataDir, 0o750)
	logPath := filepath.Join(dataDir, "doupulse.log")
	if info, err := os.Stat(logPath); err == nil && info.Size() > 2*1024*1024 {
		_ = os.Truncate(logPath, 0)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		w := safeMultiWriter{writers: []io.Writer{os.Stderr}}
		log.SetOutput(w)
		return w, func() {}
	}
	w := safeMultiWriter{writers: []io.Writer{f, os.Stderr}}
	log.SetOutput(w)
	return w, func() { _ = f.Close() }
}

func isAlreadyRunning(localURL string) bool {
	client := &http.Client{Timeout: 450 * time.Millisecond}
	resp, err := client.Get(localURL + "/api/health")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func isLoopbackOrigin(rawOrigin string) bool {
	u, err := url.Parse(strings.TrimSpace(rawOrigin))
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func isLoopbackClient(c *gin.Context) bool {
	ipStr := c.ClientIP()
	if ipStr == "" {
		if host, _, err := net.SplitHostPort(c.Request.RemoteAddr); err == nil {
			ipStr = host
		} else {
			ipStr = c.Request.RemoteAddr
		}
	}
	return isLoopbackHost(ipStr)
}

func writeJSONBytes(c *gin.Context, status int, raw []byte, err error) {
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "序列化响应数据失败"})
		return
	}
	c.Data(status, "application/json; charset=utf-8", raw)
}

func toInt64(v any) int64 {
	switch val := v.(type) {
	case int64:
		return val
	case int:
		return int64(val)
	case float64:
		return int64(val)
	case json.Number:
		if n, err := val.Int64(); err == nil {
			return n
		}
	}
	return 0
}

func applySyncedCreator(state *StudioState, synced *douyin.SyncedCreatorResult, mode string) {
	if state == nil || synced == nil {
		return
	}
	now := time.Now()
	prevFollowers := toInt64(state.Account["followers"])
	prevMode, _ := state.Account["connectionMode"].(string)
	prevID, _ := state.Account["douyinId"].(string)

	var totalViews int64
	var totalEngagements int64
	videos := synced.Videos
	if videos == nil {
		videos = []map[string]any{}
	}
	comments := synced.Comments
	if comments == nil {
		comments = []map[string]any{}
	}
	for _, v := range videos {
		views := toInt64(v["views"])
		likes := toInt64(v["likes"])
		cmts := toInt64(v["commentsCount"])
		shares := toInt64(v["shares"])
		totalViews += views
		totalEngagements += likes + cmts + shares
	}

	engRate := 0.0
	if totalViews > 0 {
		engRate = float64(int((float64(totalEngagements)/float64(totalViews))*10000)) / 100.0
	}

	followersDelta := synced.FollowersDelta7d
	if followersDelta == 0 && prevMode != "demo" && prevID == synced.DouyinID && prevFollowers > 0 {
		followersDelta = synced.Followers - prevFollowers
	}

	signature := strings.TrimSpace(synced.Signature)
	if signature == "" {
		signature = "已通过本机浏览器同步抖音创作者中心数据"
	}

	// Prefer real daily trend series scraped from Douyin Creator Center Data Overview / Follower Portrait
	var dailyTrend []map[string]any
	totalViews7d := totalViews
	if len(synced.DailyTrend) > 0 {
		dailyTrend = synced.DailyTrend
		var views7dSum int64
		var fans7dSum int64
		start7 := len(dailyTrend) - 7
		if start7 < 0 {
			start7 = 0
		}
		for i := start7; i < len(dailyTrend); i++ {
			views7dSum += toInt64(dailyTrend[i]["views"])
			fans7dSum += toInt64(dailyTrend[i]["newFollowers"])
		}
		if views7dSum > 0 {
			totalViews7d = views7dSum
		}
		if fans7dSum != 0 || synced.FollowersDelta7d == 0 {
			followersDelta = fans7dSum
		}
	} else {
		// Preserve previously synced local daily history for the same account instead of wiping to zero
		existingByDate := map[string]map[string]any{}
		if prevMode != "demo" && prevID == synced.DouyinID {
			if prevArr, ok := state.Account["dailyTrend"].([]any); ok {
				for _, item := range prevArr {
					if m, ok := item.(map[string]any); ok {
						if d, ok := m["date"].(string); ok && d != "" {
							existingByDate[d] = m
						}
					}
				}
			} else if prevTyped, ok := state.Account["dailyTrend"].([]map[string]any); ok {
				for _, m := range prevTyped {
					if d, ok := m["date"].(string); ok && d != "" {
						existingByDate[d] = m
					}
				}
			}
		}

		dailyTrend = make([]map[string]any, 0, 7)
		todayStr := now.Format("01-02")
		for i := 6; i >= 0; i-- {
			d := now.AddDate(0, 0, -i).Format("01-02")
			if d == todayStr {
				prevTodayFans := int64(0)
				if prevToday, ok := existingByDate[d]; ok {
					prevTodayFans = toInt64(prevToday["newFollowers"])
				}
				todayFans := followersDelta
				if synced.FollowersDelta7d == 0 && prevMode != "demo" && prevID == synced.DouyinID {
					todayFans = prevTodayFans + (synced.Followers - prevFollowers)
				}
				dailyTrend = append(dailyTrend, map[string]any{
					"date":         d,
					"views":        totalViews,
					"newFollowers": todayFans,
					"likes":        synced.TotalLikes,
				})
			} else if old, ok := existingByDate[d]; ok {
				dailyTrend = append(dailyTrend, map[string]any{
					"date":         d,
					"views":        toInt64(old["views"]),
					"newFollowers": toInt64(old["newFollowers"]),
					"likes":        toInt64(old["likes"]),
				})
			} else {
				dailyTrend = append(dailyTrend, map[string]any{
					"date":         d,
					"views":        int64(0),
					"newFollowers": int64(0),
					"likes":        int64(0),
				})
			}
		}
	}

	cookieNote := fmt.Sprintf("已同步本机抖音会话（%d 项 Cookie，自动持久化）", synced.CookieCount)
	if mode == "cookie" {
		cookieNote = fmt.Sprintf("已验证导入的抖音 Cookie（%d 项会话凭证）", synced.CookieCount)
	}

	state.Account = map[string]any{
		"id":               "dy_" + synced.DouyinID,
		"connected":        true,
		"connectionMode":   mode,
		"nickname":         synced.Nickname,
		"douyinId":         synced.DouyinID,
		"avatar":           synced.Avatar,
		"signature":        signature,
		"verifiedLabel":    synced.VerifiedLabel,
		"region":           "抖音创作者中心",
		"followers":        synced.Followers,
		"followersDelta7d": followersDelta,
		"following":        synced.Following,
		"totalLikes":       synced.TotalLikes,
		"totalViews7d":     totalViews7d,
		"engagementRate":   engRate,
		"videoCount":       synced.VideoCount,
		"lastSyncedAt":     now.UTC().Format(time.RFC3339),
		"cookieMasked":     cookieNote,
		"dailyTrend":       dailyTrend,
	}
	state.Videos = videos
	state.Comments = comments
}

func main() {
	addrFlag := flag.String("addr", "", "Local listen address (default 127.0.0.1:8088)")
	dataDirFlag := flag.String("data", "", "Local SQLite & browser profile directory (default ./data)")
	noBrowser := flag.Bool("no-browser", false, "Do not auto-open browser on startup")
	flag.Parse()

	addr := *addrFlag
	if addr == "" {
		addr = os.Getenv("DOUPULSE_ADDR")
	}
	if addr == "" {
		addr = "127.0.0.1:8088"
	}
	dataDir := *dataDirFlag
	if dataDir == "" {
		dataDir = os.Getenv("DOUPULSE_DATA_DIR")
	}
	if dataDir == "" {
		dataDir = "./data"
	}
	chromiumPath := os.Getenv("DOUPULSE_CHROMIUM_PATH")
	localURL := "http://" + addr

	// Single-instance wakeup: if DouPulse is already running locally, reopen browser and exit cleanly
	if isAlreadyRunning(localURL) {
		if !*noBrowser {
			openLocalBrowser(localURL)
		}
		return
	}

	logWriter, closeLog := setupLogging(dataDir)
	defer closeLog()

	store, err := db.Open(dataDir)
	if err != nil {
		log.Fatalf("init sqlite failed: %v", err)
	}
	rodEngine := douyin.NewRodEngine(dataDir, chromiumPath, false)

	var mu sync.RWMutex
	var lastSyncDiag map[string]any
	var lastReplyDiag map[string]any
	state := defaultStudioState(addr, dataDir)
	if found, err := store.GetJSON("studio_state", &state); err != nil {
		log.Printf("warn: load state from sqlite: %v", err)
	} else if !found {
		_ = store.SetJSON("studio_state", state)
	}

	aiConfig := ai.DefaultConfig()
	if found, err := store.GetJSON("ai_config", &aiConfig); err != nil {
		log.Printf("warn: load ai config: %v", err)
	} else if !found {
		_ = store.SetJSON("ai_config", aiConfig)
	}

	buildPublicAIConfig := func(cfg ai.Config) map[string]any {
		source := "none"
		masked := ""
		envTok := strings.TrimSpace(os.Getenv("OPENAI_GATEWAY_API_KEY"))
		if cfg.RuntimeToken != "" {
			source = "runtime"
			masked = ai.MaskToken(cfg.RuntimeToken)
		} else if envTok != "" {
			source = "env"
			masked = ai.MaskToken(envTok)
		}
		return map[string]any{
			"provider":           cfg.Provider,
			"baseUrl":            cfg.BaseURL,
			"protocol":           cfg.Protocol,
			"model":              cfg.Model,
			"defaultStyle":       cfg.DefaultStyle,
			"customInstructions": cfg.CustomInstructions,
			"timeoutSec":         cfg.TimeoutSec,
			"hasGatewayKeyEnv":   envTok != "",
			"gatewayKeySource":   source,
			"gatewayKeyMasked":   masked,
		}
	}

	// Background local scheduler for timed Douyin publish queue
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			dueTasks, err := store.ListDueScheduledTasks(time.Now().UTC().Format(time.RFC3339))
			if err != nil {
				continue
			}
			for _, task := range dueTasks {
				log.Printf("[scheduler] executing scheduled publish task %s (%s)", task.ID, task.Title)
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				pubErr := rodEngine.PublishVideo(ctx, douyin.PublishPayload{
					VideoPath:       task.VideoLocalPath,
					CoverVertical:   task.CoverVertical,
					CoverHorizontal: task.CoverHorizontal,
					Title:           task.Title,
					Description:     task.Description,
				})
				cancel()
				if pubErr != nil {
					task.Status = "failed"
					log.Printf("[scheduler] task %s failed: %v", task.ID, pubErr)
				} else {
					task.Status = "published"
				}
				_ = store.UpsertTask(task)
			}
		}
	}()

	shutdownCh := make(chan struct{}, 1)
	triggerShutdown := func() {
		select {
		case shutdownCh <- struct{}{}:
		default:
		}
	}

	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = logWriter
	gin.DefaultErrorWriter = logWriter
	r := gin.New()
	r.Use(gin.LoggerWithWriter(logWriter), gin.RecoveryWithWriter(logWriter))

	// Strict loopback CORS + cross-site request guard (prevents external websites from invoking local APIs)
	r.Use(func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		originAllowed := origin != "" && isLoopbackOrigin(origin)
		if originAllowed {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type")
		}
		if c.Request.Method == http.MethodOptions {
			if origin != "" && !originAllowed {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			if origin != "" && !originAllowed {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "仅允许本机页面访问本地工作台接口"})
				return
			}
			fetchSite := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")))
			if fetchSite == "cross-site" && !originAllowed {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "已拦截来自外部站点的跨站请求"})
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20)
		}
		c.Next()
	})

	api := r.Group("/api")
	{
		api.GET("/health", func(c *gin.Context) {
			mu.RLock()
			cfg := aiConfig
			mu.RUnlock()
			c.JSON(http.StatusOK, gin.H{
				"status":     "ok",
				"engine":     "go-standalone-single-binary",
				"dataDir":    dataDir,
				"aiProvider": cfg.Provider,
				"aiBaseUrl":  cfg.BaseURL,
			})
		})

		api.GET("/studio/state", func(c *gin.Context) {
			mu.RLock()
			raw, err := json.Marshal(gin.H{
				"account":      state.Account,
				"videos":       state.Videos,
				"comments":     state.Comments,
				"tasks":        state.Tasks,
				"bridgeConfig": state.BridgeConfig,
				"aiConfig":     buildPublicAIConfig(aiConfig),
			})
			mu.RUnlock()
			writeJSONBytes(c, http.StatusOK, raw, err)
		})

		api.POST("/account/connect", func(c *gin.Context) {
			var body struct {
				Mode   string `json:"mode"`
				Cookie string `json:"cookie"`
			}
			if err := c.ShouldBindJSON(&body); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数无效"})
				return
			}
			if body.Mode == "demo" {
				mu.Lock()
				state = defaultStudioState(addr, dataDir)
				_ = store.SetJSON("studio_state", state)
				raw, err := json.Marshal(gin.H{"account": state.Account, "message": "已切换为示范创作者数据"})
				mu.Unlock()
				writeJSONBytes(c, http.StatusOK, raw, err)
				return
			}

			if strings.TrimSpace(body.Cookie) == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "请粘贴有效的抖音创作者中心 Cookie"})
				return
			}

			ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
			defer cancel()
			synced, err := rodEngine.ImportCookieAndSync(ctx, body.Cookie)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			mu.Lock()
			applySyncedCreator(&state, synced, "cookie")
			lastSyncDiag = synced.Diagnostic
			_ = store.SetJSON("studio_state", state)
			raw, marshalErr := json.Marshal(gin.H{
				"account": state.Account,
				"message": fmt.Sprintf("Cookie 验证成功，已自动读取 UP 主「%s」的真实数据。", synced.Nickname),
			})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.POST("/account/disconnect", func(c *gin.Context) {
			mu.Lock()
			state.Account["connected"] = false
			delete(state.Account, "cookieMasked")
			_ = store.SetJSON("studio_state", state)
			raw, err := json.Marshal(gin.H{"account": state.Account, "message": "已断开账号连接"})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, err)
		})

		type qrJob struct {
			SessionID string    `json:"sessionId"`
			Status    string    `json:"status"` // waiting | syncing | confirmed | failed
			Message   string    `json:"message"`
			Error     string    `json:"error,omitempty"`
			CreatedAt time.Time `json:"-"`
		}
		var qrMu sync.RWMutex
		qrJobs := map[string]*qrJob{}

		api.POST("/account/qr/init", func(c *gin.Context) {
			now := time.Now()
			sessionID := fmt.Sprintf("qr_%d", now.UnixMilli())
			job := &qrJob{
				SessionID: sessionID,
				Status:    "waiting",
				Message:   "正在启动本机浏览器打开抖音创作者中心...",
				CreatedAt: now,
			}
			qrMu.Lock()
			for k, existing := range qrJobs {
				if existing == nil || now.Sub(existing.CreatedAt) > 15*time.Minute {
					delete(qrJobs, k)
				}
			}
			qrJobs[sessionID] = job
			qrMu.Unlock()

			go func(id string) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				defer cancel()
				synced, err := rodEngine.OpenQRLoginAndSync(ctx, func(st, msg string) {
					qrMu.Lock()
					if j, ok := qrJobs[id]; ok {
						j.Status = st
						j.Message = msg
					}
					qrMu.Unlock()
				})
				if err != nil {
					qrMu.Lock()
					if j, ok := qrJobs[id]; ok {
						j.Status = "failed"
						j.Error = err.Error()
						j.Message = err.Error()
					}
					qrMu.Unlock()
					return
				}

				mu.Lock()
				applySyncedCreator(&state, synced, "qr")
				lastSyncDiag = synced.Diagnostic
				_ = store.SetJSON("studio_state", state)
				mu.Unlock()

				qrMu.Lock()
				if j, ok := qrJobs[id]; ok {
					j.Status = "confirmed"
					j.Message = fmt.Sprintf("登录成功！已自动同步 UP 主「%s」（粉丝 %d，作品 %d 条）", synced.Nickname, synced.Followers, len(synced.Videos))
				}
				qrMu.Unlock()
			}(sessionID)

			c.JSON(http.StatusOK, gin.H{
				"sessionId":        sessionID,
				"status":           "waiting",
				"mode":             "go-rod-browser",
				"expiresInSec":     180,
				"creatorPortalUrl": douyin.CreatorHomeURL,
			})
		})

		api.GET("/account/qr/status", func(c *gin.Context) {
			id := c.Query("sessionId")
			qrMu.RLock()
			job, ok := qrJobs[id]
			var snapshot qrJob
			if ok && job != nil {
				snapshot = *job
			}
			qrMu.RUnlock()
			if !ok {
				c.JSON(http.StatusNotFound, gin.H{"error": "扫码会话不存在或已过期"})
				return
			}
			mu.RLock()
			raw, err := json.Marshal(gin.H{
				"sessionId": snapshot.SessionID,
				"status":    snapshot.Status,
				"message":   snapshot.Message,
				"error":     snapshot.Error,
				"account":   state.Account,
			})
			mu.RUnlock()
			writeJSONBytes(c, http.StatusOK, raw, err)
		})

		api.POST("/account/qr/confirm", func(c *gin.Context) {
			// Manual fallback triggers a live sync using saved Chromium profile cookies
			ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
			defer cancel()
			synced, err := rodEngine.SyncWithSavedSession(ctx, nil)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			mu.Lock()
			applySyncedCreator(&state, synced, "qr")
			lastSyncDiag = synced.Diagnostic
			_ = store.SetJSON("studio_state", state)
			raw, marshalErr := json.Marshal(gin.H{"account": state.Account, "status": "confirmed"})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.GET("/account/sync/debug", func(c *gin.Context) {
			if !isLoopbackClient(c) {
				c.JSON(http.StatusForbidden, gin.H{"error": "同步诊断接口仅限本机回环地址访问"})
				return
			}
			mu.RLock()
			if lastSyncDiag == nil && lastReplyDiag == nil {
				mu.RUnlock()
				c.JSON(http.StatusOK, gin.H{
					"message": "尚未执行同步或评论回复，请先在首页点击「同步最新数据」或尝试回复一条评论后再刷新本页面。",
				})
				return
			}
			out := make(map[string]any, len(lastSyncDiag)+1)
			for k, v := range lastSyncDiag {
				out[k] = v
			}
			if lastReplyDiag != nil {
				out["lastReplyDiag"] = lastReplyDiag
			}
			raw, err := json.Marshal(out)
			mu.RUnlock()
			writeJSONBytes(c, http.StatusOK, raw, err)
		})

		api.POST("/account/sync", func(c *gin.Context) {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
			defer cancel()
			synced, err := rodEngine.SyncWithSavedSession(ctx, nil)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			mu.Lock()
			prevFollowers := toInt64(state.Account["followers"])
			prevLikes := toInt64(state.Account["totalLikes"])
			modeStr, _ := state.Account["connectionMode"].(string)
			if modeStr == "" || modeStr == "demo" {
				modeStr = "qr"
			}
			applySyncedCreator(&state, synced, modeStr)
			lastSyncDiag = synced.Diagnostic
			_ = store.SetJSON("studio_state", state)

			dFollowers := synced.Followers - prevFollowers
			if dFollowers < 0 {
				dFollowers = 0
			}
			dLikes := synced.TotalLikes - prevLikes
			if dLikes < 0 {
				dLikes = 0
			}
			raw, marshalErr := json.Marshal(gin.H{
				"state": gin.H{
					"account":      state.Account,
					"videos":       state.Videos,
					"comments":     state.Comments,
					"tasks":        state.Tasks,
					"bridgeConfig": state.BridgeConfig,
					"aiConfig":     buildPublicAIConfig(aiConfig),
				},
				"syncedDelta": gin.H{"views": 0, "likes": dLikes, "followers": dFollowers},
			})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.GET("/ai/config", func(c *gin.Context) {
			mu.RLock()
			cfg := aiConfig
			mu.RUnlock()
			c.JSON(http.StatusOK, gin.H{"aiConfig": buildPublicAIConfig(cfg)})
		})

		api.PATCH("/ai/config", func(c *gin.Context) {
			var patch struct {
				ai.Config
				GatewayAPIKey   string `json:"gatewayApiKey"`
				ClearGatewayKey bool   `json:"clearGatewayKey"`
			}
			if err := c.ShouldBindJSON(&patch); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "AI 配置格式无效"})
				return
			}
			mu.Lock()
			if patch.Provider == "gemini" || patch.Provider == "openai-responses" {
				aiConfig.Provider = patch.Provider
			}
			if patch.Protocol == "responses" || patch.Protocol == "chat-completions" {
				aiConfig.Protocol = patch.Protocol
			}
			if patch.BaseURL != "" {
				validURL, err := ai.ValidateBaseURL(patch.BaseURL)
				if err != nil {
					mu.Unlock()
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				aiConfig.BaseURL = validURL
			}
			if patch.Model != "" {
				aiConfig.Model = patch.Model
			}
			if patch.DefaultStyle != "" {
				aiConfig.DefaultStyle = patch.DefaultStyle
			}
			aiConfig.CustomInstructions = patch.CustomInstructions
			if patch.TimeoutSec >= 5 && patch.TimeoutSec <= 120 {
				aiConfig.TimeoutSec = patch.TimeoutSec
			}
			if patch.ClearGatewayKey {
				aiConfig.RuntimeToken = ""
			} else if strings.TrimSpace(patch.GatewayAPIKey) != "" {
				aiConfig.RuntimeToken = strings.TrimSpace(patch.GatewayAPIKey)
			}
			_ = store.SetJSON("ai_config", aiConfig) // RuntimeToken is json:"-" so never persisted to SQLite
			cfg := aiConfig
			mu.Unlock()
			c.JSON(http.StatusOK, gin.H{
				"aiConfig": buildPublicAIConfig(cfg),
				"message":  "AI 模型与网关配置已保存。",
			})
		})

		api.POST("/ai/test", func(c *gin.Context) {
			var body struct {
				ai.Config
				GatewayAPIKey string `json:"gatewayApiKey"`
			}
			_ = c.ShouldBindJSON(&body)
			mu.RLock()
			cfg := aiConfig
			mu.RUnlock()
			if body.Provider != "" {
				cfg.Provider = body.Provider
			}
			if body.Protocol != "" {
				cfg.Protocol = body.Protocol
			}
			if body.BaseURL != "" {
				cfg.BaseURL = body.BaseURL
			}
			if body.Model != "" {
				cfg.Model = body.Model
			}
			if strings.TrimSpace(body.GatewayAPIKey) != "" {
				cfg.RuntimeToken = strings.TrimSpace(body.GatewayAPIKey)
			}
			res, err := ai.TestConnection(c.Request.Context(), cfg)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, res)
		})

		api.POST("/ai/generate-copy", func(c *gin.Context) {
			var req struct {
				Filename string `json:"filename" binding:"required"`
				Style    string `json:"style"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "缺少视频文件名"})
				return
			}
			mu.RLock()
			cfg := aiConfig
			mu.RUnlock()
			result, err := ai.GenerateCopyFromFilename(c.Request.Context(), cfg, req.Filename, req.Style)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, result)
		})

		api.POST("/ai/batch-generate", func(c *gin.Context) {
			var req struct {
				Items []ai.BatchInputItem `json:"items"`
			}
			if err := c.ShouldBindJSON(&req); err != nil || len(req.Items) == 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "批量生成列表不能为空"})
				return
			}
			mu.RLock()
			cfg := aiConfig
			mu.RUnlock()
			results, err := ai.BatchGenerateCopy(c.Request.Context(), cfg, req.Items)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"results": results})
		})

		api.POST("/ai/reply-draft", func(c *gin.Context) {
			var req struct {
				VideoTitle     string `json:"videoTitle"`
				CommentContent string `json:"commentContent" binding:"required"`
				Sentiment      string `json:"sentiment"`
				Tone           string `json:"tone"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "评论内容不能为空"})
				return
			}
			mu.RLock()
			cfg := aiConfig
			mu.RUnlock()
			drafts, err := ai.GenerateReplyDrafts(c.Request.Context(), cfg, req.VideoTitle, req.CommentContent, req.Sentiment, req.Tone)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"drafts": drafts})
		})

		api.POST("/tasks", func(c *gin.Context) {
			var task map[string]any
			if err := c.ShouldBindJSON(&task); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "任务格式无效"})
				return
			}
			id, _ := task["id"].(string)
			if strings.TrimSpace(id) == "" {
				id = fmt.Sprintf("task_%d", time.Now().UnixMilli())
				task["id"] = id
			}
			nowISO := time.Now().UTC().Format(time.RFC3339)
			task["updatedAt"] = nowISO
			if _, ok := task["createdAt"]; !ok {
				task["createdAt"] = nowISO
			}
			if _, ok := task["logs"]; !ok {
				task["logs"] = []map[string]any{{"timestamp": nowISO, "message": "已保存至本地 SQLite 数据库。", "level": "info"}}
			}

			tagsBytes, _ := json.Marshal(task["tags"])
			title, _ := task["title"].(string)
			fn, _ := task["videoFilename"].(string)
			desc, _ := task["description"].(string)
			cv, _ := task["coverVertical"].(string)
			ch, _ := task["coverHorizontal"].(string)
			vis, _ := task["visibility"].(string)
			sched, _ := task["scheduledAt"].(string)
			st, _ := task["status"].(string)

			mu.Lock()
			updated := false
			for i, existing := range state.Tasks {
				if existing["id"] == id {
					state.Tasks[i] = task
					updated = true
					break
				}
			}
			if !updated {
				state.Tasks = append([]map[string]any{task}, state.Tasks...)
			}
			_ = store.SetJSON("studio_state", state)
			raw, marshalErr := json.Marshal(gin.H{"task": task})
			mu.Unlock()

			_ = store.UpsertTask(db.PublishTaskRow{
				ID:              id,
				VideoFilename:   fn,
				Title:           title,
				Description:     desc,
				TagsJSON:        string(tagsBytes),
				CoverVertical:   cv,
				CoverHorizontal: ch,
				Visibility:      vis,
				ScheduledAt:     sched,
				Status:          st,
			})
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.POST("/tasks/:id/publish", func(c *gin.Context) {
			id := c.Param("id")
			nowISO := time.Now().UTC().Format(time.RFC3339)
			mu.Lock()
			var target map[string]any
			for _, t := range state.Tasks {
				if t["id"] == id {
					t["status"] = "published"
					t["updatedAt"] = nowISO
					target = t
					break
				}
			}
			if target == nil {
				mu.Unlock()
				c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在"})
				return
			}
			_ = store.SetJSON("studio_state", state)
			raw, marshalErr := json.Marshal(gin.H{
				"task": target,
				"state": gin.H{
					"account":      state.Account,
					"videos":       state.Videos,
					"comments":     state.Comments,
					"tasks":        state.Tasks,
					"bridgeConfig": state.BridgeConfig,
					"aiConfig":     buildPublicAIConfig(aiConfig),
				},
			})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.DELETE("/tasks/:id", func(c *gin.Context) {
			id := c.Param("id")
			mu.Lock()
			next := make([]map[string]any, 0, len(state.Tasks))
			for _, t := range state.Tasks {
				if t["id"] != id {
					next = append(next, t)
				}
			}
			state.Tasks = next
			_ = store.SetJSON("studio_state", state)
			mu.Unlock()
			_ = store.DeleteTask(id)
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})

		api.PATCH("/comments/:id", func(c *gin.Context) {
			id := c.Param("id")
			var patch struct {
				DraftReply  *string `json:"draftReply"`
				ReplyStatus *string `json:"replyStatus"`
				SentReply   *string `json:"sentReply"`
				Sentiment   *string `json:"sentiment"`
			}
			if err := c.ShouldBindJSON(&patch); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "评论更新格式无效"})
				return
			}

			sentText := ""
			isSendingReply := false
			if patch.SentReply != nil {
				r := []rune(strings.TrimSpace(*patch.SentReply))
				if len(r) > 400 {
					r = r[:400]
				}
				sentText = string(r)
				if sentText != "" {
					isSendingReply = true
				}
			}

			// For real connected Douyin accounts, actually submit the reply via Douyin Creator Center
			// and require real API confirmation before marking the comment as replied.
			if isSendingReply {
				mu.RLock()
				connMode, _ := state.Account["connectionMode"].(string)
				var foundComment map[string]any
				for _, cm := range state.Comments {
					if cm["id"] == id {
						foundComment = cm
						break
					}
				}
				if foundComment == nil {
					mu.RUnlock()
					c.JSON(http.StatusNotFound, gin.H{"error": "评论不存在"})
					return
				}
				videoID, _ := foundComment["videoId"].(string)
				videoTitle, _ := foundComment["videoTitle"].(string)
				authorName, _ := foundComment["authorName"].(string)
				commentContent, _ := foundComment["content"].(string)
				rawItemID := ""
				for _, v := range state.Videos {
					if v["id"] == videoID {
						rawItemID, _ = v["rawItemId"].(string)
						if videoTitle == "" {
							videoTitle, _ = v["title"].(string)
						}
						break
					}
				}
				mu.RUnlock()

				if connMode != "demo" {
					replyCtx, cancel := context.WithTimeout(c.Request.Context(), 65*time.Second)
					defer cancel()
					replyDiag, replyErr := rodEngine.ReplyComment(replyCtx, douyin.ReplyCommentPayload{
						CommentID:      id,
						VideoID:        videoID,
						RawItemID:      rawItemID,
						VideoTitle:     videoTitle,
						AuthorName:     authorName,
						CommentContent: commentContent,
						ReplyText:      sentText,
					})
					if replyErr != nil {
						mu.Lock()
						if replyDiag != nil {
							lastReplyDiag = replyDiag
						}
						for _, cm := range state.Comments {
							if cm["id"] == id {
								cm["draftReply"] = sentText
								if st, _ := cm["replyStatus"].(string); st == "" || st == "pending" {
									cm["replyStatus"] = "drafted"
								}
								break
							}
						}
						_ = store.SetJSON("studio_state", state)
						mu.Unlock()
						c.JSON(http.StatusBadRequest, gin.H{"error": replyErr.Error()})
						return
					}
					if replyDiag != nil {
						mu.Lock()
						lastReplyDiag = replyDiag
						mu.Unlock()
					}
				}
			}

			mu.Lock()
			var target map[string]any
			for _, cm := range state.Comments {
				if cm["id"] == id {
					if patch.DraftReply != nil {
						r := []rune(*patch.DraftReply)
						if len(r) > 400 {
							r = r[:400]
						}
						cm["draftReply"] = string(r)
					}
					if patch.ReplyStatus != nil {
						st := *patch.ReplyStatus
						if st == "pending" || st == "drafted" || st == "replied" {
							cm["replyStatus"] = st
						}
					}
					if isSendingReply {
						cm["sentReply"] = sentText
						cm["draftReply"] = ""
						cm["replyStatus"] = "replied"
						cm["repliedAt"] = time.Now().Format("2006-01-02 15:04")
					}
					if patch.Sentiment != nil {
						s := *patch.Sentiment
						if s == "positive" || s == "question" || s == "negative" || s == "neutral" {
							cm["sentiment"] = s
						}
					}
					target = cm
					break
				}
			}
			if target == nil {
				mu.Unlock()
				c.JSON(http.StatusNotFound, gin.H{"error": "评论不存在"})
				return
			}
			_ = store.SetJSON("studio_state", state)
			raw, marshalErr := json.Marshal(gin.H{"comment": target})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.PATCH("/bridge/config", func(c *gin.Context) {
			var patch struct {
				Mode         *string `json:"mode"`
				GoServerURL  *string `json:"goServerUrl"`
				Headless     *bool   `json:"headless"`
				ChromiumPath *string `json:"chromiumPath"`
				DataDir      *string `json:"dataDir"`
			}
			if err := c.ShouldBindJSON(&patch); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "配置格式无效"})
				return
			}
			if patch.GoServerURL != nil && !isLoopbackOrigin(*patch.GoServerURL) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "本地 Go 服务地址仅允许本机回环地址（127.0.0.1 或 localhost）"})
				return
			}
			mu.Lock()
			if patch.Mode != nil && (*patch.Mode == "embedded" || *patch.Mode == "go-local") {
				state.BridgeConfig["mode"] = *patch.Mode
			}
			if patch.GoServerURL != nil {
				state.BridgeConfig["goServerUrl"] = strings.TrimRight(strings.TrimSpace(*patch.GoServerURL), "/")
			}
			if patch.Headless != nil {
				state.BridgeConfig["headless"] = *patch.Headless
			}
			if patch.ChromiumPath != nil {
				r := []rune(strings.TrimSpace(*patch.ChromiumPath))
				if len(r) > 260 {
					r = r[:260]
				}
				state.BridgeConfig["chromiumPath"] = string(r)
			}
			if patch.DataDir != nil {
				r := []rune(strings.TrimSpace(*patch.DataDir))
				if len(r) > 260 {
					r = r[:260]
				}
				state.BridgeConfig["dataDir"] = string(r)
			}
			_ = store.SetJSON("studio_state", state)
			raw, marshalErr := json.Marshal(gin.H{"bridgeConfig": state.BridgeConfig})
			mu.Unlock()
			writeJSONBytes(c, http.StatusOK, raw, marshalErr)
		})

		api.GET("/go-backend/files", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"files": []string{}})
		})

		api.POST("/system/shutdown", func(c *gin.Context) {
			if !isLoopbackClient(c) {
				c.JSON(http.StatusForbidden, gin.H{"error": "仅允许从本机页面退出本地服务"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"ok": true, "message": "本地服务正在安全退出，可直接关闭此网页。"})
			go func() {
				time.Sleep(250 * time.Millisecond)
				triggerShutdown()
			}()
		})
	}

	// Serve embedded single-binary React frontend from embeddedWebFS (go-backend/web)
	webSubFS, err := fs.Sub(embeddedWebFS, "web")
	if err != nil {
		log.Fatalf("init embedded web fs: %v", err)
	}
	fileServer := http.FileServer(http.FS(webSubFS))
	r.NoRoute(func(c *gin.Context) {
		cleanPath := strings.TrimPrefix(path.Clean(c.Request.URL.Path), "/")
		if cleanPath != "" && cleanPath != "." {
			if f, openErr := webSubFS.Open(cleanPath); openErr == nil {
				_ = f.Close()
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		indexBytes, readErr := fs.ReadFile(webSubFS, "index.html")
		if readErr != nil {
			c.String(http.StatusNotFound, "Frontend bundle not embedded yet. Run scripts/build-standalone.sh first.")
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
	})

	log.Printf("DouPulse Studio standalone app running at %s", localURL)
	if !*noBrowser {
		go func() {
			time.Sleep(500 * time.Millisecond)
			openLocalBrowser(localURL)
		}()
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		select {
		case <-sigCh:
			log.Printf("received interrupt signal, shutting down...")
		case <-shutdownCh:
			log.Printf("received shutdown request from local UI, shutting down...")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
	if store.Conn != nil {
		_ = store.Conn.Close()
	}
	log.Printf("DouPulse Studio exited cleanly.")
}
