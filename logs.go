// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// The Logs app's half of the dock: gets from Warcraft Logs what the phone asks for, and keeps the player's own page fresh.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const logsAddon, newAddon = "WoWMobile_LogsData", "WoWMobile_LogsNew"

type kept struct {
	At, Used int64              // when it was read; when somebody last wanted it
	V        obj                `json:",omitempty"`
	L        list               `json:",omitempty"`
	Mod      int64              `json:",omitempty"` // when something was added to it
	X        list               `json:",omitempty"` // of a report: who did how well in its kills. Not for the game: the guild's rankings are made of it
	K        map[string]float64 `json:",omitempty"` // of a character: how many kills of a boss there were when its parses were read
	S        map[string]*score  `json:",omitempty"` // of a guild: how Warcraft Logs scores its members. Not for the game either
	Ab       obj                `json:",omitempty"` // the names and pictures of the abilities in it
}
type score struct { // a member's best on every boss, in any log and not only the guild's: { zone, boss, 1 for healing, spec, parse, amount }
	At int64
	R  list
}
type answered struct {
	At   int64
	None string `json:",omitempty"` // why there is nothing
}
type logsStore struct {
	Zones                                          list
	ZonesAt                                        int64
	Classes                                        map[int]string
	Rankings, Chars, Guilds, Reports, Fights, Logs map[string]*kept
	Done                                           map[string]*answered
	Me                                             string
	Ver                                            int // what was put right in it
}

func (s *logsStore) shelves() map[string]map[string]*kept {
	return map[string]map[string]*kept{"rankings": s.Rankings, "characters": s.Chars, "guilds": s.Guilds, "reports": s.Reports, "fights": s.Fights, "logs": s.Logs}
}

type wish struct {
	kind, key, label, who string
	at                    int64
}
type person struct{ name, region, server string }

type logs struct {
	sync.Mutex
	a       *app
	w       *wcl
	s       *logsStore
	dry     time.Time // until then no scores: this hour's points for them are used up
	plain   bool      // Warcraft Logs doesn't take a role with a question for scores
	file    string    // where the store is kept
	keyFile string
	key     string // "", "new", "ok", "bad"
	why     string
	until   time.Time
	doing   string
	wishes  []wish
	me      person
	saved   int64 // when the game last wrote
	tries   map[string]int
	idle    bool // told that there is nothing left to do
	half    int  // the hour in which half of the points were used
	wrote   time.Time
	dirty   bool
	badDisk string
	wake    chan struct{}
	pause   time.Duration
}

func newLogs(a *app, base string) *logs {
	l := &logs{a: a, w: newWcl(base), file: filepath.Join(a.dir, "logs.json"), keyFile: filepath.Join(a.dir, "warcraftlogs.key"), tries: map[string]int{}, wake: make(chan struct{}, 1), pause: 300 * time.Millisecond}
	s := &logsStore{}
	if b, err := os.ReadFile(l.file); err != nil || json.Unmarshal(b, s) != nil {
		s = &logsStore{}
	}
	for _, m := range []*map[string]*kept{&s.Rankings, &s.Chars, &s.Guilds, &s.Reports, &s.Fights, &s.Logs} {
		if *m == nil {
			*m = map[string]*kept{}
		}
		for k, v := range *m {
			if v == nil {
				delete(*m, k)
			}
		}
	}
	if s.Done == nil {
		s.Done = map[string]*answered{}
	}
	if s.Ver < 1 { // before 0.33 an answer without scores, because the hour's points were used up, was taken for somebody who has none
		s.Ver = 1
		for k, c := range s.Chars {
			if z, _ := c.V["zones"].(obj); len(z) == 0 {
				delete(s.Chars, k)
				delete(s.Done, "character:"+k)
			}
		}
		for k := range s.Done {
			if strings.HasPrefix(k, "parses:") {
				delete(s.Done, k)
			}
		}
		for _, g := range s.Guilds {
			for k, m := range g.S {
				if m == nil || len(m.R) == 0 {
					delete(g.S, k)
				}
			}
		}
		for k, x := range s.Rankings {
			if strings.HasSuffix(k, ":dps") && len(x.L) == 0 {
				delete(s.Rankings, k)
			}
		}
	}
	if s.Ver < 2 { // the parses it has are those of the kills it knows: no need to read them all again
		s.Ver = 2
		for _, c := range s.Chars {
			if b, _ := c.V["bosses"].(obj); c.K == nil && len(b) > 0 {
				c.K = map[string]float64{}
				for k, n := range killsOf(c) {
					if b[k] != nil {
						c.K[k] = n
					}
				}
			}
		}
	}
	l.s = s
	if b, err := os.ReadFile(l.keyFile); err == nil {
		var k struct{ ID, Secret string }
		if b, err = unprotect(b); err == nil && json.Unmarshal(b, &k) == nil && k.ID != "" {
			l.w.id, l.w.secret, l.key = k.ID, k.Secret, "new"
		} else {
			l.why = "The saved key can't be read any more. Add it again."
		}
	}
	return l
}

func (l *logs) say(kind, f string, v ...any) { l.a.j.add("logs", kind, f, v...) }

