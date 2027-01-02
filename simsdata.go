// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// What WoWSims knows, made ready for the phone: items, enchants, consumables, and for each spec its presets and options.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type simsDB struct {
	raw                                                            obj
	items, enchants, suffixes, consumes, spells, effects, pictures map[int]obj
	zones, npcs, factions                                          map[int]obj
	byEffect                                                       map[int]list // one effect can be several enchants
	points                                                         map[int]obj
}

func nth(l list, i int) any {
	if i >= 0 && i < len(l) {
		return l[i]
	}
	return nil
}
func byID(l list, key string) map[int]obj {
	m := make(map[int]obj, len(l))
	for _, x := range l {
		if o, ok := x.(obj); ok {
			m[int(num(o, key))] = o
		}
	}
	return m
}
func readSimsDB(file string) (*simsDB, error) {
	d := &simsDB{raw: obj{}}
	if err := readJSON(file, &d.raw); err != nil {
		return nil, err
	}
	d.items, d.enchants, d.suffixes = byID(arr(d.raw, "items"), "id"), byID(arr(d.raw, "enchants"), "effectId"), byID(arr(d.raw, "randomSuffixes"), "id")
	d.consumes, d.spells, d.effects = byID(arr(d.raw, "consumables"), "id"), byID(arr(d.raw, "spellIcons"), "id"), byID(arr(d.raw, "spellEffects"), "id")
	d.pictures = byID(arr(d.raw, "itemIcons"), "id")
	d.zones, d.npcs, d.factions = byID(arr(d.raw, "zones"), "id"), byID(arr(d.raw, "npcs"), "id"), byID(arr(d.raw, "factions"), "id")
	d.points, d.byEffect = byID(arr(d.raw, "itemEffectRandPropPoints"), "ilvl"), map[int]list{}
	for _, e := range arr(d.raw, "enchants") {
		k := int(num(e, "effectId"))
		d.byEffect[k] = append(d.byEffect[k], e)
	}
	if len(d.items) < 1000 || len(d.enchants) < 20 || len(d.consumes) < 50 || len(arr(d.raw, "encounters")) == 0 {
		return nil, errors.New("WoWSims' list of items looks different now")
	}
	return d, nil
}
func itemLevel(i obj) float64 {
	if l := num(i, "scalingOptions", "0", "ilvl"); l > 0 {
		return l
	}
	return num(i, "ilvl")
}

func copyOf(o obj) obj {
	n := obj{}
	for k, v := range o {
		n[k] = v
	}
	return n
}

var talentText = regexp.MustCompile(`^[0-5]*(-[0-5]*){0,2}$`)

// ---- the lists for the phone (WoWMobile_SimsData)
var simsProfessions = []string{"", "Alchemy", "Blacksmithing", "Enchanting", "Engineering", "Herbalism", "Inscription", "", "Leatherworking", "Mining", "Skinning", "Tailoring"}
var simsStanding = []string{"", "Hated", "Hostile", "Unfriendly", "Neutral", "Friendly", "Honored", "Revered", "Exalted"}

func (d *simsDB) source(o obj) (string, string) { // where it comes from, and of which kind that is
	l := arr(o, "sources")
	if len(l) == 0 {
		return "", ""
	}
	s, _ := l[0].(obj)
	zone := func(k string) string { return str(d.zones[int(num(s[k], "zoneId"))], "name") }
	join := func(a, b string) string {
		if a == "" || b == "" {
			return a + b
		}
		return a + ", " + b
	}
	text, kind := "", ""
	for k := range s {
		kind = k
	}
	switch kind {
	case "drop":
		who := or(str(s, "drop", "category"), str(d.npcs[int(num(s, "drop", "npcId"))], "name"), str(s, "drop", "otherName"))
		w, _ := who.(string)
		if w == "Multiple NPCs" {
			w = "several enemies"
		}
		text = join(zone("drop"), w)
	case "quest":
		text = join("Quest", str(s, "quest", "name"))
	case "soldBy":
		text = join("Sold by "+str(s, "soldBy", "npcName"), zone("soldBy"))
	case "crafted":
		if p := int(num(s, "crafted", "profession")); p > 0 && p < len(simsProfessions) {
			text = simsProfessions[p]
		}
	case "rep":
		text = str(d.factions[int(num(s, "rep", "repFactionId"))], "name")
		if r := int(num(s, "rep", "repLevel")); r > 0 && r < len(simsStanding) {
			text = join(text, simsStanding[r])
		}
	case "pvp":
		text = "PvP"
	case "trainer":
		text = join("Trainer", zone("trainer"))
	}
	if len(l) > 1 && kind != "pvp" {
		text += fmt.Sprintf(" and %d more", len(l)-1)
	}
	return text, kind
}

