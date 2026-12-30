package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"doupulse-local/internal/ai"
	"doupulse-local/internal/db"
	"doupulse-local/internal/douyin"
	"github.com/gin-gonic/gin"
)

func main() {
	addr := os.Getenv("DOUPULSE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8088"
	}
	dataDir := os.Getenv("DOUPULSE_DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	chromiumPath := os.Getenv("DOUPULSE_CHROMIUM_PATH")

	store, err := db.Open(dataDir)
	if err != nil {
		log.Fatalf("init sqlite failed: %v", err)
	}
	rodEngine := douyin.NewRodEngine(dataDir, chromiumPath, false)
	var aiMu sync.RWMutex
	aiConfig := ai.DefaultConfig()

	// Background local scheduler for timed Douyin publish queue
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			nowISO := time.Now().UTC().Format(time.RFC3339)
			dueTasks, err := store.ListDueScheduledTasks(nowISO)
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

	r := gin.Default()

	// Allow strictly local loopback frontend origins
	r.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if strings.HasPrefix(origin, "http://127.0.0.1:") || strings.HasPrefix(origin, "http://localhost:") {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	api := r.Group("/api")
	{
		api.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"status":     "ok",
				"engine":     "go-gin-sqlite-rod",
				"dataDir":    dataDir,
				"aiProvider": aiConfig.Provider,
				"aiBaseUrl":  aiConfig.BaseURL,
			})
		})

		api.GET("/ai/config", func(c *gin.Context) {
			aiMu.RLock()
			cfg := aiConfig
			aiMu.RUnlock()
			source := "none"
			masked := ""
			if cfg.RuntimeToken != "" {
				source = "runtime"
				masked = ai.MaskToken(cfg.RuntimeToken)
			} else if envTok := strings.TrimSpace(os.Getenv("OPENAI_GATEWAY_API_KEY")); envTok != "" {
				source = "env"
				masked = ai.MaskToken(envTok)
			}
			c.JSON(http.StatusOK, gin.H{
				"aiConfig": gin.H{
					"provider":           cfg.Provider,
					"baseUrl":            cfg.BaseURL,
					"protocol":           cfg.Protocol,
					"model":              cfg.Model,
					"customInstructions": cfg.CustomInstructions,
					"timeoutSec":         cfg.TimeoutSec,
					"gatewayKeySource":   source,
					"gatewayKeyMasked":   masked,
				},
			})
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
			aiMu.Lock()
			if patch.Provider == "gemini" || patch.Provider == "openai-responses" {
				aiConfig.Provider = patch.Provider
			}
			if patch.Protocol == "responses" || patch.Protocol == "chat-completions" {
				aiConfig.Protocol = patch.Protocol
			}
			if patch.BaseURL != "" {
				validURL, err := ai.ValidateBaseURL(patch.BaseURL)
				if err != nil {
					aiMu.Unlock()
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				aiConfig.BaseURL = validURL
			}
			if patch.Model != "" {
				aiConfig.Model = patch.Model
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
			cfg := aiConfig
			aiMu.Unlock()

			source := "none"
			masked := ""
			if cfg.RuntimeToken != "" {
				source = "runtime"
				masked = ai.MaskToken(cfg.RuntimeToken)
			} else if envTok := strings.TrimSpace(os.Getenv("OPENAI_GATEWAY_API_KEY")); envTok != "" {
				source = "env"
				masked = ai.MaskToken(envTok)
			}
			c.JSON(http.StatusOK, gin.H{
				"aiConfig": gin.H{
					"provider":           cfg.Provider,
					"baseUrl":            cfg.BaseURL,
					"protocol":           cfg.Protocol,
					"model":              cfg.Model,
					"customInstructions": cfg.CustomInstructions,
					"timeoutSec":         cfg.TimeoutSec,
					"gatewayKeySource":   source,
					"gatewayKeyMasked":   masked,
				},
			})
		})

		api.POST("/account/qr/launch", func(c *gin.Context) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				defer cancel()
				if err := rodEngine.OpenQRLoginSession(ctx); err != nil {
					log.Printf("QR login ended: %v", err)
				}
			}()
			c.JSON(http.StatusOK, gin.H{"message": "已拉起本机 Chromium 抖音创作者扫码页面"})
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
			aiMu.RLock()
			cfg := aiConfig
			aiMu.RUnlock()
			result, err := ai.GenerateCopyFromFilename(c.Request.Context(), cfg, req.Filename, req.Style)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, result)
		})

		api.GET("/tasks", func(c *gin.Context) {
			tasks, err := store.ListTasks()
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"tasks": tasks})
		})

		api.POST("/tasks", func(c *gin.Context) {
			var row db.PublishTaskRow
			if err := c.ShouldBindJSON(&row); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "任务数据格式不正确"})
				return
			}
			if err := store.UpsertTask(row); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"task": row})
		})

		api.DELETE("/tasks/:id", func(c *gin.Context) {
			if err := store.DeleteTask(c.Param("id")); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
	}

	// Serve built frontend static bundle if ../dist exists
	distDir := filepath.Join("..", "dist")
	if _, err := os.Stat(distDir); err == nil {
		r.NoRoute(func(c *gin.Context) {
			c.File(filepath.Join(distDir, "index.html"))
		})
		r.Static("/assets", filepath.Join(distDir, "assets"))
	}

	log.Printf("DouPulse Go local engine listening on http://%s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatal(err)
	}
}
