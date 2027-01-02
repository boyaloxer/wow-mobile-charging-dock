// the English words of their page
import translation from '@locales/translation.json';
import character from '@locales/character.json';
const NS = { translation, character };
const t = (key, o = {}) => {
	let ns = o.ns || 'translation', k = String(key);
	if (k.includes(':')) [ns, k] = k.split(':');
	let v = NS[ns]; for (const p of k.split('.')) v = v == null ? undefined : v[p];
	if (typeof v !== 'string') return typeof o.defaultValue === 'string' ? o.defaultValue : k;
	return v.replace(/\{\{\s*(\w+)[^}]*\}\}/g, (_, n) => (o[n] === undefined ? '' : String(o[n])));
};
export default { t, exists: () => true, language: 'en', on() {}, use() { return this; } };
