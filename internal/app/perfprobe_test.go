//go:build linux

package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
)

// timedView records when pages are shown.
type timedView struct {
	fakeView
	start time.Time
	shows []time.Duration
}

func (v *timedView) SetPage(p *engine.Page, keep bool) {
	v.shows = append(v.shows, time.Since(v.start))
	if os.Getenv("WEB4WIN_PERF_WHO") != "" {
		var pcs [40]uintptr
		n := runtime.Callers(2, pcs[:])
		fr := runtime.CallersFrames(pcs[:n])
		var who []string
		for {
			f, more := fr.Next()
			if strings.Contains(f.Function, "web4win/internal/") && !strings.Contains(f.Function, "perfprobe") {
				who = append(who, f.Function[strings.LastIndex(f.Function, "/")+1:])
			}
			if !more || len(who) > 7 {
				break
			}
		}
		fmt.Printf("SetPage at %v: %s\n", time.Since(v.start).Round(time.Millisecond), strings.Join(who, " < "))
	}
	v.Show(p, keep)
}

// tape records responses into a folder, or plays them back from it, so
// that the probe measures the work of the browser without the network.
type tape struct {
	rt     http.RoundTripper
	dir    string
	replay bool
}

func (c tape) RoundTrip(r *http.Request) (*http.Response, error) {
	h := sha1.Sum([]byte(r.Method + " " + r.URL.String()))
	f := filepath.Join(c.dir, hex.EncodeToString(h[:]))
	if c.replay {
		b, err := os.ReadFile(f)
		if err != nil {
			return &http.Response{StatusCode: 404, Status: "404 Not Found", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
		return http.ReadResponse(bufio.NewReader(bytes.NewReader(b)), r)
	}
	resp, err := c.rt.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	b, err := httputil.DumpResponse(resp, true)
	if err == nil {
		os.WriteFile(f, b, 0o644)
	}
	return resp, err
}

// probeWindow renders 120ms after RenderSoon, as the window of the app does.
type probeWindow struct {
	*fakeWindow
	b   *Browser
	due bool
}

func (w *probeWindow) RenderSoon() {
	if w.due {
		return
	}
	w.due = true
	time.AfterFunc(120*time.Millisecond, func() {
		w.Post(func() { w.due = false; w.b.RenderLoaded() })
	})
}

// TestPerfProbe loads WEB4WIN_PERF_URL as the app does and reports when
// the page is shown, how long the tasks of the UI thread take, and how
// long a render takes once it settled. It is skipped without the URL.
//
//	WEB4WIN_PERF_TAPE    a folder to record the responses in, or to play
//	                     them back from when it exists
//	WEB4WIN_PERF_PROF    a file for a CPU profile of the load
//	WEB4WIN_PERF_PROF2   a file for a CPU profile of the renders after it
//	WEB4WIN_PERF_SAMPLE  a file for the stacks of the UI thread, sampled
//	                     every ms, overall and by task
//	WEB4WIN_PERF_WHO     set to print what caused each render
func TestPerfProbe(t *testing.T) {
	u := os.Getenv("WEB4WIN_PERF_URL")
	if u == "" {
		t.Skip("no WEB4WIN_PERF_URL")
	}
	if p := os.Getenv("WEB4WIN_PERF_PROF"); p != "" {
		f, _ := os.Create(p)
		pprof.StartCPUProfile(f)
		defer func() { pprof.StopCPUProfile(); f.Close() }()
	}
	w := &probeWindow{fakeWindow: &fakeWindow{queue: make(chan func(), 100000), pick: -1}}
	v := &timedView{}
	v.W, v.H = 1280, 900
	a := &fakeAddress{}
	fc := fetch.New()
	if d := os.Getenv("WEB4WIN_PERF_TAPE"); d != "" {
		_, err := os.Stat(d)
		replay := err == nil
		os.MkdirAll(d, 0o755)
		fc.WrapTransport(func(rt http.RoundTripper) http.RoundTripper { return tape{rt, d, replay} })
	}
	b := New(w, v, a, &fakeList{}, browser.OpenHistory(""), fc)
	w.b = b
	v.start = time.Now()
	b.NewTab(u, 0, true)
	limit := time.After(60 * time.Second)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if os.Getenv("WEB4WIN_PERF_SAMPLE") != "" {
		stop := sampleSelf(t)
		defer stop()
	}
	var busy, cpu time.Duration
	for b.cur.loading {
		select {
		case g := <-w.queue:
			t0, c0 := time.Now(), threadCPU()
			curTask.Store(int64(t0.Sub(v.start)))
			pprof.Do(context.Background(), pprof.Labels("thread", "ui"), func(context.Context) { g() })
			busy += time.Since(t0)
			cpu += threadCPU() - c0
			if d := time.Since(t0); d > 15*time.Millisecond {
				t.Logf("task at %v took %v, cpu %v", t0.Sub(v.start), d, threadCPU()-c0)
			}
		case <-limit:
			t.Fatal("timeout")
		}
	}
	loaded := time.Since(v.start)
	// Let scripts and late resources settle for a while.
	settle := time.After(3 * time.Second)
loop:
	for {
		select {
		case g := <-w.queue:
			t0, c0 := time.Now(), threadCPU()
			curTask.Store(int64(t0.Sub(v.start)))
			pprof.Do(context.Background(), pprof.Labels("thread", "ui"), func(context.Context) { g() })
			busy += time.Since(t0)
			cpu += threadCPU() - c0
			if d := time.Since(t0); d > 15*time.Millisecond {
				t.Logf("task at %v took %v, cpu %v", t0.Sub(v.start), d, threadCPU()-c0)
			}
		case <-settle:
			break loop
		}
	}
	t.Logf("%s: loaded after %v, UI thread busy %v (cpu %v), shown at %v", u, loaded, busy, cpu, v.shows)
	if p := os.Getenv("WEB4WIN_PERF_PROF2"); p != "" {
		f, _ := os.Create(p)
		pprof.StartCPUProfile(f)
		defer func() { pprof.StopCPUProfile(); f.Close() }()
	}
	for i := 0; i < 4; i++ {
		t0 := time.Now()
		b.Render(true)
		t.Logf("re-render %v", time.Since(t0))
	}
}

var curTask atomic.Int64

func threadCPU() time.Duration {
	var ru syscall.Rusage
	syscall.Getrusage(1 /* RUSAGE_THREAD */, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// sampleSelf samples the stack of the calling goroutine every ms, deep or
// not, and reports how often each function was on it.
func sampleSelf(t *testing.T) func() {
	buf := make([]byte, 1<<16)
	n := runtime.Stack(buf, false)
	id := strings.Fields(string(buf[:n]))[1]
	head := "goroutine " + id + " ["
	counts := map[string]int{}
	total := 0
	perTask := map[int64]map[string]int{}
	perTotal := map[int64]int{}
	done := make(chan bool)
	go func() {
		big := make([]byte, 64<<20)
		tk := time.NewTicker(time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-done:
				done <- true
				return
			case <-tk.C:
			}
			n := runtime.Stack(big, true)
			all := string(big[:n])
			i := strings.Index(all, head)
			if i < 0 {
				continue
			}
			g := all[i:]
			if j := strings.Index(g, "\n\n"); j >= 0 {
				g = g[:j]
			}
			if strings.Contains(g[:strings.Index(g, "\n")], "select") || strings.Contains(g[:strings.Index(g, "\n")], "chan receive") {
				continue
			}
			total++
			tid := curTask.Load()
			if perTask[tid] == nil {
				perTask[tid] = map[string]int{}
			}
			perTotal[tid]++
			seen := map[string]bool{}
			for _, l := range strings.Split(g, "\n")[1:] {
				if l == "" || l[0] == '\t' {
					continue
				}
				f := l
				if k := strings.LastIndex(f, "("); k > 0 {
					f = f[:k]
				}
				if !seen[f] {
					seen[f] = true
					counts[f]++
					perTask[tid][f]++
				}
			}
		}
	}()
	return func() {
		done <- true
		<-done
		type kv struct {
			k string
			v int
		}
		var l []kv
		for k, v := range counts {
			l = append(l, kv{k, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		var b strings.Builder
		fmt.Fprintf(&b, "%d samples\n", total)
		for _, e := range l {
			if e.v*200 < total {
				break
			}
			fmt.Fprintf(&b, "%5d %5.1f%% %s\n", e.v, 100*float64(e.v)/float64(total), e.k)
		}
		var ids []int64
		for id := range perTask {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			if perTotal[id] < 15 {
				continue
			}
			fmt.Fprintf(&b, "\n== task starting %v: %d samples\n", time.Duration(id).Round(time.Millisecond), perTotal[id])
			var l []kv
			for k, v := range perTask[id] {
				if strings.Contains(k, "web4win/internal/") || strings.Contains(k, "esbuild") || strings.Contains(k, "goja.Compile") || strings.Contains(k, "goja/parser.ParseFile") || strings.Contains(k, "goja.(*Runtime).RunProgram") {
					l = append(l, kv{k, v})
				}
			}
			sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
			for _, e := range l {
				if e.v*20 < perTotal[id] {
					break
				}
				fmt.Fprintf(&b, "%5d %5.1f%% %s\n", e.v, 100*float64(e.v)/float64(perTotal[id]), e.k)
			}
		}
		os.WriteFile(os.Getenv("WEB4WIN_PERF_SAMPLE"), []byte(b.String()), 0o644)
	}
}
