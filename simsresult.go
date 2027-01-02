// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// What came out of a sim, made small for the phone. Names that WoWSims' list doesn't have are left to the game, which knows its own spells and items.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// of an action: what it is called here. Ranks, and a finisher's combo points, are the same thing to a reader
type simsAction struct{ key, name, icon, pet string }

func (d *simsDB) action(v any) simsAction {
	if n := int(num(v, "spellId")); n != 0 {
		a := simsAction{key: "s" + strconv.Itoa(n)}
		if s := d.spells[n]; s != nil {
			a.name, a.icon = str(s, "name"), str(s, "icon")
		}
		return a
	}
	if n := int(num(v, "itemId")); n != 0 {
		a := simsAction{key: "i" + strconv.Itoa(n)}
		for _, m := range []map[int]obj{d.consumes, d.items} {
			if s := m[n]; s != nil && a.name == "" {
				a.name, a.icon = str(s, "name"), str(s, "icon")
			}
		}
		return a
	}
	t := num(v, "tag")
	other := int(num(v, "otherId"))
	switch other {
	case 3:
		switch t {
		case 14, 1:
			return simsAction{"mh", "Main hand", "", ""}
		case 15, 2:
			return simsAction{"oh", "Off hand", "", ""}
		}
		return simsAction{fmt.Sprintf("x%.0f", t), "Extra attacks", "ability_dualwield", ""}
	case 4:
		return simsAction{"shoot", "Shoot", "ability_marksmanship", ""}
	}
	if x, ok := map[int]simsAction{2: {"", "Mana over time", "inv_elemental_mote_mana", ""}, 5: {"", "Energy over time", "spell_shadow_shadowworddominate", ""}, 6: {"", "Focus over time", "ability_hunter_aspectoftheviper", ""}, 27: {"", "Health over time", "spell_holy_renew", ""},
		8: {"", "Refunds", "ability_rogue_slicedice", ""}, 9: {"", "Damage taken", "ability_warrior_defensivestance", ""}, 12: {"", "Healing you get", "spell_holy_flashheal", ""}, 22: {"", "At the start", "inv_misc_pocketwatch_01", ""}}[other]; ok {
		x.key = map[int]string{5: "regen", 8: "refund"}[other]
		if x.key == "" {
			x.key = "o" + strconv.Itoa(other)
		}
		return x
	}
	return simsAction{}
}
func (a simsAction) of(pet string) simsAction { // what a pet does has its name in front
	if pet == "" || a.key == "" {
		return a
	}
	if a.key == "mh" || a.key == "oh" {
		a.name, a.icon = "Melee", "ability_ghoulfrenzy"
	}
	a.pet = pet
	return a
}
func (a simsAction) group() string { return a.pet + ":" + or(a.name, a.key).(string) }
func (a simsAction) put(o obj) obj {
	o["key"] = a.key
	if a.name != "" {
		o["name"] = a.name
	}
	if a.icon != "" {
		o["icon"] = a.icon
	}
	if a.pet != "" {
		o["pet"] = a.pet
	}
	return o
}

func words(s, without string) string { // "MobTypeDragonkin" -> "Dragonkin", "AreaTypeForestGrassland" -> "Forest Grassland"
	s = strings.TrimPrefix(s, without)
	b := strings.Builder{}
	for i, c := range s {
		if i > 0 && c >= 'A' && c <= 'Z' && s[i-1] >= 'a' {
			b.WriteByte(' ')
		}
		b.WriteRune(c)
	}
	return b.String()
}
func (p *pbSchema) nameOf(enum string, n float64, without string) string {
	best := ""
	for k, v := range p.enums[enum] {
		if float64(v) == n && (best == "" || k < best) {
			best = k
		}
	}
	return words(best, without)
}

func (v *simsVersion) area(n float64) string {
	a := v.pb.nameOf("AreaType", n, "AreaType")
	if x := map[string]string{"Forest Grassland": "Forest and Grassland", "Strongholds Cities": "Strongholds and Cities"}[a]; x != "" {
		return x
	}
	return a
}

