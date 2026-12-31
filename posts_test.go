// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type said struct {
	who, html string
	at        time.Time
}
type fakeForum struct {
	*httptest.Server
	hits   []string
	topics map[int][]said // invented, in the shape of the real thing
	titles map[int]string
	feed   string
	answer int
}

func newForum(t *testing.T) *fakeForum {
	f := &fakeForum{topics: map[int][]said{}, titles: map[int]string{}}
	isBlue := func(w string) bool { return w == "Bluebell" }
	one := func(id, n int) map[string]any {
		s := f.topics[id][n-1]
		x := map[string]any{"id": id*1000 + n, "username": s.who, "created_at": s.at.UTC().Format("2006-01-02T15:04:05.000Z"), "cooked": s.html, "post_number": n, "topic_id": id, "staff": isBlue(s.who), "admin": isBlue(s.who), "moderator": isBlue(s.who), "user_title": nil}
		if isBlue(s.who) {
			x["user_title"] = "Community Manager"
			for m := n + 1; m <= len(f.topics[id]); m++ {
				if isBlue(f.topics[id][m-1].who) {
					x["next_tracked_post"] = map[string]any{"group": "community-manager", "post_number": m}
					break
				}
			}
		}
		return x
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits = append(f.hits, r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "WoWMobileChargingDock/") {
			t.Error("it doesn't say who it is")
		}
		if f.answer != 0 {
			w.WriteHeader(f.answer)
			return
		}
		if r.URL.Path == "/rss.xml" {
			fmt.Fprint(w, f.feed)
			return
		}
		if r.URL.Path == forever {
			ts := []any{}
			for id, s := range f.topics {
				if id == 40 { // too far down in the list
					continue
				}
				ps := []any{map[string]any{"user_id": map[bool]int{true: 3, false: 9}[isBlue(s[0].who)], "description": "Original Poster"}, map[string]any{"user_id": map[bool]int{true: 3, false: 9}[isBlue(s[len(s)-1].who)], "description": "Most Recent Poster"}}
				ts = append(ts, map[string]any{"id": id, "title": f.titles[id], "highest_post_number": len(s), "posters": ps})
			}
			json.NewEncoder(w).Encode(map[string]any{"users": []any{map[string]any{"id": 3, "username": "Bluebell", "admin": true, "moderator": true}, map[string]any{"id": 9, "username": "Player"}, map[string]any{"id": -1, "username": "system", "admin": true}}, "topic_list": map[string]any{"topics": ts}})
			return
		}
		if m := regexp.MustCompile(`^/t/(\d+)\.json$`).FindStringSubmatch(r.URL.Path); m != nil {
			id, _ := strconv.Atoi(m[1])
			if s := f.topics[id]; s != nil {
				ps, tr := []any{}, []any{}
				for n := 1; n <= len(s); n++ {
					if n <= 20 {
						ps = append(ps, one(id, n))
					}
					if isBlue(s[n-1].who) && (n < 19 || id != 10) { // (the real one leaves the newest out)
						tr = append(tr, map[string]any{"group": "community-manager", "post_number": n})
					}
				}
				json.NewEncoder(w).Encode(map[string]any{"title": f.titles[id], "posts_count": len(s), "post_stream": map[string]any{"posts": ps}, "tracked_posts": tr})
				return
			}
		}
		if m := regexp.MustCompile(`^/posts/by_number/(\d+)/(\d+)\.json$`).FindStringSubmatch(r.URL.Path); m != nil {
			id, _ := strconv.Atoi(m[1])
			n, _ := strconv.Atoi(m[2])
			if s := f.topics[id]; n > 0 && n <= len(s) {
				json.NewEncoder(w).Encode(one(id, n))
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}
func feedItem(title, link, about string, at time.Time) string {
	return "<item><title>" + title + "</title><link>" + link + "</link><description>" + about + "</description><pubDate>" + at.UTC().Format("Mon, 02 Jan 2006 15:04:05") + " GMT</pubDate></item>"
}

func TestPosts(t *testing.T) {
	f := newForum(t)
	long := "We are \\changing\\ things " + strings.Repeat("next week, all of them, ", 40) + "and I mean \"all\" of them || the end."
	noon := time.Now().UTC().Truncate(24 * time.Hour).Add(-4 * time.Hour) // noon on the west coast, some hours ago
	if time.Since(noon) < 5*time.Hour {
		noon = noon.Add(-24 * time.Hour)
	}
	day := func(d int) time.Time { return noon.AddDate(0, 0, -d) }
	date := func(d int) string { return day(d).Format("January 2, 2006") }
	f.titles[10] = "Game Hotfixes - " + date(2)
	for d := 24; d >= 2; d-- { // more than the first page has
		f.topics[10] = append(f.topics[10], said{"Bluebell", fmt.Sprintf("<p><strong>"+date(d)+"</strong></p><p><strong>Classes</strong></p>\n<ul>\n<li><strong>Rogue</strong>\n<ul>\n<li>Change %d is here for everybody to read.</li>\n</ul>\n</li>\n</ul>", d), day(d)})
	}
	f.titles[20], f.topics[20] = "Tuning &amp; more, soon", []said{{"Bluebell", "<p>" + long + "</p>", day(1)}, {"Player", "<p>No!</p>", day(1)}}
	f.titles[30], f.topics[30] = "Just players", []said{{"Player", "<p>Hi</p>", day(1)}}
	f.titles[40] = "Why is the sky blue"
	for i := 0; i < 24; i++ {
		f.topics[40] = append(f.topics[40], said{"Player", "<p>Yes</p>", day(3)})
	}
	f.topics[40] = append(f.topics[40], said{"Bluebell", `<aside class="quote"><div class="title"><img class="avatar" src="x"> Player:</div><blockquote><p>Why?</p></blockquote></aside><p>Because we painted it.</p>`, day(3)})
	news := "https://news.blizzard.com/en-us/article/1/a-big-day"
	f.feed = `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel>` + feedItem("Why is the sky blue", "https://us.forums.blizzard.com/en/wow/t/40/25", "x", day(3)) + feedItem("Game Hotfixes - "+date(3), "https://us.forums.blizzard.com/en/wow/t/10/22", "x", day(3)) + feedItem("A Big Day", news, "Something &amp;amp; big.", day(4)) + feedItem("Game Hotfixes - "+date(2), "https://news.blizzard.com/en-us/article/2/x", "again", day(2)) +
		feedItem("Bad", "https://evil.example/t/1", "x", day(1)) + feedItem("Long ago", "https://us.forums.blizzard.com/en/wow/t/99", "x", day(90)) + `</channel></rss>`

	a := ready(t, "http://127.0.0.1:1")
	p := newPosts(a, f.URL, f.URL+"/rss.xml")
	p.pause, a.posts = 0, p
	if p.step(); len(f.hits) > 0 {
		t.Fatal("it went online though nobody has the app")
	}
	os.MkdirAll(filepath.Join(a.set.AddOns, postsApp), 0o755)
	os.WriteFile(filepath.Join(a.set.AddOns, postsApp, postsApp+".toc"), []byte("## Title: x"), 0o644)
	if w := p.step(); w != postsEvery || p.why != "" {
		t.Fatal(w, p.why)
	}
	read := func(name string) map[string]map[string]any {
		b, _ := os.ReadFile(filepath.Join(a.set.AddOns, name, "Data.lua"))
		out := map[string]map[string]any{}
		d := readLua(string(b), name)
		for i := 1; ; i++ {
			x, _ := dig(d, "posts", strconv.Itoa(i)).(map[string]any)
			if x == nil {
				return out
			}
			out[str(x, "id")] = x
		}
	}
	d := read(postsAddon)
	if x := d["10:23"]; str(x, "title") != f.titles[10] || str(x, "kind") != "hotfix" || str(x, "by") != "Bluebell" || str(x, "role") != "Community Manager" || str(x, "body", "3", "t") != "Change 2 is here for everybody to read." || num(x, "body", "3", "n") != 2 || dig(x, "body", "2", "b") != true || str(x, "body", "1", "k") != "h" {
		t.Error("the newest hotfixes:", x)
	}
	if x := d["10:22"]; str(x, "title") != "Game Hotfixes - "+date(3) {
		t.Error("the ones before need their own day:", str(x, "title"))
	}
	if x := d["20:1"]; str(x, "kind") != "post" || str(x, "url") != forumHome+"/t/20/1" || str(x, "sum") == "" || str(x, "body", "1", "t") != strings.ReplaceAll(long, "||", "||||") {
		t.Error("a topic of theirs:", x)
	}
	if x := d["40:25"]; str(x, "kind") != "reply" || str(x, "body", "1", "k") != "q" || str(x, "body", "3", "t") != "Because we painted it." {
		t.Error("an answer deep in a topic:", x)
	}
	if x := d[news]; str(x, "kind") != "news" || str(x, "body", "1", "t") != "Something & big." {
		t.Error("news:", x)
	}
	for n := 7; n <= 23; n++ {
		if d["10:"+strconv.Itoa(n)] == nil {
			t.Error("a hole in the list:", n)
		}
	}
	if len(d) != 17+1+1+1 {
		t.Error("too much or too little:", len(d))
	}
	// those of older versions go, and nothing that isn't ours
	old, kept := filepath.Join(a.set.AddOns, postsNew+"1"), filepath.Join(a.set.AddOns, postsNew+"20")
	for _, d := range []string{old, kept} {
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, filepath.Base(d)+".toc"), []byte("## Title: WoW Mobile: Blue Posts live feed\n"), 0o644)
		os.WriteFile(filepath.Join(d, "Data.lua"), nil, 0o644)
	}
	os.WriteFile(filepath.Join(kept, "mine.txt"), nil, 0o644)
	p.export(a.set.AddOns)
	if _, err := os.Stat(old); err == nil {
		t.Error("an old one is still there")
	}
	if _, err := os.Stat(filepath.Join(kept, "mine.txt")); err != nil {
		t.Error("it took a file that isn't ours")
	}
	// nothing new: few small questions
	f.hits = nil
	if p.step(); len(f.hits) != 1 {
		t.Error("it asks too much:", f.hits)
	}
	if b, _ := os.ReadFile(filepath.Join(a.set.AddOns, postsAddon, "At.lua")); !strings.HasPrefix(string(b), postsAddon+"_At = 1") {
		t.Error("when it looked:", string(b))
	}
	p.knownAt, f.hits = time.Time{}, nil
	if p.step(); len(f.hits) != 2 {
		t.Error("what is known, every ten minutes:", f.hits)
	}
	// a new entry in the list, and a changed one
	f.titles[10] = "Game Hotfixes - " + date(0)
	f.topics[10] = append(f.topics[10], said{"Bluebell", "<p><strong>" + date(0) + "</strong></p><p>Fresh from the oven, today's list.</p>", day(0)})
	p.step()
	d = read(postsAddon)
	if str(d["10:24"], "title") != "Game Hotfixes - "+date(0) || str(d["10:23"], "title") != "Game Hotfixes - "+date(2) {
		t.Error("the new entry:", str(d["10:24"], "title"), str(d["10:23"], "title"))
	}
	f.topics[10][23].html = "<p>Fresh from the oven, with one more.</p>"
	p.knownAt = time.Time{}
	p.step()
	if d = read(postsAddon); str(d["10:24"], "body", "1", "t") != "Fresh from the oven, with one more." {
		t.Error("they changed it, and it wasn't seen")
	}
	// started again it still has everything
	if q := newPosts(a, f.URL, f.URL+"/rss.xml"); len(q.s.Posts) != len(p.s.Posts) {
		t.Error("lost")
	}
	// told to stay away
	f.answer, f.hits = 429, nil
	if w := p.step(); w < 25*time.Minute || p.why == "" {
		t.Error("it doesn't wait:", w)
	}
	if n := len(f.hits); p.step() == 0 || len(f.hits) != n {
		t.Error("it asks though it was told to wait")
	}
	p.until, f.answer, f.hits = time.Time{}, 0, nil
	a.change(map[string]any{"postsOff": true})
	if p.step(); len(f.hits) != 0 || !a.view().Posts.Off {
		t.Error("off is off")
	}
	if v, err := json.Marshal(a.view()); err != nil || !strings.Contains(string(v), `"NewestAt"`) {
		t.Error("the page:", err)
	}
}

func TestPostsWithoutFeed(t *testing.T) { // the forum alone is enough
	f := newForum(t)
	f.titles[1], f.topics[1] = "Hello there", []said{{"Bluebell", "<p>Hello to everybody who reads this.</p>", time.Now().Add(-time.Hour)}}
	a := ready(t, "http://127.0.0.1:1")
	os.MkdirAll(filepath.Join(a.set.AddOns, postsApp), 0o755)
	os.WriteFile(filepath.Join(a.set.AddOns, postsApp, postsApp+".toc"), nil, 0o644)
	p := newPosts(a, f.URL, "http://127.0.0.1:1/rss.xml")
	p.pause = 0
	if w := p.step(); w != postsEvery || p.why != "" || len(p.s.Posts) != 1 {
		t.Error(w, p.why, len(p.s.Posts))
	}
}

func TestPostText(t *testing.T) {
	b, pics := blocks(`<h2><a name="x" class="anchor" href="#x"></a>Big news</h2><p>One<br>two &amp; <a href="https://x">three</a> | four 😀<img class="emoji" src="x"></p><hr><ul><li>A<ul><li><em>Developers' note: why.</em></li></ul></li></ul><ol><li><p>First</p></li><li>Second</li></ol><div class="lightbox"><img src="y"></div><blockquote><p>Said</p></blockquote><hr><script>`)
	want := []string{"h:Big news", "p:One", "p:two & three || four", "r:", "l1:A", "l2i:Developers' note: why.", "l1:1. First", "l1:2. Second", "q:Said"}
	got := []string{}
	for _, x := range b {
		s := str(x, "k")
		if num(x, "n") > 0 {
			s += id(num(x, "n"))
		}
		if dig(x, "i") == true {
			s += "i"
		}
		got = append(got, s+":"+str(x, "t"))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || !pics {
		t.Error(strings.Join(got, "\n"), pics)
	}
	if b, _ := blocks("<li></ul></em>x</p><<b>"); len(b) == 0 {
		t.Error("a broken one is lost")
	}
}
