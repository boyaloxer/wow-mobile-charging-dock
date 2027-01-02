// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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

// a GitHub of its own, with a small WoWSims in it
type fakeHub struct {
	*httptest.Server
	tag    string
	break_ string // "sums", "db", "presets"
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
		if r.URL.Path == "/releases/latest/download/checksums.txt" {
			http.Redirect(w, r, h.URL+"/releases/download/"+h.tag+"/checksums.txt", 302)
			return
		}
		at := "/releases/download/" + h.tag + "/"
		name := fmt.Sprintf("wowsimforever_%s_%s.zip", runtime.GOOS, runtime.GOARCH)
		file := strings.TrimPrefix(r.URL.Path, "/"+h.tag+"/")
		switch {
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
			fmt.Fprint(w, `enum Stat { StatStrength = 0; StatBlockValue = 1; StatArmor = 2; } enum Race { RaceUnknown = 0; RaceHuman = 4; } enum Profession { ProfessionUnknown = 0; Enchanting = 3; } message ConsumesSpec { int32 food_id = 5; repeated int32 elixir_ids = 6; }`)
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
				c = append(c, fmt.Sprintf(`{"id":%d,"name":"Food %d","type":%d,"effectIds":[1]}`, 5000+n, n, n%13))
			}
			fmt.Fprintf(w, `{"items":[%s],"enchants":[%s],"consumables":[%s],"zones":[{"id":1,"name":"The Pit"}],"npcs":[{"id":2,"name":"Old Bones"}],"encounters":[{"path":"Default/Raid Target","targets":[{"target":{"name":"Raid Target","level":63,"stats":[0,0,100]}}]}],"spellEffects":[{"id":1}]}`, strings.Join(i, ","), strings.Join(e, ","), strings.Join(c, ","))
		case file == "ui/sim/talents/trees/rogue.json":
			fmt.Fprint(w, `[{"name":"A","talents":[{"fieldName":"x","fancyName":"X","location":{"rowIdx":0,"colIdx":0},"spellId":1,"maxPoints":3}]},{"name":"B","talents":[]},{"name":"C","talents":[]}]`)
		case file == "ui/sim/constants/other.ts":
			fmt.Fprint(w, "export const CURRENT_PHASE = Phase.Phase2;")
		case file == "ui/features/settings/model/consumables_auto_gen.ts":
			fmt.Fprint(w, "export const GoodFood = { id: 5001 };\nexport const Elixir = { id: 5002 };\n")
		case file == rogueAt+"apls/default.apl.json":
			fmt.Fprint(w, `{"type":"TypeAPL","priorityList":[{"action":{"castSpell":{"spellId":{"spellId":11281,"rank":8}}}}],"valueVariables":[{"name":"Use Backstab","value":{"const":{"val":"true"}}},{"name":"Other","value":{}}]}`)
		case file == rogueAt+"spec.ts":
			fmt.Fprint(w, "gear: Presets.ONE_GEAR.gear,\nsimpleRotation: Presets.ROT,\nconsumables: Presets.FoodB,\ntalents: Presets.T1.data,\nraidBuffs: RaidBuffs.create({\n\tmarkOfTheWild: true,\n\tbattleShout: 1, // Rank 6\n}),\nindividualBuffs: IndividualBuffs.create({ a: true }),\ndebuffs: Debuffs.create({ b: 2 }),\n")
		case file == rogueAt+"presets.ts" && h.break_ != "presets":
			fmt.Fprint(w, "import One from './gear_sets/one.gear.json';\n//import Two from './gear_sets/two.gear.json';\nexport const T1 = PresetUtils.makePresetTalents('Talents one', '3-1-5');\nexport const ROT = RogueRotation.create({\n\tuseBackstab: false,\n});\nexport const ONE_GEAR = PresetUtils.makePresetGear('BiS', One, { group: 'Sword' });\nexport const FoodA = ConsumesSpec.create({\n\tfoodId: Consumables.GoodFood.id,\n\telixirIds: [Consumables.Elixir.id],\n});\nexport const FoodB = ConsumesSpec.create({\n\t...FoodA,\n\tfoodId: 5003,\n});\nconst SET = {\n\tname: 'x',\n\tconsumables: FoodB,\n};\nexport const B1 = PresetUtils.makePresetBuild('Pre-raid', {\n\tgroup: 'Sword things',\n\ttalents: T1,\n\trotation: ROT,\n\tgear: ONE_GEAR,\n\tsettings: SET,\n});\n")
		case file == rogueAt+"presets.ts":
			fmt.Fprint(w, "// moved")
		case file == rogueAt+"gear_sets/one.gear.json":
			fmt.Fprint(w, `{"items":[`+strings.Repeat(`{"id":12,"enchant":3},`, 16)+`{"id":12}]}`)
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
	a.sims.net.web, a.sims.net.raw = h.URL, h.URL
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
	for _, want := range []string{"WoWMobile_SimsData = {", `version="1.0.1"`, "phase=2", `The Pit, Old Bones`, `{name="Talents one",text="3-1-5"}`, `group="Sword things"`, "foodId=5003", "elixirIds={5002}", "battleShout=1", `\n`} {
		if !strings.Contains(data, want) {
			t.Errorf("the lists are without %s", want)
		}
	}
	if strings.Contains(data, "|") || strings.Contains(data, `\"`) {
		t.Error("a name could end its text")
	}
	if root := readLua(data, simsData); root == nil || str(root, "rogue", "builds", "1", "name") != "Pre-raid" {
		t.Error("the lists aren't Lua")
	}
	// a new one that doesn't work: the old one stays, and the new one isn't tried again and again
	for i, broken := range []string{"db", "presets", "test"} {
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
		if str(root, "id") != "77" || str(root, "state") != "failed" || !strings.Contains(str(root, "why"), "rogues") {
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

func TestSimsJob(t *testing.T) {
	s, _, _ := simsAt(t)
	addon(s)
	s.step()
	gear := list{}
	for i := 0; i < 17; i++ {
		gear = append(gear, obj{})
	}
	gear[0], gear[10], gear[11] = obj{"id": 99999.0, "name": "Brand New Hat"}, obj{"id": 10.0, "enchant": 3.0}, obj{"id": 22.0, "enchant": 77.0}
	in := obj{"class": "ROGUE", "race": "Human", "talents": "3-1-5", "gear": gear, "rotation": obj{"useBackstab": false, "useBackstabRank9": true}, "consumables": obj{"foodId": 5003.0, "elixirIds": list{5002.0, 4.0}, "nonsense": 5.0}, "fights": 1e9, "fight": obj{"duration": 1.0, "targets": 3.0, "armor": 50.0}, "raidBuffs": obj{"x": true, "y": "text"}}
	req, left, err := s.v.job(in, 9)
	if err != nil {
		t.Fatal(err)
	}
	p := arr(nth(arr(req, "raid", "parties"), 0), "players")[0]
	if len(left) != 1 || left[0] != "Brand New Hat" {
		t.Errorf("left out %v", left)
	}
	if e := arr(p, "equipment", "items"); dig(e[10], "enchant") != nil {
		t.Error("a ring enchant without Enchanting")
	}
	if c, _ := dig(p, "consumables").(obj); c["foodId"] != 5003.0 || len(c["elixirIds"].(list)) != 1 || c["nonsense"] != nil {
		t.Errorf("consumables %v", c)
	}
	if num(req, "simOptions", "iterations") != 100000 || num(req, "encounter", "duration") != 10 || len(arr(req, "encounter", "targets")) != 3 {
		t.Error("the limits aren't kept")
	}
	if b, _ := dig(req, "raid", "buffs").(obj); len(b) != 1 {
		t.Errorf("buffs %v", b)
	}
	r, _ := dig(p, "rotation").(obj)
	if x := fmt.Sprint(r); !strings.Contains(x, "25300") || strings.Contains(x, "11281") || str(arr(r, "valueVariables")[0], "value", "const", "val") != "false" {
		t.Errorf("rotation %v", x)
	}
	if fmt.Sprint(s.v.rogue.rotation) == fmt.Sprint(r) || !strings.Contains(fmt.Sprint(s.v.rogue.rotation), "11281") {
		t.Error("the rotation itself was changed")
	}
	in["professions"] = list{"Enchanting"}
	req, left, _ = s.v.job(in, 9)
	if e := arr(nth(arr(nth(arr(req, "raid", "parties"), 0), "players"), 0), "equipment", "items"); num(e[10], "enchant") != 3 || len(left) != 2 {
		t.Errorf("with Enchanting: %v %v", e[10], left)
	}
	for k, v := range map[string]any{"race": "Murloc", "talents": "9-9", "class": "MAGE"} {
		x := copyOf(in)
		x[k] = v
		if _, _, err := s.v.job(x, 1); err == nil {
			t.Errorf("%s %v went through", k, v)
		}
	}
}

// SIMS=1 go test -run TestRealSims: with WoWSims' real simulator, from GitHub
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
	phone(`{ ["id"] = 5, ["setup"] = { ["class"] = "ROGUE", ["race"] = "Human", ["talents"] = "005320011-320003-025210231321101151", ["gear"] = { { ["id"] = 16707, ["enchant"] = 2543 } }, ["fights"] = 1000 } }`)
	s.step()
	root := readLua(written(s, simsNew+"3"), simsNew)
	if str(root, "state") != "done" || num(root, "dps") < 15 {
		t.Fatal(str(root, "state"), str(root, "why"), num(root, "dps"))
	}
	t.Log(num(root, "dps"), str(root, "damage", "1", "name"), num(root, "took"))
}
