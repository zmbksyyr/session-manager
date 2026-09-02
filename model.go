package main

import (
	"archive/zip"
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lxn/walk"
	_ "modernc.org/sqlite"
)

// ---------- Data Types ----------

type Session struct {
	Checked bool   `json:"-"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Time    string `json:"time"`
	Source  string `json:"source"`
	Path    string `json:"path"`
}

type SessionStore struct {
	Codex    []*Session
	OpenCode []*Session
}

type BakEntry struct {
	Checked bool
	ID      string
	Title   string
	Time    string
	Source  string
	Type    string // "bak" or "del"
	ZipPath string
}

func (e *BakEntry) TypeLabel() string {
	if e.Type == "del" {
		return "已删除"
	}
	return "已备份"
}

// ---------- Globals ----------

var (
	codexDir   string
	codexIndex string
	opencodeDB string
	bakDir     string
)

func init() {
	home := os.Getenv("USERPROFILE")
	codexDir = filepath.Join(home, ".codex", "sessions")
	codexIndex = filepath.Join(home, ".codex", "session_index.jsonl")
	opencodeDB = filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	exe, _ := os.Executable()
	bakDir = filepath.Join(filepath.Dir(exe), "bak")
	os.MkdirAll(bakDir, 0755)
}

// ---------- Load Sessions ----------

func LoadSessions() *SessionStore {
	return &SessionStore{
		Codex:    loadCodexSessions(),
		OpenCode: loadOpenCodeSessions(),
	}
}

// ---------- Codex Loader ----------

func loadCodexSessions() []*Session {
	var sessions []*Session
	filepath.Walk(codexDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		if s, ok := parseCodexSession(path); ok {
			sessions = append(sessions, s)
		}
		return nil
	})
	sortByTimeDesc(sessions)
	return sessions
}

func parseCodexSession(path string) (*Session, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	s := &Session{Source: "codex", Path: path}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 256*1024), 256*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var env struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &env) != nil {
			continue
		}
		switch env.Type {
		case "session_meta":
			var p struct {
				SessionID string `json:"session_id"`
				Timestamp string `json:"timestamp"`
			}
			if json.Unmarshal(env.Payload, &p) == nil {
				s.ID = p.SessionID
				if t, err := time.Parse(time.RFC3339, p.Timestamp); err == nil {
					s.Time = t.Format("2006-01-02 15:04")
				}
			}
		case "event_msg":
			if s.Title == "" {
				var p struct {
					Type    string `json:"type"`
					Message string `json:"message"`
				}
				if json.Unmarshal(env.Payload, &p) == nil && p.Type == "user_message" {
					s.Title = truncateTitle(p.Message)
				}
			}
		}
		if s.ID != "" && s.Title != "" {
			break
		}
	}
	if s.ID == "" {
		return nil, false
	}
	if s.Title == "" {
		s.Title = truncateTitle(filepath.Base(path))
	}
	if s.Time == "" {
		s.Time = time.Now().Format("2006-01-02 15:04")
	}
	return s, true
}

// ---------- OpenCode Loader ----------

func loadOpenCodeSessions() []*Session {
	if _, err := os.Stat(opencodeDB); err != nil {
		return nil
	}
	db, err := sql.Open("sqlite", opencodeDB)
	if err != nil {
		return nil
	}
	defer db.Close()

	rows, err := db.Query(
		"SELECT id, title, time_created FROM session ORDER BY time_created DESC LIMIT 50")
	if err != nil {
		return nil
	}
	defer rows.Close()

	var sessions []*Session
	for rows.Next() {
		var id, title string
		var ms int64
		if rows.Scan(&id, &title, &ms) == nil {
			sessions = append(sessions, &Session{
				ID:     id,
				Title:  truncateTitle(title),
				Time:   time.UnixMilli(ms).Format("2006-01-02 15:04"),
				Source: "opencode",
			})
		}
	}
	return sessions
}

// ---------- Backup / Delete ----------

func backupFileName(prefix, source, id string) string {
	return filepath.Join(bakDir, fmt.Sprintf("%s-%s-%s.zip", prefix, source, id))
}

func writeZip(zipPath, internalName string, data []byte) error {
	return writeZipEntries(zipPath, map[string][]byte{internalName: data})
}

func writeZipEntries(zipPath string, entries map[string][]byte) error {
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()

	w := zip.NewWriter(f)
	defer w.Close()

	for internalName, data := range entries {
		dst, err := w.Create(internalName)
		if err != nil {
			return err
		}
		if _, err = dst.Write(data); err != nil {
			return err
		}
	}
	return nil
}

func readZipEntry(zipPath, nameSuffix string) ([]byte, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	for _, f := range r.File {
		if strings.HasSuffix(f.Name, nameSuffix) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("entry not found: %s", nameSuffix)
}

func scanZipLines(zipPath, nameSuffix string, fn func(string) bool) {
	data, err := readZipEntry(zipPath, nameSuffix)
	if err != nil {
		return
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 256*1024), 256*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !fn(line) {
			break
		}
	}
}

func backupCodexFile(srcPath string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	entries := map[string][]byte{filepath.Base(srcPath): data}
	if indexLine := codexIndexLine(extractID(srcPath)); len(indexLine) > 0 {
		entries["session_index.json"] = indexLine
	}
	return writeZipEntries(backupFileName("bak", "codex", extractID(srcPath)), entries)
}

func moveCodexFile(srcPath string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	zipPath := backupFileName("del", "codex", extractID(srcPath))
	entries := map[string][]byte{filepath.Base(srcPath): data}
	if indexLine := codexIndexLine(extractID(srcPath)); len(indexLine) > 0 {
		entries["session_index.json"] = indexLine
	}
	if err := writeZipEntries(zipPath, entries); err != nil {
		return err
	}
	if err := removeCodexIndex(extractID(srcPath)); err != nil { return err }
	return os.Remove(srcPath)
}

func codexIndexLine(id string) []byte {
	data, err := os.ReadFile(codexIndex)
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		var entry struct {
			ID string `json:"id"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.ID == id {
			return []byte(line + "\n")
		}
	}
	return nil
}

