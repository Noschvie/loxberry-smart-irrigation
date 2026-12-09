// SPDX-License-Identifier: AGPL-3.0-or-later
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const { wallScheduleDays, wallNextSchedule, wallWeek, wallEmoji } = require('../../internal/viewer/web/static/wall-panel');

test('schedule days preserve the JSON contract and CSV fallback', () => {
  assert.deepEqual(wallScheduleDays('[0,1,6]'), [0, 1, 6]);
  assert.deepEqual(wallScheduleDays('1,3,5'), [1, 3, 5]);
  assert.deepEqual(wallScheduleDays(null), []);
  assert.deepEqual(wallScheduleDays('[null,"",false,0,6,7]'), [0, 6]);
});

test('past weekly schedule is found at day +7 without inventing schedules', () => {
  const now = new Date(2026, 11, 7, 12, 0);
  assert.deepEqual(wallNextSchedule({ time: '10:00', days: '[1]' }, now), new Date(2026, 11, 14, 10, 0));
  assert.equal(wallNextSchedule({ time: '10:00', days: '[]' }, now), null);
  assert.equal(wallNextSchedule({ time: '25:00', days: '[1]' }, now), null);
});

test('ISO week and missing weather codes are represented correctly', () => {
  assert.equal(wallWeek(new Date(2021, 0, 1)), 53);
  assert.equal(wallEmoji(null), '—');
  assert.equal(wallEmoji(0), '☀️');
});

function browser() {
  class Element {
    constructor() { this.children = []; this.textContent = ''; this.hidden = false; }
    append(...children) { this.children.push(...children); }
    replaceChildren(...children) { this.children = children; this.textContent = ''; }
  }
  const elements = new Map();
  const get = id => {
    if (!elements.has(id)) elements.set(id, new Element());
    return elements.get(id);
  };
  const labels = {
    base: '/irrigation', loading: 'loading', connected: 'connected', disconnected: 'disconnected',
    unavailable: 'unavailable', stale: 'stale', session: 'session ended', today: 'today', week: 'week',
    updated: 'updated', active: 'active', noSchedules: 'no schedules', zone: 'zone',
    zoneError: 'switching error', conditionClear: 'clear'
  };
  const documentEvents = {};
  const windowEvents = {};
  const requests = [];
  const pending = [];
  const intervals = [];
  const sockets = [];
  let deny = false;
  const response = body => ({ status: 200, ok: true, json: async () => body });
  const fetch = async path => {
    requests.push(path);
    if (deny) return { status: 401, ok: false };
    if (path.endsWith('/api/zones') && pending.length) return pending.shift();
    if (path.endsWith('/api/zones')) return response([{ id: 1, name: '<Zone>', is_active: 0, moisture: 0 }]);
    if (path.endsWith('/api/schedules')) return response([]);
    if (path.endsWith('/api/weather/current')) return response({ current: { temperature: 0, condition: 'clear' } });
    return response({});
  };
  class Socket {
    static OPEN = 1;
    constructor(url) { this.url = String(url); this.readyState = 0; this.events = {}; sockets.push(this); }
    addEventListener(name, fn) { this.events[name] = fn; }
    emit(name, event = {}) { if (this.events[name]) this.events[name](event); }
    open() { this.readyState = 1; this.emit('open'); }
    close() { this.readyState = 3; this.emit('close'); }
  }
  const document = {
    body: { dataset: labels }, documentElement: { lang: 'en' }, hidden: false,
    getElementById: get, createElement: () => new Element(),
    addEventListener: (name, fn) => { documentEvents[name] = fn; }
  };
  const window = {
    location: { href: 'https://example.test/irrigation/wall-panel', protocol: 'https:' },
    addEventListener: (name, fn) => { windowEvents[name] = fn; }
  };
  const context = {
    document, window, fetch, WebSocket: Socket, URL, console,
    setInterval: (fn, delay) => { intervals.push({ fn, delay }); },
    setTimeout: () => 1, clearTimeout: () => {}
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('../../internal/viewer/web/static/wall-panel'), 'utf8'), context);
  return {
    get, requests, pending, intervals, sockets, documentEvents, windowEvents, response,
    deny: () => { deny = true; }
  };
}

const settle = () => new Promise(resolve => setImmediate(resolve));

test('viewer URLs, websocket updates and an in-flight REST response reconcile correctly', async () => {
  const b = browser();
  await settle();
  assert.ok(b.requests.includes('/irrigation/api/zones'));
  assert.equal(b.sockets[0].url, 'wss://example.test/irrigation/ws');
  assert.equal(b.get('weatherTemp').textContent, '0°C');
  assert.equal(b.get('zoneList').children[0].children[1].textContent, '<Zone>');
  assert.equal(b.get('zoneList').children[0].children[2].textContent, '💧 0%');

  let finish;
  b.pending.push(new Promise(resolve => { finish = resolve; }));
  b.sockets[0].open();
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'zone_update', data: { zone_id: 1, is_active: true } }) });
  finish(b.response([{ id: 1, name: '<Zone>', is_active: 0, moisture: 0, moisture_status: 'missing' }]));
  await settle();
  assert.equal(b.get('zoneList').children[0].children[0].className, 'zone-dot active');
  assert.equal(b.get('zoneList').children[0].children[2].textContent, '—');
  assert.match(b.get('irrStatus').textContent, /^1 active/);
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'moisture_update', data: { zone_id: 1, moisture: 0 } }) });
  assert.equal(b.get('zoneList').children[0].children[2].textContent, '💧 0%');
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'zone_error', data: { zone_id: 1 } }) });
  assert.equal(b.get('zoneError').textContent, 'switching error: <Zone>');
});

test('resume replaces the connection without duplicating timers; session expiry hides data', async () => {
  const b = browser();
  await settle();
  b.sockets[0].open();
  await settle();
  b.documentEvents.visibilitychange();
  b.windowEvents.pageshow({ persisted: true });
  await settle();
  assert.equal(b.intervals.length, 4);
  assert.equal(b.sockets.filter(s => s.readyState < 2).length, 1);
  b.deny();
  b.intervals.find(i => i.delay === 30000).fn();
  await settle();
  assert.equal(b.get('panelData').hidden, true);
  assert.equal(b.get('signIn').hidden, false);
  assert.equal(b.get('statusText').textContent, 'session ended');
  assert.equal(b.sockets.filter(s => s.readyState < 2).length, 0);
});
