// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// WoWSims itself: gets the newest release of their simulator from GitHub, keeps it running while it is needed, and asks it. Nothing of WoWSims is in
// the dock: it is their program, as they publish it, checked against their own list of checksums. It only listens on this computer.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const simsRepo = "wowsims/forever"

type simsNet struct {
	web, raw string // github.com and where it has single files (the tests have their own)
	client   *http.Client
}

func newSimsNet() *simsNet {
	n := &simsNet{web: "https://github.com/" + simsRepo, raw: "https://raw.githubusercontent.com/" + simsRepo}
	n.client = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		h := r.URL.Hostname()
		if len(via) > 5 || !(r.URL.Scheme == "https" && (h == "github.com" || strings.HasSuffix(h, ".githubusercontent.com")) || strings.HasPrefix(r.URL.String(), n.web)) {
			return errors.New("the download led somewhere else")
		}
		return nil
	}}
	return n
}
func (n *simsNet) get(at string, most int64) ([]byte, error) {
	req, err := http.NewRequest("GET", at, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	res, err := n.client.Do(req)
	if err != nil {
		return nil, errors.New("no connection to GitHub")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub answered %d for %s", res.StatusCode, path.Base(at))
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err != nil {
		return nil, errors.New("the connection broke off")
	}
	if int64(len(b)) > most {
		return nil, errors.New("the download is far too large")
	}
	return b, nil
}

var simsTag = regexp.MustCompile(`/releases/download/(v\d+\.\d+\.\d+)/`)

// the newest release: GitHub leads from "latest" to it
func (n *simsNet) newest() (string, error) {
	c := *n.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequest("GET", n.web+"/releases/latest/download/checksums.txt", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", agent)
	res, err := c.Do(req)
	if err != nil {
		return "", errors.New("no connection to GitHub")
	}
	res.Body.Close()
	if m := simsTag.FindStringSubmatch(res.Header.Get("Location")); m != nil {
		return m[1], nil
	}
	return "", fmt.Errorf("GitHub didn't say which version of WoWSims is the newest (%d)", res.StatusCode)
}

// one version of WoWSims, in a folder of its own: the program, its language and its lists
type simsVersion struct {
	tag, dir string
	pb       *pbSchema
	db       *simsDB
	rogue    *simsSpec
}

func simsProgram() string {
	if runtime.GOOS == "windows" {
		return "wowsimforever.exe"
	}
	return "wowsimforever"
}

var protoImport = regexp.MustCompile(`(?m)^import\s+"([\w./]+)"`)
var tsImport = regexp.MustCompile(`(?m)^import (\w+) from '\./([\w./-]+\.json)'`)

const rogueAt = "ui/specs/rogue/dps/"

// gets a version. Only a complete one gets its name, so what broke off is never used
func (n *simsNet) fetch(base, tag string, tell func(string)) error {
	tell("Getting the simulator")
	sums, err := n.get(n.web+"/releases/download/"+tag+"/checksums.txt", 1<<20)
	if err != nil {
		return err
	}
	pack := fmt.Sprintf("wowsimforever_%s_%s.zip", runtime.GOOS, runtime.GOARCH)
	b, err := n.get(n.web+"/releases/download/"+tag+"/"+pack, 200<<20)
	if err != nil {
		return err
	}
	right, sum := false, sha256.Sum256(b)
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == pack {
			right = strings.EqualFold(f[0], hex.EncodeToString(sum[:]))
		}
	}
	if !right {
		return errors.New("the download isn't what it should be, so it wasn't used")
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return errors.New("the download can't be opened")
	}
	tmp := filepath.Join(base, "new")
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	done := false
	for _, f := range z.File {
		if f.Name != simsProgram() || f.UncompressedSize64 > 400<<20 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.OpenFile(filepath.Join(tmp, f.Name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err == nil {
			_, err = io.Copy(w, io.LimitReader(r, 400<<20))
			if e := w.Close(); err == nil {
				err = e
			}
		}
		r.Close()
		if err != nil {
			return errors.New("the simulator couldn't be saved")
		}
		done = true
	}
	if !done {
		return errors.New("there is no program in the download")
	}
	tell("Getting its items")
	keep := func(file string, most int64) ([]byte, error) {
		b, err := n.get(n.raw+"/"+tag+"/"+file, most)
		if err != nil {
			return nil, err
		}
		at := filepath.Join(tmp, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return nil, err
		}
		return b, os.WriteFile(at, b, 0o644)
	}
	seen := map[string]bool{}
	for todo := []string{"api.proto"}; len(todo) > 0; todo = todo[1:] {
		if seen[todo[0]] || strings.Contains(todo[0], "/") {
			continue
		}
		seen[todo[0]] = true
		b, err := keep("proto/"+todo[0], 4<<20)
		if err != nil {
			return err
		}
		for _, m := range protoImport.FindAllStringSubmatch(string(b), -1) {
			todo = append(todo, m[1])
		}
	}
	for _, f := range []string{"assets/database/db.json", "ui/sim/talents/trees/rogue.json", "ui/sim/constants/other.ts", "ui/features/settings/model/consumables_auto_gen.ts", rogueAt + "apls/default.apl.json", rogueAt + "spec.ts"} {
		if _, err := keep(f, 60<<20); err != nil {
			return err
		}
	}
	if b, err = keep(rogueAt+"presets.ts", 4<<20); err != nil {
		return err
	}
	for _, m := range tsImport.FindAllStringSubmatch(noComments(string(b)), -1) {
		if strings.Contains(m[2], "..") {
			continue
		}
		if _, err := keep(rogueAt+m[2], 4<<20); err != nil {
			return err
		}
	}
	to := filepath.Join(base, tag)
	os.RemoveAll(to)
	return os.Rename(tmp, to)
}

func openSims(base, tag string) (*simsVersion, error) {
	v := &simsVersion{tag: tag, dir: filepath.Join(base, tag)}
	if _, err := os.Stat(filepath.Join(v.dir, simsProgram())); err != nil {
		return nil, errors.New("the simulator isn't there")
	}
	files, _ := filepath.Glob(filepath.Join(v.dir, "proto", "*.proto"))
	var texts []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		texts = append(texts, string(b))
	}
	var err error
	if v.pb, err = readProto(texts); err != nil {
		return nil, err
	}
	for _, m := range []string{"RaidSimRequest", "RaidSimResult", "ComputeStatsRequest", "ComputeStatsResult", "ProgressMetrics", "AsyncAPIResult"} {
		if v.pb.messages[m] == nil {
			return nil, fmt.Errorf("the simulator has no %s any more", m)
		}
	}
	if v.db, err = readSimsDB(filepath.Join(v.dir, "assets", "database", "db.json")); err != nil {
		return nil, err
	}
	if v.rogue, err = readRogue(v); err != nil {
		return nil, err
	}
	return v, nil
}

// ---- the running program
type simsServer struct {
	sync.Mutex
	v    *simsVersion
	cmd  *exec.Cmd
	url  string
	used time.Time
	gone chan struct{}
}

var local = &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Minute} // (never through a proxy)

func (s *simsServer) start(v *simsVersion) error {
	s.used = time.Now()
	if s.cmd != nil && s.v == v {
		select {
		case <-s.gone:
		default:
			return nil
		}
	}
	s.stop()
	l, err := net.Listen("tcp", "127.0.0.1:0") // a free port
	if err != nil {
		return err
	}
	at := l.Addr().String()
	l.Close()
	c := exec.Command(filepath.Join(v.dir, simsProgram()), "-launch=false", "-nvc", "-host="+at)
	c.Dir = v.dir
	c.Env = append(os.Environ(), "DO_NOT_TRACK=1") // (it would report its errors to WoWSims)
	quiet(c)
	in, err := c.StdinPipe() // it waits for commands there
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return errors.New("the simulator couldn't be started")
	}
	tie(c)
	gone := make(chan struct{})
	go func() { c.Wait(); in.Close(); close(gone) }()
	s.v, s.cmd, s.url, s.gone = v, c, "http://"+at, gone
	for i := 0; i < 150; i++ {
		select {
		case <-gone:
			s.cmd = nil
			return errors.New("the simulator closed again right after its start")
		case <-time.After(100 * time.Millisecond):
		}
		if res, err := local.Get(s.url + "/version"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
	}
	s.stop()
	return errors.New("the simulator didn't start")
}
func (s *simsServer) stop() {
	if s.cmd != nil && s.cmd.Process != nil {
		s.cmd.Process.Kill()
		<-s.gone
	}
	s.cmd, s.v = nil, nil
}
func (s *simsServer) kill() { // the dock closes, whatever it is doing
	if c := s.cmd; c != nil && c.Process != nil {
		c.Process.Kill()
	}
}
func (s *simsServer) rest() { // nobody asked for a while
	s.Lock()
	defer s.Unlock()
	if s.cmd != nil && time.Since(s.used) > 10*time.Minute {
		s.stop()
	}
}

func (s *simsServer) ask(path, in, out string, v obj) (obj, error) {
	b, err := s.v.pb.encode(in, v)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", s.url+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/x-protobuf")
	res, err := local.Do(req)
	if err != nil {
		return nil, errors.New("the simulator stopped")
	}
	defer res.Body.Close()
	if b, err = io.ReadAll(io.LimitReader(res.Body, 200<<20)); err != nil {
		return nil, errCut
	}
	if res.StatusCode == 204 {
		return nil, errors.New("the simulator lost the job")
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the simulator answered %d", res.StatusCode)
	}
	return s.v.pb.decode(out, b)
}

// runs a sim on all of the processor's cores, and its stats
func (s *simsServer) sim(v *simsVersion, req obj, tell func(done, of int)) (result, stats obj, err error) {
	s.Lock()
	defer s.Unlock()
	if err = s.start(v); err != nil {
		return
	}
	defer func() { s.used = time.Now() }()
	stats, err = s.ask("/computeStats", "ComputeStatsRequest", "ComputeStatsResult", obj{"raid": req["raid"], "encounter": req["encounter"]})
	if err != nil {
		return
	}
	if e := str(stats, "errorResult"); e != "" {
		return nil, nil, simError(e)
	}
	job, err := s.ask(fmt.Sprintf("/raidSimAsync?requestId=dock-%d", time.Now().UnixNano()), "RaidSimRequest", "AsyncAPIResult", req)
	if err != nil {
		return nil, nil, err
	}
	for began := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		p, err := s.ask("/asyncProgress", "AsyncAPIResult", "ProgressMetrics", job)
		if err != nil {
			return nil, nil, err
		}
		if r, ok := p["finalRaidResult"].(obj); ok {
			if e := str(r, "error", "message"); e != "" {
				return nil, nil, simError(e)
			}
			return r, stats, nil
		}
		if tell != nil {
			tell(int(num(p, "completedIterations")), int(num(p, "totalIterations")))
		}
		if time.Since(began) > 4*time.Minute {
			s.stop()
			return nil, nil, errors.New("the simulator needed too long")
		}
	}
}

// what went wrong, without the program's own trail of calls
func simError(e string) error {
	e, _, _ = strings.Cut(strings.TrimSpace(e), "\n")
	if len(e) > 200 {
		e = e[:200]
	}
	return errors.New("WoWSims said: " + e)
}

func readJSON(file string, to any) error {
	b, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(b, to)
	}
	if err != nil {
		return fmt.Errorf("%s couldn't be read", filepath.Base(file))
	}
	return nil
}
