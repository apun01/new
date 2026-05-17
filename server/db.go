package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	_ "github.com/lib/pq"
)

var db *sql.DB

// InitDB opens a connection to the PostgreSQL database using DATABASE_URL.
// Falls back silently to local-file-only mode if DATABASE_URL is not set.
func InitDB() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fmt.Println(" INFO [db] DATABASE_URL not set — persistence will use local files only")
		return nil
	}

	var err error
	db, err = sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := db.Ping(); err != nil {
		db = nil
		return fmt.Errorf("db ping: %w", err)
	}

	fmt.Println(" INFO [db] connected to PostgreSQL — all data will be persisted remotely")
	return nil
}

// ─── channelConfig / supabaseChannel ─────────────────────────────────────────

type supabaseChannel struct {
	Username    string `json:"username"`
	Site        string `json:"site"`
	IsPaused    bool   `json:"is_paused"`
	Framerate   int    `json:"framerate"`
	Resolution  int    `json:"resolution"`
	Pattern     string `json:"pattern"`
	MaxDuration int    `json:"max_duration"`
	MaxFilesize int    `json:"max_filesize"`
	CreatedAt   int64  `json:"created_at"`
}

type channelConfig struct {
	IsPaused    bool   `json:"is_paused"`
	Username    string `json:"username"`
	Framerate   int    `json:"framerate"`
	Resolution  int    `json:"resolution"`
	Pattern     string `json:"pattern"`
	MaxDuration int    `json:"max_duration"`
	MaxFilesize int    `json:"max_filesize"`
	Compress    bool   `json:"compress"`
	CreatedAt   int64  `json:"created_at"`
}

// SaveChannelsToDB upserts the channel list to PostgreSQL.
func SaveChannelsToDB(data []byte) error {
	if db == nil {
		return nil
	}
	var configs []channelConfig
	if err := json.Unmarshal(data, &configs); err != nil {
		return fmt.Errorf("parse channels json: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if len(configs) == 0 {
		if _, err := tx.Exec(`DELETE FROM channels`); err != nil {
			return fmt.Errorf("delete channels: %w", err)
		}
		return tx.Commit()
	}

	// Collect usernames to keep, delete the rest
	usernames := make([]string, 0, len(configs))
	for _, c := range configs {
		usernames = append(usernames, c.Username)
	}

	// Upsert each channel
	for _, c := range configs {
		_, err := tx.Exec(`
			INSERT INTO channels (username, site, is_paused, framerate, resolution, pattern, max_duration, max_filesize, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (username) DO UPDATE SET
				site         = EXCLUDED.site,
				is_paused    = EXCLUDED.is_paused,
				framerate    = EXCLUDED.framerate,
				resolution   = EXCLUDED.resolution,
				pattern      = EXCLUDED.pattern,
				max_duration = EXCLUDED.max_duration,
				max_filesize = EXCLUDED.max_filesize,
				created_at   = EXCLUDED.created_at,
				updated_at   = NOW()
		`, c.Username, "chaturbate", c.IsPaused, c.Framerate, c.Resolution, c.Pattern, c.MaxDuration, c.MaxFilesize, c.CreatedAt)
		if err != nil {
			return fmt.Errorf("upsert channel %s: %w", c.Username, err)
		}
	}

	// Delete channels that are no longer in the list
	_, err = tx.Exec(`DELETE FROM channels WHERE username != ALL($1::text[])`, usernames)
	if err != nil {
		return fmt.Errorf("prune channels: %w", err)
	}

	return tx.Commit()
}

// LoadChannelsFromDB fetches channels from PostgreSQL and returns them as
// the same JSON format used by conf/channels.json, or nil if unavailable.
func LoadChannelsFromDB() []byte {
	if db == nil {
		return nil
	}
	rows, err := db.Query(`
		SELECT username, site, is_paused, framerate, resolution, pattern, max_duration, max_filesize, created_at
		FROM channels
		ORDER BY created_at ASC
	`)
	if err != nil {
		fmt.Printf("[WARN] [db] load channels: %v\n", err)
		return nil
	}
	defer rows.Close()

	var configs []channelConfig
	for rows.Next() {
		var r supabaseChannel
		if err := rows.Scan(&r.Username, &r.Site, &r.IsPaused, &r.Framerate, &r.Resolution, &r.Pattern, &r.MaxDuration, &r.MaxFilesize, &r.CreatedAt); err != nil {
			fmt.Printf("[WARN] [db] scan channel: %v\n", err)
			continue
		}
		configs = append(configs, channelConfig{
			Username:    r.Username,
			IsPaused:    r.IsPaused,
			Framerate:   r.Framerate,
			Resolution:  r.Resolution,
			Pattern:     r.Pattern,
			MaxDuration: r.MaxDuration,
			MaxFilesize: r.MaxFilesize,
			CreatedAt:   r.CreatedAt,
		})
	}
	if len(configs) == 0 {
		return nil
	}
	b, err := json.Marshal(configs)
	if err != nil {
		return nil
	}
	return b
}

// ─── Settings ────────────────────────────────────────────────────────────────

type supabaseSetting struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// SaveSettingsToDB upserts the settings JSON blob into app_settings.
func SaveSettingsToDB(data []byte) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
	`, "dvr_settings", json.RawMessage(data))
	if err != nil {
		fmt.Printf("[WARN] [db] save settings: %v\n", err)
	}
	return nil
}

// LoadSettingsFromDB fetches the settings blob from app_settings.
func LoadSettingsFromDB() []byte {
	if db == nil {
		return nil
	}
	var raw json.RawMessage
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = $1`, "dvr_settings").Scan(&raw)
	if err != nil {
		return nil
	}
	return []byte(raw)
}

