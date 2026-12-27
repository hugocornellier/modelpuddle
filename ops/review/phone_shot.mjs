// Phone-width check with real device emulation (CDP). Start Chrome with --headless=new --remote-debugging-port=9334 first.
// usage: node phone_shot.mjs <url> <out.png> [openDetails]
const [url, out, openDetails] = process.argv.slice(2);
const list = await (await fetch('http://127.0.0.1:9334/json/new?about:blank', {method: 'PUT'})).json();
const ws = new WebSocket(list.webSocketDebuggerUrl);
await new Promise(r => ws.onopen = r);
let id = 0; const pending = new Map();
ws.onmessage = m => { const d = JSON.parse(m.data); if (d.id && pending.has(d.id)) { pending.get(d.id)(d.result); pending.delete(d.id); } };
const send = (method, params = {}) => new Promise(r => { const i = ++id; pending.set(i, r); ws.send(JSON.stringify({id: i, method, params})); });
await send('Emulation.setDeviceMetricsOverride', {width: 390, height: 1000, deviceScaleFactor: 1, mobile: true});
await send('Page.enable');
await send('Page.navigate', {url});
await new Promise(r => setTimeout(r, 1500));
if (openDetails) await send('Runtime.evaluate', {expression: "document.querySelectorAll('details').forEach(d => d.open = true)"});
const m = await send('Runtime.evaluate', {expression: "JSON.stringify({inner: innerWidth, docScroll: document.documentElement.scrollWidth, tableBox: (document.querySelector('.table-scroll')||{}).scrollWidth || null})", returnByValue: true});
console.log(url, m.result.value);
const shot = await send('Page.captureScreenshot', {format: 'png'});
(await import('fs')).writeFileSync(out, Buffer.from(shot.data, 'base64'));
ws.close();