func removeCodexIndex(id string) error {
	data, err := os.ReadFile(codexIndex)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		var entry struct {
			ID string `json:"id"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.ID == id {
			continue
		}
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	return os.WriteFile(codexIndex, []byte(strings.Join(kept, "\n")+"\n"), 0644)
}

func extractID(path string) string {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, ".jsonl")
	if idx := strings.LastIndex(name, "-"); idx > 0 {
		return name[idx+1:]
	}
	return name
}

func queryRowsAsMaps(rows *sql.Rows) ([]map[string]interface{}, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var result []map[string]interface{}
	for rows.Next() {
		values := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]interface{}, len(cols))
		for i, col := range cols {
			if b, ok := values[i].([]byte); ok {
				m[col] = string(b)
			} else {
				m[col] = values[i]
			}
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func exportOpenCodeSession(id string) (map[string]interface{}, []map[string]interface{}, []map[string]interface{}, error) {
	db, err := sql.Open("sqlite", opencodeDB)
	if err != nil {
		return nil, nil, nil, err
	}
	defer db.Close()

	rows, err := db.Query("SELECT * FROM session WHERE id = ?", id)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, nil, err
	}
	if !rows.Next() {
		return nil, nil, nil, fmt.Errorf("session not found: %s", id)
	}

	values := make([]interface{}, len(cols))
	ptrs := make([]interface{}, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, nil, nil, err
	}

	data := make(map[string]interface{})
	for i, col := range cols {
		switch v := values[i].(type) {
		case []byte:
			var parsed interface{}
			if json.Unmarshal(v, &parsed) == nil {
				data[col] = parsed
			} else {
				data[col] = string(v)
			}
		default:
			data[col] = v
		}
	}
	messages, err := db.Query("SELECT * FROM message WHERE session_id = ?", id)
	if err != nil {
		return nil, nil, nil, err
	}
	defer messages.Close()
	messageData, err := queryRowsAsMaps(messages)
	if err != nil {
		return nil, nil, nil, err
	}
	parts, err := db.Query("SELECT * FROM part WHERE session_id = ?", id)
	if err != nil {
		return nil, nil, nil, err
	}
	defer parts.Close()
	partData, err := queryRowsAsMaps(parts)
	return data, messageData, partData, err
}

func saveOpenCodeToZip(id, prefix string) error {
	data, messages, parts, err := exportOpenCodeSession(id)
	if err != nil {
		return err
	}
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	messageData, err := json.MarshalIndent(messages, "", "  ")
	if err != nil {
		return err
	}
	partData, err := json.MarshalIndent(parts, "", "  ")
	if err != nil {
		return err
	}
	return writeZipEntries(backupFileName(prefix, "opencode", id), map[string][]byte{
		"session.json": jsonData, "messages.json": messageData, "parts.json": partData,
	})
}

func deleteOpenCodeRow(id string) error {
	db, err := sql.Open("sqlite", opencodeDB)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	// OpenCode keeps session state in several child tables. Delete these
	// explicitly because SQLite foreign-key cascades may be disabled.
	for _, table := range []string{"part", "message", "session_context_epoch", "session_input", "session_message", "todo", "session_share"} {
		var exists int
		if err = tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&exists); err == sql.ErrNoRows {
			continue
		} else if err != nil {
			tx.Rollback()
			return err
		}
		if _, err = tx.Exec("DELETE FROM "+table+" WHERE session_id = ?", id); err != nil {
			tx.Rollback()
			return err
		}
	}
	if _, err = tx.Exec("DELETE FROM session WHERE id = ?", id); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func BackupSession(s *Session) error {
	switch s.Source {
	case "codex":
		if s.Path == "" {
			return fmt.Errorf("no file path for codex session")
		}
		return backupCodexFile(s.Path)
	case "opencode":
		return saveOpenCodeToZip(s.ID, "bak")
	}
	return fmt.Errorf("unknown source: %s", s.Source)
}

func DeleteSession(s *Session) error {
	switch s.Source {
	case "codex":
		if s.Path == "" {
			return fmt.Errorf("no file path for codex session")
		}
		return moveCodexFile(s.Path)
	case "opencode":
		if err := saveOpenCodeToZip(s.ID, "del"); err != nil {
			return err
		}
		return deleteOpenCodeRow(s.ID)
	}
	return fmt.Errorf("unknown source: %s", s.Source)
}

// ---------- Bak Loader ----------

func LoadBakEntries() []*BakEntry {
	return loadFilteredEntries("")
}

func LoadBackupEntries() []*BakEntry {
	return loadFilteredEntries("bak")
}

func LoadDeletedEntries() []*BakEntry {
	return loadFilteredEntries("del")
}

func loadFilteredEntries(prefix string) []*BakEntry {
	matches, _ := filepath.Glob(filepath.Join(bakDir, "*.zip"))
	var list []*BakEntry
	for _, zipPath := range matches {
		e := parseBakZip(zipPath)
		if e == nil || (prefix != "" && e.Type != prefix) {
			continue
		}
		list = append(list, e)
	}
	sortBakByTimeDesc(list)
	return list
}

func EmptyDeletedEntries() (int, error) {
	entries := LoadDeletedEntries()
	var failed int
	for _, e := range entries {
		if err := os.Remove(e.ZipPath); err != nil {
			failed++
		}
	}
	return len(entries) - failed, nil
}

func parseBakZip(zipPath string) *BakEntry {
	name := strings.TrimSuffix(filepath.Base(zipPath), ".zip")
	parts := strings.SplitN(name, "-", 3)
	if len(parts) != 3 {
		return nil
	}
	prefix, source, id := parts[0], parts[1], parts[2]
	if prefix != "bak" && prefix != "del" {
		return nil
	}

	e := &BakEntry{
		ID:      id,
		Source:  source,
		Type:    prefix,
		ZipPath: zipPath,
		Title:   id,
	}

	switch source {
	case "codex":
		scanZipLines(zipPath, ".jsonl", func(line string) bool {
			var env struct {
				Type    string          `json:"type"`
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal([]byte(line), &env) != nil {
				return true
			}
			switch env.Type {
			case "session_meta":
				var p struct {
					Timestamp string `json:"timestamp"`
				}
				if json.Unmarshal(env.Payload, &p) == nil && p.Timestamp != "" {
					if t, err := time.Parse(time.RFC3339, p.Timestamp); err == nil {
						e.Time = t.Format("2006-01-02 15:04")
					}
				}
			case "event_msg":
				if e.Title == id {
					var p struct {
						Type    string `json:"type"`
						Message string `json:"message"`
					}
					if json.Unmarshal(env.Payload, &p) == nil && p.Type == "user_message" {
						e.Title = truncateTitle(p.Message)
					}
				}
			}
			return e.Title == id || e.Time == ""
		})

	case "opencode":
		if data, err := readZipEntry(zipPath, "session.json"); err == nil {
			var m map[string]interface{}
			if json.Unmarshal(data, &m) == nil {
				if title, ok := m["title"].(string); ok {
					e.Title = truncateTitle(title)
				}
				if ms, ok := m["time_created"].(float64); ok {
					e.Time = time.UnixMilli(int64(ms)).Format("2006-01-02 15:04")
				}
			}
		}
	}

	if e.Time == "" {
		if fi, err := os.Stat(zipPath); err == nil {
			e.Time = fi.ModTime().Format("2006-01-02 15:04")
		}
	}
	return e
}

// ---------- View Session Content ----------

func GetSessionContent(s *Session) (string, error) {
	switch s.Source {
	case "codex":
		return getCodexContent(s.Path)
	case "opencode":
		return getOpenCodeContent(s.ID)
	}
	return "", fmt.Errorf("unknown source: %s", s.Source)
}

func GetBakContent(e *BakEntry) (string, error) {
	switch e.Source {
	case "codex":
		data, err := readZipEntry(e.ZipPath, ".jsonl")
		if err != nil {
			return "", err
		}
		return formatCodexContent(data)
	case "opencode":
		data, err := readZipEntry(e.ZipPath, "session.json")
		if err != nil {
			return "", err
		}
		var m map[string]interface{}
		if json.Unmarshal(data, &m) != nil {
			return "", fmt.Errorf("invalid session data")
		}
		title := ""
		if t, ok := m["title"].(string); ok {
			title = t
		}
		return fmt.Sprintf("[OpenCode Session: %s]\n\n(备份文件中仅包含会话元信息，不包含对话内容)", title), nil
	}
	return "", fmt.Errorf("unknown source: %s", e.Source)
}

func getCodexContent(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return formatCodexContent(data)
}

func formatCodexContent(data []byte) (string, error) {
	var b strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 512*1024), 512*1024)

	writeMsg := func(ts, label, msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		if len(msg) > 5000 {
			msg = msg[:5000] + "...\n(内容过长已截断)"
		}
		b.WriteString(fmt.Sprintf("\n[%s] %s:\n", ts, label))
		b.WriteString(msg + "\n")
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var env struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &env) != nil {
			continue
		}

		t, _ := time.Parse(time.RFC3339, env.Timestamp)
		ts := t.Format("01-02 15:04:05")

		switch env.Type {
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			switch p.Type {
			case "user_message":
				writeMsg(ts, "🙋 用户", p.Message)
			case "agent_message":
				writeMsg(ts, "🤖 AI", p.Message)
			case "commentary":
				writeMsg(ts, "💬 思考", p.Message)
			case "tool_result":
				writeMsg(ts, "🔧 工具", p.Message)
			default:
				writeMsg(ts, p.Type, p.Message)
			}

		case "response_item":
			var p struct {
				Role    string            `json:"role"`
				Phase   string            `json:"phase"`
				Content []json.RawMessage `json:"content"`
			}
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			if p.Phase == "commentary" || p.Role == "developer" {
				continue
			}
			for _, c := range p.Content {
				var ct struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal(c, &ct) == nil && ct.Text != "" {
					label := p.Role
					if label == "assistant" {
						label = "🤖 AI"
					} else {
						label = "📝 " + label
					}
					writeMsg(ts, label, ct.Text)
				}

				var fc struct {
					Type      string `json:"type"`
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				}
				if json.Unmarshal(c, &fc) == nil && fc.Type == "function_call" {
					writeMsg(ts, "🔧 调用: "+fc.Name, fc.Arguments)
				}
			}

		case "turn_context":
			// skip
		}
	}

	result := strings.TrimSpace(b.String())
	if result == "" {
		result = "(无对话内容)"
	}
	return result, nil
}

func getOpenCodeContent(id string) (string, error) {
	db, err := sql.Open("sqlite", opencodeDB)
	if err != nil {
		return "", err
	}
	defer db.Close()

	var b strings.Builder

	var title string
	var ms int64
	db.QueryRow("SELECT title, time_created FROM session WHERE id = ?", id).Scan(&title, &ms)
	if title != "" {
		b.WriteString(fmt.Sprintf("会话: %s\n时间: %s\n",
			title, time.UnixMilli(ms).Format("2006-01-02 15:04:05")))
	}

	writeMsg := func(ts, label, msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		if len(msg) > 5000 {
			msg = msg[:5000] + "...\n(内容过长已截断)"
		}
		b.WriteString(fmt.Sprintf("\n[%s] %s:\n", ts, label))
		b.WriteString(msg + "\n")
	}

	rows, err := db.Query(
		`SELECT m.id, m.time_created, m.data
		 FROM message m
		 WHERE m.session_id = ?
		 ORDER BY m.time_created ASC`, id)
	if err != nil {
		return b.String(), nil
	}
	defer rows.Close()

	for rows.Next() {
		var msgID string
		var timeCreated int64
		var data string
		if rows.Scan(&msgID, &timeCreated, &data) != nil {
			continue
		}
		ts := time.UnixMilli(timeCreated).Format("01-02 15:04:05")

		var msgData struct {
			Role  string `json:"role"`
			Agent string `json:"agent"`
		}
		json.Unmarshal([]byte(data), &msgData)

		roleLabel := msgData.Role
		switch roleLabel {
		case "user":
			roleLabel = "🙋 用户"
		case "assistant":
			roleLabel = "🤖 AI"
			if msgData.Agent != "" {
				roleLabel += " (" + msgData.Agent + ")"
			}
		default:
			roleLabel = "📝 " + roleLabel
		}

		partRows, err := db.Query(
			"SELECT data FROM part WHERE message_id = ? AND session_id = ? ORDER BY id ASC",
			msgID, id)
		if err != nil {
			continue
		}

		for partRows.Next() {
			var partData string
			if partRows.Scan(&partData) != nil {
				continue
			}
			var pd struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Tool   string `json:"tool"`
				CallID string `json:"callID"`
			}
			if json.Unmarshal([]byte(partData), &pd) != nil {
				continue
			}
			switch pd.Type {
			case "text":
				if pd.Text != "" {
					writeMsg(ts, roleLabel, pd.Text)
				}
			case "reasoning":
				if pd.Text != "" {
					writeMsg(ts, "💬 推理", pd.Text)
				}
			case "tool":
				writeMsg(ts, "🔧 工具: "+pd.Tool, pd.Text)
			}
		}
		partRows.Close()
	}

	result := strings.TrimSpace(b.String())
	if result == "" {
		result = "(无对话内容)"
	}
	return result, nil
}

// ---------- Restore ----------

func RestoreEntry(e *BakEntry) error {
	switch e.Source {
	case "codex":
		return restoreCodex(e)
	case "opencode":
		return restoreOpenCode(e)
	}
	return fmt.Errorf("unknown source: %s", e.Source)
}

func restoreCodex(e *BakEntry) error {
	data, err := readZipEntry(e.ZipPath, ".jsonl")
	if err != nil {
		return err
	}

	// Try to extract timestamp for directory organization
	var meta struct {
		Payload struct {
			Timestamp string `json:"timestamp"`
		} `json:"payload"`
	}
	outPath := filepath.Join(codexDir, e.ID+".jsonl")
	if json.Unmarshal(data, &meta) == nil && meta.Payload.Timestamp != "" {
		if t, err := time.Parse(time.RFC3339, meta.Payload.Timestamp); err == nil {
			dayDir := filepath.Join(codexDir, t.Format("2006"), t.Format("01"), t.Format("02"))
			os.MkdirAll(dayDir, 0755)
			outPath = filepath.Join(dayDir,
				fmt.Sprintf("rollout-%s-%s.jsonl", t.Format("2006-01-02T15-04-05"), e.ID))
		}
	}
	os.MkdirAll(filepath.Dir(outPath), 0755)
	if err := os.WriteFile(outPath, data, 0644); err != nil {
		return err
	}
	if indexLine, err := readZipEntry(e.ZipPath, "session_index.json"); err == nil {
		if err := removeCodexIndex(e.ID); err != nil {
			return err
		}
		f, err := os.OpenFile(codexIndex, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err = f.Write(indexLine); err != nil {
			return err
		}
	}
	return nil
}

func restoreOpenCode(e *BakEntry) error {
	data, err := readZipEntry(e.ZipPath, "session.json")
	if err != nil {
		return err
	}
	var m map[string]interface{}
	if json.Unmarshal(data, &m) != nil {
		return fmt.Errorf("invalid session data in backup")
	}
	var messages, parts []map[string]interface{}
	if data, err := readZipEntry(e.ZipPath, "messages.json"); err == nil {
		if json.Unmarshal(data, &messages) != nil {
			return fmt.Errorf("invalid message data in backup")
		}
	}
	if data, err := readZipEntry(e.ZipPath, "parts.json"); err == nil {
		if json.Unmarshal(data, &parts) != nil {
			return fmt.Errorf("invalid part data in backup")
		}
	}

	db, err := sql.Open("sqlite", opencodeDB)
	if err != nil {
		return err
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	insertMap := func(table string, row map[string]interface{}) error {
		var cols, phs []string
		var vals []interface{}
		for k, v := range row {
			cols = append(cols, k)
			phs = append(phs, "?")
			vals = append(vals, v)
		}
		query := fmt.Sprintf("INSERT OR REPLACE INTO %s (%s) VALUES (%s)", table, strings.Join(cols, ","), strings.Join(phs, ","))
		_, err := tx.Exec(query, vals...)
		return err
	}
	if err = insertMap("session", m); err != nil {
		tx.Rollback()
		return err
	}
	for _, row := range messages {
		if err = insertMap("message", row); err != nil {
			tx.Rollback()
			return err
		}
	}
	for _, row := range parts {
		if err = insertMap("part", row); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ---------- Bak Delete ----------

func DeleteBakEntry(e *BakEntry) error {
	return os.Remove(e.ZipPath)
}

// ---------- Helpers ----------

func truncateTitle(s string) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > 60 {
		return string(runes[:60]) + "..."
	}
	return s
}

func sortByTimeDesc(items []*Session) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].Time > items[j].Time
	})
}

func sortBakByTimeDesc(items []*BakEntry) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].Time > items[j].Time
	})
}

// ---------- Session Table Model ----------

type SessionModel struct {
	walk.TableModelBase
	items []*Session
}

func NewSessionModel(items []*Session) *SessionModel {
	m := new(SessionModel)
	m.items = items
	if m.items == nil {
		m.items = []*Session{}
	}
	return m
}

func (m *SessionModel) RowCount() int                      { return len(m.items) }
func (m *SessionModel) Checked(index int) bool             { return m.items[index].Checked }
func (m *SessionModel) SetChecked(index int, c bool) error { m.items[index].Checked = c; return nil }
func (m *SessionModel) Items() []*Session                  { return m.items }

func (m *SessionModel) Value(row, col int) interface{} {
	item := m.items[row]
	switch col {
	case 0:
		return fmt.Sprintf("%d", row+1)
	case 1:
		return item.Title
	case 2:
		return item.Time
	}
	return ""
}

func (m *SessionModel) RemoveChecked() []*Session {
	var removed, kept []*Session
	for _, s := range m.items {
		if s.Checked {
			removed = append(removed, s)
		} else {
			kept = append(kept, s)
		}
	}
	m.items = kept
	return removed
}

// ---------- Bak Table Model ----------

type BakModel struct {
	walk.TableModelBase
	items []*BakEntry
}

func NewBakModel(items []*BakEntry) *BakModel {
	m := new(BakModel)
	m.items = items
	if m.items == nil {
		m.items = []*BakEntry{}
	}
	return m
}

func (m *BakModel) RowCount() int                      { return len(m.items) }
func (m *BakModel) Checked(index int) bool             { return m.items[index].Checked }
func (m *BakModel) SetChecked(index int, c bool) error { m.items[index].Checked = c; return nil }
func (m *BakModel) Items() []*BakEntry                 { return m.items }

func (m *BakModel) Value(row, col int) interface{} {
	e := m.items[row]
	switch col {
	case 0:
		return fmt.Sprintf("%d", row+1)
	case 1:
		src := "Codex"
		if e.Source == "opencode" {
			src = "OpenCode"
		}
		return fmt.Sprintf("[%s][%s] %s", src, e.TypeLabel(), e.Title)
	case 2:
		return e.Time
	}
	return ""
}

func (m *BakModel) RemoveChecked() []*BakEntry {
	var removed, kept []*BakEntry
	for _, e := range m.items {
		if e.Checked {
			removed = append(removed, e)
		} else {
			kept = append(kept, e)
		}
	}
	m.items = kept
	return removed
}