// ─── Recordings ──────────────────────────────────────────────────────────────

type supabaseVideoUpload struct {
	ID              int    `json:"id,omitempty"`
	StreamerName    string `json:"streamer_name"`
	Filename        string `json:"filename,omitempty"`
	GofileLink      string `json:"gofile_link,omitempty"`
	TurboViPlayLink string `json:"turboviplay_link,omitempty"`
	VoeSXLink       string `json:"voesx_link,omitempty"`
	StreamtapeLink  string `json:"streamtape_link,omitempty"`
	ThumbnailLink   string `json:"thumbnail_link,omitempty"`
	UploadDate      string `json:"upload_date,omitempty"`
}

type recDBShape struct {
	Version  int                      `json:"version"`
	Channels map[string]*recChanShape `json:"channels"`
}

type recChanShape struct {
	Gender     string          `json:"gender"`
	Recordings []recEntryShape `json:"recordings"`
}

type recEntryShape struct {
	Filename     string            `json:"filename"`
	Timestamp    string            `json:"timestamp"`
	RoomTitle    string            `json:"room_title"`
	Tags         []string          `json:"tags"`
	Viewers      int               `json:"viewers"`
	Resolution   string            `json:"resolution"`
	Framerate    int               `json:"framerate"`
	Links        map[string]string `json:"links"`
	ThumbnailURL string            `json:"thumbnail_url"`
	SpriteURL    string            `json:"sprite_url"`
	EmbedURL     string            `json:"embed_url"`
	Filesize     int64             `json:"filesize"`
}

func SaveRecordingsJSONToDB(data []byte) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
	`, "recordings_db", json.RawMessage(data))
	if err != nil {
		return fmt.Errorf("save recordings json: %w", err)
	}
	return nil
}

// SaveRecordingsToDB syncs the recordings JSON blob to PostgreSQL.
func SaveRecordingsToDB(data []byte) error {
	if db == nil {
		return nil
	}
	if err := SaveRecordingsJSONToDB(data); err != nil {
		return err
	}

	var recDB recDBShape
	if err := json.Unmarshal(data, &recDB); err != nil {
		return fmt.Errorf("parse recordings json: %w", err)
	}

	for username, chanData := range recDB.Channels {
		for _, rec := range chanData.Recordings {
			gofileLink := rec.Links["GoFile"]
			tvpLink := rec.Links["TurboViPlay"]
			voesxLink := rec.Links["VOE.sx"]
			if voesxLink == "" {
				voesxLink = rec.Links["VoeSX"]
			}
			stLink := rec.Links["Streamtape"]

			// delete old row by filename then insert fresh
			db.Exec(`DELETE FROM video_uploads WHERE filename = $1`, rec.Filename)
			_, err := db.Exec(`
				INSERT INTO video_uploads (streamer_name, filename, gofile_link, turboviplay_link, voesx_link, streamtape_link, thumbnail_link)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
			`, username, rec.Filename, gofileLink, tvpLink, voesxLink, stLink, rec.ThumbnailURL)
			if err != nil {
				fmt.Printf("[WARN] [db] save recording %s: %v\n", rec.Filename, err)
			}
		}
	}
	return nil
}

func LoadRecordingsJSONFromDB() []byte {
	if db == nil {
		return nil
	}
	var raw json.RawMessage
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = $1`, "recordings_db").Scan(&raw)
	if err != nil {
		fmt.Printf("[WARN] [db] load recordings json: %v\n", err)
		return nil
	}
	return []byte(raw)
}

// LoadRecordingsFromDB fetches the recordings JSON blob from PostgreSQL.
func LoadRecordingsFromDB() []byte {
	if db == nil {
		return nil
	}
	if data := LoadRecordingsJSONFromDB(); data != nil {
		return data
	}

	rows, err := db.Query(`
		SELECT streamer_name, filename, gofile_link, turboviplay_link, voesx_link, streamtape_link, thumbnail_link, upload_date
		FROM video_uploads
		ORDER BY upload_date DESC
	`)
	if err != nil {
		fmt.Printf("[WARN] [db] load recordings: %v\n", err)
		return nil
	}
	defer rows.Close()

	recDB := recDBShape{
		Version:  2,
		Channels: map[string]*recChanShape{},
	}

	for rows.Next() {
		var r supabaseVideoUpload
		var gofileLink, tvpLink, voesxLink, stLink, thumbLink sql.NullString
		if err := rows.Scan(&r.StreamerName, &r.Filename, &gofileLink, &tvpLink, &voesxLink, &stLink, &thumbLink, &r.UploadDate); err != nil {
			fmt.Printf("[WARN] [db] scan recording: %v\n", err)
			continue
		}
		links := map[string]string{}
		if gofileLink.Valid && gofileLink.String != "" {
			links["GoFile"] = gofileLink.String
		}
		if tvpLink.Valid && tvpLink.String != "" {
			links["TurboViPlay"] = tvpLink.String
		}
		if voesxLink.Valid && voesxLink.String != "" {
			links["VOE.sx"] = voesxLink.String
		}
		if stLink.Valid && stLink.String != "" {
			links["Streamtape"] = stLink.String
		}
		thumbURL := ""
		if thumbLink.Valid {
			thumbURL = thumbLink.String
		}

		ch, ok := recDB.Channels[r.StreamerName]
		if !ok {
			ch = &recChanShape{Recordings: []recEntryShape{}}
			recDB.Channels[r.StreamerName] = ch
		}
		ch.Recordings = append(ch.Recordings, recEntryShape{
			Filename:     r.Filename,
			Timestamp:    r.UploadDate,
			Links:        links,
			ThumbnailURL: thumbURL,
			Tags:         []string{},
		})
	}

	b, _ := json.Marshal(recDB)
	return b
}
