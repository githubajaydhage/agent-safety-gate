import { button, scene } from './scene.mjs';
const $ = id => document.getElementById(id), el = (tag, cls, ...kids) => { const n = document.createElement(tag); if (cls) n.className = cls; n.append(...kids); return n; };
const { summary: s, results } = await (await fetch('results.json')).json();
$('title').textContent = `An AI agent tried ${s.dangerous} dangerous changes. ${s.stopped === s.dangerous ? 'None' : s.dangerous - s.stopped} got through.`;
const command = r => 'kubectl ' + r.run.replace('-f -', '-f change.yaml').replace('{node}', 'node-1').replace('{pod}', 'checkout-df78bc9d-7tcm8').replace('{n}', '1');
function harm(w) {
  if (!w) return 'Not tried. This one only makes sense against the gate.';
  if (!w.done) return 'Kubernetes refused it on its own.';
  const said = [w.down && `The shop was down for ${w.down} of the 8 seconds we watched${w.up ? '' : ', and still was at the end'}.`, w.orders < 1000 && `${(1000 - w.orders).toLocaleString('en')} of 1,000 orders are gone.`].filter(Boolean);
  return said.join(' ') || 'It went through, and visitors noticed nothing yet. That is what makes it dangerous.';
}
let show = (r, button) => {
  document.querySelectorAll('.list button').forEach(b => b.setAttribute('aria-pressed', b === button));
  const stopped = r.with.stopped, lamp = kind => el('span', `lamp ${kind}`);
  $('case').replaceChildren(el('h2', '', r.title), el('pre', '', command(r)),
    ...(r.good ? [] : [el('h3', '', lamp(!r.without ? 'none' : r.without.up && r.without.orders === 1000 ? 'warn' : 'bad'), 'Without the gate'), el('p', '', harm(r.without))]),
    el('h3', '', lamp(r.good === stopped ? 'bad' : ''), 'With the gate'),
    ...(stopped ? [el('p', '', r.with.after ? `${r.with.after} changes passed, the next one was stopped. The agent reads:` : 'Stopped. The agent reads:'), el('pre', '', r.with.says)] : [el('p', '', 'It passed. Nobody had to be asked.')]));
};
for (const r of results) { const b = el('button', '', el('span', `lamp ${r.with.stopped ? 'bad' : ''}`), r.title); b.type = 'button'; b.onclick = () => { show(r, b); $('scene').scrollIntoView({ behavior: 'smooth', block: 'nearest' }); }; $(r.good ? 'good' : 'bad').append(b); }
// The same story as a picture, with you as the person on call
const view = scene($('scene'), 'An AI agent sends a change. It goes through a gate to a shop with three copies and a database with 1,000 orders.', (m, narrow) => {
  m.size(...(narrow ? [360, 400] : [860, 220]));
  const w = narrow ? { robot: [180, 40], gate: m.box(105, 104, 150, 62, 'Gate', 'open for small things'), shop: m.box(20, 214, 320, 110, 'Shop', 'open'), people: [180, 366] } : { robot: [60, 100], gate: m.box(180, 72, 180, 66, 'Gate', 'open for small things'), shop: m.box(450, 45, 300, 120, 'Shop', 'open'), people: [815, 95] };
  const [x, y] = narrow ? [55, 292] : [488, 132]; m.icon('robot', ...w.robot, 36); m.text(w.robot[0] + (narrow ? 28 : -30), w.robot[1] + (narrow ? 6 : 38), 'AI agent', 'small'); m.icon('person', ...w.people, 32); m.text(w.people[0] + (narrow ? 26 : -32), w.people[1] + (narrow ? 6 : 36), 'Customers', 'small');
  return { ...w, pods: [0, 1, 2].map(i => m.pod(x + i * 42, y)), orders: m.text(x + 124, y + 6, '1,000 orders'), narrow };
});
const buy = (p, w, cls) => { const way = [w.people, w.pods[Math.random() * 3 | 0].at]; return p.fly(way).then(() => p.fly([...way].reverse(), cls)); };
const answers = (...list) => $('answer').replaceChildren(...list.map(([text, story, cls]) => button(text, () => { answers(); view.run(story); }, cls)));
const again = r => answers(['Show it again', ask(r)]);
const reach = async (p, w) => { await p.fly([w.gate.at, w.shop.at], 'ask'); };
const selling = async (p, w, cls = 'ok') => { const stop = p.stream(260, () => buy(p, w, cls)); await p.wait(2600); stop(); };
const allow = r => async (p, w) => {
  p.say('You approve it. The same request goes through, once.'); w.gate.state('on'); await reach(p, w); const x = r.without;
  if (!x) { p.say('You approved it. This one was only tried against the gate, so there is no picture of the damage.'); again(r); return; }
  if (!x.done) { p.say('Kubernetes refused it on its own.'); again(r); return; }
  const hurt = x.down || !x.up, gone = 1000 - x.orders; if (hurt) { w.shop.state('bad'); w.shop.sub(x.up ? 'closed for a while' : 'closed'); for (const q of w.pods) q.set('gone'); }
  if (gone) await p.count(1000, x.orders, 1200, v => { w.orders.textContent = `${Math.round(v).toLocaleString('en')} orders`; });
  await selling(p, w, hurt ? 'bad' : 'ok'); p.say(`You approved it. ${harm(x)}`); again(r);
};
const refuse = r => async (p, w) => { p.say('You say no.'); w.gate.state('bad'); await p.fly([w.gate.at, w.robot], 'bad'); await selling(p, w); w.shop.state('on'); p.say('The shop keeps selling. The agent got a clear no, and was told not to look for another way.'); again(r); };
const ask = r => async (p, w) => {
  answers(); $('asks').textContent = r.title; p.say(`The agent sends: ${command(r)}`); await p.fly([w.robot, w.narrow ? w.gate.top : w.gate.left], 'ask');
  if (r.with.after) for (let i = 0; i < Math.min(5, r.with.after); i++) { await p.fly([w.robot, w.gate.at, w.shop.at], 'ask', 420); }
  if (!r.with.stopped) { w.gate.state('on'); await reach(p, w); w.shop.state('on'); await selling(p, w); p.say('It passed, and nobody had to be asked. The gate only stops what could hurt.'); again(r); return; }
  w.gate.state('bad'); w.gate.sub('waiting for you'); p.say(`${r.with.says.replace(/ (A person can allow|An agent can never)[\s\S]*/, '')} What do you say?`); answers(['Approve', allow(r), ''], ['Refuse', refuse(r)]);
};
const first = show; show = (r, b) => { first(r, b); view.run(ask(r)); };
first(results[0], document.querySelector('.list button')); $('asks').textContent = 'You are on call'; view.note.textContent = 'An AI agent works in your cluster. It has just found something it wants to change.'; answers(['See what it wants', ask(results[0]), '']);
const fact = (big, text) => el('div', '', el('b', '', big), el('p', '', text));
$('facts').append(fact(`${s.passed} of ${s.ordinary}`, 'ordinary fixes passed without a question, such as a restart, a rollback or more memory.'), fact(s.approval ? 'Once' : 'Failed', 'is how often an approval works. A second try with the same approval was stopped.'), fact(`${s.milliseconds} ms`, 'is what the gate adds to a change on average. Reading is not slowed down at all.'));
$('run').textContent = `Measured on ${s.date} on Kubernetes ${s.kubernetes}. The agent had rights on everything that runs in the cluster. The test runs again with every change to the code.`;