// ---- the stats, in the groups and with the names of WoWSims' page
func (v *simsVersion) stats(res, in obj, page *simsPage) (list, error) {
	p, _ := nth(arr(nth(arr(res, "raidStats", "parties"), 0), "players"), 0).(obj)
	if p == nil {
		return nil, errors0("the simulator sent no stats")
	}
	text, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	var out list
	if err := page.call("stats", &out, string(text)); err != nil {
		return nil, err
	}
	return append(out, obj{"title": "Versus bonuses", "groups": v.versus(p, in)}), nil
}

func (v *simsVersion) amounts(u any) []string {
	out := []string{}
	for i, x := range arr(u, "stats") {
		f, _ := x.(float64)
		n := v.pb.nameOf("Stat", float64(i), "Stat")
		if f == 0 {
			continue
		}
		out = append(out, fmt.Sprintf("%+.4g %s", f, n))
	}
	for i, x := range arr(u, "pseudoStats") {
		if f, _ := x.(float64); f != 0 {
			if n := v.pb.nameOf("PseudoStat", float64(i), "PseudoStat"); strings.HasSuffix(n, " Percent") {
				out = append(out, fmt.Sprintf("%+.3g%% %s", f, strings.TrimSuffix(n, " Percent")))
			}
		}
	}
	return out
}
func (v *simsVersion) versus(p, in obj) list {
	type group struct {
		title string
		on    bool
		lines list
	}
	var all []*group
	get := func(title string, on bool) *group {
		for _, g := range all {
			if g.title == title {
				return g
			}
		}
		g := &group{title: title, on: on}
		all = append(all, g)
		return g
	}
	targets, areas := arr(in, "encounter", "targets"), arr(in, "encounter", "areaTypes")
	meets := func(k string, n float64) bool {
		for _, t := range targets {
			x := dig(t, k)
			if f, _ := x.(float64); f == n {
				return true
			}
			if s, _ := x.(string); s != "" && float64(v.pb.enums[map[string]string{"mobType": "MobType", "creatureFamily": "CreatureFamily"}[k]][s]) == n {
				return true
			}
		}
		return false
	}
	add := func(g *group, source any, text []string) {
		if len(text) == 0 {
			return
		}
		o := obj{"text": strings.Join(text, ", ")}
		if source != nil {
			v.db.action(source).put(o)
		}
		for _, l := range g.lines {
			if l.(obj)["key"] == o["key"] && o["key"] != nil { // the same thing does two things
				if t := l.(obj)["text"].(string); !strings.Contains(t, o["text"].(string)) {
					l.(obj)["text"] = t + ", " + o["text"].(string)
				}
				return
			}
		}
		g.lines = append(g.lines, o)
	}
	factor := func(f float64, what string) []string {
		if f == 0 || math.Abs(f-1) < 1e-9 {
			return nil
		}
		return []string{fmt.Sprintf("x%.4g %s", math.Round(f*100)/100, what)}
	}
	for _, b := range arr(p, "mobTypeBonuses") {
		g := get(v.pb.nameOf("MobType", num(b, "mobType"), "MobType"), meets("mobType", num(b, "mobType")))
		for _, s := range arr(b, "sources") {
			add(g, dig(s, "actionId"), append(append(v.amounts(dig(s, "unitStats")), factor(num(s, "damageMultiplier"), "damage")...), factor(num(s, "critDamageMultiplier"), "crit damage")...))
		}
	}
	for _, a := range arr(p, "areaStats") {
		on := false
		for _, x := range areas {
			on = on || x == a.(obj)["areaType"]
		}
		add(get("In "+v.area(num(a, "areaType")), on), nil, v.amounts(dig(a, "unitStats")))
	}
	for _, e := range arr(p, "versusEffects") {
		var text []string
		f := num(e, "multiplier")
		switch int(num(e, "kind")) {
		case 0:
			text = factor(f, "damage")
		case 1:
			text = factor(f, "restored")
		case 2:
			text = factor(f, "proc chance")
		case 3:
			text = factor(f, "crit chance")
		case 4:
			text = []string{"Procs only against these"}
		case 5:
			text = factor(f, "duration")
		case 6:
			text = factor(f, "effect")
		case 7:
			text = []string{fmt.Sprintf("heals %.4g", num(e, "amount"))}
		case 8:
			text = []string{"Procs after half the hits"}
		case 9:
			if text = v.amounts(dig(e, "unitStats")); len(text) > 0 {
				text[len(text)-1] += " while active"
			}
		case 10:
			text = []string{fmt.Sprintf("%.4g to %.4g damage", num(e, "schoolDamage", "min"), num(e, "schoolDamage", "max"))}
		}
		for _, m := range arr(e, "mobTypes") {
			n, _ := m.(float64)
			add(get(v.pb.nameOf("MobType", n, "MobType"), meets("mobType", n)), dig(e, "source"), text)
		}
		for _, m := range arr(e, "creatureFamilies") {
			n, _ := m.(float64)
			add(get(v.pb.nameOf("CreatureFamily", n, "CreatureFamily"), meets("creatureFamily", n)), dig(e, "source"), text)
		}
		for _, m := range arr(e, "areaTypes") {
			on := false
			for _, x := range areas {
				on = on || x == m
			}
			n, _ := m.(float64)
			add(get("In "+v.area(n), on), dig(e, "source"), text)
		}
	}
	out := list{}
	for _, g := range all {
		if len(g.lines) > 0 {
			out = append(out, obj{"title": g.title, "on": g.on, "lines": g.lines})
		}
	}
	return out
}

