package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

type fakePane struct {
	fg        *process
	records   []resumeRecord
	titleText string
}

func (f fakePane) foreground() (*process, error)          { return f.fg, nil }
func (f fakePane) resumeRecords() ([]resumeRecord, error) { return f.records, nil }
func (f fakePane) title() (string, error)                 { return f.titleText, nil }

type fakeSources struct {
	claude      map[int][2]string
	codex       string
	codexCalled [2]string
}

func (f *fakeSources) claudeSession(pid int) (string, string, bool) {
	s, ok := f.claude[pid]
	return s[0], s[1], ok
}

func (f *fakeSources) codexThread(cwd, name string) (string, error) {
	f.codexCalled = [2]string{cwd, name}
	return f.codex, nil
}

func owner(pid int) *struct {
	Pid int `json:"pid"`
} {
	return &struct {
		Pid int `json:"pid"`
	}{Pid: pid}
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name    string
		pane    fakePane
		sources fakeSources
		want    Fork
		wantErr string
	}{
		{
			name: "claude from resume record",
			pane: fakePane{
				fg: &process{Pid: 10, Name: "2.1.337", Argv0: "claude", Cwd: "/w"},
				records: []resumeRecord{{Program: "claude", Cwd: "/r", Owner: owner(10),
					Command: []string{"claude", "--resume", "c-1", "--dangerously-skip-permissions"}}},
			},
			want: Fork{Agent: "claude", Session: "c-1", Cwd: "/r", Args: []string{"--resume", "c-1", "--fork-session"}},
		},
		{
			name: "record of another process is ignored",
			pane: fakePane{
				fg:      &process{Pid: 11, Name: "zsh", Argv0: "-zsh", Cwd: "/w"},
				records: []resumeRecord{{Program: "claude", Owner: owner(99), Command: []string{"claude", "--resume", "old"}}},
			},
			wantErr: "Nothing to fork: the focused pane runs `-zsh`, not Claude or Codex.",
		},
		{
			name:    "claude from session file",
			pane:    fakePane{fg: &process{Pid: 12, Name: "2.1.337", Argv0: "claude", Cwd: "/w"}},
			sources: fakeSources{claude: map[int][2]string{12: {"c-2", "/c"}}},
			want:    Fork{Agent: "claude", Session: "c-2", Cwd: "/c", Args: []string{"--resume", "c-2", "--fork-session"}},
		},
		{
			name:    "codex from thread lookup",
			pane:    fakePane{fg: &process{Pid: 13, Name: "codex", Argv0: "codex", Cwd: "/w"}, titleText: "Fix login | w"},
			sources: fakeSources{codex: "x-1"},
			want:    Fork{Agent: "codex", Session: "x-1", Cwd: "/w", Args: []string{"fork", "x-1"}},
		},
		{
			name:    "codex without a thread",
			pane:    fakePane{fg: &process{Pid: 14, Name: "codex", Argv0: "codex", Cwd: "/w"}, titleText: "w"},
			wantErr: "Codex in the focused pane has no saved thread yet. Send it a message first.",
		},
		{
			name:    "no foreground program",
			pane:    fakePane{},
			wantErr: "Nothing to fork: the focused pane runs no program.",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sources := c.sources
			got, err := detect(c.pane, &sources)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("error = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestDetectPassesThreadNameFromTitle(t *testing.T) {
	sources := fakeSources{codex: "x-1"}
	pane := fakePane{fg: &process{Pid: 1, Argv0: "codex", Cwd: "/w"}, titleText: "Fix a | b | w"}
	if _, err := detect(pane, &sources); err != nil {
		t.Fatal(err)
	}
	if want := [2]string{"/w", "Fix a | b"}; sources.codexCalled != want {
		t.Fatalf("codexThread called with %v, want %v", sources.codexCalled, want)
	}
}

func TestCodexThread(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	home := t.TempDir()
	db := filepath.Join(home, "state_5.sqlite")
	setup := `create table threads (id text, cwd text, name text, thread_source text, archived int, updated_at_ms int);
insert into threads values
  ('newest-other-name', '/w', 'Other', 'user', 0, 300),
  ('named', '/w', 'Fix it''s login', 'user', 0, 200),
  ('subagent', '/w', 'Fix it''s login', 'guardian_review', 0, 400),
  ('archived', '/w', 'Fix it''s login', 'user', 1, 500),
  ('other-folder', '/x', 'Fix it''s login', 'user', 0, 600);`
	if out, err := exec.Command("sqlite3", db, setup).CombinedOutput(); err != nil {
		t.Fatalf("setup: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(home, "state_4.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := diskSources{codexHome: home}

	cases := []struct{ name, threadName, want string }{
		{"prefers the matching name", "Fix it's login", "named"},
		{"falls back to the newest thread", "", "newest-other-name"},
		{"unknown name falls back to the newest", "Nope", "newest-other-name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := d.codexThread("/w", c.threadName)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
