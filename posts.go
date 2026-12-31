// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// Blue posts: what Blizzard's people write about WoW Forever, from Blizzard's own forum. No key. The forum gives every topic as JSON, and
// says of a post who wrote it and where the next one by Blizzard is. Its rules for programs (robots.txt) are kept: no tracker pages (/g),
// no search, and never two questions at once.
//
// Three ways lead to a post, so that none is missed:
//   the list of the Forever forums, every minute: a topic Blizzard started or answered last. One small question
//   topics that are known already, every ten minutes: a hotfix list goes on in the same one, or a post is changed
//   the feed of wowforeverinfo.com, every hour: answers deep inside somebody's topic, and Blizzard's news. Only its links and summaries.

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	forumHome  = "https://us.forums.blizzard.com/en/wow"
	feedHome   = "https://wowforeverinfo.com/blue-tracker/rss.xml"
	forever    = "/c/wow-forever/346/l/latest.json"
	postsAddon = "WoWMobile_BluePostsData"
	postsNew   = "WoWMobile_BluePostsNew" // with a number: up to 0.30 there were 20 of these, for news without a /reload. They filled the game's list of addons, so they go
	postsOnce  = 20
	postsApp   = "WoWMobile_BluePosts"
	postsMost  = 60
	postsEvery = time.Minute
	knownEvery = 10 * time.Minute
)

type post struct {
	Title, By, Role, Kind, URL, Sum string
	At                              int64
	Body                            list
	Pics                            bool // pictures the game can't show
}
type topic struct {
	Title   string
	Own     bool  // Blizzard's own topic
	Alone   bool  // and nobody else writes in it: a list that goes on
	Last    int   // the newest post by Blizzard
	At      int64 // when that was written
	Checked int64
}
type postsKept struct {
	V      int              // another number after what is kept has changed: then all is read anew
	Posts  map[string]*post // "topic:number", or the address of a news page
	Topics map[string]*topic
	Gone   map[string]int64 // could not be read: not again for a day
	FeedAt int64
	ListAt int64
}
type posts struct {
	sync.Mutex
	a          *app
	home, feed string
	client     *http.Client
	pause      time.Duration
	file       string
	s          postsKept
	wake       chan struct{}
	until      time.Time
	next       time.Time
	why, doing string
	badDisk    string
	wrote      time.Time
	knownAt    time.Time
	dirty      bool
	asked      int // for the tests
}

func newPosts(a *app, home, feed string) *posts {
	p := &posts{a: a, home: home, feed: feed, pause: time.Second, file: filepath.Join(a.dir, "blueposts.json"), wake: make(chan struct{}, 1), client: &http.Client{Timeout: 40 * time.Second}}
	if b, err := os.ReadFile(p.file); err == nil {
		json.Unmarshal(b, &p.s)
	}
	if p.s.V != 3 {
		p.s = postsKept{V: 3}
	}
	if p.s.Posts == nil {
		p.s.Posts = map[string]*post{}
	}
	if p.s.Topics == nil {
		p.s.Topics = map[string]*topic{}
	}
	if p.s.Gone == nil {
		p.s.Gone = map[string]int64{}
	}
	return p
}
func (p *posts) say(kind, f string, v ...any) { p.a.j.add("posts", kind, f, v...) }
func (p *posts) nudge() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

var errGone = errors.New("it isn't there any more")