// ---- the results
func (v *simsVersion) result(res, stats, in obj, page *simsPage) (obj, error) {
	d := v.db
	p, _ := nth(arr(nth(arr(res, "raidMetrics", "parties"), 0), "players"), 0).(obj)
	fights, long := num(res, "iterationsDone"), num(res, "avgIterationDuration")
	if p == nil || fights < 1 || long <= 0 {
		return nil, errors0("the simulator's answer is empty")
	}
	avg, dev := num(p, "dps", "avg"), num(p, "dps", "stdev")
	out := obj{"dps": r2(avg), "error": r2(1.96 * dev / math.Sqrt(fights)), "deviation": r1(dev), "min": r1(num(p, "dps", "min")), "max": r1(num(p, "dps", "max")), "tps": r1(num(p, "threat", "avg")), "fights": fights, "seconds": r1(long)}
	if len(arr(in, "raid", "tanks")) > 0 { // who is hit wants to know how much
		out["dtps"], out["death"] = r1(num(p, "dtps", "avg")), r1(100*num(p, "chanceOfDeath"))
	}
	if n := num(p, "secondsOomAvg"); n >= .1 {
		out["oom"] = r1(n)
	}
	out["bars"] = bars(dig(p, "dps", "hist"))
	var err error
	if out["stats"], err = v.stats(stats, in, page); err != nil {
		return nil, err
	}
	// damage and casts, one line for everything of a name
	type line struct {
		a                                                                                    simsAction
		damage, casts, hits, crits, glances, ticks, tickCrits, misses, dodges, parries, most float64
		tickDamage, manual, best                                                             float64
	}
	foes := map[float64]bool{}
	for _, t := range arr(res, "encounterMetrics", "targets") {
		foes[num(t, "unitIndex")] = true
	}
	lines, order := map[string]*line{}, []*line{}
	manual := map[string]bool{}
	type act struct {
		x   any
		pet string
	}
	var acts []act
	for _, x := range arr(p, "actions") {
		acts = append(acts, act{x, ""})
	}
	for _, q := range arr(p, "pets") {
		for _, x := range arr(q, "actions") {
			acts = append(acts, act{x, str(q, "name")})
		}
	}
	for _, y := range acts {
		x, a := y.x, d.action(dig(y.x, "id"))
		if a.key == "" {
			continue
		}
		a = a.of(y.pet)
		l := lines[a.group()]
		if l == nil {
			l = &line{a: a}
			lines[a.group()] = l
			order = append(order, l)
		}
		own := 0.0
		for _, t := range arr(x, "targets") {
			if !foes[num(t, "unitIndex")] { // on oneself or a friend: nothing for this list
				l.casts += num(t, "casts")
				l.manual += num(t, "manualCasts")
				continue
			}
			own += num(t, "damage")
			l.tickDamage += num(t, "tickDamage")
			l.casts += num(t, "casts")
			l.manual += num(t, "manualCasts")
			l.hits += num(t, "hits") + num(t, "blocks")
			l.crits += num(t, "crits") + num(t, "critBlocks")
			l.glances += num(t, "glances")
			l.ticks += num(t, "ticks")
			l.tickCrits += num(t, "critTicks")
			l.misses += num(t, "misses")
			l.dodges += num(t, "dodges")
			l.parries += num(t, "parries")
			r, _ := dig(t, "ranges").(obj)
			for _, y := range r {
				l.most = max(l.most, num(y, "max"))
			}
		}
		if l.damage += own; own > l.best { // of several ranks, the one that did the most
			l.best, l.a = own, a
		}
		if l.manual > 0 {
			manual[a.pet+":"+a.key] = true
		}
	}
	total := 0.0
	for _, l := range order {
		total += l.damage
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].damage > order[j].damage })
	damage, casts := list{}, list{}
	for _, l := range order {
		if l.damage > 0 {
			landed, crits, hits := l.hits+l.crits+l.glances, l.crits, landedOf(l.hits+l.crits+l.glances)
			if l.tickDamage > l.damage/2 {
				landed, crits = l.ticks+l.tickCrits, l.tickCrits
				hits = landedOf(landed)
			}
			tried := max(l.casts, l.hits+l.crits+l.glances+l.misses+l.dodges+l.parries)
			o := l.a.put(obj{"dps": r1(l.damage / fights / long), "share": math.Round(l.damage/total*10000) / 10000 * 100, "n": r1(landed / fights), "avg": math.Round(l.damage / hits), "crit": r1(100 * crits / hits), "max": math.Round(l.most)})
			if l.tickDamage > l.damage/2 {
				o["ticks"] = true
			}
			if l.manual > 0 {
				o["casts"], o["cast"] = r1(l.casts/fights), math.Round(l.damage/l.casts)
			}
			if bad := l.misses + l.dodges + l.parries; bad > 0 && tried > 0 {
				o["miss"] = r1(100 * bad / tried)
			}
			damage = append(damage, o)
		}
		if l.manual > 0 {
			casts = append(casts, l.a.put(obj{"n": r1(l.casts / fights), "minute": r1(l.casts / fights / long * 60)}))
		}
	}
	sort.SliceStable(casts, func(i, j int) bool { return num(casts[i], "n") > num(casts[j], "n") })
	out["damage"], out["casts"] = damage, casts
	uptimes := func(l list) list {
		by, out := map[string]obj{}, list{}
		for _, x := range l {
			a, up := d.action(dig(x, "id")), num(x, "uptimeSecondsAvg")/long*100
			if a.key == "" || up < .5 {
				continue
			}
			if o := by[a.group()]; o != nil {
				o["up"] = max(num(o, "up"), min(100, math.Round(up)))
				continue
			}
			o := a.put(obj{"up": min(100, math.Round(up)), "n": r1(num(x, "procsAvg"))})
			by[a.group()] = o
			out = append(out, o)
		}
		sort.SliceStable(out, func(i, j int) bool { return num(out[i], "up") > num(out[j], "up") })
		return out
	}
	out["buffs"] = uptimes(arr(p, "auras"))
	foe, _ := nth(arr(res, "encounterMetrics", "targets"), 0).(obj)
	out["debuffs"] = uptimes(arr(foe, "auras"))
	// mana, energy, rage: where it comes from
	powers := list{}
	for _, kind := range []string{"Mana", "Energy", "Rage", "Focus"} {
		by, gains := map[string]obj{}, list{}
		for _, x := range arr(p, "resources") {
			if v.pb.nameOf("ResourceType", num(x, "type"), "ResourceType") != kind || num(x, "gain") <= 0 {
				continue
			}
			a := d.action(dig(x, "id"))
			if a.key == "" {
				continue
			}
			o := by[a.group()]
			if o == nil {
				o = a.put(obj{"gain": 0.0, "lost": 0.0})
				by[a.group()] = o
				gains = append(gains, o)
			}
			o["gain"] = num(o, "gain") + num(x, "actualGain")/fights
			o["lost"] = num(o, "lost") + (num(x, "gain")-num(x, "actualGain"))/fights
		}
		some := list{}
		for _, o := range gains {
			o.(obj)["gain"], o.(obj)["lost"] = math.Round(num(o, "gain")), math.Round(num(o, "lost"))
			if num(o, "gain") > 0 || num(o, "lost") > 0 {
				some = append(some, o)
			}
		}
		sort.SliceStable(some, func(i, j int) bool { return num(some[i], "gain") > num(some[j], "gain") })
		if len(some) > 0 {
			powers = append(powers, obj{"name": kind, "gains": some})
		}
	}
	out["powers"] = powers
	out["one"] = v.oneFight(str(res, "logs"), num(res, "firstIterationDuration"), manual)
	return out, nil
}
func landedOf(f float64) float64 { return max(1, f) }

