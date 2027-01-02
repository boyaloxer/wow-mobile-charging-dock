// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// What came out of a sim, made small for the phone. Names that WoWSims' list doesn't have are left to the game, which knows its own spells and items.

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// of an action: what it is called here. Ranks, and a finisher's combo points, are the same thing to a reader
type simsAction struct{ key, name, icon string }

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
	switch int(num(v, "otherId")) {
	case 3:
		switch t {
		case 14:
			return simsAction{"mh", "Main hand", ""}
		case 15:
			return simsAction{"oh", "Off hand", ""}
		}
		return simsAction{fmt.Sprintf("x%.0f", t), "Extra attacks", "ability_dualwield"}
	case 4:
		return simsAction{"shoot", "Shoot", "ability_marksmanship"}
	case 5:
		return simsAction{"regen", "Energy over time", "spell_shadow_shadowworddominate"}
	case 8:
		return simsAction{"refund", "Refunds", "ability_rogue_slicedice"}
	}
	return simsAction{}
}
func (a simsAction) group() string { return or(a.name, a.key).(string) }
func (a simsAction) put(o obj) obj {
	o["key"] = a.key
	if a.name != "" {
		o["name"] = a.name
	}
	if a.icon != "" {
		o["icon"] = a.icon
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
func (v *simsVersion) stats(res, in obj) list {
	parties := arr(res, "raidStats", "parties")
	p, _ := nth(arr(nth(parties, 0), "players"), 0).(obj)
	stat := func(k string) float64 {
		f, _ := nth(arr(p, "finalStats", "stats"), v.pb.enums["Stat"]["Stat"+k]).(float64)
		return f
	}
	pseudo := func(k string) float64 {
		f, _ := nth(arr(p, "finalStats", "pseudoStats"), v.pb.enums["PseudoStat"]["PseudoStat"+k]).(float64)
		return f
	}
	n0 := func(f float64) string { return strconv.FormatFloat(math.Round(f), 'f', -1, 64) }
	pc := func(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) + "%" }
	hands := func(a, b string) string {
		x, y := pc(pseudo(a)), pc(pseudo(b))
		if x == y || p["offHandMeleeCritCap"] == nil {
			return x
		}
		return "MH " + x + ", OH " + y
	}
	cap := "Exact"
	if d := num(p, "meleeCritCap", "delta"); d >= .005 {
		cap = "Over by " + pc(d)
	} else if d <= -.005 {
		cap = "Under by " + pc(-d)
	}
	row := func(a, b string) any { return list{a, b} }
	out := list{
		obj{"title": "", "rows": list{row("Health", n0(stat("Health")))}},
		obj{"title": "Attributes", "rows": list{row("Strength", n0(stat("Strength"))), row("Agility", n0(stat("Agility"))), row("Stamina", n0(stat("Stamina"))), row("Spirit", n0(stat("Spirit")))}},
		obj{"title": "Physical", "rows": list{row("Attack Power", n0(stat("AttackPower"))), row("Melee Hit", hands("MeleeHitPercent", "OffHandHitPercent")), row("Melee Crit", hands("MeleeCritPercent", "OffHandCritPercent")), row("White hit crit cap", cap),
			row("Melee Haste", pc(pseudo("MeleeHastePercent"))), row("Expertise", pc(pseudo("ExpertisePercent"))), row("Armor Penetration", n0(stat("ArmorPenetration")))}},
		obj{"title": "Spell", "rows": list{row("Spell Hit", pc(pseudo("SpellHitPercent"))), row("Spell Crit", pc(pseudo("SpellCritPercent"))), row("Spell Piercing", n0(stat("SpellPiercing")))}},
	}
	skills := list{}
	for _, s := range arr(p, "weaponSkills") {
		if n := v.pb.nameOf("WeaponSkill", num(s, "skill"), "WeaponSkill"); map[string]bool{"Axes": true, "Maces": true, "Swords": true, "Daggers": true, "Fist Weapons": true}[n] {
			skills = append(skills, row(n, n0(num(s, "value"))))
		}
	}
	return append(out, obj{"title": "Weapon Skill", "rows": skills}, obj{"title": "Versus bonuses", "groups": v.versus(p, in)})
}

func (v *simsVersion) amounts(u any) []string {
	out := []string{}
	for i, x := range arr(u, "stats") {
		f, _ := x.(float64)
		n := v.pb.nameOf("Stat", float64(i), "Stat")
		if f == 0 || n == "Ranged Attack Power" { // (a rogue hits with the other one)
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
func (v *simsVersion) result(res, stats, in obj) (obj, error) {
	d := v.db
	p, _ := nth(arr(nth(arr(res, "raidMetrics", "parties"), 0), "players"), 0).(obj)
	fights, long := num(res, "iterationsDone"), num(res, "avgIterationDuration")
	if p == nil || fights < 1 || long <= 0 {
		return nil, errors0("the simulator's answer is empty")
	}
	avg, dev := num(p, "dps", "avg"), num(p, "dps", "stdev")
	out := obj{"dps": r2(avg), "error": r2(1.96 * dev / math.Sqrt(fights)), "deviation": r1(dev), "min": r1(num(p, "dps", "min")), "max": r1(num(p, "dps", "max")), "tps": r1(num(p, "threat", "avg")), "fights": fights, "seconds": r1(long)}
	out["bars"] = bars(dig(p, "dps", "hist"))
	out["stats"] = v.stats(stats, in)
	// damage and casts, one line for everything of a name
	type line struct {
		a                                                                                    simsAction
		damage, casts, hits, crits, glances, ticks, tickCrits, misses, dodges, parries, most float64
		tickDamage, manual                                                                   float64
	}
	lines, order := map[string]*line{}, []*line{}
	manual := map[string]bool{}
	for _, x := range arr(p, "actions") {
		a := d.action(dig(x, "id"))
		if a.key == "" {
			continue
		}
		l := lines[a.group()]
		if l == nil {
			l = &line{a: a}
			lines[a.group()] = l
			order = append(order, l)
		}
		for _, t := range arr(x, "targets") {
			l.damage += num(t, "damage")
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
		if l.manual > 0 {
			manual[a.key] = true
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
	// energy
	energy := map[string]obj{}
	gains := list{}
	for _, x := range arr(p, "resources") {
		if v.pb.nameOf("ResourceType", num(x, "type"), "ResourceType") != "Energy" || num(x, "gain") <= 0 {
			continue
		}
		a := d.action(dig(x, "id"))
		if a.key == "" {
			continue
		}
		o := energy[a.group()]
		if o == nil {
			o = a.put(obj{"gain": 0.0, "lost": 0.0})
			energy[a.group()] = o
			gains = append(gains, o)
		}
		o["gain"] = num(o, "gain") + num(x, "actualGain")/fights
		o["lost"] = num(o, "lost") + (num(x, "gain")-num(x, "actualGain"))/fights
	}
	for _, o := range gains {
		o.(obj)["gain"], o.(obj)["lost"] = math.Round(num(o, "gain")), math.Round(num(o, "lost"))
	}
	sort.SliceStable(gains, func(i, j int) bool { return num(gains[i], "gain") > num(gains[j], "gain") })
	out["energy"] = gains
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
	logLine   = regexp.MustCompile(`^\[(-?[\d.]+)\] \[(Player \(#1\)|Target 1)\] (.*)$`)
	logID     = regexp.MustCompile(`\{(SpellID|ItemID|OtherID): (\d+)(?:, Tag: (-?\d+))?[^}]*\}`)
	logHit    = regexp.MustCompile(`^\[Target 1\] (\{[^}]*\}) (tick )?(\w+)(?: for ([\d.]+) damage)?`)
	logEnergy = regexp.MustCompile(`^Gained ([\d.]+) energy from (\{[^}]*\}) \(([\d.]+) --> ([\d.]+)\)`)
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
		if names[a.key] == nil {
			names[a.key] = a.put(obj{})
		}
		fmt.Fprintf(book, "%.1f;%s;%s;%s\n", t, what, a.key, n)
	}
	for _, l := range strings.Split(text, "\n") {
		m := logLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		t, _ := strconv.ParseFloat(m[1], 64)
		who, what := "", m[3]
		if m[2] == "Target 1" {
			who = "foe"
		}
		switch {
		case strings.HasPrefix(what, "Completed cast "):
			if a := v.db.logged(what); who == "" && manual[a.key] {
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
		case who == "":
			if h := logHit.FindStringSubmatch(what); h != nil && !strings.HasPrefix(h[3], "[") {
				a := v.db.logged(h[1])
				n, _ := strconv.ParseFloat(h[4], 64)
				if a.key == "" || h[4] != "" && n == 0 { // (a debuff that was put on does no damage by itself)
					continue
				}
				say(t, strings.ToLower(strings.TrimSpace(h[2]+h[3])), a, whole(math.Round(n)))
			} else if e := logEnergy.FindStringSubmatch(what); e != nil && !strings.HasPrefix(e[2], "{OtherID: 5") {
				if a := v.db.logged(e[2]); a.key != "" {
					say(t, "energy", a, whole(r1(num(obj{"n": atof(e[4]) - atof(e[3])}, "n"))))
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
