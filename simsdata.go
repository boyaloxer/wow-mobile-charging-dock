// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// What WoWSims knows, made ready: its items for the phone, its ready-made presets, and out of what the phone asks for the job for the simulator,
// the same one that WoWSims' own page would send.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type simsDB struct {
	raw                                                  obj
	items, enchants, suffixes, consumes, spells, effects map[int]obj
	zones, npcs, factions                                map[int]obj
	byEffect                                             map[int]list // one effect can be several enchants
	points                                               map[int]obj
}

func nth(l list, i int) any {
	if i < len(l) {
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

// ---- who may wear what (as WoWSims has it)
const rogueClass = 4

var rogueWeapons = map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true, 9: true} // axes, daggers, fists, maces, held in the off hand, swords
var rogueRanged = map[int]bool{1: true, 2: true, 3: true, 4: true}                    // bows, crossbows, guns, thrown

func allowed(o obj, class int) bool {
	l := arr(o, "classAllowlist")
	for _, c := range l {
		if c == float64(class) {
			return true
		}
	}
	return len(l) == 0
}
func wearable(i obj) bool {
	if !allowed(i, rogueClass) {
		return false
	}
	switch t := int(num(i, "type")); t {
	case 0:
		return false
	case 11, 12:
		return true
	case 13:
		return rogueWeapons[int(num(i, "weaponType"))] && num(i, "handType") != 4
	case 14:
		return rogueRanged[int(num(i, "rangedWeaponType"))]
	}
	return num(i, "armorType") <= 2 // cloth and leather
}

// ---- the rogue's own pages: presets and rotation
type simsSpec struct {
	talents  []simsTalents
	gear     []simsGear
	builds   []simsBuild
	rotation obj
	tree     list
	defaults obj // raidBuffs, individualBuffs, debuffs, consumables
	phase    int
}
type simsTalents struct{ key, name, text string }
type simsGear struct {
	key, name, group string
	items            list
}
type simsBuild struct {
	name, group, talents, gear string
	rotation, consumables      obj
}

var lineComment = regexp.MustCompile(`(?m)^\s*//.*$|\s//\s.*$`)

func noComments(s string) string { return lineComment.ReplaceAllString(s, "") }

var (
	tsTalents  = regexp.MustCompile(`export const (\w+) = PresetUtils\.makePresetTalents\(\s*'([^']+)',\s*'([\d-]+)'`)
	tsGear     = regexp.MustCompile(`export const (\w+) = PresetUtils\.makePresetGear\(\s*'([^']+)',\s*(\w+)(?:,\s*\{\s*group: '([^']+)')?`)
	tsRotation = regexp.MustCompile(`(?s)export const (\w+) = (?:PresetUtils\.makePresetSimpleRotation\(.*?)?(?:RogueRotation\.create\(\{(.*?)\}\)|(\w+)\s*\);)`)
	tsBuild    = regexp.MustCompile(`(?s)export const \w+ = PresetUtils\.makePresetBuild\(\s*'([^']+)',\s*\{(.*?)\n\}\);`)
	tsConsumes = regexp.MustCompile(`(?s)const (\w+) = ConsumesSpec\.create\(\{(.*?)\n\}\);`)
	tsSettings = regexp.MustCompile(`(?s)const (\w+) = \{[^{}]*?consumables: (\w+)[^{}]*\}`)
	tsPair     = regexp.MustCompile(`(\w+):\s*(?:'([^']*)'|(\[[^\]]*\])|([\w.]+))`)
	tsID       = regexp.MustCompile(`export const (\w+) = \{ id: (\d+)`)
	tsPhase    = regexp.MustCompile(`CURRENT_PHASE = Phase\.Phase(\d+)`)
)

func tsValue(v string, ids map[string]float64) any {
	v = strings.TrimSuffix(strings.TrimPrefix(v, "Consumables."), ".id")
	if v == "true" || v == "false" {
		return v == "true"
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		return n
	}
	if n, ok := ids[v]; ok {
		return n
	}
	return nil
}
func tsObject(s string, ids map[string]float64) obj {
	o := obj{}
	for _, m := range tsPair.FindAllStringSubmatch(s, -1) {
		if m[3] != "" {
			l := list{}
			for _, x := range strings.Split(strings.Trim(m[3], "[]"), ",") {
				if n := tsValue(strings.TrimSpace(x), ids); n != nil {
					l = append(l, n)
				}
			}
			o[m[1]] = l
		} else if n := tsValue(m[4], ids); n != nil {
			o[m[1]] = n
		}
	}
	return o
}
func copyOf(o obj) obj {
	n := obj{}
	for k, v := range o {
		n[k] = v
	}
	return n
}

func readRogue(v *simsVersion) (*simsSpec, error) {
	read := func(f string) string {
		b, _ := os.ReadFile(filepath.Join(v.dir, filepath.FromSlash(f)))
		return noComments(strings.ReplaceAll(string(b), "\r", ""))
	}
	s := &simsSpec{defaults: obj{}, phase: 1}
	if err := readJSON(filepath.Join(v.dir, filepath.FromSlash(rogueAt+"apls/default.apl.json")), &s.rotation); err != nil {
		return nil, err
	}
	if len(arr(s.rotation, "priorityList")) == 0 {
		return nil, errors.New("WoWSims' rotation for rogues is empty")
	}
	var trees list
	if err := readJSON(filepath.Join(v.dir, "ui", "sim", "talents", "trees", "rogue.json"), &trees); err != nil || len(trees) != 3 {
		return nil, errors.New("WoWSims' talents for rogues couldn't be read")
	}
	s.tree = trees
	if m := tsPhase.FindStringSubmatch(read("ui/sim/constants/other.ts")); m != nil {
		s.phase, _ = strconv.Atoi(m[1])
	}
	ids := map[string]float64{}
	for _, m := range tsID.FindAllStringSubmatch(read("ui/features/settings/model/consumables_auto_gen.ts"), -1) {
		ids[m[1]], _ = strconv.ParseFloat(m[2], 64)
	}
	text := read(rogueAt + "presets.ts")
	files := map[string]string{}
	for _, m := range tsImport.FindAllStringSubmatch(text, -1) {
		files[m[1]] = m[2]
	}
	for _, m := range tsTalents.FindAllStringSubmatch(text, -1) {
		s.talents = append(s.talents, simsTalents{m[1], m[2], m[3]})
	}
	for _, m := range tsGear.FindAllStringSubmatch(text, -1) {
		var g struct{ Items list }
		if f := files[m[3]]; f != "" && !strings.Contains(f, "..") && readJSON(filepath.Join(v.dir, filepath.FromSlash(rogueAt+f)), &g) == nil && len(g.Items) == 17 {
			s.gear = append(s.gear, simsGear{m[1], m[2], m[4], g.Items})
		}
	}
	rotations, consumes, settings := map[string]obj{}, map[string]obj{}, map[string]obj{}
	for _, m := range tsRotation.FindAllStringSubmatch(text, -1) {
		if m[2] != "" {
			rotations[m[1]] = tsObject(m[2], ids)
		} else if r := rotations[m[3]]; r != nil {
			rotations[m[1]] = r
		}
	}
	for _, m := range tsConsumes.FindAllStringSubmatch(text, -1) {
		c := tsObject(m[2], ids)
		for k, x := range consumes {
			if strings.Contains(m[2], "..."+k+",") {
				all := copyOf(x)
				for f, n := range c {
					all[f] = n
				}
				c = all
			}
		}
		consumes[m[1]] = c
	}
	for _, m := range tsSettings.FindAllStringSubmatch(text, -1) {
		settings[m[1]] = consumes[m[2]]
	}
	for _, m := range tsBuild.FindAllStringSubmatch(text, -1) {
		b := simsBuild{name: m[1]}
		for _, p := range tsPair.FindAllStringSubmatch(m[2], -1) {
			switch p[1] {
			case "group":
				b.group = p[2]
			case "talents":
				b.talents = p[4]
			case "gear":
				b.gear = p[4]
			case "rotation":
				b.rotation = rotations[p[4]]
			case "settings":
				b.consumables = settings[p[4]]
			}
		}
		if s.talentsOf(b.talents) != "" && s.gearOf(b.gear) != nil && b.rotation != nil && b.consumables != nil {
			s.builds = append(s.builds, b)
		}
	}
	page := read(rogueAt + "spec.ts")
	for _, k := range []string{"RaidBuffs", "IndividualBuffs", "Debuffs", "PartyBuffs"} {
		if m := regexp.MustCompile(`(?s)` + k + `\.create\(\{(.*?)\}\)`).FindStringSubmatch(page); m != nil {
			s.defaults[strings.ToLower(k[:1])+k[1:]] = tsObject(m[1], ids)
		}
	}
	if m := regexp.MustCompile(`consumables: Presets\.(\w+)`).FindStringSubmatch(page); m != nil && consumes[m[1]] != nil {
		s.defaults["consumables"] = consumes[m[1]]
	}
	if m := regexp.MustCompile(`simpleRotation: Presets\.(\w+)`).FindStringSubmatch(page); m != nil && rotations[m[1]] != nil {
		s.defaults["rotation"] = rotations[m[1]]
	}
	if m := regexp.MustCompile(`talents: Presets\.(\w+)\.data`).FindStringSubmatch(page); m != nil {
		s.defaults["talents"] = s.talentsOf(m[1])
	}
	if m := regexp.MustCompile(`gear: Presets\.(\w+)\.gear`).FindStringSubmatch(page); m != nil && s.gearOf(m[1]) != nil {
		s.defaults["gear"] = s.gearOf(m[1])
	}
	for _, k := range []string{"raidBuffs", "individualBuffs", "debuffs", "consumables", "rotation", "talents", "gear"} {
		if s.defaults[k] == nil || s.defaults[k] == "" {
			return nil, errors.New("WoWSims' presets for rogues look different now (" + k + ")")
		}
	}
	if len(s.gear) == 0 || len(s.talents) == 0 || len(s.builds) == 0 {
		return nil, errors.New("WoWSims' presets for rogues look different now")
	}
	return s, nil
}
func (s *simsSpec) talentsOf(key string) string {
	for _, t := range s.talents {
		if t.key == key {
			return t.text
		}
	}
	return ""
}
func (s *simsSpec) gearOf(key string) list {
	for _, g := range s.gear {
		if g.key == key {
			return g.items
		}
	}
	return nil
}

// ---- the job for the simulator
func noRank(v any, swap map[float64]float64) any { // WoWSims' withSpellIds
	switch x := v.(type) {
	case list:
		l := make(list, len(x))
		for i, e := range x {
			l[i] = noRank(e, swap)
		}
		return l
	case obj:
		if n, ok := x["spellId"].(float64); ok {
			if to := swap[n]; to != 0 && x["tag"] != -1.0 {
				c := copyOf(x)
				c["spellId"] = to
				delete(c, "rank")
				return c
			}
			return x
		}
		c := obj{}
		for k, e := range x {
			c[k] = noRank(e, swap)
		}
		return c
	}
	return v
}

var rogueRotation = map[string]string{"useSliceAndDice": "Use Slice and Dice", "startInStealth": "Start In Stealth", "useBackstab": "Use Backstab", "useExposeArmor": "Use Expose Armor"}

func (s *simsSpec) rotationFor(simple obj) obj {
	swap := map[float64]float64{}
	if simple["useBackstabRank9"] == true {
		swap[11281] = 25300
	}
	if simple["useEviscerateRank9"] == true {
		swap[11300] = 31016
	}
	r := copyOf(s.rotation)
	if len(swap) > 0 {
		r = noRank(r, swap).(obj)
	}
	const5 := map[string]any{}
	for k, name := range rogueRotation {
		const5[name] = fmt.Sprint(simple[k] == true)
	}
	vars := list{}
	for _, x := range arr(r, "valueVariables") {
		if v, ok := const5[str(x, "name")]; ok {
			x = obj{"name": str(x, "name"), "value": obj{"const": obj{"val": v}}}
		}
		vars = append(vars, x)
	}
	r["valueVariables"] = vars
	r["type"] = "TypeAPL"
	return r
}

var simsRaces = map[string]string{"Human": "RaceHuman", "Dwarf": "RaceDwarf", "NightElf": "RaceNightElf", "Gnome": "RaceGnome", "Orc": "RaceOrc", "Scourge": "RaceUndead", "Undead": "RaceUndead", "Troll": "RaceTroll", "Tauren": "RaceTauren", "BloodElf": "RaceBloodElf",
	"HighOrderSkyborne": "RaceHighOrderSkyborne", "WindshaperSkyborne": "RaceWindshaperSkyborne"}
var talentText = regexp.MustCompile(`^[0-5]*(-[0-5]*){0,2}$`)

func clamp(v, lo, hi, none float64) float64 {
	if v == 0 {
		v = none
	}
	return max(lo, min(hi, v))
}
func flat(v any) obj { // only plain values go on to the simulator
	o, _ := v.(obj)
	n := obj{}
	for k, x := range o {
		switch x.(type) {
		case float64, bool:
			n[k] = x
		}
	}
	return n
}

// the phone's wish, as WoWSims' page would put it. Also what had to be left out.
func (v *simsVersion) job(in obj, seed int64) (obj, []string, error) {
	d, left := v.db, []string{}
	if c := str(in, "class"); c != "ROGUE" {
		return nil, nil, errors.New("only rogues can be simulated so far")
	}
	race := simsRaces[str(in, "race")]
	if race == "" || v.pb.enums["Race"][race] == 0 {
		return nil, nil, fmt.Errorf("WoWSims doesn't know the race %q", str(in, "race"))
	}
	if !talentText.MatchString(str(in, "talents")) {
		return nil, nil, errors.New("the talents couldn't be read")
	}
	var profs []string
	for _, p := range arr(in, "professions") {
		if n, _ := p.(string); n != "" && v.pb.enums["Profession"][n] > 0 && len(profs) < 2 {
			profs = append(profs, n)
		}
	}
	skill := func(n float64) bool { // does the player have the profession with this number
		for _, p := range profs {
			if float64(v.pb.enums["Profession"][p]) == n {
				return true
			}
		}
		return n == 0
	}
	// gear
	base, equipment := obj{"items": list{}, "enchants": list{}, "randomSuffixes": list{}, "itemEffectRandPropPoints": list{}, "consumables": list{}, "spellEffects": list{}}, list{}
	had := map[string]bool{}
	add := func(shelf string, key any, x any) {
		if k := fmt.Sprint(shelf, key); x != nil && !had[k] {
			had[k] = true
			base[shelf] = append(base[shelf].(list), x)
		}
	}
	gear := arr(in, "gear")
	for i := 0; i < 17; i++ {
		g, _ := nth(gear, i).(obj)
		n := int(num(g, "id"))
		item := d.items[n]
		if item == nil {
			if n != 0 {
				left = append(left, or(str(g, "name"), fmt.Sprintf("Item %d", n)).(string))
			}
			equipment = append(equipment, obj{})
			continue
		}
		e := obj{"id": float64(n)}
		add("items", n, item)
		if p := d.points[int(itemLevel(item))]; p != nil {
			add("itemEffectRandPropPoints", p["ilvl"], p)
		}
		if k := int(num(g, "enchant")); k != 0 && (i != 10 && i != 11 || skill(3)) { // (rings need Enchanting)
			if x := d.enchantOn(k, item); x != nil {
				e["enchant"] = float64(k)
				add("enchants", fmt.Sprint(k, x["type"], x["enchantType"]), x)
			} else {
				left = append(left, "The enchant on "+str(item, "name"))
			}
		}
		if k := int(num(g, "suffix")); k != 0 {
			if x := d.suffixes[k]; x != nil {
				e["randomSuffix"] = float64(k)
				add("randomSuffixes", k, x)
			} else {
				left = append(left, "The bonus of "+str(item, "name"))
			}
		}
		equipment = append(equipment, e)
	}
	// consumables
	can := func(c obj) bool {
		races := arr(c, "raceAllowlist")
		ok := len(races) == 0
		for _, r := range races {
			ok = ok || r == float64(v.pb.enums["Race"][race])
		}
		return ok && allowed(c, rogueClass) && skill(num(c, "requiredProfession"))
	}
	cons := obj{}
	take := func(n float64) bool {
		c := d.consumes[int(n)]
		if c == nil || !can(c) {
			return false
		}
		add("consumables", n, c)
		for _, e := range arr(c, "effectIds") {
			k, _ := e.(float64)
			if x := d.effects[int(k)]; x != nil {
				add("spellEffects", k, x)
			}
		}
		return true
	}
	pots, conj := list{}, list{}
	for _, x := range arr(d.raw, "consumables") {
		if t := num(x, "type"); t == 1 || t == 12 {
			if c := x.(obj); can(c) {
				if t == 1 {
					pots = append(pots, c["id"])
				} else {
					conj = append(conj, c["id"])
				}
				take(num(c, "id"))
			}
		}
	}
	cons["potions"], cons["conjuredItems"] = pots, conj
	picked, _ := in["consumables"].(obj)
	known := v.pb.messages["ConsumesSpec"]
	for k, x := range picked {
		if known.byName[k] == nil {
			continue
		}
		switch y := x.(type) {
		case float64:
			if y != 0 && take(y) {
				cons[k] = y
			}
		case list:
			l := list{}
			for _, n := range y {
				if f, ok := n.(float64); ok && take(f) {
					l = append(l, f)
				}
			}
			cons[k] = l
		}
	}
	// who stands there, and for how long
	fight, _ := in["fight"].(obj)
	var target obj
	path := or(str(fight, "preset"), "Default/Raid Target").(string)
	targets := list{}
	for _, e := range arr(d.raw, "encounters") {
		if str(e, "path") == path {
			for _, t := range arr(e, "targets") {
				if x, _ := dig(t, "target").(obj); x != nil {
					x = copyOf(x)
					targets = append(targets, x)
				}
			}
		}
	}
	if len(targets) == 0 {
		return nil, nil, errors.New("WoWSims doesn't have this encounter any more")
	}
	target = targets[0].(obj)
	stats := append(list{}, arr(target, "stats")...)
	block, armor := v.pb.enums["Stat"]["StatBlockValue"], v.pb.enums["Stat"]["StatArmor"]
	if path == "Default/Raid Target" && block > 0 && len(stats) > block {
		stats[block] = 54.0 // (the block value that WoWSims' page gives it)
		target["stats"] = stats
	}
	if len(targets) == 1 {
		if l := num(fight, "level"); l >= 55 && l <= 63 {
			target["level"] = l
		}
		if t := num(fight, "mobType"); t > 0 && t <= 8 {
			target["mobType"] = t
		}
		if a, ok := dig(fight, "armor").(float64); ok && armor > 0 && len(stats) > armor {
			stats[armor] = max(0, min(20000, a))
			target["stats"] = stats
		}
		for i := 1; i < int(clamp(num(fight, "targets"), 1, 20, 1)); i++ {
			targets = append(targets, copyOf(target))
		}
	}
	encounter := obj{"apiVersion": 5.0, "duration": clamp(num(fight, "duration"), 10, 1800, 180), "durationVariation": 5.0, "executeProportion20": .2, "executeProportion35": .35, "targets": targets, "zoneId": 16597.0}
	if x, ok := dig(fight, "variation").(float64); ok {
		encounter["durationVariation"] = clamp(x, 0, 600, 0)
	}
	if x, ok := dig(fight, "execute20").(float64); ok {
		encounter["executeProportion20"] = clamp(x, 0, 1, 0)
	}
	if x, ok := dig(fight, "execute35").(float64); ok {
		encounter["executeProportion35"] = clamp(x, 0, 1, 0)
	}
	encounter["areaTypes"] = or(dig(d.zones[16597], "areaTypes"), list{})
	rotation, _ := in["rotation"].(obj)
	player := obj{"apiVersion": 5.0, "name": "Player", "race": race, "class": "ClassRogue", "equipment": obj{"items": equipment}, "consumables": cons, "buffs": flat(in["individualBuffs"]), "rogue": obj{"options": obj{"classOptions": obj{}}},
		"talentsString": str(in, "talents"), "cooldowns": obj{}, "reactionTimeMs": 150.0, "reactionTimeMaxMs": 350.0, "distanceFromTarget": 5.0, "healingModel": obj{}, "rotation": v.rogue.rotationFor(rotation), "database": base}
	if in["inFront"] == true {
		player["inFrontOfTarget"] = true
	}
	for i, p := range profs {
		player[fmt.Sprintf("profession%d", i+1)] = p
	}
	// who buffs with an item brings it along
	for _, x := range []struct {
		on  any
		ids map[float64]float64
	}{{dig(in, "debuffs", "punctureArmor"), map[float64]float64{1: 13204, 2: 13286, 3: 9485}}, {dig(in, "debuffs", "thunderfury"), map[float64]float64{1: 19019}}} {
		n, _ := x.on.(float64)
		if x.on == true {
			n = 1
		}
		if i := d.items[int(x.ids[n])]; i != nil {
			add("items", i["id"], i)
		}
	}
	empty := func() list { return list{obj{}, obj{}, obj{}, obj{}, obj{}} }
	parties := list{obj{"players": append(list{player}, empty()[1:]...), "buffs": flat(in["partyBuffs"])}}
	for i := 1; i < 5; i++ {
		parties = append(parties, obj{"players": empty(), "buffs": obj{}})
	}
	raid := obj{"parties": parties, "numActiveParties": 5.0, "buffs": flat(in["raidBuffs"]), "debuffs": flat(in["debuffs"])}
	fights := clamp(num(in, "fights"), 100, 100000, 12500)
	return obj{"type": "SimTypeIndividual", "raid": raid, "encounter": encounter, "simOptions": obj{"iterations": fights, "randomSeed": strconv.FormatInt(seed, 10), "debugFirstIteration": true}}, left, nil
}

func hasType(e obj, t float64) bool {
	if num(e, "type") == t {
		return true
	}
	for _, x := range arr(e, "extraTypes") {
		if x == t {
			return true
		}
	}
	return false
}
func enchantFits(e, i obj) bool { // (WoWSims' enchantAppliesToItem)
	t, kind, weapon, ranged := num(i, "type"), num(e, "enchantType"), num(i, "weaponType"), num(i, "rangedWeaponType")
	switch {
	case !hasType(e, t), !allowed(e, rogueClass):
		return false
	case kind == 1 && num(i, "handType") != 4, kind == 4 && weapon != 8, kind == 2 && weapon != 7, (kind == 5) != (weapon == 5), weapon == 7 && kind != 2:
		return false
	case num(e, "type") == 14 && (ranged < 1 || ranged > 3), ranged != 5 && ranged > 0 && num(e, "type") != 14:
		return false
	}
	return true
}
func (d *simsDB) enchantOn(effect int, item obj) obj {
	for _, e := range d.byEffect[effect] {
		if enchantFits(e.(obj), item) {
			return e.(obj)
		}
	}
	return nil
}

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

func (v *simsVersion) lists() obj {
	d := v.db
	items := map[int][]obj{}
	for _, x := range arr(d.raw, "items") {
		if i, _ := x.(obj); i != nil && wearable(i) {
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
		for _, i := range l { // id;name;level;quality;needs level;phase;hand;weapon;side;kind of source;source;suffixes
			from, kind := d.source(i)
			suffixes := []string{}
			for _, s := range arr(i, "randomSuffixOptions") {
				if f, ok := s.(float64); ok && d.suffixes[int(f)] != nil {
					suffixes = append(suffixes, whole(f))
				}
			}
			fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s\n", whole(num(i, "id")), unsafeText.Replace(str(i, "name")), whole(itemLevel(i)), whole(num(i, "quality")), whole(num(i, "reqLvl")), whole(num(i, "phase")), whole(num(i, "handType")), whole(num(i, "weaponType")+num(i, "rangedWeaponType")), whole(num(i, "factionRestriction")), kind, unsafeText.Replace(from), strings.Join(suffixes, ","))
		}
		out[strconv.Itoa(t)] = rowsText(b.String())
	}
	b := strings.Builder{}
	for _, x := range arr(d.raw, "enchants") { // effect;name;types;kind;quality;phase;icon;needs level;item;spell;source
		e, _ := x.(obj)
		if e == nil || !allowed(e, rogueClass) || num(e, "enchantType") == 2 || num(e, "enchantType") == 1 || num(e, "enchantType") == 4 {
			continue
		}
		types := []string{whole(num(e, "type"))}
		for _, t := range arr(e, "extraTypes") {
			types = append(types, whole(t.(float64)))
		}
		from, _ := d.source(e)
		fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s;%s;%s;%s;%s\n", whole(num(e, "effectId")), unsafeText.Replace(str(e, "name")), strings.Join(types, ","), whole(num(e, "enchantType")), whole(num(e, "quality")), whole(num(e, "phase")), str(e, "icon"), whole(num(e, "lvl")), whole(num(e, "itemId")), whole(num(e, "spellId")), unsafeText.Replace(from))
	}
	suffixes := obj{}
	for n, s := range d.suffixes {
		suffixes[strconv.Itoa(n)] = str(s, "name")
	}
	cons := strings.Builder{}
	for _, x := range arr(d.raw, "consumables") { // id;name;icon;type;level;profession;group
		if c, _ := x.(obj); c != nil && allowed(c, rogueClass) {
			fmt.Fprintf(&cons, "%s;%s;%s;%s;%s;%s;%s\n", whole(num(c, "id")), unsafeText.Replace(str(c, "name")), str(c, "icon"), whole(num(c, "type")), whole(num(c, "lvl")), whole(num(c, "requiredProfession")), unsafeText.Replace(str(c, "groupKey")))
		}
	}
	return obj{"v": 1.0, "version": strings.TrimPrefix(v.tag, "v"), "phase": float64(v.rogue.phase), "items": out, "enchants": rowsText(b.String()), "suffixes": suffixes, "consumables": rowsText(cons.String()), "encounters": v.encounters(), "rogue": v.rogue.lists(d)}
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

func gearList(items list) list { // { id, enchant, suffix } for each place
	l := list{}
	for _, g := range items {
		l = append(l, list{num(g, "id"), num(g, "enchant"), num(g, "randomSuffix")})
	}
	return l
}
func (s *simsSpec) lists(d *simsDB) obj {
	talents, gear, builds, trees := list{}, list{}, list{}, list{}
	for _, t := range s.talents {
		talents = append(talents, obj{"name": t.name, "text": t.text})
	}
	for _, g := range s.gear {
		gear = append(gear, obj{"name": g.name, "group": g.group, "gear": gearList(g.items)})
	}
	for _, b := range s.builds {
		builds = append(builds, obj{"name": b.name, "group": b.group, "talents": s.talentsOf(b.talents), "gear": gearList(s.gearOf(b.gear)), "rotation": b.rotation, "consumables": b.consumables})
	}
	for _, t := range s.tree {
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
		trees = append(trees, obj{"name": str(t, "name"), "talents": l})
	}
	def := copyOf(s.defaults)
	def["gear"] = gearList(s.defaults["gear"].(list))
	return obj{"talents": talents, "gear": gear, "builds": builds, "trees": trees, "defaults": def}
}
