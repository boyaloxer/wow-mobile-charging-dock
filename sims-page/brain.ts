// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only
// WoWSims' own page, without the page: its code for every class, so that what the phone asks for becomes the very request their site would send.
import { iconEnumValues } from '@features/inputs/icon_input_values';
import { applyBuild } from '@features/settings/model/apply_build';
import { applyIndividualDefaults } from '@features/settings/model/apply_defaults';
import { BUFFS_CONFIG, DEBUFFS_CONFIG, PARTY_BUFFS_CONFIG } from '@features/settings/model/buffs_debuffs';
import * as OtherInputs from '@features/settings/model/other_inputs';
import { applyOwnerClassLabels, relevantStatOptions, statOptionScope } from '@features/settings/model/stat_options';
import { consumeConfigs } from '@features/settings/components/ConsumesPicker/utils';
import { buildRows } from '@features/character-stats/components/CharacterStats/utils/rows';
import { critImmunityCapDisplayString, meleeCritCapDisplayString, shouldShowCritImmunity, shouldShowMeleeCritCap, statDisplayString } from '@features/character-stats/components/CharacterStats/utils/stat_display';
import { PlayerStats, RaidSimRequest } from '@generated/proto/api';
import { APLRotation, APLRotation_Type } from '@generated/proto/apl';
import { Debuffs, IndividualBuffs, PartyBuffs, RaidBuffs } from '@generated/proto/buffs';
import { Class, ConsumesSpec, EquipmentSpec, ItemSwap, Profession, Race, Spec, Stat } from '@generated/proto/common';
import i18n from '@i18n/config';
import { translateWeaponSkill } from '@i18n/localization';
import { CURRENT_PHASE, LaunchStatus } from '@sim/constants/other';
import { getClassRaces, getClassWeaponSkills } from '@sim/player/classes/capabilities';
import { MAX_WEAPON_SKILL, Player, registerSpecConfig, weaponSkillValue } from '@sim/player/player';
import { weaponSkillsInGroups } from '@sim/player/weapon_skill_groups';
import { PlayerSpecs } from '@sim/player/specs';
import { Database } from '@sim/proto/database';
import { DEBUFF_ITEM_IDS, PARTY_BUFF_ITEM_IDS } from '@sim/proto/buff_items';
import { canEquipItem } from '@sim/proto/items';
import { computeStatAttribution, EVERY_SPEC_STATS, UnitStat } from '@sim/proto/stats';
import { Sim } from '@sim/sim';
import { fakeHost } from '@testing/sim/fake_host';
import { memoryEnv } from '@testing/sim/memory_env';

import CONFIGS from 'all-specs';
import TREES from 'all-trees';

const STAND_IN = 'Default/Raid Target';
const SLOTS = 17;
const CLASS = (c: Class) => Class[c].replace('Class', '').toUpperCase();
const configOf = (key: string): any => CONFIGS.find((c: any) => Spec[c.spec] === key);
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const plain = (o: any): any => { const out: any = {}; for (const [k, v] of Object.entries(o || {})) if ((typeof v === 'number' || typeof v === 'boolean') && v) out[k] = v; else if (Array.isArray(v) && v.length) out[k] = v; return out; };

interface Host { sim: any; player: any; host: any; config: any; key: string }
const make = async (key: string): Promise<Host> => {
	const config = configOf(key);
	if (!config) throw new Error(`WoWSims has no ${key}`);
	registerSpecConfig(config.spec, config);
	const sim: any = new Sim({ env: memoryEnv() });
	await sim.waitForInit();
	const player: any = new Player(PlayerSpecs.fromProto(config.spec) as any, sim);
	sim.raid.setPlayer(0, player);
	const nothing = { applyDefaults() {} };
	const host: any = Object.assign(fakeHost({ sim, player, individualConfig: config } as any), { statWeightActionSettings: nothing, statSweepSettings: nothing });
	applyIndividualDefaults(host);
	const x = { sim, player, host, config, key };
	settle(x);
	return x;
};

// what the page brings in line by itself, as the demon that was sacrificed and can't be out too
const settle = (x: Host) => { for (const d of x.config.derivedSettings || []) d.apply(x.player); };