var clientID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f-]{20,}$`)

// a new key: tried at once, and only kept when it works
func (l *logs) setKey(id, secret string) error {
	id, secret = strings.TrimSpace(id), strings.TrimSpace(secret)
	if id == "" || secret == "" {
		return errors.New("both the client ID and the client secret are needed")
	}
	w := newWcl(l.w.base)
	w.id, w.secret = id, secret
	if _, err := w.ask(`{ worldData { zones { id } } }`, nil); err != nil {
		l.say("bad", "Tried a new key: %s.", err)
		if err == errKey {
			if !clientID.MatchString(id) {
				return errors.New("Warcraft Logs didn't accept this. The client ID is a long code with dashes, not the name, and the old V1 key doesn't work here")
			}
			return errors.New("Warcraft Logs didn't accept this key. Check that both parts are copied completely")
		}
		return err
	}
	plain, _ := json.Marshal(map[string]string{"ID": id, "Secret": secret})
	b, err := protect(plain)
	if err == nil {
		var back []byte
		if back, err = unprotect(b); err == nil && string(back) != string(plain) {
			err = errors.New("unreadable")
		}
	}
	if err == nil {
		err = os.WriteFile(l.keyFile, b, 0o600)
	}
	if err != nil {
		return errors.New("the key works, but it couldn't be saved on your computer")
	}
	l.Lock()
	l.w, l.key, l.why, l.until = w, "ok", "", time.Time{}
	l.say("ok", "The key works. It is saved on your computer.")
	l.Unlock()
	l.nudge()
	return nil
}
func (l *logs) dropKey() {
	os.Remove(l.keyFile)
	l.Lock()
	l.w, l.key, l.why = newWcl(l.w.base), "", ""
	l.say("info", "The key was removed.")
	l.Unlock()
}
func (l *logs) nudge() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// ---- what the game says: who plays, and what the phone wants
func (l *logs) listen(addons string) {
	var last int64
	var text, account string
	for _, f := range phoneData(addons) {
		if st, err := os.Stat(f); err == nil && st.ModTime().UnixNano() > last {
			last, account = st.ModTime().UnixNano(), filepath.Dir(filepath.Dir(f))
			text = f
		}
	}
	if text == "" || last == l.saved {
		return
	}
	b, err := os.ReadFile(text)
	if err != nil {
		return
	}
	root := readLua(string(b), "WoWMobileDB")
	if root == nil { // still being written
		return
	}
	first := l.saved == 0
	l.saved = last
	var wishes []wish
	asked, _ := dig(root, "apps", "logs", "ask").(obj)
	for _, e := range asked {
		w := wish{low(str(e, "kind")), str(e, "key"), str(e, "label"), str(e, "who"), int64(num(e, "at"))}
		if w.kind != "" && w.key != "" && len(w.key) < 100 {
			wishes = append(wishes, w)
		}
	}
	sort.Slice(wishes, func(i, j int) bool { return wishes[i].at < wishes[j].at })
	l.wishes = wishes
	names := []string{}
	for _, w := range wishes {
		if l.open(w) {
			names = append(names, or(w.label, w.key).(string))
		}
	}
	sv := dig(root, "server")
	me := person{str(sv, "name"), str(sv, "region"), map[string]string{"pvp": "pvp", "normal": "normal", "rp": "roleplay", "rppvp": "roleplay-pvp"}[str(sv, "ruleset")]}
	if !strings.Contains(me.name, " ") { // only the first name: the game's own folders have all of it
		if n := playedLast(account); n != "" {
			me.name = n
		}
	}
	if me.name != "" && me.region != "" && me.server != "" && me != l.me {
		l.me = me
	}
	who := ""
	if l.me.name != "" {
		who = " Playing " + l.me.name + ", " + strings.ToUpper(l.me.region) + " " + map[string]string{"pvp": "PvP", "normal": "Normal", "roleplay": "Roleplay", "roleplay-pvp": "Roleplay PvP"}[l.me.server] + "."
	}
	if first {
		l.say("game", "Found the game's data, last saved at %s.%s", clock(time.Unix(0, last)), who)
	} else {
		l.say("game", "The game saved: a /reload or a logout.%s", who)
	}
	if n := len(names); n > 5 {
		l.say("game", "The phone asks for %s and %s.", strings.Join(names[:5], ", "), many(n-5, "more thing"))
	} else if n > 0 {
		l.say("game", "The phone asks for %s.", strings.Join(names, ", "))
	}
}
func many(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// the character whose files are the newest. The game keeps a folder for each: Account/NAME/91/First-Last
func playedLast(account string) (name string) {
	var last time.Time
	dirs, _ := filepath.Glob(filepath.Join(account, "*", "*"))
	for _, d := range dirs {
		if st, err := os.Stat(d); err != nil || !st.IsDir() || filepath.Base(filepath.Dir(d)) == "SavedVariables" {
			continue
		}
		files, _ := os.ReadDir(d)
		for _, f := range files {
			if i, err := f.Info(); err == nil && !i.IsDir() && i.ModTime().After(last) {
				last, name = i.ModTime(), strings.ReplaceAll(filepath.Base(d), "-", " ")
			}
		}
	}
	return name
}
func (l *logs) open(w wish) bool { d := l.s.Done[w.kind+":"+w.key]; return d == nil || w.at > d.At }
func (l *logs) waiting() (n int) {
	for _, w := range l.wishes {
		if l.open(w) {
			n++
		}
	}
	return n
}

// Scores, parses and rankings have points of their own, far fewer than the rest (250 of an hour's 1000 without a subscription). When those are used up Warcraft Logs
// still answers, and leaves the scores out. That doesn't mean there are none.
var errDry = errors.New("This hour's scores from Warcraft Logs are used up")
var errNoKills = errors.New("Warcraft Logs shows no ranked kills")
var costly = map[string]bool{"character": true, "parses": true, "player": true, "guild": true, "rankings": true}
var ofPoints = regexp.MustCompile(`(?i)\bpoints?\b|rate.?limit|\bquota\b`)

func (l *logs) isDry() bool { return time.Now().Before(l.dry) }
func (l *logs) runDry() {
	l.dry = time.Now().Add(15 * time.Minute)
	if at := l.w.starts(); at.After(time.Now()) {
		l.dry = at.Add(5 * time.Second)
	}
	why := ""
	if m := l.w.missing(); m != "" {
		why = " (" + m + ")"
	}
	l.say("warn", "%s. Going on with them at %s.%s", errDry, clock(l.dry), why)
	l.dirty = true
}

// Are parts of an answer missing that we asked for? errDry when it is for want of points, else what Warcraft Logs said about it.
func (l *logs) lack(parts any, asked []string) error {
	gone, why := 0, l.w.missing()
	for _, k := range asked {
		v := dig(parts, k)
		if e := str(v, "error"); e != "" {
			gone, why = gone+1, e
		} else if v == nil {
			gone++
		}
	}
	if gone == 0 {
		return nil
	}
	if l.w.scoresUsed() >= .9 || ofPoints.MatchString(why) {
		return errDry
	}
	if gone == len(asked) && why != "" {
		return errors.New("Warcraft Logs said: " + why)
	}
	return nil
}

// ---- what to do next
type job struct {
	name string
	do   func() error
	wish *wish
}

func old(k *kept, d time.Duration) bool {
	return k == nil || time.Since(time.Unix(k.At, 0)) > d
}
func (l *logs) next() *job {
	if time.Since(time.Unix(l.s.ZonesAt, 0)) > 24*time.Hour || len(l.s.Zones) == 0 {
		return &job{name: "Getting the raids", do: l.getZones}
	}
	for i := range l.wishes {
		if w := l.wishes[i]; l.open(w) && !(costly[w.kind] && l.isDry()) {
			return &job{name: "Getting " + or(w.label, w.key).(string), do: func() error { return l.grant(w) }, wish: &w}
		}
	}
	if l.isDry() { // (what goes on by itself is made of scores)
		return nil
	}
	used := max(l.w.used(), l.w.scoresUsed()) // (some are left for who asks)
	if l.me.name != "" && used < .8 {
		k := l.s.Chars[l.s.Me]
		if l.s.Me == "" || old(k, time.Hour) || low(str(k.V, "name")) != low(l.me.name) || str(k.V, "region") != l.me.region || slug(str(k.V, "server")) != l.me.server {
			if l.tries["me"+l.me.name] < 3 {
				return &job{name: "Getting the page of " + l.me.name, do: l.getMe}
			}
		} else if g := num(k.V, "gid"); g > 0 && old(l.s.Guilds[id(g)], time.Hour) && l.tries["g"+id(g)] < 3 {
			return &job{name: "Getting the guild " + str(k.V, "g"), do: func() error { l.tries["g"+id(g)]++; return l.getGuild("id: "+id(g), 0) }}
		}
	}
	if used < .8 { // the raiders of a guild: what its page is made of
		if j := l.unranked(); j != nil {
			return j
		}
	}
	if used < .6 {
		if j := l.singles(l.s.Me); j != nil {
			return j
		}
	}
	if used < .5 {
		for k, c := range l.s.Chars { // who was looked at: every parse of theirs
			if k != l.s.Me && time.Since(time.Unix(c.Used, 0)) < 24*time.Hour {
				if j := l.singles(k); j != nil {
					return j
				}
			}
		}
	}
	if used < .5 {
		if j := l.ahead(false); j != nil {
			return j
		}
	}
	if used < .6 {
		zones := append(list{}, l.s.Zones...) // the raid with the most bosses first
		sort.SliceStable(zones, func(i, j int) bool { return len(arr(zones[i], "bosses")) > len(arr(zones[j], "bosses")) })
		for _, z := range zones {
			for _, b := range arr(z, "bosses") {
				boss := id(b.(list)[0].(float64))
				if old(l.s.Rankings[boss+":dps"], 24*time.Hour) && l.tries["r"+boss] < 3 {
					return &job{name: "Getting the rankings of " + b.(list)[1].(string), do: func() error { l.tries["r"+boss]++; return l.getRankings(boss) }}
				}
			}
		}
	}
	if used < .5 {
		if j := l.ahead(true); j != nil {
			return j
		}
		if me := l.s.Chars[l.s.Me]; me != nil { // and with time to spare, who of the guild only raids elsewhere
			k := id(num(me.V, "gid"))
			if names := l.unscored(k, 7*24*time.Hour, false); len(names) > 0 && l.tries["o"+k] < 3 {
				return l.scoring(k, names, "o"+k)
			}
		}
	}
	return nil
}
func (l *logs) scoring(guild string, names []string, try string) *job {
	return &job{name: "Getting the scores of " + str(l.s.Guilds[guild].V, "name"), do: func() error {
		l.tries[try]++
		err := l.scoreMembers(guild, names)
		if err == nil {
			l.tries[try] = 0
		}
		return err
	}}
}

// How much to put into one question for scores: with few points an hour a large one could be cut off in the middle
func (l *logs) atOnce() int {
	if n := l.w.scoreLimit(); n > 0 && n < 1000 {
		return 3
	}
	return 8
}

// A guild's rankings are the best its members did: in its own logs, every one with a kill no other log had read once, and as Warcraft Logs scores them, which counts every log they are in.
func (l *logs) unranked() *job {
	var gs []string
	for k, g := range l.s.Guilds {
		if mine := l.s.Chars[l.s.Me]; mine != nil && id(num(mine.V, "gid")) == k {
			gs = append([]string{k}, gs...)
		} else if time.Since(time.Unix(g.Used, 0)) < 24*time.Hour {
			gs = append(gs, k)
		}
	}
	for _, k := range gs {
		if todo := l.unread(k); len(todo) > 0 {
			return &job{name: "Getting the rankings of " + str(l.s.Guilds[k].V, "name"), do: func() error { return l.rankReports(k, todo) }}
		}
		if names := l.unscored(k, 12*time.Hour, true); len(names) > 0 && l.tries["s"+k] < 3 {
			return l.scoring(k, names, "s"+k)
		}
	}
	return nil
}

// the logs of a guild that have a kill nobody read yet
func (l *logs) unread(guild string) (todo []string) {
	had := map[string][]float64{} // the kills of a boss that are known: people often log the same raid
	for _, ranked := range []bool{true, false} {
		for _, c := range arr(l.s.Guilds[guild].V, "reports") {
			code := c.(string)
			rep := l.s.Reports[code]
			if rep == nil || (len(rep.X) > 0) != ranked || !ranked && l.tries["x"+code] >= 2 {
				continue
			}
			fresh := false
			for _, f := range arr(rep.V, "fights") {
				if dig(f, "kill") != true {
					continue
				}
				b, t, known := id(num(f, "b")), num(f, "t"), false
				for _, x := range had[b] {
					known = known || x-t < 90 && t-x < 90
				}
				if !known {
					had[b], fresh = append(had[b], t), true
				}
			}
			if fresh && !ranked {
				todo = append(todo, code)
			}
		}
	}
	return todo
}

// several logs in one question: somebody may be waiting for them
func (l *logs) rankReports(guild string, codes []string) error {
	codes = codes[:min(len(codes), 6)]
	q := "query { reportData {"
	for i, c := range codes {
		l.tries["x"+c]++
		kills := []string{}
		for _, f := range arr(l.s.Reports[c].V, "fights") {
			if dig(f, "kill") == true {
				kills = append(kills, id(num(f, "id")))
			}
		}
		ids := "[" + strings.Join(kills, ",") + "]"
		q += fmt.Sprintf(" r%d: report(code: %q) { dps: rankings(fightIDs: %s, timeframe: Historical) hps: rankings(fightIDs: %s, timeframe: Historical, playerMetric: hps) }", i, c, ids, ids)
	}
	d, err := l.ask(q+" } }", nil)
	if err != nil {
		return err
	}
	var short error
	for i, c := range codes {
		if rep := l.s.Reports[c]; rep != nil {
			if x := dig(d, "reportData", fmt.Sprint("r", i)); x != nil && l.lack(x, []string{"dps", "hps"}) == errDry {
				l.tries["x"+c]--
				short = errDry
				continue
			}
			if rep.X = parsesIn(dig(d, "reportData", fmt.Sprint("r", i))); len(rep.X) == 0 { // nothing ranked in it (yet): another log of the same raid may have it
				l.tries["x"+c] = 2
			}
		}
	}
	l.rankGuild(guild)
	return short
}

// What the members did in the guild's logs: by name and raid, { damage, healing }. And when each was last in one.
func (l *logs) raidsOf(guild string) (did map[string]map[string][2]bool, last map[string]float64) {
	zone := map[string]string{}
	for _, z := range l.s.Zones {
		for _, b := range arr(z, "bosses") {
			zone[id(b.(list)[0].(float64))] = id(num(z, "id"))
		}
	}
	did, last = map[string]map[string][2]bool{}, map[string]float64{}
	for _, c := range arr(l.s.Guilds[guild].V, "reports") {
		rep := l.s.Reports[c.(string)]
		if rep == nil {
			continue
		}
		for _, e := range rep.X {
			x := e.(list)
			n, z := low(x[3].(string)), zone[id(x[0].(float64))]
			if z == "" {
				continue
			}
			if did[n] == nil {
				did[n] = map[string][2]bool{}
			}
			w := did[n][z]
			w[int(x[2].(float64))] = true
			did[n][z], last[n] = w, max(last[n], num(rep.V, "t"))
		}
	}
	return did, last
}

// How Warcraft Logs scores the members: what its own page of a guild shows. raiders: those in the guild's logs, who has no score yet first; else the
// others. Scores hardly change without a raid, and each has its price: who hasn't raided since the last look waits for days.
func (l *logs) unscored(guild string, than time.Duration, raiders bool) []string {
	g := l.s.Guilds[guild]
	if g == nil {
		return nil
	}
	did, last := l.raidsOf(guild)
	var fresh, again []string
	seen := map[string]bool{}
	for _, m := range arr(g.V, "members") {
		n := m.(list)[0].(string)
		k := low(n)
		if seen[k] || (did[k] != nil) != raiders {
			continue
		}
		seen[k] = true
		s := g.S[k]
		if s == nil {
			fresh = append(fresh, n)
			continue
		}
		wait := than
		if raiders && float64(s.At) > last[k]+2*86400 { // (by then the raid's logs are in, and ranked)
			wait = max(than, 3*24*time.Hour)
		}
		if time.Since(time.Unix(s.At, 0)) >= wait {
			again = append(again, n)
		}
	}
	return append(fresh, again...)
}

func (l *logs) scoreMembers(guild string, names []string) error {
	g := l.s.Guilds[guild]
	names = names[:min(len(names), l.atOnce())]
	did, _ := l.raidsOf(guild)
	asked := make([][]string, len(names))
	server, region := slug(str(g.V, "server")), str(g.V, "region")
	ask := func(roles bool) (any, error) {
		q := "query { characterData {"
		for i, n := range names {
			q += fmt.Sprintf(" c%d: character(name: %s, serverSlug: %s, serverRegion: %s) { name classID level server { name slug region { slug } } guilds { id name }", i, quoted(n), quoted(server), quoted(region))
			asked[i] = nil
			for _, z := range l.s.Zones {
				zone := id(num(z, "id"))
				add := func(as, more string) {
					asked[i] = append(asked[i], as+zone)
					q += " " + as + zone + ": zoneRankings(zoneID: " + zone + more + ")"
				}
				raids := did[low(n)]
				w := raids[zone]
				if !roles || raids == nil { // whatever their spec is ranked by
					if raids == nil || w[0] || w[1] {
						add("a", "")
					}
					continue
				}
				if w[0] {
					add("d", ", metric: dps, role: DPS")
				}
				if w[1] {
					add("h", ", metric: hps, role: Healer")
				}
			}
			q += " }"
		}
		d, err := l.ask(q+" } }", nil)
		return dig(d, "characterData"), err
	}
	d, err := ask(!l.plain)
	var wait *blocked
	if !l.plain && (err != nil && err != errKey && err != errDry && !errors.As(err, &wait) && strings.HasPrefix(err.Error(), "Warcraft Logs said") || err == nil && l.w.scoresUsed() < .9 && refused(d)) {
		l.plain = true
		d, err = ask(false)
	}
	if err != nil {
		return err
	}
	if g = l.s.Guilds[guild]; g == nil { // (gone while the question was on its way)
		return nil
	}
	if g.S == nil {
		g.S = map[string]*score{}
	}
	var short error
	for i, n := range names {
		c := dig(d, fmt.Sprint("c", i))
		if c != nil && l.lack(c, asked[i]) == errDry { // left out: nobody knows yet
			short = errDry
			continue
		}
		g.S[low(n)] = &score{At: now(), R: scoresOf(c, l.s.Zones)}
		l.pageOf(c, asked[i])
	}
	l.rankGuild(guild)
	return short
}

// What the scores of a member say is their page too, for the raids that were asked for. The others are marked as not known yet.
func (l *logs) pageOf(c any, asked []string) {
	m, _ := c.(obj)
	if m == nil || str(m, "server", "name") == "" {
		return
	}
	got := map[string]bool{}
	for _, k := range asked {
		zone := k[1:]
		if k[0] == 'h' && len(arr(m, "z"+zone, "rankings")) > 0 && num(m, "z"+zone, "bestPerformanceAverage") > 0 {
			continue // (their damage is there: what Warcraft Logs shows first)
		}
		if r := dig(m, k); r != nil && str(r, "error") == "" {
			m["z"+zone], got[zone] = r, true
		}
	}
	if len(got) == 0 {
		return
	}
	key, v := characterOf(m, l.s.Zones, l.s.Classes)
	was, miss := l.s.Chars[key], obj{}
	zones := v["zones"].(obj)
	for _, z := range l.s.Zones {
		zone := id(num(z, "id"))
		if got[zone] {
			continue
		}
		if was == nil || dig(was.V, "miss", zone) == true {
			miss[zone] = true
		} else if old := dig(was.V, "zones", zone); old != nil {
			zones[zone] = old
		}
	}
	k := &kept{At: now(), V: v}
	if was != nil {
		k.Used, k.K = was.Used, was.K
		if b, ok := was.V["bosses"].(obj); ok {
			v["bosses"] = b
		}
		v["spec"] = or(v["spec"], was.V["spec"])
	}
	if len(miss) > 0 {
		v["miss"] = miss
	}
	l.s.Chars[key] = k
}
func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

// a guild somebody asked for: with its rankings, or it isn't done
func (l *logs) wholeGuild(g float64) error {
	if err := l.getGuild("id: "+id(g), 1); err != nil {
		return err
	}
	for _, c := range arr(l.s.Guilds[id(g)].V, "reports") { // one without rankings may have them by now
		delete(l.tries, "x"+c.(string))
	}
	defer func() { // and how its members are scored. What an hour's points don't allow follows later
		if l.isDry() {
			return
		}
		for names := l.unscored(id(g), 10*time.Minute, true); len(names) > 0 && max(l.w.used(), l.w.scoresUsed()) < .85; names = l.unscored(id(g), 10*time.Minute, true) {
			if err := l.scoreMembers(id(g), names); err != nil {
				if err == errDry {
					l.runDry()
					return
				}
				l.say("warn", "The scores of %s's members will follow: %s.", str(l.s.Guilds[id(g)].V, "name"), err)
				return
			}
		}
	}()
	for i := 0; i < 8; i++ {
		todo := l.unread(id(g))
		if len(todo) == 0 {
			break
		}
		if err := l.rankReports(id(g), todo); err != nil {
			if err == errDry {
				l.runDry()
				break
			}
			l.say("warn", "The rankings of %s will follow: %s.", str(l.s.Guilds[id(g)].V, "name"), err)
			break
		}
	}
	return nil
}
func (l *logs) rankGuild(guild string) {
	g := l.s.Guilds[guild]
	if g == nil {
		return
	}
	reports := map[string]list{}
	for _, c := range arr(g.V, "reports") {
		if rep := l.s.Reports[c.(string)]; rep != nil && rep.X != nil {
			reports[c.(string)] = rep.X
		}
	}
	g.V["rankings"], g.Mod = guildRanks(reports, arr(g.V, "members"), int(num(g.V, "size")), g.S), now()
}

// Who looks at a player opens their best kills next: they are here before anybody asks
func (l *logs) ahead(me bool) *job {
	var keys []string
	for k, c := range l.s.Chars {
		if (k == l.s.Me) == me && (me || time.Since(time.Unix(c.Used, 0)) < 24*time.Hour) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return l.s.Chars[keys[i]].Used > l.s.Chars[keys[j]].Used })
	for _, k := range keys {
		who := str(l.s.Chars[k].V, "name")
		var best []any
		bosses, _ := dig(l.s.Chars[k].V, "bosses").(obj)
		for _, ps := range bosses {
			var top any
			for _, p := range ps.(list) {
				if top == nil || num(p, "p") > num(top, "p") {
					top = p
				}
			}
			if top != nil {
				best = append(best, top)
			}
		}
		sort.Slice(best, func(i, j int) bool { return num(best[i], "t") > num(best[j], "t") })
		for _, p := range best {
			f := str(p, "code") + ":" + id(num(p, "f"))
			if l.tries[f+who] < 2 && (l.s.Fights[f] == nil || l.unrankedYet(f) || l.s.Logs[f+":"+l.player(f, who)] == nil) {
				return &job{name: "Getting " + who + "'s best kills", do: func() error { l.tries[f+who]++; return l.getFight(f, who, false) }}
			}
		}
	}
	return nil
}

// a kill that was read before Warcraft Logs had ranked it: read again after a while, for some days
func (l *logs) unrankedYet(fight string) bool {
	k := l.s.Fights[fight]
	if k == nil || !old(k, 30*time.Minute) || now()-int64(num(k.V, "t")) > 4*86400 {
		return false
	}
	for _, p := range arr(k.V, "players") { // ("-": as the dock before 0.21 kept it)
		if dig(p, "p") == "-" {
			return true
		}
	}
	return dig(k.V, "soon") == true
}

// ---- getting things
var nothing = errors.New("Nothing public on Warcraft Logs")

func (l *logs) grant(w wish) error {
	part := strings.Split(w.key, ":")
	switch w.kind {
	case "rankings":
		if _, err := strconv.Atoi(part[0]); err != nil {
			return nothing
		}
		return l.getRankings(part[0])
	case "character", "parses": // parses: with the boss behind it
		name, rest, ok := strings.Cut(part[0], "@")
		i := strings.LastIndex(rest, "-")
		if !ok || i < 0 {
			return nothing
		}
		key := low(part[0])
		if c := l.s.Chars[key]; w.kind != "parses" || len(part) < 2 || old(c, 10*time.Minute) {
			var err error
			if key, err = l.getChar(name, slug(rest[:i]), rest[i+1:], true); err != nil {
				return err
			}
		}
		if z, _ := l.s.Chars[key].V["zones"].(obj); len(z) == 0 {
			return errNoKills
		}
		if w.kind == "parses" && len(part) > 1 {
			if _, err := strconv.Atoi(part[1]); err != nil {
				return nothing
			}
			return l.getParses(key, part[1:2])
		}
		return nil
	case "player":
		return l.findPlayer(w.key)
	case "guild":
		if n, err := strconv.Atoi(w.key); err == nil {
			return l.wholeGuild(float64(n))
		}
		return l.findGuild(w.key)
	case "report":
		return l.getReport(w.key)
	case "fight":
		if len(part) != 2 {
			return nothing
		}
		return l.getFight(w.key, w.who, true)
	case "log":
		if len(part) != 3 {
			return nothing
		}
		return l.getLog(part[0]+":"+part[1], part[2], true)
	}
	return nothing
}

func now() int64 { return time.Now().Unix() }

// asks without holding the lock, so the page stays alive. Only the worker calls it.
func (l *logs) ask(q string, vars map[string]any) (map[string]any, error) {
	w := l.w
	l.Unlock()
	d, err := w.ask(q, vars)
	time.Sleep(l.pause)
	l.Lock()
	if err != nil && strings.HasPrefix(err.Error(), "Warcraft Logs said") && (ofPoints.MatchString(err.Error()) || w.scoresUsed() >= .9) {
		err = errDry
	}
	return d, err
}

func (l *logs) getZones() error {
	d, err := l.ask(`{ worldData { zones { id name encounters { id name } } } gameData { classes { id name } } }`, nil)
	if err != nil {
		return err
	}
	z := zonesOf(d)
	if len(z) == 0 {
		return errors.New("Warcraft Logs has no raids to show")
	}
	l.s.Zones, l.s.ZonesAt, l.s.Classes = z, now(), map[int]string{}
	for _, c := range arr(d, "gameData", "classes") {
		l.s.Classes[int(num(c, "id"))] = str(c, "name")
	}
	return nil
}

func (l *logs) getRankings(boss string) error {
	n, _ := strconv.Atoi(boss)
	d, err := l.ask(`query($e: Int) { worldData { encounter(id: $e) { id dps: characterRankings(metric: dps, page: 1) hps: characterRankings(metric: hps, page: 1) speed: fightRankings(metric: speed, page: 1) } } }`, map[string]any{"e": n})
	if err != nil {
		return err
	}
	e := dig(d, "worldData", "encounter")
	if e == nil {
		return nothing
	}
	if err := l.lack(e, []string{"dps", "hps", "speed"}); err != nil {
		return err
	}
	for _, m := range []string{"dps", "hps", "speed"} {
		most := 50
		if m == "dps" {
			most = 100
		}
		l.s.Rankings[boss+":"+m] = &kept{At: now(), L: ranksOf(dig(e, m), m == "speed", most)}
	}
	return nil
}

func (l *logs) getMe() error {
	l.tries["me"+l.me.name]++
	k, err := l.getChar(l.me.name, l.me.server, l.me.region, false)
	if err == nothing {
		l.say("warn", "%s has nothing public on Warcraft Logs yet.", l.me.name)
		l.tries["me"+l.me.name] = 3
	}
	if err == nil {
		l.s.Me, l.tries["me"+l.me.name] = k, 0
	}
	return err
}

func (l *logs) getChar(name, server, region string, wanted bool) (string, error) {
	who := map[string]any{"n": name, "s": server, "r": region}
	q := `query($n: String, $s: String, $r: String) { characterData { character(name: $n, serverSlug: $s, serverRegion: $r) { `
	more := ""
	for _, z := range l.s.Zones {
		more += " z" + id(num(z, "id")) + ": zoneRankings(zoneID: " + id(num(z, "id")) + ")"
	}
	d, err := l.ask(q+`name classID level server { name slug region { slug } } guilds { id name }`+more+` } } }`, who)
	if err != nil {
		return "", err
	}
	c := dig(d, "characterData", "character")
	if c == nil {
		return "", nothing
	}
	asked := []string{}
	for _, z := range l.s.Zones {
		asked = append(asked, "z"+id(num(z, "id")))
	}
	if err := l.lack(c, asked); err != nil {
		return "", err
	}
	key, v := characterOf(c, l.s.Zones, l.s.Classes)
	k := &kept{At: now(), V: v}
	if was := l.s.Chars[key]; was != nil {
		k.Used, k.K = was.Used, was.K
		if b, ok := was.V["bosses"].(obj); ok {
			v["bosses"] = b
		}
	}
	if wanted {
		k.Used = now()
	}
	l.s.Chars[key] = k
	return key, nil
}

// Every parse of somebody on some bosses. Each boss has its price, like a whole raid's scores: they are read after the page is there, and again only after another kill.
func (l *logs) getParses(key string, bosses []string) error {
	c := l.s.Chars[key]
	q, asked := "", []string{}
	for _, b := range bosses {
		q += " b" + b + ": encounterRankings(encounterID: " + b + ")"
		asked = append(asked, "b"+b)
	}
	d, err := l.ask(`query($n: String, $s: String, $r: String) { characterData { character(name: $n, serverSlug: $s, serverRegion: $r) {`+q+` } } }`, map[string]any{"n": c.V["name"], "s": slug(str(c.V, "server")), "r": c.V["region"]})
	if err != nil {
		return err
	}
	if c = l.s.Chars[key]; c == nil { // (gone while the question was on its way)
		return nil
	}
	ch := dig(d, "characterData", "character")
	if c.K == nil {
		c.K = map[string]float64{}
	}
	all, _ := c.V["bosses"].(obj)
	if all == nil {
		all = obj{}
	}
	c.V["bosses"], c.Mod = all, now()
	kills, short := killsOf(c), l.lack(ch, asked)
	for _, b := range bosses {
		e := dig(ch, "b"+b)
		if short != nil && (e == nil || str(e, "error") != "") {
			continue
		}
		c.K[b] = kills[b]
		if p := parsesOf(e); len(p) > 0 {
			all[b] = p
		}
	}
	return short
}
func killsOf(c *kept) map[string]float64 {
	out := map[string]float64{}
	zones, _ := c.V["zones"].(obj)
	for _, z := range zones {
		bosses, _ := dig(z, "bosses").(obj)
		for b, e := range bosses {
			out[b] = num(e, "kills")
		}
	}
	return out
}

// the bosses somebody's parses aren't known of yet, or not since their last kill
func (l *logs) singles(key string) *job {
	c := l.s.Chars[key]
	if c == nil || l.tries["b"+key] >= 12 {
		return nil
	}
	var todo []string
	for b, n := range killsOf(c) {
		if was, ok := c.K[b]; !ok || was != n {
			todo = append(todo, b)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	sort.Strings(todo)
	todo = todo[:min(len(todo), l.atOnce())]
	return &job{name: "Getting the parses of " + str(c.V, "name"), do: func() error { l.tries["b"+key]++; return l.getParses(key, todo) }}
}

var servers = [][2]string{{"pvp", "us"}, {"normal", "us"}, {"roleplay", "us"}, {"roleplay-pvp", "us"}, {"pvp", "eu"}, {"normal", "eu"}, {"roleplay", "eu"}, {"roleplay-pvp", "eu"}}

// a name alone: it may be on any server
func (l *logs) findPlayer(name string) error {
	q := `query($n: String) { characterData {`
	for i, s := range servers {
		q += fmt.Sprintf(" c%d: character(name: $n, serverSlug: %q, serverRegion: %q) { id name }", i, s[0], s[1])
	}
	d, err := l.ask(q+" } }", map[string]any{"n": name})
	if err != nil {
		return err
	}
	found := 0
	for i, s := range servers {
		if dig(d, "characterData", fmt.Sprint("c", i), "name") != nil {
			if _, err := l.getChar(name, s[0], s[1], true); err == nil {
				found++
			} else if err != nothing {
				return err
			}
		}
	}
	if found == 0 {
		return nothing
	}
	return nil
}
func (l *logs) findGuild(name string) error {
	q := `query($n: String) { guildData {`
	for i, s := range servers {
		q += fmt.Sprintf(" g%d: guild(name: $n, serverSlug: %q, serverRegion: %q) { id }", i, s[0], s[1])
	}
	d, err := l.ask(q+" } }", map[string]any{"n": name})
	if err != nil {
		return err
	}
	found := false
	for i := range servers {
		if g := num(d, "guildData", fmt.Sprint("g", i), "id"); g > 0 {
			if err := l.wholeGuild(g); err != nil {
				return err
			}
			found = true
		}
	}
	if !found {
		return nothing
	}
	return nil
}

const reportHead = `code title startTime endTime zone { id name } owner { name } guild { id name } fights(killType: Encounters) { id encounterID name kill startTime endTime fightPercentage size }`

func (l *logs) getGuild(which string, wanted int64) error {
	rank := `worldRank { number color } regionRank { number color } serverRank { number color }`
	more := ""
	for _, z := range l.s.Zones {
		more += " z" + id(num(z, "id")) + ": zoneRanking(zoneId: " + id(num(z, "id")) + ") { progress { " + rank + " } speed { " + rank + " } completeRaidSpeed { " + rank + " } }"
	}
	d, err := l.ask(`{ guildData { guild(`+which+`) { id name faction { name } server { name slug region { slug } } members(limit: 100, page: 1) { total data { name classID guildRank } } m2: members(limit: 100, page: 2) { data { name classID guildRank } } m3: members(limit: 100, page: 3) { data { name classID guildRank } }`+more+` } } }`, nil)
	if err != nil {
		return err
	}
	g := dig(d, "guildData", "guild")
	if g == nil {
		return nothing
	}
	key, v := id(num(g, "id")), guildOf(g, l.s.Zones, l.s.Classes)
	d, err = l.ask(`{ reportData { reports(guildID: `+key+`, limit: 30) { data { `+reportHead+` } } } }`, nil)
	if err != nil {
		return err
	}
	codes := list{}
	for _, r := range arr(d, "reportData", "reports", "data") {
		if c := str(r, "code"); c != "" {
			k := &kept{At: now(), Used: now(), V: reportOf(r)}
			if was := l.s.Reports[c]; was != nil && len(arr(was.V, "fights")) == len(arr(k.V, "fights")) { // (a raid that goes on is read again)
				k.X = was.X
			}
			l.s.Reports[c] = k
			codes = append(codes, c)
		}
	}
	v["reports"] = codes
	k := &kept{At: now(), V: v}
	if was := l.s.Guilds[key]; was != nil {
		k.Used, k.S = was.Used, was.S
	}
	if wanted > 0 {
		k.Used = now()
	}
	l.s.Guilds[key], l.tries["g"+key] = k, 0
	l.rankGuild(key)
	return nil
}

func (l *logs) getReport(code string) error {
	d, err := l.ask(`query($c: String) { reportData { report(code: $c) { `+reportHead+` } } }`, map[string]any{"c": code})
	if err != nil {
		return err
	}
	r := dig(d, "reportData", "report")
	if r == nil {
		return nothing
	}
	k := &kept{At: now(), Used: now(), V: reportOf(r)}
	if was := l.s.Reports[code]; was != nil {
		k.X = was.X
	}
	l.s.Reports[code] = k
	return nil
}

func split(key string) (string, int) {
	c, f, _ := strings.Cut(key, ":")
	n, _ := strconv.Atoi(f)
	return c, n
}
func (l *logs) player(fight, name string) string {
	if f := l.s.Fights[fight]; f != nil {
		for _, p := range arr(f.V, "players") {
			if low(str(p, "name")) == low(name) {
				return id(num(p, "id"))
			}
		}
	}
	return ""
}

// a fight with everybody in it, and what the one it was opened for did
func (l *logs) getFight(key, who string, wanted bool) error {
	code, n := split(key)
	k := l.s.Fights[key]
	if k == nil || wanted || l.unrankedYet(key) {
		d, err := l.ask(`query($c: String, $f: [Int]) { reportData { report(code: $c) { code startTime guild { id name } fights(fightIDs: $f) { id encounterID name kill startTime endTime size } rankings(fightIDs: $f, timeframe: Historical) dmg: table(dataType: DamageDone, fightIDs: $f) heal: table(dataType: Healing, fightIDs: $f) taken: table(dataType: DamageTaken, fightIDs: $f) } } }`, map[string]any{"c": code, "f": []int{n}})
		if err != nil {
			return err
		}
		ab := obj{}
		v := fightOf(dig(d, "reportData", "report"), ab, l.s.Classes)
		if v == nil {
			return nothing
		}
		k = &kept{At: now(), V: v, Ab: ab}
		l.s.Fights[key] = k
	}
	k.Used = now()
	if p := l.player(key, who); who != "" && p != "" {
		return l.getLog(key, p, wanted)
	}
	return nil
}

func (l *logs) getLog(fight, player string, wanted bool) error {
	code, n := split(fight)
	p, err := strconv.Atoi(player)
	if err != nil {
		return nothing
	}
	if l.s.Logs[fight+":"+player] != nil && !wanted {
		return nil
	}
	d, err := l.ask(`query($c: String, $f: [Int], $s: Int) { reportData { report(code: $c) { fights(fightIDs: $f) { id startTime endTime } masterData(translate: true) { actors { id name } abilities { gameID name icon } }
casts: events(dataType: Casts, fightIDs: $f, sourceID: $s, limit: 10000) { data } boss: events(dataType: Casts, fightIDs: $f, hostilityType: Enemies, limit: 10000) { data }
buffs: events(dataType: Buffs, fightIDs: $f, sourceID: $s, limit: 10000) { data } hits: events(dataType: DamageDone, fightIDs: $f, sourceID: $s, limit: 10000) { data }
done: table(dataType: DamageDone, fightIDs: $f, sourceID: $s) on: table(dataType: Buffs, fightIDs: $f, sourceID: $s) off: table(dataType: Debuffs, fightIDs: $f, sourceID: $s) } } }`, map[string]any{"c": code, "f": []int{n}, "s": p})
	if err != nil {
		return err
	}
	ab := obj{}
	v := logOf(dig(d, "reportData", "report"), float64(p), ab)
	if v == nil {
		return nothing
	}
	l.s.Logs[fight+":"+player] = &kept{At: now(), Used: now(), V: v, Ab: ab}
	return nil
}

// ---- one thing after the other
func (l *logs) step() (more bool) {
	l.a.Lock()
	on, addons := l.a.set.LogsOn && !l.a.set.LogsOff && !l.a.set.Paused, l.a.set.AddOns
	l.a.Unlock()
	l.Lock()
	defer l.Unlock()
	l.listen(addons) // (only reads what the game wrote: who plays)
	if !on || l.key == "" || l.key == "bad" {
		return false
	}
	if time.Now().Before(l.until) {
		return false
	}
	if l.w.used() > .97 {
		l.why = "This hour's points for your key are used up"
		l.until = l.w.reset.Add(5 * time.Second)
		l.say("warn", "This hour's limit of your key is used up. Going on at %s.", clock(l.until))
		return false
	}
	if !l.isDry() && l.w.scoresUsed() > .97 {
		l.runDry()
	}
	j := l.next()
	if j == nil {
		if l.dirty {
			l.export(addons)
		}
		if !l.idle && !l.isDry() {
			l.idle = true
			l.say("info", "Everything is up to date. Your own page is looked at every hour, the rankings once a day.")
		}
		return false
	}
	l.idle = false
	if h := time.Now().Hour() + 1; l.w.used() >= .5 && l.half != h {
		l.half = h
		l.say("info", "Half of this hour's limit is used. From here on only what you ask for, and what is out of date.")
	}
	l.doing = j.name
	began, spent, scored := time.Now(), l.w.points(), l.w.scorePoints()
	err := j.do()
	what, cost := strings.TrimPrefix(j.name, "Getting "), l.w.points()-spent
	l.doing, l.dirty = "", true
	var b *blocked
	switch {
	case err == nil:
		l.key, l.why = "ok", ""
		if cost > 0 { // (less than before: a new hour began)
			of := ""
			if n := l.w.scorePoints() - scored; n > 0 {
				of = fmt.Sprintf(", %.0f of them for scores", n)
			}
			l.say("ok", "Got %s (%s, %.0f points%s).", what, took(time.Since(began)), max(1, cost), of)
		} else {
			l.say("ok", "Got %s (%s).", what, took(time.Since(began)))
		}
	case err == errKey:
		l.key, l.why = "bad", err.Error()
		l.say("bad", "Warcraft Logs doesn't accept the key any more.")
		return false
	case errors.As(err, &b):
		l.why, l.until = b.why, time.Now().Add(b.wait)
		l.say("warn", "%s. Trying again at %s.", b.why, clock(l.until))
		return false
	case err == errDry:
		l.key, l.why = "ok", ""
		l.runDry()
	case err == nothing || err == errNoKills:
		if j.wish == nil {
			l.say("warn", "%s: nothing public on Warcraft Logs.", what)
		}
	default:
		l.why, l.until = err.Error(), time.Now().Add(15*time.Second)
		l.say("bad", "Couldn't get %s: %s. Trying again in 15 seconds.", what, strings.TrimSuffix(err.Error(), "."))
	}
	if j.wish != nil {
		k := j.wish.kind + ":" + j.wish.key
		l.tries[k]++
		switch {
		case err == errDry: // it stays on the list
			delete(l.tries, k)
		case err == nil:
			l.s.Done[k] = &answered{At: max(now(), j.wish.at)}
		case err == nothing || err == errNoKills || l.tries[k] >= 3:
			l.s.Done[k] = &answered{At: max(now(), j.wish.at), None: err.Error()}
			l.say("warn", "%s: %s.", what, strings.TrimSuffix(strings.ToLower(err.Error()[:1])+err.Error()[1:], "."))
		}
		if l.s.Done[k] != nil {
			delete(l.tries, k)
		}
		if l.waiting() == 0 { // the player is waiting for these
			l.export(addons)
		}
	}
	if l.dirty && time.Since(l.wrote) > 8*time.Second {
		l.export(addons)
	}
	return true
}
func (l *logs) run() {
	hour := time.Now()
	for {
		more := l.step()
		if time.Since(hour) > time.Hour { // what failed gets another chance
			hour = time.Now()
			l.Lock()
			l.tries = map[string]int{}
			l.Unlock()
		}
		if more {
			continue
		}
		select {
		case <-l.wake:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ---- the files the game reads
func trim(m map[string]*kept, most int, keep string) {
	if len(m) <= most {
		return
	}
	var keys []string
	for k := range m {
		if k != keep {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return max(m[keys[i]].Used, m[keys[i]].At) < max(m[keys[j]].Used, m[keys[j]].At) })
	for _, k := range keys[:len(m)-most] {
		delete(m, k)
	}
}

// all of it, or only what came in since a moment
func (l *logs) lua(name string, since int64) []byte {
	d := obj{"v": 3.0, "at": float64(now()), "zones": l.s.Zones, "me": or(l.s.Me), "abilities": obj{}, "done": obj{}, "times": obj{}}
	if l.isDry() { // the phone tells when more comes
		d["dry"] = float64(l.dry.Unix())
	}
	for shelf, m := range l.s.shelves() {
		o := obj{}
		for k, e := range m {
			if max(e.At, e.Mod) < since {
				continue
			}
			if shelf != "logs" && shelf != "fights" {
				d["times"].(obj)[shelf+":"+k] = float64(e.At) // how old each page is
			}
			if e.L != nil {
				o[k] = e.L
			} else {
				o[k] = e.V
			}
			for a, x := range e.Ab {
				d["abilities"].(obj)[a] = x
			}
		}
		d[shelf] = o
	}
	for k, a := range l.s.Done {
		if a.At >= since {
			d["done"].(obj)[k] = list{float64(a.At), or(a.None, false)}
		}
	}
	var b strings.Builder
	b.WriteString("-- Data by Warcraft Logs, https://forever.warcraftlogs.com\n" + name + " = ")
	luaValue(&b, d)
	b.WriteByte('\n')
	return []byte(b.String())
}
func (l *logs) export(addons string) {
	l.wrote, l.dirty = time.Now(), false
	trim(l.s.Chars, 200, l.s.Me)
	trim(l.s.Guilds, 20, "")
	trim(l.s.Reports, 100, "")
	trim(l.s.Fights, 100, "")
	trim(l.s.Logs, 100, "")
	for k, a := range l.s.Done {
		if now()-a.At > 14*86400 {
			delete(l.s.Done, k)
		}
	}
	if b, err := json.Marshal(l.s); err == nil {
		writeFile(l.file, b)
	}
	all, fresh := l.lua(logsAddon, 0), l.lua(newAddon, l.saved/1e9-5)
	err := writeAddon(addons, logsAddon, "Logs data", "Data by Warcraft Logs (warcraftlogs.com), written by the Charging Dock (WoW Mobile Companion App).", all)
	if err == nil { // what the game can still pick up without a /reload
		err = writeAddon(addons, newAddon, "Logs data, the newest", "What came in since the last /reload. Data by Warcraft Logs.", fresh)
	}
	was := l.badDisk
	l.badDisk = ""
	if err != nil {
		l.badDisk, l.dirty = err.Error(), true
		if was != l.badDisk {
			l.say("bad", "Couldn't write the files for the game: %v.", err)
		}
		return
	}
	l.say("info", "Wrote the files for the game: %s, %s of it new.", size(len(all)), size(len(fresh)))
}
func writeAddon(addons, name, title, about string, data []byte, also ...string) error { // also: other files of it that are read after Data.lua
	if st, err := os.Stat(addons); err != nil || !st.IsDir() || !strings.EqualFold(filepath.Base(addons), "AddOns") {
		return fmt.Errorf("there is no AddOns folder at %s", addons)
	}
	dir := filepath.Join(addons, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	of := "WoWMobile_Logs" // the app it belongs to
	if strings.HasPrefix(name, postsApp) {
		of = postsApp
	}
	toc := "## Interface: 16001\n## Title: WoW Mobile: " + title + "\n## Notes: " + about + "\n## Version: " + version + "\n## IconTexture: Interface\\AddOns\\" + of + "\\icon\n## Group: WoWMobile\n## LoadOnDemand: 1\n\nData.lua\n"
	for _, x := range also {
		toc += x + "\n"
	}
	if old, _ := os.ReadFile(filepath.Join(dir, name+".toc")); string(old) != toc {
		if err := writeFile(filepath.Join(dir, name+".toc"), []byte(toc)); err != nil {
			return err
		}
	}
	return writeFile(filepath.Join(dir, "Data.lua"), data)
}

// ---- for the page. The key itself is never in it.
type logsView struct {
	On, Off, Busy                               bool
	Key, Why, Doing, Me, WriteErr               string
	Waiting, Players, Guilds, Fights, Timelines int
	Until, Wrote, Dry                           int64
	Scores                                      bool // Used and Limit are those of the scores
	Used, Limit                                 float64
	Log                                         []note
	Addon                                       bool
}

func (l *logs) view(addons string, on, off bool) logsView {
	l.Lock()
	defer l.Unlock()
	v := logsView{On: on, Off: off, Busy: l.doing != "", Key: l.key, Why: l.why, Doing: l.doing, Me: l.me.name, WriteErr: l.badDisk, Waiting: l.waiting(), Players: len(l.s.Chars), Guilds: len(l.s.Guilds), Fights: len(l.s.Fights), Timelines: len(l.s.Logs), Log: l.a.j.of("logs")}
	if time.Now().Before(l.until) {
		v.Until = l.until.Unix()
	}
	if l.isDry() {
		v.Dry = l.dry.Unix()
	}
	if l.w.Mutex.TryLock() { // not while a question is on its way
		v.Used, v.Limit = l.w.spent, l.w.limit
		if s := l.w.scores; s > 0 && l.w.scored/s > v.Used/max(1, v.Limit) { // the one that runs out first
			v.Used, v.Limit, v.Scores = l.w.scored, s, true
		}
		l.w.Mutex.Unlock()
	}
	if st, err := os.Stat(filepath.Join(addons, logsAddon, "Data.lua")); err == nil {
		v.Wrote = st.ModTime().Unix()
	}
	_, err := os.Stat(filepath.Join(addons, "WoWMobile_Logs", "WoWMobile_Logs.toc"))
	v.Addon = err == nil
	return v
}
