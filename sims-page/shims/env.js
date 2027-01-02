// what the page's code expects of a browser, as far as it is used here
(function (g) {
	var files = {};
	g.brainFile = function (name, text) { files[name] = text; };
	g.console = g.console || { log() {}, warn() {}, error() {}, debug() {}, info() {} };
	g.performance = g.performance || { now: () => 0, getEntriesByType: () => [] };
	g.queueMicrotask = g.queueMicrotask || (f => { Promise.resolve().then(f); });
	g.setTimeout = g.setTimeout || (f => { Promise.resolve().then(f); return 0; }); g.clearTimeout = g.clearTimeout || (() => {});
	g.structuredClone = g.structuredClone || (v => v === undefined ? v : clone(v));
	function clone(v) { if (v === null || typeof v !== 'object') return v; if (Array.isArray(v)) return v.map(clone); if (v instanceof Map) return new Map([...v].map(([k, x]) => [clone(k), clone(x)])); if (v instanceof Set) return new Set([...v].map(clone)); if (ArrayBuffer.isView(v)) return v.slice(); const o = {}; for (const k of Object.keys(v)) o[k] = clone(v[k]); return o; }
	// numbers as in American English, which is all that the page's code asks for here
	g.Intl = g.Intl || { NumberFormat: function (_, o) { o = o || {}; this.format = v => {
		if (o.style === 'percent') v *= 100;
		const most = o.maximumFractionDigits === undefined ? 2 : o.maximumFractionDigits, least = o.minimumFractionDigits || 0;
		let [a, b = ''] = Number(v).toFixed(most).split('.');
		while (b.length > least && b.endsWith('0')) b = b.slice(0, -1);
		if (o.useGrouping !== false) a = a.replace(/\B(?=(\d{3})+$)/g, ',');
		return a + (b ? '.' + b : '') + (o.style === 'percent' ? '%' : '');
	}; } };
	var n = 0;
	g.AbortSignal = g.AbortSignal || { timeout: () => undefined, any: () => undefined, abort: () => undefined }; g.AbortController = g.AbortController || function () { this.signal = { aborted: false, addEventListener() {}, removeEventListener() {} }; this.abort = () => {}; };
	g.crypto = g.crypto || { randomUUID: () => 'id' + ++n, getRandomValues: a => a };
	g.fetch = u => { const t = files[String(u).split('/').pop()]; return t === undefined ? Promise.reject(new Error('no ' + u)) : Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(JSON.parse(t)) }); };
	g.URL = g.URL || function (u) { const s = String(u); this.href = s; this.searchParams = { set() {}, append() {}, get: () => null }; this.hash = ''; this.search = ''; this.pathname = s; this.toString = () => this.href; };
	g.TextEncoder = g.TextEncoder || function () { this.encode = s => { const u = unescape(encodeURIComponent(s)), a = new Uint8Array(u.length); for (let i = 0; i < u.length; i++) a[i] = u.charCodeAt(i); return a; }; };
	g.TextDecoder = g.TextDecoder || function () { this.decode = a => { let s = ''; for (const c of a || []) s += String.fromCharCode(c); return decodeURIComponent(escape(s)); }; };
})(globalThis);
