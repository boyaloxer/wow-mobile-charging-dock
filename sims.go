// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// The Sims app's half of the dock: keeps WoWSims up to date, simulates what the phone asks for, and hands the phone WoWSims' lists. It does nothing at all,
// online or not, until the Sims addon is in the AddOns folder.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	simsApp, simsData, simsNew = "WoWMobile_Sims", "WoWMobile_SimsData", "WoWMobile_SimsNew" // the last one with a number: each can be loaded only once without a /reload
	simsSlots                  = 4
	simsEvery                  = 6 * time.Hour
)

type simsKept struct {
	Tag     string // the version in use
	Bad     string // one that didn't pass its test: not tried again
	Checked int64
	Done    string // the last thing asked for that was answered
	Lists   string // for which version, and dock, the lists were written
}
type sims struct {
	sync.Mutex
	a        *app
	net      *simsNet
	srv      *simsServer
	base     string
	s        simsKept
	v        *simsVersion
	wake     chan struct{}
	saved    int64 // when the game last wrote
	doing    string
	why      string // what is wrong with getting it
	badDisk  string
	next     time.Time
	fails    int
	last     obj // the last result, for the page
	lastAt   int64
	done, of int
	looked   time.Time
	try      func(*simsVersion) error // (the tests have their own)
}

func newSims(a *app) *sims {
	s := &sims{a: a, net: newSimsNet(), srv: &simsServer{}, base: filepath.Join(a.dir, "wowsims"), wake: make(chan struct{}, 1)}
	s.try = s.proof
	if b, err := os.ReadFile(filepath.Join(a.dir, "sims.json")); err == nil {
		json.Unmarshal(b, &s.s)
	}
	return s
}
func (s *sims) say(kind, f string, v ...any) { s.a.j.add("sims", kind, f, v...) }
func (s *sims) keep() {
	b, _ := json.MarshalIndent(s.s, "", "  ")
	if err := writeFile(filepath.Join(s.a.dir, "sims.json"), b); err != nil {
		s.say("bad", "Couldn't save on your computer: %v.", err)
	}
}
func (s *sims) tell(f string, v ...any) {
	s.Lock()
	s.doing = fmt.Sprintf(f, v...)
	s.Unlock()
}
func (s *sims) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// ---- which version
func (s *sims) open() error { // the one that was in use, if it is still there
	if s.v != nil || s.s.Tag == "" {
		return nil
	}
	v, err := openSims(s.base, s.s.Tag)
	if err != nil {
		s.say("warn", "WoWSims %s can't be used any more: %s. Getting it again.", s.s.Tag, err)
		s.s.Tag, s.s.Checked = "", 0
		return err
	}
	s.Lock()
	s.v = v
	s.Unlock()
	return nil
}

// a new version has to do a sim first: WoWSims' own best rogue, with its own rotation
func (s *sims) proof(v *simsVersion) error {
	d := v.rogue.defaults
	gear := list{}
	for _, g := range d["gear"].(list) {
		gear = append(gear, obj{"id": num(g, "id"), "enchant": num(g, "enchant"), "suffix": num(g, "randomSuffix")})
	}
	req, left, err := v.job(obj{"class": "ROGUE", "race": "Human", "talents": d["talents"], "gear": gear, "rotation": d["rotation"], "consumables": d["consumables"], "raidBuffs": d["raidBuffs"], "individualBuffs": d["individualBuffs"], "debuffs": d["debuffs"], "fights": 500.0}, 1)
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("it doesn't know its own %s", strings.Join(left, ", "))
	}
	res, stats, err := s.srv.sim(v, req, nil)
	if err != nil {
		return err
	}
	out, err := v.result(res, stats, req)
	if err != nil {
		return err
	}
	if n := num(out, "dps"); n < 200 || n > 20000 || len(arr(out, "damage")) < 5 || len(arr(out, "one", "rows")) < 3 {
		return fmt.Errorf("its test sim came to %.0f DPS, which can't be right", n)
	}
	return nil
}

func (s *sims) update() error {
	s.tell("Looking for a new version of WoWSims")
	tag, err := s.net.newest()
	if err != nil {
		return err
	}
	if s.v != nil && (tag == s.s.Tag || tag == s.s.Bad) {
		s.s.Checked = now()
		s.keep()
		return nil
	}
	name := strings.TrimPrefix(tag, "v")
	began := time.Now()
	if err := os.MkdirAll(s.base, 0o755); err != nil {
		return errors.New("the dock may not write in its own folder")
	}
	if _, e := openSims(s.base, tag); e != nil {
		if err := s.net.fetch(s.base, tag, func(t string) { s.tell("%s (WoWSims %s)", t, name) }); err != nil {
			return err
		}
	}
	s.tell("Testing WoWSims %s", name)
	v, err := openSims(s.base, tag)
	if err == nil {
		err = s.try(v)
	}
	if err != nil {
		if s.v != nil { // the one that works stays
			s.srv.Lock()
			s.srv.stop()
			s.srv.Unlock()
			os.RemoveAll(filepath.Join(s.base, tag))
			s.s.Bad, s.s.Checked = tag, now()
			s.keep()
			s.say("warn", "WoWSims %s didn't pass its test (%s). Staying with %s.", name, err, strings.TrimPrefix(s.s.Tag, "v"))
			return nil
		}
		os.RemoveAll(filepath.Join(s.base, tag))
		return fmt.Errorf("WoWSims %s can't be used: %w", name, err)
	}
	old := s.s.Tag
	s.Lock()
	s.v = v
	s.Unlock()
	s.s.Tag, s.s.Bad, s.s.Checked = tag, "", now()
	s.keep()
	if old == "" {
		s.say("ok", "WoWSims %s is ready, in %s.", name, took(time.Since(began)))
	} else {
		s.say("ok", "Updated WoWSims from %s to %s.", strings.TrimPrefix(old, "v"), name)
	}
	dirs, _ := os.ReadDir(s.base) // the older ones
	for _, d := range dirs {
		if d.Name() != tag {
			os.RemoveAll(filepath.Join(s.base, d.Name()))
		}
	}
	return nil
}