// Only the worker calls it, one after the other. The lock is not held.
func (p *posts) get(url string) ([]byte, error) {
	who := "Blizzard's forum"
	if strings.HasPrefix(url, p.feed) {
		who = "WoW Forever Info"
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "application/json, application/rss+xml;q=0.9")
	p.asked++
	res, err := p.client.Do(req)
	defer time.Sleep(p.pause)
	if err != nil {
		return nil, fmt.Errorf("no connection to %s", who)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 404, 410:
		return nil, errGone
	case 403, 429, 503:
		wait := map[int]time.Duration{403: 3 * time.Hour, 429: 30 * time.Minute, 503: 30 * time.Minute}[res.StatusCode]
		if n, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && n > 0 {
			wait = max(wait, min(time.Duration(n)*time.Second, 24*time.Hour))
		}
		return nil, &blocked{fmt.Sprintf("%s asked the dock to wait (%d)", who, res.StatusCode), wait}
	default:
		return nil, fmt.Errorf("%s answered %d", who, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("%s stopped in the middle of an answer", who)
	}
	return b, nil
}
func (p *posts) json(path string) (map[string]any, error) {
	b, err := p.get(p.home + path)
	if err != nil {
		return nil, err
	}
	var d map[string]any
	if json.Unmarshal(b, &d) != nil {
		return nil, errors.New("Blizzard's forum gave an answer that can't be read")
	}
	return d, nil
}

// of Blizzard: the forum marks them. "system" is the forum itself.
func blue(u any) bool {
	return (dig(u, "admin") == true || dig(u, "moderator") == true || dig(u, "staff") == true) && num(u, "id") >= 0 && low(str(u, "username")) != "system"
}
func moment(s string) int64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

var dateIn = regexp.MustCompile(`(January|February|March|April|May|June|July|August|September|October|November|December) \d{1,2}(, \d{4})?`)

// A list that goes on is renamed with each entry: the older ones get their own day back. It stands in their first line; else it is the day they were written.
func titleOf(title, line string, at int64, newest bool) string {
	if dateIn.FindString(line) == line && line != "" && strings.Contains(line, ",") && strings.Contains(dateIn.FindString(title), ",") {
		return dateIn.ReplaceAllLiteralString(title, line)
	}
	if newest || at == 0 {
		return title
	}
	return dateIn.ReplaceAllStringFunc(title, func(d string) string {
		t := time.Unix(at, 0).In(time.FixedZone("Pacific", -8*3600))
		if strings.Contains(d, ",") {
			return t.Format("January 2, 2006")
		}
		return t.Format("January 2")
	})
}

// puts a post by Blizzard on the shelf. x is as the forum gives it.
func (p *posts) keep(t *topic, id string, x any, newest bool) {
	n := int(num(x, "post_number"))
	at := moment(str(x, "created_at"))
	key := id + ":" + strconv.Itoa(n)
	body, pics := blocks(str(x, "cooked"))
	if n == 0 || at == 0 || len(body) == 0 {
		return
	}
	k := &post{Title: plainText(t.Title), By: plainText(str(x, "username")), Role: plainText(str(x, "user_title")), At: at, Body: body, Pics: pics, URL: fmt.Sprintf("%s/t/%s/%d", forumHome, id, n), Kind: "post"}
	if t.Alone {
		line := str(body[0], "t")
		k.Title = titleOf(k.Title, line, at, newest)
		if len(body) > 1 && strings.HasSuffix(k.Title, line) { // the title says it already
			k.Body = body[1:]
		}
	}
	switch {
	case strings.Contains(low(t.Title), "hotfix") && t.Own:
		k.Kind = "hotfix"
	case !t.Own || n > 1 && !t.Alone:
		k.Kind = "reply"
	}
	k.Sum = summary(body)
	was := p.s.Posts[key]
	a, _ := json.Marshal(was)
	b, _ := json.Marshal(k)
	if string(a) == string(b) {
		return
	}
	p.s.Posts[key], p.dirty = k, true
	if was == nil {
		p.say("ok", "New: %s (%s).", k.Title, k.By)
	}
	for u, o := range p.s.Posts { // Blizzard's news page has the same: here is all of it
		if o.Kind == "news" && sameTitle(o.Title, k.Title) {
			delete(p.s.Posts, u)
		}
	}
}
func sameTitle(a, b string) bool {
	f := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, low(s))
	}
	return f(a) == f(b)
}

