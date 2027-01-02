// node pack.mjs <checkout> <tag> <folder with page.js>: runs the page's code once, without a browser, for the phone's lists; checks that every setup of their page
// comes out of the phone's words as the same request; and packs both for the Charging Dock
import fs from 'node:fs'; import path from 'node:path'; import vm from 'node:vm'; import zlib from 'node:zlib';
const [root, tag, out] = process.argv.slice(2), code = fs.readFileSync(path.join(out, 'page.js'), 'utf8');
const ctx = vm.createContext({}); vm.runInContext(code, ctx);
ctx.T = fs.readFileSync(path.join(root, 'assets/database/db.json'), 'utf8'); vm.runInContext("brainFile('db.json', T); brainFile('item_first_seen.json', '[]')", ctx);
const call = (f, ...a) => { ctx.A = a; return vm.runInContext(`brain.${f}(...A)`, ctx).then(JSON.parse); };
const lists = await call('lists');
const plain = r => { const c = structuredClone(r), p = c.raid.parties[0].players[0]; delete p.rotation.type; delete p.rotation.simple; if (!p.enableItemSwap) { delete p.itemSwap; delete p.database.items; } return c; };
const diff = (a, b, p = '') => a === b ? [] : typeof a !== 'object' || typeof b !== 'object' || !a || !b ? [`${p}: ${JSON.stringify(a)?.slice(0, 80)} | ${JSON.stringify(b)?.slice(0, 80)}`] : [...new Set([...Object.keys(a), ...Object.keys(b)])].flatMap(k => diff(a[k], b[k], p + '.' + k));
let bad = 0, all = 0;
for (const s of lists.specs) for (let b = -1; b < s.builds.length; b++) {
	const p = await call('page', s.key, b, '7'), q = await call('request', s.key, JSON.stringify({ ...p.wish, fights: 2000 }), '7'), d = diff(plain(p.request), plain(q.request));
	all++;
	if (q.left.length || d.length) { bad++; console.log(s.key, b < 0 ? 'default' : s.builds[b].name, q.left, d.slice(0, 5)); }
}
console.log(`${lists.specs.length} specs, ${all} setups, ${bad} differ`);
if (bad || lists.specs.length < 10) process.exit(1);
fs.writeFileSync(path.join(out, tag + '.json.gz'), zlib.gzipSync(JSON.stringify({ kind: 1, tag, code, lists }), { level: 9 }));