// ---- the settings of a spec that are its own
const GENERAL = new Set<any>([OtherInputs.InputDelay, OtherInputs.ChannelClipDelay, OtherInputs.TankAssignment, OtherInputs.InFrontOfTarget]);
interface Given { id: string; input: any; kind: 'bool' | 'enum' | 'number'; rotation?: boolean; head?: string }
const kindOf = (i: any): Given['kind'] | undefined => ('values' in i ? 'enum' : i.type === 'number' ? 'number' : i.type === 'boolean' || ('actionId' in i && (i.states || 2) <= 2) ? 'bool' : undefined);
const inputsOf = (config: any): Given[] => {
	const out: Given[] = [];
	const seen = new Map<string, number>();
	const add = (list: any[] | undefined, rotation?: boolean, head?: string) => {
		for (const input of list || []) {
			const kind = input && !GENERAL.has(input) && input.getValue && input.setValue ? kindOf(input) : undefined;
			if (!kind) continue;
			const name = (rotation ? 'r.' : '') + (input.id || input.label || 'x');
			const n = (seen.get(name) || 0) + 1;
			seen.set(name, n);
			out.push({ id: n > 1 ? `${name}.${n}` : name, input, kind, rotation, head });
		}
	};
	add(config.playerIconInputs);
	add(config.playerInputs?.inputs);
	for (const s of config.sections || []) { add(s.iconInputs, false, s.title); add(s.inputs, false, s.title); }
	add(config.otherInputs?.inputs);
	if (config.simpleRotation) { add(config.rotationIconInputs, true); add(config.rotationInputs?.inputs, true); }
	return out;
};

// ---- the ready-made rotations. The one that is put together from the switches is called Simple
interface Ready { name: string; type: APLRotation_Type; rotation?: APLRotation }
const readyOf = (x: Host): Ready[] => {
	const { config } = x;
	const out: Ready[] = [], keys: string[] = [];
	const put = (name: string, rotation: APLRotation) => {
		const key = JSON.stringify(APLRotation.toJson({ ...APLRotation.clone(rotation), type: APLRotation_Type.TypeAPL }));
		if (keys.includes(key)) return;
		keys.push(key);
		out.push({ name: out.some(o => o.name === name) ? `${name} (${out.length + 1})` : name, type: APLRotation_Type.TypeAPL, rotation });
	};
	if (config.simpleRotation) out.push({ name: 'Simple', type: APLRotation_Type.TypeSimple });
	for (const r of config.presets.rotations || []) { const a = r.rotation?.rotation; if (a && a.type !== APLRotation_Type.TypeSimple && a.priorityList.length) put(r.name, a); }
	for (const b of config.presets.builds || []) { const a = b.rotation?.rotation?.rotation; if (a && a.type !== APLRotation_Type.TypeSimple && a.priorityList.length) put(b.name, a); }
	if (config.defaults.aplRotation?.priorityList?.length) put('Default', config.defaults.aplRotation);
	if (!out.length) out.push({ name: 'Default', type: APLRotation_Type.TypeAuto });
	return out;
};
const rotationKey = (r: APLRotation) => { const j: any = APLRotation.toJson(r); delete j.type; delete j.simple; return JSON.stringify(j); };
const rotationIn = (x: Host, ready: Ready[]): string => {
	const type = x.player.getRotationType();
	if (type === APLRotation_Type.TypeSimple && x.config.simpleRotation) return 'Simple';
	const now = rotationKey(x.player.getResolvedAplRotation(true));
	const hit = ready.find(r => r.rotation && rotationKey({ ...APLRotation.clone(r.rotation), type } as any) === now);
	return hit?.name || ready.find(r => r.type === APLRotation_Type.TypeAuto)?.name || 'Auto';
};