var unsafeText = strings.NewReplacer(";", ",", "\n", " ", "\r", "", "|", "")

func whole(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// for which classes a thing is, as a number: one bit for each, in the order of "classes"
func (v *simsVersion) who(o obj) int {
	l := arr(o, "classAllowlist")
	if len(l) == 0 {
		return 1<<len(arr(v.pack.lists, "classes")) - 1
	}
	m := 0
	for i, c := range arr(v.pack.lists, "classes") {
		name, _ := c.(string)
		for k, n := range v.pb.enums["Class"] {
			for _, x := range l {
				if strings.EqualFold(k, "Class"+name) && x == float64(n) {
					m |= 1 << i
				}
			}
		}
	}
	return m
}

func (v *simsVersion) lists() (obj, error) {
	d, from := v.db, v.pack.lists
	can, _ := from["items"].(obj) // (by their page's own rules)
	items := map[int][]obj{}
	for _, x := range arr(d.raw, "items") {
		if i, _ := x.(obj); i != nil && num(can, whole(num(i, "id"))) > 0 {
			t := int(num(i, "type"))
			items[t] = append(items[t], i)
		}
	}
	out := obj{}
	for t, l := range items {
		sort.Slice(l, func(a, b int) bool {
			x, y := itemLevel(l[a]), itemLevel(l[b])
			if x != y {
				return x > y
			}
			return str(l[a], "name") < str(l[b], "name")
		})
		b := strings.Builder{}
		for _, i := range l { // id;name;level;quality;needs level;phase;hand;weapon;side;kind of source;source;suffixes;classes
			from, kind := d.source(i)
			suffixes := []string{}
			for _, s := range arr(i, "randomSuffixOptions") {
				if f, ok := s.(float64); ok && d.suffixes[int(f)] != nil {
					suffixes = append(suffixes, whole(f))
				}
			}
			id := whole(num(i, "id"))
			fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s\n", id, unsafeText.Replace(str(i, "name")), whole(itemLevel(i)), whole(num(i, "quality")), whole(num(i, "reqLvl")), whole(num(i, "phase")), whole(num(i, "handType")), whole(num(i, "weaponType")+num(i, "rangedWeaponType")), whole(num(i, "factionRestriction")), kind, unsafeText.Replace(from), strings.Join(suffixes, ","), whole(num(can, id)))
		}
		out[strconv.Itoa(t)] = rowsText(b.String())
	}
	b := strings.Builder{}
	for _, x := range arr(d.raw, "enchants") { // effect;name;types;kind;quality;phase;icon;needs level;item;spell;source;classes;profession
		e, _ := x.(obj)
		if e == nil {
			continue
		}
		types := []string{whole(num(e, "type"))}
		for _, t := range arr(e, "extraTypes") {
			if f, ok := t.(float64); ok {
				types = append(types, whole(f))
			}
		}
		from, _ := d.source(e)
		fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%d;%s\n", whole(num(e, "effectId")), unsafeText.Replace(str(e, "name")), strings.Join(types, ","), whole(num(e, "enchantType")), whole(num(e, "quality")), whole(num(e, "phase")), str(e, "icon"), whole(num(e, "lvl")), whole(num(e, "itemId")), whole(num(e, "spellId")), unsafeText.Replace(from), v.who(e), whole(num(e, "requiredProfession")))
	}
	suffixes := obj{}
	for n, s := range d.suffixes {
		suffixes[strconv.Itoa(n)] = str(s, "name")
	}
	cons := strings.Builder{}
	for _, x := range arr(d.raw, "consumables") { // id;name;icon;type;level;profession;group;classes
		if c, _ := x.(obj); c != nil {
			fmt.Fprintf(&cons, "%s;%s;%s;%s;%s;%s;%s;%d\n", whole(num(c, "id")), unsafeText.Replace(str(c, "name")), str(c, "icon"), whole(num(c, "type")), whole(num(c, "lvl")), whole(num(c, "requiredProfession")), unsafeText.Replace(str(c, "groupKey")), v.who(c))
		}
	}
	// what belongs to one spec or class goes along as JSON in a text: the game reads only the player's own
	specs, trees := list{}, obj{}
	for _, x := range arr(from, "specs") {
		v.icons(x)
		t, err := json.Marshal(x)
		if err != nil {
			return nil, err
		}
		specs = append(specs, obj{"key": str(x, "key"), "class": str(x, "class"), "name": str(x, "name"), "tank": dig(x, "tank") == true, "data": jsonText(t)})
	}
	all, _ := from["trees"].(obj)
	for c, x := range all {
		t, err := json.Marshal(d.trees(x))
		if err != nil {
			return nil, err
		}
		trees[c] = jsonText(t)
	}
	return obj{"v": 2.0, "version": strings.TrimPrefix(v.tag, "v"), "phase": num(from, "phase"), "classes": from["classes"], "items": out, "enchants": rowsText(b.String()), "suffixes": suffixes, "consumables": rowsText(cons.String()), "encounters": v.encounters(), "specs": specs, "trees": trees}, nil
}

// puts WoWSims' picture beside every spell
func (v *simsVersion) icons(x any) {
	switch y := x.(type) {
	case list:
		for _, e := range y {
			v.icons(e)
		}
	case obj:
		if s := v.db.spells[int(num(y, "spell"))]; s != nil && num(y, "spell") > 0 {
			y["icon"] = str(s, "icon")
			if y["name"] == nil && y["label"] == nil {
				y["name"] = str(s, "name")
			}
		}
		if i := v.db.pictures[int(num(y, "item"))]; i != nil && num(y, "item") > 0 && y["name"] == nil && y["label"] == nil {
			y["name"] = str(i, "name")
		}
		for _, e := range y {
			v.icons(e)
		}
	}
}
func (d *simsDB) trees(x any) list {
	out := list{}
	l, _ := x.(list)
	for _, t := range l {
		l := list{}
		for _, x := range arr(t, "talents") {
			n := num(x, "spellId")
			e := obj{"field": str(x, "fieldName"), "row": num(x, "location", "rowIdx"), "col": num(x, "location", "colIdx"), "max": num(x, "maxPoints"), "spell": n, "def": num(x, "definitionId"), "name": str(x, "fancyName")}
			if i := d.spells[int(n)]; i != nil {
				e["icon"] = str(i, "icon")
			}
			if p, ok := dig(x, "prereqLocation").(obj); ok {
				e["needs"] = list{num(p, "rowIdx"), num(p, "colIdx")}
			}
			l = append(l, e)
		}
		out = append(out, obj{"name": str(t, "name"), "talents": l})
	}
	return out
}
func (v *simsVersion) encounters() list {
	l, armor := list{}, v.pb.enums["Stat"]["StatArmor"]
	for _, e := range arr(v.db.raw, "encounters") {
		p := str(e, "path")
		ts := arr(e, "targets")
		if p == "" || len(ts) == 0 {
			continue
		}
		o := obj{"path": p, "name": p[strings.LastIndex(p, "/")+1:], "targets": float64(len(ts)), "level": num(ts[0], "target", "level")}
		if s := arr(ts[0], "target", "stats"); len(s) > armor {
			o["armor"] = s[armor]
		}
		if t := num(ts[0], "target", "mobType"); t > 0 {
			o["mobType"] = t
		}
		l = append(l, o)
	}
	return l
}
