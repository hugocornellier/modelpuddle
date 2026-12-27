// Drive a headless Chrome (CDP on 127.0.0.1:9333): dev-login as alice, open the CLI's connect URL,
// click Connect, and report the Origin header Chrome actually sent plus where the browser ended up.
const [, , connectURL, loginURL] = process.argv;
const list = await (await fetch('http://127.0.0.1:9333/json/list')).json();
const ws = new WebSocket(list.find(t => t.type === 'page').webSocketDebuggerUrl);
await new Promise(r => ws.addEventListener('open', r, { once: true }));
let id = 0; const pending = new Map(); const events = [];
ws.addEventListener('message', ev => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); } else events.push(m);
});
const send = (method, params = {}) => new Promise(r => { const i = ++id; pending.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const sleep = ms => new Promise(r => setTimeout(r, ms));
const text = async expr => (await send('Runtime.evaluate', { expression: expr, returnByValue: true })).result.result.value;
const redact = s => String(s).replace(/(code|state|code_challenge)=[^&\s"]+/g, '$1=<..>');
await send('Network.enable'); await send('Page.enable'); await send('Log.enable'); await send('Runtime.enable');
await send('Page.navigate', { url: loginURL }); await sleep(1500);
await send('Page.navigate', { url: connectURL }); await sleep(1500);
console.log('connect page :', await text('document.body.innerText.replace(/\\s+/g, " ").slice(0, 90)'));
events.length = 0;
await text('document.querySelector(\'button[value="connect"]\').click(); "clicked"');
await sleep(3000);
const posts = new Set();
for (const e of events) {
  if (e.method === 'Network.requestWillBeSent' && e.params.request.method === 'POST') posts.add(e.params.requestId);
}
for (const e of events) {
  if (e.method === 'Network.requestWillBeSentExtraInfo' && posts.has(e.params.requestId)) {
    const h = Object.fromEntries(Object.entries(e.params.headers).map(([k, v]) => [k.toLowerCase(), v]));
    console.log('POST sent    : Origin =', JSON.stringify(h.origin), '| csrf cookie sent =', /puddle_csrf=/.test(h.cookie || ''));
  }
  if (e.method === 'Network.requestWillBeSent' && e.params.redirectResponse) console.log('redirect     :', e.params.redirectResponse.status, '->', redact(e.params.request.url));
  if (e.method === 'Log.entryAdded') console.log('browser log  :', redact(e.params.entry.text).slice(0, 220));
  if (e.method === 'Runtime.consoleAPICalled') console.log('console      :', redact(JSON.stringify(e.params.args.map(a => a.value))).slice(0, 220));
  if (e.method === 'Network.loadingFailed') console.log('load failed  :', e.params.errorText, e.params.blockedReason || '');
  if (e.method === 'Network.responseReceived') console.log('response     :', e.params.response.status, redact(e.params.response.url));
}
console.log('landed on    :', redact(await text('location.href')), '|', await text('document.body.innerText.replace(/\\s+/g, " ").slice(0, 60)'));
ws.close();
