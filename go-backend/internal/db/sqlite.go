package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	Conn *sql.DB
}

type PublishTaskRow struct {
	ID               string `json:"id"`
	VideoFilename    string `json:"videoFilename"`
	VideoLocalPath   string `json:"videoLocalPath"`
	Title            string `json:"title"`
	Description      string `json:"description"`
	TagsJSON         string `json:"tagsJson"`
	CoverVertical    string `json:"coverVertical"`
	CoverHorizontal  string `json:"coverHorizontal"`
	Visibility       string `json:"visibility"`
	OriginalDeclared bool   `json:"originalDeclared"`
	ScheduledAt      string `json:"scheduledAt"`
	Status           string `json:"status"`
	UpdatedAt        string `json:"updatedAt"`
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	dbPath := filepath.Join(dataDir, "doupulse.db")
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1)

	schema := `
	CREATE TABLE IF NOT EXISTS accounts (
		id TEXT PRIMARY KEY,
		nickname TEXT NOT NULL,
		douyin_id TEXT NOT NULL,
		followers INTEGER DEFAULT 0,
		total_likes INTEGER DEFAULT 0,
		video_count INTEGER DEFAULT 0,
		cookie_encrypted TEXT DEFAULT '',
		last_synced_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS videos (
		id TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		description TEXT DEFAULT '',
		tags_json TEXT DEFAULT '[]',
		cover_vertical TEXT DEFAULT '',
		cover_horizontal TEXT DEFAULT '',
		views INTEGER DEFAULT 0,
		likes INTEGER DEFAULT 0,
		comments_count INTEGER DEFAULT 0,
		favorites INTEGER DEFAULT 0,
		shares INTEGER DEFAULT 0,
		published_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS comments (
		id TEXT PRIMARY KEY,
		video_id TEXT NOT NULL,
		author_name TEXT NOT NULL,
		content TEXT NOT NULL,
		likes INTEGER DEFAULT 0,
		sentiment TEXT DEFAULT 'neutral',
		reply_status TEXT DEFAULT 'pending',
		draft_reply TEXT DEFAULT '',
		sent_reply TEXT DEFAULT '',
		created_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS publish_tasks (
		id TEXT PRIMARY KEY,
		video_filename TEXT NOT NULL,
		video_local_path TEXT DEFAULT '',
		title TEXT NOT NULL,
		description TEXT DEFAULT '',
		tags_json TEXT DEFAULT '[]',
		cover_vertical TEXT DEFAULT '',
		cover_horizontal TEXT DEFAULT '',
		visibility TEXT DEFAULT 'public',
		original_declared INTEGER DEFAULT 0,
		scheduled_at TEXT DEFAULT '',
		status TEXT DEFAULT 'draft',
		updated_at TEXT NOT NULL
	);
	`
	if _, err := conn.Exec(schema); err != nil {
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &Store{Conn: conn}, nil
}

func (s *Store) UpsertTask(t PublishTaskRow) error {
	orig := 0
	if t.OriginalDeclared {
		orig = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.Conn.Exec(`
		INSERT INTO publish_tasks (
			id, video_filename, video_local_path, title, description,
			tags_json, cover_vertical, cover_horizontal, visibility,
			original_declared, scheduled_at, status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			video_filename = excluded.video_filename,
			video_local_path = excluded.video_local_path,
			title = excluded.title,
			description = excluded.description,
			tags_json = excluded.tags_json,
			cover_vertical = excluded.cover_vertical,
			cover_horizontal = excluded.cover_horizontal,
			visibility = excluded.visibility,
			original_declared = excluded.original_declared,
			scheduled_at = excluded.scheduled_at,
			status = excluded.status,
			updated_at = excluded.updated_at
	`,
		t.ID, t.VideoFilename, t.VideoLocalPath, t.Title, t.Description,
		t.TagsJSON, t.CoverVertical, t.CoverHorizontal, t.Visibility,
		orig, t.ScheduledAt, t.Status, now,
	)
	return err
}

func (s *Store) ListTasks() ([]PublishTaskRow, error) {
	rows, err := s.Conn.Query(`
		SELECT id, video_filename, video_local_path, title, description,
		       tags_json, cover_vertical, cover_horizontal, visibility,
		       original_declared, scheduled_at, status, updated_at
		FROM publish_tasks
		ORDER BY updated_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []PublishTaskRow
	for rows.Next() {
		var t PublishTaskRow
		var orig int
		if err := rows.Scan(
			&t.ID, &t.VideoFilename, &t.VideoLocalPath, &t.Title, &t.Description,
			&t.TagsJSON, &t.CoverVertical, &t.CoverHorizontal, &t.Visibility,
			&orig, &t.ScheduledAt, &t.Status, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		t.OriginalDeclared = orig == 1
		tasks = append(tasks, t)
	}
	return tasks, nil
}

func (s *Store) ListDueScheduledTasks(nowISO string) ([]PublishTaskRow, error) {
	rows, err := s.Conn.Query(`
		SELECT id, video_filename, video_local_path, title, description,
		       tags_json, cover_vertical, cover_horizontal, visibility,
		       original_declared, scheduled_at, status, updated_at
		FROM publish_tasks
		WHERE status = 'scheduled' AND scheduled_at != '' AND scheduled_at <= ?
		ORDER BY scheduled_at ASC
	`, nowISO)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []PublishTaskRow
	for rows.Next() {
		var t PublishTaskRow
		var orig int
		if err := rows.Scan(
			&t.ID, &t.VideoFilename, &t.VideoLocalPath, &t.Title, &t.Description,
			&t.TagsJSON, &t.CoverVertical, &t.CoverHorizontal, &t.Visibility,
			&orig, &t.ScheduledAt, &t.Status, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		t.OriginalDeclared = orig == 1
		tasks = append(tasks, t)
	}
	return tasks, nil
}

func (s *Store) DeleteTask(id string) error {
	_, err := s.Conn.Exec(`DELETE FROM publish_tasks WHERE id = ?`, id)
	return err
}
