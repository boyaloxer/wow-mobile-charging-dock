// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// SERVE=1 go test -run TestServe: the page to look at, with the pretended Warcraft Logs behind it (key: my-id, my-secret)
func TestServe(t *testing.T) {
	if os.Getenv("SERVE") == "" {
		t.Skip()
	}
	a, l, phone := logsAt(t, newFakeWcl(t))
	a.set.LogsOn, a.runID, a.set.House = false, "x", house{"us", "pvp", "alliance"}
	who := "Ana Bell"
	if os.Getenv("WCL_SAMPLE") != "" {
		who = os.Getenv("WCL_WHO")
	}
	phone("", `["name"] = "`+who+`",`)
	go l.run()
	if f := newForum(t); true { // and a pretended forum
		f.titles[1], f.topics[1] = "Hello there", []said{{"Bluebell", "<p>Hello to everybody who reads this.</p>", time.Now().Add(-time.Hour)}}
		a.posts = newPosts(a, f.URL, f.URL+"/rss.xml")
		os.MkdirAll(filepath.Join(a.set.AddOns, postsApp), 0o755)
		os.WriteFile(filepath.Join(a.set.AddOns, postsApp, postsApp+".toc"), []byte("## Title: WoW Mobile: Blue Posts\n## Version: 0.1\n## Dependencies: WoWMobile"), 0o644)
		go a.posts.run()
	}
	if at := os.Getenv("SIMSDIR"); at != "" { // and the real WoWSims
		a.sims.base = at
		os.MkdirAll(filepath.Join(a.set.AddOns, simsApp), 0o755)
		os.WriteFile(filepath.Join(a.set.AddOns, simsApp, simsApp+".toc"), []byte("## Title: WoW Mobile: Sims\n## Version: 0.1\n## Dependencies: WoWMobile"), 0o644)
		go a.sims.run()
	}
	s := &http.Server{Addr: "127.0.0.1:47999", Handler: a.handler("127.0.0.1:47999", "k", func() {})}
	go s.ListenAndServe()
	time.Sleep(100 * time.Second)
	s.Close()
}
