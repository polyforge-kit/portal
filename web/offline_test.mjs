import fs from 'node:fs';
import vm from 'node:vm';

const app = fs.readFileSync(new URL('./app.js', import.meta.url), 'utf8');
const html = fs.readFileSync(new URL('./index.html', import.meta.url), 'utf8');
const css = fs.readFileSync(new URL('./styles.css', import.meta.url), 'utf8');

class Element {
  constructor() { this.dataset = {}; this.style = { setProperty() {} }; this.innerHTML = ''; this.textContent = ''; this.value = ''; this.hidden = false; this.disabled = false; }
  addEventListener() {}
  setAttribute(name, value) { this[name] = value; }
  focus() {}
  closest() { return this; }
  showModal() { this.open = true; }
  close() { this.open = false; }
}

const elements = new Map();
for (const id of ['view','refresh','project-scope','shell-status','page-kicker','page-title','drawer','drawer-content','modal','modal-content','toast']) elements.set(`#${id}`, new Element());
const nav = ['overview','projects','delivery','tests','services','settings'].map(value => { const item = new Element(); item.dataset.nav = value; return item; });
const document = {
  documentElement: new Element(),
  body: new Element(),
  querySelector(selector) { return elements.get(selector) || null; },
  querySelectorAll(selector) { return selector === '[data-nav]' ? nav : []; },
  addEventListener() {},
};

const overview = {
  report: { overall_status: 'partial', observed_at: '2026-11-23T12:00:00Z' },
  summary_facts: { project_count: 1, project_count_quality: 'verified', work_item_count: null, work_item_count_quality: 'unknown' },
  projects: [{ project_id: 'portal', identity: { name: 'Portal', quality: 'verified', pm_project_key: 'PORTAL' }, owner: { inventory_ref: 'owner', account_id: null, quality: 'unknown' }, work: { total: { value: null, quality: 'unknown' }, items: [] }, delivery: { build: { items: [] }, test: { items: [] }, publish: { items: [] } }, git: { quality: 'verified', head: 'abc' }, updated_at: null }],
  sources: [{ source_id: 'pm', status: 'unavailable', observed_at: '2026-11-23T12:00:00Z', latest_source_updated_at: null, truncated: false, stale: false, error_code: 'source_unavailable' }],
  evidence: [], unknowns: [{ field: 'source.pm', source_id: 'pm', reason: 'source_unavailable' }], conflicts: [],
  team: { agents: { items: [], quality: 'unknown' }, blockers: { items: [], quality: 'self_report' } },
};
const definition = { project_id: 'portal', pipeline_id: 'delivery', revision: 1, nodes: { build: { enabled: true, target_id: 'macos-electron', input_from: '' }, test: { enabled: false, target_id: 'macos-electron', input_from: 'build' }, publish: { enabled: false, target_id: 'macos-developer-id', input_from: 'build' } } };
const fetch = async path => ({ ok: true, status: 200, async json() { if (path === '/api/v1/overview') return overview; if (path === '/api/v1/control/bootstrap') return { control_token: 'test-token' }; if (String(path).includes('/pipeline-runs')) return { items: [] }; if (String(path).endsWith('/pipeline')) return definition; throw new Error(`unexpected path ${path}`); } });
const context = vm.createContext({ document, window: { addEventListener() {} }, location: { hash: '#overview' }, localStorage: { getItem() { return null; }, setItem() {} }, fetch, Intl, Date, FormData, crypto: { randomUUID() { return 'request-1'; } }, setTimeout() {}, console });
vm.runInContext(app, context, { filename: 'app.js' });
await new Promise(resolve => setImmediate(resolve));

function assert(condition, message) { if (!condition) throw new Error(message); }
assert(elements.get('#view').innerHTML.includes('当前事实'), 'overview did not render');
assert(elements.get('#view').innerHTML.includes('unknown'), 'unknown quality was not preserved');

for (const page of ['projects','tests','services','settings']) {
  context.location.hash = `#${page}`;
  vm.runInContext('route()', context);
  await new Promise(resolve => setImmediate(resolve));
  assert(elements.get('#view').innerHTML.length > 100, `${page} did not render`);
}
const settings = elements.get('#view').innerHTML;
let previous = -1;
for (const theme of ['laser','gradient','lavender','tiffany','orange','apricot','yellow','cabernet','glacier','blue','teal','green','coral']) {
  const index = settings.indexOf(`data-value="${theme}"`);
  assert(index > previous, `theme order is wrong at ${theme}`);
  previous = index;
}

context.location.hash = '#delivery';
vm.runInContext("state.projectId='portal'; route()", context);
await new Promise(resolve => setImmediate(resolve));
await new Promise(resolve => setImmediate(resolve));
assert(elements.get('#view').innerHTML.includes('unsupported_owner_idempotency'), 'delivery compatibility boundary is missing');
assert(!/setInterval|demoJobs|mock/i.test(app), 'production app contains simulation machinery');
assert(!/font-size\s*:[^;}]*vw/i.test(css), 'viewport-scaled font size is present');
for (const id of ['view','project-scope','drawer','modal']) assert(html.includes(`id="${id}"`), `missing DOM anchor ${id}`);

console.log('offline portal DOM states: ok');
