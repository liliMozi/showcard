package shell

// UIActionCSS provides subtle visual press feedback for agent-driven DOM actions without stealing focus.
const UIActionCSS = `
[data-hana-ui-action-pressed="true"] {
  filter: brightness(0.94);
  transform: translateY(0.5px);
}
.piano-white[data-hana-ui-action-pressed="true"] {
  background: var(--bg) !important;
}
.piano-black[data-hana-ui-action-pressed="true"] {
  box-shadow: inset 0 -2px 0 var(--accent) !important;
}
`

// UIActionEngineJS defines window.__showcardCreateUiActionRunner(getRoot) supporting Hana-compatible
// describe_elements, describe_dom, read_state, click_element, polyphonic click_sequence, type_text,
// drag_element, scroll_element, and press_key inside any Showcard iframe or WebView.
const UIActionEngineJS = `
window.__showcardCreateUiActionRunner = function (getRoot) {
  var ACTION_ID_ATTR = 'data-showcard-action-id';
  var ACTION_PRESS_MS = 110;
  var DEFAULT_SEQUENCE_INTERVAL_MS = 260;
  var MIN_SEQUENCE_INTERVAL_MS = 40;
  var MAX_SEQUENCE_INTERVAL_MS = 5000;
  var MIN_SEQUENCE_HOLD_MS = 40;
  var MAX_SEQUENCE_HOLD_MS = 10000;
  var MAX_SEQUENCE_STEPS = 256;
  var MAX_SEQUENCE_CHORD_SIZE = 8;
  var MAX_SEQUENCE_TOTAL_MS = 120000;
  var ACTION_NODE_LIMIT = 120;
  var DOM_SCAN_LIMIT = 600;
  var DOM_OUTLINE_LIMIT = 160;
  var INTERACTIVE_ROLES = {
    button: 1, link: 1, checkbox: 1, radio: 1, switch: 1, tab: 1,
    option: 1, menuitem: 1, slider: 1, textbox: 1, combobox: 1, spinbutton: 1
  };
  var DATA_ACTION_HINTS = {
    action: 1, note: 1, midi: 1, key: 1, label: 1, value: 1, tab: 1,
    slide: 1, index: 1, item: 1, toggle: 1, persist: 1
  };
  var elementSeq = 0;

  function rootEl() {
    try {
      var r = typeof getRoot === 'function' ? getRoot() : null;
      return r || document.body || document.documentElement;
    } catch (_) {
      return document.body || document.documentElement;
    }
  }
  function normalizedText(value, max) {
    if (typeof value !== 'string') return '';
    var text = value.replace(/\s+/g, ' ').trim();
    if (!text) return '';
    return text.length > max ? text.slice(0, max) : text;
  }
  function dataAttributes(el) {
    var out = {};
    if (!el || !el.attributes) return out;
    for (var i = 0; i < el.attributes.length; i += 1) {
      var attr = el.attributes[i];
      if (!attr || attr.name.indexOf('data-') !== 0 || attr.name === ACTION_ID_ATTR) continue;
      var key = attr.name.slice(5).replace(/-([a-z])/g, function (_, ch) { return ch.toUpperCase(); });
      out[key] = normalizedText(attr.value || '', 120);
      if (Object.keys(out).length >= 16) break;
    }
    return out;
  }
  function firstDataLabel(attrs) {
    var preferred = ['label', 'note', 'key', 'midi', 'noteIdx', 'noteIndex', 'action', 'value', 'i', 'index'];
    for (var i = 0; i < preferred.length; i += 1) {
      var v = attrs[preferred[i]];
      if (v) return preferred[i] + ': ' + v;
    }
    for (var k in attrs) {
      if (Object.prototype.hasOwnProperty.call(attrs, k) && attrs[k]) return k + ': ' + attrs[k];
    }
    return '';
  }
  function elementLabel(el) {
    var attrs = dataAttributes(el);
    return normalizedText(
      el.getAttribute('aria-label') ||
      el.getAttribute('title') ||
      el.getAttribute('data-label') ||
      el.getAttribute('data-note') ||
      el.getAttribute('data-key') ||
      el.getAttribute('alt') ||
      el.value ||
      el.textContent ||
      firstDataLabel(attrs) ||
      '',
      120
    );
  }
  function isElementVisible(el) {
    if (!el || el.hidden || el.getAttribute('aria-hidden') === 'true') return false;
    var style = window.getComputedStyle ? window.getComputedStyle(el) : null;
    if (style && (style.display === 'none' || style.visibility === 'hidden')) return false;
    return !!(el.offsetWidth || el.offsetHeight || (el.getClientRects && el.getClientRects().length));
  }
  function elementBounds(el) {
    var rect = el && el.getBoundingClientRect ? el.getBoundingClientRect() : null;
    if (!rect) return null;
    return {
      x: Math.round(rect.x || rect.left || 0),
      y: Math.round(rect.y || rect.top || 0),
      width: Math.round(rect.width || 0),
      height: Math.round(rect.height || 0)
    };
  }
  function elementCenter(el) {
    var rect = el && el.getBoundingClientRect ? el.getBoundingClientRect() : null;
    if (!rect) return { x: 0, y: 0 };
    return {
      x: (rect.left || 0) + (rect.width || 0) / 2,
      y: (rect.top || 0) + (rect.height || 0) / 2
    };
  }
  function classSummary(el) {
    return normalizedText(typeof el.className === 'string' ? el.className : '', 120) || null;
  }
  function isRangeInput(el) {
    return String(el && el.tagName || '').toLowerCase() === 'input'
      && String(el.getAttribute('type') || '').toLowerCase() === 'range';
  }
  function isEditableElement(el) {
    var tag = String(el.tagName || '').toLowerCase();
    var type = String(el.getAttribute('type') || '').toLowerCase();
    if (tag === 'textarea') return true;
    if (tag === 'input' && ['button', 'checkbox', 'color', 'file', 'image', 'radio', 'range', 'reset', 'submit'].indexOf(type) === -1) return true;
    return el.isContentEditable === true || el.getAttribute('contenteditable') === 'true';
  }
  function isScrollableElement(el) {
    if (!el || isRangeInput(el)) return false;
    var style = window.getComputedStyle ? window.getComputedStyle(el) : null;
    var overflow = style ? [style.overflow, style.overflowX, style.overflowY].join(' ') : '';
    return /(auto|scroll)/.test(overflow)
      || (el.scrollHeight && el.clientHeight && el.scrollHeight > el.clientHeight + 2)
      || (el.scrollWidth && el.clientWidth && el.scrollWidth > el.clientWidth + 2);
  }
  function hasActionData(attrs) {
    for (var k in attrs) {
      if (!Object.prototype.hasOwnProperty.call(attrs, k)) continue;
      if (DATA_ACTION_HINTS[k] || /^note/i.test(k) || /^key/i.test(k) || /^midi/i.test(k) || /^action/i.test(k)) return true;
    }
    return false;
  }
  function operability(el, style, attrs) {
    var tag = String(el.tagName || '').toLowerCase();
    var role = normalizedText(el.getAttribute('role') || '', 40);
    var reasons = [];
    if (tag === 'button' || tag === 'input' || tag === 'select' || tag === 'textarea') reasons.push('native-control');
    if (tag === 'a' && el.getAttribute('href')) reasons.push('link');
    if (role && INTERACTIVE_ROLES[role]) reasons.push('interactive-role:' + role);
    if (el.getAttribute('tabindex') !== null) reasons.push('tabindex');
    if (el.getAttribute('contenteditable') === 'true') reasons.push('contenteditable');
    if (el.getAttribute('onclick') || el.getAttribute('onmousedown') || el.getAttribute('ontouchstart')) reasons.push('inline-handler');
    if (hasActionData(attrs)) reasons.push('data-action-hint');
    var cls = classSummary(el) || '';
    if (/\b(btn|button|key|piano|control|slider|toggle|switch|tab|option|tile|item)\b/i.test(cls)) reasons.push('class-action-hint');
    if (style && style.cursor === 'pointer') reasons.push('cursor-pointer');
    if (isEditableElement(el)) reasons.push('editable');
    if (isScrollableElement(el)) reasons.push('scrollable');
    return { operable: reasons.length > 0, reasons: reasons };
  }
  function actionKindsFor(el, op) {
    var actions = [];
    if (op.operable) actions.push('click');
    if (isEditableElement(el)) actions.push('type');
    if (isScrollableElement(el)) actions.push('scroll');
    var role = normalizedText(el.getAttribute('role') || '', 40);
    var cls = classSummary(el) || '';
    if (isRangeInput(el) || role === 'slider' || /\b(slider|thumb|handle|draggable|knob)\b/i.test(cls)) actions.push('drag');
    return actions;
  }
  function actionElementId(el) {
    var id = el.getAttribute(ACTION_ID_ATTR);
    if (id) return id;
    elementSeq += 1;
    id = 'el_' + elementSeq;
    el.setAttribute(ACTION_ID_ATTR, id);
    return id;
  }
  function describeNode(el, includeElementId) {
    var style = window.getComputedStyle ? window.getComputedStyle(el) : null;
    var attrs = dataAttributes(el);
    var op = operability(el, style, attrs);
    var item = {
      tagName: String(el.tagName || '').toLowerCase(),
      role: el.getAttribute('role') || null,
      id: normalizedText(el.id || '', 80) || null,
      className: classSummary(el),
      label: elementLabel(el) || null,
      text: normalizedText(el.textContent || '', 160) || null,
      disabled: el.disabled === true || el.getAttribute('aria-disabled') === 'true',
      type: el.getAttribute('type') || null,
      value: normalizedText(el.value || '', 80) || null,
      dataAttributes: Object.keys(attrs).length ? attrs : null,
      bounds: elementBounds(el),
      operableCandidate: op.operable,
      actions: actionKindsFor(el, op)
    };
    if (includeElementId || op.operable) item.elementId = actionElementId(el);
    if (attrs.note) item.note = attrs.note;
    if (attrs.key) item.key = attrs.key;
    if (attrs.midi) item.midi = attrs.midi;
    return item;
  }
  function visibleDomNodes() {
    var root = rootEl();
    var source = root && root.getElementsByTagName ? root.getElementsByTagName('*') : [];
    var nodes = [];
    var visibleCount = 0;
    for (var i = 0; i < source.length; i += 1) {
      var el = source[i];
      if (!isElementVisible(el)) continue;
      visibleCount += 1;
      if (nodes.length < DOM_SCAN_LIMIT) nodes.push(el);
    }
    return { nodes: nodes, visibleCount: visibleCount, totalCount: source.length };
  }
  function describeElements() {
    var visible = visibleDomNodes();
    var elements = [];
    for (var i = 0; i < visible.nodes.length && elements.length < ACTION_NODE_LIMIT; i += 1) {
      var item = describeNode(visible.nodes[i], false);
      if (!item.operableCandidate) continue;
      elements.push(item);
    }
    return {
      interactiveElementsStatus: elements.length > 0 ? 'available' : 'no_operable_elements',
      elements: elements,
      count: elements.length,
      visibleNodeCount: visible.visibleCount,
      truncated: visible.visibleCount > visible.nodes.length || elements.length >= ACTION_NODE_LIMIT
    };
  }
  function describeDom() {
    var visible = visibleDomNodes();
    var outline = [];
    for (var i = 0; i < visible.nodes.length && outline.length < DOM_OUTLINE_LIMIT; i += 1) {
      outline.push(describeNode(visible.nodes[i], false));
    }
    return {
      domStatus: 'available',
      outline: outline,
      visibleNodeCount: visible.visibleCount,
      totalNodeCount: visible.totalCount,
      truncated: visible.visibleCount > outline.length
    };
  }
  function findActionElement(elementId) {
    var root = rootEl();
    if (!root || !root.querySelectorAll) return null;
    var nodes = root.querySelectorAll('[' + ACTION_ID_ATTR + ']');
    for (var i = 0; i < nodes.length; i += 1) {
      if (nodes[i].getAttribute(ACTION_ID_ATTR) === elementId) return nodes[i];
    }
    return null;
  }
  function pointerEventInitAt(type, x, y) {
    var down = type === 'pointerdown' || type === 'mousedown';
    return {
      bubbles: true,
      cancelable: true,
      view: window,
      pointerId: 1,
      pointerType: 'mouse',
      isPrimary: true,
      button: 0,
      buttons: down ? 1 : 0,
      clientX: x,
      clientY: y,
      screenX: x,
      screenY: y
    };
  }
  function dispatchPointerTo(target, type, x, y) {
    var event;
    var init = pointerEventInitAt(type, x, y);
    try {
      if (window.PointerEvent) event = new PointerEvent(type, init);
    } catch (_) { event = null; }
    if (!event) {
      try { event = new MouseEvent(type, init); }
      catch (_) { event = document.createEvent('MouseEvents'); event.initEvent(type, true, true); }
    }
    target.dispatchEvent(event);
  }
  function dispatchPointer(el, type) {
    var center = elementCenter(el);
    dispatchPointerTo(el, type, center.x, center.y);
  }
  function dispatchSimpleEvent(el, type) {
    var event;
    try { event = new Event(type, { bubbles: true, cancelable: true }); }
    catch (_) { event = document.createEvent('Events'); event.initEvent(type, true, true); }
    el.dispatchEvent(event);
  }
  function delay(ms) {
    return new Promise(function (resolve) { window.setTimeout(resolve, ms); });
  }
  function clampNum(v, fallback, min, max) {
    var n = typeof v === 'number' && isFinite(v) ? Math.round(v) : fallback;
    if (n < min) return min;
    if (n > max) return max;
    return n;
  }
  function normalizeElementIds(value) {
    var src = Array.isArray(value) ? value : [];
    var out = [];
    for (var i = 0; i < src.length && out.length < MAX_SEQUENCE_STEPS; i += 1) {
      var id = normalizedText(String(src[i] || ''), 200);
      if (id) out.push(id);
    }
    return out;
  }
  function pressDown(el) {
    if (typeof el.scrollIntoView === 'function') {
      try { el.scrollIntoView({ block: 'nearest', inline: 'nearest' }); } catch (_) {}
    }
    el.setAttribute('data-hana-ui-action-pressed', 'true');
    dispatchPointer(el, 'pointerdown');
    dispatchPointer(el, 'mousedown');
  }
  function releaseUp(el) {
    try {
      dispatchPointer(el, 'mouseup');
      dispatchPointer(el, 'pointerup');
      if (typeof el.click === 'function') el.click();
      else dispatchPointer(el, 'click');
    } finally {
      el.removeAttribute('data-hana-ui-action-pressed');
    }
  }
  function clickElement(elementId) {
    var el = findActionElement(elementId);
    if (!el) throw Object.assign(new Error('Interactive element not found: ' + elementId), { code: 'UI_ACTION_ELEMENT_NOT_FOUND' });
    if (el.disabled === true || el.getAttribute('aria-disabled') === 'true') {
      throw Object.assign(new Error('Interactive element is disabled: ' + elementId), { code: 'UI_ACTION_ELEMENT_DISABLED' });
    }
    pressDown(el);
    return delay(ACTION_PRESS_MS).then(function () {
      releaseUp(el);
      return {
        clickedElementId: elementId,
        label: elementLabel(el) || null,
        visiblePressMs: ACTION_PRESS_MS,
        operation: 'visible_dom_click'
      };
    }, function (err) {
      el.removeAttribute('data-hana-ui-action-pressed');
      throw err;
    });
  }
  function normalizeSequenceSteps(rawSteps, elementIds, intervalMs) {
    var interval = clampNum(intervalMs, DEFAULT_SEQUENCE_INTERVAL_MS, MIN_SEQUENCE_INTERVAL_MS, MAX_SEQUENCE_INTERVAL_MS);
    var steps = [];
    if (Array.isArray(rawSteps) && rawSteps.length) {
      var prevAt = null;
      for (var i = 0; i < rawSteps.length && steps.length < MAX_SEQUENCE_STEPS; i += 1) {
        var raw = rawSteps[i] && typeof rawSteps[i] === 'object' ? rawSteps[i] : {};
        var ids = normalizeElementIds(Array.isArray(raw.elementIds) ? raw.elementIds : [raw.elementId]);
        if (!ids.length) {
          throw Object.assign(new Error('click_sequence step ' + (i + 1) + ' requires elementId or elementIds.'), { code: 'UI_ACTION_ELEMENT_IDS_REQUIRED' });
        }
        if (ids.length > MAX_SEQUENCE_CHORD_SIZE) ids = ids.slice(0, MAX_SEQUENCE_CHORD_SIZE);
        var defaultAt = prevAt === null ? 0 : prevAt + interval;
        var atMs = clampNum(raw.atMs, defaultAt, 0, MAX_SEQUENCE_TOTAL_MS);
        var holdMs = clampNum(raw.holdMs, ACTION_PRESS_MS, MIN_SEQUENCE_HOLD_MS, MAX_SEQUENCE_HOLD_MS);
        prevAt = atMs;
        steps.push({ atMs: atMs, holdMs: holdMs, elementIds: ids, step: steps.length + 1 });
      }
      return steps;
    }
    var flat = normalizeElementIds(elementIds);
    for (var j = 0; j < flat.length; j += 1) {
      steps.push({ atMs: j * interval, holdMs: ACTION_PRESS_MS, elementIds: [flat[j]], step: j + 1 });
    }
    return steps;
  }
  function clickElementSequence(rawSteps, elementIds, intervalMs) {
    var steps = normalizeSequenceSteps(rawSteps, elementIds, intervalMs);
    if (!steps.length) throw Object.assign(new Error('click_sequence requires steps or elementIds.'), { code: 'UI_ACTION_ELEMENT_IDS_REQUIRED' });
    var expectedDurationMs = 0;
    steps.forEach(function (step) {
      step.els = [];
      step.elementIds.forEach(function (id) {
        var el = findActionElement(id);
        if (!el) throw Object.assign(new Error('Interactive element not found: ' + id), { code: 'UI_ACTION_ELEMENT_NOT_FOUND' });
        if (el.disabled === true || el.getAttribute('aria-disabled') === 'true') {
          throw Object.assign(new Error('Interactive element is disabled: ' + id), { code: 'UI_ACTION_ELEMENT_DISABLED' });
        }
        step.els.push(el);
      });
      if (step.atMs + step.holdMs > expectedDurationMs) expectedDurationMs = step.atMs + step.holdMs;
    });
    var events = [];
    steps.forEach(function (step) {
      events.push({ t: step.atMs, kind: 'down', step: step });
      events.push({ t: step.atMs + step.holdMs, kind: 'up', step: step });
    });
    events.sort(function (a, b) {
      if (a.t !== b.t) return a.t - b.t;
      if (a.kind !== b.kind) return a.kind === 'up' ? -1 : 1;
      return a.step.step - b.step.step;
    });
    var startedAtMs = Date.now();
    var clicked = [];
    var pressed = [];
    var chain = Promise.resolve();
    events.forEach(function (ev) {
      chain = chain.then(function () {
        var waitMs = Math.max(0, ev.t - (Date.now() - startedAtMs));
        return delay(waitMs).then(function () {
          if (ev.kind === 'down') {
            ev.step.els.forEach(function (el) {
              pressDown(el);
              pressed.push(el);
            });
            return;
          }
          ev.step.els.forEach(function (el) {
            releaseUp(el);
            var at = pressed.indexOf(el);
            if (at >= 0) pressed.splice(at, 1);
          });
          clicked.push({
            step: ev.step.step,
            elementId: ev.step.elementIds[0],
            elementIds: ev.step.elementIds.slice(),
            label: elementLabel(ev.step.els[0]) || null,
            atMs: ev.step.atMs,
            holdMs: ev.step.holdMs
          });
        });
      });
    });
    return chain.then(function () {
      return {
        status: 'completed',
        expectedDurationMs: expectedDurationMs,
        durationMs: Math.max(0, Date.now() - startedAtMs),
        totalSteps: steps.length,
        completedSteps: clicked.length,
        clicked: clicked,
        operation: 'visible_dom_click_sequence'
      };
    }, function (err) {
      for (var i = 0; i < pressed.length; i += 1) {
        try { releaseUp(pressed[i]); } catch (_) {}
      }
      throw err;
    });
  }
  function typeText(elementId, text, replace) {
    var el = findActionElement(elementId);
    if (!el) throw Object.assign(new Error('Interactive element not found: ' + elementId), { code: 'UI_ACTION_ELEMENT_NOT_FOUND' });
    if (!isEditableElement(el)) throw Object.assign(new Error('Interactive element is not editable: ' + elementId), { code: 'UI_ACTION_ELEMENT_NOT_EDITABLE' });
    var nextText = typeof text === 'string' ? text.slice(0, 4000) : '';
    var tag = String(el.tagName || '').toLowerCase();
    if (tag === 'input' || tag === 'textarea') {
      el.value = replace ? nextText : String(el.value || '') + nextText;
    } else {
      el.textContent = replace ? nextText : String(el.textContent || '') + nextText;
    }
    dispatchSimpleEvent(el, 'input');
    dispatchSimpleEvent(el, 'change');
    return {
      typedElementId: elementId,
      label: elementLabel(el) || null,
      textLength: nextText.length,
      operation: 'visible_dom_type_text'
    };
  }
  function scrollElement(elementId, scrollX, scrollY) {
    var el = elementId ? findActionElement(elementId) : null;
    if (elementId && !el) throw Object.assign(new Error('Interactive element not found: ' + elementId), { code: 'UI_ACTION_ELEMENT_NOT_FOUND' });
    var x = typeof scrollX === 'number' && isFinite(scrollX) ? Math.round(scrollX) : 0;
    var y = typeof scrollY === 'number' && isFinite(scrollY) ? Math.round(scrollY) : 320;
    if (el && typeof el.scrollBy === 'function') {
      el.scrollBy({ left: x, top: y, behavior: 'auto' });
      dispatchSimpleEvent(el, 'scroll');
    } else if (typeof window.scrollBy === 'function') {
      window.scrollBy(x, y);
    }
    return { scrolledElementId: elementId || null, scrollX: x, scrollY: y, operation: 'visible_dom_scroll' };
  }
  function dragElement(elementId, targetElementId, deltaX, deltaY, durationMs) {
    var startEl = findActionElement(elementId);
    if (!startEl) throw Object.assign(new Error('Interactive element not found: ' + elementId), { code: 'UI_ACTION_ELEMENT_NOT_FOUND' });
    var targetEl = targetElementId ? findActionElement(targetElementId) : null;
    var start = elementCenter(startEl);
    var end = targetEl
      ? elementCenter(targetEl)
      : { x: start.x + (typeof deltaX === 'number' && isFinite(deltaX) ? deltaX : 0), y: start.y + (typeof deltaY === 'number' && isFinite(deltaY) ? deltaY : 0) };
    var duration = clampNum(durationMs, 320, 40, 5000);
    var steps = Math.max(3, Math.min(20, Math.round(duration / 40)));
    var perStep = Math.max(16, Math.round(duration / steps));
    startEl.setAttribute('data-hana-ui-action-pressed', 'true');
    dispatchPointerTo(startEl, 'pointerdown', start.x, start.y);
    dispatchPointerTo(startEl, 'mousedown', start.x, start.y);
    var chain = Promise.resolve();
    for (var i = 1; i <= steps; i += 1) {
      (function (step) {
        chain = chain.then(function () {
          var t = step / steps;
          var x = start.x + (end.x - start.x) * t;
          var y = start.y + (end.y - start.y) * t;
          dispatchPointerTo(startEl, 'pointermove', x, y);
          dispatchPointerTo(startEl, 'mousemove', x, y);
          if (isRangeInput(startEl)) {
            var rect = startEl.getBoundingClientRect();
            var min = Number(startEl.getAttribute('min')) || 0;
            var max = Number(startEl.getAttribute('max')) || 100;
            if (rect && rect.width > 0 && max > min) {
              var ratio = Math.max(0, Math.min(1, (x - rect.left) / rect.width));
              startEl.value = String(Math.round(min + (max - min) * ratio));
              dispatchSimpleEvent(startEl, 'input');
            }
          }
          return delay(perStep);
        });
      })(i);
    }
    return chain.then(function () {
      if (isRangeInput(startEl)) dispatchSimpleEvent(startEl, 'change');
      dispatchPointerTo(startEl, 'mouseup', end.x, end.y);
      dispatchPointerTo(startEl, 'pointerup', end.x, end.y);
      startEl.removeAttribute('data-hana-ui-action-pressed');
      return { draggedElementId: elementId, deltaX: Math.round(end.x - start.x), deltaY: Math.round(end.y - start.y), operation: 'visible_dom_drag' };
    }, function (err) {
      startEl.removeAttribute('data-hana-ui-action-pressed');
      throw err;
    });
  }
  function pressKeys(keys, elementId) {
    var list = Array.isArray(keys) ? keys : (keys ? [keys] : []);
    if (!list.length) throw Object.assign(new Error('press_key requires key or keys.'), { code: 'UI_ACTION_KEY_REQUIRED' });
    var target = (elementId && findActionElement(elementId)) || document.activeElement || rootEl();
    var pressed = [];
    for (var i = 0; i < list.length && i < 32; i += 1) {
      var k = normalizedText(String(list[i] || ''), 32);
      if (!k) continue;
      ['keydown', 'keypress', 'keyup'].forEach(function (evType) {
        var ev;
        try { ev = new KeyboardEvent(evType, { key: k, bubbles: true, cancelable: true }); }
        catch (_) { ev = document.createEvent('Events'); ev.initEvent(evType, true, true); ev.key = k; }
        target.dispatchEvent(ev);
      });
      pressed.push(k);
    }
    return { pressedKeys: pressed, operation: 'synthetic_keyboard_events' };
  }

  return function runAction(req) {
    var payload = req && typeof req === 'object' ? req : {};
    var action = String(payload.action || '');
    return Promise.resolve().then(function () {
      if (action === 'describe_elements') return describeElements();
      if (action === 'describe_dom') return describeDom();
      if (action === 'read_state') {
        if (window.card && window.card.state && typeof window.card.state.get === 'function') {
          return window.card.state.get().then(function (env) {
            return (env && env.result) || {};
          });
        }
        return {};
      }
      if (action === 'click_element') return clickElement(payload.elementId);
      if (action === 'click_sequence') return clickElementSequence(payload.steps, payload.elementIds, payload.intervalMs);
      if (action === 'type_text') return typeText(payload.elementId, payload.text, Boolean(payload.replace));
      if (action === 'drag_element') return dragElement(payload.elementId, payload.targetElementId, payload.deltaX, payload.deltaY, payload.durationMs);
      if (action === 'scroll_element') return scrollElement(payload.elementId, payload.scrollX, payload.scrollY);
      if (action === 'press_key') return pressKeys(payload.keys || (payload.key ? [payload.key] : []), payload.elementId);
      throw Object.assign(new Error('Unknown card action: ' + action), { code: 'UI_ACTION_UNKNOWN_ACTION' });
    }).then(function (result) {
      return { ok: true, result: result };
    }, function (err) {
      return {
        ok: false,
        code: (err && err.code) || 'UI_ACTION_CARD_FAILED',
        error: (err && err.message) || String(err || 'Card action failed')
      };
    });
  };
};
`