// everything Blizzard wrote in a topic. want: a post that has to be among it
func (p *posts) readTopic(id string, want int) error {
	d, err := p.json("/t/" + id + ".json")
	if err != nil {
		return err
	}
	p.Lock()
	defer p.Unlock()
	here, ns := map[int]any{}, []int{}
	for _, x := range arr(d, "post_stream", "posts") {
		here[int(num(x, "post_number"))] = x
	}
	seen := map[int]bool{}
	add := func(n int) {
		if n > 0 && !seen[n] {
			seen[n] = true
			ns = append(ns, n)
		}
	}
	for _, x := range arr(d, "tracked_posts") {
		add(int(num(x, "post_number")))
	}
	for n, x := range here {
		if blue(x) {
			add(n)
		}
	}
	if !seen[1] { // (in a topic of their own the way from post to post leads there, past all that is between)
		add(want)
	}
	sort.Ints(ns)
	if len(ns) == 0 {
		return errGone
	}
	t := &topic{Title: str(d, "title"), Own: seen[1], Checked: now()}
	t.Alone = t.Own && len(ns) > 1 && (len(ns) >= int(num(d, "posts_count"))-1 || strings.Contains(low(t.Title), "hotfix"))
	for i := max(0, len(ns)-14); i < len(ns); i++ {
		n, x := ns[i], here[ns[i]]
		if x == nil {
			if k := p.s.Posts[id+":"+strconv.Itoa(n)]; k != nil && i < len(ns)-1 { // known already
				t.Last, t.At = n, k.At
				continue
			}
			p.Unlock()
			x, err = p.json("/posts/by_number/" + id + "/" + strconv.Itoa(n) + ".json")
			p.Lock()
			if err == errGone {
				continue
			}
			if err != nil {
				return err
			}
		}
		if !blue(x) {
			continue
		}
		p.keep(t, id, x, i == len(ns)-1)
		t.Last, t.At = n, moment(str(x, "created_at"))
	}
	if t.Last == 0 {
		return errGone
	}
	for i := 0; i < 20; i++ { // what the topic says of itself can be behind: each post knows the next one
		p.Unlock()
		x, err := p.json("/posts/by_number/" + id + "/" + strconv.Itoa(t.Last) + ".json")
		p.Lock()
		if err == errGone {
			break
		}
		if err != nil {
			return err
		}
		n := int(num(x, "next_tracked_post", "post_number"))
		if blue(x) {
			p.keep(t, id, x, n <= t.Last)
			t.At = moment(str(x, "created_at"))
		}
		if n <= t.Last {
			break
		}
		t.Last = n
	}
	p.s.Topics[id] = t
	return nil
}

// is there another one in a topic that is known, or did they change what they wrote
func (p *posts) again(id string, t *topic) error {
	x, err := p.json("/posts/by_number/" + id + "/" + strconv.Itoa(t.Last) + ".json")
	if err != nil {
		return err
	}
	p.Lock()
	next := num(x, "next_tracked_post", "post_number") > 0
	t.Checked = now()
	if blue(x) {
		p.keep(t, id, x, true)
	}
	p.Unlock()
	if next {
		return p.readTopic(id, 0)
	}
	return nil
}

// ---- the three ways
func (p *posts) list() error {
	d, err := p.json(forever)
	if err != nil {
		return err
	}
	who := map[float64]bool{}
	for _, u := range arr(d, "users") {
		who[num(u, "id")] = blue(u)
	}
	var todo []string
	p.Lock()
	for _, t := range arr(d, "topic_list", "topics") {
		id, new, last := strconv.Itoa(int(num(t, "id"))), false, false
		for _, x := range arr(t, "posters") {
			if who[num(x, "user_id")] {
				new = true
				last = last || strings.Contains(str(x, "description"), "Most Recent")
			}
		}
		k := p.s.Topics[id]
		if new && (k == nil && now()-p.s.Gone[id] > 86400 || k != nil && last && int(num(t, "highest_post_number")) > k.Last) {
			todo = append(todo, id)
		}
	}
	p.s.ListAt = now()
	p.Unlock()
	for _, id := range todo {
		if err := p.one(id, 0); err != nil {
			return err
		}
	}
	return nil
}

// reads a topic. What isn't there (any more) is left alone for a day.
func (p *posts) one(id string, want int) error {
	err := p.readTopic(id, want)
	if err == errGone {
		p.Lock()
		p.s.Gone[id] = now()
		p.Unlock()
		return nil
	}
	return err
}

func (p *posts) known() error {
	type due struct {
		id string
		t  *topic
	}
	var l []due
	p.Lock()
	for id, t := range p.s.Topics {
		age, since := now()-t.At, now()-t.Checked
		if t.Alone && age < 21*86400 || age < 3*86400 && since > 3300 {
			l = append(l, due{id, t})
		}
	}
	p.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].t.At > l[j].t.At })
	for _, x := range l[:min(len(l), 6)] {
		if err := p.again(x.id, x.t); err != nil && err != errGone {
			return err
		}
	}
	return nil
}

var forumLink = regexp.MustCompile(`^https://us\.forums\.blizzard\.com/en/wow/t/(?:[^/]*[^/\d][^/]*/)?(\d+)(?:/(\d+))?/?$`)
var newsLink = regexp.MustCompile(`^https://(?:news\.blizzard\.com|worldofwarcraft\.blizzard\.com)/[\w./%-]+$`)