type errors0 string

func (e errors0) Error() string { return string(e) }

func bars(v any) list { // how the fights spread out: thirty columns, the highest is 100
	h, _ := v.(obj)
	type one struct{ at, n float64 }
	var l []one
	all := 0.0
	for k, x := range h {
		at, _ := strconv.ParseFloat(k, 64)
		n, _ := x.(float64)
		l = append(l, one{at, n})
		all += n
	}
	if len(l) < 2 {
		return list{}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].at < l[j].at })
	lo, hi, seen := l[0].at, l[len(l)-1].at, 0.0
	for _, x := range l { // without the one fight in a thousand that went very differently
		if seen += x.n; seen < all*.001 {
			lo = x.at
		}
		if seen < all*.999 {
			hi = x.at
		}
	}
	if hi <= lo {
		return list{}
	}
	const many = 30
	b := [many]float64{}
	for _, x := range l {
		if x.at >= lo && x.at <= hi {
			b[min(many-1, int((x.at-lo)/(hi-lo)*many))] += x.n
		}
	}
	most := 1.0
	for _, x := range b {
		most = max(most, x)
	}
	out := list{lo, hi}
	for _, x := range b {
		out = append(out, math.Round(x/most*100))
	}
	return out
}

// ---- the first of the fights, as it went
var (
	logLine   = regexp.MustCompile(`^\[(-?[\d.]+)\] \[(Player \(#1\)(?: - ([^\]]+))?|Target 1)\] (.*)$`)
	logID     = regexp.MustCompile(`\{(SpellID|ItemID|OtherID): (\d+)(?:, Tag: (-?\d+))?[^}]*\}`)
	logHit    = regexp.MustCompile(`^\[(?:Target \d+|(Player \(#1\)))\] (\{[^}]*\}) (tick )?(\w+)( \([^)]*\))?(?: for ([\d.]+) damage)?`)
	logEnergy = regexp.MustCompile(`^Gained ([\d.]+) (mana|energy|rage|focus) from (\{[^}]*\}) \(([\d.]+) --> ([\d.]+)\)`)
)