// ---- a setup, in the phone's words
const gearOut = (spec: EquipmentSpec) => spec.items.map(i => (i.id ? { id: i.id, e: i.enchant || undefined, s: i.randomSuffix || undefined } : false));
const presetPath = (x: Host) => x.sim.db.getAllPresetEncounters().find((p: any) => x.sim.encounter.matchesPreset(p))?.path || STAND_IN;
const fightOut = (x: Host) => {
	const e = x.sim.encounter.toProto();
	return { preset: presetPath(x), duration: e.duration, variation: e.durationVariation, execute20: e.executeProportion20, execute35: e.executeProportion35, targets: e.targets.length };
};
const swapOut = (x: Host) => { // what is put on during the fight: { place, id, enchant, bonus }
	const s = x.player.itemSwapSettings;
	if (!s.getEnableItemSwap()) return undefined;
	const l = s.toProto().items.map((i: any, n: number) => (i.id ? { place: n + 1, id: i.id, e: i.enchant || undefined, s: i.randomSuffix || undefined } : undefined)).filter(Boolean);
	return l.length ? l : undefined;
};
const snapshot = (x: Host, given: Given[], ready: Ready[]) => {
	const { player, sim } = x;
	const opts: any = {};
	for (const g of given) { const v = g.input.getValue(player); if (v !== undefined) opts[g.id] = v; }
	return {
		gear: gearOut(player.getGear().asSpec()), talents: player.getTalentsString(), race: Race[player.getRace()].replace('Race', ''),
		professions: [player.getProfession1(), player.getProfession2()].filter(Boolean).map((p: Profession) => Profession[p]),
		cons: plain(player.getConsumes()), raid: plain(sim.raid.getBuffs()), party: plain(player.getParty().getBuffs()), me: plain(player.getBuffs()), debuffs: plain(sim.raid.getDebuffs()),
		opts, rotation: rotationIn(x, ready), fight: fightOut(x), inFront: player.getInFrontOfTarget() || undefined, swap: swapOut(x),
	};
};

// ---- what is asked for, into the page
const LISTS = ['elixirIds', 'extraIds'];
const apply = (x: Host, w: any): string[] => {
	// (an empty table of the game's is no list)
	for (const k of ['professions', 'gear', 'swap']) if (w[k] && !Array.isArray(w[k])) delete w[k];
	if (w.cons) for (const k of LISTS) if (w.cons[k] && !Array.isArray(w.cons[k])) delete w.cons[k];
	const { player, sim } = x, left: string[] = [];
	const given = inputsOf(x.config), ready = readyOf(x);
	const race = (Race as any)['Race' + w.race];
	if (!race) throw new Error(`WoWSims doesn't know the race "${w.race}"`);
	player.setRace(race);
	const prof = (w.professions || []).map((p: string) => (Profession as any)[p]).filter(Boolean);
	player.setProfession1(prof[0] || 0);
	player.setProfession2(prof[1] || 0);
	// enchants and bonuses that the list doesn't have are left out, and said
	const items = [];
	for (let i = 0; i < SLOTS; i++) {
		const g = (w.gear || [])[i] || {};
		const item = g.id ? sim.db.getItemById(g.id) : undefined;
		if (!item) { if (g.id) left.push(g.name || `Item ${g.id}`); items.push({}); continue; }
		items.push({ id: g.id, enchant: g.enchant || 0, randomSuffix: g.suffix || 0 });
	}
	player.setGear(sim.db.lookupEquipmentSpec(EquipmentSpec.fromJson({ items } as any)));
	const worn = player.getGear().asSpec().items;
	const taken = new Set<number>();
	for (let i = 0; i < SLOTS; i++) {
		// (a single ring goes to the first of the two places, whichever it was given for)
		const a: any = items[i], at = worn[i]?.id === a.id ? i : worn.findIndex((w: any, k: number) => w.id === a.id && !taken.has(k) && (items[k] as any)?.id !== a.id), b = at >= 0 ? worn[at] : undefined;
		if (a.id && at >= 0) taken.add(at);
		const name = a.id && sim.db.getItemById(a.id).name;
		if (a.id && !b?.id) left.push(name);
		else if (a.enchant && !b.enchant) left.push('The enchant on ' + name);
		else if (a.randomSuffix && !b.randomSuffix) left.push('The bonus of ' + name);
	}
	if (Array.isArray(w.swap) && w.swap.length) {
		const l: any[] = Array.from({ length: SLOTS }, () => ({}));
		for (const g of w.swap) if (g.place >= 1 && g.place <= SLOTS) { if (sim.db.getItemById(g.id)) l[g.place - 1] = { id: g.id, enchant: g.e || 0, randomSuffix: g.s || 0 }; else left.push(`Item ${g.id}`); }
		player.itemSwapSettings.setItemSwapSettings(true, sim.db.lookupItemSwap(ItemSwap.fromJson({ items: l } as any)));
	} else player.itemSwapSettings.setEnableItemSwap(false);
	player.setTalentsString(w.talents || '');
	player.setConsumes(ConsumesSpec.create(w.cons || {}));
	sim.raid.setBuffs(RaidBuffs.create(w.raid || {}));
	player.getParty().setBuffs(PartyBuffs.create(w.party || {}));
	player.setBuffs(IndividualBuffs.create(w.me || {}));
	sim.raid.setDebuffs(Debuffs.create(w.debuffs || {}));
	player.setInFrontOfTarget(!!w.inFront);
	const opts = w.opts || {};
	const set = (rotation: boolean) => { for (const g of given) if (!!g.rotation === rotation && g.id in opts && !same(g.input.getValue(player), opts[g.id])) g.input.setValue(player, opts[g.id]); };
	set(false); set(false); // (one can depend on another)
	settle(x);
	// the rotation
	const r = ready.find(r => r.name === w.rotation) || undefined;
	if (r?.rotation) player.setAplRotation({ ...APLRotation.clone(r.rotation), type: APLRotation_Type.TypeAPL });
	else if (r || w.rotation === 'Auto') player.modifyAplRotation((a: any) => { a.type = r?.type ?? APLRotation_Type.TypeAuto; });
	set(true);
	// the fight
	const f = w.fight || {}, e = sim.encounter;
	const preset = sim.db.getPresetEncounter(f.preset || STAND_IN);
	if (f.preset && f.preset !== STAND_IN && !preset) throw new Error("WoWSims doesn't have this encounter any more");
	if (f.preset && presetPath(x) !== f.preset) { if (f.preset === STAND_IN) e.applyDefaults(); else e.applyPreset(preset); }
	const between = (v: any, lo: number, hi: number, none: number) => (typeof v === 'number' && isFinite(v) ? Math.max(lo, Math.min(hi, v)) : none);
	e.setDuration(between(f.duration, 10, 1800, e.getDuration()));
	e.setDurationVariation(between(f.variation, 0, 600, e.getDurationVariation()));
	e.setExecuteProportion20(between(f.execute20, 0, 1, .2));
	e.setExecuteProportion35(between(f.execute35, 0, 1, .35));
	if (e.getTargets().length === 1) {
		const one = e.toProto().targets[0];
		if (f.level >= 55 && f.level <= 63) one.level = f.level;
		if (f.mobType > 0 && f.mobType <= 8) one.mobType = f.mobType;
		if (typeof f.armor === 'number') one.stats[Stat.StatArmor] = between(f.armor, 0, 20000, 0);
		e.setTargets(Array.from({ length: between(Math.floor(f.targets || 1), 1, 20, 1) }, () => structuredClone(one)));
	}
	return left;
};
const requestOf = (x: Host, fights: number, seed: string) => {
	const j: any = RaidSimRequest.toJson(x.sim.makeRaidSimRequest({ iterations: fights }));
	delete j.requestId;
	j.raid.parties[0].players[0].name = 'Player';
	j.simOptions.randomSeed = seed;
	j.simOptions.debugFirstIteration = true;
	return j;
};