func (p *posts) fromFeed() error {
	b, err := p.get(p.feed)
	if err != nil {
		return err
	}
	var d struct {
		Items []struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			About string `xml:"description"`
			Date  string `xml:"pubDate"`
		} `xml:"channel>item"`
	}
	if xml.Unmarshal(b, &d) != nil {
		return errors.New("WoW Forever Info gave an answer that can't be read")
	}
	p.Lock()
	p.s.FeedAt = now()
	p.Unlock()
	for i, x := range d.Items {
		t, err := time.Parse(time.RFC1123, strings.TrimSpace(x.Date))
		if i >= 40 || err != nil || time.Since(t) > 45*24*time.Hour {
			continue
		}
		link := strings.TrimSpace(x.Link)
		if m := forumLink.FindStringSubmatch(link); m != nil {
			n, _ := strconv.Atoi(m[2])
			n = max(n, 1)
			p.Lock()
			known := p.s.Posts[m[1]+":"+strconv.Itoa(n)] != nil || now()-p.s.Gone[m[1]] < 86400
			if k := p.s.Topics[m[1]]; k != nil && n <= k.Last && k.Alone { // older than the ones that are kept of it
				known = true
			}
			p.Unlock()
			if !known {
				if err := p.one(m[1], n); err != nil {
					return err
				}
			}
			continue
		}
		if !newsLink.MatchString(link) {
			continue
		}
		title, about := plainText(x.Title), plainText(textOnly(x.About))
		p.Lock()
		has := p.s.Posts[link] != nil
		for _, o := range p.s.Posts {
			has = has || sameTitle(o.Title, title)
		}
		if !has && title != "" {
			k := &post{Title: title, By: "Blizzard", Role: "News", Kind: "news", URL: link, At: t.Unix(), Sum: short(about, 150)}
			if about != "" {
				k.Body = list{obj{"k": "p", "t": about}}
			}
			p.s.Posts[link], p.dirty = k, true
			p.say("ok", "New: %s (news).", title)
		}
		p.Unlock()
	}
	return nil
}

// ---- when
func (p *posts) installed(addons string) bool {
	_, err := os.Stat(filepath.Join(addons, postsApp, postsApp+".toc"))
	return err == nil
}

// one round. How long until the next.
func (p *posts) step() time.Duration {
	p.a.Lock()
	on, addons := !p.a.set.PostsOff && !p.a.set.Paused, p.a.set.AddOns
	p.a.Unlock()
	if !on || !p.installed(addons) { // nobody would read them
		return 0
	}
	if w := time.Until(p.until); w > 0 {
		return w
	}
	p.Lock()
	first, feed := len(p.s.Posts) == 0, now()-p.s.FeedAt > 3500
	p.doing = "Looking for new blue posts"
	p.Unlock()
	began, before := time.Now(), p.asked
	err := p.list()
	if err == nil && time.Since(p.knownAt) >= knownEvery {
		if err = p.known(); err == nil {
			p.knownAt = time.Now()
		}
	}
	if err == nil && feed {
		err = p.fromFeed()
		var b *blocked
		if err != nil && (errors.As(err, &b) || strings.Contains(err.Error(), "WoW Forever Info")) && strings.Contains(err.Error(), "WoW Forever Info") { // the forum alone is nearly everything
			p.Lock()
			p.s.FeedAt = now()
			p.Unlock()
			p.say("warn", "%s. Blizzard's forum still works; trying the feed again in an hour.", err)
			err = nil
		}
	}
	p.Lock()
	defer p.Unlock()
	p.doing, p.why = "", ""
	wait := postsEvery
	var b *blocked
	switch {
	case errors.As(err, &b):
		p.why, wait = b.why, b.wait
		p.until = time.Now().Add(wait)
		p.say("warn", "%s. Trying again at %s.", b.why, clock(p.until))
	case err != nil:
		p.why, wait = err.Error(), 2*time.Minute
		p.say("bad", "%s. Trying again in 2 minutes.", sentence(err.Error()))
	case first && len(p.s.Posts) > 0:
		p.say("info", "Got the newest %d in %s with %d questions. From now on it looks every minute.", len(p.s.Posts), took(time.Since(began)), p.asked-before)
	}
	if p.dirty || p.badDisk != "" || time.Since(p.wrote) > time.Hour {
		p.export(addons)
	}
	if err == nil && p.badDisk == "" { // nothing new is worth knowing too: when it looked goes into a small file of its own
		writeFile(filepath.Join(addons, postsAddon, "At.lua"), []byte(fmt.Sprintf("%s_At = %d\n", postsAddon, now())))
	}
	return wait
}
func (p *posts) run() {
	for {
		wait := p.step()
		p.Lock()
		p.next = time.Now().Add(wait)
		p.Unlock()
		if wait == 0 { // off, or the addon isn't there (yet)
			wait = 15 * time.Second
		}
		select {
		case <-time.After(wait):
		case <-p.wake:
		}
	}
}

