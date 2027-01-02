// node build.mjs <checkout of wowsims/forever> <out>
import path from 'node:path'; import fs from 'node:fs'; import { createRequire } from 'node:module'; import { pathToFileURL } from 'node:url';
const root = path.resolve(process.argv[2]), out = path.resolve(process.argv[3]), ui = path.join(root, 'ui');
const req = createRequire(path.join(root, 'package.json')), esbuild = req('esbuild');
const { simlPlugin } = await import(pathToFileURL(path.join(root, 'tools/vite/siml.mts')).href);
const siml = simlPlugin();
const here = import.meta.dirname, shim = f => path.join(here, 'shims', f);
const alias = Object.fromEntries(['sim', 'generated', 'worker', 'ui-kit', 'features', 'app', 'specs', 'i18n', 'testing'].map(k => ['@' + k, path.join(ui, k)]));
const STUB = 'module.exports = new Proxy(function(){}, { getPrototypeOf: () => module.exports, get: (t, k) => k === "__esModule" ? true : k === Symbol.toPrimitive ? () => "" : module.exports, apply: () => module.exports, construct: () => ({}) })';
alias['@locales'] = path.join(root, 'assets/locales/en');
const r = await esbuild.build({
	entryPoints: [path.join(here, 'brain.ts')], bundle: true, outfile: out, format: 'iife', banner: { js: fs.readFileSync(shim('env.js'), 'utf8') }, platform: 'neutral', mainFields: ['module', 'main'], conditions: ['import', 'browser', 'default'], target: 'es2017', minify: !process.env.PLAIN, legalComments: 'none', metafile: true,
	nodePaths: [path.join(root, 'node_modules')], alias, define: { 'process.env.NODE_ENV': '"production"', 'import.meta.env': '{}' }, loader: { '.css': 'empty', '.svg': 'empty', '.png': 'empty' }, jsx: 'automatic', logLevel: 'warning', logOverride: { bigint: 'silent' },
	plugins: [{ name: 'shims', setup(b) {
		b.onResolve({ filter: /^all-(specs|trees)$/ }, a => ({ path: a.path, namespace: 'all' }));
		b.onLoad({ filter: /.*/, namespace: 'all' }, a => {
			if (a.path === 'all-trees') { const d = path.join(ui, 'sim/talents/trees'); return { contents: 'export default {' + fs.readdirSync(d).filter(f => f.endsWith('.json')).map(f => JSON.stringify(f.slice(0, -5)) + ':' + fs.readFileSync(path.join(d, f), 'utf8')).join(',') + '}', loader: 'js' }; }
			const d = path.join(ui, 'specs'), l = fs.readdirSync(d).flatMap(c => fs.statSync(path.join(d, c)).isDirectory() ? fs.readdirSync(path.join(d, c)).filter(s => fs.existsSync(path.join(d, c, s, 'spec.ts'))).map(s => `${c}/${s}`) : []);
			return { contents: l.map((s, i) => `import s${i} from '@specs/${s}/spec';`).join('\n') + `\nexport default [${l.map((_, i) => 's' + i)}];`, loader: 'js', resolveDir: here };
		});
		b.onResolve({ filter: /worker_pool$/ }, () => ({ path: shim('pool.js') }));
		b.onResolve({ filter: /i18n\/config$|^\.\/config$|^virtual:/ }, a => a.path === './config' && !/[\\/]i18n$/.test(a.resolveDir) ? undefined : { path: shim('i18n.js') });
		b.onResolve({ filter: /^(react|react-dom|react\/jsx-runtime|react-dom\/client|react-i18next|i18next|@sentry\/.*|chart\.js.*|react-chartjs-2|@fortawesome\/.*)$/ }, a => ({ path: a.path, namespace: 'none' }));
		b.onLoad({ filter: /.*/, namespace: 'none' }, () => ({ contents: STUB, loader: 'js' }));
		b.onResolve({ filter: /^(\.|@(sim|ui-kit|features|app|specs|testing)\/)/ }, async a => { if (a.pluginData === 'seen' || a.namespace !== 'file') return; const x = await b.resolve(a.path, { importer: a.importer, resolveDir: a.resolveDir, kind: a.kind, pluginData: 'seen' }); return x.path.endsWith('.tsx') ? { path: x.path, namespace: 'none' } : x; });
		b.onLoad({ filter: /\.siml$/ }, async a => { const x = await siml.transform.call({ addWatchFile() {}, warn: m => console.warn(m), error: m => { throw Error(m.message || m) } }, fs.readFileSync(a.path, "utf8"), a.path); return { contents: typeof x === 'string' ? x : x.code, loader: 'js' } });
	} }],
});
const big = Object.entries(Object.values(r.metafile.outputs)[0].inputs).sort((a, b) => b[1].bytesInOutput - a[1].bytesInOutput).slice(0, +process.env.TOP || 0); for (const [f, x] of big) console.log(x.bytesInOutput, f);
// whose code is in it, under which licenses (packages without a file of their own: what their package.json says)
const packs = [...new Set(Object.entries(Object.values(r.metafile.outputs)[0].inputs).filter(x => x[1].bytesInOutput).map(([f]) => f.match(/^.*node_modules\/(?:@[^/]+\/)?[^/]+/)?.[0]).filter(Boolean).map(f => path.resolve(f)))].sort(); // (names are relative to where this runs)
const words = d => { const p = JSON.parse(fs.readFileSync(path.join(d, 'package.json'), 'utf8')), f = fs.readdirSync(d).find(f => /^licen[cs]e/i.test(f)); return `${p.name} ${p.version}: ${p.license}\n\n${f ? fs.readFileSync(path.join(d, f), 'utf8') : ''}`; };
fs.writeFileSync(path.join(path.dirname(out), 'LICENSES.txt'), ['WoWSims, https://github.com/wowsims/forever\n\n' + fs.readFileSync(path.join(root, 'LICENSE'), 'utf8'), ...packs.map(words)].join('\n\n----------\n\n'));
console.log('bundle', fs.statSync(out).size); process.exit(0);
