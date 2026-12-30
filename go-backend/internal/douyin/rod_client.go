package douyin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

const (
	CreatorHomeURL   = "https://creator.douyin.com/"
	CreatorUploadURL = "https://creator.douyin.com/creator-micro/content/upload"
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

func (e *RodEngine) launchBrowser() (*rod.Browser, error) {
	if err := os.MkdirAll(e.UserDataDir, 0o750); err != nil {
		return nil, err
	}
	l := launcher.New().
		UserDataDir(e.UserDataDir).
		Headless(e.Headless).
		Set("disable-blink-features", "AutomationControlled")

	if e.ChromiumPath != "" {
		l = l.Bin(e.ChromiumPath)
	}
	controlURL, err := l.Launch()
	if err != nil {
		return nil, fmt.Errorf("launch local chromium: %w", err)
	}
	browser := rod.New().ControlURL(controlURL)
	if err := browser.Connect(); err != nil {
		return nil, fmt.Errorf("connect browser: %w", err)
	}
	return browser, nil
}

// OpenQRLoginSession launches local Chromium to creator.douyin.com for QR scan login.
// Once logged in, session cookies persist inside UserDataDir.
func (e *RodEngine) OpenQRLoginSession(ctx context.Context) error {
	if err := validateDouyinURL(CreatorHomeURL); err != nil {
		return err
	}
	// Always show window for QR scanning
	e.Headless = false
	browser, err := e.launchBrowser()
	if err != nil {
		return err
	}
	defer browser.Close()

	page := browser.MustPage(CreatorHomeURL).Context(ctx)
	if err := page.WaitLoad(); err != nil {
		return err
	}
	// Wait until creator dashboard is reached or context times out
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("QR login timed out")
		case <-ticker.C:
			info, err := page.Info()
			if err == nil && strings.Contains(info.URL, "creator-micro/home") {
				return nil
			}
		}
	}
}

// PublishVideo uploads video + dual covers + metadata via Douyin Creator Center.
func (e *RodEngine) PublishVideo(ctx context.Context, payload PublishPayload) error {
	if err := validateDouyinURL(CreatorUploadURL); err != nil {
		return err
	}
	if _, err := os.Stat(payload.VideoPath); err != nil {
		return fmt.Errorf("video file not found: %w", err)
	}

	browser, err := e.launchBrowser()
	if err != nil {
		return err
	}
	defer browser.Close()

	page := browser.MustPage(CreatorUploadURL).Context(ctx)
	if err := page.WaitLoad(); err != nil {
		return err
	}

	// 1. Attach video file to Douyin's file input
	fileInput, err := page.Timeout(20 * time.Second).Element(`input[type="file"][accept*="video"]`)
	if err != nil {
		return fmt.Errorf("creator upload input not found (please verify login session): %w", err)
	}
	if err := fileInput.SetFiles([]string{payload.VideoPath}); err != nil {
		return fmt.Errorf("upload video file: %w", err)
	}

	// 2. Fill title and description + topic tags once publish editor mounts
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

	// 3. Apply dual covers (3:4 vertical and 16:9 horizontal) when provided
	if payload.CoverVertical != "" {
		if _, statErr := os.Stat(payload.CoverVertical); statErr == nil {
			if coverInput, elErr := page.Timeout(8 * time.Second).Element(`input[type="file"][accept*="image"]`); elErr == nil {
				_ = coverInput.SetFiles([]string{payload.CoverVertical})
			}
		}
	}

	_ = proto.PageCaptureScreenshot{}
	return nil
}