// ---- what the game reads
func (p *posts) export(addons string) {
	keys := make([]string, 0, len(p.s.Posts))
	for k := range p.s.Posts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := p.s.Posts[keys[i]], p.s.Posts[keys[j]]
		return a.At > b.At || a.At == b.At && keys[i] < keys[j]
	})
	for i, k := range keys {
		if i >= postsMost {
			delete(p.s.Posts, k)
		}
	}
	keys = keys[:min(len(keys), postsMost)]
	for id, t := range p.s.Topics {
		if now()-t.At > 45*86400 {
			delete(p.s.Topics, id)
		}
	}
	for id, at := range p.s.Gone {
		if now()-at > 2*86400 {
			delete(p.s.Gone, id)
		}
	}
	if b, err := json.Marshal(p.s); err == nil {
		writeFile(p.file, b)
	}
	lua := func(name string, most int) []byte {
		l := list{}
		for _, k := range keys[:min(len(keys), most)] {
			x := p.s.Posts[k]
			o := obj{"id": k, "title": prose(x.Title), "by": x.By, "role": or(x.Role), "kind": x.Kind, "url": prose(x.URL), "t": x.At, "body": readable(x.Body)}
			if x.Sum != "" {
				o["sum"] = prose(x.Sum)
			}
			if x.Pics {
				o["pics"] = true
			}
			l = append(l, o)
		}
		var b strings.Builder
		b.WriteString("-- What Blizzard wrote on its forum, https://us.forums.blizzard.com/en/wow. Some found with the feed of https://wowforeverinfo.com\n" + name + " = ")
		luaValue(&b, obj{"v": 1.0, "at": float64(now()), "every": postsEvery.Seconds(), "posts": l})
		b.WriteByte('\n')
		return []byte(b.String())
	}
	err := writeAddon(addons, postsAddon, "Blue Posts data", "What Blizzard wrote on its forum, brought by the Charging Dock (WoW Mobile Companion App).", lua(postsAddon, postsMost), "At.lua")
	for i := 1; i <= postsOnce && err == nil; i++ {
		dropAddon(filepath.Join(addons, postsNew+strconv.Itoa(i)))
	}
	was := p.badDisk
	p.badDisk, p.dirty, p.wrote = "", false, time.Now()
	if err != nil {
		p.badDisk, p.dirty = err.Error(), true
		if was != p.badDisk {
			p.say("bad", "Couldn't write the files for the game: %v.", err)
		}
		return
	}
	p.say("info", "Wrote the files for the game: %d posts.", len(keys))
}

// takes away an addon this dock wrote itself: only its own three files, and the folder only when nothing else is in it
func dropAddon(dir string) {
	name := filepath.Base(dir)
	if b, err := os.ReadFile(filepath.Join(dir, name+".toc")); err != nil || !strings.Contains(string(b), "## Title: WoW Mobile: Blue Posts") {
		return
	}
	for _, f := range []string{"Data.lua", "At.lua", name + ".toc"} {
		os.Remove(filepath.Join(dir, f))
	}
	os.Remove(dir)
}

type postsView struct {
	Off, Addon, Busy bool
	Why, WriteErr    string
	Count            int
	Newest           string
	NewestAt         int64
	Next, Wrote      int64
	Log              []note
}

func (p *posts) view(addons string, off bool) postsView {
	p.Lock()
	defer p.Unlock()
	v := postsView{Off: off, Addon: p.installed(addons), Busy: p.doing != "", Why: p.why, WriteErr: p.badDisk, Count: len(p.s.Posts), Next: p.next.Unix(), Log: p.a.j.of("posts")}
	for _, x := range p.s.Posts {
		if x.At > v.NewestAt {
			v.Newest, v.NewestAt = x.Title, x.At
		}
	}
	if !p.wrote.IsZero() {
		v.Wrote = p.wrote.Unix()
	}
	return v
}
