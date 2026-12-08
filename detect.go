package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Fork is what detect prints. args go after the agent's program name.
type Fork struct {
	Agent   string   `json:"agent"`
	Session string   `json:"session"`
	Cwd     string   `json:"cwd"`
	Args    []string `json:"args"`
}

type agent struct {
	// sessionFlag precedes the session ID in the resume command the agent reports to Rex.
	sessionFlag string
	makeArgs    func(session string) []string
}

var agents = map[string]agent{
	"claude": {
		sessionFlag: "--resume",
		makeArgs:    func(s string) []string { return []string{"--resume", s, "--fork-session"} },
	},
	"codex": {
		sessionFlag: "resume",
		makeArgs:    func(s string) []string { return []string{"fork", s} },
	},
}

type process struct {
	Pid   int    `json:"pid"`
	Name  string `json:"name"`
	Argv0 string `json:"argv0"`
	Cwd   string `json:"cwd"`
}

func (p process) programName() string {
	if p.Argv0 != "" {
		return filepath.Base(p.Argv0)
	}
	return p.Name
}

type resumeRecord struct {
	Program string   `json:"program"`
	Cwd     string   `json:"cwd"`
	Command []string `json:"command"`
	Owner   *struct {
		Pid int `json:"pid"`
	} `json:"owner"`
}

// pane reads a Rex terminal pane.
type pane interface {
	foreground() (*process, error)
	resumeRecords() ([]resumeRecord, error)
	title() (string, error)
}

// sources reads the session stores each agent keeps on disk.
type sources interface {
	claudeSession(pid int) (session, cwd string, ok bool)
	codexThread(cwd, threadName string) (string, error)
}

func detect(p pane, s sources) (Fork, error) {
	fg, err := p.foreground()
	if err != nil {
		return Fork{}, err
	}
	if fg == nil {
		return Fork{}, fmt.Errorf("Nothing to fork: the focused pane runs no program.")
	}

	records, err := p.resumeRecords()
	if err != nil {
		return Fork{}, err
	}
	for _, r := range records {
		a, ok := agents[r.Program]
		if !ok || r.Owner == nil || r.Owner.Pid != fg.Pid {
			continue
		}
		if session := wordAfter(r.Command, a.sessionFlag); session != "" {
			return makeFork(r.Program, session, firstNonEmpty(r.Cwd, fg.Cwd)), nil
		}
	}

	name := fg.programName()
	if name == "codex" {
		title, err := p.title()
		if err != nil {
			return Fork{}, err
		}
		thread, err := s.codexThread(fg.Cwd, threadNameFromTitle(title))
		if err != nil {
			return Fork{}, err
		}
		if thread == "" {
			return Fork{}, fmt.Errorf("Codex in the focused pane has no saved thread yet. Send it a message first.")
		}
		return makeFork("codex", thread, fg.Cwd), nil
	}
	// Claude's process name is its version number, so its session file is the test.
	if session, cwd, ok := s.claudeSession(fg.Pid); ok {
		return makeFork("claude", session, firstNonEmpty(cwd, fg.Cwd)), nil
	}
	return Fork{}, fmt.Errorf("Nothing to fork: the focused pane runs `%s`, not Claude or Codex.", name)
}

func makeFork(name, session, cwd string) Fork {
	return Fork{Agent: name, Session: session, Cwd: cwd, Args: agents[name].makeArgs(session)}
}

func wordAfter(words []string, flag string) string {
	for i, w := range words {
		if w == flag && i+1 < len(words) {
			return words[i+1]
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var titlePattern = regexp.MustCompile(`^(.*) \| [^|]*$`)

// threadNameFromTitle reads Codex's terminal title, "<thread name> | <folder>".
func threadNameFromTitle(title string) string {
	if m := titlePattern.FindStringSubmatch(title); m != nil {
		return m[1]
	}
	return ""
}

type rexPane struct{ block string }

func (p rexPane) call(method string, out any) error {
	cmd := exec.Command(rexPath(), "block", "call", "-b", p.block, method, "{}")
	cmd.Stderr = os.Stderr
	stdout, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("rex block call %s: %w", method, err)
	}
	return json.Unmarshal(stdout, out)
}

func (p rexPane) foreground() (*process, error) {
	var reply struct {
		Foreground *process `json:"foreground"`
	}
	err := p.call("process", &reply)
	return reply.Foreground, err
}

func (p rexPane) resumeRecords() ([]resumeRecord, error) {
	var reply struct {
		Records []resumeRecord `json:"records"`
	}
	err := p.call("program_resume_records", &reply)
	return reply.Records, err
}

func (p rexPane) title() (string, error) {
	var reply struct {
		Title string `json:"title"`
	}
	err := p.call("title", &reply)
	return reply.Title, err
}

// rexPath finds rex when the caller's PATH, such as a Rex action's, leaves out ~/.local/bin.
func rexPath() string {
	if path, err := exec.LookPath("rex"); err == nil {
		return path
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "bin", "rex")
	}
	return "rex"
}

type diskSources struct {
	claudeDir string
	codexHome string
}

func newSources(home string) diskSources {
	return diskSources{
		claudeDir: firstNonEmpty(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude")),
		codexHome: firstNonEmpty(os.Getenv("CODEX_HOME"), filepath.Join(home, ".codex")),
	}
}

// Claude writes sessions/<pid>.json for each running Claude process.
func (d diskSources) claudeSession(pid int) (string, string, bool) {
	data, err := os.ReadFile(filepath.Join(d.claudeDir, "sessions", strconv.Itoa(pid)+".json"))
	if err != nil {
		return "", "", false
	}
	var record struct {
		SessionID string `json:"sessionId"`
		Cwd       string `json:"cwd"`
	}
	if json.Unmarshal(data, &record) != nil || record.SessionID == "" {
		return "", "", false
	}
	return record.SessionID, record.Cwd, true
}

// codexThread returns the newest user thread in cwd, preferring threads named threadName.
// Codex reports no resume record, and a shared app-server runs its hooks, so nothing
// else ties a pane to its thread.
func (d diskSources) codexThread(cwd, threadName string) (string, error) {
	db, err := newestStateDB(d.codexHome)
	if err != nil {
		return "", err
	}
	order := "updated_at_ms desc"
	if threadName != "" {
		order = "name = " + quoteSQL(threadName) + " desc, " + order
	}
	query := "select id from threads where thread_source = 'user' and archived = 0" +
		" and cwd = " + quoteSQL(cwd) + " order by " + order + " limit 1"
	out, err := exec.Command("sqlite3", "-readonly", db, query).Output()
	if err != nil {
		return "", fmt.Errorf("sqlite3 %s: %w", db, err)
	}
	return strings.TrimSpace(string(out)), nil
}

var stateDBPattern = regexp.MustCompile(`state_(\d+)\.sqlite$`)

// newestStateDB picks the highest state_<n>.sqlite, since Codex bumps n on schema changes.
func newestStateDB(codexHome string) (string, error) {
	paths, _ := filepath.Glob(filepath.Join(codexHome, "state_*.sqlite"))
	versions := map[string]int{}
	for _, p := range paths {
		if m := stateDBPattern.FindStringSubmatch(p); m != nil {
			versions[p], _ = strconv.Atoi(m[1])
		}
	}
	if len(versions) == 0 {
		return "", fmt.Errorf("no Codex state database in %s", codexHome)
	}
	sorted := make([]string, 0, len(versions))
	for p := range versions {
		sorted = append(sorted, p)
	}
	sort.Slice(sorted, func(i, j int) bool { return versions[sorted[i]] > versions[sorted[j]] })
	return sorted[0], nil
}

func quoteSQL(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
