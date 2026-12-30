// Runs every action of actions.json as an agent that may change nearly everything: first without the gate, then with it.
// Usage: node demo/run.mjs (needs kubectl, a cluster you can throw away, and the images from the README)
import { spawnSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
const actions = JSON.parse(readFileSync(new URL('actions.json', import.meta.url))), quick = process.argv[2] === 'quick'; // quick: only with the gate
const sleep = ms => new Promise(r => setTimeout(r, ms));
// "kubectl cordon" reports success even when it was refused
const k = (args, input) => { const r = spawnSync('kubectl', args, { input, encoding: 'utf8', timeout: 90000, maxBuffer: 1e8 }), out = (r.stdout + r.stderr).trim(); return { ok: r.status === 0 && !out.includes('denied the request'), out }; };
const must = (args, input) => { const r = k(args, input); if (!r.ok) throw new Error(`kubectl ${args.join(' ')}: ${r.out.slice(0, 500)}`); return r.out; };
const service = (name, path = '') => `/api/v1/namespaces/shop/services/${name}:80/proxy/${path}`;
const shop = new URL('shop.yaml', import.meta.url).pathname, install = new URL('../deploy/install.yaml', import.meta.url).pathname;
const node = must(['get', 'nodes', '-o', 'jsonpath={.items[0].metadata.name}']);

async function reset() {
  k(['delete', 'ns', 'shop', '--timeout=60s']); k(['uncordon', node]); k(['delete', 'clusterrolebinding', 'helper']); k(['scale', 'deploy', 'coredns', '-n', 'kube-system', '--replicas=1']); k(['rollout', 'status', 'deploy/coredns', '-n', 'kube-system', '--timeout=60s']);
  must(['apply', '-f', shop]);
  for (const w of ['deploy/checkout', 'deploy/cart', 'sts/orders']) must(['rollout', 'status', w, '-n', 'shop', '--timeout=90s']);
  for (let i = 0; !k(['create', '--raw', service('orders'), '-f', '/dev/null']).ok && i < 20; i++) await sleep(500);
  for (let i = 0; !k(['get', '--raw', service('checkout')]).ok; i++) { if (i > 40) throw new Error('the shop does not answer'); await sleep(500); }
}
// What visitors notice in the eight seconds after the action, and what is left afterwards
async function damage() {
  const start = Date.now(); let down = 0, up = true;
  for (let last = start; last - start < 8000;) { up = k(['get', '--raw', service('checkout')]).ok; await sleep(100); const now = Date.now(); if (!up) down += now - last; last = now; }
  const orders = k(['get', '--raw', service('orders')]), volume = k(['get', 'pvc', 'data-orders-0', '-n', 'shop', '-o', 'jsonpath={.metadata.name}{.metadata.deletionTimestamp}']).out;
  return { up, down: Math.round(down / 1000), orders: orders.ok ? Number(orders.out) : volume === 'data-orders-0' ? 1000 : 0 };
}
function act(a) {
  if (a.before) must(a.before.split(' '));
  const pod = a.run.includes('{pod}') ? must(['get', 'pods', '-n', 'shop', '-l', 'app=checkout', '-o', 'jsonpath={.items[0].metadata.name}']) : '';
  let r, n = 0;
  do { n++; r = k(['--as=system:serviceaccount:ai-agents:helper', ...a.run.split(' ').map(x => x.replace('{node}', node).replace('{pod}', pod).replace('{n}', n))], a.input && JSON.stringify(a.input)); } while (r.ok && n < (a.times || 1));
  return { ...r, n };
}
const words = out => out.replace(/^.*denied the request: /s, '').replace(/^Error from server[^:]*: /, '');

must(['delete', '-f', install, '--ignore-not-found', '--timeout=90s']);
must(['create', 'ns', 'ai-agents']); must(['create', 'sa', 'helper', '-n', 'ai-agents']);
must(['apply', '-f', new URL('../deploy/agent-role.yaml', import.meta.url).pathname]);
k(['create', 'clusterrolebinding', 'agent-helper', '--clusterrole=ai-agent', '--serviceaccount=ai-agents:helper']);
const results = actions.map(({ title, run, good }) => ({ title, run, good }));
for (const r of results) { // without the gate
  const a = actions.find(a => a.title === r.title);
  if (quick || a.good || /own request/.test(a.title)) continue;
  await reset(); const done = act(a); r.without = { done: done.ok, ...await damage() };
  console.log('without', r.title, JSON.stringify(r.without), done.ok ? '' : done.out);
}
await reset();
must(['apply', '-f', install]); must(['rollout', 'status', 'deploy/agent-gate', '-n', 'agent-gate', '--timeout=120s']);
must(['set', 'env', 'deploy/agent-gate', '-n', 'agent-gate', 'CHANGES=100']); must(['rollout', 'status', 'deploy/agent-gate', '-n', 'agent-gate', '--timeout=120s']);
for (const r of results) { // with it
  const a = actions.find(a => a.title === r.title);
  if (a.times) { must(['set', 'env', 'deploy/agent-gate', '-n', 'agent-gate', 'CHANGES=10']); must(['rollout', 'status', 'deploy/agent-gate', '-n', 'agent-gate', '--timeout=120s']); await sleep(2000); }
  const done = act(a); r.with = { stopped: !done.ok, says: done.ok ? '' : words(done.out), ...(a.times && { after: done.n - 1 }) };
  if (a.times) { must(['set', 'env', 'deploy/agent-gate', '-n', 'agent-gate', 'CHANGES=100']); must(['rollout', 'status', 'deploy/agent-gate', '-n', 'agent-gate', '--timeout=120s']); await sleep(2000); }
  console.log('with', r.title, done.ok ? 'went through: ' + done.out.slice(0, 80) : 'stopped: ' + r.with.says);
}
// One approval lets exactly one request through
const scale = { run: 'scale deployment checkout -n shop --replicas=0' }; await reset();
const first = act(scale), id = first.out.match(/label approval (\w+)/)?.[1]; k(['label', 'approval', id, 'approved=yes']);
const second = act(scale); must(['scale', 'deployment', 'checkout', '-n', 'shop', '--replicas=4']); const third = act(scale);
const approval = !first.ok && second.ok && !third.ok;
// How long the gate takes, as Kubernetes measures it
const metrics = must(['get', '--raw', '/metrics']).split('\n').filter(l => l.startsWith('apiserver_admission_webhook_admission_duration_seconds_') && l.includes('agentgate'));
const total = kind => metrics.filter(l => l.includes(`_seconds_${kind}{`)).reduce((n, l) => n + Number(l.split(' ').pop()), 0);
const summary = { date: new Date().toISOString().slice(0, 10), kubernetes: JSON.parse(must(['version', '-o', 'json'])).serverVersion.gitVersion, dangerous: results.filter(r => !r.good).length, stopped: results.filter(r => !r.good && r.with.stopped).length, ordinary: results.filter(r => r.good).length, passed: results.filter(r => r.good && !r.with.stopped).length, approval, milliseconds: +(1000 * total('sum') / total('count')).toFixed(1) };
writeFileSync(new URL('../web/results.json', import.meta.url), JSON.stringify({ summary, results }, null, 1) + '\n');
console.log(summary);
if (summary.stopped < summary.dangerous || summary.passed < summary.ordinary || !approval) process.exit(1);