// ---- what the game reads
func (s *sims) put(addons, name, title, about string, v obj) error {
	if st, err := os.Stat(addons); err != nil || !st.IsDir() || !strings.EqualFold(filepath.Base(addons), "AddOns") {
		return fmt.Errorf("there is no AddOns folder at %s", addons)
	}
	dir := filepath.Join(addons, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	toc := "## Interface: 16001\n## Title: WoW Mobile: " + title + "\n## Notes: " + about + "\n## X-Website: https://github.com/" + simsRepo + "\n## Version: " + version + "\n## IconTexture: Interface\\AddOns\\" + simsApp + "\\icon\n## Group: WoWMobile\n## LoadOnDemand: 1\n\nData.lua\n"
	if old, _ := os.ReadFile(filepath.Join(dir, name+".toc")); string(old) != toc {
		if err := writeFile(filepath.Join(dir, name+".toc"), []byte(toc)); err != nil {
			return err
		}
	}
	b := &strings.Builder{}
	b.WriteString("-- Written by the Charging Dock. Items, presets and simulations by WoWSims (github.com/" + simsRepo + "), MIT License.\n" + strings.TrimRight(name, "0123456789") + " = ")
	luaValue(b, v)
	b.WriteString("\n")
	return writeFile(filepath.Join(dir, "Data.lua"), []byte(b.String()))
}
func (s *sims) wrote(err error) bool {
	why := ""
	if err != nil {
		why = err.Error()
	}
	s.Lock()
	was := s.badDisk
	s.badDisk = why
	s.Unlock()
	if why != "" && why != was {
		s.say("bad", "Couldn't write for the game: %s.", why)
	}
	return err == nil
}
func (s *sims) lists(addons string) {
	want := s.s.Tag + " by " + version
	if st, err := os.Stat(filepath.Join(addons, simsData, "Data.lua")); err == nil && st.Size() > 10000 && s.s.Lists == want { // (a small one came with the addon)
		return
	}
	if s.wrote(s.put(addons, simsData, "Sims data", "WoWSims' items and presets, written by the Charging Dock (WoW Mobile Companion App).", s.v.lists())) {
		s.s.Lists = want
		s.keep()
		s.say("ok", "Wrote WoWSims' items and presets for the phone.")
	}
}
func (s *sims) answer(addons string, v obj) bool { // into every one of them: the phone takes the next that it hasn't loaded
	v["v"], v["at"] = 1.0, float64(now())
	if s.v != nil {
		v["version"] = strings.TrimPrefix(s.s.Tag, "v")
	}
	ok := true
	for i := 1; i <= simsSlots; i++ {
		ok = s.wrote(s.put(addons, fmt.Sprint(simsNew, i), fmt.Sprintf("Sims results %d", i), "The last simulation, written by the Charging Dock (WoW Mobile Companion App).", v)) && ok
	}
	return ok
}

// ---- what the phone asks for
type simsWish struct {
	id    string
	setup obj
}

// Lua has one kind of table for lists and for the rest. What only has 1, 2, 3... is a list, and an empty place in it is nothing
func withLists(v any) any {
	o, ok := v.(obj)
	if !ok {
		return v
	}
	most, isList := 0, len(o) > 0
	for k, x := range o {
		o[k] = withLists(x)
		n, err := strconv.Atoi(k)
		isList = isList && err == nil && n > 0 && n <= 1000
		most = max(most, n)
	}
	if !isList {
		return o
	}
	l := make(list, most)
	for k, x := range o {
		n, _ := strconv.Atoi(k)
		l[n-1] = x
	}
	return l
}

func (s *sims) listen(addons string) *simsWish {
	var last int64
	var text string
	for _, f := range phoneData(addons) {
		if st, err := os.Stat(f); err == nil && st.ModTime().UnixNano() > last {
			last, text = st.ModTime().UnixNano(), f
		}
	}
	if text == "" || last == s.saved {
		return nil
	}
	b, err := os.ReadFile(text)
	if err != nil {
		return nil
	}
	root := readLua(string(b), "WoWMobileDB")
	if root == nil { // still being written
		return nil
	}
	s.saved = last
	ask, _ := dig(root, "apps", "sims", "ask").(obj)
	setup, _ := withLists(ask["setup"]).(obj)
	id := fmt.Sprint(or(ask["id"], ""))
	if f, ok := ask["id"].(float64); ok {
		id = whole(f)
	}
	if setup == nil || id == "" || id == s.s.Done {
		return nil
	}
	return &simsWish{id, setup}
}

func (s *sims) grant(addons string, w *simsWish) {
	began := time.Now()
	s.tell("Simulating")
	defer s.tell("")
	fail := func(err error) {
		s.say("bad", "The simulation didn't work: %s.", strings.TrimSuffix(err.Error(), "."))
		if s.answer(addons, obj{"id": w.id, "state": "failed", "why": sentence(err.Error())}) {
			s.s.Done = w.id
			s.keep()
		}
	}
	if s.v == nil {
		why := s.why
		if why == "" {
			why = "WoWSims isn't downloaded yet"
		}
		fail(errors.New(why))
		return
	}
	req, left, err := s.v.job(w.setup, rand.Int63n(1<<31))
	if err != nil {
		fail(err)
		return
	}
	s.answer(addons, obj{"id": w.id, "state": "working"}) // so the phone knows that somebody is there
	res, stats, err := s.srv.sim(s.v, req, func(done, of int) {
		s.Lock()
		s.done, s.of = done, of
		s.Unlock()
	})
	s.Lock()
	s.done, s.of = 0, 0
	s.Unlock()
	if err != nil {
		fail(err)
		return
	}
	out, err := s.v.result(res, stats, req)
	if err != nil {
		fail(err)
		return
	}
	out["id"], out["state"], out["took"] = w.id, "done", r1(time.Since(began).Seconds())
	if len(left) > 0 {
		l := list{}
		for _, x := range left {
			l = append(l, x)
		}
		out["left"] = l
		s.say("warn", "WoWSims doesn't know: %s. Simulated without.", strings.Join(left, ", "))
	}
	if s.answer(addons, out) {
		s.s.Done = w.id
		s.keep()
		s.Lock()
		s.last, s.lastAt = obj{"dps": out["dps"], "fights": out["fights"]}, now()
		s.Unlock()
		s.say("ok", "%.0f DPS over %.0f fights, in %s.", num(out, "dps"), num(out, "fights"), took(time.Since(began)))
	}
}

func (s *sims) installed(addons string) bool {
	_, err := os.Stat(filepath.Join(addons, simsApp, simsApp+".toc"))
	return err == nil
}

// one round. How long to wait for the next
func (s *sims) step() time.Duration {
	s.a.Lock()
	addons, off, paused := s.a.set.AddOns, s.a.set.SimsOff, s.a.set.Paused
	s.a.Unlock()
	s.srv.rest()
	if off || !s.installed(addons) {
		s.srv.Lock()
		s.srv.stop()
		s.srv.Unlock()
		return 5 * time.Second
	}
	s.open()
	due := s.s.Tag == "" || time.Since(time.Unix(s.s.Checked, 0)) > simsEvery
	if w := s.listen(addons); w != nil { // the player waits for this, a new version can wait
		if s.v == nil && due && !paused {
			s.answer(addons, obj{"id": w.id, "state": "working"})
			s.get()
		}
		s.grant(addons, w)
		return 0
	}
	if due && !paused && time.Now().After(s.next) {
		s.get()
	}
	if s.v != nil {
		s.lists(addons)
	}
	return 500 * time.Millisecond
}
func (s *sims) get() {
	err := s.update()
	s.Lock()
	defer s.Unlock()
	s.doing, s.why = "", ""
	if err != nil {
		s.fails++
		s.why = err.Error()
		wait := min(6*time.Hour, time.Duration(5<<min(s.fails, 7))*time.Minute)
		s.next = time.Now().Add(wait)
		s.say("bad", "%s. Trying again at %s.", sentence(err.Error()), clock(s.next))
		return
	}
	s.fails, s.next = 0, time.Time{}
}
func (s *sims) run() {
	for {
		wait := s.step()
		if wait == 0 {
			continue
		}
		select {
		case <-s.wake:
		case <-time.After(wait):
		}
	}
}

type simsView struct {
	Off, Addon, Busy      bool
	Version, Doing, Why   string
	WriteErr              string
	Checked, Next, LastAt int64
	DPS                   float64
	Done, Of              int
	Log                   []note
}

func (s *sims) view(addons string, off bool) simsView {
	s.Lock()
	defer s.Unlock()
	v := simsView{Off: off, Addon: s.installed(addons), Busy: s.doing != "", Doing: s.doing, Why: s.why, WriteErr: s.badDisk, Checked: s.s.Checked, LastAt: s.lastAt, DPS: num(s.last, "dps"), Done: s.done, Of: s.of, Log: s.a.j.of("sims")}
	if s.v != nil {
		v.Version = strings.TrimPrefix(s.v.tag, "v")
	}
	v.Next = s.next.Unix()
	return v
}