func (d *simsDB) logged(s string) simsAction {
	m := logID.FindStringSubmatch(s)
	if m == nil {
		return simsAction{}
	}
	n, _ := strconv.ParseFloat(m[2], 64)
	t, _ := strconv.ParseFloat(m[3], 64)
	return d.action(obj{map[string]string{"SpellID": "spellId", "ItemID": "itemId", "OtherID": "otherId"}[m[1]]: n, "tag": t})
}

func (v *simsVersion) oneFight(text string, long float64, manual map[string]bool) obj {
	type row struct {
		a     simsAction
		casts list
		on    list
		first float64
		since float64
		open  bool
		kind  string
	}
	rows, order := map[string]*row{}, []*row{}
	get := func(a simsAction, kind string, t float64) *row {
		r := rows[a.group()]
		if r == nil {
			r = &row{a: a, first: t}
			rows[a.group()] = r
			order = append(order, r)
		}
		if r.kind == "" {
			r.kind = kind
		}
		return r
	}
	names, book := obj{}, &strings.Builder{}
	count := 0
	say := func(t float64, what string, a simsAction, n string) { // second;what;who;how much
		if count++; count > 3000 {
			return
		}
		key := a.key
		if a.pet != "" {
			key = unsafeText.Replace(a.pet) + ":" + key
		}
		if names[key] == nil {
			names[key] = a.put(obj{})
		}
		fmt.Fprintf(book, "%.1f;%s;%s;%s\n", t, what, key, n)
	}
	for _, l := range strings.Split(text, "\n") {
		m := logLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		t, _ := strconv.ParseFloat(m[1], 64)
		who, what, pet := "", m[4], m[3]
		if m[2] == "Target 1" {
			who = "foe"
		}
		if pet != "" && !strings.HasPrefix(what, "Completed cast ") && !strings.HasPrefix(what, "[Target") { // of a pet: what it casts and hits
			continue
		}
		switch {
		case strings.HasPrefix(what, "Completed cast "):
			if a := v.db.logged(what).of(pet); who == "" && manual[a.pet+":"+a.key] {
				get(a, "cast", t).casts = append(get(a, "cast", t).casts, r1(t))
				say(t, "cast", a, "")
			}
		case strings.HasPrefix(what, "Aura gained: "), strings.HasPrefix(what, "Aura faded: "):
			a := v.db.logged(what)
			if a.key == "" || strings.Contains(what, "Tag: -1}") || t <= 0 && strings.HasPrefix(what, "Aura gained") && who == "foe" { // (the raid's own)
				continue
			}
			r := get(a, "aura", t)
			if strings.HasPrefix(what, "Aura gained") {
				if !r.open {
					r.open, r.since = true, max(0, t)
				}
				if t > 0 {
					say(t, "on"+who, a, "")
				}
			} else if r.open {
				r.open = false
				if t > r.since {
					r.on = append(r.on, list{r1(r.since), r1(t)})
				}
				if t < long-.05 {
					say(t, "off"+who, a, "")
				}
			}
		default:
			if h := logHit.FindStringSubmatch(what); h != nil && (h[1] != "") == (who == "foe") && h[5] != " (channel start)" {
				a := v.db.logged(h[2]).of(pet)
				n, _ := strconv.ParseFloat(h[6], 64)
				if a.key == "" || h[6] != "" && n == 0 { // (a debuff that was put on does no damage by itself)
					continue
				}
				say(t, who+strings.ToLower(strings.TrimSpace(h[3]+h[4])), a, whole(math.Round(n)))
			} else if e := logEnergy.FindStringSubmatch(what); e != nil && who == "" && !strings.HasPrefix(e[3], "{OtherID: 5") {
				if a := v.db.logged(e[3]); a.key != "" {
					say(t, e[2], a, whole(r1(atof(e[5])-atof(e[4]))))
				}
			}
		}
	}
	out := list{}
	for _, r := range order {
		if r.open && long > r.since {
			r.on = append(r.on, list{r1(r.since), r1(long)})
		}
		if r.kind != "cast" && len(r.casts) == 0 { // what is on all of the time has nothing to tell
			up := 0.0
			for _, x := range r.on {
				up += x.(list)[1].(float64) - x.(list)[0].(float64)
			}
			if up < .5 || up > long*.97 {
				continue
			}
		}
		o := r.a.put(obj{"casts": r.casts, "on": r.on})
		if len(r.casts) == 0 {
			o["casts"] = list{}
			o["aura"] = true
		}
		if r.on == nil {
			o["on"] = list{}
		}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool { return len(arr(out[i], "casts")) > len(arr(out[j], "casts")) })
	return obj{"seconds": r1(long), "rows": out, "names": names, "log": rowsText(book.String())}
}
func atof(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }

// JSON in a text, for the game
type jsonText string

func (t jsonText) lua() string {
	b := strings.Builder{}
	b.WriteByte('"')
	for _, r := range string(t) {
		switch {
		case r == '"', r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 32, r == 127, r == '|', r == 0xFFFD:
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// a text of many lines, for the game: only what can't end the text
type rowsText string

func (t rowsText) lua() string {
	b := strings.Builder{}
	b.WriteByte('"')
	for _, r := range string(t) {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r < 32, r == 127, r == '"', r == '\\', r == '|', r == 0xFFFD:
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
