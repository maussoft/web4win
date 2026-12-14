package diag

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cacheDir gives the test a %LOCALAPPDATA% of its own.
func cacheDir(t *testing.T) string {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	root, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func begin(t *testing.T, root string, also ...slog.Handler) *session {
	old, every := slog.Default(), pollEvery
	pollEvery = 10 * time.Millisecond
	s := start(root, "test4win", "1.2.3", also...)
	t.Cleanup(func() {
		s.close()
		slog.SetDefault(old)
		pollEvery = every
	})
	return s
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func setLevel(t *testing.T, app, level string) {
	t.Helper()
	if err := SetLevel(app, level); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no " + what)
}

func TestSnapshotHasDebugRecords(t *testing.T) {
	root := cacheDir(t)
	setLevel(t, "", "info")
	var other bytes.Buffer
	s := begin(t, root, slog.NewTextHandler(&other, nil))
	slog.Debug("a detail")
	slog.Info("an event")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir, err := RequestSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := filepath.Glob(filepath.Join(dir, "test4win-*"))
	if len(got) != 1 {
		t.Fatalf("snapshots: %v", got)
	}
	if r := read(t, filepath.Join(got[0], "recent.jsonl")); !strings.Contains(r, "a detail") || !strings.Contains(r, "an event") {
		t.Errorf("recent.jsonl: %s", r)
	}
	if g := read(t, filepath.Join(got[0], "goroutines.txt")); !strings.Contains(g, "TestSnapshotHasDebugRecords") {
		t.Errorf("goroutines.txt: %s", g)
	}
	if i := read(t, filepath.Join(got[0], "info.json")); !strings.Contains(i, `"version": "1.2.3"`) || !strings.Contains(i, `"reason": "request"`) {
		t.Errorf("info.json: %s", i)
	}
	if l := read(t, s.log.path); strings.Contains(l, "a detail") || !strings.Contains(l, "an event") {
		t.Errorf("log: %s", l)
	}
	if !strings.Contains(other.String(), "an event") {
		t.Errorf("the other handler got %q", other.String())
	}
}

func TestOffWritesNothing(t *testing.T) {
	root := cacheDir(t)
	var other bytes.Buffer
	begin(t, root, slog.NewTextHandler(&other, nil))
	slog.Error("an error")
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(root); err == nil {
		t.Error("something was written")
	}
	if !strings.Contains(other.String(), "an error") {
		t.Errorf("the log of the program got %q", other.String())
	}
}

func TestLevelLive(t *testing.T) {
	root := cacheDir(t)
	s := begin(t, root)
	setLevel(t, "", "error")
	waitFor(t, "level error", func() bool { return s.level.Level() == slog.LevelError })
	slog.Info("not this one")
	setLevel(t, "test4win", "debug")
	waitFor(t, "level debug", func() bool { return s.level.Level() == slog.LevelDebug })
	slog.Debug("a detail")
	if err := s.snapshot("one", "request"); err != nil {
		t.Fatal(err)
	}
	traces, _ := filepath.Glob(filepath.Join(root, "snapshots", "one", "*", "trace.out"))
	if len(traces) != 1 || read(t, traces[0]) == "" {
		t.Errorf("no trace: %v", traces)
	}
	setLevel(t, "test4win", "off")
	waitFor(t, "level off", func() bool { return s.level.Level() == off })
	slog.Error("nor this one")
	if l := read(t, s.log.path); !strings.Contains(l, "a detail") || strings.Contains(l, "this one") {
		t.Errorf("log: %s", l)
	}
}

func TestLevels(t *testing.T) {
	cacheDir(t)
	if l := Level(""); l != "off" {
		t.Errorf("first level %q", l)
	}
	setLevel(t, "", "warn")
	setLevel(t, "note4win", "debug")
	if a, b, c := Level(""), Level("note4win"), Level("calc4win"); a != "warn" || b != "debug" || c != "warn" {
		t.Errorf("levels %s %s %s", a, b, c)
	}
	setLevel(t, "", "info")
	if l := Level("note4win"); l != "info" {
		t.Errorf("level for all is not for note4win: %s", l)
	}
	if SetLevel("", "loud") == nil {
		t.Error("an unknown level is taken")
	}
}

func TestFile(t *testing.T) {
	root := cacheDir(t)
	setLevel(t, "", "info")
	s := begin(t, root)
	path := filepath.Join(t.TempDir(), "a.txt")
	File("open", path)(os.ErrNotExist)
	os.WriteFile(path, []byte("12345"), 0o600)
	File("save", path)(nil)
	if l := read(t, s.log.path); !strings.Contains(l, `"msg":"open failed"`) || !strings.Contains(l, `"bytes":5`) {
		t.Errorf("log: %s", l)
	}
}

func TestOldRequestIsNotAnswered(t *testing.T) {
	root := cacheDir(t)
	if err := writeControl(root, control{Snapshot: "old"}); err != nil {
		t.Fatal(err)
	}
	begin(t, root)
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(root, "snapshots")); err == nil {
		t.Error("a snapshot was made")
	}
}

// TestHelper is the program that the tests below start.
func TestHelper(t *testing.T) {
	mode := os.Getenv("DIAG_HELPER")
	if mode == "" {
		t.Skip("only for the other tests")
	}
	Start("test4win", "1.2.3")
	switch mode {
	case "exit":
		Exit(3)
	case "recover":
		defer func() {
			Crash(recover(), []byte("the stack"))
			os.Exit(2)
		}()
		panic("boom")
	case "fatal":
		go func() { panic("boom elsewhere") }()
		select {}
	}
}

func helper(t *testing.T, mode string) int {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelper$")
	cmd.Env = append(os.Environ(), "DIAG_HELPER="+mode)
	cmd.Run()
	return cmd.ProcessState.ExitCode()
}

func one(t *testing.T, pattern string) string {
	t.Helper()
	got, _ := filepath.Glob(pattern)
	if len(got) != 1 {
		t.Fatalf("%s: %v", pattern, got)
	}
	return read(t, got[0])
}

func TestExit(t *testing.T) {
	root := cacheDir(t)
	setLevel(t, "", "info")
	if code := helper(t, "exit"); code != 3 {
		t.Errorf("exit code %d", code)
	}
	if l := one(t, filepath.Join(root, "test4win", "*.jsonl")); !strings.Contains(l, `"msg":"exit"`) {
		t.Errorf("log: %s", l)
	}
	if got, _ := filepath.Glob(filepath.Join(root, "test4win", "*.crash.txt")); len(got) != 0 {
		t.Errorf("crash file left: %v", got)
	}
}

func TestCrash(t *testing.T) {
	root := cacheDir(t)
	helper(t, "recover")
	if _, err := os.Stat(root); err == nil {
		t.Error("a crash was saved that was not asked for")
	}
	setLevel(t, "", "error")
	helper(t, "recover")
	if r := one(t, filepath.Join(root, "snapshots", "crash-*", "test4win-*", "recent.jsonl")); !strings.Contains(r, "boom") || !strings.Contains(r, "the stack") {
		t.Errorf("recent.jsonl: %s", r)
	}
}

func TestFatal(t *testing.T) {
	root := cacheDir(t)
	helper(t, "fatal")
	if _, err := os.Stat(root); err == nil {
		t.Error("a fatal error was saved that was not asked for")
	}
	setLevel(t, "", "error")
	helper(t, "fatal")
	c := one(t, filepath.Join(root, "test4win", "*.crash.txt"))
	if !strings.Contains(c, "boom elsewhere") || !strings.Contains(c, "TestHelper") {
		t.Errorf("crash file: %s", c)
	}
}

func TestNotStarted(t *testing.T) {
	Crash("nothing", nil) // a program that did not call Start
}

func TestRingAndRotate(t *testing.T) {
	r := &ring{max: 10}
	for _, s := range []string{"aaaa\n", "bbbb\n", "cccc\n"} {
		r.Write([]byte(s))
	}
	if got := string(r.Bytes()); got != "bbbb\ncccc\n" {
		t.Errorf("ring: %q", got)
	}

	l := &logFile{path: filepath.Join(t.TempDir(), "x.jsonl")}
	defer l.Close()
	l.Write(make([]byte, maxLog))
	l.Write([]byte("new"))
	if got := read(t, l.path); got != "new" {
		t.Errorf("log after rotating: %d bytes", len(got))
	}
	if i, err := os.Stat(l.path + ".old"); err != nil || i.Size() != maxLog {
		t.Errorf("old log: %v", err)
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	for i := range keepRuns + 2 {
		os.WriteFile(filepath.Join(dir, string(rune('a'+i))+".jsonl"), []byte("x"), 0o600)
	}
	prune(dir)
	if got, _ := filepath.Glob(filepath.Join(dir, "*.jsonl")); len(got) != keepRuns-1 || filepath.Base(got[0]) != "d.jsonl" {
		t.Errorf("left: %v", got)
	}
}

func TestValidID(t *testing.T) {
	for _, id := range []string{"", "..", `a\b`, "a/b", "c:"} {
		if validID(id) {
			t.Errorf("validID(%q)", id)
		}
	}
	if !validID("crash-20261214-101112.123") {
		t.Error("a good one is refused")
	}
}