// ---- the stats, as in the page's left column
const statsOf = (x: Host, stats: any) => {
	const { player, config } = x;
	player.setCurrentStats(PlayerStats.fromJson(stats, { ignoreUnknownFields: true }));
	const shown = [...config.displayStats, ...EVERY_SPEC_STATS.map(s => UnitStat.fromStat(s)).filter(s => !config.displayStats.some((d: any) => d.equals(s)))];
	const { groups } = buildRows(player, shown);
	const a = computeStatAttribution(player.getCurrentStats(), player.getBonusStats(), player.getDebuffStats(), config.modifyDisplayStats ? config.modifyDisplayStats(player) : {}, config.overwriteDisplayStats?.(player));
	const t = (k: string) => i18n.t('sidebar.character_stats.' + k);
	const out: any[] = [], dual = player.isDualWielding();
	const pc = (v: number) => v.toFixed(2) + '%';
	for (const g of groups) {
		const rows: string[][] = [];
		for (const r of g.rows) {
			if (r.kind === 'stat') {
				const main = statDisplayString(player, a.final, r.displayStat.stat, true);
				const off = dual && r.displayStat.offHandStat ? statDisplayString(player, a.final, r.displayStat.offHandStat, true) : main;
				rows.push([r.displayStat.stat.getShortName(player.getClass()), off !== main ? `MH ${main}, OH ${off}` : main]);
			} else if (r.kind === 'melee-crit-cap' && shouldShowMeleeCritCap(player)) {
				const c = player.getMeleeCritCapInfo();
				if (c) rows.push([t('crit_cap.label') === 'sidebar.character_stats.crit_cap.label' ? 'White hit crit cap' : t('crit_cap.label'), meleeCritCapDisplayString(c.delta)]);
			} else if (shouldShowCritImmunity(player)) {
				if (r.kind === 'miss') rows.push([t('tank_caps.miss_label'), pc(player.getMissChanceInfo().total)]);
				if (r.kind === 'avoidance') rows.push([t('tank_caps.avoidance_label'), pc(player.getAvoidanceInfo().total) + (config.spec === Spec.SpecProtectionPaladin ? t('tank_caps.with_holy_shield') : '')]);
				if (r.kind === 'crit-immunity') rows.push([t('tank_caps.crit_immunity_label'), critImmunityCapDisplayString(player)]);
			}
		}
		out.push({ title: g.key === 'primary' ? '' : t('groups.' + g.key), rows });
	}
	const key = weaponSkillsInGroups(config.displayWeaponSkillGroups ?? []);
	const skills = getClassWeaponSkills(player.getClass()).filter(s => key.includes(s));
	if (skills.length) out.push({ title: t('weapon_skill'), rows: skills.map(s => [translateWeaponSkill(s), String(weaponSkillValue(player.getCurrentStats().weaponSkills, s) || MAX_WEAPON_SKILL)]) });
	return out;
};

