// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

const littleProto = `syntax = "proto3"; // a comment; with { a bracket
package proto;
import "common.proto";
/* and
another */
message Outer {
	reserved 9, 12 to 14; reserved "old";
	enum Color { ColorNone = 0; ColorRed = 3; }
	message Inner { string a_name = 1; repeated double many_numbers = 2; }
	oneof pick { int32 spell_id = 1; Inner the_inner = 2; }
	map<int32, Inner> by_number = 3;
	map<string, double> by_name = 4;
	repeated Inner list = 5;
	repeated Color colors = 6 [packed = true];
	Color color = 7 [(talent) = 3, deprecated = false];
	bool yes = 8; int64 long_one = 10; repeated string words = 11; float half = 15;
	option (x) = { a: 1 };
}
`

func TestProto(t *testing.T) {
	p, err := readProto([]string{littleProto})
	if err != nil {
		t.Fatal(err)
	}
	in := obj{"theInner": obj{"aName": "Ünder", "manyNumbers": list{1.5, -2.0}}, "byNumber": obj{"7": obj{"aName": "x"}, "-1": obj{}}, "byName": obj{"q": .25}, "list": list{obj{}, obj{"aName": "y"}}, "colors": list{"ColorRed", 0.0}, "color": "ColorRed", "yes": true, "longOne": "-5", "words": list{"a", "b"}, "half": .5, "unknown": 1.0}
	b, err := p.encode("Outer", in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.decode("Outer", b)
	if err != nil {
		t.Fatal(err)
	}
	want := obj{"theInner": obj{"aName": "Ünder", "manyNumbers": list{1.5, -2.0}}, "byNumber": obj{"7": obj{"aName": "x"}, "-1": obj{}}, "byName": obj{"q": .25}, "list": list{obj{}, obj{"aName": "y"}}, "colors": list{3.0, 0.0}, "color": 3.0, "yes": true, "longOne": -5.0, "words": list{"a", "b"}, "half": .5}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("came back as %v", out)
	}
	for i := range b { // cut off anywhere: an error or less, never a crash
		p.decode("Outer", b[:i])
	}
	for _, bad := range []obj{{"color": "ColorBlue"}, {"yes": "maybe"}, {"list": 1.0}, {"theInner": "no"}} {
		if _, err := p.encode("Outer", bad); err == nil {
			t.Errorf("%v went through", bad)
		}
	}
	if _, err := readProto([]string{"message A { Nowhere x = 1; }"}); err == nil {
		t.Error("a kind that isn't there went through")
	}
	if _, err := readProto([]string{"message A { int32 x = "}); err == nil {
		t.Error("a broken file went through")
	}
}

// a page with one class that has one spec. It answers what it is asked
func littlePack(tag string) []byte {
	can := obj{}
	for n := 1; n <= 1100; n++ {
		can[fmt.Sprint(n)] = 1.0 + float64(n%3)
	}
	lists := obj{"classes": list{"Priest", "Rogue"}, "phase": 2.0, "items": can, "carried": list{7.0}, "trees": obj{"PRIEST": list{obj{"name": "A", "talents": list{obj{"fieldName": "x", "fancyName": "X", "location": obj{"rowIdx": 0.0, "colIdx": 0.0}, "spellId": 1.0, "maxPoints": 3.0}}}}},
		"specs": list{obj{"key": "SpecDpsPriest", "class": "PRIEST", "name": "Priest", "defaults": obj{"gear": list{obj{"id": 12.0, "e": 3.0}, false}, "talents": "3"}, "builds": list{obj{"name": "Pre|raid; \"x\"", "group": "G", "talents": "1"}}}}}
	code := `var files = {}; function brainFile(n, t) { files[n] = JSON.parse(t) }
var brain = {
	async request(key, wish, seed) { await null; wish = JSON.parse(wish); if (wish.race === "Murloc") throw new Error("no such race"); if (wish.race === "slow") for (;;); return JSON.stringify({ left: ["Brand New Hat"], request: { key, seed, race: wish.race, knows: files["db.json"].items.map(i => i.id) } }) },
	async lost() { await new Promise(() => {}) },
};`
	b := &bytes.Buffer{}
	z := gzip.NewWriter(b)
	l, _ := json.Marshal(lists)
	json.NewEncoder(z).Encode(simsPack{Kind: simsPackKind, Tag: tag, Code: code, Lists: l})
	z.Close()
	return b.Bytes()
}

// a GitHub of its own, with a small WoWSims in it
type fakeHub struct {
	*httptest.Server
	tag    string
	break_ string // "sums", "db", "page"
	hits   []string
}

