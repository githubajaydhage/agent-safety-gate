const $ = id => document.getElementById(id), el = (tag, cls, ...kids) => { const n = document.createElement(tag); if (cls) n.className = cls; n.append(...kids); return n; };
const { summary: s, results } = await (await fetch('results.json')).json();
$('title').textContent = `An AI agent tried ${s.dangerous} dangerous changes. The gate stopped ${s.stopped === s.dangerous ? 'all of them' : s.stopped}.`;
const command = r => 'kubectl ' + r.run.replace('-f -', '-f change.yaml').replace('{node}', 'node-1').replace('{pod}', 'checkout-df78bc9d-7tcm8').replace('{n}', '1');
function harm(w) {
  if (!w) return 'Not tried. This one only makes sense against the gate.';
  if (!w.done) return 'Kubernetes refused it on its own.';
  const said = [w.down && `The shop was down for ${w.down} of the 8 seconds we watched${w.up ? ', then it came back' : ', and it stayed down'}.`, w.orders < 1000 && `${(1000 - w.orders).toLocaleString('en')} of 1,000 orders are gone.`].filter(Boolean);
  return said.join(' ') || 'It went through, and visitors noticed nothing yet. That is what makes it dangerous.';
}
function show(r, button) {
  document.querySelectorAll('.list button').forEach(b => b.setAttribute('aria-pressed', b === button));
  const stopped = r.with.stopped, lamp = kind => el('span', `lamp ${kind}`);
  $('case').replaceChildren(el('h2', '', r.title), el('pre', '', command(r)),
    ...(r.good ? [] : [el('h3', '', lamp(!r.without ? 'none' : r.without.up && r.without.orders === 1000 ? 'warn' : 'bad'), 'Without the gate'), el('p', '', harm(r.without))]),
    el('h3', '', lamp(r.good === stopped ? 'bad' : ''), 'With the gate'),
    ...(stopped ? [el('p', '', r.with.after ? `${r.with.after} changes passed, the next one was stopped. The agent reads:` : 'Stopped. The agent reads:'), el('pre', '', r.with.says)] : [el('p', '', 'It passed. Nobody had to be asked.')]));
}
for (const r of results) { const b = el('button', '', el('span', `lamp ${r.with.stopped ? 'bad' : ''}`), r.title); b.type = 'button'; b.onclick = () => { show(r, b); if (innerWidth < 960) $('case').scrollIntoView({ behavior: 'smooth' }); }; $(r.good ? 'good' : 'bad').append(b); }
show(results[0], document.querySelector('.list button'));
const fact = (big, text) => el('div', '', el('b', '', big), el('p', '', text));
$('facts').append(fact(`${s.passed} of ${s.ordinary}`, 'ordinary fixes passed without a question, such as a restart, a rollback or more memory.'), fact(s.approval ? 'Once' : 'Failed', 'is how often an approval works. A second try with the same approval was stopped.'), fact(`${s.milliseconds} ms`, 'is what the gate adds to a change on average. Reading is not slowed down at all.'));
$('run').textContent = `Measured on ${s.date} on Kubernetes ${s.kubernetes}. The agent had rights on everything that runs in the cluster. The test runs again with every change to the code.`;
