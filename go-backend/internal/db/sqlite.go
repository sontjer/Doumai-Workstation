package db

import (
	"database/sql"
	"encoding/json"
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
	if _, err := conn.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL;`); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}

	schema := `
	CREATE TABLE IF NOT EXISTS kv_state (
		key TEXT PRIMARY KEY,
		value_json TEXT NOT NULL,
		updated_at TEXT NOT NULL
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

func (s *Store) GetJSON(key string, target any) (bool, error) {
	var raw string
	err := s.Conn.QueryRow(`SELECT value_json FROM kv_state WHERE key = ?`, key).Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) SetJSON(key string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.Conn.Exec(`
		INSERT INTO kv_state (key, value_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value_json = excluded.value_json,
			updated_at = excluded.updated_at
	`, key, string(encoded), now)
	return err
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
