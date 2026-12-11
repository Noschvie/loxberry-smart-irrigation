// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
//
// Dialog handling of internal/viewer/web/static/app.js (plan step 5, V04)
// against a minimal DOM stand-in.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../../internal/viewer/web/static/app.js'), 'utf8');

class Events {
  constructor() { this.listeners = {}; }
  addEventListener(type, fn, opts) { (this.listeners[type] ||= []).push({ fn, once: opts && opts.once }); }
  dispatch(type, event = {}) {
    const list = this.listeners[type] || [];
    this.listeners[type] = list.filter((l) => !l.once);
    for (const l of list) l.fn(event);
  }
}
class Node extends Events {}
class Element extends Node {}
class HTMLElement extends Element {
  constructor(dataset = {}) { super(); this.dataset = dataset; this.isConnected = true; this.focused = 0; }
  closest(selector) { return selector === '[data-dialog-open]' && this.dataset.dialogOpen ? this : null; }
  focus() { this.focused++; }
}
class HTMLDialogElement extends HTMLElement {
  constructor() { super(); this.open = false; this.opened = 0; }
  showModal() { this.open = true; this.opened++; }
  close() { this.open = false; this.dispatch('close'); }
}

function load() {
  const elements = {};
  const document = new Events();
  document.documentElement = { dataset: {} };
  document.querySelectorAll = () => [];
  document.querySelector = (selector) => elements[selector] || null;
  document.getElementById = (id) => elements[id] || null;
  const context = {
    document, Node, Element, HTMLElement, HTMLDialogElement,
    localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    window: { matchMedia: () => ({ matches: false, addEventListener() {} }) },
  };
  vm.runInNewContext(source, context);
  return { document, elements, click: (target) => document.dispatch('click', { target }) };
}

test('trigger opens its dialog modally and gets the focus back on close', () => {
  const { elements, click } = load();
  const dialog = new HTMLDialogElement();
  elements.d = dialog;
  const trigger = new HTMLElement({ dialogOpen: 'd' });
  click(trigger);
  assert.equal(dialog.open, true);
  assert.equal(trigger.focused, 0);
  dialog.close();
  assert.equal(trigger.focused, 1);
  // A second cycle registers a fresh listener, no stale one stays behind.
  click(trigger);
  dialog.close();
  assert.equal(trigger.focused, 2);
});

test('an open dialog is not opened twice and a missing dialog is ignored', () => {
  const { elements, click } = load();
  const dialog = new HTMLDialogElement();
  elements.d = dialog;
  const trigger = new HTMLElement({ dialogOpen: 'd' });
  click(trigger);
  click(trigger);
  assert.equal(dialog.opened, 1);
  dialog.close();
  assert.equal(trigger.focused, 1);
  assert.doesNotThrow(() => click(new HTMLElement({ dialogOpen: 'missing' })));
});

test('focus is not moved to a trigger that left the page', () => {
  const { elements, click } = load();
  const dialog = new HTMLDialogElement();
  elements.d = dialog;
  const trigger = new HTMLElement({ dialogOpen: 'd' });
  click(trigger);
  trigger.isConnected = false;
  dialog.close();
  assert.equal(trigger.focused, 0);
});

test('only a body swap resets the new page scroll position', () => {
  const { document, elements } = load();
  document.body = {};
  const main = { scrollTop: 200 };
  elements['.main-content'] = main;
  document.dispatch('htmx:afterSwap', { detail: { target: {} } });
  assert.equal(main.scrollTop, 200);
  document.dispatch('htmx:afterSwap', { detail: { target: document.body } });
  assert.equal(main.scrollTop, 0);
});
