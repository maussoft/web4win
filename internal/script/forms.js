  // ---- forms ----

  // This part of the prelude is put in it where it says @include forms.js,
  // see script.go: it has the elements of forms, their values, selection,
  // constraint validation and entry lists. The engine keeps the values
  // and checkedness that the user sees (N.value, N.checked); this keeps
  // the other states of controls.

  // formOf is the form owner of a control: the form its form attribute
  // names when it is connected, else the form it is in.
  const formOf = (el) => {
    const id = el.getAttributeNS(null, 'form');
    if (id !== null && el.isConnected) {
      const f = treeById(el, id);
      return f && isHTML(f, 'form') ? f : null;
    }
    for (let n = el.parentNode; n && n.nodeType === 1; n = n.parentNode) if (isHTML(n, 'form')) return n;
    return null;
  };
  // treeById finds the first element with an id in the tree of el.
  const treeById = (el, id) => {
    if (id === '') return null;
    let root = el;
    while (root.parentNode) root = root.parentNode;
    return N.byId(root[H], id);
  };
  // The listed elements, and the form-associated custom elements.
  const listedElements = 'button,fieldset,input,object,output,select,textarea,[-w4w-face]';
  // formControls are the controls of a form, in tree order: the listed
  // elements whose form owner it is, but image buttons.
  const formControls = (form) => {
    let root = form;
    while (root.parentNode) root = root.parentNode;
    const all = N.query(root[H], listedElements, false);
    return all.filter((e) => e.namespaceURI === XHTML && !(e.localName === 'input' && typeOf(e) === 'image') && formOf(e) === form);
  };
  // namedIn finds the element named name in a list: by id or name, and a
  // RadioNodeList when there are more.
  const namedIn = (els, name, list) => {
    const has = (e) => e.getAttributeNS(null, 'id') === name || e.getAttributeNS(null, 'name') === name;
    const found = els.filter(has);
    if (found.length <= 1) return found[0];
    return makeList(RadioNodeList, () => list().filter(has), null, null, null);
  };
  class RadioNodeList extends NodeList {
    get value() {
      const c = Array.from(this).find((e) => isHTML(e, 'input') && typeOf(e) === 'radio' && N.checked(e[H]));
      return c ? inputValue(c) : '';
    }
    set value(v) {
      v = String(v);
      const c = Array.from(this).find((e) => isHTML(e, 'input') && typeOf(e) === 'radio' && inputValue(e) === v);
      if (c) setChecked(c, true);
    }
  }
  Object.defineProperty(RadioNodeList.prototype, Symbol.toStringTag, { value: 'RadioNodeList', configurable: true });
  // A form's controls, whose names give a RadioNodeList when there are
  // more controls of a name.
  class HTMLFormControlsCollection extends HTMLCollection {
    namedItem(name) {
      name = String(name);
      const s = listState(this);
      return name === '' ? null : namedIn(itemsOf(s), name, () => itemsOf(s)) || null;
    }
  }
  Object.defineProperty(HTMLFormControlsCollection.prototype, Symbol.toStringTag, { value: 'HTMLFormControlsCollection', configurable: true });
  const controlsCollection = (get) => {
    const p = htmlCollection(get, HTMLFormControlsCollection);
    const s = listStates.get(p);
    s.named = (k) => namedIn(itemsOf(s), k, () => itemsOf(s)) || null;
    return p;
  };
  // A select's options.
  const optionsSelect = new WeakMap();
  class HTMLOptionsCollection extends HTMLCollection {
    get length() {
      return itemsOf(listState(this)).length;
    }
    set length(n) {
      setOptionsLength(optionsSelect.get(this), n);
    }
    get selectedIndex() {
      return optionsSelect.get(this).selectedIndex;
    }
    set selectedIndex(i) {
      optionsSelect.get(this).selectedIndex = i;
    }
    add(opt, before) {
      return addOption(optionsSelect.get(this), opt, before);
    }
    remove(i) {
      removeOption(optionsSelect.get(this), i);
    }
  }
  Object.defineProperty(HTMLOptionsCollection.prototype, Symbol.toStringTag, { value: 'HTMLOptionsCollection', configurable: true });
  Object.assign(g, { RadioNodeList, HTMLFormControlsCollection, HTMLOptionsCollection });
  // formProxy gives a form access to its controls by index and name, and
  // a select to its options by index.
  let lookingUp = false; // while the controls of a form are found
  const pastNames = new WeakMap(); // of each form, the elements by the names they were found by
  // formNamed finds the control or img of form r at index or name k,
  // undefined for none.
  const formNamed = (r, k) => {
    if (lookingUp) return undefined;
    lookingUp = true;
    try {
      const els = formControls(r);
      if (isIndex(k)) return els[+k];
      let found = namedIn(els, k, () => formControls(r));
      if (found === undefined) {
        const imgs = N.query(r[H], 'img', false).filter((e) => e.namespaceURI === XHTML);
        found = namedIn(imgs, k, () => N.query(r[H], 'img', false));
      }
      let past = pastNames.get(r);
      if (found !== undefined && found.nodeType === 1) {
        if (!past) pastNames.set(r, (past = new Map()));
        past.set(k, found);
        return found;
      }
      if (found === undefined && past && past.has(k)) {
        const el = past.get(k);
        if ((isHTML(el, 'img') ? r.contains(el) : formOf(el) === r)) return el;
        past.delete(k);
      }
      return found;
    } finally {
      lookingUp = false;
    }
  };
  // formProxy gives a form access to its controls by index and name,
  // which override the members of the form.
  const formProxy = (o) =>
    new Proxy(o, {
      get(t, k, r) {
        if (typeof k !== 'string' || k === '' || lookingUp || hasOwn(t, k)) return Reflect.get(t, k, r);
        const el = formNamed(r, k);
        return el === undefined ? Reflect.get(t, k, r) : el;
      },
      has(t, k) {
        if (typeof k !== 'string' || k === '' || lookingUp || hasOwn(t, k)) return Reflect.has(t, k);
        return formNamed(proxies.get(t), k) !== undefined || Reflect.has(t, k);
      },
      getOwnPropertyDescriptor(t, k) {
        if (typeof k !== 'string' || k === '' || lookingUp || hasOwn(t, k)) return Reflect.getOwnPropertyDescriptor(t, k);
        const el = formNamed(proxies.get(t), k);
        if (el === undefined) return undefined;
        return { value: el, writable: false, enumerable: isIndex(k), configurable: true };
      },
    });
  const proxies = new WeakMap(); // the proxy of each form
  const formWrapper = (o) => {
    const p = formProxy(o);
    proxies.set(o, p);
    return p;
  };
  const selectProxy = (o) =>
    new Proxy(o, {
      get(t, k, r) {
        if (isIndex(k)) return N.options(t[H])[+k];
        return Reflect.get(t, k, r);
      },
      set(t, k, v, r) {
        if (isIndex(k)) {
          setOptionAt(r, +k, v);
          return true;
        }
        return Reflect.set(t, k, v, r);
      },
      has(t, k) {
        if (isIndex(k)) return +k < N.options(t[H]).length;
        return Reflect.has(t, k);
      },
      getOwnPropertyDescriptor(t, k) {
        if (isIndex(k)) {
          const o = N.options(t[H])[+k];
          return o ? { value: o, writable: true, enumerable: true, configurable: true } : undefined;
        }
        return Reflect.getOwnPropertyDescriptor(t, k);
      },
      defineProperty(t, k, d) {
        if (isIndex(k)) return false;
        return Reflect.defineProperty(t, k, d);
      },
      ownKeys(t) {
        const keys = N.options(t[H]).map((_, i) => String(i));
        return keys.concat(Reflect.ownKeys(t));
      },
    });

  // ---- the input types ----

  const inputTypes = new Set(['hidden', 'text', 'search', 'tel', 'url', 'email', 'password', 'date', 'month', 'week', 'time', 'datetime-local', 'number',
    'range', 'color', 'checkbox', 'radio', 'file', 'submit', 'image', 'reset', 'button']);
  // typeOf is the state of the type attribute of an input.
  const typeOf = (el) => {
    const t = asciiLower(N.getAttrNS(el[H], '', 'type') || '');
    return inputTypes.has(t) ? t : 'text';
  };
  const typeIn = (t, names) => names.split(' ').indexOf(t) >= 0;
  const textTypes = 'text search tel url email password';
  const dateTypes = 'date month week time datetime-local';
  const numericTypes = dateTypes + ' number range';
  // valueMode is the mode of the value IDL attribute of a type.
  const valueMode = (t) => {
    if (typeIn(t, 'hidden submit image reset button')) return 'default';
    if (typeIn(t, 'checkbox radio')) return 'default/on';
    if (t === 'file') return 'filename';
    return 'value';
  };
  // Which attributes and members apply to which types.
  const applies = {
    readonly: textTypes + ' ' + dateTypes + ' number',
    required: textTypes + ' ' + dateTypes + ' number checkbox radio file',
    pattern: textTypes,
    maxlength: textTypes,
    placeholder: textTypes + ' number',
    selection: 'text search tel url password',
    select: textTypes + ' ' + dateTypes + ' number color file',
    valueAsDate: 'date month week time',
    valueAsNumber: numericTypes,
    step: numericTypes,
    list: 'text search tel url email ' + dateTypes + ' number range color',
  };
  const applied = (what, t) => typeIn(t, applies[what]);

  // ---- microsyntaxes ----

  const isWS = (c) => c === ' ' || c === '\t' || c === '\n' || c === '\f' || c === '\r';
  const stripWS = (s) => s.replace(/^[ \t\n\f\r]+|[ \t\n\f\r]+$/g, '');
  const stripNewlines = (s) => s.replace(/[\r\n]/g, '');
  // validFloat tells that s is a valid floating-point number.
  const validFloat = (s) => /^-?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?$/.test(s) && isFinite(Number(s));
  // parseFloatValue is the rules for parsing floating-point number
  // values, null for an error.
  const parseFloatValue = (s) => {
    const m = /^[ \t\n\f\r]*([-+]?)((?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?)/.exec(s);
    if (!m) return null;
    let num = m[2].replace(/\.(?=[eE]|$)/, '');
    const v = Number(num) * (m[1] === '-' ? -1 : 1);
    if (!isFinite(v)) return null;
    return v === 0 ? 0 : v;
  };
  const pad = (n, w) => {
    const s = String(Math.abs(n));
    return (n < 0 ? '-' : '') + (s.length < w ? '0'.repeat(w - s.length) + s : s);
  };
  const leap = (y) => (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;
  const daysIn = (y, m) => [31, leap(y) ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][m - 1];
  const utc = (y, m, d) => {
    const t = new Date(0);
    t.setUTCFullYear(y, m - 1, d);
    return t.getTime();
  };
  // weeksIn is the number of weeks of a year: 53 when it starts on a
  // Thursday, or a Wednesday in a leap year.
  const weeksIn = (y) => {
    const day = new Date(utc(y, 1, 1)).getUTCDay();
    return day === 4 || (day === 3 && leap(y)) ? 53 : 52;
  };
  const parseDate = (s) => {
    const m = /^([0-9]{4,})-([0-9]{2})-([0-9]{2})$/.exec(s);
    if (!m) return null;
    const y = +m[1], mo = +m[2], d = +m[3];
    if (y < 1 || mo < 1 || mo > 12 || d < 1 || d > daysIn(y, mo)) return null;
    return { y, m: mo, d };
  };
  const parseMonth = (s) => {
    const m = /^([0-9]{4,})-([0-9]{2})$/.exec(s);
    if (!m || +m[1] < 1 || +m[2] < 1 || +m[2] > 12) return null;
    return { y: +m[1], m: +m[2] };
  };
  const parseWeek = (s) => {
    const m = /^([0-9]{4,})-W([0-9]{2})$/.exec(s);
    if (!m || +m[1] < 1 || +m[2] < 1 || +m[2] > weeksIn(+m[1])) return null;
    return { y: +m[1], w: +m[2] };
  };
  // parseTime gives the milliseconds of a time string since midnight.
  const parseTime = (s) => {
    const m = /^([0-9]{2}):([0-9]{2})(?::([0-9]{2})(?:\.([0-9]{1,3}))?)?$/.exec(s);
    if (!m || +m[1] > 23 || +m[2] > 59 || (m[3] !== undefined && +m[3] > 59)) return null;
    return ((+m[1] * 60 + +m[2]) * 60 + +(m[3] || 0)) * 1000 + (m[4] ? Math.round(+('0.' + m[4]) * 1000) : 0);
  };
  const parseLocal = (s) => {
    const m = /^([0-9]{4,}-[0-9]{2}-[0-9]{2})[T ](.*)$/.exec(s);
    if (!m) return null;
    const d = parseDate(m[1]), t = parseTime(m[2]);
    if (!d || t === null) return null;
    return utc(d.y, d.m, d.d) + t;
  };
  const weekStart = (y, w) => {
    // The Monday of week 1 is that of the week of January 4.
    const jan4 = utc(y, 1, 4);
    const day = (new Date(jan4).getUTCDay() + 6) % 7;
    return jan4 - day * 86400000 + (w - 1) * 604800000;
  };
  const showTime = (ms) => {
    ms = ((ms % 86400000) + 86400000) % 86400000;
    const h = Math.floor(ms / 3600000), mi = Math.floor(ms / 60000) % 60, s = Math.floor(ms / 1000) % 60, f = Math.round(ms % 1000);
    let out = pad(h, 2) + ':' + pad(mi, 2);
    if (s || f) out += ':' + pad(s, 2);
    if (f) out += '.' + pad(f, 3).replace(/0+$/, '');
    return out;
  };
  const showDate = (ms) => {
    const d = new Date(ms);
    return pad(d.getUTCFullYear(), 4) + '-' + pad(d.getUTCMonth() + 1, 2) + '-' + pad(d.getUTCDate(), 2);
  };
  // The conversions between the values of a type and numbers, and Date
  // objects: toNumber returns null for an error.
  const toNumber = (t, s) => {
    switch (t) {
      case 'number':
      case 'range':
        return parseFloatValue(s);
      case 'date': {
        const d = parseDate(s);
        return d ? utc(d.y, d.m, d.d) : null;
      }
      case 'month': {
        const m = parseMonth(s);
        return m ? (m.y - 1970) * 12 + m.m - 1 : null;
      }
      case 'week': {
        const w = parseWeek(s);
        return w ? weekStart(w.y, w.w) : null;
      }
      case 'time':
        return parseTime(s);
      case 'datetime-local':
        return parseLocal(s);
    }
    return null;
  };
  const fromNumber = (t, n) => {
    switch (t) {
      case 'number':
      case 'range':
        return String(n);
      case 'date':
        return showDate(n);
      case 'month': {
        n = Math.floor(n);
        const y = 1970 + Math.floor(n / 12), m = ((n % 12) + 12) % 12 + 1;
        return pad(y, 4) + '-' + pad(m, 2);
      }
      case 'week': {
        // The week of the Thursday of the week of the day.
        const day = Math.floor(n / 86400000) * 86400000;
        const thu = day + (3 - ((new Date(day).getUTCDay() + 6) % 7)) * 86400000;
        const y = new Date(thu).getUTCFullYear();
        const w = Math.floor((thu - weekStart(y, 1)) / 604800000) + 1;
        return pad(y, 4) + '-W' + pad(w, 2);
      }
      case 'time':
        return showTime(n);
      case 'datetime-local': {
        const day = Math.floor(n / 86400000) * 86400000;
        return showDate(day) + 'T' + showTime(n - day);
      }
    }
    return '';
  };
  const toDate = (t, s) => {
    if (t === 'month') {
      const m = parseMonth(s);
      return m ? new Date(utc(m.y, m.m, 1)) : null;
    }
    const n = toNumber(t, s);
    return n === null ? null : new Date(n);
  };
  const fromDate = (t, d) => {
    const ms = d.getTime();
    if (t === 'month') {
      return fromNumber(t, (d.getUTCFullYear() - 1970) * 12 + d.getUTCMonth());
    }
    if (t === 'time') return showTime(ms);
    return fromNumber(t, ms);
  };
  // The step defaults of the types: the default step, its scale and the
  // default step base.
  const stepInfo = {
    number: [1, 1, 0], range: [1, 1, 0], date: [1, 86400000, 0], month: [1, 1, 0], week: [1, 604800000, -259200000], time: [60, 1000, 0],
    'datetime-local': [60, 1000, 0],
  };
  // The valid e-mail addresses, and URLs.
  const emailRe = /^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$/;
  const validURL = (s) => {
    try {
      new g.URL(s);
      return true;
    } catch (e) {
      return false;
    }
  };
  const validColor = (s) => /^#[0-9a-fA-F]{6}$/.test(s);

  // ---- the values of inputs ----

  const emailValues = (v) => v.split(',').map(stripWS);
  // sanitize is the value sanitization algorithm of type t.
  const sanitize = (el, t, v) => {
    switch (t) {
      case 'text':
      case 'search':
      case 'tel':
      case 'password':
        return stripNewlines(v);
      case 'url':
        return stripWS(stripNewlines(v));
      case 'email':
        v = stripNewlines(v);
        return N.getAttrNS(el[H], '', 'multiple') !== null ? emailValues(v).join(',') : stripWS(v);
      case 'number':
        return validFloat(v) ? v : '';
      case 'range': {
        const [min, max] = rangeLimits(el, t);
        let n = validFloat(v) ? Number(v) : max < min ? min : min + (max - min) / 2;
        let out = validFloat(v) ? v : null;
        if (n < min) n = min, out = null;
        if (n > max && max >= min) n = max, out = null;
        const step = allowedStep(el, t);
        if (step !== null) {
          const base = stepBase(el, t);
          const k = (n - base) / step;
          if (Math.abs(k - Math.round(k)) > 1e-9) {
            let r = base + Math.round(k) * step;
            if (r > max) r = base + Math.floor((max - base) / step) * step;
            if (r < min) r = base + Math.ceil((min - base) / step) * step;
            n = r, out = null;
          }
        }
        return out === null ? fromNumber(t, roundStep(n, el, t)) : out;
      }
      case 'date':
        return parseDate(v) ? v : '';
      case 'month':
        return parseMonth(v) ? v : '';
      case 'week':
        return parseWeek(v) ? v : '';
      case 'time':
        return parseTime(v) !== null ? v : '';
      case 'datetime-local': {
        const n = parseLocal(v);
        return n === null ? '' : fromNumber(t, n);
      }
      case 'color':
        return validColor(v) ? asciiLower(v) : '#000000';
    }
    return v;
  };
  // roundStep drops the error of floating point arithmetic from a number
  // that is a multiple of the step.
  const roundStep = (n, el, t) => {
    const digits = (s) => {
      const m = /\.([0-9]+)/.exec(String(s));
      return m ? m[1].length : 0;
    };
    const step = N.getAttrNS(el[H], '', 'step') || '', min = N.getAttrNS(el[H], '', 'min') || '';
    const d = Math.max(digits(parseFloatValue(step) || 0), digits(parseFloatValue(min) || 0), digits(parseFloatValue(N.getAttrNS(el[H], '', 'value') || '') || 0));
    if (t !== 'number' && t !== 'range') return n;
    return d < 16 ? Number(n.toFixed(d)) : n;
  };
  // rangeLimits are the minimum and maximum of a type, NaN for none.
  const rangeLimits = (el, t) => {
    const attr = (k) => {
      const v = N.getAttrNS(el[H], '', k);
      return v === null ? null : toNumber(t, v);
    };
    let min = attr('min'), max = attr('max');
    if (t === 'range') {
      if (min === null) min = 0;
      if (max === null) max = 100;
    }
    return [min === null ? NaN : min, max === null ? NaN : max];
  };
  // stepBase and allowedStep are those of the step attribute, null for
  // no allowed value step.
  const stepBase = (el, t) => {
    for (const k of ['min', 'value']) {
      const v = N.getAttrNS(el[H], '', k);
      if (v !== null) {
        const n = toNumber(t, v);
        if (n !== null) return n;
      }
    }
    return stepInfo[t] ? stepInfo[t][2] : 0;
  };
  const allowedStep = (el, t) => {
    const info = stepInfo[t];
    if (!info) return null;
    const v = N.getAttrNS(el[H], '', 'step');
    if (v !== null && asciiLower(v) === 'any') return null;
    let n = v === null ? null : parseFloatValue(v);
    if (n === null || n <= 0) return info[0] * info[1];
    if (t === 'month' || t === 'date' || t === 'week') n = Math.max(1, Math.round(n));
    return n * info[1];
  };
  // The decimals of numbers, [mantissa, exponent] with BigInt mantissas,
  // so that steps are matched exactly as written, as 0.1 in 0.3.
  const dec = (x) => {
    const m = /^(-?)([0-9]+)(?:\.([0-9]+))?(?:e([-+][0-9]+))?$/.exec(String(x));
    if (!m) return null;
    const frac = m[3] || '';
    let v = BigInt(m[2] + frac);
    if (m[1]) v = -v;
    return [v, (m[4] ? +m[4] : 0) - frac.length];
  };
  const decAlign = (a, b) => {
    const e = Math.min(a[1], b[1]);
    return [a[0] * 10n ** BigInt(a[1] - e), b[0] * 10n ** BigInt(b[1] - e)];
  };
  // stepMismatch tells that n is not the step base plus a multiple of the
  // allowed value step.
  const stepMismatch = (el, t, n) => {
    const step = allowedStep(el, t);
    if (step === null) return false;
    const v = N.getAttrNS(el[H], '', 'step');
    const info = stepInfo[t];
    let s = v === null ? null : parseFloatValue(v);
    if (s === null || s <= 0) s = info[0];
    else if (t === 'month' || t === 'date' || t === 'week') s = Math.max(1, Math.round(s));
    const sd = dec(s), nd = dec(n), bd = dec(stepBase(el, t));
    if (!sd || !nd || !bd) {
      const k = (n - stepBase(el, t)) / step;
      return Math.abs(k - Math.round(k)) > 1e-9;
    }
    sd[0] *= BigInt(info[1]);
    const [x, y] = decAlign(nd, bd);
    const diff = [x - y, Math.min(nd[1], bd[1])];
    const [a, b] = decAlign(diff, sd);
    return b !== 0n && a % b !== 0n;
  };
  // inputValue is the value of an input, as its value IDL attribute
  // gives it.
  const inputValue = (el) => {
    const t = typeOf(el);
    switch (valueMode(t)) {
      case 'default':
        return N.getAttrNS(el[H], '', 'value') || '';
      case 'default/on': {
        const v = N.getAttrNS(el[H], '', 'value');
        return v === null ? 'on' : v;
      }
      case 'filename': {
        const f = filesOf(el);
        return f.length ? 'C:\\fakepath\\' + f[0].name : '';
      }
    }
    if (N.valueDirty(el[H])) return sanitize(el, t, N.value(el[H]));
    return sanitize(el, t, N.getAttrNS(el[H], '', 'value') || '');
  };
  // setValue sets the value of a text control as a script does, with the
  // dirty value flag, and moves the cursor to the end when it changed.
  const setValue = (el, v) => {
    const old = controlValue(el);
    if (isHTML(el, 'textarea')) v = v.replace(/\r\n?/g, '\n');
    else v = sanitize(el, typeOf(el), v);
    N.setValue(el[H], v);
    if (controlValue(el) !== old) {
      const s = selOf(el);
      s.start = s.end = controlValue(el).length;
      s.dir = 'none';
    }
  };
  // controlValue is the value of an input or textarea.
  const controlValue = (el) => (isHTML(el, 'textarea') ? textareaValue(el) : inputValue(el));
  const textareaValue = (el) => {
    const raw = N.valueDirty(el[H]) ? N.value(el[H]) : childText(el);
    return raw.replace(/\r\n?/g, '\n');
  };
  const childText = (el) => {
    let s = '';
    for (let k = el.firstChild; k; k = k.nextSibling) if (k.nodeType === 3 || k.nodeType === 4) s += k.data;
    return s;
  };
  const files = new WeakMap(); // the FileLists of file inputs
  const filesOf = (el) => (files.has(el) ? Array.from(files.get(el)) : []);
  const setChecked = (el, on) => {
    N.setChecked(el[H], !!on);
  };
  // The indeterminateness of checkboxes: until a script or the user sets
  // it, that of the defaultindeterminate attribute.
  const indeterminates = new WeakMap();
  const indeterminate = {
    get: (el) => {
      const v = indeterminates.get(el);
      return v !== undefined ? v : N.getAttrNS(el[H], '', 'defaultindeterminate') !== null;
    },
    set: (el, v) => indeterminates.set(el, !!v),
    dirty: (el) => indeterminates.has(el),
    clear: (el) => indeterminates.delete(el),
  };

  // __inputType follows a change of the type of an input from old, null
  // for none, as the type attribute's change steps say.
  hidden(g, '__inputType', (el, old) => {
    const t = typeOf(el);
    const o = inputTypes.has(asciiLower(old || '')) ? asciiLower(old || '') : 'text';
    if (o === t) return;
    const om = valueMode(o), nm = valueMode(t);
    if (om === 'value' && nm !== 'value') {
      const v = N.valueDirty(el[H]) ? sanitize(el, o, N.value(el[H])) : null;
      N.clearValue(el[H]);
      if (v !== null && v !== '' && (nm === 'default' || nm === 'default/on')) el.setAttributeNS(null, 'value', v);
    } else if (om !== 'value' && nm === 'value') {
      N.clearValue(el[H]);
    } else if (om === 'value' && N.valueDirty(el[H])) {
      N.setValue(el[H], sanitize(el, t, sanitize(el, o, N.value(el[H]))));
    }
    if (nm !== 'filename') files.delete(el);
    if (!applied('selection', o) && applied('selection', t)) {
      const s = selOf(el);
      s.start = s.end = 0;
      s.dir = 'none';
    }
  });

  // ---- the selection of text controls ----

  const sels = new WeakMap();
  // trusted marks an event that the user agent fires.
  const trusted = (ev) => {
    hidden(ev, '_trusted', true);
    return ev;
  };
  const selOf = (el) => {
    let s = sels.get(el);
    if (!s) {
      s = { start: 0, end: 0, dir: 'none', pending: false };
      sels.set(el, s);
    }
    const n = controlValue(el).length;
    if (s.start > n) s.start = n;
    if (s.end > n) s.end = n;
    return s;
  };
  const hasSelection = (el) => isHTML(el, 'textarea') || applied('selection', typeOf(el));
  const noSelection = () => new DOMException('the selection does not apply to this control', 'InvalidStateError');
  // fireSelect queues a select event at el, unless one is queued.
  const fireSelect = (el) => {
    const s = selOf(el);
    if (s.pending) return;
    s.pending = true;
    N.setTimeout(() => {
      s.pending = false;
      dispatch(el, trusted(new Event('select', { bubbles: true })));
    }, 0);
  };
  const setRange = (el, start, end, dir) => {
    const s = selOf(el);
    const n = controlValue(el).length;
    start = Math.min(start, n);
    end = Math.min(end, n);
    if (start > end) start = end;
    dir = dir === 'forward' || dir === 'backward' ? dir : 'none';
    const changed = s.start !== start || s.end !== end || s.dir !== dir;
    s.start = start, s.end = end, s.dir = dir
    if (changed) fireSelect(el);
  };
  const ulong = (v) => {
    v = Number(v);
    if (!isFinite(v)) return 0;
    v = Math.trunc(v) % 4294967296;
    return v < 0 ? v + 4294967296 : v;
  };
  const selection = {
    select() {
      if (isHTML(this, 'input') && !applied('select', typeOf(this))) return;
      if (isHTML(this, 'input') && !applied('selection', typeOf(this))) {
        fireSelect(this);
        return;
      }
      setRange(this, 0, controlValue(this).length, 'none');
    },
    get selectionStart() {
      if (!hasSelection(this)) return null;
      return selOf(this).start;
    },
    set selectionStart(v) {
      if (!hasSelection(this)) throw noSelection();
      v = ulong(v);
      const s = selOf(this);
      setRange(this, v, Math.max(s.end, v), s.dir);
    },
    get selectionEnd() {
      if (!hasSelection(this)) return null;
      return selOf(this).end;
    },
    set selectionEnd(v) {
      if (!hasSelection(this)) throw noSelection();
      const s = selOf(this);
      setRange(this, s.start, ulong(v), s.dir);
    },
    get selectionDirection() {
      if (!hasSelection(this)) return null;
      return selOf(this).dir;
    },
    set selectionDirection(v) {
      if (!hasSelection(this)) throw noSelection();
      const s = selOf(this);
      setRange(this, s.start, s.end, String(v));
    },
    setSelectionRange(start, end, dir) {
      if (!hasSelection(this)) throw noSelection();
      setRange(this, ulong(start), ulong(end), dir === undefined ? 'none' : String(dir));
    },
    setRangeText(replacement, start, end, mode) {
      if (!hasSelection(this)) throw noSelection();
      if (arguments.length === 0) throw new TypeError('setRangeText needs a replacement');
      replacement = String(replacement);
      const s = selOf(this);
      if (arguments.length === 1) {
        start = s.start;
        end = s.end;
      } else {
        if (arguments.length === 2) throw new TypeError('setRangeText needs an end');
        start = ulong(start);
        end = ulong(end);
        if (start > end) throw new DOMException('the start is after the end', 'IndexSizeError');
      }
      const v = controlValue(this);
      start = Math.min(start, v.length);
      end = Math.min(end, v.length);
      let ss = s.start, se = s.end;
      const nv = v.slice(0, start) + replacement + v.slice(end);
      const newEnd = start + replacement.length;
      mode = mode === undefined ? 'preserve' : String(mode);
      if (!['select', 'start', 'end', 'preserve'].includes(mode)) throw new TypeError('not a selection mode: ' + mode);
      N.setValue(this[H], nv);
      if (mode === 'select') {
        ss = start;
        se = newEnd;
      } else if (mode === 'start') {
        ss = se = start;
      } else if (mode === 'end') {
        ss = se = newEnd;
      } else {
        const delta = replacement.length - (end - start);
        if (ss > end) ss += delta;
        else if (ss > start) ss = start;
        if (se > end) se += delta;
        else if (se > start) se = newEnd;
      }
      const was = [s.start, s.end];
      s.start = Math.min(ss, nv.length);
      s.end = Math.min(se, nv.length);
      if (s.start > s.end) s.start = s.end;
      if (nv !== v || was[0] !== s.start || was[1] !== s.end) fireSelect(this);
    },
  };

  // ---- constraint validation ----

  const customMessages = new WeakMap();
  const validityFlags = ['valueMissing', 'typeMismatch', 'patternMismatch', 'tooLong', 'tooShort', 'rangeUnderflow', 'rangeOverflow', 'stepMismatch', 'badInput', 'customError'];
  // The hooks of the form-associated custom elements, see the custom
  // elements: whether an element is one, its flags and message.
  const faceHooks = { is: () => false, flags: () => ({}), message: () => '' };
  const isFACE = (el) => faceHooks.is(el);
  const disabledEl = (el) => N.matches(el[H], ':disabled');
  // radioGroup is the group of a radio button, itself when it has no name.
  const radioGroup = (el) => {
    const name = N.getAttrNS(el[H], '', 'name');
    if (!name) return [el];
    const form = formOf(el);
    let root = el;
    while (root.parentNode) root = root.parentNode;
    return inclusive(root, 'input').filter((o) => o.namespaceURI === XHTML && typeOf(o) === 'radio' && N.getAttrNS(o[H], '', 'name') === name && formOf(o) === form);
  };
  // inclusive are the elements of a tree that match a selector, with its
  // root.
  const inclusive = (root, sel) => {
    const out = N.query(root[H], sel, false);
    if (root.nodeType === 1 && N.matches(root[H], sel)) out.unshift(root);
    return out;
  };
  const required = (el) => N.getAttrNS(el[H], '', 'required') !== null;
  const isReadOnly = (el) => N.getAttrNS(el[H], '', 'readonly') !== null;
  // validV checks what the v flag forbids more than the u flag does: the
  // syntax characters and double punctuators unescaped in classes.
  const validV = (p) => {
    let depth = 0;
    for (let i = 0; i < p.length; i++) {
      const c = p[i];
      if (c === '\\') {
        i++;
        continue;
      }
      if (c === '[') {
        depth++;
        if (p[i + 1] === '^') i++;
        continue;
      }
      if (depth === 0) continue;
      if (c === ']') depth--;
      else if ('(){}/|'.includes(c)) return false;
      else if (c === p[i + 1] && '&!#$%*+,.:;<=>?@^`~'.includes(c) && c !== '&') return false;
    }
    return true;
  };
  // compilePattern makes the regular expression of a pattern attribute,
  // null when it is not valid.
  const patterns = new Map();
  const compilePattern = (p) => {
    if (patterns.has(p)) return patterns.get(p);
    let re = null;
    try {
      if (!validV(p)) throw new SyntaxError('not a pattern of the v flag');
      new RegExp(p, 'u');
      re = new RegExp('^(?:' + p + ')$', 'u');
    } catch (e) {
      re = null;
    }
    if (patterns.size > 100) patterns.clear();
    patterns.set(p, re);
    return re;
  };
  const patternTest = (re, p, x) => {
    const m = N.patternMatch(p, x);
    return m === null ? re.test(x) : m;
  };
  // flagsOf works out the validity flags of an element.
  const flagsOf = (el) => {
    const f = {};
    const msg = customMessages.get(el) || '';
    if (isFACE(el)) return Object.assign(f, faceHooks.flags(el));
    if (msg !== '') f.customError = true;
    if (isHTML(el, 'input')) {
      const t = typeOf(el);
      const v = inputValue(el);
      if (t === 'radio' && N.getAttrNS(el[H], '', 'name') && !required(el) && radioGroup(el).some((o) => required(o))) {
        f.valueMissing = !radioGroup(el).some((o) => N.checked(o[H]));
      } else if (required(el) && applied('required', t)) {
        if (t === 'checkbox') f.valueMissing = !N.checked(el[H]);
        else if (t === 'radio') f.valueMissing = !!N.getAttrNS(el[H], '', 'name') && !radioGroup(el).some((o) => N.checked(o[H]));
        else if (t === 'file') f.valueMissing = filesOf(el).length === 0;
        else f.valueMissing = v === '' && !isReadOnly(el) && !disabledEl(el);
      }
      if (v !== '') {
        const multi = t === 'email' && N.getAttrNS(el[H], '', 'multiple') !== null;
        const vals = multi ? emailValues(v) : [v];
        if (t === 'url' && !validURL(v)) f.typeMismatch = true;
        if (t === 'email' && vals.some((x) => !emailRe.test(x))) f.typeMismatch = true;
        const p = N.getAttrNS(el[H], '', 'pattern');
        if (p !== null && applied('pattern', t)) {
          const re = compilePattern(p);
          if (re && vals.some((x) => !patternTest(re, p, x))) f.patternMismatch = true;
        }
        if (applied('step', t)) {
          const n = toNumber(t, v);
          if (n !== null) {
            const [min, max] = rangeLimits(el, t);
            if (t === 'time' && min > max) {
              if (n < min && n > max) f.rangeUnderflow = f.rangeOverflow = true;
            } else {
              if (n < min) f.rangeUnderflow = true;
              if (n > max) f.rangeOverflow = true;
            }
            if (stepMismatch(el, t, n)) f.stepMismatch = true;
          }
        }
        if (userEdited.has(el) && applied('maxlength', t)) lengthFlags(el, v, f);
      }
    } else if (isHTML(el, 'textarea')) {
      const v = textareaValue(el);
      if (required(el) && v === '' && !isReadOnly(el) && !disabledEl(el)) f.valueMissing = true;
      if (userEdited.has(el) && v !== '') lengthFlags(el, v, f);
    } else if (isHTML(el, 'select')) {
      if (required(el)) {
        const sel = selectedOptions(el);
        if (sel.length === 0 || (sel.length === 1 && sel[0] === placeholderOption(el))) f.valueMissing = true;
      }
    }
    return f;
  };
  // The values that the user typed are too long or too short.
  const userEdited = new WeakSet();
  const lengthFlags = (el, v, f) => {
    const max = parseInt(N.getAttrNS(el[H], '', 'maxlength'), 10), min = parseInt(N.getAttrNS(el[H], '', 'minlength'), 10);
    if (max >= 0 && v.length > max) f.tooLong = true;
    if (min >= 0 && v.length < min) f.tooShort = true;
  };
  const validOf = (el) => {
    const f = flagsOf(el);
    return !validityFlags.some((k) => f[k]);
  };
  // submittable tells that el is a submittable element.
  const submittable = (el) => isHTML(el, 'button', 'input', 'select', 'textarea') || isFACE(el);
  // barred tells that el is barred from constraint validation.
  const barred = (el) => {
    if (!submittable(el)) return true;
    if (isHTML(el, 'input')) {
      const t = typeOf(el);
      if (typeIn(t, 'hidden reset button')) return true;
      if (isReadOnly(el)) return true;
    }
    if (isHTML(el, 'textarea') && isReadOnly(el)) return true;
    if (isHTML(el, 'button') && buttonType(el) !== 'submit') return true;
    if (isFACE(el) && isReadOnly(el)) return true;
    if (disabledEl(el)) return true;
    for (let n = el.parentNode; n && n.nodeType === 1; n = n.parentNode) if (isHTML(n, 'datalist')) return true;
    return false;
  };
  const willValidate = (el) => !barred(el);
  // checkValid fires invalid at el when it is a candidate that is not
  // valid, and tells that it is valid.
  const checkValid = (el) => {
    if (barred(el) || validOf(el)) return true;
    dispatch(el, trusted(new Event('invalid', { cancelable: true })));
    return false;
  };
  const messageOf = (el) => {
    if (barred(el)) return '';
    if (isFACE(el)) return faceHooks.message(el);
    const f = flagsOf(el);
    if (f.customError) return customMessages.get(el);
    if (f.valueMissing) return 'Please fill out this field.';
    if (f.typeMismatch) return 'Please enter a valid value.';
    if (f.patternMismatch) return 'Please match the requested format.';
    if (f.tooLong) return 'Please shorten this text.';
    if (f.tooShort) return 'Please lengthen this text.';
    if (f.rangeUnderflow) return 'The value is too low.';
    if (f.rangeOverflow) return 'The value is too high.';
    if (f.stepMismatch) return 'Please enter a valid value.';
    return '';
  };
  // ValidityState reads the flags of its element as they are.
  const validityEl = new WeakMap();
  class ValidityState {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
  }
  for (const k of validityFlags.concat(['valid'])) {
    Object.defineProperty(ValidityState.prototype, k, {
      get() {
        const el = validityEl.get(this);
        if (!el) throw new TypeError('Illegal invocation');
        return k === 'valid' ? validOf(el) : !!flagsOf(el)[k];
      },
      configurable: true,
      enumerable: true,
    });
  }
  Object.defineProperty(ValidityState.prototype, Symbol.toStringTag, { value: 'ValidityState', configurable: true });
  g.ValidityState = ValidityState;
  const validities = new WeakMap();
  const validityOf = (el) => {
    let v = validities.get(el);
    if (!v) {
      v = Object.create(ValidityState.prototype);
      validityEl.set(v, el);
      validities.set(el, v);
    }
    return v;
  };
  // A form's controls that are candidates and not valid, in tree order,
  // each sent an invalid event; true when there are none.
  const checkForm = (form) => {
    let ok = true;
    for (const el of formControls(form)) if (submittable(el) && !checkValid(el)) ok = false;
    return ok;
  };
  // The members of the listed elements.
  const validation = {
    get willValidate() {
      return willValidate(this);
    },
    get validity() {
      return validityOf(this);
    },
    get validationMessage() {
      return messageOf(this);
    },
    checkValidity() {
      return checkValid(this);
    },
    reportValidity() {
      return checkValid(this);
    },
    setCustomValidity(msg) {
      if (arguments.length === 0) throw new TypeError('setCustomValidity needs a message');
      customMessages.set(this, String(msg).replace(/\r\n?/g, '\n'));
    },
  };
  const control = {
    get form() {
      return formOf(this);
    },
    get labels() {
      return labelsOf(this);
    },
  };
  Object.defineProperties(control, Object.getOwnPropertyDescriptors(validation));

  // __formState gives the states of form controls that pseudo-classes
  // match, undefined to leave them to the engine.
  hidden(g, '__formState', (el, name) => {
    switch (name) {
      case 'valid':
      case 'invalid': {
        let valid;
        if (isHTML(el, 'form')) valid = formControls(el).every((c) => !submittable(c) || barred(c) || validOf(c));
        else if (isHTML(el, 'fieldset')) valid = N.query(el[H], listedElements, false).every((c) => !submittable(c) || barred(c) || validOf(c));
        else if (submittable(el) && !barred(el)) valid = validOf(el);
        else return false;
        return valid === (name === 'valid');
      }
      case 'in-range':
      case 'out-of-range': {
        if (!isHTML(el, 'input') || barred(el)) return false;
        const t = typeOf(el);
        if (!applied('step', t)) return false;
        const [min, max] = rangeLimits(el, t);
        if (isNaN(min) && isNaN(max)) return false;
        const f = flagsOf(el);
        return (f.rangeUnderflow || f.rangeOverflow) === (name === 'out-of-range');
      }
      case 'checked':
        if (isHTML(el, 'input')) return typeIn(typeOf(el), 'checkbox radio') && N.checked(el[H]);
        if (isHTML(el, 'option')) return optionSelected(el);
        return false;
      case 'indeterminate':
        if (isHTML(el, 'input')) {
          const t = typeOf(el);
          if (t === 'checkbox') return indeterminate.get(el);
          if (t === 'radio') return !radioGroup(el).some((o) => N.checked(o[H]));
          return false;
        }
        return undefined;
      case 'placeholder-shown':
        if (isHTML(el, 'input')) return N.getAttrNS(el[H], '', 'placeholder') !== null && applied('placeholder', typeOf(el)) && inputValue(el) === '';
        if (isHTML(el, 'textarea')) return N.getAttrNS(el[H], '', 'placeholder') !== null && textareaValue(el) === '';
        return false;
      case 'required':
      case 'optional': {
        let can = isHTML(el, 'select', 'textarea');
        if (isHTML(el, 'input')) can = applied('required', typeOf(el));
        if (!can) return isHTML(el, 'input') ? name === 'optional' : undefined;
        return required(el) === (name === 'required');
      }
      case 'read-write':
      case 'read-only': {
        let rw;
        if (isHTML(el, 'input')) rw = applied('readonly', typeOf(el)) && !isReadOnly(el) && !disabledEl(el);
        else if (isHTML(el, 'textarea')) rw = !isReadOnly(el) && !disabledEl(el);
        else return undefined;
        return rw === (name === 'read-write');
      }
      case 'user-valid':
      case 'user-invalid':
      case 'autofill':
        return false;
    }
    return undefined;
  });

  // ---- input ----

  // The reflection of attributes limited to non-negative numbers, and to
  // numbers greater than zero.
  const reflectLimited = (cls, name, attr, dflt, positive) => {
    def(cls.prototype, name, function () {
      const v = N.getAttrNS(this[H], '', attr);
      const n = v === null ? NaN : parseNonNegative(v);
      return isNaN(n) || (positive && n === 0) || n > 2147483647 ? dflt : n;
    }, function (v) {
      v = Number(v);
      v = isFinite(v) ? Math.trunc(v) : 0;
      if (positive ? v === 0 : v < 0 || v > 2147483647) {
        if (positive || v < 0) throw new DOMException('the value is out of range', 'IndexSizeError');
      }
      this.setAttributeNS(null, attr, String(v));
    });
  };
  const parseNonNegative = (s) => {
    const m = /^[ \t\n\f\r]*\+?([0-9]+)/.exec(s);
    return m ? Number(m[1]) : NaN;
  };
  // reflectKeyword reflects an enumerated attribute: the keywords, the
  // default for a missing one and that for an invalid one.
  const reflectKeyword = (cls, name, attr, keywords, missing, invalid) => {
    def(cls.prototype, name, function () {
      const v = N.getAttrNS(this[H], '', attr);
      if (v === null) return missing;
      const k = asciiLower(v);
      return keywords.includes(k) ? k : invalid;
    }, function (v) {
      this.setAttributeNS(null, attr, String(v));
    });
  };
  class HTMLInputElement extends HTMLElement {
    get type() {
      return typeOf(this);
    }
    set type(v) {
      this.setAttributeNS(null, 'type', v);
    }
    get value() {
      return inputValue(this);
    }
    set value(v) {
      v = v === null ? '' : String(v);
      switch (valueMode(typeOf(this))) {
        case 'default':
        case 'default/on':
          this.setAttributeNS(null, 'value', v);
          return;
        case 'filename':
          if (v !== '') throw new DOMException('the value of a file input can only be emptied', 'InvalidStateError');
          files.set(this, fileList([]));
          return;
      }
      setValue(this, v);
    }
    get valueAsNumber() {
      const t = typeOf(this);
      if (!applied('valueAsNumber', t)) return NaN;
      const n = toNumber(t, inputValue(this));
      return n === null ? NaN : n;
    }
    set valueAsNumber(v) {
      const t = typeOf(this);
      v = Number(v);
      if (!isFinite(v) && !isNaN(v)) throw new TypeError('the value is not finite');
      if (!applied('valueAsNumber', t)) throw new DOMException('valueAsNumber does not apply to this type', 'InvalidStateError');
      setValue(this, isNaN(v) ? '' : fromNumber(t, v));
    }
    get valueAsDate() {
      const t = typeOf(this);
      if (!applied('valueAsDate', t)) return null;
      return toDate(t, inputValue(this));
    }
    set valueAsDate(v) {
      const t = typeOf(this);
      if (!applied('valueAsDate', t)) throw new DOMException('valueAsDate does not apply to this type', 'InvalidStateError');
      if (v === null) {
        setValue(this, '');
        return;
      }
      if (!(v instanceof Date)) throw new TypeError('the value is not a Date');
      setValue(this, isNaN(v.getTime()) ? '' : fromDate(t, v));
    }
    stepUp(n) {
      step(this, n === undefined ? 1 : n, 1);
    }
    stepDown(n) {
      step(this, n === undefined ? 1 : n, -1);
    }
    get checked() {
      return N.checked(this[H]);
    }
    set checked(v) {
      setChecked(this, v);
    }
    get indeterminate() {
      return indeterminate.get(this);
    }
    set indeterminate(v) {
      indeterminate.set(this, !!v);
    }
    get defaultValue() {
      return N.getAttrNS(this[H], '', 'value') || '';
    }
    set defaultValue(v) {
      this.setAttributeNS(null, 'value', v);
    }
    get files() {
      if (typeOf(this) !== 'file') return null;
      if (!files.has(this)) files.set(this, fileList([]));
      return files.get(this);
    }
    set files(v) {
      if (typeOf(this) !== 'file' || v === null || v === undefined) return;
      if (!isA(v, FileList)) throw new TypeError('not a FileList');
      files.set(this, v);
    }
    get list() {
      if (!applied('list', typeOf(this))) return null;
      const id = N.getAttrNS(this[H], '', 'list');
      const d = id === null ? null : treeById(this, id);
      return d && isHTML(d, 'datalist') ? d : null;
    }
    showPicker() {
      if (disabledEl(this) || (isReadOnly(this) && applied('readonly', typeOf(this)))) throw new DOMException('the control is not mutable', 'InvalidStateError');
      throw new DOMException('showPicker needs a user gesture', 'NotAllowedError');
    }
  }
  mixin(HTMLInputElement, control, selection);
  Object.defineProperty(HTMLInputElement.prototype, 'labels', Object.getOwnPropertyDescriptor(class {
    get labels() {
      return typeOf(this) === 'hidden' ? null : labelsOf(this);
    }
  }.prototype, 'labels'));
  reflect(HTMLInputElement, ['name', 'placeholder', 'accept', 'alt', 'min', 'max', 'step', 'pattern', 'dirName', 'formTarget', 'autocomplete']);
  reflect(HTMLInputElement, ['src', 'formAction'], 'url');
  reflect(HTMLInputElement, ['disabled', 'required', 'readOnly', 'multiple', 'formNoValidate', 'switch', 'defaultIndeterminate'], 'bool');
  reflectLimited(HTMLInputElement, 'maxLength', 'maxlength', -1, false);
  reflectLimited(HTMLInputElement, 'minLength', 'minlength', -1, false);
  reflectLimited(HTMLInputElement, 'size', 'size', 20, true);
  reflectKeyword(HTMLInputElement, 'formMethod', 'formmethod', ['get', 'post', 'dialog'], '', 'get');
  reflectKeyword(HTMLInputElement, 'formEnctype', 'formenctype', ['application/x-www-form-urlencoded', 'multipart/form-data', 'text/plain'], '', 'application/x-www-form-urlencoded');
  def(HTMLInputElement.prototype, 'defaultChecked', function () {
    return N.getAttrNS(this[H], '', 'checked') !== null;
  }, function (v) {
    if (v) this.setAttributeNS(null, 'checked', '');
    else this.removeAttributeNS(null, 'checked');
  });
  for (const k of ['height', 'width']) {
    def(HTMLInputElement.prototype, k, function () {
      if (typeOf(this) !== 'image') return 0;
      const v = parseNonNegative(N.getAttrNS(this[H], '', k) || '');
      return isNaN(v) ? 0 : v;
    }, function (v) {
      this.setAttributeNS(null, k, String(ulong(v)));
    });
  }
  // formAction is the URL of the document when the attribute is missing
  // or empty.
  for (const C of [HTMLInputElement]) {
    def(C.prototype, 'formAction', function () {
      const v = N.getAttrNS(this[H], '', 'formaction');
      if (v === null || v === '') return N.url();
      const r = N.resolveIn(this[H], v);
      return r === null ? v : r;
    }, function (v) {
      this.setAttributeNS(null, 'formaction', v);
    });
  }

  // step is stepUp and stepDown: dir is 1 or -1.
  const step = (el, n, dir) => {
    const t = typeOf(el);
    if (!applied('step', t)) throw new DOMException('stepping does not apply to this type', 'InvalidStateError');
    const s = allowedStep(el, t);
    if (s === null) throw new DOMException('the control has no allowed step', 'InvalidStateError');
    n = Number(n);
    n = isFinite(n) ? Math.trunc(n) : 0;
    const [min, max] = rangeLimits(el, t);
    if (min > max) return;
    const base = stepBase(el, t);
    if (!isNaN(min)) {
      const first = base + Math.ceil((min - base) / s - 1e-9) * s;
      if (!isNaN(max) && first > max) return;
    }
    let value = toNumber(t, inputValue(el));
    if (value === null) value = 0;
    const before = value;
    const k = (value - base) / s;
    if (Math.abs(k - Math.round(k)) > 1e-9) {
      value = base + (dir > 0 ? Math.ceil(k) : Math.floor(k)) * s;
    } else {
      value += dir * n * s;
    }
    if (!isNaN(min) && value < min) value = base + Math.ceil((min - base) / s - 1e-9) * s;
    if (!isNaN(max) && value > max) value = base + Math.floor((max - base) / s + 1e-9) * s;
    if ((dir < 0 && value > before) || (dir > 0 && value < before)) return;
    setValue(el, fromNumber(t, roundStepped(value, s, base)));
  };
  // roundStepped drops the error of floating point arithmetic from a
  // value stepped from the base by a step.
  const roundStepped = (v, s, base) => {
    const digits = (x) => {
      const str = String(x);
      const m = /\.([0-9]+)/.exec(str);
      const e = /e-([0-9]+)/.exec(str);
      return (m ? m[1].length : 0) + (e ? +e[1] : 0);
    };
    const d = Math.max(digits(s), digits(base));
    return d < 16 ? Number(v.toFixed(d)) : v;
  };

  // FileList, of the files of a file input.
  class FileList {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    item(i) {
      return this[i] || null;
    }
  }
  Object.defineProperty(FileList.prototype, Symbol.toStringTag, { value: 'FileList', configurable: true });
  const fileList = (a) => {
    const l = Object.create(FileList.prototype);
    a.forEach((f, i) => Object.defineProperty(l, i, { value: f, enumerable: true }));
    Object.defineProperty(l, 'length', { value: a.length });
    return l;
  };
  def(FileList.prototype, 'length', function () {
    return 0;
  });
  FileList.prototype[Symbol.iterator] = Array.prototype[Symbol.iterator];
  // DataTransfer, which makes FileLists of files for scripts.
  class DataTransfer {
    constructor() {
      const files = [];
      hidden(this, '_files', files);
      const items = Object.create(DataTransferItemList.prototype);
      hidden(items, '_files', files);
      hidden(this, '_items', items);
      this.dropEffect = 'none';
      this.effectAllowed = 'none';
    }
    get items() {
      return this._items;
    }
    get files() {
      return fileList(this._files);
    }
    get types() {
      return this._files.length ? ['Files'] : [];
    }
    getData() {
      return '';
    }
    setData() {}
    clearData() {}
    setDragImage() {}
  }
  class DataTransferItemList {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get length() {
      return this._files.length;
    }
    add(data) {
      if (isA(data, File)) this._files.push(data);
      return null;
    }
    remove(i) {
      this._files.splice(i, 1);
    }
    clear() {
      this._files.length = 0;
    }
  }
  Object.assign(g, { FileList, DataTransfer, DataTransferItemList });

  // ---- textarea ----

  class HTMLTextAreaElement extends HTMLElement {
    get type() {
      return 'textarea';
    }
    get value() {
      return textareaValue(this);
    }
    set value(v) {
      setValue(this, v === null ? '' : String(v));
    }
    get defaultValue() {
      return childText(this);
    }
    set defaultValue(v) {
      this.textContent = v;
    }
    get textLength() {
      return textareaValue(this).length;
    }
  }
  mixin(HTMLTextAreaElement, control, selection);
  reflect(HTMLTextAreaElement, ['name', 'placeholder', 'autocomplete', 'dirName']);
  reflect(HTMLTextAreaElement, ['disabled', 'required', 'readOnly'], 'bool');
  reflectLimited(HTMLTextAreaElement, 'maxLength', 'maxlength', -1, false);
  reflectLimited(HTMLTextAreaElement, 'minLength', 'minlength', -1, false);
  reflectLimited(HTMLTextAreaElement, 'rows', 'rows', 2, true);
  reflectLimited(HTMLTextAreaElement, 'cols', 'cols', 20, true);
  reflectKeyword(HTMLTextAreaElement, 'wrap', 'wrap', ['soft', 'hard', 'off'], '', '');
  def(HTMLTextAreaElement.prototype, 'wrap', function () {
    return N.getAttrNS(this[H], '', 'wrap') || '';
  }, function (v) {
    this.setAttributeNS(null, 'wrap', v);
  });

  // ---- select and option ----

  // The selectedness of options is kept by the engine (N.optSelected),
  // with the dirtiness here.
  const optionDirty = new WeakSet();
  const selectOf = (o) => {
    const p = o.parentNode;
    if (!p || p.nodeType !== 1) return null;
    if (isHTML(p, 'select')) return p;
    if (isHTML(p, 'optgroup') && p.parentNode && isHTML(p.parentNode, 'select')) return p.parentNode;
    for (let n = p; n && n.nodeType === 1; n = n.parentNode) {
      if (isHTML(n, 'select')) return N.options(n[H]).includes(o) ? n : null;
      if (isHTML(n, 'datalist')) return null;
    }
    return null;
  };
  const multiple = (sel) => N.getAttrNS(sel[H], '', 'multiple') !== null;
  const displaySize = (sel) => {
    const v = parseNonNegative(N.getAttrNS(sel[H], '', 'size') || '');
    return isNaN(v) || v === 0 ? (multiple(sel) ? 4 : 1) : v;
  };
  // settle runs the selectedness setting algorithm of a select: a single
  // one keeps the last of its selected options, and one shown as a box
  // selects its first option that is not disabled when none is.
  // settled has what each select looked like when it was settled last: its
  // options, which of them are disabled, and its multiple and size, as the
  // selectedness setting algorithm runs again only when they change.
  const settled = new WeakMap();
  const snap = (sel) => {
    const opts = N.options(sel[H]);
    return { opts, key: (multiple(sel) ? 'm' : '') + displaySize(sel) + ':' + opts.map((o) => (optionDisabled(o) ? 'd' : 'e')).join('') };
  };
  const sameSnap = (a, b) => a && a.key === b.key && a.opts.length === b.opts.length && a.opts.every((o, i) => o === b.opts[i]);
  const settle = (sel) => {
    const now = snap(sel);
    if (sameSnap(settled.get(sel), now)) return;
    settled.set(sel, now);
    if (multiple(sel)) return;
    const opts = N.options(sel[H]);
    const on = opts.filter((o) => N.optSelected(o[H]));
    if (on.length > 1) {
      for (const o of on.slice(0, -1)) N.setOptSelected(o[H], false);
    } else if (on.length === 0 && displaySize(sel) === 1) {
      const first = opts.find((o) => !optionDisabled(o));
      if (first) N.setOptSelected(first[H], true);
    }
  };
  const optionDisabled = (o) => disabledEl(o);
  const optionSelected = (o) => {
    const sel = selectOf(o);
    if (sel) settle(sel);
    return N.optSelected(o[H]);
  };
  const selectedOptions = (sel) => {
    settle(sel);
    return N.options(sel[H]).filter((o) => N.optSelected(o[H]));
  };
  const setOptionSelected = (o, on) => {
    optionDirty.add(o);
    N.setOptSelected(o[H], !!on);
    const sel = selectOf(o);
    if (sel && on) settled.set(sel, snap(sel));
    else if (sel) settled.delete(sel);
    if (sel && on && !multiple(sel)) for (const x of N.options(sel[H])) if (x !== o) N.setOptSelected(x[H], false);
  };
  // placeholderOption is the placeholder label option of a select.
  const placeholderOption = (sel) => {
    if (multiple(sel) || displaySize(sel) !== 1) return null;
    const first = N.options(sel[H])[0];
    if (!first || optionValue(first) !== '') return null;
    for (let p = first.parentNode; p && p !== sel; p = p.parentNode) if (isHTML(p, 'optgroup')) return null;
    return first;
  };
  const optionText = (o) => {
    let s = '';
    const walk = (n) => {
      for (let k = n.firstChild; k; k = k.nextSibling) {
        if (k.nodeType === 3) s += k.data;
        else if (k.nodeType === 1 && !(k.localName === 'script' && (k.namespaceURI === XHTML || k.namespaceURI === 'http://www.w3.org/2000/svg')) && !(k.localName === 'img' && k.namespaceURI === XHTML)) walk(k);
      }
    };
    walk(o);
    return stripWS(s).replace(/[ \t\n\f\r]+/g, ' ');
  };
  const optionValue = (o) => {
    const v = N.getAttrNS(o[H], '', 'value');
    return v === null ? optionText(o) : v;
  };
  // __optionSelected follows a change of the selected attribute of an
  // option.
  hidden(g, '__optionSelected', (o) => {
    if (optionDirty.has(o)) return;
    const on = N.getAttrNS(o[H], '', 'selected') !== null;
    N.setOptSelected(o[H], on);
    const sel = selectOf(o);
    if (sel && on && !multiple(sel)) for (const x of N.options(sel[H])) if (x !== o) N.setOptSelected(x[H], false);
    if (sel) settled.delete(sel);
  });
  const setOptionsLength = (sel, n) => {
    n = ulong(n);
    const os = N.options(sel[H]);
    if (n > 100000) return;
    if (n > os.length) {
      const doc = sel.ownerDocument;
      for (let i = os.length; i < n; i++) sel.appendChild(doc.createElement('option'));
    } else {
      for (let i = os.length - 1; i >= n; i--) os[i].remove();
    }
  };
  const addOption = (sel, opt, before) => {
    if (!isHTML(opt, 'option', 'optgroup') && !isHTML(opt, 'hr')) throw new TypeError('not an option or optgroup');
    if (opt.contains(sel)) throw new DOMException('the element is an ancestor of the select', 'HierarchyRequestError');
    if (before !== null && before !== undefined && typeof before === 'object') {
      if (!sel.contains(before)) throw new DOMException('the reference is not in the select', 'NotFoundError');
      if (before === opt) return;
      before.parentNode.insertBefore(opt, before);
      return;
    }
    const ref = before === null || before === undefined ? null : N.options(sel[H])[Math.trunc(Number(before)) | 0] || null;
    if (ref) ref.parentNode.insertBefore(opt, ref);
    else sel.appendChild(opt);
  };
  const removeOption = (sel, i) => {
    i = Math.trunc(Number(i)) | 0;
    const o = N.options(sel[H])[i];
    if (o) o.remove();
  };
  const setOptionAt = (sel, i, opt) => {
    const os = N.options(sel[H]);
    if (opt === null || opt === undefined) {
      if (os[i]) os[i].remove();
      return;
    }
    if (!isHTML(opt, 'option')) throw new TypeError('not an option');
    if (i > os.length) {
      const doc = sel.ownerDocument;
      const frag = doc.createDocumentFragment();
      for (let k = os.length; k < i; k++) frag.appendChild(doc.createElement('option'));
      sel.appendChild(frag);
    }
    const cur = N.options(sel[H]);
    if (i < cur.length) cur[i].parentNode.replaceChild(opt, cur[i]);
    else sel.appendChild(opt);
  };
  class HTMLSelectElement extends HTMLElement {
    get type() {
      return multiple(this) ? 'select-multiple' : 'select-one';
    }
    get value() {
      const o = selectedOptions(this)[0];
      return o ? optionValue(o) : '';
    }
    set value(v) {
      v = String(v);
      let found = false;
      for (const o of N.options(this[H])) {
        if (!found && optionValue(o) === v) {
          found = true;
          N.setOptSelected(o[H], true);
          optionDirty.add(o);
        } else N.setOptSelected(o[H], false);
      }
      settled.set(this, snap(this));
    }
    get options() {
      return childList(this, 'options', () => {
        const n = this[H];
        const o = htmlCollection(() => N.options(n), HTMLOptionsCollection);
        optionsSelect.set(o, this);
        listStates.get(o).setIndex = (i, v) => setOptionAt(this, i, v);
        return o;
      });
    }
    get selectedOptions() {
      return childList(this, 'selectedOptions', () => htmlCollection(() => selectedOptions(this)));
    }
    get length() {
      return N.options(this[H]).length;
    }
    set length(n) {
      setOptionsLength(this, n);
    }
    item(i) {
      return N.options(this[H])[ulong(i)] || null;
    }
    namedItem(name) {
      return this.options.namedItem(name);
    }
    get selectedIndex() {
      const opts = N.options(this[H]);
      settle(this);
      return opts.findIndex((o) => N.optSelected(o[H]));
    }
    set selectedIndex(i) {
      i = Math.trunc(Number(i)) | 0;
      const opts = N.options(this[H]);
      opts.forEach((o, k) => N.setOptSelected(o[H], false));
      if (opts[i]) {
        N.setOptSelected(opts[i][H], true);
        optionDirty.add(opts[i]);
      }
      settled.set(this, snap(this));
    }
    add(opt, before) {
      addOption(this, opt, before);
    }
    remove(i) {
      if (arguments.length === 0) return childNode.remove.call(this);
      removeOption(this, i);
    }
    showPicker() {
      if (disabledEl(this)) throw new DOMException('the control is not mutable', 'InvalidStateError');
      throw new DOMException('showPicker needs a user gesture', 'NotAllowedError');
    }
  }
  mixin(HTMLSelectElement, control);
  reflect(HTMLSelectElement, ['name', 'autocomplete']);
  reflect(HTMLSelectElement, ['disabled', 'required', 'multiple'], 'bool');
  def(HTMLSelectElement.prototype, 'size', function () {
    const v = parseNonNegative(N.getAttrNS(this[H], '', 'size') || '');
    return isNaN(v) || v > 2147483647 ? 0 : v;
  }, function (v) {
    this.setAttributeNS(null, 'size', String(ulong(v) > 2147483647 ? 0 : ulong(v)));
  });

  class HTMLOptionElement extends HTMLElement {
    get value() {
      return optionValue(this);
    }
    set value(v) {
      this.setAttributeNS(null, 'value', v);
    }
    get text() {
      return optionText(this);
    }
    set text(v) {
      this.textContent = v;
    }
    get label() {
      const l = N.getAttrNS(this[H], '', 'label');
      return l === null || l === '' ? (l === '' ? '' : optionText(this)) : l;
    }
    set label(v) {
      this.setAttributeNS(null, 'label', v);
    }
    get selected() {
      return optionSelected(this);
    }
    set selected(v) {
      setOptionSelected(this, v);
    }
    get index() {
      const s = selectOf(this);
      return s ? N.options(s[H]).indexOf(this) : 0;
    }
    get form() {
      const s = selectOf(this);
      return s ? formOf(s) : null;
    }
  }
  reflect(HTMLOptionElement, ['disabled'], 'bool');
  def(HTMLOptionElement.prototype, 'label', function () {
    const l = N.getAttrNS(this[H], '', 'label');
    return l === null ? optionText(this) : l;
  }, function (v) {
    this.setAttributeNS(null, 'label', v);
  });
  def(HTMLOptionElement.prototype, 'defaultSelected', function () {
    return N.getAttrNS(this[H], '', 'selected') !== null;
  }, function (v) {
    if (v) this.setAttributeNS(null, 'selected', '');
    else this.removeAttributeNS(null, 'selected');
  });

  // ---- buttons ----

  // buttonType is the state of the type attribute of a button: in the
  // auto state a button with a command or the child of a select is a
  // plain button.
  const buttonType = (el) => {
    const t = asciiLower(N.getAttrNS(el[H], '', 'type') || '');
    if (t === 'reset' || t === 'button' || t === 'submit') return t;
    if (N.getAttrNS(el[H], '', 'command') !== null || N.getAttrNS(el[H], '', 'commandfor') !== null) return 'button';
    if (el.parentNode && isHTML(el.parentNode, 'select')) return 'button';
    return 'submit';
  };
  class HTMLButtonElement extends HTMLElement {
    get type() {
      return buttonType(this);
    }
    set type(v) {
      this.setAttributeNS(null, 'type', v);
    }
  }
  mixin(HTMLButtonElement, control);
  reflect(HTMLButtonElement, ['name', 'value', 'formTarget', 'command']);
  reflect(HTMLButtonElement, ['disabled', 'formNoValidate'], 'bool');
  reflectKeyword(HTMLButtonElement, 'formMethod', 'formmethod', ['get', 'post', 'dialog'], '', 'get');
  reflectKeyword(HTMLButtonElement, 'formEnctype', 'formenctype', ['application/x-www-form-urlencoded', 'multipart/form-data', 'text/plain'], '', 'application/x-www-form-urlencoded');
  def(HTMLButtonElement.prototype, 'formAction', Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'formAction').get,
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'formAction').set);

  // ---- form ----

  // isSubmitButton tells that el is a submit button.
  const isSubmitButton = (el) => (isHTML(el, 'button') && buttonType(el) === 'submit') || (isHTML(el, 'input') && typeIn(typeOf(el), 'submit image'));
  const constructing = new WeakSet(); // the forms whose entry list is made
  // entryList constructs the entry list of a form, with its submitter,
  // into a FormData; null when it is being made already.
  const entryList = (form, submitter, fd, charset = 'UTF-8') => {
    if (constructing.has(form)) return null;
    constructing.add(form);
    try {
      for (const el of formControlsAll(form)) {
        if (!submittable(el)) continue;
        let inList = false;
        for (let n = el.parentNode; n && n.nodeType === 1; n = n.parentNode) if (isHTML(n, 'datalist')) inList = true;
        if (inList || disabledEl(el)) continue;
        if (isSubmitButton(el) || isHTML(el, 'button')) {
          if (el !== submitter) continue;
        }
        if (isHTML(el, 'input')) {
          const t = typeOf(el);
          if (typeIn(t, 'reset button') || (typeIn(t, 'checkbox radio') && !N.checked(el[H]))) continue;
          if (t === 'image') {
            if (el !== submitter) continue;
            const name = N.getAttrNS(el[H], '', 'name');
            const p = name ? name + '.' : '';
            fd.append(p + 'x', '0');
            fd.append(p + 'y', '0');
            continue;
          }
        }
        if (faceEntries(fd, el)) continue;
        const name = N.getAttrNS(el[H], '', 'name');
        if (name === null || name === '') continue;
        if (isHTML(el, 'select')) {
          for (const o of selectedOptions(el)) if (!optionDisabled(o)) fd.append(name, optionValue(o));
        } else if (isHTML(el, 'input')) {
          const t = typeOf(el);
          if (t === 'file') {
            const fs = filesOf(el);
            if (fs.length === 0) fd.append(name, new File([], '', { type: 'application/octet-stream' }));
            else for (const f of fs) fd.append(name, f);
          } else if (t === 'hidden' && asciiLower(name) === '_charset_') {
            fd.append(name, charset);
          } else {
            fd.append(name, inputValue(el));
          }
        } else if (isHTML(el, 'textarea')) {
          fd.append(name, textareaValue(el));
        } else if (isHTML(el, 'button')) {
          fd.append(name, N.getAttrNS(el[H], '', 'value') || '');
        }
        const dirname = N.getAttrNS(el[H], '', 'dirname');
        if (dirname && (isHTML(el, 'textarea') || (isHTML(el, 'input') && typeIn(typeOf(el), 'hidden text search tel url email password submit reset button')))) {
          fd.append(dirname, N.matches(el[H], ':dir(rtl)') ? 'rtl' : 'ltr');
        }
      }
      dispatch(form, trusted(new FormDataEvent('formdata', { bubbles: true, formData: fd })));
    } finally {
      constructing.delete(form);
    }
    return fd;
  };
  // formControlsAll are the controls of a form with its image buttons.
  const formControlsAll = (form) => {
    let root = form;
    while (root.parentNode) root = root.parentNode;
    return N.query(root[H], listedElements, false).filter((e) => e.namespaceURI === XHTML && formOf(e) === form);
  };
  class FormDataEvent extends Event {
    constructor(type, init) {
      super(type, init);
      if (!init || !isA(init.formData, FormData)) throw new TypeError('FormDataEvent needs formData');
      hidden(this, '_fd', init.formData);
    }
    get formData() {
      return this._fd;
    }
  }
  g.FormDataEvent = FormDataEvent;
  // checkSubmitter checks the submitter of requestSubmit and FormData.
  const checkSubmitter = (form, submitter) => {
    if (!isSubmitButton(submitter)) throw new TypeError('the submitter is not a submit button');
    if (formOf(submitter) !== form) throw new DOMException('the submitter is not of this form', 'NotFoundError');
  };
  // resetControl runs the reset algorithm of a control.
  const resetControl = (el) => {
    if (isHTML(el, 'input')) {
      N.clearValue(el[H]);
      N.clearChecked(el[H]);
      files.delete(el);
      userEdited.delete(el);
      indeterminate.clear(el);
    } else if (isHTML(el, 'textarea')) {
      N.clearValue(el[H]);
      userEdited.delete(el);
    } else if (isHTML(el, 'select')) {
      for (const o of N.options(el[H])) {
        optionDirty.delete(o);
        N.setOptSelected(o[H], N.getAttrNS(o[H], '', 'selected') !== null);
      }
      settled.delete(el);
      settle(el);
    } else if (isHTML(el, 'output')) {
      const d = outputDefault.get(el);
      outputDefault.delete(el);
      if (d !== undefined) el.textContent = d;
    }
  };
  const submitting = new WeakSet();
  // submitForm submits a form from its submitter, with the interactive
  // validation and the submit event when it is not submitted by submit().
  const submitForm = (form, submitter, fromSubmit) => {
    if (!form.isConnected) return;
    if (!fromSubmit) {
      if (submitting.has(form)) return;
      const noValidate = N.getAttrNS(form[H], '', 'novalidate') !== null || (submitter !== form && N.getAttrNS(submitter[H], '', 'formnovalidate') !== null);
      submitting.add(form);
      let go;
      try {
        if (!noValidate && !checkForm(form)) return;
        go = dispatch(form, trusted(new SubmitEvent('submit', { bubbles: true, cancelable: true, submitter: submitter === form ? null : submitter })));
      } finally {
        submitting.delete(form);
      }
      if (!go || !form.isConnected) return;
    }
    if (constructing.has(form)) return;
    const fd = entryList(form, submitter === form ? null : submitter, new FormData(), N.formEncoding(form[H]));
    if (fd === null || !form.isConnected) return;
    const latin1 = (bytes) => {
      let out = '';
      for (let i = 0; i < bytes.length; i += 8192) out += String.fromCharCode.apply(null, bytes.subarray(i, i + 8192));
      return out;
    };
    const pairs = fd._list.map(([k, v]) => (isA(v, File) ? [k, v.name, v.type, latin1(v._bytes)] : [k, String(v)]));
    N.submit(form[H], submitter === form ? null : submitter[H], pairs);
  };
  class HTMLFormElement extends HTMLElement {
    get elements() {
      return childList(this, 'controls', () => controlsCollection(() => formControls(this)));
    }
    get length() {
      return formControls(this).length;
    }
    submit() {
      submitForm(this, this, true);
    }
    requestSubmit(submitter) {
      if (submitter !== undefined && submitter !== null) checkSubmitter(this, submitter);
      else submitter = this;
      submitForm(this, submitter, false);
    }
    reset() {
      if (resetting.has(this)) return;
      resetting.add(this);
      try {
        if (dispatch(this, trusted(new Event('reset', { bubbles: true, cancelable: true })))) {
          for (const el of formControlsAll(this)) resetControl(el);
          ceFormReset(this);
        }
      } finally {
        resetting.delete(this);
      }
    }
    checkValidity() {
      return checkForm(this);
    }
    reportValidity() {
      return checkForm(this);
    }
    get action() {
      const a = N.getAttrNS(this[H], '', 'action');
      if (a === null || a === '') return N.url();
      const r = N.resolveIn(this[H], a);
      return r === null ? a : r;
    }
    set action(v) {
      this.setAttributeNS(null, 'action', v);
    }
  }
  const resetting = new WeakSet();
  reflect(HTMLFormElement, ['name', 'target', 'acceptCharset', 'rel']);
  reflect(HTMLFormElement, ['noValidate'], 'bool');
  reflectKeyword(HTMLFormElement, 'method', 'method', ['get', 'post', 'dialog'], 'get', 'get');
  reflectKeyword(HTMLFormElement, 'enctype', 'enctype', ['application/x-www-form-urlencoded', 'multipart/form-data', 'text/plain'], 'application/x-www-form-urlencoded', 'application/x-www-form-urlencoded');
  reflectKeyword(HTMLFormElement, 'encoding', 'enctype', ['application/x-www-form-urlencoded', 'multipart/form-data', 'text/plain'], 'application/x-www-form-urlencoded', 'application/x-www-form-urlencoded');
  reflectKeyword(HTMLFormElement, 'autocomplete', 'autocomplete', ['on', 'off'], 'on', 'on');
  def(HTMLFormElement.prototype, 'acceptCharset', function () {
    return N.getAttrNS(this[H], '', 'accept-charset') || '';
  }, function (v) {
    this.setAttributeNS(null, 'accept-charset', v);
  });

  // ---- labels ----

  // labelable tells that el is a labelable element.
  const labelable = (el) =>
    (isHTML(el, 'button', 'meter', 'output', 'progress', 'select', 'textarea') || (isHTML(el, 'input') && typeOf(el) !== 'hidden') || isFACE(el));
  // labelControl is the labeled control of a label.
  const labelControl = (l) => {
    const id = N.getAttrNS(l[H], '', 'for');
    if (id !== null) {
      const el = treeById(l, id);
      return el && labelable(el) ? el : null;
    }
    const all = N.query(l[H], '*', false);
    return all.find((e) => labelable(e)) || null;
  };
  // labelsOf are the labels of a labelable element, in tree order.
  const labelsOf = (el) =>
    childList(el, 'labels', () =>
      makeList(NodeList, () => {
        if (!labelable(el)) return [];
        let root = el;
        while (root.parentNode) root = root.parentNode;
        return inclusive(root, 'label').filter((l) => l.namespaceURI === XHTML && labelControl(l) === el);
      }, null, null, null));
  class HTMLLabelElement extends HTMLElement {
    get control() {
      return labelControl(this);
    }
    get form() {
      const c = labelControl(this);
      return c && (isHTML(c, 'button', 'input', 'output', 'select', 'textarea', 'object', 'fieldset') || isFACE(c)) ? formOf(c) : null;
    }
  }
  reflect(HTMLLabelElement, ['htmlFor']);

  // ---- cloning ----

  // formCloned copies the states of the controls of src to copy, its
  // clone, as their cloning steps say.
  const formCloned = (src, copy, deep) => {
    const pairs = [[src, copy]];
    if (deep && src.nodeType === 1 || src.nodeType === 11 || src.nodeType === 9) {
      const a = N.query(src[H], 'input,textarea', false), b = N.query(copy[H], 'input,textarea', false);
      for (let i = 0; i < a.length && i < b.length; i++) pairs.push([a[i], b[i]]);
    }
    for (const [x, y] of pairs) {
      if (x.nodeType !== 1 || !isHTML(x, 'input', 'textarea')) continue;
      if (N.valueDirty(x[H])) N.setValue(y[H], N.value(x[H]));
      if (isHTML(x, 'input')) {
        if (N.checkedDirty(x[H])) N.setChecked(y[H], N.checked(x[H]));
        else if (N.checked(x[H]) !== N.checked(y[H])) N.setCheckedness(y[H], N.checked(x[H]));
        if (indeterminate.dirty(x)) indeterminate.set(y, indeterminate.get(x));
        if (files.has(x)) files.set(y, fileList(filesOf(x)));
      }
    }
  };

  // ---- the other elements of forms, after their classes are made ----

  const outputDefault = new WeakMap(); // the default value of an output in the value mode
  const FK = Symbol('htmlFor');
  const formsLater = () => {
    const F = g.HTMLFieldSetElement;
    def(F.prototype, 'elements', function () {
      return childList(this, 'controls', () => controlsCollection(() => N.query(this[H], listedElements, false).filter((e) => e.namespaceURI === XHTML)));
    });
    def(F.prototype, 'type', () => 'fieldset');
    reflect(F, ['name']);
    reflect(F, ['disabled'], 'bool');
    mixin(F, validation);
    def(F.prototype, 'form', function () {
      return formOf(this);
    });

    const O = g.HTMLOutputElement;
    def(O.prototype, 'value', function () {
      return this.textContent;
    }, function (v) {
      if (!outputDefault.has(this)) outputDefault.set(this, this.textContent);
      this.textContent = v;
    });
    def(O.prototype, 'defaultValue', function () {
      return outputDefault.has(this) ? outputDefault.get(this) : this.textContent;
    }, function (v) {
      if (outputDefault.has(this)) outputDefault.set(this, String(v));
      else this.textContent = v;
    });
    def(O.prototype, 'type', () => 'output');
    reflect(O, ['name']);
    mixin(O, validation);
    def(O.prototype, 'form', function () {
      return formOf(this);
    });
    def(O.prototype, 'labels', function () {
      return labelsOf(this);
    });
    def(O.prototype, 'htmlFor', function () {
      return cache(this, FK, (el) => new DOMTokenList(el, 'for'));
    }, function (v) {
      this.setAttributeNS(null, 'for', v);
    });

    const ob = g.HTMLObjectElement;
    mixin(ob, validation);
    def(ob.prototype, 'form', function () {
      return formOf(this);
    });

    const L = g.HTMLLegendElement;
    def(L.prototype, 'form', function () {
      const p = this.parentNode;
      return p && isHTML(p, 'fieldset') ? formOf(p) : null;
    });
    reflect(L, ['align']);

    const D = g.HTMLDataListElement;
    def(D.prototype, 'options', function () {
      return childList(this, 'options', () => htmlCollection(() => N.query(this[H], 'option', false).filter((e) => e.namespaceURI === XHTML)));
    });

    // meter and progress, with their values as their attributes limit them.
    const M = g.HTMLMeterElement;
    const num = (el, k, d) => {
      const v = N.getAttrNS(el[H], '', k);
      const n = v === null ? null : parseFloatValue(v);
      return n === null ? d : n;
    };
    const meter = (el) => {
      const min = num(el, 'min', 0);
      let max = num(el, 'max', 1);
      if (max < min) max = min;
      let value = num(el, 'value', 0);
      value = Math.min(Math.max(value, min), max);
      let low = num(el, 'low', min);
      low = Math.min(Math.max(low, min), max);
      let high = num(el, 'high', max);
      high = Math.min(Math.max(high, low), max);
      let optimum = num(el, 'optimum', min + (max - min) / 2);
      optimum = Math.min(Math.max(optimum, min), max);
      return { min, max, value, low, high, optimum };
    };
    const setNum = function (k) {
      return function (v) {
        v = Number(v);
        if (!isFinite(v)) throw new TypeError('the value is not a finite number');
        this.setAttributeNS(null, k, String(v));
      };
    };
    for (const k of ['value', 'min', 'max', 'low', 'high', 'optimum']) {
      def(M.prototype, k, function () {
        return meter(this)[k];
      }, setNum(k));
    }
    def(M.prototype, 'labels', function () {
      return labelsOf(this);
    });
    const P = g.HTMLProgressElement;
    const progMax = (el) => {
      const m = num(el, 'max', 1);
      return m > 0 ? m : 1;
    };
    def(P.prototype, 'max', function () {
      return progMax(this);
    }, function (v) {
      v = Number(v);
      if (!isFinite(v)) throw new TypeError('the value is not a finite number');
      if (v > 0) this.setAttributeNS(null, 'max', String(v));
    });
    def(P.prototype, 'value', function () {
      if (N.getAttrNS(this[H], '', 'value') === null) return 0;
      const v = num(this, 'value', 0);
      return v < 0 ? 0 : Math.min(v, progMax(this));
    }, setNum('value'));
    def(P.prototype, 'position', function () {
      if (N.getAttrNS(this[H], '', 'value') === null) return -1;
      return this.value / progMax(this);
    });
    def(P.prototype, 'labels', function () {
      return labelsOf(this);
    });
  };