// ---- what the phone shows for a spec
const picture = (a: any) => a?.iconUrl?.match(/([\w-]+)\.(?:jpg|png|webp)/)?.[1];
const idOf = (a: any) => (a?.spellId ? { spell: a.spellId } : a?.itemId ? { item: a.itemId } : picture(a) ? { icon: picture(a) } : {});
const words = (t: any) => (typeof t === 'string' ? t.replace(/<\/p>\s*<p>/g, ' ').replace(/<[^>]*>/g, '').trim() || undefined : undefined);
const needOf = (x: Host, show: (p: any) => boolean, trees: any[]): string | boolean => {
	const was = x.player.getTalentsString();
	const blank = trees.map(t => t.talents.map(() => 0));
	const text = (t: number[][]) => t.map(p => p.join('')).join('-');
	const seen = (t: number[][]) => { x.player.setTalentsString(text(t)); try { return !!show(x.player); } catch { return false; } };
	let out: string | boolean = false;
	if (seen(blank)) out = true;
	else for (let i = 0; i < trees.length && out === false; i++) for (let k = 0; k < trees[i].talents.length; k++) {
		const t = blank.map(p => p.slice());
		t[i][k] = trees[i].talents[k].maxPoints;
		if (seen(t)) { out = trees[i].talents[k].fieldName; break; }
	}
	x.player.setTalentsString(was);
	return out;
};
// on which of the other choices it depends whether a choice is there: { id, values }[]
const whenOf = (x: Host, g: Given, given: Given[], trees: any[]) => {
	const { player } = x, was = player.getTalentsString(), out: any[] = [];
	const shown = () => { try { return !!g.input.showWhen(player); } catch { return false; } };
	player.setTalentsString(trees.map(t => t.talents.map((a: any) => a.maxPoints).join('')).join('-'));
	for (const o of given) {
		if (o === g || o.kind === 'number' || !!o.rotation !== !!g.rotation) continue;
		const now = o.input.getValue(player), all = o.kind === 'bool' ? [false, true] : iconEnumValues(o.input, player).map((v: any) => v.value), yes: any[] = [];
		for (const v of all) { o.input.setValue(player, v); if (shown()) yes.push(v); }
		if (yes.length && yes.length < all.length) out.push({ id: o.id, values: yes });
		o.input.setValue(player, now);
	}
	player.setTalentsString(was);
	return out;
};
const specOut = async (config: any) => {
	const key = Spec[config.spec], x = await make(key);
	const { player, sim } = x, db = Database.getSync() as any;
	const cls = CLASS(player.getClass()), trees = TREES[cls.toLowerCase()];
	const given = inputsOf(config), ready = readyOf(x);
	const defaults = snapshot(x, given, ready);
	const gathered: any[] = [];
	const union = (into: any[], list: any[]) => { for (const v of list) if (!into.includes(v)) into.push(v); };
	const picks: any[] = [], more: number[] = [];
	const consumables = () => { // (which poisons and stones are offered depends on the weapons, so with each of the builds)
		const c: any = consumeConfigs(player, db);
		const pick = (title: string, e: any, field?: string) => {
			if (!e) return;
			const show = e.showWhen ? !!e.showWhen(player) : true;
			const ids = show ? iconEnumValues(e, player).filter((v: any) => v.value && (!v.showWhen || v.showWhen(player))).map((v: any) => v.value) : [];
			if (!ids.length) return;
			let p = picks.find(p => p.title === title && p.field === field);
			if (!p) picks.push((p = { title, field, ids: [] }));
			union(p.ids, ids);
		};
		pick('Flask', c.flask, 'flaskId'); pick('Food', c.food, 'foodId');
		for (const e of c.elixirs) pick(e.tooltip, e);
		for (const e of [...c.miscGroups, ...c.foodGroups, ...c.holidayGroups]) pick(e.tooltip, e);
		for (const e of c.scrolls) pick('Scroll: ' + e.tooltip, e);
		pick('Potion', c.offensivePotion, 'offensivePotId'); pick('Mana or energy potion', c.resourcePotion, 'resourcePotId'); pick('Defensive potion', c.defensivePotion, 'defensivePotId');
		pick('Conjured item', c.conjured, 'conjuredId'); pick('Explosive', c.explosive, 'explosiveId');
		pick('Main hand stone or oil', c.mhImbue, 'mhImbueId'); pick('Main hand poison', c.mhWeaponImbue, 'mhWeaponImbueId'); pick('Off hand stone or oil', c.ohImbue, 'ohImbueId'); pick('Off hand poison', c.ohWeaponImbue, 'ohWeaponImbueId');
		for (const t of [c.dragonbreathChili, ...c.explosiveExtras, ...c.miscOffensive, ...c.miscDefensive, ...c.holiday]) if (t && (!t.showWhen || t.showWhen(player))) union(more, [t.consumable.id]);
	};
	consumables();
	const builds: any[] = [];
	for (const b of config.presets.builds || []) {
		applyIndividualDefaults(x.host); applyBuild(b, x.host); settle(x);
		gathered.push(1); consumables();
		const s: any = snapshot(x, given, ready);
		for (const k of ['raid', 'party', 'me', 'debuffs', 'fight', 'inFront', 'swap']) if (same(s[k], (defaults as any)[k])) delete s[k]; else if (s[k] === undefined) s[k] = false;
		builds.push({ name: b.name, group: b.group || undefined, ...s });
	}
	applyIndividualDefaults(x.host);
	const hands = picks.filter(p => p.field === 'mhImbueId' || p.field === 'ohImbueId');
	for (const a of hands) for (const b of hands) union(a.ids, b.ids);
	// gear alone, where no build has it
	const known = builds.map(b => JSON.stringify(b.gear));
	const gear = (config.presets.gear || []).map((g: any) => ({ name: g.name, group: g.group || undefined, gear: gearOut(sim.db.lookupEquipmentSpec(g.gear).asSpec()) })).filter((g: any) => !known.includes(JSON.stringify(g.gear)));
	const opts = given.map(({ id, input, kind, rotation, head }) => {
		const o: any = { id, kind, rotation, head, label: input.label || undefined, tip: words(input.labelTooltip), ...idOf(input.actionId) };
		if (input.showWhen) {
			const when = whenOf(x, { id, input, kind, rotation }, given, trees), by = when.map(w => given.find(g => g.id === w.id)!), was = by.map(g => g.input.getValue(player));
			by.forEach((g, i) => g.input.setValue(player, when[i].values[0]));
			const n = needOf(x, input.showWhen, trees);
			by.forEach((g, i) => g.input.setValue(player, was[i]));
			if (n !== true) o.need = n || undefined;
			if (when.length) o.when = when; else if (n === false && !input.showWhen(player)) o.hidden = true;
		}
		if (kind === 'enum') o.values = iconEnumValues(input, player).map((v: any) => ({ v: v.value, name: v.name || v.text || words(v.tooltip), ...idOf(v.actionId) }));
		if (kind === 'number') { o.max = input.max; o.float = input.float || undefined; o.low = input.positive ? 0 : undefined; }
		if (kind === 'bool' && input.value !== undefined) o.value = input.value;
		return o;
	});
	// Simple is offered where the page starts with it or a build uses it; the lists beside it only where one of those does
	const used = [defaults, ...builds].map((b: any) => b.rotation), simple = used.includes('Simple');
	const names = used.every(u => u === 'Simple') ? ['Simple'] : ready.map(r => r.name).filter(n => simple || n !== 'Simple');
	// buffs
	const snap = () => ({ raid: sim.raid.getBuffs(), party: player.getParty().getBuffs(), me: player.getBuffs(), debuffs: sim.raid.getDebuffs() }) as any;
	const leaf = (c: any): any => {
		const was = c.getValue(player), writes: any[] = [];
		for (let n = 1; n < (c.states || 2); n++) {
			c.setValue(player, typeof was === 'boolean' ? false : 0); const a = structuredClone(snap());
			c.setValue(player, typeof was === 'boolean' ? true : n); const b = snap();
			for (const k in a) for (const f in b[k]) if (!same(a[k][f], b[k][f]) && !writes[n - 1]) writes[n - 1] = [k, f, b[k][f]];
		}
		c.setValue(player, was);
		if (!writes.length || writes.some(w => !w || w[1] !== writes[0][1])) return null;
		return { name: c.label, on: writes[0][0], field: writes[0][1], values: writes.map(w => w[2]), ...idOf(c.actionId), names: c.rankLabels };
	};
	const shownBuffs = (o: any) => {
		const scope = statOptionScope(o, config), stats = new Set(scope.defaults.map((u: any) => u.getStat()));
		return applyOwnerClassLabels(relevantStatOptions(o, config, stats as any) as any, player).filter((q: any) => !q.config.showWhen || q.config.showWhen(player)).flatMap((q: any) => (q.config.inputs ? q.config.inputs.filter((i: any) => !i.showWhen || i.showWhen(player)).map(leaf) : q.config.setValue ? [leaf(q.config)] : [])).filter(Boolean);
	};
	return {
		key, class: cls, name: player.getPlayerSpec().friendlyName, tank: player.getPlayerSpec().isTankSpec || undefined, dual: player.getPlayerSpec().canDualWield || undefined,
		races: getClassRaces(player.getClass()).map(r => Race[r].replace('Race', '')), defaults, builds, gear, talents: (config.presets.talents || []).map((t: any) => ({ name: t.name, text: t.data.talentsString })),
		opts: simple ? opts : opts.filter(o => !o.rotation), rotations: names, picks, more, buffs: shownBuffs(BUFFS_CONFIG), party: shownBuffs(PARTY_BUFFS_CONFIG), debuffs: shownBuffs(DEBUFFS_CONFIG),
	};
};