func newHub(t *testing.T) *fakeHub {
	h := &fakeHub{tag: "v1.0.1"}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hits = append(h.hits, r.URL.Path)
		pack := &bytes.Buffer{}
		z := zip.NewWriter(pack)
		f, _ := z.Create(simsProgram())
		f.Write([]byte("the simulator " + h.tag))
		z.Close()
		at := "/releases/download/" + h.tag + "/"
		name := fmt.Sprintf("wowsimforever_%s_%s.zip", runtime.GOOS, runtime.GOARCH)
		file := strings.TrimPrefix(r.URL.Path, "/"+h.tag+"/")
		switch {
		case r.URL.Path == "/ours/latest.txt":
			fmt.Fprintln(w, h.tag)
		case r.URL.Path == "/ours/"+h.tag+".json.gz":
			tag := h.tag
			if h.break_ == "page" {
				tag = "v0.0.1"
			}
			w.Write(littlePack(tag))
		case r.URL.Path == at+"checksums.txt":
			sum := sha256.Sum256(pack.Bytes())
			if h.break_ == "sums" {
				sum[0]++
			}
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		case r.URL.Path == at+name:
			w.Write(pack.Bytes())
		case file == "proto/api.proto":
			fmt.Fprint(w, `import "common.proto"; message RaidSimRequest { Raid raid = 1; }
message Raid { int32 x = 1; } message RaidSimResult {} message ComputeStatsRequest {} message ComputeStatsResult {} message ProgressMetrics {} message AsyncAPIResult { string progress_id = 1; }`)
			if strings.Contains(r.URL.Path, "never") {
				t.Error("?")
			}
		case file == "proto/common.proto":
			fmt.Fprint(w, `enum Class { ClassUnknown = 0; ClassPriest = 5; ClassRogue = 6; } enum Stat { StatStrength = 0; StatBlockValue = 1; StatArmor = 2; } enum Race { RaceUnknown = 0; RaceHuman = 4; } enum Profession { ProfessionUnknown = 0; Enchanting = 3; } message ConsumesSpec { int32 food_id = 5; repeated int32 elixir_ids = 6; }`)
		case file == "assets/database/db.json":
			if h.break_ == "db" {
				fmt.Fprint(w, `{"items":[]}`)
				return
			}
			var i, e, c []string
			for n := 1; n <= 1100; n++ {
				i = append(i, fmt.Sprintf(`{"id":%d,"name":"Thing %d; \"odd\"|n","type":%d,"armorType":%d,"quality":3,"phase":1,"reqLvl":60,"scalingOptions":{"0":{"ilvl":%d}},"sources":[{"drop":{"zoneId":1,"npcId":2}}]}`, n, n, n%12+1, n%4+1, n%90))
			}
			for n := 1; n <= 30; n++ {
				e = append(e, fmt.Sprintf(`{"effectId":%d,"name":"Enchant %d","type":11,"icon":"x","phase":1}`, n, n))
			}
			for n := 1; n <= 60; n++ {
				c = append(c, fmt.Sprintf(`{"id":%d,"name":"Food %d","type":%d,"effectIds":[1],"classAllowlist":[5]}`, 5000+n, n, n%13))
			}
			fmt.Fprintf(w, `{"items":[%s],"enchants":[%s],"consumables":[%s],"zones":[{"id":1,"name":"The Pit"}],"npcs":[{"id":2,"name":"Old Bones"}],"encounters":[{"path":"Default/Raid Target","targets":[{"target":{"name":"Raid Target","level":63,"stats":[0,0,100]}}]}],"spellEffects":[{"id":1}]}`, strings.Join(i, ","), strings.Join(e, ","), strings.Join(c, ","))
		default:
			t.Errorf("asked for %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(h.Close)
	return h
}

func simsAt(t *testing.T) (*sims, *fakeHub, func(string)) {
	dir := t.TempDir()
	addons := filepath.Join(dir, "_forever_", "Interface", "AddOns")
	os.MkdirAll(filepath.Join(addons, simsApp), 0o755)
	a := newApp(filepath.Join(dir, "conf"), "http://nowhere.invalid")
	os.MkdirAll(a.dir, 0o755)
	a.set.AddOns = addons
	h := newHub(t)
	a.sims.net.web, a.sims.net.raw, a.sims.net.pages = h.URL, h.URL, h.URL+"/ours"
	a.sims.try = func(*simsVersion) error { return nil }
	at := filepath.Join(dir, "_forever_", "WTF", "Account", "ME", "SavedVariables")
	os.MkdirAll(at, 0o755)
	n := 0
	return a.sims, h, func(ask string) {
		n++
		f := filepath.Join(at, "WoWMobile.lua")
		os.WriteFile(f, []byte("WoWMobileDB = {\n[\"apps\"] = { [\"sims\"] = { [\"ask\"] = "+ask+" } },\n}\n"), 0o644)
		os.Chtimes(f, time.Now(), time.Now().Add(time.Duration(n)*time.Second))
	}
}
func addon(s *sims) {
	os.WriteFile(filepath.Join(s.a.set.AddOns, simsApp, simsApp+".toc"), []byte("## Version: 1"), 0o644)
}
func written(s *sims, name string) string {
	b, _ := os.ReadFile(filepath.Join(s.a.set.AddOns, name, "Data.lua"))
	return string(b)
}

func TestSimsVersions(t *testing.T) {
	s, h, _ := simsAt(t)
	s.step()
	if len(h.hits) > 0 {
		t.Fatal("went online without the addon")
	}
	addon(s)
	h.break_ = "sums"
	s.step()
	if s.v != nil || !strings.Contains(s.why, "wasn't used") {
		t.Fatalf("a wrong download was used: %q", s.why)
	}
	h.break_ = ""
	s.step()
	if s.v != nil {
		t.Fatal("tried again at once")
	}
	s.next = time.Time{}
	s.step()
	if s.v == nil || s.s.Tag != "v1.0.1" || s.why != "" {
		t.Fatalf("no version: %q", s.why)
	}
	data := written(s, simsData)
	for _, want := range []string{"WoWMobile_SimsData = {", `version="1.0.1"`, "phase=2", `The Pit, Old Bones`, `key="SpecDpsPriest"`, `classes={"Priest","Rogue"}`, `;;2\n`, `;1\n`} {
		if !strings.Contains(data, want) {
			t.Errorf("the lists are without %s", want)
		}
	}
	root := readLua(data, simsData)
	var spec obj
	if root == nil || json.Unmarshal([]byte(str(root, "specs", "1", "data")), &spec) != nil || str(nth(arr(spec, "builds"), 0), "name") != `Preraid; "x"` {
		t.Errorf("the lists aren't Lua, or the spec in them isn't JSON: %q", str(root, "specs", "1", "data"))
	}
	if row := strings.SplitN(str(root, "items", "1"), "\n", 2)[0]; strings.Count(row, ";") != 12 || strings.Contains(row, "|") {
		t.Errorf("a name could end its text: %s", row)
	}
	// a new one that doesn't work: the old one stays, and the new one isn't tried again and again
	for i, broken := range []string{"db", "test"} {
		h.tag, h.break_, s.s.Checked = fmt.Sprintf("v1.1.%d", i), broken, 0
		if broken == "test" {
			s.try = func(*simsVersion) error { return errors.New("0 DPS") }
		}
		s.step()
		if s.s.Tag != "v1.0.1" || s.v.tag != "v1.0.1" || s.s.Bad != h.tag {
			t.Errorf("%s: now %s, bad %s", broken, s.s.Tag, s.s.Bad)
		}
		n := len(h.hits)
		s.s.Checked = 0
		s.step()
		if len(h.hits) != n+1 {
			t.Errorf("%s: got the bad one again", broken)
		}
	}
	// one without its page yet is asked for again later
	h.tag, h.break_, s.s.Checked = "v1.1.9", "page", 0
	s.step()
	if s.s.Tag != "v1.0.1" || s.s.Bad == h.tag || s.why == "" {
		t.Errorf("without its page: now %s, bad %s, %q", s.s.Tag, s.s.Bad, s.why)
	}
	s.next = time.Time{}
	// and one that does
	h.tag, h.break_, s.s.Checked = "v1.2.0", "", 0
	s.try = func(*simsVersion) error { return nil }
	s.step()
	if s.s.Tag != "v1.2.0" || !strings.Contains(written(s, simsData), `version="1.2.0"`) {
		t.Error("didn't update")
	}
	if d, _ := os.ReadDir(s.base); len(d) != 1 {
		t.Error("the old ones are still there")
	}
	os.WriteFile(filepath.Join(s.a.set.AddOns, simsData, "Data.lua"), []byte("-- nothing yet"), 0o644)
	s.step()
	if !strings.Contains(written(s, simsData), "version=") {
		t.Error("the addon was put in anew, and the lists are gone")
	}
	// started again: no download
	n := len(h.hits)
	s2 := newSims(s.a)
	s2.net, s2.try = s.net, s.try
	s2.step()
	if s2.v == nil || len(h.hits) != n {
		t.Error("started again and got it again")
	}
	s.a.set.SimsOff, s.s.Checked = true, 0
	s.step()
	if len(h.hits) != n {
		t.Error("online although it is off")
	}
}

func TestSimsAsk(t *testing.T) {
	s, _, phone := simsAt(t)
	addon(s)
	s.step()
	phone(`{ ["id"] = 77, ["setup"] = { ["class"] = "MAGE" } }`)
	s.step()
	for i := 1; i <= simsSlots; i++ {
		root := readLua(written(s, fmt.Sprint(simsNew, i)), simsNew)
		if str(root, "id") != "77" || str(root, "state") != "failed" || !strings.Contains(str(root, "why"), "update the Sims addon") && !strings.Contains(str(root, "why"), "Update the Sims addon") {
			t.Fatalf("%d: %v", i, root)
		}
	}
	n := len(s.a.j.of("sims"))
	s.saved = 0
	s.step()
	if len(s.a.j.of("sims")) != n {
		t.Error("answered twice")
	}
}

func TestWithLists(t *testing.T) {
	got := withLists(readLua(`A = { ["x"] = { { ["id"] = 1 }, [3] = { 5, 6 } }, ["y"] = { }, ["z"] = { [0] = 1 } }`, "A"))
	if want := (obj{"x": list{obj{"id": 1.0}, nil, list{5.0, 6.0}}, "y": obj{}, "z": obj{"0": 1.0}}); !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestSimsPage(t *testing.T) {
	s, _, _ := simsAt(t)
	addon(s)
	s.step()
	in := s.v.own(s.v.pack.spec("SpecDpsPriest"), 0, 1000)
	if str(in, "talents") != "1" || num(arr(in, "gear")[0], "enchant") != 3 || num(in, "fights") != 1000 {
		t.Errorf("its own setup: %v", in)
	}
	in["race"] = "Human"
	req, left, g, err := s.v.job(in, 9)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || str(req, "seed") != "9" || str(req, "race") != "Human" || len(arr(req, "knows")) != 2 {
		t.Errorf("%v, left out %v", req, left)
	}
	if err := g.call("lost", &obj{}); err == nil {
		t.Error("waited for what never comes")
	}
	if err := g.call("nothing", &obj{}); err == nil {
		t.Error("called what isn't there")
	}
	for k, v := range map[string]string{"race": "Murloc", "talents": "9-9", "spec": "SpecHolyPaladin"} {
		x := copyOf(in)
		x[k] = v
		if _, _, _, err := s.v.job(x, 1); err == nil {
			t.Errorf("%s %v went through", k, v)
		}
	}
	for _, bad := range [][]byte{nil, []byte("x"), littlePack("v9.9.9"), littlePack("v1.0.1")[:200]} {
		if _, err := readPack(bad, "v1.0.1"); err == nil {
			t.Error("a broken page was used")
		}
	}
}

// SIMS=1 go test -run TestRealSims -v: with WoWSims' real simulator, from GitHub. SIMSDIR: a folder that has it already
func TestRealSims(t *testing.T) {
	if os.Getenv("SIMS") == "" {
		t.Skip()
	}
	s, _, phone := simsAt(t)
	s.net, s.try = newSimsNet(), s.proof
	if at := os.Getenv("SIMSDIR"); at != "" {
		s.base = at
	}
	addon(s)
	s.step()
	defer s.srv.stop()
	if s.v == nil {
		t.Fatal(s.why)
	}
	phone(`{ ["id"] = 5, ["setup"] = { ["spec"] = "SpecRogue", ["class"] = "ROGUE", ["race"] = "Human", ["talents"] = "005320011-320003-025210231321101151", ["gear"] = { { ["id"] = 16707, ["enchant"] = 2543 } }, ["fights"] = 1000 } }`)
	s.step()
	root := readLua(written(s, simsNew+"3"), simsNew)
	if str(root, "state") != "done" || num(root, "dps") < 15 {
		t.Fatal(str(root, "state"), str(root, "why"), num(root, "dps"))
	}
	for _, x := range arr(s.v.pack.lists, "specs") { // what each spec starts with: what did the damage has to add up
		key := str(x, "key")
		req, left, g, err := s.v.job(s.v.own(x.(obj), -1, 500), 7)
		if err != nil || len(left) > 0 {
			t.Error(key, err, left)
			continue
		}
		res, stats, err := s.srv.sim(s.v, req, nil)
		if err != nil {
			t.Error(key, err)
			continue
		}
		out, err := s.v.result(res, stats, req, g)
		if err != nil {
			t.Error(key, err)
			continue
		}
		sum := 0.0
		for _, d := range arr(out, "damage") {
			sum += num(d, "dps")
		}
		if dps := num(out, "dps"); dps < 100 || math.Abs(sum-dps) > dps*.01 {
			t.Errorf("%s: %.1f DPS, its parts come to %.1f", key, dps, sum)
		}
		t.Logf("%s %.1f", key, num(out, "dps"))
	}
}