let held: Host | undefined;
const json = async (f: () => any) => JSON.stringify(await f());
(globalThis as any).brain = {
	// for the phone's lists, made once for each version
	lists: () => json(async () => {
		const specs: any[] = [];
		for (const c of CONFIGS) if ((PlayerSpecs.fromProto((c as any).spec) as any).launch.status >= LaunchStatus.Alpha) specs.push(await specOut(c));
		const db = Database.getSync() as any, classes = [...new Set(specs.map(s => s.class))];
		const who = (test: (spec: any) => boolean) => { let m = 0; classes.forEach((c, i) => { if (specs.some(s => s.class === c && test(PlayerSpecs.fromProto((Spec as any)[s.key])))) m |= 1 << i; }); return m; };
		const items: any = {};
		for (const i of db.getAllItems()) items[i.id] = who(s => canEquipItem(i, s, undefined));
		return { specs, classes, items, trees: Object.fromEntries(Object.entries(TREES).map(([k, v]) => [k.toUpperCase(), v])), stand: STAND_IN, phase: CURRENT_PHASE, carried: [...Object.values(PARTY_BUFF_ITEM_IDS), ...Object.values(DEBUFF_ITEM_IDS)].flat() };
	}),
	// one simulation: the request, and afterwards its stats
	request: (key: string, wish: string, seed: string) => json(async () => {
		held = await make(key);
		const w = JSON.parse(wish), left = apply(held, w);
		return { left, request: requestOf(held, Math.max(100, Math.min(100000, Math.floor(w.fights || 12500))), seed) };
	}),
	stats: (stats: string) => json(() => statsOf(held!, JSON.parse(stats))),
	// for the tests: what their page sends by itself, and the same through the phone's words
	page: (key: string, build: number, seed: string) => json(async () => {
		held = await make(key);
		const b = (held.config.presets.builds || [])[build];
		if (b) { applyBuild(b, held.host); settle(held); }
		const s = snapshot(held, inputsOf(held.config), readyOf(held));
		return { wish: { ...s, gear: s.gear.map(g => (g ? { id: g.id, enchant: g.e, suffix: g.s } : {})) }, request: requestOf(held, 2000, seed) };
	}),
};
