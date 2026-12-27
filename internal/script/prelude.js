// The DOM and the rest of what pages expect of a browser, made of the
// functions of Go in __n. It runs once in each page, before its scripts.
(function (g) {
  'use strict';
  const N = g.__n;
  delete g.__n;
  const H = Symbol('node'); // a wrapper's node in Go
  const XHTML = 'http://www.w3.org/1999/xhtml';
  const LS = Symbol('listeners');
  const def = (o, name, get, set) => Object.defineProperty(o, name, { get, set, configurable: true, enumerable: true });
  const hidden = (o, name, value) => Object.defineProperty(o, name, { value, configurable: true, writable: true, enumerable: false });
  const h = (x) => {
    if (x === null || x === undefined || x[H] === undefined) throw new TypeError('not a Node');
    return x[H];
  };
  const list = (a) => {
    hidden(a, 'item', (i) => (i >= 0 && i < a.length ? a[i] : null));
    return a;
  };

  // ---- realms ----

  // The page's window and the window of each document of a frame are
  // realms: each has its own interface objects and prototypes, so that
  // frames[0].Node is not Node and a node made in a frame is no instance
  // of the page's Node. A frame's realm is made of the page's as it is
  // wanted: an interface is copied when the frame first uses it, with its
  // functions wrapped in ones that run the page's with curRealm set to the
  // frame's realm, so that their exceptions and the objects they make are
  // the frame's. The objects of the JavaScript runtime itself, Object,
  // Array, Function and the errors, are shared. A node is of the realm of
  // its document when it is made, also after it is adopted, see __make.
  const nativeNames = new Set(Reflect.ownKeys(g)); // the runtime's globals
  // builtinNames are the names of the page's global object before its
  // scripts run, see __builtinsDone.
  let builtinNames = null;
  let curRealm = null; // the realm whose function runs, null for the page's
  let realmsOn = false; // a realm other than the page's was made
  // A copied prototype or interface object has its realm and the page's
  // object as RLM and PAGEOBJ.
  const RLM = Symbol('realm');
  const PAGEOBJ = Symbol('page object');
  let mainProtos = null; // the page's prototypes that realms copy
  let ifaces = null; // the page's interface objects
  const mainOf = (x) => (x !== null && (typeof x === 'object' || typeof x === 'function') && Object.prototype.hasOwnProperty.call(x, PAGEOBJ) ? x[PAGEOBJ] : x);
  // objRealm is the realm of an object by its prototypes, null for the
  // page's.
  const objRealm = (o) => (realmsOn && o !== null && (typeof o === 'object' || typeof o === 'function') ? o[RLM] || null : null);
  // isA is instanceof of the page's interface C, for objects of any realm.
  const isA = (x, C) => {
    if (x === null || (typeof x !== 'object' && typeof x !== 'function')) return false;
    if (x instanceof C) return true;
    if (!realmsOn) return false;
    const P = C.prototype;
    for (let p = Object.getPrototypeOf(x); p !== null; p = Object.getPrototypeOf(p)) if (mainOf(p) === P) return true;
    return false;
  };
  // curDoc is the document of the realm whose function runs.
  const curDoc = () => (curRealm !== null && curRealm.doc) || document;
  const realmInit = () => {
    if (mainProtos !== null) return;
    realmsOn = true;
    mainProtos = new Set();
    ifaces = new Set();
    const natives = new Set([Object.prototype, Function.prototype]);
    for (const k of nativeNames) {
      const d = Object.getOwnPropertyDescriptor(g, k);
      if (d && typeof d.value === 'function' && d.value.prototype) natives.add(d.value.prototype);
    }
    const chain = (p) => {
      for (; p !== null && typeof p === 'object' && !natives.has(p) && !mainProtos.has(p); p = Object.getPrototypeOf(p)) mainProtos.add(p);
    };
    for (const k of builtinNames || Reflect.ownKeys(g)) {
      if (typeof k !== 'string' || nativeNames.has(k) || !/^[A-Z]/.test(k)) continue;
      const d = Object.getOwnPropertyDescriptor(g, k);
      const C = d && d.value;
      if (typeof C !== 'function' || C.prototype === null || typeof C.prototype !== 'object') continue;
      ifaces.add(C);
      chain(C.prototype);
    }
  };
  // newRealm makes a realm; its window and document are set by the frame.
  const newRealm = () => {
    realmInit();
    return { map: new Map(), globals: new Map(), doc: null, el: null, w: null, active: () => true };
  };
  // inRealmOf gives a new object the realm of o.
  const inRealmOf = (o, x) => {
    if (!realmsOn || x === null || typeof x !== 'object') return x;
    const R = objRealm(o);
    if (objRealm(x) === R) return x;
    const p = mainOf(Object.getPrototypeOf(x));
    if (mainProtos.has(p)) Reflect.setPrototypeOf(x, R === null ? p : realmProto(R, p));
    if (R !== null && x[H] !== undefined && N.type(x[H]) === 9) N.realmDoc(x[H]);
    return x;
  };
  const fixError = (R, e) => {
    if (e !== null && typeof e === 'object' && Object.getPrototypeOf(e) === DOMException.prototype) Reflect.setPrototypeOf(e, realmProto(R, DOMException.prototype));
    return e;
  };
  // An object other than a node that a function of a realm makes is of
  // that realm.
  const fixResult = (R, r) => {
    if (r !== null && typeof r === 'object') {
      const p = Object.getPrototypeOf(r);
      if (mainProtos.has(p) && r[H] === undefined && !Node.prototype.isPrototypeOf(p)) Reflect.setPrototypeOf(r, realmProto(R, p));
    }
    return r;
  };
  // replaced has the functions of the page that were replaced since a
  // realm copied them, by their replacements, see wrapDOM.
  const replaced = new Map();
  const inRealm = (R, f, self, args) => {
    const prev = curRealm;
    curRealm = R;
    if (replaced.size > 0) f = replaced.get(f) || f;
    try {
      return fixResult(R, f.apply(self, args));
    } catch (e) {
      throw fixError(R, e);
    } finally {
      curRealm = prev;
    }
  };
  // realmFn is the function of realm R that runs f.
  const realmFn = (R, f) => {
    let x = R.map.get(f);
    if (x) return x;
    x = function (...args) {
      return inRealm(R, f, this, args);
    };
    R.map.set(f, x);
    return x;
  };
  const isMainClass = (v) => ifaces.has(v) || (v.prototype !== null && typeof v.prototype === 'object' && mainProtos.has(v.prototype) && hasOwn(v.prototype, 'constructor') && v.prototype.constructor === v);
  const realmValue = (R, v) => (typeof v !== 'function' ? v : R.map.get(v) || (isMainClass(v) ? realmClass(R, v) : realmFn(R, v)));
  // copyProps gives dst the properties of src in realm R.
  const copyProps = (R, src, dst, isClass) => {
    const ds = Object.getOwnPropertyDescriptors(src);
    if (isClass) {
      delete ds.prototype;
      delete ds.name;
      delete ds.length;
    }
    for (const k of Reflect.ownKeys(ds)) {
      const d = ds[k];
      if ('value' in d) {
        if (typeof d.value === 'function') d.value = realmValue(R, d.value);
      } else {
        if (d.get) d.get = realmFn(R, d.get);
        if (d.set) d.set = realmFn(R, d.set);
      }
    }
    Object.defineProperties(dst, ds);
  };
  const mark = (R, x, main) => {
    Object.defineProperty(x, RLM, { value: R });
    Object.defineProperty(x, PAGEOBJ, { value: main });
  };
  const copyProto = (R, P) => {
    const parent = Object.getPrototypeOf(P);
    const P2 = Object.create(mainProtos.has(parent) ? realmProto(R, parent) : parent);
    R.map.set(P, P2);
    mark(R, P2, P);
    copyProps(R, P, P2, false);
    return P2;
  };
  // realmProto is realm R's copy of the page's prototype P.
  const realmProto = (R, P) => {
    const P2 = R.map.get(P);
    if (P2) return P2;
    const C = hasOwn(P, 'constructor') ? P.constructor : null;
    if (typeof C === 'function' && C.prototype === P) {
      realmClass(R, C);
      return R.map.get(P);
    }
    return copyProto(R, P);
  };
  // realmClass is realm R's copy of the page's interface object C.
  const realmClass = (R, C) => {
    let C2 = R.map.get(C);
    if (C2) return C2;
    C2 = function (...args) {
      if (new.target === undefined) return inRealm(R, C, this, args);
      const prev = curRealm;
      curRealm = R;
      try {
        const r = Reflect.construct(C, args, new.target);
        if (r !== null && typeof r === 'object') {
          // A node that a constructor of the page makes is of the realm's
          // document.
          if (r[H] !== undefined && R.doc && N.type(r[H]) !== 9 && r.parentNode === null && N.owner(r[H]) === document) ceAdoptInto(r, R.doc);
          const p = Object.getPrototypeOf(r);
          if (mainProtos.has(p)) Reflect.setPrototypeOf(r, realmProto(R, p));
          if (r[H] !== undefined && N.type(r[H]) === 9) N.realmDoc(r[H]);
        }
        return r;
      } catch (e) {
        throw fixError(R, e);
      } finally {
        curRealm = prev;
      }
    };
    R.map.set(C, C2);
    mark(R, C2, C);
    Object.defineProperty(C2, 'name', { value: C.name, configurable: true });
    Object.defineProperty(C2, 'length', { value: C.length, configurable: true });
    const parent = Object.getPrototypeOf(C);
    Object.setPrototypeOf(C2, typeof parent === 'function' && parent.prototype && mainProtos.has(parent.prototype) ? realmClass(R, parent) : parent);
    copyProps(R, C, C2, true);
    const P = C.prototype;
    if (P !== null && typeof P === 'object') {
      const P2 = hasOwn(P, 'constructor') && P.constructor === C ? copyProto(R, P) : mainProtos.has(P) ? realmProto(R, P) : P;
      Object.defineProperty(C2, 'prototype', { value: P2, writable: false });
    }
    return C2;
  };
  // realmWindow makes the window of the realm of a frame's document, see
  // the other documents.
  let realmWindow = () => null;

  // ---- collections: HTMLCollection and NodeList ----

  // They are the legacy platform objects of Web IDL: proxies with the
  // indices of their list, and HTMLCollection also with the ids and names
  // of its elements, as properties. A live one finds its nodes again when
  // a tree changed since it last did (Go counts the changes).
  const isIndex = (k) => typeof k === 'string' && String(k >>> 0) === k && k !== '4294967295';
  const hasOwn = (o, k) => Object.prototype.hasOwnProperty.call(o, k);
  const listStates = new WeakMap(); // of each proxy, and of its target
  const listState = (o) => {
    const s = o !== null && (typeof o === 'object' || typeof o === 'function') ? listStates.get(o) : undefined;
    if (!s) throw new TypeError('Illegal invocation');
    return s;
  };
  const itemsOf = (s) => {
    if (s.fixed) return s.fixed;
    const v = N.version();
    if (s.cache === null || s.version !== v) {
      s.cache = s.get();
      s.version = v;
    }
    return s.cache;
  };
  // visibleNamed is the element of a named property that is not hidden by
  // a property of the object or of its prototypes.
  const visibleNamed = (t, s, k) => {
    if (!s.named || typeof k !== 'string' || k === '' || hasOwn(t, k) || k in Object.getPrototypeOf(t)) return undefined;
    const e = s.named(k);
    return e === null ? undefined : e;
  };
  const listHandler = {
    get(t, k, r) {
      const s = listStates.get(t);
      if (isIndex(k)) {
        const a = itemsOf(s);
        if (+k < a.length) return a[+k];
      } else {
        const e = visibleNamed(t, s, k);
        if (e !== undefined) return e;
      }
      return Reflect.get(t, k, r);
    },
    has(t, k) {
      const s = listStates.get(t);
      if (isIndex(k)) {
        if (+k < itemsOf(s).length) return true;
      } else if (visibleNamed(t, s, k) !== undefined) return true;
      return Reflect.has(t, k);
    },
    getOwnPropertyDescriptor(t, k) {
      const s = listStates.get(t);
      if (isIndex(k)) {
        const a = itemsOf(s);
        return +k < a.length ? { value: a[+k], writable: false, enumerable: true, configurable: true } : undefined;
      }
      const e = visibleNamed(t, s, k);
      if (e !== undefined) return { value: e, writable: false, enumerable: false, configurable: true };
      return Reflect.getOwnPropertyDescriptor(t, k);
    },
    defineProperty(t, k, d) {
      const s = listStates.get(t);
      if (isIndex(k)) return false;
      if (s.named && typeof k === 'string' && k !== '' && !hasOwn(t, k) && s.named(k) !== null) return false;
      return Reflect.defineProperty(t, k, d);
    },
    set(t, k, v, r) {
      const s = listStates.get(t);
      if (isIndex(k) && s.setIndex) {
        s.setIndex(+k, v); // the indexed setter of HTMLOptionsCollection
        return true;
      }
      if (isIndex(k) && +k < itemsOf(s).length) return false;
      return Reflect.set(t, k, v, r);
    },
    deleteProperty(t, k) {
      const s = listStates.get(t);
      if (isIndex(k)) return !(+k < itemsOf(s).length);
      if (visibleNamed(t, s, k) !== undefined) return false;
      return Reflect.deleteProperty(t, k);
    },
    ownKeys(t) {
      const s = listStates.get(t);
      const keys = [];
      const n = itemsOf(s).length;
      for (let i = 0; i < n; i++) keys.push(String(i));
      if (s.names) for (const k of s.names()) if (visibleNamed(t, s, k) !== undefined) keys.push(k);
      return keys.concat(Reflect.ownKeys(t));
    },
    preventExtensions() {
      return false;
    },
  };
  // makeList makes a list of class C: of the nodes that get returns, or of
  // fixed ones.
  const makeList = (C, get, fixed, named, names) => {
    const t = Object.create(C.prototype);
    const s = { get, fixed, cache: null, version: -1, named, names };
    const p = new Proxy(t, listHandler);
    listStates.set(t, s);
    listStates.set(p, s);
    return p;
  };
  // The names of an HTMLCollection: the ids of its elements, and the names
  // of those in the HTML namespace.
  const collectionNamed = (s) => (k) => {
    for (const e of itemsOf(s)) {
      if (N.getAttr(e[H], 'id') === k) return e;
      if (N.ns(e[H]) === XHTML && N.getAttr(e[H], 'name') === k) return e;
    }
    return null;
  };
  const collectionNames = (s) => () => {
    const out = [];
    for (const e of itemsOf(s)) {
      const id = N.getAttr(e[H], 'id');
      if (id && !out.includes(id)) out.push(id);
      const name = N.ns(e[H]) === XHTML ? N.getAttr(e[H], 'name') : null;
      if (name && !out.includes(name)) out.push(name);
    }
    return out;
  };
  class HTMLCollection {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get length() {
      return itemsOf(listState(this)).length;
    }
    item(i) {
      const a = itemsOf(listState(this));
      i = Number(i) >>> 0;
      return i < a.length ? a[i] : null;
    }
    namedItem(name) {
      const s = listState(this);
      name = String(name);
      return name === '' ? null : s.named(name);
    }
  }
  HTMLCollection.prototype[Symbol.iterator] = Array.prototype.values;
  Object.defineProperty(HTMLCollection.prototype, Symbol.toStringTag, { value: 'HTMLCollection', configurable: true });
  class NodeList {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get length() {
      return itemsOf(listState(this)).length;
    }
    item(i) {
      const a = itemsOf(listState(this));
      i = Number(i) >>> 0;
      return i < a.length ? a[i] : null;
    }
  }
  for (const k of ['forEach', 'entries', 'keys', 'values']) hidden(NodeList.prototype, k, Array.prototype[k]);
  hidden(NodeList.prototype, Symbol.iterator, Array.prototype.values);
  Object.defineProperty(NodeList.prototype, Symbol.toStringTag, { value: 'NodeList', configurable: true });
  // htmlCollection makes a live HTMLCollection, of class C, of the elements
  // that get returns.
  const htmlCollection = (get, C = HTMLCollection) => {
    const s = {};
    const p = makeList(C, get, null, (k) => s.named(k), () => s.names());
    const st = listStates.get(p);
    s.named = collectionNamed(st);
    s.names = collectionNames(st);
    return p;
  };
  // nodeList makes a live NodeList of the nodes that get returns;
  // staticList one of the nodes of an array.
  const nodeList = (get) => makeList(NodeList, get, null, null, null);
  // A static list has its nodes as properties of its own, which is faster
  // than a proxy.
  const staticList = (a) => {
    const t = Object.create(NodeList.prototype);
    listStates.set(t, { get: null, fixed: a, cache: null, version: -1, named: null, names: null });
    for (let i = 0; i < a.length; i++) Object.defineProperty(t, i, { value: a[i], enumerable: true });
    return t;
  };
  // The live lists that a node gives each time.
  const childLists = new WeakMap();
  const childList = (n, kind, make) => {
    let c = childLists.get(n);
    if (!c) childLists.set(n, (c = {}));
    return c[kind] || (c[kind] = make());
  };
  Object.assign(g, { HTMLCollection, NodeList });

  // ---- end of collections ----
  // report reports an exception that no script caught: it is logged, and
  // fired at the window as an error event, unless one is fired already.
  let reporting = false;
  // report reports an uncaught exception to the window of the script,
  // win, the page's by default.
  const report = (e, win, at) => {
    try {
      N.log('error', (e && e.stack) || String(e));
    } catch (_) {}
    if (reporting) return;
    reporting = true;
    try {
      let message;
      try {
        message = 'Uncaught ' + String(e);
      } catch (_) {
        message = 'Uncaught exception';
      }
      const ev = new ErrorEvent('error', Object.assign({ cancelable: true, message, error: e }, at || {}));
      ev._trusted = true;
      dispatch(win || g, ev);
    } catch (_) {
    } finally {
      reporting = false;
    }
  };
  hidden(g, '__report', report);
  // The functions that the Function of a frame's realm makes are of that
  // realm, see realmWindow; an exception of such a callback is fired at
  // the window of its realm.
  const fnRealms = new WeakMap();
  const reportFor = (fn, e, win) => {
    const R = realmsOn && (typeof fn === 'function' || (fn !== null && typeof fn === 'object')) ? fnRealms.get(fn) : undefined;
    if (R === undefined) return report(e, win);
    if (R.active()) report(e, R.w);
  };
  // realmCallback is a callback that reports its exception so.
  const realmCallback = (fn) => {
    if (!realmsOn || typeof fn !== 'function') return fn;
    const R = fnRealms.get(fn);
    if (R === undefined) return fn;
    return function (...args) {
      try {
        return fn.apply(this, args);
      } catch (e) {
        reportFor(fn, e);
      }
    };
  };

  // inDOM counts the calls of DOM methods that run, below those that
  // scripts call, see ceReactions; htmlConstruct is the HTML element
  // constructor. Both are of the custom elements below.
  let inDOM = 0;
  let htmlConstruct;
  // ceCreate and ceCloned make the custom elements of createElement and
  // cloneNode, ceNewRegistry the registry of a frame's window; the frames
  // set ceFrameRegistry and ceAdoptInto, see the other documents.
  let ceCreate, ceCloned, ceNewRegistry, ceFormReset;
  // faceEntries adds the entries of a form-associated custom element to
  // form data, and tells whether el is one.
  let faceEntries = () => false;
  let ceFrameRegistry = () => null;
  let ceAdoptInto = (el) => el;

  // ---- DOMException ----

  // The legacy codes of the names of DOMException, and their constants.
  const exceptionCodes = {
    IndexSizeError: 1, HierarchyRequestError: 3, WrongDocumentError: 4, InvalidCharacterError: 5, NoModificationAllowedError: 7,
    NotFoundError: 8, NotSupportedError: 9, InUseAttributeError: 10, InvalidStateError: 11, SyntaxError: 12, InvalidModificationError: 13,
    NamespaceError: 14, InvalidAccessError: 15, TypeMismatchError: 17, SecurityError: 18, NetworkError: 19, AbortError: 20,
    URLMismatchError: 21, QuotaExceededError: 22, TimeoutError: 23, InvalidNodeTypeError: 24, DataCloneError: 25,
  };
  const exceptionConstants = {
    INDEX_SIZE_ERR: 1, DOMSTRING_SIZE_ERR: 2, HIERARCHY_REQUEST_ERR: 3, WRONG_DOCUMENT_ERR: 4, INVALID_CHARACTER_ERR: 5,
    NO_DATA_ALLOWED_ERR: 6, NO_MODIFICATION_ALLOWED_ERR: 7, NOT_FOUND_ERR: 8, NOT_SUPPORTED_ERR: 9, INUSE_ATTRIBUTE_ERR: 10,
    INVALID_STATE_ERR: 11, SYNTAX_ERR: 12, INVALID_MODIFICATION_ERR: 13, NAMESPACE_ERR: 14, INVALID_ACCESS_ERR: 15,
    VALIDATION_ERR: 16, TYPE_MISMATCH_ERR: 17, SECURITY_ERR: 18, NETWORK_ERR: 19, ABORT_ERR: 20, URL_MISMATCH_ERR: 21,
    QUOTA_EXCEEDED_ERR: 22, TIMEOUT_ERR: 23, INVALID_NODE_TYPE_ERR: 24, DATA_CLONE_ERR: 25,
  };
  class DOMException extends Error {
    constructor(message, name) {
      super(message === undefined ? '' : String(message));
      hidden(this, 'name', name === undefined ? 'Error' : String(name));
    }
    get code() {
      return exceptionCodes[this.name] || 0;
    }
  }
  for (const k in exceptionConstants) {
    const c = { value: exceptionConstants[k], enumerable: true };
    Object.defineProperty(DOMException, k, c);
    Object.defineProperty(DOMException.prototype, k, c);
  }
  g.DOMException = DOMException;

  // ---- end of DOMException ----

  // ---- events ----

  // The flags of an event are hidden fields: _stop and _stopNow for
  // stopping propagation, _init when it is initialized, _dispatching while
  // it is dispatched, _passive in a passive listener and _trusted.
  const isTrusted = function () {
    return !!this._trusted;
  };
  class Event {
    constructor(type, init) {
      if (arguments.length === 0) throw new TypeError('Event needs a type');
      if (init !== undefined && init !== null && typeof init !== 'object' && typeof init !== 'function') throw new TypeError('the event init is not an object');
      init = init || {};
      this.type = String(type);
      this.bubbles = !!init.bubbles;
      this.cancelable = !!init.cancelable;
      this.composed = !!init.composed;
      this.defaultPrevented = false;
      this.target = null;
      this.currentTarget = null;
      this.eventPhase = 0;
      Object.defineProperty(this, 'isTrusted', { get: isTrusted, enumerable: true });
      this.timeStamp = N.now();
      hidden(this, '_stop', false);
      hidden(this, '_stopNow', false);
      hidden(this, '_path', []);
      hidden(this, '_init', true);
      hidden(this, '_dispatching', false);
      hidden(this, '_passive', false);
      hidden(this, '_trusted', false);
    }
    preventDefault() {
      if (this.cancelable && !this._passive) this.defaultPrevented = true;
    }
    get returnValue() {
      return !this.defaultPrevented;
    }
    set returnValue(v) {
      if (!v) this.preventDefault();
    }
    stopPropagation() {
      this._stop = true;
    }
    get cancelBubble() {
      return this._stop;
    }
    set cancelBubble(v) {
      if (v) this._stop = true;
    }
    stopImmediatePropagation() {
      this._stop = this._stopNow = true;
    }
    composedPath() {
      if (!this._dispatching) return [];
      const t = this.currentTarget;
      return this._path.filter((x) => x[H] === undefined || t === null || t[H] === undefined || unclosed(x, t));
    }
    get srcElement() {
      return this.target;
    }
    initEvent(type, bubbles, cancelable) {
      if (arguments.length === 0) throw new TypeError('initEvent needs a type');
      if (this._dispatching) return;
      this._init = true;
      this._stop = this._stopNow = false;
      this.defaultPrevented = false;
      this._trusted = false;
      this.target = null;
      this.type = String(type);
      this.bubbles = !!bubbles;
      this.cancelable = !!cancelable;
    }
  }
  for (const [k, v] of [['NONE', 0], ['CAPTURING_PHASE', 1], ['AT_TARGET', 2], ['BUBBLING_PHASE', 3]]) {
    Object.defineProperty(Event, k, { value: v, enumerable: true });
    Object.defineProperty(Event.prototype, k, { value: v, enumerable: true });
  }
  const copy = (ev, init, keys) => {
    init = init || {};
    for (const k in keys) ev[k] = init[k] !== undefined ? init[k] : keys[k];
    return ev;
  };
  // The UI events keep their attributes in a hidden slot, which the
  // getters of their prototypes read, as the attributes of WebIDL.
  const UIS = Symbol('uievent');
  const uiSlot = (e, k) => {
    const s = e !== null && e !== undefined && typeof e === 'object' ? e[UIS] : undefined;
    if (!s || (k !== undefined && !(k in s))) throw new TypeError('Illegal invocation');
    return s;
  };
  const uiAttrs = (C, names) => {
    for (const k of names) {
      Object.defineProperty(C.prototype, k, {
        get: Object.getOwnPropertyDescriptor(
          {
            get [k]() {
              return uiSlot(this, k)[k];
            },
          },
          k,
        ).get,
        configurable: true,
        enumerable: true,
      });
    }
  };
  const uiDict = (init) => {
    if (init !== undefined && init !== null && typeof init !== 'object' && typeof init !== 'function') throw new TypeError('the event init is not an object');
    return init || {};
  };
  const or = (v, d) => (v === undefined ? d : v);
  const toLong = (v) => Number(v) | 0;
  const toULong = (v) => Number(v) >>> 0;
  const toShort = (v) => (Number(v) << 16) >> 16;
  const toUShort = (v) => Number(v) & 0xffff;
  const toDouble = (v) => {
    const n = Number(v);
    if (!isFinite(n)) throw new TypeError('the value is not a finite number');
    return n;
  };
  const toView = (v) => {
    if (v === undefined || v === null) return null;
    if (typeof v !== 'object' || v.window !== v) throw new TypeError('the view is not a window');
    return v;
  };
  const toTarget = (v) => {
    if (v === undefined || v === null) return null;
    if (typeof v !== 'object' && typeof v !== 'function') throw new TypeError('the related target is not an EventTarget');
    return v;
  };
  const needType = (args, what) => {
    if (args.length === 0) throw new TypeError(what + ' needs a type');
  };
  class UIEvent extends Event {
    constructor(type, init) {
      needType(arguments, 'UIEvent');
      super(type, init);
      init = uiDict(init);
      hidden(this, UIS, { view: toView(init.view), detail: toLong(or(init.detail, 0)), which: toULong(or(init.which, 0)) });
    }
    get pseudoTarget() {
      uiSlot(this);
      return null;
    }
    initUIEvent(type, bubbles, cancelable, view, detail) {
      needType(arguments, 'initUIEvent');
      const s = uiSlot(this);
      if (this._dispatching) return;
      this.initEvent(type, bubbles, cancelable);
      s.view = toView(view);
      s.detail = toLong(or(detail, 0));
    }
  }
  uiAttrs(UIEvent, ['view', 'detail']);
  Object.defineProperty(UIEvent.prototype, 'which', {
    get: Object.getOwnPropertyDescriptor(
      {
        get which() {
          const s = uiSlot(this);
          if (s.which) return s.which;
          if ('button' in s) return s.button + 1;
          if ('keyCode' in s) return s.keyCode || s.charCode;
          return 0;
        },
      },
      'which',
    ).get,
    configurable: true,
    enumerable: true,
  });
  // The modifiers of EventModifierInit, by the keys of getModifierState.
  const modifierKeys = {
    Control: 'ctrlKey', Shift: 'shiftKey', Alt: 'altKey', Meta: 'metaKey', AltGraph: 'modifierAltGraph', CapsLock: 'modifierCapsLock', Fn: 'modifierFn',
    FnLock: 'modifierFnLock', Hyper: 'modifierHyper', NumLock: 'modifierNumLock', ScrollLock: 'modifierScrollLock', Super: 'modifierSuper',
    Symbol: 'modifierSymbol', SymbolLock: 'modifierSymbolLock',
  };
  const modifiers = (s, init) => {
    for (const k in modifierKeys) s[modifierKeys[k]] = !!init[modifierKeys[k]];
    return s;
  };
  const getModifierState = function (k) {
    if (arguments.length === 0) throw new TypeError('getModifierState needs a key');
    const s = uiSlot(this, 'ctrlKey');
    const m = modifierKeys[String(k)];
    return m ? s[m] : false;
  };
  const modifierAttrs = ['ctrlKey', 'shiftKey', 'altKey', 'metaKey'];
  class MouseEvent extends UIEvent {
    constructor(type, init) {
      needType(arguments, 'MouseEvent');
      super(type, init);
      init = uiDict(init);
      const s = this[UIS];
      Object.assign(s, {
        screenX: toDouble(or(init.screenX, 0)), screenY: toDouble(or(init.screenY, 0)), clientX: toDouble(or(init.clientX, 0)), clientY: toDouble(or(init.clientY, 0)),
        button: toShort(or(init.button, 0)), buttons: toUShort(or(init.buttons, 0)), relatedTarget: toTarget(init.relatedTarget),
        movementX: toDouble(or(init.movementX, 0)), movementY: toDouble(or(init.movementY, 0)),
      });
      modifiers(s, init);
    }
    get pageX() {
      return uiSlot(this, 'clientX').clientX + g.scrollX;
    }
    get pageY() {
      return uiSlot(this, 'clientY').clientY + g.scrollY;
    }
    get x() {
      return uiSlot(this, 'clientX').clientX;
    }
    get y() {
      return uiSlot(this, 'clientY').clientY;
    }
    get offsetX() {
      return uiSlot(this, 'clientX').clientX;
    }
    get offsetY() {
      return uiSlot(this, 'clientY').clientY;
    }
    get layerX() {
      return this.pageX;
    }
    get layerY() {
      return this.pageY;
    }
    initMouseEvent(type, bubbles, cancelable, view, detail, screenX, screenY, clientX, clientY, ctrlKey, altKey, shiftKey, metaKey, button, relatedTarget) {
      needType(arguments, 'initMouseEvent');
      const s = uiSlot(this, 'clientX');
      if (this._dispatching) return;
      this.initUIEvent(type, bubbles, cancelable, view, detail);
      Object.assign(s, {
        screenX: toLong(or(screenX, 0)), screenY: toLong(or(screenY, 0)), clientX: toLong(or(clientX, 0)), clientY: toLong(or(clientY, 0)),
        ctrlKey: !!ctrlKey, altKey: !!altKey, shiftKey: !!shiftKey, metaKey: !!metaKey, button: toShort(or(button, 0)), relatedTarget: toTarget(relatedTarget),
      });
    }
  }
  MouseEvent.prototype.getModifierState = getModifierState;
  uiAttrs(MouseEvent, ['screenX', 'screenY', 'clientX', 'clientY', ...modifierAttrs, 'button', 'buttons', 'relatedTarget', 'movementX', 'movementY']);
  class PointerEvent extends MouseEvent {
    constructor(type, init) {
      needType(arguments, 'PointerEvent');
      super(type, init);
      copy(this, init, { pointerId: 0, pointerType: '', isPrimary: false, width: 1, height: 1, pressure: 0, tangentialPressure: 0, tiltX: 0, tiltY: 0, twist: 0, altitudeAngle: Math.PI / 2, azimuthAngle: 0 });
    }
    getCoalescedEvents() {
      return [];
    }
    getPredictedEvents() {
      return [];
    }
  }
  class WheelEvent extends MouseEvent {
    constructor(type, init) {
      needType(arguments, 'WheelEvent');
      super(type, init);
      init = uiDict(init);
      Object.assign(this[UIS], { deltaX: toDouble(or(init.deltaX, 0)), deltaY: toDouble(or(init.deltaY, 0)), deltaZ: toDouble(or(init.deltaZ, 0)), deltaMode: toULong(or(init.deltaMode, 0)) });
    }
  }
  uiAttrs(WheelEvent, ['deltaX', 'deltaY', 'deltaZ', 'deltaMode']);
  for (const [k, v] of [['DOM_DELTA_PIXEL', 0], ['DOM_DELTA_LINE', 1], ['DOM_DELTA_PAGE', 2]]) {
    Object.defineProperty(WheelEvent, k, { value: v, enumerable: true });
    Object.defineProperty(WheelEvent.prototype, k, { value: v, enumerable: true });
  }
  class KeyboardEvent extends UIEvent {
    constructor(type, init) {
      needType(arguments, 'KeyboardEvent');
      super(type, init);
      init = uiDict(init);
      const s = this[UIS];
      Object.assign(s, {
        key: String(or(init.key, '')), code: String(or(init.code, '')), location: toULong(or(init.location, 0)), repeat: !!init.repeat, isComposing: !!init.isComposing,
        charCode: toULong(or(init.charCode, 0)), keyCode: toULong(or(init.keyCode, 0)),
      });
      modifiers(s, init);
    }
    initKeyboardEvent(type, bubbles, cancelable, view, key, location, ctrlKey, altKey, shiftKey, metaKey) {
      needType(arguments, 'initKeyboardEvent');
      const s = uiSlot(this, 'key');
      if (this._dispatching) return;
      this.initUIEvent(type, bubbles, cancelable, view, 0);
      Object.assign(s, { key: String(or(key, '')), location: toULong(or(location, 0)), ctrlKey: !!ctrlKey, altKey: !!altKey, shiftKey: !!shiftKey, metaKey: !!metaKey });
    }
  }
  KeyboardEvent.prototype.getModifierState = getModifierState;
  uiAttrs(KeyboardEvent, ['key', 'code', 'location', ...modifierAttrs, 'repeat', 'isComposing', 'charCode', 'keyCode']);
  for (const [k, v] of [['DOM_KEY_LOCATION_STANDARD', 0], ['DOM_KEY_LOCATION_LEFT', 1], ['DOM_KEY_LOCATION_RIGHT', 2], ['DOM_KEY_LOCATION_NUMPAD', 3]]) {
    Object.defineProperty(KeyboardEvent, k, { value: v, enumerable: true });
    Object.defineProperty(KeyboardEvent.prototype, k, { value: v, enumerable: true });
  }
  class FocusEvent extends UIEvent {
    constructor(type, init) {
      needType(arguments, 'FocusEvent');
      super(type, init);
      this[UIS].relatedTarget = toTarget(uiDict(init).relatedTarget);
    }
  }
  uiAttrs(FocusEvent, ['relatedTarget']);
  // TouchEvent, as desktop browsers have it without the legacy touch APIs
  // (ontouchstart and createEvent('TouchEvent')).
  class TouchEvent extends UIEvent {
    constructor(type, init) {
      needType(arguments, 'TouchEvent');
      super(type, init);
      init = uiDict(init);
      const s = this[UIS];
      modifiers(s, init);
      for (const k of ['touches', 'targetTouches', 'changedTouches']) s[k] = Object.freeze(Array.from(init[k] || []));
    }
  }
  TouchEvent.prototype.getModifierState = getModifierState;
  uiAttrs(TouchEvent, ['touches', 'targetTouches', 'changedTouches', ...modifierAttrs]);
  class InputEvent extends UIEvent {
    constructor(type, init) {
      needType(arguments, 'InputEvent');
      super(type, init);
      init = uiDict(init);
      Object.assign(this[UIS], {
        data: init.data === undefined || init.data === null ? null : String(init.data), isComposing: !!init.isComposing, inputType: String(or(init.inputType, '')),
        dataTransfer: init.dataTransfer === undefined ? null : init.dataTransfer,
      });
    }
    getTargetRanges() {
      uiSlot(this, 'inputType');
      return [];
    }
  }
  uiAttrs(InputEvent, ['data', 'isComposing', 'inputType', 'dataTransfer']);
  class CustomEvent extends Event {
    constructor(type, init) {
      super(type, init);
      this.detail = init && init.detail !== undefined ? init.detail : null;
    }
    initCustomEvent(type, bubbles, cancelable, detail) {
      if (arguments.length === 0) throw new TypeError('initCustomEvent needs a type');
      if (this._dispatching) return;
      this.initEvent(type, bubbles, cancelable);
      this.detail = detail === undefined ? null : detail;
    }
  }
  const simpleEvent = (keys) =>
    class extends Event {
      constructor(type, init) {
        super(type, init);
        copy(this, init, keys);
      }
    };
  class SubmitEvent extends Event {
    constructor(type, init) {
      if (arguments.length === 0) throw new TypeError('SubmitEvent needs a type');
      super(type, init);
      const s = init && init.submitter !== undefined ? init.submitter : null;
      if (s !== null && !(s instanceof HTMLElement)) throw new TypeError('submitter is not an HTMLElement');
      this.submitter = s;
    }
  }
  const ErrorEvent = simpleEvent({ message: '', filename: '', lineno: 0, colno: 0, error: null });
  const ProgressEvent = simpleEvent({ lengthComputable: false, loaded: 0, total: 0 });
  const PopStateEvent = simpleEvent({ state: null });
  const HashChangeEvent = simpleEvent({ oldURL: '', newURL: '' });
  const MessageEvent = simpleEvent({ data: null, origin: '', lastEventId: '', source: null, ports: [] });
  const nullableString = (v) => (v === undefined || v === null ? null : String(v));
  class StorageEvent extends Event {
    constructor(type, init) {
      if (arguments.length === 0) throw new TypeError('StorageEvent needs a type');
      super(type, init);
      init = init || {};
      this.key = nullableString(init.key);
      this.oldValue = nullableString(init.oldValue);
      this.newValue = nullableString(init.newValue);
      this.url = init.url === undefined ? '' : String(init.url);
      this.storageArea = storageAreaArg(init.storageArea);
    }
    initStorageEvent(type, bubbles, cancelable, key, oldValue, newValue, url, storageArea) {
      if (arguments.length === 0) throw new TypeError('initStorageEvent needs a type');
      if (this._dispatching) return;
      this.initEvent(type, bubbles, cancelable);
      this.key = nullableString(key);
      this.oldValue = nullableString(oldValue);
      this.newValue = nullableString(newValue);
      this.url = url === undefined ? '' : String(url);
      this.storageArea = storageAreaArg(storageArea);
    }
  }
  Object.defineProperty(StorageEvent.prototype.initStorageEvent, 'length', { value: 1 });
  Object.defineProperty(StorageEvent, 'length', { value: 1 });
  const storageAreaArg = (v) => {
    if (v === undefined || v === null) return null;
    if (!isA(v, g.Storage)) throw new TypeError('the storage area is not a Storage');
    return v;
  };
  const AnimationEvent = simpleEvent({ animationName: '', elapsedTime: 0, pseudoElement: '' });
  const TransitionEvent = simpleEvent({ propertyName: '', elapsedTime: 0, pseudoElement: '' });
  const ToggleEvent = simpleEvent({ oldState: '', newState: '' });
  class CompositionEvent extends UIEvent {
    constructor(type, init) {
      needType(arguments, 'CompositionEvent');
      super(type, init);
      this[UIS].data = String(or(uiDict(init).data, ''));
    }
    initCompositionEvent(type, bubbles, cancelable, view, data) {
      needType(arguments, 'initCompositionEvent');
      const s = uiSlot(this, 'data');
      if (this._dispatching) return;
      this.initUIEvent(type, bubbles, cancelable, view, 0);
      s.data = String(or(data, ''));
    }
  }
  uiAttrs(CompositionEvent, ['data']);
  // TextEvent is made only by createEvent.
  class TextEvent extends UIEvent {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    initTextEvent(type, bubbles, cancelable, view, data) {
      needType(arguments, 'initTextEvent');
      const s = uiSlot(this, 'data');
      if (this._dispatching) return;
      this.initUIEvent(type, bubbles, cancelable, view, 0);
      s.data = String(or(data, 'undefined'));
    }
  }
  uiAttrs(TextEvent, ['data']);
  class DragEvent extends MouseEvent {
    constructor(type, init) {
      needType(arguments, 'DragEvent');
      super(type, init);
      this[UIS].dataTransfer = or(uiDict(init).dataTransfer, null);
    }
  }
  uiAttrs(DragEvent, ['dataTransfer']);
  // interfaceClass makes class C look like an interface of WebIDL: its
  // members are enumerable, its objects say its name, and the window has
  // it as a property that is not.
  const interfaceClass = (C, name) => {
    for (const k of Object.getOwnPropertyNames(C.prototype)) {
      if (k === 'constructor') continue;
      const d = Object.getOwnPropertyDescriptor(C.prototype, k);
      if (!d.enumerable) Object.defineProperty(C.prototype, k, Object.assign(d, { enumerable: true }));
    }
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    hidden(g, name, C);
  };
  // Only the type is needed, as WebIDL counts the arguments.
  for (const C of [UIEvent, MouseEvent, PointerEvent, WheelEvent, KeyboardEvent, FocusEvent, InputEvent, CompositionEvent, DragEvent]) Object.defineProperty(C, 'length', { value: 1 });
  for (const [C, m] of [[UIEvent, 'initUIEvent'], [MouseEvent, 'initMouseEvent'], [KeyboardEvent, 'initKeyboardEvent'], [CompositionEvent, 'initCompositionEvent'], [TextEvent, 'initTextEvent']]) {
    Object.defineProperty(C.prototype[m], 'length', { value: 1 });
  }
  class BeforeUnloadEvent extends Event {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
  }
  const DeviceMotionEvent = simpleEvent({ acceleration: null, accelerationIncludingGravity: null, rotationRate: null, interval: 0 });
  const DeviceOrientationEvent = simpleEvent({ alpha: null, beta: null, gamma: null, absolute: false });
  for (const [C, name] of [[DeviceMotionEvent, 'DeviceMotionEvent'], [DeviceOrientationEvent, 'DeviceOrientationEvent'], [SubmitEvent, 'SubmitEvent'], [ErrorEvent, 'ErrorEvent'],
    [ProgressEvent, 'ProgressEvent'], [PopStateEvent, 'PopStateEvent'], [HashChangeEvent, 'HashChangeEvent'], [MessageEvent, 'MessageEvent'], [StorageEvent, 'StorageEvent'],
    [AnimationEvent, 'AnimationEvent'], [TransitionEvent, 'TransitionEvent']]) Object.defineProperty(C, 'name', { value: name });
  Object.assign(g, { CompositionEvent, TextEvent, DragEvent, BeforeUnloadEvent, DeviceMotionEvent, DeviceOrientationEvent });
  Object.assign(g, { Event, UIEvent, MouseEvent, PointerEvent, WheelEvent, KeyboardEvent, FocusEvent, TouchEvent, InputEvent, CustomEvent, SubmitEvent, ErrorEvent, ProgressEvent, PopStateEvent, HashChangeEvent, MessageEvent, StorageEvent, AnimationEvent, TransitionEvent, ToggleEvent });
  for (const [C, name] of [[UIEvent, 'UIEvent'], [MouseEvent, 'MouseEvent'], [PointerEvent, 'PointerEvent'], [WheelEvent, 'WheelEvent'], [KeyboardEvent, 'KeyboardEvent'],
    [FocusEvent, 'FocusEvent'], [InputEvent, 'InputEvent'], [CompositionEvent, 'CompositionEvent'], [TextEvent, 'TextEvent'], [DragEvent, 'DragEvent'], [StorageEvent, 'StorageEvent']]) interfaceClass(C, name);
  // The objects of the other events say the names of their interfaces.
  for (const C of [Event, CustomEvent, TouchEvent, SubmitEvent, ErrorEvent, ProgressEvent, PopStateEvent, HashChangeEvent, MessageEvent, AnimationEvent,
    TransitionEvent, ToggleEvent, BeforeUnloadEvent, DeviceMotionEvent, DeviceOrientationEvent]) {
    if (!Object.prototype.hasOwnProperty.call(C.prototype, Symbol.toStringTag)) {
      Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    }
  }

  const listenersOf = (t) => {
    if (!Object.prototype.hasOwnProperty.call(t, LS)) hidden(t, LS, {});
    return t[LS];
  };
  // The functions of the window work when called bare, as
  // addEventListener(...).
  const eventTarget = {
    addEventListener(type, fn, opts) {
      if (this === undefined || this === null) return g.addEventListener(type, fn, opts);
      const isObj = opts !== null && (typeof opts === 'object' || typeof opts === 'function');
      const capture = isObj ? !!opts.capture : !!opts;
      const once = isObj && !!opts.once;
      let passive = isObj ? opts.passive : undefined;
      if (passive === undefined) {
        // Touch and wheel listeners on the window and the top of the document
        // are passive unless they say otherwise.
        passive = ['touchstart', 'touchmove', 'wheel', 'mousewheel'].indexOf(String(type)) >= 0 && (this === g || this === document || this === document.documentElement || this === document.body);
      }
      passive = !!passive;
      const signal = isObj ? opts.signal : undefined;
      if (isObj && 'signal' in opts && !(isA(signal, AbortSignal))) throw new TypeError('the signal is not an AbortSignal');
      if (!fn) return;
      if (signal && signal.aborted) return;
      const ls = listenersOf(this);
      const arr = ls[type] || (ls[type] = []);
      if (arr.some((l) => l.fn === fn && l.capture === capture)) return;
      const l = { fn, capture, once, passive };
      arr.push(l);
      if (signal) signal.addEventListener('abort', () => this.removeEventListener(type, fn, capture));
    },
    removeEventListener(type, fn, opts) {
      if (this === undefined || this === null) return g.removeEventListener(type, fn, opts);
      const capture = opts !== null && (typeof opts === 'object' || typeof opts === 'function') ? !!opts.capture : !!opts;
      const arr = listenersOf(this)[type];
      if (!arr) return;
      const i = arr.findIndex((l) => l.fn === fn && l.capture === capture);
      if (i >= 0) {
        arr[i].removed = true;
        arr.splice(i, 1);
      }
    },
    dispatchEvent(ev) {
      if (this === undefined || this === null) return g.dispatchEvent(ev);
      if (!(isA(ev, Event))) throw new TypeError('dispatchEvent takes an Event');
      if (ev._dispatching || !ev._init) throw new DOMException('the event is being dispatched or not initialized', 'InvalidStateError');
      ev._trusted = false;
      return dispatch(this, ev);
    },
  };
  class EventTarget {}
  Object.assign(EventTarget.prototype, eventTarget);
  g.EventTarget = EventTarget;
  // The window's own, which a script may call without the window, as
  // addEventListener(...).
  for (const k of Object.keys(eventTarget)) {
    const f = eventTarget[k];
    hidden(g, k, function (...a) {
      return f.apply(this === undefined || this === null ? g : this, a);
    });
  }

  // Event handlers: the on<name> attributes of elements, documents and
  // windows. Each holds the value a script set, or the function of the
  // content attribute of an element, compiled when first wanted.
  const globalHandlers = ('abort auxclick beforeinput beforematch beforetoggle blur cancel canplay canplaythrough change click close contextlost ' +
    'contextmenu contextrestored copy cuechange cut dblclick drag dragend dragenter dragleave dragover dragstart drop durationchange emptied ended ' +
    'error focus formdata input invalid keydown keypress keyup load loadeddata loadedmetadata loadstart mousedown mouseenter mouseleave mousemove ' +
    'mouseout mouseover mouseup paste pause play playing progress ratechange reset resize scroll scrollend securitypolicyviolation seeked seeking ' +
    'select slotchange stalled submit suspend timeupdate toggle volumechange waiting webkitanimationend webkitanimationiteration webkitanimationstart ' +
    'webkittransitionend wheel animationstart animationiteration animationend animationcancel transitionrun transitionstart transitionend ' +
    'transitioncancel pointerover pointerenter pointerdown pointermove pointerrawupdate pointerup pointercancel pointerout pointerleave ' +
    'gotpointercapture lostpointercapture selectstart selectionchange').split(' ');
  const windowHandlers = ('afterprint beforeprint beforeunload hashchange languagechange message messageerror offline online pagehide pagereveal ' +
    'pageshow pageswap popstate rejectionhandled storage unhandledrejection unload').split(' ');
  // The handlers of a body or frameset element that are those of the window.
  const forwardedHandlers = new Set(['blur', 'error', 'focus', 'load', 'resize', 'scroll', ...windowHandlers]);
  // The event types of the handlers whose names are not their types.
  const handlerTypes = { webkitanimationend: 'webkitAnimationEnd', webkitanimationiteration: 'webkitAnimationIteration', webkitanimationstart: 'webkitAnimationStart', webkittransitionend: 'webkitTransitionEnd' };
  const handlerNames = {};
  for (const k in handlerTypes) handlerNames[handlerTypes[k]] = k;
  const handlerValues = new WeakMap(); // of each target, by name
  const compiled = new WeakMap();
  // frameScope returns the window of the frame whose document an element
  // is in, whose names its handlers see, or null for the page's.
  let frameScope = () => null;
  // frameWindows are the windows of frames, see makeWindow.
  const frameWindows = new Set();
  // windowOfBody is the window whose handlers those of a body element are.
  const windowOfBody = (el) => frameScope(el) || g;
  // compileHandler returns the function of the content attribute of
  // element el for handler name, or null.
  const compileHandler = (el, name) => {
    const code = N.getAttrNS(el[H], '', 'on' + name);
    if (code === null) return null;
    let c = compiled.get(el);
    if (!c) compiled.set(el, (c = {}));
    if (!c[name] || c[name].code !== code) {
      let fn = null;
      try {
        const w = frameScope(el);
        const body = N.lowerImports(code);
        fn = w ? new Function('window', 'with (window) { return function (event) {\n' + body + '\n}; }')(w) : new Function('event', body);
      } catch (e) {
        report(e);
      }
      c[name] = { code, fn };
    }
    return c[name].fn;
  };
  const isBodyLike = (t) => t[H] !== undefined && t.nodeType === 1 && t.namespaceURI === XHTML && (t.localName === 'body' || t.localName === 'frameset');
  const valuesOf = (t) => {
    let v = handlerValues.get(t);
    if (!v) handlerValues.set(t, (v = {}));
    return v;
  };
  // getHandler returns the value of handler name of t.
  const getHandler = (t, name) => {
    if (forwardedHandlers.has(name) && isBodyLike(t)) t = windowOfBody(t);
    const v = (handlerValues.get(t) || {})[name];
    if (t === g || frameWindows.has(t)) {
      if (v && v.el) return compileHandler(v.el, name);
      if (v) return v.value;
      // One that the parser put on the body.
      const body = t === g ? document.body : t.document && t.document.body;
      return forwardedHandlers.has(name) && body && isBodyLike(body) ? compileHandler(body, name) : null;
    }
    if (t[H] === undefined || t.nodeType !== 1) return v ? v.value : null;
    const code = N.getAttrNS(t[H], '', 'on' + name);
    if (v && v.code === code) return v.value;
    return code === null ? null : compileHandler(t, name);
  };
  // setHandler sets handler name of t to a value of a script.
  const setHandler = (t, name, value) => {
    if (forwardedHandlers.has(name) && isBodyLike(t)) t = windowOfBody(t);
    value = value !== null && (typeof value === 'object' || typeof value === 'function') ? value : null;
    valuesOf(t)[name] = { value, code: t[H] !== undefined && t.nodeType === 1 ? N.getAttrNS(t[H], '', 'on' + name) : null };
  };
  // __handlerAttr hears that the content attribute of handler name of a
  // body or frameset element changed, which sets that of the window.
  hidden(g, '__handlerAttr', (el, name) => {
    if (forwardedHandlers.has(name) && isBodyLike(el)) valuesOf(windowOfBody(el))[name] = { el };
  });
  // __eraseListeners is the start of document.open: the listeners and
  // handlers of the nodes of the document, of its shadow trees and of its
  // window are dropped.
  hidden(g, '__eraseListeners', (doc) => {
    const erase = (t) => {
      if (Object.prototype.hasOwnProperty.call(t, LS)) {
        for (const type in t[LS]) {
          for (const l of t[LS][type]) l.removed = true;
          t[LS][type] = [];
        }
      }
      handlerValues.delete(t);
      if (t[H] !== undefined && t.nodeType === 1) {
        // Their content attributes no longer give handlers.
        for (const a of t.getAttributeNames()) {
          if (a.startsWith('on')) valuesOf(t)[a.slice(2)] = { value: null, code: N.getAttrNS(t[H], '', a) };
        }
      }
    };
    const walk = (n) => {
      erase(n);
      if (n.nodeType === 1) {
        const r = N.shadowRoot(n[H]);
        if (r) walk(r);
      }
      for (let c = n.firstChild; c; c = c.nextSibling) walk(c);
    };
    walk(doc);
    const w = doc === document ? g : g.__frameWindow ? g.__frameWindow(doc) : null;
    if (w) {
      erase(w);
      for (const k of Object.getOwnPropertyNames(w)) {
        if (k.startsWith('on')) {
          const d = Object.getOwnPropertyDescriptor(w, k);
          if (d && 'value' in d && d.writable) w[k] = null;
        }
      }
    }
  });
  // defineHandlers gives o, a prototype or the window, the handler
  // attributes of names.
  const defineHandlers = (o, names) => {
    for (const name of names) {
      Object.defineProperty(o, 'on' + name, {
        get() {
          return getHandler(this === undefined || this === null ? g : this, name);
        },
        set(v) {
          setHandler(this === undefined || this === null ? g : this, name, v);
        },
        configurable: true,
        enumerable: true,
      });
    }
  };
  // handlerOf returns the handler of a target for an event type, a
  // function, or null.
  const handlerOf = (t, type) => {
    const name = handlerNames[type] || type;
    const own = Object.getOwnPropertyDescriptor(t, 'on' + name);
    let fn;
    if (own && 'value' in own) fn = own.value;
    else if (t === g || t === document || frameWindows.has(t) || (t[H] !== undefined && t.nodeType === 1)) fn = getHandler(t, name);
    else if (own) fn = t['on' + name];
    else if (Object.prototype.hasOwnProperty.call(t, '_on' + name)) fn = t['_on' + name]; // the handlers of XMLHttpRequest
    return typeof fn === 'function' ? fn : null;
  };

  // currentEvent is window.event: the event whose listener runs.
  let currentEvent;
  // A listener of a node in a shadow tree, hidden, does not see it.
  const call = (fn, self, ev, args, hidden) => {
    const prev = currentEvent, dom = inDOM;
    currentEvent = hidden ? undefined : ev;
    inDOM = 0;
    let h = fn;
    try {
      if (args) return fn.apply(self, args);
      if (typeof fn === 'function') return fn.call(self, ev);
      h = fn.handleEvent;
      if (typeof h !== 'function') throw new TypeError('the listener has no handleEvent method');
      return h.call(fn, ev);
    } catch (e) {
      // That of a callback of a realm goes to its window, that of a
      // listener of a frame to the frame's window.
      reportFor(h, e, frameWindows.has(self) ? self : self && self[H] !== undefined ? frameScope(self) : null);
    } finally {
      currentEvent = prev;
      inDOM = dom;
    }
  };
  Object.defineProperty(g, 'event', {
    get: () => currentEvent,
    set(v) {
      Object.defineProperty(g, 'event', { value: v, writable: true, configurable: true, enumerable: true });
    },
    configurable: true,
    enumerable: true,
  });

  // targetActive tells whether the document of the global object of an
  // event target is fully active: that of a node is its node document's.
  const targetActive = (t) => {
    if (t[H] !== undefined) {
      const a = N.docActive(t[H]);
      if (a !== null) return a;
      t = N.owner(t[H]) || t;
    }
    const R = objRealm(t);
    return R === null || R.active();
  };
  // dispatch dispatches ev to target as the DOM standard says: the path of
  // event path items, each with its invocation target, the target that it
  // sees (null when it is that of the item before) and the related target,
  // then the capturing and bubbling invocations.
  function dispatch(target, ev) {
    ev._dispatching = true;
    const items = [];
    // getParent is the "get the parent" of n: the slot a node is assigned
    // to, its parent, the window for the document, the host of a shadow
    // root unless the event is not composed and the root is that of the
    // target.
    const getParent = (n) => {
      if (n === g || n[H] === undefined) return null;
      const slot = n.parentNode && n.parentNode.nodeType === 1 && N.shadowRoot(n.parentNode[H]) ? assignedSlotOf(n) : null;
      const p = slot || N.parent(n[H]);
      if (p) return p;
      if (n === document) return ev.type === 'load' ? null : g;
      if (isA(n, ShadowRoot)) return !ev.composed && items[0].t[H] !== undefined && n === items[0].t.getRootNode() ? null : n.host;
      return null;
    };
    // includes reports whether a is a shadow-including inclusive ancestor
    // of node b.
    const includes = (a, b) => {
      for (let x = b; x; x = x.parentNode || (isA(x, ShadowRoot) ? x.host : null)) if (x === a) return true;
      return false;
    };
    const inShadow = (x) => x !== null && x !== undefined && x[H] !== undefined && isA(x.getRootNode(), ShadowRoot);
    const origRelated = ev.relatedTarget !== undefined && ev.relatedTarget !== null ? ev.relatedTarget : null;
    // The element whose activation behavior a click runs. A click of the
    // user does it in Go.
    const isActivation = isA(ev, MouseEvent) && ev.type === 'click' && !ev._native;
    let activationTarget = null;
    let relatedTarget = retarget(origRelated, target);
    let clearTargets = false;
    if (target !== relatedTarget || target === origRelated) {
      items.push({ t: target, st: target, rel: relatedTarget });
      if (isActivation && hasActivation(target)) activationTarget = target;
      let parent = getParent(target);
      while (parent) {
        relatedTarget = retarget(origRelated, parent);
        if (parent === g || (parent[H] !== undefined && includes(target.getRootNode(), parent))) {
          if (isActivation && ev.bubbles && activationTarget === null && hasActivation(parent)) activationTarget = parent;
          items.push({ t: parent, st: null, rel: relatedTarget });
        } else if (parent === relatedTarget) {
          parent = null;
        } else {
          target = parent;
          if (isActivation && activationTarget === null && hasActivation(target)) activationTarget = target;
          items.push({ t: parent, st: target, rel: relatedTarget });
        }
        if (parent) parent = getParent(parent);
      }
      let last = null;
      for (const it of items) if (it.st !== null) last = it;
      if (inShadow(last.st) || inShadow(last.rel)) clearTargets = true;
    }
    const was = activationTarget === null ? null : preActivate(activationTarget);
    ev._path = items.map((it) => it.t);
    // invoke runs the listeners of item i for a phase, capture or not.
    const invoke = (i, phase, capture) => {
      let ti = i;
      while (items[ti].st === null) ti--;
      ev.target = items[ti].st;
      if (origRelated !== null) setRelated(ev, items[i].rel);
      if (ev._stop) return;
      const t = items[i].t;
      ev.currentTarget = t;
      ev.eventPhase = phase;
      const inShadowTree = inShadow(t);
      // The listeners of a target of a frame that is gone do not run.
      if (realmsOn && !targetActive(t)) return;
      const arr = listenersOf(t)[ev.type];
      if (arr) {
        for (const l of arr.slice()) {
          if (l.removed || l.capture !== capture) continue;
          if (realmsOn && !targetActive(t)) return;
          if (l.once) t.removeEventListener(ev.type, l.fn, l.capture);
          ev._passive = l.passive;
          call(l.fn, t, ev, null, inShadowTree);
          ev._passive = false;
          if (ev._stopNow) return;
        }
      }
      if (!capture && (!realmsOn || targetActive(t))) {
        const fn = handlerOf(t, ev.type);
        if (fn) {
          // The error handler of the window takes the parts of an error
          // event, and cancels it with true.
          const err = t === g && ev.type === 'error' && isA(ev, ErrorEvent);
          const r = call(fn, t, ev, err ? [ev.message, ev.filename, ev.lineno, ev.colno, ev.error] : null, inShadowTree);
          if (err ? r === true : r === false && ev.type !== 'mouseover' && ev.type !== 'error') ev.preventDefault();
        }
      }
    };
    try {
      for (let i = items.length - 1; i >= 0; i--) invoke(i, items[i].st !== null ? 2 : 1, true);
      for (let i = 0; i < items.length; i++) {
        if (items[i].st === null && !ev.bubbles) continue;
        invoke(i, items[i].st !== null ? 2 : 3, false);
      }
    } finally {
      ev.eventPhase = 0;
      ev.currentTarget = null;
      ev._dispatching = false;
      ev._stop = ev._stopNow = false;
      if (clearTargets) {
        ev.target = null;
        if (origRelated !== null) setRelated(ev, null);
      }
    }
    if (activationTarget !== null) {
      if (!ev.defaultPrevented) activationBehavior(activationTarget, ev, was);
      else canceledActivation(activationTarget, was);
    }
    return !ev.defaultPrevented;
  }
  const setRelated = (ev, v) => {
    if (ev[UIS] && 'relatedTarget' in ev[UIS]) {
      ev[UIS].relatedTarget = v;
      return;
    }
    const d = Object.getOwnPropertyDescriptor(ev, 'relatedTarget');
    if (d && !d.writable && !d.set) Object.defineProperty(ev, 'relatedTarget', { value: v, configurable: true, enumerable: true });
    else ev.relatedTarget = v;
  };

  const eventKinds = {
    click: [MouseEvent, true, true], dblclick: [MouseEvent, true, true], mousedown: [MouseEvent, true, true], mouseup: [MouseEvent, true, true],
    contextmenu: [MouseEvent, true, true], mouseover: [MouseEvent, true, true], mouseout: [MouseEvent, true, true],
    mouseenter: [MouseEvent, false, false], mouseleave: [MouseEvent, false, false], mousemove: [MouseEvent, true, true],
    pointerdown: [PointerEvent, true, true], pointerup: [PointerEvent, true, true],
    keydown: [KeyboardEvent, true, true], keyup: [KeyboardEvent, true, true], keypress: [KeyboardEvent, true, true],
    input: [InputEvent, true, false], beforeinput: [InputEvent, true, true], change: [Event, true, false],
    submit: [SubmitEvent, true, true], reset: [Event, true, true], invalid: [Event, false, true],
    focus: [FocusEvent, false, false], blur: [FocusEvent, false, false], focusin: [FocusEvent, true, false], focusout: [FocusEvent, true, false],
    DOMContentLoaded: [Event, true, false], readystatechange: [Event, false, false], load: [Event, false, false], error: [Event, false, false],
    scroll: [Event, false, false], resize: [UIEvent, false, false], wheel: [WheelEvent, true, true],
    popstate: [PopStateEvent, false, false], hashchange: [HashChangeEvent, false, false], message: [MessageEvent, false, false],
  };
  // __dispatch fires an event that the browser causes; it returns whether a
  // handler cancelled it.
  hidden(g, '__dispatch', (target, type, init) => {
    const k = eventKinds[type] || [Event, false, false];
    const defaults = { bubbles: k[1], cancelable: k[2], composed: k[0] !== Event, view: g };
    // Those of the mouse.
    if (k[0] === PointerEvent) Object.assign(defaults, { pointerId: 1, pointerType: 'mouse', isPrimary: true });
    const ev = new k[0](type, Object.assign(defaults, init || {}));
    ev._trusted = true;
    hidden(ev, '_native', true);
    if (type === 'focus' || type === 'focusin') active = target;
    if (type === 'blur' && active === target) active = null;
    if (type === 'readystatechange' || type === 'DOMContentLoaded') {
      // document.readyState changed before
    }
    dispatch(target, ev);
    return ev.defaultPrevented;
  });

  // __focused returns the node of the element that has the focus, or of
  // the body.
  hidden(g, '__focused', () => {
    const e = document.activeElement || document.documentElement;
    return e ? e[H] : null;
  });
  // __userFocus focuses the element that the user pressed the mouse on,
  // or what it is in, or takes the focus from the element that has it.
  hidden(g, '__userFocus', (target) => {
    for (let e = target; e && e.nodeType === 1; e = e.parentNode) {
      if (e.disabled) break;
      if (e.hasAttribute('tabindex') || (/^(A|AREA)$/.test(htmlTag(e)) && e.hasAttribute('href')) || /^(BUTTON|INPUT|SELECT|TEXTAREA|IFRAME)$/.test(htmlTag(e))) {
        if (/^(INPUT|TEXTAREA)$/.test(htmlTag(e)) && active === e) return;
        e.focus();
        return;
      }
    }
    if (active) active.blur();
  });

  // ---- nodes ----

  let active = null; // the focused element
  let newDocument; // makes an XML document, see the other documents
  // disconnectedRank numbers the nodes that compareDocumentPosition sees
  // as the roots of trees that are not connected, in the order it sees them.
  const ranks = new WeakMap();
  let lastRank = 0;
  const disconnectedRank = (n) => {
    let r = ranks.get(n);
    if (r === undefined) ranks.set(n, (r = ++lastRank));
    return r;
  };
  class Node extends EventTarget {
    constructor() {
      super();
      throw new TypeError('Illegal constructor');
    }
    get nodeType() {
      return N.type(this[H]);
    }
    get nodeName() {
      switch (this.nodeType) {
        case 1:
          return this.tagName;
        case 3:
          return '#text';
        case 4:
          return '#cdata-section';
        case 7:
          return N.piTarget(this[H]);
        case 8:
          return '#comment';
        case 9:
          return '#document';
        case 10:
          return N.name(this[H]);
        case 11:
          return '#document-fragment';
      }
      return '';
    }
    get nodeValue() {
      const t = this.nodeType;
      return t === 3 || t === 4 || t === 7 || t === 8 ? N.data(this[H]) : null;
    }
    set nodeValue(v) {
      const t = this.nodeType;
      if (t === 3 || t === 4 || t === 7 || t === 8) N.setData(this[H], v === null ? '' : String(v));
    }
    get textContent() {
      return this.nodeType === 9 || this.nodeType === 10 ? null : N.text(this[H]);
    }
    set textContent(v) {
      if (this.nodeType !== 9 && this.nodeType !== 10) N.setText(this[H], v === null || v === undefined ? '' : String(v));
    }
    get parentNode() {
      return N.parent(this[H]);
    }
    get parentElement() {
      const p = N.parent(this[H]);
      return p && p.nodeType === 1 ? p : null;
    }
    get childNodes() {
      const n = this[H];
      return childList(this, 'nodes', () => nodeList(() => N.children(n, false)));
    }
    get firstChild() {
      return N.first(this[H]);
    }
    get lastChild() {
      return N.last(this[H]);
    }
    get nextSibling() {
      return N.next(this[H]);
    }
    get previousSibling() {
      return N.prev(this[H]);
    }
    get ownerDocument() {
      return this === document ? null : document;
    }
    get isConnected() {
      return N.inDoc(this[H]);
    }
    get baseURI() {
      return N.baseURL(this[H]);
    }
    hasChildNodes() {
      return N.first(this[H]) !== null;
    }
    appendChild(c) {
      N.insert(this[H], h(c), null);
      return c;
    }
    insertBefore(c, ref) {
      needArgs(arguments, 2);
      if (ref !== null && ref !== undefined && !(isA(ref, Node))) throw new TypeError('the reference child is not a node');
      N.insert(this[H], h(c), ref ? h(ref) : null);
      return c;
    }
    removeChild(c) {
      if (N.parent(h(c)) !== this) throw new DOMException('the node is not a child', 'NotFoundError');
      N.remove(c[H]);
      return c;
    }
    replaceChild(c, old) {
      N.replace(this[H], h(c), h(old));
      return old;
    }
    cloneNode(deep) {
      if (isA(this, ShadowRoot)) throw new DOMException('a shadow root cannot be cloned', 'NotSupportedError');
      const c = N.clone(this[H], !!deep);
      if (this.nodeType === 9) {
        Object.setPrototypeOf(c, Object.getPrototypeOf(this));
        if (objRealm(c) !== null) N.realmDoc(c[H]);
      }
      cloneShadows(this, c, !!deep);
      formCloned(this, c, !!deep);
      return ceCloned(c);
    }
    contains(o) {
      return o ? N.contains(this[H], h(o)) : false;
    }
    getRootNode(options) {
      const composed = options !== null && options !== undefined && !!options.composed;
      let n = this;
      for (;;) {
        while (n.parentNode) n = n.parentNode;
        if (!composed || !(isA(n, ShadowRoot))) return n;
        n = n.host;
      }
    }
    isSameNode(o) {
      return this === o;
    }
    isEqualNode(o) {
      if (o === null || o === undefined) return false;
      if (o.nodeType !== this.nodeType) return false;
      switch (this.nodeType) {
        case 10:
          if (this.name !== o.name || this.publicId !== o.publicId || this.systemId !== o.systemId) return false;
          break;
        case 1: {
          if (this.namespaceURI !== o.namespaceURI || this.prefix !== o.prefix || this.localName !== o.localName) return false;
          const a = N.attrs(this[H]), b = N.attrs(o[H]);
          if (a.length !== b.length) return false;
          for (const x of a) if (!b.some((y) => y[2] === x[2] && y[4] === x[4] && y[1] === x[1])) return false;
          break;
        }
        case 2:
          return this.namespaceURI === o.namespaceURI && this.localName === o.localName && this.value === o.value;
        case 7:
          if (this.target !== o.target || this.data !== o.data) return false;
          break;
        case 3:
        case 8:
          if (this.data !== o.data) return false;
          break;
      }
      const ka = N.children(this[H], false), kb = N.children(o[H], false);
      if (ka.length !== kb.length) return false;
      for (let i = 0; i < ka.length; i++) if (!ka[i].isEqualNode(kb[i])) return false;
      return true;
    }
    compareDocumentPosition(o) {
      // The steps of the DOM standard, with attributes.
      h(o);
      if (o === this) return 0;
      let node1 = o, node2 = this, attr1 = null, attr2 = null;
      if (node1.nodeType === 2) {
        attr1 = node1;
        node1 = attr1.ownerElement;
      }
      if (node2.nodeType === 2) {
        attr2 = node2;
        node2 = attr2.ownerElement;
        if (attr1 !== null && node1 !== null && node2 === node1) {
          const same = (a, b) => a.namespaceURI === b.namespaceURI && a.localName === b.localName;
          for (const a of node2.attributes) {
            if (same(a, attr1)) return 32 | 2;
            if (same(a, attr2)) return 32 | 4;
          }
        }
      }
      const path = (n) => {
        const out = [];
        for (; n; n = n.parentNode) out.unshift(n);
        return out;
      };
      const a = node2 === null ? [] : path(node2), b = node1 === null ? [] : path(node1);
      if (node1 === null || node2 === null || a[0] !== b[0]) {
        // Disconnected: an order that is the same each time, of the
        // nodes that stand for the two trees.
        return 1 | 32 | (disconnectedRank(node1 === null ? o : b[0]) < disconnectedRank(node2 === null ? this : a[0]) ? 2 : 4);
      }
      if ((attr1 === null && a.length > b.length && a[b.length - 1] === node1) || (node1 === node2 && attr2 !== null)) return 8 | 2;
      if ((attr2 === null && b.length > a.length && b[a.length - 1] === node2) || (node1 === node2 && attr1 !== null)) return 16 | 4;
      let i = 0;
      while (a[i] === b[i]) i++;
      for (let k = a[i - 1].firstChild; k; k = k.nextSibling) {
        if (k === a[i]) return 4;
        if (k === b[i]) return 2;
      }
      return 0;
    }
    normalize() {
      N.normalize(this[H]);
    }
    lookupNamespaceURI(prefix) {
      if (prefix === undefined || prefix === '') prefix = null;
      return locateNamespace(this, prefix === null ? null : String(prefix));
    }
    isDefaultNamespace(ns) {
      if (ns === undefined || ns === '') ns = null;
      return locateNamespace(this, null) === ns;
    }
    lookupPrefix(ns) {
      if (ns === undefined || ns === null || ns === '') return null;
      ns = String(ns);
      switch (this.nodeType) {
        case 1:
          return locatePrefix(this, ns);
        case 9:
          return this.documentElement ? locatePrefix(this.documentElement, ns) : null;
        case 10:
        case 11:
          return null;
        case 2:
          return this.ownerElement ? locatePrefix(this.ownerElement, ns) : null;
      }
      return this.parentElement ? locatePrefix(this.parentElement, ns) : null;
    }
  }
  const XMLNS = 'http://www.w3.org/2000/xmlns/';
  // locateNamespace and locatePrefix follow the namespace declarations
  // of the elements up the tree.
  const locateNamespace = (n, prefix) => {
    switch (n.nodeType) {
      case 1: {
        if (prefix === 'xml') return 'http://www.w3.org/XML/1998/namespace';
        if (prefix === 'xmlns') return XMLNS;
        if (n.namespaceURI !== null && n.prefix === prefix) return n.namespaceURI;
        for (const a of N.attrs(n[H])) {
          if (a[2] === XMLNS && (prefix === null ? a[3] === null && a[4] === 'xmlns' : a[3] === 'xmlns' && a[4] === prefix)) return a[1] === '' ? null : a[1];
        }
        return n.parentElement ? locateNamespace(n.parentElement, prefix) : null;
      }
      case 9:
        return n.documentElement ? locateNamespace(n.documentElement, prefix) : null;
      case 10:
      case 11:
        return null;
      case 2:
        return n.ownerElement ? locateNamespace(n.ownerElement, prefix) : null;
    }
    return n.parentElement ? locateNamespace(n.parentElement, prefix) : null;
  };
  const locatePrefix = (el, ns) => {
    if (el.namespaceURI === ns && el.prefix !== null) return el.prefix;
    for (const a of N.attrs(el[H])) if (a[3] === 'xmlns' && a[1] === ns) return a[4];
    return el.parentElement ? locatePrefix(el.parentElement, ns) : null;
  };
  const nodeConstants = {
    ELEMENT_NODE: 1, ATTRIBUTE_NODE: 2, TEXT_NODE: 3, CDATA_SECTION_NODE: 4, ENTITY_REFERENCE_NODE: 5, ENTITY_NODE: 6, PROCESSING_INSTRUCTION_NODE: 7,
    COMMENT_NODE: 8, DOCUMENT_NODE: 9, DOCUMENT_TYPE_NODE: 10, DOCUMENT_FRAGMENT_NODE: 11, NOTATION_NODE: 12,
    DOCUMENT_POSITION_DISCONNECTED: 1, DOCUMENT_POSITION_PRECEDING: 2, DOCUMENT_POSITION_FOLLOWING: 4, DOCUMENT_POSITION_CONTAINS: 8,
    DOCUMENT_POSITION_CONTAINED_BY: 16, DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC: 32,
  };
  for (const k in nodeConstants) {
    const c = { value: nodeConstants[k], enumerable: true };
    Object.defineProperty(Node, k, c);
    Object.defineProperty(Node.prototype, k, c);
  }

  const needArgs = (args, n) => {
    if (args.length < n) throw new TypeError(n + ' arguments are needed, ' + args.length + ' given');
  };
  const nodesOf = (args) => {
    if (args.length === 1 && args[0] && args[0][H] !== undefined) return args[0];
    const f = document.createDocumentFragment();
    for (const a of args) f.appendChild(a && a[H] !== undefined ? a : document.createTextNode(String(a)));
    return f;
  };
  const childNode = {
    remove() {
      if (N.parent(this[H])) N.remove(this[H]);
    },
    // These insert next to the nearest sibling that is not among the
    // arguments, as those move.
    before(...args) {
      const p = this.parentNode;
      if (!p) return;
      let prev = this.previousSibling;
      while (prev && args.includes(prev)) prev = prev.previousSibling;
      const f = nodesOf(args);
      p.insertBefore(f, prev ? prev.nextSibling : p.firstChild);
    },
    after(...args) {
      const p = this.parentNode;
      if (!p) return;
      let next = this.nextSibling;
      while (next && args.includes(next)) next = next.nextSibling;
      p.insertBefore(nodesOf(args), next);
    },
    replaceWith(...args) {
      const p = this.parentNode;
      if (!p) return;
      let next = this.nextSibling;
      while (next && args.includes(next)) next = next.nextSibling;
      const f = nodesOf(args);
      if (this.parentNode === p) N.replace(p[H], h(f), this[H]);
      else p.insertBefore(f, next);
    },
  };
  const elementSibling = (n, next) => {
    for (n = next ? n.nextSibling : n.previousSibling; n; n = next ? n.nextSibling : n.previousSibling) if (n.nodeType === 1) return n;
    return null;
  };
  const parentNode = {
    get children() {
      const n = this[H];
      return childList(this, 'elements', () => htmlCollection(() => N.children(n, true)));
    },
    get firstElementChild() {
      for (let n = this.firstChild; n; n = n.nextSibling) if (n.nodeType === 1) return n;
      return null;
    },
    get lastElementChild() {
      for (let n = this.lastChild; n; n = n.previousSibling) if (n.nodeType === 1) return n;
      return null;
    },
    get childElementCount() {
      return N.children(this[H], true).length;
    },
    append(...args) {
      this.appendChild(nodesOf(args));
    },
    prepend(...args) {
      this.insertBefore(nodesOf(args), this.firstChild);
    },
    replaceChildren(...args) {
      N.replaceAll(this[H], h(nodesOf(args)));
    },
    moveBefore(node, child) {
      // The checks of "move" in the DOM standard; the move itself is a
      // removal and an insertion.
      needArgs(arguments, 2);
      if (!(isA(node, Node))) throw new TypeError('moveBefore needs a node');
      if (child !== null && !(isA(child, Node))) throw new TypeError('the reference child is not a node');
      const hierarchy = (msg) => new DOMException(msg, 'HierarchyRequestError');
      if (this.getRootNode({ composed: true }) !== node.getRootNode({ composed: true })) throw hierarchy('the node is in another tree');
      for (let x = this; x; x = x.parentNode || (isA(x, ShadowRoot) ? x.host : null)) if (x === node) throw hierarchy('the node would contain itself');
      if (child !== null && child.parentNode !== this) throw new DOMException('the reference node is not a child', 'NotFoundError');
      if (node.nodeType !== 1 && !(isA(node, CharacterData))) throw hierarchy('only elements and character data move');
      if (this.nodeType === 9) {
        if (node.nodeType === 3) throw hierarchy('a document cannot hold text');
        if (node.nodeType === 1) {
          let doctypeAfter = false;
          for (let k = child; k; k = k.nextSibling) if (k.nodeType === 10) doctypeAfter = true;
          if (this.documentElement || doctypeAfter) throw hierarchy('a document has one element, after its doctype');
        }
      }
      // Scripts have no moving steps: the move prepares none of them.
      N.moving(1);
      try {
        this.insertBefore(node, child === node ? node.nextSibling : child);
      } finally {
        N.moving(-1);
      }
    },
    querySelector(s) {
      needArgs(arguments, 1);
      return N.query(this[H], String(s), true);
    },
    querySelectorAll(s) {
      needArgs(arguments, 1);
      return staticList(N.query(this[H], String(s), false));
    },
    getElementsByTagName(t) {
      const n = this[H];
      t = String(t);
      return htmlCollection(() => N.elements(n, t, ''));
    },
    getElementsByTagNameNS(ns, local) {
      const n = this[H];
      ns = ns === null || ns === undefined ? '' : String(ns);
      local = String(local);
      return htmlCollection(() => N.elementsNS(n, ns, local));
    },
    getElementsByClassName(c) {
      const n = this[H];
      c = String(c);
      if (!/[^ \t\n\f\r]/.test(c)) return htmlCollection(() => []);
      // Classes match ASCII case-insensitively in quirks mode.
      const doc = this.nodeType === 9 ? this : this.ownerDocument;
      const quirks = !!doc && doc.compatMode === 'BackCompat';
      return htmlCollection(() => N.elements(n, '*', c, quirks));
    },
  };
  const mixin = (cls, ...objs) => {
    for (const o of objs) Object.defineProperties(cls.prototype, Object.getOwnPropertyDescriptors(o));
  };

  // insertAdjacent inserts el at where of e, the insert adjacent steps.
  function insertAdjacent(e, where, el) {
    switch (String(where).toLowerCase()) {
      case 'beforebegin':
        if (!e.parentNode) return null;
        e.parentNode.insertBefore(el, e);
        break;
      case 'afterbegin':
        e.insertBefore(el, e.firstChild);
        break;
      case 'beforeend':
        e.appendChild(el);
        break;
      case 'afterend':
        if (!e.parentNode) return null;
        e.parentNode.insertBefore(el, e.nextSibling);
        break;
      default:
        throw new DOMException('not a position', 'SyntaxError');
    }
    return el;
  }
  class CharacterData extends Node {
    get data() {
      return N.data(this[H]);
    }
    set data(v) {
      N.setData(this[H], v === null ? '' : String(v)); // [LegacyNullToEmptyString]
    }
    get length() {
      return this.data.length;
    }
    // The offsets and counts are unsigned longs of Web IDL.
    appendData(s) {
      needArgs(arguments, 1);
      N.replaceData(this[H], N.length(this[H]), 0, String(s));
    }
    substringData(o, c) {
      needArgs(arguments, 2);
      return N.substring(this[H], o >>> 0, c >>> 0);
    }
    insertData(o, s) {
      needArgs(arguments, 2);
      N.replaceData(this[H], o >>> 0, 0, String(s));
    }
    deleteData(o, c) {
      needArgs(arguments, 2);
      N.replaceData(this[H], o >>> 0, c >>> 0, '');
    }
    replaceData(o, c, s) {
      needArgs(arguments, 3);
      N.replaceData(this[H], o >>> 0, c >>> 0, String(s));
    }
    get nextElementSibling() {
      return elementSibling(this, true);
    }
    get previousElementSibling() {
      return elementSibling(this, false);
    }
  }
  mixin(CharacterData, childNode);
  function Text(data) {
    return N.createText(data === undefined ? '' : String(data));
  }
  Text.prototype = Object.create(CharacterData.prototype, { constructor: { value: Text } });
  Object.defineProperty(Text.prototype, 'wholeText', {
    get() {
      let a = this, s = '';
      while (a.previousSibling && a.previousSibling.nodeType === 3) a = a.previousSibling;
      for (; a && a.nodeType === 3; a = a.nextSibling) s += a.data;
      return s;
    },
  });
  Object.defineProperty(Text.prototype, 'assignedSlot', {
    get() {
      const s = assignedSlotOf(this);
      return s && unclosed(s, this) ? s : null;
    },
    configurable: true,
    enumerable: true,
  });
  Text.prototype.splitText = function (o) {
    return N.splitText(this[H], o);
  };
  function Comment(data) {
    return N.createComment(data === undefined ? '' : String(data));
  }
  Comment.prototype = Object.create(CharacterData.prototype, { constructor: { value: Comment } });
  // CDATA sections and processing instructions: see chardata.go.
  class CDATASection extends Text {}
  // The Name production of XML, which the target of a processing instruction
  // and the names of its pseudo-attributes match.
  const xmlNameStart = 'A-Za-z_\u00C0-\u00D6\u00D8-\u00F6\u00F8-\u02FF\u0370-\u037D\u037F-\u1FFF\u200C-\u200D\u2070-\u218F\u2C00-\u2FEF\u3001-\uD7FF\uF900-\uFDCF\uFDF0-\uFFFD\u{10000}-\u{EFFFF}';
  const xmlNameRest = xmlNameStart + '\\-.0-9\u00B7\u0300-\u036F\u203F-\u2040';
  const xmlNamePart = '[:' + xmlNameStart + '][:' + xmlNameRest + ']*';
  const xmlName = new RegExp('^' + xmlNamePart + '$', 'u');
  const xmlChars = /^[\t\n\r\u0020-\uD7FF\uE000-\uFFFD\u{10000}-\u{10FFFF}]*$/u;
  const piAttName = new RegExp('^' + xmlNamePart, 'u');
  const piPredefined = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" };
  // piAttributes parses data by the rules for parsing pseudo-attributes of
  // xml-stylesheet into a list of [name, value]. Data that does not match
  // PseudoAtts, or that repeats a name, has none.
  function piAttributes(data) {
    if (!xmlChars.test(data)) return [];
    const atts = [];
    const space = /^[ \t\r\n]+/;
    let s = data, m;
    let sep = true; // whether a pseudo-attribute may start here
    for (;;) {
      if ((m = space.exec(s))) {
        s = s.slice(m[0].length);
        sep = true;
      }
      if (s === '') return atts;
      if (!sep || !(m = piAttName.exec(s))) return [];
      const name = m[0];
      s = s.slice(name.length).replace(space, '');
      if (s[0] !== '=') return [];
      s = s.slice(1).replace(space, '');
      const q = s[0];
      if (q !== '"' && q !== "'") return [];
      let value = '', i = 1;
      for (;;) {
        if (i >= s.length) return [];
        const c = s[i];
        if (c === q) break;
        if (c === '<') return [];
        if (c !== '&') {
          value += c;
          i++;
          continue;
        }
        const r = /^&(?:#([0-9]+)|#x([0-9a-fA-F]+)|(amp|lt|gt|quot|apos));/.exec(s.slice(i));
        if (!r) return [];
        if (r[3]) value += piPredefined[r[3]];
        else {
          const digits = (r[1] || r[2]).replace(/^0+/, '');
          const cp = digits.length > 8 ? Infinity : parseInt(digits || '0', r[1] ? 10 : 16);
          if (cp > 0x10ffff) return [];
          const ch = String.fromCodePoint(cp);
          if (!xmlChars.test(ch)) return [];
          value += ch;
        }
        i += r[0].length;
      }
      s = s.slice(i + 1);
      if (atts.some(a => a[0] === name)) return [];
      atts.push([name, value]);
      sep = false;
    }
  }
  // setPIAttributes updates the data of pi from its attributes.
  function setPIAttributes(pi, atts) {
    const esc = v => v.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
    pi.data = atts.map(([k, v]) => k + '="' + esc(v) + '"').join(' ');
  }
  function piName(name) {
    name = String(name);
    if (!xmlName.test(name)) throw new DOMException('the name is not an XML name', 'InvalidCharacterError');
    return name;
  }
  class ProcessingInstruction extends CharacterData {
    get target() {
      return N.piTarget(this[H]);
    }
    hasAttributes() {
      return piAttributes(this.data).length > 0;
    }
    getAttributeNames() {
      return piAttributes(this.data).map(a => a[0]);
    }
    getAttribute(name) {
      name = String(name);
      const a = piAttributes(this.data).find(a => a[0] === name);
      return a ? a[1] : null;
    }
    hasAttribute(name) {
      name = String(name);
      return piAttributes(this.data).some(a => a[0] === name);
    }
    setAttribute(name, value) {
      name = piName(name);
      value = String(value);
      if (!xmlChars.test(value)) throw new DOMException('the value has a character XML does not allow', 'InvalidCharacterError');
      const atts = piAttributes(this.data);
      const a = atts.find(a => a[0] === name);
      if (a) a[1] = value;
      else atts.push([name, value]);
      setPIAttributes(this, atts);
    }
    removeAttribute(name) {
      name = String(name);
      const atts = piAttributes(this.data);
      const i = atts.findIndex(a => a[0] === name);
      if (i < 0) return;
      atts.splice(i, 1);
      setPIAttributes(this, atts);
    }
    toggleAttribute(name, force) {
      name = piName(name);
      const atts = piAttributes(this.data);
      const i = atts.findIndex(a => a[0] === name);
      if (i < 0) {
        if (force === undefined || force) {
          atts.push([name, '']);
          setPIAttributes(this, atts);
          return true;
        }
        return false;
      }
      if (force === undefined || !force) {
        atts.splice(i, 1);
        setPIAttributes(this, atts);
        return false;
      }
      return true;
    }
  }
  Object.assign(g, { CDATASection, ProcessingInstruction });
  class DocumentType extends Node {
    get name() {
      return N.name(this[H]);
    }
    get publicId() {
      return '';
    }
    get systemId() {
      return '';
    }
  }
  mixin(DocumentType, childNode);
  function DocumentFragment() {
    return N.createFragment();
  }
  DocumentFragment.prototype = Object.create(Node.prototype, { constructor: { value: DocumentFragment } });
  mixin(DocumentFragment, parentNode);
  DocumentFragment.prototype.getElementById = function (id) {
    return N.byId(this[H], String(id));
  };
  Object.assign(g, { Node, CharacterData, Text, Comment, DocumentType, DocumentFragment });

  // ---- shadow trees, see shadow.go ----

  const shadowOptions = new WeakMap(); // of the roots that scripts attached
  class ShadowRoot extends DocumentFragment {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get mode() {
      return N.shadowMode(this[H]);
    }
    get host() {
      return N.shadowHost(this[H]);
    }
    get delegatesFocus() {
      return !!(shadowOptions.get(this) || {}).delegatesFocus;
    }
    elementFromPoint(x, y) {
      needArgs(arguments, 2);
      return elementsAt(this, x, y)[0] || null;
    }
    elementsFromPoint(x, y) {
      needArgs(arguments, 2);
      return elementsAt(this, x, y);
    }
    get slotAssignment() {
      return (shadowOptions.get(this) || {}).slotAssignment || 'named';
    }
    get clonable() {
      return !!(shadowOptions.get(this) || {}).clonable;
    }
    get serializable() {
      return !!(shadowOptions.get(this) || {}).serializable;
    }
    get innerHTML() {
      return N.innerHTML(this[H]);
    }
    set innerHTML(v) {
      N.setInnerHTML(this[H], v === null ? '' : String(v));
    }
    get activeElement() {
      for (let e = active; e; e = shadowHostOf(e)) if (e.getRootNode() === this) return e;
      return null;
    }
    get styleSheets() {
      return list([]);
    }
  }
  Object.defineProperty(ShadowRoot.prototype, 'onslotchange', {
    get: () => null,
    set(v) {
      Object.defineProperty(this, 'onslotchange', { value: v, writable: true, configurable: true, enumerable: true });
    },
    configurable: true,
  });
  g.ShadowRoot = ShadowRoot;
  // cloneShadows gives the copy of a node, and with deep those of the
  // nodes in it, the clonable shadow roots of the originals.
  const cloneShadows = (from, to, deep) => {
    if (from.nodeType === 1) {
      const r = N.shadowRoot(from[H]);
      const o = r && shadowOptions.get(r);
      if (o && o.clonable) {
        const copy = to.attachShadow(Object.assign({ mode: r.mode }, o));
        for (let k = r.firstChild; k; k = k.nextSibling) copy.appendChild(k.cloneNode(true));
      }
    }
    if (!deep) return;
    for (let a = from.firstChild, b = to.firstChild; a && b; a = a.nextSibling, b = b.nextSibling) cloneShadows(a, b, true);
  };
  // shadowHostOf returns the host of the shadow tree that n is in, or null.
  const shadowHostOf = (n) => {
    let top = n;
    while (top.parentNode) top = top.parentNode;
    return isA(top, ShadowRoot) ? top.host : null;
  };
  // unclosed tells that a is not in a closed shadow tree that b cannot see
  // into.
  const unclosed = (a, b) => {
    for (;;) {
      let r = a;
      while (r.parentNode) r = r.parentNode;
      if (!(isA(r, ShadowRoot))) return true;
      for (let x = b; x; ) {
        if (x === r) return true;
        let top = x;
        while (top.parentNode) top = top.parentNode;
        if (top === r) return true;
        x = isA(top, ShadowRoot) ? top.host : null;
      }
      if (r.mode !== 'open') return false;
      a = r.host;
    }
  };
  // retarget returns a, or the host of the shadow tree it is in that b is
  // not in, on out.
  const retarget = (a, b) => {
    for (;;) {
      if (!a || a[H] === undefined) return a;
      let r = a;
      while (r.parentNode) r = r.parentNode;
      if (!(isA(r, ShadowRoot))) return a;
      if (b && b[H] !== undefined) {
        for (let x = b; x; ) {
          let top = x;
          while (top.parentNode) top = top.parentNode;
          if (top === r) return a;
          x = isA(top, ShadowRoot) ? top.host : null;
        }
      }
      a = r.host;
    }
  };
  // assignedSlotOf finds the slot that a child of a shadow host is
  // assigned to, by its name, or null.
  const assignedSlotOf = (n) => {
    const host = n.parentNode;
    if (!host || host.nodeType !== 1 || (n.nodeType !== 1 && n.nodeType !== 3)) return null;
    const root = N.shadowRoot(host[H]);
    if (!root || (shadowOptions.get(root) || {}).slotAssignment === 'manual') return null;
    const name = n.nodeType === 1 ? n.getAttributeNS(null, 'slot') || '' : '';
    for (const s of root.querySelectorAll('slot')) if ((s.getAttributeNS(null, 'name') || '') === name) return s;
    return null;
  };
  // The names of the elements that can be shadow hosts, besides custom
  // elements.
  const shadowHostNames = new Set(['article', 'aside', 'blockquote', 'body', 'div', 'footer', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'header', 'main', 'nav', 'p', 'section', 'span']);
  const reservedCustomNames = new Set(['annotation-xml', 'color-profile', 'font-face', 'font-face-src', 'font-face-uri', 'font-face-format', 'font-face-name', 'missing-glyph']);
  const validCustomName = (name) => /^[a-z][^A-Z\0\t\n\f\r />]*-[^A-Z\0\t\n\f\r />]*$/.test(name) && !reservedCustomNames.has(name);

  // ---- attributes, classes, styles ----

  // A DOMTokenList is a view of an attribute as an ordered set of
  // tokens; indexes read the tokens.
  class DOMTokenList {
    constructor(el, attr) {
      hidden(this, '_el', el);
      hidden(this, '_attr', attr);
      return new Proxy(this, {
        get(t, k, r) {
          if (typeof k === 'string' && /^(0|[1-9]\d*)$/.test(k)) {
            const v = t._get()[+k];
            return v === undefined ? undefined : v;
          }
          return Reflect.get(t, k, r);
        },
        has(t, k) {
          if (typeof k === 'string' && /^(0|[1-9]\d*)$/.test(k)) return +k < t._get().length;
          return Reflect.has(t, k);
        },
        set(t, k, v, r) {
          if (typeof k === 'string' && /^(0|[1-9]\d*)$/.test(k)) return true;
          return Reflect.set(t, k, v, r);
        },
      });
    }
    _get() {
      const v = this._el.getAttribute(this._attr);
      return v ? v.split(/[ \t\n\f\r]+/).filter(Boolean).filter((t, i, a) => a.indexOf(t) === i) : [];
    }
    // _set runs the update steps with the tokens.
    _set(ts) {
      if (ts.length === 0 && this._el.getAttribute(this._attr) === null) return;
      this._el.setAttribute(this._attr, ts.join(' '));
    }
    get length() {
      return this._get().length;
    }
    get value() {
      return this._el.getAttribute(this._attr) || '';
    }
    set value(v) {
      this._el.setAttribute(this._attr, String(v));
    }
    item(i) {
      const t = this._get()[i >>> 0];
      return t === undefined ? null : t;
    }
    contains(t) {
      return this._get().indexOf(String(t)) >= 0;
    }
    add(...ts) {
      ts = ts.map(check);
      const cur = this._get();
      for (const t of ts) if (cur.indexOf(t) < 0) cur.push(t);
      this._set(cur);
    }
    remove(...ts) {
      ts = ts.map(check);
      this._set(this._get().filter((x) => ts.indexOf(x) < 0));
    }
    toggle(t, force) {
      t = check(t);
      const cur = this._get();
      if (cur.indexOf(t) >= 0) {
        if (force === undefined || !force) {
          this._set(cur.filter((x) => x !== t));
          return false;
        }
        return true;
      }
      if (force === undefined || force) {
        cur.push(t);
        this._set(cur);
        return true;
      }
      return false;
    }
    replace(a, b) {
      a = String(a);
      b = String(b);
      if (a === '' || b === '') throw new DOMException('the token is empty', 'SyntaxError');
      if (/[ \t\n\f\r]/.test(a) || /[ \t\n\f\r]/.test(b)) throw new DOMException('the token has white space', 'InvalidCharacterError');
      const cur = this._get();
      const i = cur.indexOf(a);
      if (i < 0) return false;
      const j = cur.indexOf(b);
      if (j >= 0 && j < i) cur.splice(i, 1);
      else if (j !== i) {
        cur[i] = b;
        if (j >= 0) cur.splice(j, 1);
      }
      this._set(cur);
      return true;
    }
    supports(t) {
      if (this._attr !== 'rel') throw new TypeError("'" + this._attr + "' has no supported tokens");
      const link = ['alternate', 'dns-prefetch', 'icon', 'manifest', 'modulepreload', 'next', 'preconnect', 'prefetch', 'preload', 'search', 'stylesheet'];
      return (this._el.localName === 'link' ? link : ['noreferrer', 'noopener', 'opener']).indexOf(String(t).toLowerCase()) >= 0;
    }
    forEach(f, self) {
      this._get().forEach((t, i) => f.call(self, t, i, this));
    }
    entries() {
      return this._get().entries();
    }
    keys() {
      return this._get().keys();
    }
    values() {
      return this._get().values();
    }
    [Symbol.iterator]() {
      return this._get()[Symbol.iterator]();
    }
    toString() {
      return this.value;
    }
  }
  const check = (t) => {
    t = String(t);
    if (t === '') throw new DOMException('the token is empty', 'SyntaxError');
    if (/[ \t\n\f\r]/.test(t)) throw new DOMException('the token has white space', 'InvalidCharacterError');
    return t;
  };
  g.DOMTokenList = DOMTokenList;
  Object.defineProperty(DOMTokenList.prototype, Symbol.toStringTag, { value: 'DOMTokenList', configurable: true });

  const kebab = (p) => (p.startsWith('--') ? p : p.replace(/^(webkit|moz|ms)(?=[A-Z])/, '-$1').replace(/[A-Z]/g, (c) => '-' + c.toLowerCase()));
  const camel = (p) => p.replace(/^-(webkit|moz|ms)-/, '$1-').replace(/-([a-z])/g, (_, c) => c.toUpperCase());
  // ---- CSS declaration blocks ----
  // A CSSStyleDeclaration is the declaration block of a style attribute,
  // of a rule, or the computed style of an element. The blocks are those
  // of Go (css.Block): N.cssBlock* parse, set and serialize them.
  const DS = Symbol('declarations');
  // ruleChanged(rule) tells the sheet of a rule that it changed, see the
  // style sheets below.
  let ruleChanged = () => {};
  const declState = (o) => {
    const s = o !== null && typeof o === 'object' ? o[DS] : undefined;
    if (!s) throw new TypeError('Illegal invocation');
    return s;
  };
  // blockOf returns the block of a declaration, that of the style
  // attribute as it is now for an element's.
  const blockOf = (s) => {
    if (s.el) {
      const a = s.el.getAttributeNS(null, 'style');
      if (a !== s.attr) {
        s.block = N.cssBlock(a || '', 0);
        s.attr = a;
      }
    }
    return s.block;
  };
  // updated tells the owner of a declaration block that it changed: the
  // style attribute gets the block serialized, a rule's sheet changes.
  const updated = (s) => {
    if (s.el) {
      const text = N.cssBlockText(s.block);
      s.attr = text;
      s.updating = true;
      try {
        s.el.setAttributeNS(null, 'style', text);
      } finally {
        s.updating = false;
      }
    } else if (s.rule) ruleChanged(s.rule);
  };
  const readOnly = () => {
    throw new DOMException('the computed style is read only', 'NoModificationAllowedError');
  };
  class CSSStyleDeclaration {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get cssText() {
      const s = declState(this);
      if (s.computed) return '';
      return N.cssBlockText(blockOf(s));
    }
    set cssText(v) {
      const s = declState(this);
      if (s.computed) readOnly();
      blockOf(s);
      N.cssBlockSetText(s.block, String(v));
      updated(s);
    }
    get length() {
      const s = declState(this);
      if (s.computed) return N.computedNames(s.n, s.pseudo).length;
      return N.cssBlockLength(blockOf(s));
    }
    item(i) {
      const s = declState(this);
      i = Number(i) >>> 0;
      if (s.computed) return N.computedNames(s.n, s.pseudo)[i] || '';
      return N.cssBlockItem(blockOf(s), i);
    }
    getPropertyValue(p) {
      const s = declState(this);
      p = String(p);
      if (s.computed) return computedValue(s, p);
      return N.cssBlockGet(blockOf(s), p);
    }
    getPropertyPriority(p) {
      const s = declState(this);
      if (s.computed) return '';
      return N.cssBlockPriority(blockOf(s), String(p));
    }
    setProperty(p, v, prio) {
      const s = declState(this);
      if (s.computed) readOnly();
      p = String(p);
      v = v === null ? '' : String(v);
      prio = prio === undefined || prio === null ? '' : String(prio);
      if (prio !== '' && prio.toLowerCase() !== 'important') return;
      if (!p.startsWith('--') && !knownProps.has(p.toLowerCase()) && N.cssBlockKind(blockOf(s)) === 0) return;
      if (N.cssBlockSet(blockOf(s), p, v, prio !== '')) updated(s);
    }
    removeProperty(p) {
      const s = declState(this);
      if (s.computed) readOnly();
      p = String(p);
      const [old, changed] = N.cssBlockRemove(blockOf(s), p);
      if (changed) updated(s);
      return old;
    }
    get parentRule() {
      return declState(this).rule || null;
    }
    [Symbol.iterator]() {
      const out = [];
      for (let i = 0, n = this.length; i < n; i++) out.push(this.item(i));
      return out[Symbol.iterator]();
    }
    get cssFloat() {
      return this.getPropertyValue('float');
    }
    set cssFloat(v) {
      this.setProperty('float', v);
    }
  }
  g.CSSStyleDeclaration = CSSStyleDeclaration;
  // The properties as attributes: their names, in camel case and, for
  // -webkit- ones, with webkit and Webkit.
  const knownProps = new Set(N.cssProperties());
  {
    const accessor = (name) => ({
      get() {
        return this.getPropertyValue(name);
      },
      set(v) {
        this.setProperty(name, v === null ? '' : String(v));
      },
      configurable: true,
      enumerable: true,
    });
    const names = Array.from(knownProps);
    for (const p of ['-webkit-align-content', '-webkit-align-items', '-webkit-align-self', '-webkit-animation', '-webkit-transform', '-webkit-transition', '-webkit-flex', '-webkit-box-shadow', '-webkit-border-radius', '-webkit-box-sizing', '-webkit-filter', '-webkit-transform-origin', '-webkit-user-select', '-webkit-appearance', '-webkit-text-fill-color', '-webkit-line-clamp', '-webkit-mask']) {
      knownProps.add(p);
      names.push(p);
    }
    for (const p of names) {
      const desc = accessor(p);
      const keys = [p, camel(p)];
      if (p.startsWith('-webkit-')) keys.push('W' + camel(p).slice(1));
      for (const k of keys) if (!(k in CSSStyleDeclaration.prototype)) Object.defineProperty(CSSStyleDeclaration.prototype, k, desc);
    }
  }
  // newDeclaration returns a CSSStyleDeclaration with the state s: a
  // proxy that has the indices of its properties too.
  const newDeclaration = (s) => {
    const t = Object.create(CSSStyleDeclaration.prototype);
    Object.defineProperty(t, DS, { value: s });
    return new Proxy(t, {
      get(o, k, r) {
        if (isIndex(k)) {
          const n = +k;
          return n < o.length ? o.item(n) : undefined;
        }
        return Reflect.get(o, k, r);
      },
      set(o, k, v, r) {
        if (isIndex(k)) return true;
        if (s.computed && typeof k === 'string' && k in CSSStyleDeclaration.prototype && k !== 'constructor') readOnly();
        return Reflect.set(o, k, v, r);
      },
      has(o, k) {
        if (isIndex(k)) return +k < o.length;
        return Reflect.has(o, k);
      },
      ownKeys(o) {
        const keys = [];
        for (let i = 0, n = o.length; i < n; i++) keys.push(String(i));
        return keys.concat(Reflect.ownKeys(o));
      },
      getOwnPropertyDescriptor(o, k) {
        if (isIndex(k)) {
          const n = +k;
          return n < o.length ? { value: o.item(n), writable: false, enumerable: true, configurable: true } : undefined;
        }
        return Reflect.getOwnPropertyDescriptor(o, k);
      },
      defineProperty(o, k, d) {
        if (isIndex(k)) return false;
        return Reflect.defineProperty(o, k, d);
      },
    });
  };
  const styleOf = (el) => newDeclaration({ el, block: null, attr: undefined });
  const ruleStyleOf = (rule, block) => newDeclaration({ rule, block });

  // ---- computed styles ----

  // computedOf is what getComputedStyle returns: the values of the engine,
  // read only. width and height that are not lengths are those of the
  // layout, as browsers give them.
  const computedValue = (s, p) => {
    if (!p.startsWith('--')) p = p.toLowerCase();
    if (p === 'css-float') p = 'float';
    let v = N.computed(s.n, s.pseudo, p);
    if (v === null) {
      if (N.cssIsShorthand && N.cssIsShorthand(p)) return computedShorthand(s, p);
      return '';
    }
    if (insetSides[p] && !s.pseudo) return resolvedInset(s, p, v);
    if ((p === 'width' || p === 'height') && !s.pseudo && !/px$/.test(v)) {
      const st = (q) => parseFloat(N.computed(s.n, '', q)) || 0;
      if (N.computed(s.n, '', 'display') !== 'inline') {
        const r = N.rect(s.n);
        if (r) {
          let size = p === 'width' ? r[2] : r[3];
          if (N.computed(s.n, '', 'box-sizing') !== 'border-box') {
            const sides = p === 'width' ? ['left', 'right'] : ['top', 'bottom'];
            for (const side of sides) size -= st('padding-' + side) + st('border-' + side + '-width');
          }
          v = Math.max(0, Math.round(size * 1000) / 1000) + 'px';
        }
      }
    }
    return v;
  };
  // The resolved values of the insets of a positioned element, as CSSOM
  // has them: the computed value absolutized against the containing
  // block, and auto as its used value.
  const insetSides = { top: ['bottom', 1], bottom: ['top', 1], left: ['right', 0], right: ['left', 0] };
  const pxOf = (n) => (Object.is(n, -0) ? 0 : Math.round(n * 1000) / 1000) + 'px';
  const absolutize = (v, size) => {
    let m = /^(-?[\d.]+(?:e[-+]?\d+)?)px$/.exec(v);
    if (m) return +m[1];
    m = /^(-?[\d.]+(?:e[-+]?\d+)?)%$/.exec(v);
    if (m) return (size * m[1]) / 100;
    m = /^calc\((-?[\d.]+(?:e[-+]?\d+)?)% ([-+]) (-?[\d.]+(?:e[-+]?\d+)?)px\)$/.exec(v);
    if (m) return (size * m[1]) / 100 + (m[2] === '-' ? -m[3] : +m[3]);
    return null;
  };
  const containingBlock = (el, pos) => {
    const cs = (x, q) => N.computed(x[H], '', q);
    const num = (x, q) => parseFloat(cs(x, q)) || 0;
    if (pos === 'relative' || pos === 'sticky') {
      let parent = el.parentElement;
      if (pos === 'sticky') {
        // The nearest scrollport, else the viewport.
        const scrolls = (a) => ['overflow-x', 'overflow-y'].some((q) => !/^(visible|clip)$/.test(cs(a, q) || 'visible'));
        while (parent && !scrolls(parent)) parent = parent.parentElement;
        if (!parent) {
          const vp = N.viewport();
          return { el: null, w: vp[0], h: vp[1] };
        }
      }
      if (!parent) return null;
      return { el: parent, w: parent.clientWidth - num(parent, 'padding-left') - num(parent, 'padding-right'), h: parent.clientHeight - num(parent, 'padding-top') - num(parent, 'padding-bottom'), content: true };
    }
    for (let a = el.parentElement; a; a = a.parentElement) {
      const t = cs(a, 'transform');
      if ((pos === 'absolute' && cs(a, 'position') !== 'static') || (t && t !== 'none')) return { el: a, w: a.clientWidth, h: a.clientHeight };
    }
    const vp = N.viewport();
    return { el: null, w: vp[0], h: vp[1] };
  };
  const resolvedInset = (s, p, v) => {
    const pos = N.computed(s.n, '', 'position');
    if (!s.el || pos === 'static' || !pos || (pos === 'sticky' && v === 'auto')) return v;
    const cb = containingBlock(s.el, pos);
    if (!cb) return v;
    const [opp, vertical] = insetSides[p];
    const size = vertical ? cb.h : cb.w;
    if (v !== 'auto') {
      const a = absolutize(v, size);
      return a === null ? v : pxOf(a);
    }
    const ov = N.computed(s.n, '', opp);
    if (pos === 'relative') {
      if (ov === 'auto') return '0px';
      const a = absolutize(ov, size);
      return a === null ? v : pxOf(-a);
    }
    // The used value: from the box of the element and the padding box of
    // its containing block.
    const r = N.rect(s.n);
    if (!r) return v;
    let cx = 0, cy = 0;
    if (cb.el) {
      const cr = N.rect(cb.el[H]);
      if (!cr) return v;
      cx = cr[0] + (parseFloat(N.computed(cb.el[H], '', 'border-left-width')) || 0);
      cy = cr[1] + (parseFloat(N.computed(cb.el[H], '', 'border-top-width')) || 0);
    }
    const margin = (q) => parseFloat(N.computed(s.n, '', 'margin-' + q)) || 0;
    switch (p) {
      case 'top':
        return pxOf(r[1] - cy - margin('top'));
      case 'left':
        return pxOf(r[0] - cx - margin('left'));
      case 'bottom':
        return pxOf(cy + cb.h - (r[1] + r[3]) - margin('bottom'));
      case 'right':
        return pxOf(cx + cb.w - (r[0] + r[2]) - margin('right'));
    }
    return v;
  };
  // computedShorthand returns the value of a shorthand from the computed
  // values of its longhands.
  const computedShorthand = (s, p) => {
    const longs = N.cssLonghands(p);
    const vals = longs.map((l) => computedValue(s, l));
    return N.cssShorthandValue(p, vals);
  };
  // computedPseudo returns the pseudo-element that the argument of
  // getComputedStyle names: none without a colon, and one that no style
  // has, "!", for a name it does not know.
  const computedPseudo = (pseudo) => {
    const p = pseudo === undefined || pseudo === null ? '' : String(pseudo);
    if (!p.startsWith(':')) return '';
    if (p.startsWith('::')) return '::' + p.slice(2).toLowerCase();
    const name = p.slice(1).toLowerCase();
    return /^(before|after|first-line|first-letter)$/.test(name) ? '::' + name : '!';
  };
  const computedOf = (el, pseudo) => newDeclaration({ computed: true, el, n: el[H], pseudo: computedPseudo(pseudo) });

  const datasetOf = (el) =>
    new Proxy(
      {},
      {
        get(t, k) {
          if (typeof k !== 'string') return undefined;
          const v = el.getAttribute('data-' + kebab(k));
          return v === null ? undefined : v;
        },
        set(t, k, v) {
          if (typeof k === 'string') el.setAttribute('data-' + kebab(k), String(v));
          return true;
        },
        deleteProperty(t, k) {
          if (typeof k === 'string') el.removeAttribute('data-' + kebab(k));
          return true;
        },
        has(t, k) {
          return typeof k === 'string' && el.hasAttribute('data-' + kebab(k));
        },
        ownKeys() {
          return el.getAttributeNames().filter((n) => n.startsWith('data-')).map((n) => camel(n.slice(5)));
        },
        getOwnPropertyDescriptor(t, k) {
          const v = this.get(t, k);
          return v === undefined ? undefined : { value: v, enumerable: true, configurable: true, writable: true };
        },
      }
    );
  const cache = (el, key, make) => {
    if (!Object.prototype.hasOwnProperty.call(el, key)) hidden(el, key, make(el));
    return el[key];
  };
  const SK = Symbol('style'), DK = Symbol('dataset'), CK = Symbol('classList');

  // ---- elements ----

  class DOMRect {
    constructor(x, y, width, height) {
      this.x = x || 0;
      this.y = y || 0;
      this.width = width || 0;
      this.height = height || 0;
    }
    get left() {
      return Math.min(this.x, this.x + this.width);
    }
    get top() {
      return Math.min(this.y, this.y + this.height);
    }
    get right() {
      return Math.max(this.x, this.x + this.width);
    }
    get bottom() {
      return Math.max(this.y, this.y + this.height);
    }
    toJSON() {
      return { x: this.x, y: this.y, width: this.width, height: this.height, top: this.top, left: this.left, right: this.right, bottom: this.bottom };
    }
  }
  Object.defineProperty(DOMRect.prototype, Symbol.toStringTag, { value: 'DOMRect', configurable: true });
  g.DOMRect = DOMRect;
  g.DOMRectReadOnly = DOMRect;
  const rectOf = (el) => {
    const r = N.rect(el[H]);
    return r ? new DOMRect(r[0], r[1], r[2], r[3]) : new DOMRect(0, 0, 0, 0);
  };
  const RL = Symbol('rects');
  class DOMRectList {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get length() {
      return this[RL].length;
    }
    item(i) {
      i = Number(i) >>> 0;
      return i < this[RL].length ? this[RL][i] : null;
    }
    [Symbol.iterator]() {
      return this[RL][Symbol.iterator]();
    }
  }
  Object.defineProperty(DOMRectList.prototype, Symbol.toStringTag, { value: 'DOMRectList', configurable: true });
  g.DOMRectList = DOMRectList;
  const rectList = (rects) => {
    const l = Object.create(DOMRectList.prototype);
    hidden(l, RL, rects);
    rects.forEach((r, i) => Object.defineProperty(l, i, { value: r, enumerable: true, configurable: true }));
    return l;
  };

  // ---- the CSSOM View module: where elements are ----

  // geo returns the boxes of element el as N.box tells them, or null.
  const geo = (el) => N.box(el[H]);
  const cssOf = (el, prop) => N.computed(el[H], '', prop) || '';
  const quirksOf = (el) => {
    const d = el.ownerDocument;
    return !!d && d.compatMode === 'BackCompat';
  };
  const rootOfDoc = (el) => el.ownerDocument && el.ownerDocument.documentElement;
  const bodyOfDoc = (el) => {
    const d = el.ownerDocument;
    return d && d.body !== undefined ? d.body : null;
  };
  const isBodyEl = (el) => isHTML(el, 'body') && el === bodyOfDoc(el);
  const shownOverflow = (v) => v === 'visible' || v === 'clip';
  // potentiallyScrollable tells whether the body element is potentially
  // scrollable: it and its parent have a box and an overflow that is not
  // visible or clip.
  const potentiallyScrollable = (body) => {
    const p = body.parentElement;
    if (!p || !geo(body)) return false;
    return (!shownOverflow(cssOf(p, 'overflow-x')) || !shownOverflow(cssOf(p, 'overflow-y'))) &&
      (!shownOverflow(cssOf(body, 'overflow-x')) || !shownOverflow(cssOf(body, 'overflow-y')));
  };
  // scrollsViewport tells whether element el stands for the viewport in
  // scrollTop, scrollWidth and the like: the root, or in quirks mode the
  // body that is not potentially scrollable.
  const scrollsViewport = (el) => {
    if (el.ownerDocument !== document) return false;
    if (quirksOf(el)) return isBodyEl(el) && !potentiallyScrollable(el);
    return el === rootOfDoc(el);
  };
  const domRect = (a) => new DOMRect(a[0], a[1], a[2], a[3]);
  // boundingRect is the box around the fragments of an element that are
  // not empty, or the first.
  const boundingRect = (b) => {
    let r = null;
    for (const f of b.f) {
      if (f[2] === 0 && f[3] === 0) continue;
      if (!r) r = f.slice();
      else {
        const x = Math.min(r[0], f[0]), y = Math.min(r[1], f[1]);
        r = [x, y, Math.max(r[0] + r[2], f[0] + f[2]) - x, Math.max(r[1] + r[3], f[1] + f[3]) - y];
      }
    }
    return r || b.f[0] || b.r;
  };
  // closedHidden tells whether node a is closed-shadow-hidden from node b.
  const closedHidden = (a, b) => {
    const root = a.getRootNode();
    if (!(root instanceof ShadowRoot)) return false;
    for (let x = b; x; x = x.parentNode || (x instanceof ShadowRoot ? x.host : null)) if (x === root) return false;
    return root.mode === 'closed' || closedHidden(root.host, b);
  };
  // flatParent is the parent of a node in the flat tree.
  const flatParent = (n) => {
    const p = n.parentNode;
    if (p && p.nodeType === 1 && N.shadowRoot(p[H])) return assignedSlotOf(n);
    if (p instanceof ShadowRoot) return p.host;
    return p;
  };
  // containsAbsolute tells whether element a is the containing block of
  // absolutely positioned boxes by a style other than position.
  const containsAbsolute = (a) => N.containsFixed(a[H]);
  const offsetParentOf = (el) => {
    if (el.ownerDocument !== document || !geo(el) || el === rootOfDoc(el) || isHTML(el, 'body')) return null;
    const fixed = cssOf(el, 'position') === 'fixed';
    const statik = cssOf(el, 'position') === 'static';
    for (let a = flatParent(el); a && a.nodeType === 1; a = flatParent(a)) {
      if (a === rootOfDoc(el) && fixed) return null;
      const pos = cssOf(a, 'position');
      if (closedHidden(a, el)) {
        if (pos === 'fixed') return null;
        continue;
      }
      if (cssOf(a, 'display') === 'contents') continue;
      if (fixed && !containsAbsolute(a)) continue;
      if (pos !== 'static' || isBodyEl(a) || (statik && isHTML(a, 'td', 'th', 'table')) || containsAbsolute(a)) return a;
    }
    return null;
  };
  // rawRect is the box around the fragments of an element without the
  // transforms they are in.
  const rawRect = (b) => boundingRect({ f: b.w, r: b.r });
  // zoomOf is the effective zoom of element el, which the offset, client
  // and scroll sizes are divided by.
  const zoomOf = (el) => {
    let z = 1;
    for (let a = el; a && a.nodeType === 1; a = flatParent(a)) z *= N.zoom(a[H]);
    return z || 1;
  };
  // offsetOf is offsetLeft (0) or offsetTop (1) of element el.
  const offsetOf = (el, i) => {
    if (isBodyEl(el)) return 0;
    const b = geo(el);
    if (!b) return 0;
    const at = b.w[0][i];
    const p = offsetParentOf(el);
    const pb = p && !(isBodyEl(p) && cssOf(p, 'position') === 'static') ? geo(p) : null;
    const z = zoomOf(el);
    // Where the scroll containers on the way scrolled it to is left out.
    let scrolled = 0;
    for (let a = flatParent(el); a && a.nodeType === 1 && a !== p; a = flatParent(a)) {
      const s = N.boxScroll(a[H]);
      if (s) scrolled += s[i];
    }
    if (p) {
      const s = N.boxScroll(p[H]);
      if (s) scrolled += s[i];
    }
    if (!pb) return Math.round((at + scrolled + viewport()[2 + i]) / z);
    // From the padding edge of the first box of the offset parent, the
    // border edge of an inline one.
    return Math.round((at + scrolled - (pb.w[0][i] + (pb.i ? 0 : pb.b[i === 0 ? 3 : 0]))) / z);
  };
  // offsetSize is offsetWidth (0) or offsetHeight (1) of element el.
  const offsetSize = (el, i) => {
    const b = geo(el);
    return b ? Math.round(rawRect(b)[2 + i] / zoomOf(el)) : 0;
  };
  // clientSize is clientWidth (0) or clientHeight (1) of element el.
  const clientSize = (el, i) => {
    const v = viewport();
    if (el.ownerDocument === document && ((el === rootOfDoc(el) && !quirksOf(el)) || (isBodyEl(el) && quirksOf(el)))) return v[i];
    const b = geo(el);
    if (!b || b.i) return 0;
    const r = rawRect(b);
    return Math.round((i === 0 ? r[2] - b.b[1] - b.b[3] : r[3] - b.b[0] - b.b[2]) / zoomOf(el));
  };
  // clientEdge is clientLeft (0) or clientTop (1) of element el.
  const clientEdge = (el, i) => {
    const b = geo(el);
    return b && !b.i ? Math.round(b.b[i === 0 ? 3 : 0] / zoomOf(el)) : 0;
  };
  // scrollSize is scrollWidth (0) or scrollHeight (1) of element el.
  const scrollSize = (el, i) => {
    if (scrollsViewport(el)) return Math.round(Math.max(viewport()[i], N.pageSize()[i]));
    const b = geo(el);
    if (!b || b.i) return 0;
    return Math.round((i === 0 ? b.sw : b.sh) / zoomOf(el));
  };
  // scrollPos is scrollLeft (0) or scrollTop (1) of element el.
  const scrollPos = (el, i) => {
    if (scrollsViewport(el)) return viewport()[2 + i];
    if (el.ownerDocument === document && el === rootOfDoc(el)) return 0;
    const s = N.boxScroll(el[H]);
    return s ? s[i] / zoomOf(el) : 0;
  };
  // scrollOptions reads the arguments of scroll, scrollTo and scrollBy:
  // a ScrollToOptions dictionary or x and y, as left and top, either
  // undefined when not given.
  const scrollOptions = (args) => {
    if (args.length === 0) return {};
    if (args.length === 1) {
      const o = args[0];
      if (o !== undefined && o !== null && typeof o !== 'object' && typeof o !== 'function') throw new TypeError('the argument is not a ScrollToOptions dictionary');
      const out = {};
      if (o) {
        const b = o.behavior;
        if (o.left !== undefined) out.left = Number(o.left);
        if (o.top !== undefined) out.top = Number(o.top);
        if (b !== undefined) {
          out.behavior = String(b);
          if (!['auto', 'instant', 'smooth'].includes(out.behavior)) throw new TypeError('the behavior is not a ScrollBehavior');
        }
      }
      return out;
    }
    return { left: Number(args[0]), top: Number(args[1]) };
  };
  const finiteOr0 = (v) => (isFinite(v) ? v : 0);
  // The elements and documents scrolled since the last scroll events.
  const scrolled = new Set();
  const noteScroll = (target) => {
    scrolled.add(target);
    wantFrame();
  };
  // The smooth scrolls that run, by the element or document that scrolls,
  // which each rendering opportunity moves on, and how long one takes.
  const smoothRuns = new Map();
  const smoothMs = 150;
  // The elements and documents whose scrolling stopped since the last
  // scrollend events.
  const stopped = new Set();
  // stepSmooth moves the smooth scrolls on, and ends those that are done.
  const stepSmooth = () => {
    const now = N.now();
    for (const [key, run] of [...smoothRuns]) {
      const t = Math.min(1, (now - run.start) / smoothMs);
      const e = 0.5 - Math.cos(Math.PI * t) / 2;
      if (run.set(run.x0 + (run.x - run.x0) * e, run.y0 + (run.y - run.y0) * e)) run.moved = true;
      if (t < 1) {
        wantFrame();
        continue;
      }
      smoothRuns.delete(key);
      if (run.moved) stopped.add(key);
      run.resolve({ interrupted: false });
    }
  };
  // fireScrolls fires the scroll events of what scrolled since the last
  // rendering opportunity, and scrollend at those that stopped.
  const fireScrolls = () => {
    const targets = [...scrolled];
    scrolled.clear();
    for (const t of targets) t.dispatchEvent(new Event('scroll', { bubbles: t.nodeType === 9 }));
    for (const t of targets) if (!smoothRuns.has(t)) stopped.add(t);
    const ends = [...stopped];
    stopped.clear();
    for (const t of ends) t.dispatchEvent(new Event('scrollend', { bubbles: t.nodeType === 9 }));
  };
  // performScroll scrolls the box of key to x, y: at once, or when smooth
  // over the next rendering opportunities. get tells where it is, set
  // moves it. The promise it returns tells when it is there, and whether
  // another scroll interrupted it.
  const performScroll = (key, get, set, x, y, smooth) => {
    const prev = smoothRuns.get(key);
    // A smooth scroll to where one goes already leaves it be.
    if (prev && smooth && prev.x === x && prev.y === y) return new Promise((resolve) => prev.waiters.push(resolve));
    if (prev) {
      smoothRuns.delete(key);
      prev.resolve({ interrupted: true });
    }
    if (!smooth) {
      set(x, y);
      return Promise.resolve({ interrupted: false });
    }
    return new Promise((resolve) => {
      const at = get();
      const waiters = [resolve];
      const done = (r) => waiters.forEach((w) => w(r));
      smoothRuns.set(key, { x0: at[0], y0: at[1], x, y, set, resolve: done, waiters, start: N.now() });
      wantFrame();
    });
  };
  // smoothFor tells whether a scroll of behavior is smooth for the box of
  // element el, by its scroll-behavior when auto.
  const smoothFor = (el, behavior) => behavior === 'smooth' || ((behavior || 'auto') === 'auto' && !!el && cssOf(el, 'scroll-behavior') === 'smooth');
  // scrollViewportTo scrolls the window to x, y, firing scroll events
  // when it moves.
  const scrollViewportTo = (x, y, behavior) => {
    const set = (x, y) => {
      const v = viewport();
      N.scrollTo(finiteOr0(x), finiteOr0(y));
      const w = viewport();
      if (w[2] === v[2] && w[3] === v[3]) return false;
      noteScroll(document);
      return true;
    };
    const get = () => viewport().slice(2);
    return performScroll(document, get, set, finiteOr0(x), finiteOr0(y), smoothFor(document.documentElement, behavior));
  };
  // scrollBoxTo scrolls element el to x, y, as its scroll container.
  const scrollBoxTo = (el, x, y, behavior) => {
    if (!N.boxScroll(el[H])) return Promise.resolve({ interrupted: false });
    const set = (x, y) => {
      const s = N.boxScroll(el[H]);
      if (!s) return false;
      N.scrollBox(el[H], finiteOr0(x), finiteOr0(y));
      const t = N.boxScroll(el[H]);
      if (!t || (t[0] === s[0] && t[1] === s[1])) return false;
      noteScroll(el);
      return true;
    };
    const get = () => {
      const s = N.boxScroll(el[H]);
      return s ? [s[0], s[1]] : [0, 0];
    };
    return performScroll(el, get, set, finiteOr0(x), finiteOr0(y), smoothFor(el, behavior));
  };
  // scrollElementWith scrolls element el as its scroll, scrollTo and
  // scrollBy do with args; by adds to where it is.
  const scrollElementWith = (el, args, by) => {
    const o = scrollOptions(args);
    if (scrollsViewport(el)) {
      const v = viewport();
      let x = o.left === undefined ? (by ? 0 : v[2]) : finiteOr0(o.left);
      let y = o.top === undefined ? (by ? 0 : v[3]) : finiteOr0(o.top);
      if (by) {
        x += v[2];
        y += v[3];
      }
      return scrollViewportTo(x, y, o.behavior);
    }
    const done = Promise.resolve({ interrupted: false });
    if (el.ownerDocument === document && el === rootOfDoc(el)) return done;
    const s = N.boxScroll(el[H]);
    if (!s) return done;
    const z = zoomOf(el);
    let x = o.left === undefined ? (by ? 0 : s[0]) : finiteOr0(o.left) * z;
    let y = o.top === undefined ? (by ? 0 : s[1]) : finiteOr0(o.top) * z;
    if (by) {
      x += s[0];
      y += s[1];
    }
    return scrollBoxTo(el, x, y, o.behavior);
  };
  // alignDelta is how far to scroll along an axis to bring the edges e1,
  // e2 of an element to the edges p1, p2 of a scrollport as align asks:
  // start, end, center or nearest, with start at p2 when reversed.
  const alignDelta = (e1, e2, p1, p2, align, reversed) => {
    if (reversed && align === 'start') align = 'end';
    else if (reversed && align === 'end') align = 'start';
    if (align === 'start') return e1 - p1;
    if (align === 'end') return e2 - p2;
    if (align === 'center') return (e1 + e2) / 2 - (p1 + p2) / 2;
    const es = e2 - e1, ps = p2 - p1;
    if (e1 < p1 && e2 > p2) return 0;
    if ((e1 < p1 && es <= ps) || (e2 > p2 && es > ps)) return reversed ? e2 - p2 : e1 - p1;
    if ((e1 < p1 && es > ps) || (e2 > p2 && es <= ps)) return reversed ? e1 - p1 : e2 - p2;
    return 0;
  };
  // sides returns four lengths of a computed style, as top, right,
  // bottom and left, in px.
  const sidesOf = (el, prop) => ['top', 'right', 'bottom', 'left'].map((s) => parseFloat(cssOf(el, prop + '-' + s)) || 0);
  // axesOf tells of the scrolling box of element c: whether its block
  // axis is horizontal, and whether its inline and block axes start at
  // the right or the bottom.
  const axesOf = (c) => {
    const wm = cssOf(c, 'writing-mode') || 'horizontal-tb', rtl = cssOf(c, 'direction') === 'rtl';
    if (wm === 'horizontal-tb' || wm === 'lr' || wm === 'lr-tb' || wm === 'rl' || wm === 'rl-tb') return { vertical: false, inlineRev: rtl, blockRev: false };
    return { vertical: true, inlineRev: rtl !== (wm === 'sideways-lr'), blockRev: wm === 'vertical-rl' || wm === 'sideways-rl' || wm === 'tb' || wm === 'tb-rl' };
  };
  // scrollIntoViewOf scrolls the scrolling boxes that element el is in,
  // innermost first, and the viewport, to bring it into view. Each box is
  // scrolled to where it brings el when those in it are where they go.
  const scrollIntoViewOf = (el, block, inline, behavior) => {
    const done = { interrupted: false };
    if (!geo(el)) return Promise.resolve(done);
    const margin = sidesOf(el, 'scroll-margin');
    const r = boundingRect(geo(el));
    // Where el will be, as the boxes it is in scroll.
    const t = [r[0] - margin[3], r[1] - margin[0], r[0] + r[2] + margin[1], r[1] + r[3] + margin[2]];
    // A sticky element stuck in a box stays in view, where the padding of
    // its scrollport does not keep it out of: browsers leave that out.
    let sticky = false;
    const deltas = (c, port) => {
      const ax = axesOf(c);
      const pad = sticky ? [0, 0, 0, 0] : sidesOf(c, 'scroll-padding');
      const p = [port[0] + pad[3], port[1] + pad[0], port[2] - pad[1], port[3] - pad[2]];
      const hAlign = ax.vertical ? block : inline, vAlign = ax.vertical ? inline : block;
      const hRev = ax.vertical ? ax.blockRev : ax.inlineRev, vRev = ax.vertical ? ax.inlineRev : ax.blockRev;
      return [alignDelta(t[0], t[2], p[0], p[2], hAlign, hRev), alignDelta(t[1], t[3], p[1], p[3], vAlign, vRev)];
    };
    const moved = (dx, dy) => {
      t[0] -= dx;
      t[2] -= dx;
      t[1] -= dy;
      t[3] -= dy;
    };
    const runs = [];
    const root = rootOfDoc(el);
    let fixed = false;
    let prev = el;
    for (let c = flatParent(el); c && c.nodeType === 1; prev = c, c = flatParent(c)) {
      if (cssOf(prev, 'position') === 'sticky') sticky = true;
      if (c === root || (c.ownerDocument === document && scrollsViewport(c))) continue;
      if (cssOf(c, 'position') === 'fixed') {
        fixed = true;
        break;
      }
      const s = N.boxScroll(c[H]);
      if (!s) continue;
      const b = geo(c);
      if (!b) continue;
      const port = [b.r[0] + b.b[3], b.r[1] + b.b[0], b.r[0] + b.r[2] - b.b[1], b.r[1] + b.r[3] - b.b[2]];
      const d = deltas(c, port);
      const x = Math.max(s[2], Math.min(s[4], s[0] + d[0])), y = Math.max(s[3], Math.min(s[5], s[1] + d[1]));
      moved(x - s[0], y - s[1]);
      runs.push(scrollBoxTo(c, x, y, behavior));
      sticky = false;
    }
    if (!fixed && el.ownerDocument === document && root && cssOf(el, 'position') !== 'fixed') {
      const v = viewport();
      const d = deltas(root, [0, 0, v[0], v[1]]);
      runs.push(scrollViewportTo(v[2] + d[0], v[3] + d[1], behavior));
    }
    return Promise.all(runs).then((rs) => ({ interrupted: rs.some((x) => x.interrupted) }));
  };
  // retarget returns node n retargeted against the root of the tree in
  // scope: the host of the shadow tree it is in, outward.
  const retargetTo = (n, scope) => {
    for (;;) {
      const r = n.getRootNode();
      if (r === scope || !(r instanceof ShadowRoot)) return n;
      let inScope = false;
      for (let x = scope; x; x = x instanceof ShadowRoot ? x.host.getRootNode() : null) if (x === r) inScope = true;
      if (inScope) return n;
      n = r.host;
    }
  };
  // elementsAt returns the elements at x, y in the viewport for scope, a
  // document or a shadow root, as elementsFromPoint.
  const elementsAt = (scope, x, y) => {
    x = Number(x);
    y = Number(y);
    if (!isFinite(x) || !isFinite(y)) throw new TypeError('the coordinates are not finiteOr0 numbers');
    const doc = scope.nodeType === 9 ? scope : scope.ownerDocument;
    if (doc !== document) return [];
    const v = viewport();
    if (x < 0 || y < 0 || x > v[0] || y > v[1]) return [];
    const out = [];
    for (const e of N.elementsAt(x, y)) {
      const t = retargetTo(e, scope);
      if (t && t.nodeType === 1 && t.isConnected && out[out.length - 1] !== t && !out.includes(t)) out.push(t);
    }
    const root = doc.documentElement;
    if (root && !out.includes(root) && scope.nodeType === 9 && cssOf(root, 'pointer-events') !== 'none') out.push(root);
    return out;
  };
  // effectiveZoom is the product of the zooms of element el and its
  // ancestors in the flat tree, 1 when it has no box.
  const effectiveZoom = (el) => {
    return geo(el) ? zoomOf(el) : 1;
  };
  // checkVisibilityOf is checkVisibility of element el with options o.
  const checkVisibilityOf = (el, o) => {
    if (el.ownerDocument !== document || !el.isConnected) return false;
    // An option of a list box shows with the list box.
    let shown = el;
    if (isHTML(el, 'option', 'optgroup')) {
      for (let a = el; a && a.nodeType === 1; a = a.parentElement) {
        if (cssOf(a, 'display') === 'none') return false;
        if (isHTML(a, 'select')) {
          shown = a;
          break;
        }
      }
    }
    if (!geo(shown)) return false;
    const opacity = o.checkOpacity || o.opacityProperty;
    for (let a = flatParent(el); a && a.nodeType === 1; a = flatParent(a)) {
      if (cssOf(a, 'content-visibility') === 'hidden') return false;
      if (opacity && cssOf(a, 'opacity') === '0') return false;
      if (o.contentVisibilityAuto && cssOf(a, 'content-visibility') === 'auto') {
        const b = geo(a), v = viewport();
        if (!b) return false;
        // Not relevant to the user: away from the viewport by more than
        // half of it.
        const r = b.r;
        if (r[1] + r[3] < -v[1] / 2 || r[1] > v[1] * 1.5 || r[0] + r[2] < -v[0] / 2 || r[0] > v[0] * 1.5) return false;
      }
    }
    if (opacity && cssOf(el, 'opacity') === '0') return false;
    if ((o.checkVisibilityCSS || o.visibilityProperty) && cssOf(el, 'visibility') !== 'visible') return false;
    return true;
  };
  // rangeRects returns the border boxes of the elements that range r
  // selects whose parents it does not select, as arrays. The boxes of
  // the text it selects are not known.
  const rangeRects = (r) => {
    const out = [];
    const doc = r.startContainer.ownerDocument || r.startContainer;
    if (doc !== document || r.collapsed) return out;
    const selected = (n) => {
      const p = n.parentNode;
      const i = Array.prototype.indexOf.call(p.childNodes, n);
      return r.comparePoint(p, i) === 0 && r.comparePoint(p, i + 1) === 0;
    };
    const walk = (n) => {
      for (let c = n.firstChild; c; c = c.nextSibling) {
        if (c.nodeType === 1 && selected(c)) {
          const b = geo(c);
          if (b) out.push(...b.f);
        } else walk(c);
      }
    };
    walk(r.commonAncestorContainer);
    return out;
  };

  // The prefix and the local name of an element: only those that
  // createElementNS made have a prefix, kept in the name.
  const nameParts = (el) => {
    const n = N.name(el[H]);
    const i = n.indexOf(':');
    return i > 0 && N.hasPrefix(el[H]) ? [n.slice(0, i), n.slice(i + 1)] : [null, n];
  };
  // ---- Attr and NamedNodeMap ----
  // An Attr of an element reads and writes the attribute; one that is not
  // keeps its value. The Attrs of an element are kept by namespace and
  // local name, so that the same attribute gives the same object.
  const AS = Symbol('attr'), AK = Symbol('attrs'), NK = Symbol('attributes');
  const nsArg = (ns) => (ns === null || ns === undefined ? '' : String(ns));
  const validAttrName = (k) => k !== '' && !/[\0\t\n\f\r />=]/.test(k);
  // attrName is the name that getAttribute looks for on el.
  const attrName = (el, k) => (el.namespaceURI === XHTML && el.ownerDocument && N.docHTML(el.ownerDocument[H]) ? asciiLower(k) : k);
  // htmlTag is the tag name of an HTML element in uppercase, whatever its
  // document, or '' for other elements.
  const htmlTag = (e) => (e.namespaceURI === XHTML ? asciiUpper(e.localName) : '');
  const asciiUpper = (k) => k.replace(/[a-z]+/g, (c) => c.toUpperCase());
  const asciiLower = (k) => k.replace(/[A-Z]+/g, (c) => c.toLowerCase());
  const attrCache = (el) => cache(el, AK, () => new Map());
  const newAttr = (st) => {
    const a = Object.create(Attr.prototype);
    hidden(a, AS, st);
    return realmsOn ? inRealmOf(st.doc || st.el, a) : a;
  };
  // attrNode returns the Attr of el for an entry of N.attrs.
  const attrNode = (el, p) => {
    const m = attrCache(el), key = (p[2] || '') + ' ' + p[4];
    let a = m.get(key);
    if (!a || a[AS].el !== el) {
      a = newAttr({ el, ns: p[2], prefix: p[3], local: p[4], value: p[1], doc: null });
      m.set(key, a);
    }
    return a;
  };
  // detachAttr takes the Attr of an attribute that goes away from el.
  const detachAttr = (el, ns, local, value) => {
    const m = attrCache(el), key = (ns || '') + ' ' + local;
    const a = m.get(key);
    if (a) {
      a[AS].doc = el.ownerDocument;
      a[AS].el = null;
      a[AS].value = value;
      m.delete(key);
    }
  };
  class Attr extends Node {
    get nodeType() {
      return 2;
    }
    get nodeName() {
      return this.name;
    }
    get name() {
      const st = this[AS];
      return st.prefix ? st.prefix + ':' + st.local : st.local;
    }
    get localName() {
      return this[AS].local;
    }
    get prefix() {
      return this[AS].prefix || null;
    }
    get namespaceURI() {
      return this[AS].ns || null;
    }
    get ownerElement() {
      const st = this[AS];
      if (st.el && st.el.getAttributeNS(st.ns, st.local) === null) detachAttr(st.el, st.ns, st.local, st.value);
      return st.el;
    }
    get value() {
      const st = this[AS];
      if (this.ownerElement) return st.el.getAttributeNS(st.ns, st.local);
      return st.value;
    }
    set value(v) {
      const st = this[AS];
      st.value = String(v);
      if (this.ownerElement) N.setAttrNS(st.el[H], st.ns || '', st.local, st.value, true, st.prefix || '');
    }
    get nodeValue() {
      return this.value;
    }
    set nodeValue(v) {
      this.value = v === null ? '' : v;
    }
    get textContent() {
      return this.value;
    }
    set textContent(v) {
      this.value = v === null ? '' : v;
    }
    get specified() {
      return true;
    }
    get ownerDocument() {
      const st = this[AS];
      return st.el ? st.el.ownerDocument : st.doc || document;
    }
    get parentNode() {
      return null;
    }
    get parentElement() {
      return null;
    }
    get childNodes() {
      return list([]);
    }
    get firstChild() {
      return null;
    }
    get lastChild() {
      return null;
    }
    get nextSibling() {
      return null;
    }
    get previousSibling() {
      return null;
    }
    get isConnected() {
      return false;
    }
    hasChildNodes() {
      return false;
    }
    cloneNode() {
      const st = this[AS];
      return newAttr({ el: null, ns: st.ns, prefix: st.prefix, local: st.local, value: this.value, doc: this.ownerDocument });
    }
    isEqualNode(o) {
      return !!o && o.nodeType === 2 && o.namespaceURI === this.namespaceURI && o.localName === this.localName && o.value === this.value;
    }
    getRootNode() {
      return this;
    }
    contains(o) {
      return o === this;
    }
    appendChild() {
      throw new DOMException('an attribute cannot have children', 'HierarchyRequestError');
    }
    insertBefore() {
      throw new DOMException('an attribute cannot have children', 'HierarchyRequestError');
    }
  }
  class NamedNodeMap {
    get length() {
      return N.attrs(this[AS][H]).length;
    }
    item(i) {
      const p = N.attrs(this[AS][H])[i >>> 0];
      return p ? attrNode(this[AS], p) : null;
    }
    getNamedItem(k) {
      return this[AS].getAttributeNode(k);
    }
    getNamedItemNS(ns, k) {
      return this[AS].getAttributeNodeNS(ns, k);
    }
    setNamedItem(a) {
      return this[AS].setAttributeNode(a);
    }
    setNamedItemNS(a) {
      return this[AS].setAttributeNode(a);
    }
    removeNamedItem(k) {
      const a = this[AS].getAttributeNode(k);
      if (!a) throw new DOMException('there is no such attribute', 'NotFoundError');
      return this[AS].removeAttributeNode(a);
    }
    removeNamedItemNS(ns, k) {
      const a = this[AS].getAttributeNodeNS(ns, k);
      if (!a) throw new DOMException('there is no such attribute', 'NotFoundError');
      return this[AS].removeAttributeNode(a);
    }
    *[Symbol.iterator]() {
      for (let i = 0; i < this.length; i++) yield this.item(i);
    }
  }
  const namedNodeMap = (el) => {
    const m = Object.create(NamedNodeMap.prototype);
    hidden(m, AS, el);
    const index = (k) => typeof k === 'string' && /^(0|[1-9]\d*)$/.test(k);
    // The supported property names: the qualified names, without those
    // with ASCII upper case on an HTML element in an HTML document.
    const names = () => {
      let out = [...new Set(N.attrs(el[H]).map((p) => p[0]))];
      const doc = el.ownerDocument;
      if (el.namespaceURI === 'http://www.w3.org/1999/xhtml' && doc && doc.contentType === 'text/html') out = out.filter((k) => !/[A-Z]/.test(k));
      return out;
    };
    const named = (t, k) => typeof k === 'string' && !(k in NamedNodeMap.prototype) && names().includes(k);
    return new Proxy(m, {
      get(t, k, r) {
        if (index(k)) return t.item(+k) || undefined;
        if (named(t, k)) return t.getNamedItem(k);
        return Reflect.get(t, k, r);
      },
      has(t, k) {
        if (index(k)) return +k < t.length;
        return named(t, k) || k in t;
      },
      ownKeys(t) {
        const keys = N.attrs(el[H]).map((p, i) => String(i));
        return keys.concat(names(), Reflect.ownKeys(t));
      },
      getOwnPropertyDescriptor(t, k) {
        if (index(k) && +k < t.length) return { value: t.item(+k), enumerable: true, configurable: true, writable: false };
        if (named(t, k)) return { value: t.getNamedItem(k), enumerable: false, configurable: true, writable: false };
        return Reflect.getOwnPropertyDescriptor(t, k);
      },
    });
  };
  Object.assign(g, { Attr, NamedNodeMap, NodeList, HTMLCollection });

  class Element extends Node {
    get tagName() {
      const n = N.name(this[H]);
      return N.ns(this[H]) === XHTML && N.docType(this[H]) === 'text/html' ? asciiUpper(n) : n;
    }
    get localName() {
      return nameParts(this)[1];
    }
    get namespaceURI() {
      return N.ns(this[H]);
    }
    get prefix() {
      return nameParts(this)[0];
    }
    get id() {
      return this.getAttribute('id') || '';
    }
    set id(v) {
      this.setAttribute('id', v);
    }
    get className() {
      return this.getAttribute('class') || '';
    }
    set className(v) {
      this.setAttribute('class', v);
    }
    get classList() {
      return cache(this, CK, (el) => new DOMTokenList(el, 'class'));
    }
    set classList(v) {
      this.setAttribute('class', v);
    }
    get slot() {
      return this.getAttributeNS(null, 'slot') || '';
    }
    set slot(v) {
      this.setAttributeNS(null, 'slot', v);
    }
    getAttribute(k) {
      return N.getAttr(this[H], String(k));
    }
    getAttributeNS(ns, k) {
      return N.getAttrNS(this[H], nsArg(ns), String(k));
    }
    setAttribute(k, v) {
      N.setAttr(this[H], String(k), String(v));
    }
    setAttributeNS(ns, k, v) {
      N.setAttrNS(this[H], nsArg(ns), String(k), String(v));
    }
    removeAttribute(k) {
      const a = N.attrs(this[H]).find((p) => p[0] === attrName(this, String(k)));
      if (a) detachAttr(this, a[2], a[4], a[1]);
      N.removeAttr(this[H], String(k));
    }
    removeAttributeNS(ns, k) {
      const v = this.getAttributeNS(ns, k);
      if (v !== null) detachAttr(this, nsArg(ns) || null, String(k), v);
      N.removeAttrNS(this[H], nsArg(ns), String(k));
    }
    hasAttribute(k) {
      return N.getAttr(this[H], String(k)) !== null;
    }
    hasAttributeNS(ns, k) {
      return N.getAttrNS(this[H], nsArg(ns), String(k)) !== null;
    }
    hasAttributes() {
      return N.attrs(this[H]).length > 0;
    }
    getAttributeNames() {
      return N.attrs(this[H]).map((a) => a[0]);
    }
    toggleAttribute(k, force) {
      k = String(k);
      if (!validAttrName(k)) throw new DOMException("'" + k + "' is not a valid attribute name", 'InvalidCharacterError');
      const has = this.hasAttribute(k);
      if (has && force !== true) {
        this.removeAttribute(k);
        return false;
      }
      if (!has && force !== false) {
        this.setAttribute(k, '');
        return true;
      }
      return has;
    }
    get attributes() {
      return cache(this, NK, namedNodeMap);
    }
    getAttributeNode(k) {
      const a = N.attrs(this[H]).find((p) => p[0] === attrName(this, String(k)));
      return a ? attrNode(this, a) : null;
    }
    getAttributeNodeNS(ns, k) {
      ns = nsArg(ns);
      k = String(k);
      const a = N.attrs(this[H]).find((p) => (p[2] || '') === ns && p[4] === k);
      return a ? attrNode(this, a) : null;
    }
    setAttributeNode(attr) {
      if (!(isA(attr, Attr))) throw new TypeError('not an Attr');
      const st = attr[AS];
      if (st.el && st.el !== this) throw new DOMException('the attribute is in use', 'InUseAttributeError');
      const old = this.getAttributeNodeNS(st.ns, st.local);
      if (old === attr) return attr;
      if (old) detachAttr(this, st.ns, st.local, old.value);
      N.setAttrNS(this[H], st.ns || '', st.local, st.value, true, st.prefix || '');
      st.el = this;
      attrCache(this).set((st.ns || '') + ' ' + st.local, attr);
      return old;
    }
    setAttributeNodeNS(attr) {
      return this.setAttributeNode(attr);
    }
    removeAttributeNode(attr) {
      if (!(isA(attr, Attr)) || attr[AS].el !== this) throw new DOMException('the attribute is not of the element', 'NotFoundError');
      const st = attr[AS];
      const v = this.getAttributeNS(st.ns, st.local);
      if (v === null) throw new DOMException('the attribute is not of the element', 'NotFoundError');
      detachAttr(this, st.ns, st.local, v);
      N.removeAttrNS(this[H], st.ns || '', st.local);
      return attr;
    }
    get innerHTML() {
      return N.innerHTML(this[H]);
    }
    set innerHTML(v) {
      for (const k of N.setInnerHTML(this[H], v === null ? '' : String(v))) ceCloned(k);
    }
    get outerHTML() {
      return N.outerHTML(this[H]);
    }
    set outerHTML(v) {
      for (const k of N.setOuterHTML(this[H], v === null ? '' : String(v)) || []) ceCloned(k);
    }
    insertAdjacentHTML(where, html) {
      for (const k of N.insertHTML(this[H], String(where), String(html))) ceCloned(k);
    }
    insertAdjacentElement(where, el) {
      if (!isA(el, Element)) throw new TypeError('insertAdjacentElement needs an element');
      return insertAdjacent(this, where, el);
    }
    insertAdjacentText(where, text) {
      insertAdjacent(this, where, (this.ownerDocument || document).createTextNode(text));
    }
    attachShadow(init) {
      needArgs(arguments, 1);
      if (init === null || (typeof init !== 'object' && typeof init !== 'function')) throw new TypeError('attachShadow needs a ShadowRootInit');
      const mode = init.mode;
      if (mode === undefined) throw new TypeError('the ShadowRootInit has no mode');
      if (String(mode) !== 'open' && String(mode) !== 'closed') throw new TypeError("'" + String(mode) + "' is not a shadow root mode");
      const opts = {
        delegatesFocus: !!init.delegatesFocus,
        slotAssignment: init.slotAssignment === undefined ? 'named' : String(init.slotAssignment),
        clonable: !!init.clonable,
        serializable: !!init.serializable,
      };
      if (opts.slotAssignment !== 'named' && opts.slotAssignment !== 'manual') throw new TypeError("'" + opts.slotAssignment + "' is not a slot assignment");
      const name = this.localName;
      if (this.namespaceURI !== XHTML || !(shadowHostNames.has(name) || validCustomName(name))) throw new DOMException('a ' + name + ' element cannot have a shadow root', 'NotSupportedError');
      const old = N.shadowRoot(this[H]);
      if (old) {
        if (!shadowOptions.has(old) && old.mode === String(mode)) {
          // A declarative one, which the script takes over.
          old.replaceChildren();
          shadowOptions.set(old, opts);
          return old;
        }
        throw new DOMException('the element has a shadow root already', 'NotSupportedError');
      }
      const root = N.attachShadow(this[H], String(mode));
      shadowOptions.set(root, opts);
      return root;
    }
    get shadowRoot() {
      const r = N.shadowRoot(this[H]);
      return r && r.mode === 'open' ? r : null;
    }
    get assignedSlot() {
      const s = assignedSlotOf(this);
      return s && unclosed(s, this) ? s : null;
    }
    matches(s) {
      needArgs(arguments, 1);
      return N.matches(this[H], String(s));
    }
    webkitMatchesSelector(s) {
      needArgs(arguments, 1);
      return this.matches(s);
    }
    msMatchesSelector(s) {
      return this.matches(s);
    }
    closest(s) {
      needArgs(arguments, 1);
      return N.closest(this[H], String(s));
    }
    get nextElementSibling() {
      return elementSibling(this, true);
    }
    get previousElementSibling() {
      return elementSibling(this, false);
    }
    getBoundingClientRect() {
      const b = geo(this);
      return b ? domRect(boundingRect(b)) : new DOMRect(0, 0, 0, 0);
    }
    getClientRects() {
      const b = geo(this);
      return rectList(b ? b.f.map(domRect) : []);
    }
    scrollIntoView(arg) {
      let block = 'start', inline = 'nearest';
      if (arg === false) block = 'end';
      else if (arg !== null && typeof arg === 'object') {
        const ok = ['start', 'center', 'end', 'nearest'];
        if (arg.block !== undefined) block = String(arg.block);
        if (arg.inline !== undefined) inline = String(arg.inline);
        if (!ok.includes(block) || !ok.includes(inline)) throw new TypeError('the alignment is not a ScrollLogicalPosition');
        if (arg.behavior !== undefined && !['auto', 'instant', 'smooth'].includes(String(arg.behavior))) throw new TypeError('the behavior is not a ScrollBehavior');
      }
      return scrollIntoViewOf(this, block, inline, arg !== null && typeof arg === 'object' ? arg.behavior : undefined);
    }
    scrollTo(...args) {
      return scrollElementWith(this, args, false);
    }
    scrollBy(...args) {
      return scrollElementWith(this, args, true);
    }
    scroll(...args) {
      return scrollElementWith(this, args, false);
    }
    get scrollTop() {
      return scrollPos(this, 1);
    }
    set scrollTop(v) {
      scrollElementWith(this, [{ top: v }], false);
    }
    get scrollLeft() {
      return scrollPos(this, 0);
    }
    set scrollLeft(v) {
      scrollElementWith(this, [{ left: v }], false);
    }
    get clientWidth() {
      return clientSize(this, 0);
    }
    get clientHeight() {
      return clientSize(this, 1);
    }
    get clientTop() {
      return clientEdge(this, 1);
    }
    get clientLeft() {
      return clientEdge(this, 0);
    }
    get currentCSSZoom() {
      return effectiveZoom(this);
    }
    checkVisibility(options) {
      return checkVisibilityOf(this, options || {});
    }
    get scrollWidth() {
      return scrollSize(this, 0);
    }
    get scrollHeight() {
      return scrollSize(this, 1);
    }
    animate() {
      const a = { finished: Promise.resolve(), cancel() {}, play() {}, pause() {}, finish() {}, onfinish: null };
      g.setTimeout(() => a.onfinish && a.onfinish(), 0);
      return a;
    }
    getAnimations() {
      return [];
    }
    releasePointerCapture() {}
    setPointerCapture() {}
    hasPointerCapture() {
      return false;
    }
  }
  mixin(Element, parentNode, childNode);
  g.Element = Element;

  // reflect makes properties that stand for attributes.
  const reflect = (cls, names, kind) => {
    for (const name of names) {
      const attr = name.toLowerCase().replace(/^htmlfor$/, 'for').replace(/^classname$/, 'class').replace(/^accesskey$/, 'accesskey');
      if (kind === 'bool') {
        def(cls.prototype, name, function () {
          return this.hasAttributeNS(null, attr);
        }, function (v) {
          if (v) this.setAttributeNS(null, attr, '');
          else this.removeAttributeNS(null, attr);
        });
      } else if (kind === 'url') {
        def(cls.prototype, name, function () {
          const v = this.getAttributeNS(null, attr);
          if (v === null) return '';
          const r = N.resolveIn(h(this), v);
          return r === null ? v : r;
        }, function (v) {
          this.setAttributeNS(null, attr, v);
        });
      } else if (kind === 'double') {
        def(cls.prototype, name, function () {
          const v = parseFloat(this.getAttributeNS(null, attr));
          return isFinite(v) ? v : 0;
        }, function (v) {
          v = Number(v);
          if (!isFinite(v)) throw new TypeError('the value is not a finite number');
          this.setAttributeNS(null, attr, String(v));
        });
      } else if (kind === 'int') {
        def(cls.prototype, name, function () {
          const v = parseInt(this.getAttributeNS(null, attr), 10);
          return isNaN(v) ? 0 : v;
        }, function (v) {
          this.setAttributeNS(null, attr, String(Math.trunc(v)));
        });
      } else {
        def(cls.prototype, name, function () {
          const v = this.getAttributeNS(null, attr);
          return v === null ? '' : v;
        }, function (v) {
          this.setAttributeNS(null, attr, v);
        });
      }
    }
  };

  // reflectEnum makes a property that stands for an enumerated attribute:
  // one of values, in lower case, or missing when the attribute is not
  // there and invalid when it is not one of them. A missing value of null
  // makes the property nullable.
  const reflectEnum = (cls, name, values, missing, invalid) => {
    const attr = name.toLowerCase();
    def(cls.prototype, name, function () {
      const v = this.getAttributeNS(null, attr);
      if (v === null) return missing;
      const l = v.replace(/[A-Z]/g, (c) => c.toLowerCase());
      return values.includes(l) ? l : invalid;
    }, function (v) {
      if (v === null && missing === null) this.removeAttributeNS(null, attr);
      else this.setAttributeNS(null, attr, v);
    });
  };
  const referrerPolicies = ['', 'no-referrer', 'no-referrer-when-downgrade', 'same-origin', 'origin', 'strict-origin',
    'origin-when-cross-origin', 'strict-origin-when-cross-origin', 'unsafe-url'];

  // The ARIA attributes, which Element reflects: strings and elements.
  const ariaNames = ['role', 'ariaActiveDescendantElement', 'ariaAtomic', 'ariaAutoComplete', 'ariaBrailleLabel', 'ariaBrailleRoleDescription', 'ariaBusy',
    'ariaChecked', 'ariaColCount', 'ariaColIndex', 'ariaColIndexText', 'ariaColSpan', 'ariaControlsElements', 'ariaCurrent', 'ariaDescribedByElements',
    'ariaDescription', 'ariaDetailsElements', 'ariaDisabled', 'ariaErrorMessageElements', 'ariaExpanded', 'ariaFlowToElements', 'ariaHasPopup',
    'ariaHidden', 'ariaInvalid', 'ariaKeyShortcuts', 'ariaLabel', 'ariaLabelledByElements', 'ariaLevel', 'ariaLive', 'ariaModal', 'ariaMultiLine',
    'ariaMultiSelectable', 'ariaOrientation', 'ariaOwnsElements', 'ariaPlaceholder', 'ariaPosInSet', 'ariaPressed', 'ariaReadOnly', 'ariaRelevant',
    'ariaRequired', 'ariaRoleDescription', 'ariaRowCount', 'ariaRowIndex', 'ariaRowIndexText', 'ariaRowSpan', 'ariaSelected', 'ariaSetSize', 'ariaSort',
    'ariaValueMax', 'ariaValueMin', 'ariaValueNow', 'ariaValueText'];
  {
    const refs = new WeakMap(); // the elements that scripts set, by element
    for (const k of ariaNames) {
      const many = /Elements$/.test(k);
      const attr = k === 'role' ? 'role' : 'aria-' + k.slice(4).replace(/Elements?$/, '').toLowerCase();
      if (!/Elements?$/.test(k)) {
        def(Element.prototype, k, function () {
          return this.getAttribute(attr);
        }, function (v) {
          if (v === null || v === undefined) this.removeAttribute(attr);
          else this.setAttribute(attr, v);
        });
        continue;
      }
      def(Element.prototype, k, function () {
        const set = refs.get(this);
        if (set && k in set) {
          // Those in the tree of the element, as there are no shadow trees.
          const root = this.getRootNode();
          const ok = (e) => e.getRootNode() === root;
          if (!many) return set[k] && ok(set[k]) ? set[k] : null;
          return Object.freeze(set[k].filter(ok));
        }
        const v = this.getAttribute(attr);
        if (v === null) return null;
        const root = this.getRootNode();
        const byId = (id) => (root.getElementById ? root.getElementById(id) : root.querySelector && root.querySelector('#' + CSS.escape(id)));
        if (!many) return byId(v.trim()) || null;
        const out = v.split(/[ \t\n\f\r]+/).filter((id) => id !== '').map(byId).filter((e) => e);
        return Object.freeze(out);
      }, function (v) {
        let set = refs.get(this);
        if (v === null || v === undefined) {
          if (set) delete set[k];
          this.removeAttribute(attr);
          return;
        }
        if (!set) refs.set(this, (set = {}));
        set[k] = many ? Array.from(v) : v;
        this.setAttribute(attr, '');
      });
    }
  }

  const clicking = new WeakSet(); // the elements whose click() runs
  class HTMLElement extends Element {
    constructor() {
      // The HTML element constructors make custom elements, see below.
      return htmlConstruct(new.target);
    }
    get style() {
      return cache(this, SK, styleOf);
    }
    set style(v) {
      this.style.cssText = v; // [PutForwards=cssText]
    }
    get dataset() {
      return cache(this, DK, datasetOf);
    }
    get innerText() {
      return this.textContent;
    }
    set innerText(v) {
      this.textContent = v;
    }
    get outerText() {
      return this.textContent;
    }
    set outerText(v) {
      if (!this.parentNode) throw new DOMException('the element has no parent', 'NoModificationAllowedError');
      this.replaceWith(document.createTextNode(String(v)));
    }
    get tabIndex() {
      const v = parseInt(this.getAttribute('tabindex'), 10);
      return isNaN(v) ? (/^(A|BUTTON|INPUT|SELECT|TEXTAREA)$/.test(htmlTag(this)) ? 0 : -1) : v;
    }
    set tabIndex(v) {
      this.setAttribute('tabindex', String(v));
    }
    get offsetParent() {
      return offsetParentOf(this);
    }
    get offsetTop() {
      return offsetOf(this, 1);
    }
    get offsetLeft() {
      return offsetOf(this, 0);
    }
    get offsetWidth() {
      return offsetSize(this, 0);
    }
    get offsetHeight() {
      return offsetSize(this, 1);
    }
    get isContentEditable() {
      return false;
    }
    focus() {
      if (active === this) return;
      const old = active;
      // The related targets are of the same document only.
      const same = old && old.ownerDocument === this.ownerDocument;
      if (old) {
        __dispatch(old, 'blur', { relatedTarget: same ? this : null });
        __dispatch(old, 'focusout', { relatedTarget: same ? this : null });
      }
      active = this;
      N.focus(this[H]);
      __dispatch(this, 'focus', { relatedTarget: same ? old : null });
      __dispatch(this, 'focusin', { relatedTarget: same ? old : null });
    }
    blur() {
      if (active !== this) return;
      active = null;
      N.focus(null);
      __dispatch(this, 'blur');
      __dispatch(this, 'focusout');
    }
    click() {
      // A form control that is disabled, or one that is being clicked.
      if (isHTML(this, 'button', 'input', 'select', 'textarea', 'fieldset') && this.disabled) return;
      if (clicking.has(this)) return;
      clicking.add(this);
      try {
        dispatch(this, new PointerEvent('click', { bubbles: true, cancelable: true, composed: true, view: g, pointerId: -1 }));
      } finally {
        clicking.delete(this);
      }
    }
    attachInternals() {
      return { setFormValue() {}, setValidity() {}, states: new Set() };
    }
  }
  reflect(HTMLElement, ['title', 'lang', 'dir', 'accessKey', 'autocapitalize', 'enterKeyHint', 'inputMode', 'nonce', 'popover']);
  reflect(HTMLElement, ['hidden', 'inert', 'autofocus'], 'bool');
  // Enumerated attributes, true or false.
  for (const [k, yes, no] of [['draggable', 'true', 'false'], ['spellcheck', 'true', 'false'], ['translate', 'yes', 'no']]) {
    def(HTMLElement.prototype, k, function () {
      const v = this.getAttribute(k);
      if (v !== null && asciiLower(v) === yes) return true;
      if (v !== null && asciiLower(v) === no) return false;
      if (k === 'draggable') return /^(IMG|A)$/.test(htmlTag(this)) && (htmlTag(this) === 'IMG' || this.hasAttribute('href'));
      if (k === 'spellcheck') return true;
      const p = this.parentElement;
      return isA(p, HTMLElement) ? p.translate : true;
    }, function (v) {
      this.setAttribute(k, v ? yes : no);
    });
  }
  def(HTMLElement.prototype, 'contentEditable', function () {
    const v = this.getAttribute('contenteditable');
    if (v === null) return 'inherit';
    const l = asciiLower(v);
    return l === '' || l === 'true' ? 'true' : l === 'false' ? 'false' : l === 'plaintext-only' ? 'plaintext-only' : 'inherit';
  }, function (v) {
    const l = asciiLower(String(v));
    if (l === 'inherit') this.removeAttribute('contenteditable');
    else if (l === 'true' || l === 'false' || l === 'plaintext-only') this.setAttribute('contenteditable', l);
    else throw new DOMException("'" + v + "' is not a value of contentEditable", 'SyntaxError');
  });
  defineHandlers(HTMLElement.prototype, globalHandlers);
  g.HTMLElement = HTMLElement;
  reflect(Element, ['slot']);

  // Activation behavior, see dispatch: what a click does after its
  // event, unless a handler cancelled it. Checkboxes and radio buttons
  // change before the event, and back when it is cancelled.
  // isHTML tells that el is an HTML element with one of the local names.
  const isHTML = (el, ...names) => el !== null && el !== undefined && el[H] !== undefined && el.nodeType === 1 && el.namespaceURI === XHTML && names.indexOf(el.localName) >= 0;
  const checkable = (el) => isHTML(el, 'input') && /^(checkbox|radio)$/i.test(el.type);
  const hasActivation = (el) => isHTML(el, 'a', 'area', 'input', 'button', 'label', 'summary');
  // preActivate returns what canceledActivation needs to undo.
  const preActivate = (el) => {
    if (!checkable(el)) return null;
    const was = { checked: el.checked, others: [], indeterminate: el.indeterminate };
    if (el.type.toLowerCase() === 'checkbox') {
      N.setChecked(el[H], !was.checked);
      indeterminate.set(el, false);
    }
    else {
      if (el.name && !el.checked) {
        // The radio button of the group that was checked.
        const root = el.getRootNode();
        const all = root.querySelectorAll ? root.querySelectorAll('input') : [];
        for (const o of all) if (o !== el && o.checked && /^radio$/i.test(o.type) && o.name === el.name && o.form === el.form) was.others.push(o);
      }
      N.setChecked(el[H], true);
    }
    return was;
  };
  const canceledActivation = (el, was) => {
    if (was === null) return;
    N.setChecked(el[H], was.checked);
    if (el.type.toLowerCase() === 'checkbox') indeterminate.set(el, was.indeterminate);
    for (const o of was.others) N.setChecked(o[H], true);
  };
  const interactive = (el) =>
    isHTML(el, 'a') ? el.hasAttribute('href') : isHTML(el, 'input') ? !/^hidden$/i.test(el.type) : isHTML(el, 'button', 'select', 'textarea', 'label', 'iframe', 'embed', 'details');
  const activationBehavior = (el, ev, was) => {
    if (isHTML(el, 'a', 'area')) {
      if (el.hasAttribute('href')) follow(el);
    } else if (checkable(el)) {
      if (el.isConnected && was !== null && (el.checked !== was.checked || was.others.length)) {
        fireEvent(el, new InputEvent('input', { bubbles: true, composed: true }));
        fireEvent(el, new Event('change', { bubbles: true }));
      }
    } else if (isHTML(el, 'input', 'button')) {
      const type = (el.type || '').toLowerCase();
      if (el.disabled) return;
      if (type === 'submit' || type === 'image') {
        if (el.form && el.isConnected) el.form.requestSubmit(el);
      } else if (type === 'reset') {
        if (el.form && el.isConnected) el.form.reset();
      }
    } else if (isHTML(el, 'label')) {
      // Nothing when the click is on the control or other interactive
      // content in the label.
      for (let n = ev.target; n && n !== el; n = n.parentNode) if (n.nodeType === 1 && interactive(n)) return;
      const c = el.control;
      if (c && c !== ev.target) c.click();
    } else if (isHTML(el, 'summary')) {
      const d = el.parentNode;
      if (!isHTML(d, 'details')) return;
      let first = null;
      for (let k = d.firstElementChild; k; k = k.nextElementSibling) if (isHTML(k, 'summary')) { first = k; break; }
      if (first !== el) return;
      if (d.hasAttribute('open')) d.removeAttribute('open');
      else d.setAttribute('open', '');
      const open = d.hasAttribute('open');
      g.setTimeout(() => fireEvent(d, new ToggleEvent('toggle', { oldState: open ? 'closed' : 'open', newState: open ? 'open' : 'closed' })), 0);
    }
  };
  const fireEvent = (t, ev) => {
    ev._trusted = true;
    return dispatch(t, ev);
  };
  const follow = (a) => {
    const href = a.href;
    const u = N.parseURL(href);
    if (u === null) return;
    if (u.protocol === 'javascript:') {
      // The script of the URL runs in a task of its own.
      const src = N.percentDecode(u.href.slice(11));
      g.setTimeout(() => {
        try {
          (0, eval)(src);
        } catch (e) {
          report(e);
        }
      }, 0);
      return;
    }
    if (/^_blank$/i.test(a.target)) N.open(href);
    else navigate(href, false);
  };

  // urlParts gives an element or location the parts of a URL.
  const urlParts = (proto, getURL, setURL) => {
    const part = (k) =>
      function () {
        const p = N.parseURL(getURL.call(this));
        return p ? p[k] : k === 'protocol' ? ':' : '';
      };
    def(proto, 'origin', function () {
      return originOf(getURL.call(this));
    });
    for (const k of ['protocol', 'host', 'hostname', 'port', 'pathname', 'search', 'hash', 'username', 'password']) {
      def(proto, k, part(k), function (v) {
        const r = N.urlSet(getURL.call(this), k, usv(v));
        if (r !== null) setURL.call(this, r.href);
      });
    }
  };
  const originOf = (u) => {
    const p = N.parseURL(u);
    return p ? p.origin : 'null';
  };

  class HTMLAnchorElement extends HTMLElement {
    toString() {
      return this.href;
    }
    get text() {
      return this.textContent;
    }
    set text(v) {
      this.textContent = v;
    }
    get relList() {
      return cache(this, 'relList', (el) => new DOMTokenList(el, 'rel'));
    }
  }
  reflect(HTMLAnchorElement, ['href'], 'url');
  reflect(HTMLAnchorElement, ['target', 'rel', 'download', 'hreflang', 'type', 'referrerPolicy', 'ping', 'shape', 'coords', 'alt']);
  urlParts(HTMLAnchorElement.prototype, function () {
    return this.href;
  }, function (v) {
    this.setAttribute('href', v);
  });

  class HTMLImageElement extends HTMLElement {
    get x() {
      const b = geo(this);
      return b ? Math.round(b.w[0][0] + viewport()[2]) : 0;
    }
    get y() {
      const b = geo(this);
      return b ? Math.round(b.w[0][1] + viewport()[3]) : 0;
    }
    get complete() {
      return true;
    }
    get naturalWidth() {
      return 0;
    }
    get naturalHeight() {
      return 0;
    }
    get width() {
      const v = parseInt(this.getAttribute('width'), 10);
      return isNaN(v) ? Math.round(rectOf(this).width) : v;
    }
    set width(v) {
      this.setAttribute('width', String(v));
    }
    get height() {
      const v = parseInt(this.getAttribute('height'), 10);
      return isNaN(v) ? Math.round(rectOf(this).height) : v;
    }
    set height(v) {
      this.setAttribute('height', String(v));
    }
    get currentSrc() {
      return this.src;
    }
    decode() {
      return Promise.resolve();
    }
  }
  reflect(HTMLImageElement, ['src'], 'url');
  reflect(HTMLImageElement, ['alt', 'srcset', 'sizes', 'crossOrigin', 'useMap', 'loading', 'decoding', 'referrerPolicy', 'fetchPriority']);
  reflect(HTMLImageElement, ['isMap'], 'bool');

  // @include forms.js

  class HTMLTemplateElement extends HTMLElement {
    get content() {
      return N.templateContent(this[H]);
    }
  }
  class HTMLScriptElement extends HTMLElement {
    get text() {
      return N.childText(this[H]);
    }
    set text(v) {
      this.textContent = String(v);
    }
    static supports(type) {
      type = String(type);
      return type === 'classic' || type === 'module' || type === 'importmap';
    }
    get async() {
      return N.scriptAsync(this[H]);
    }
    set async(v) {
      N.setScriptAsync(this[H], !!v);
    }
  }
  reflect(HTMLScriptElement, ['src'], 'url');
  reflect(HTMLScriptElement, ['type', 'charset', 'integrity', 'nonce', 'event', 'htmlFor']);
  reflectEnum(HTMLScriptElement, 'crossOrigin', ['anonymous', 'use-credentials'], null, 'anonymous');
  reflectEnum(HTMLScriptElement, 'referrerPolicy', referrerPolicies, '', '');
  reflectEnum(HTMLScriptElement, 'fetchPriority', ['high', 'low', 'auto'], 'auto', 'auto');
  reflect(HTMLScriptElement, ['defer', 'noModule'], 'bool');
  class HTMLIFrameElement extends HTMLElement {
    get contentWindow() {
      return null;
    }
    get contentDocument() {
      return null;
    }
  }
  reflect(HTMLIFrameElement, ['src'], 'url');
  reflect(HTMLIFrameElement, ['name', 'srcdoc', 'allow', 'width', 'height', 'loading', 'referrerPolicy', 'sandbox']);
  class HTMLCanvasElement extends HTMLElement {} // its methods are with the 2D context
  reflect(HTMLCanvasElement, ['width', 'height'], 'int');
  class HTMLLinkElement extends HTMLElement {
    get relList() {
      return cache(this, 'relList', (el) => new DOMTokenList(el, 'rel'));
    }
    get sheet() {
      return null;
    }
  }
  reflect(HTMLLinkElement, ['href'], 'url');
  reflect(HTMLLinkElement, ['rel', 'media', 'type', 'as', 'crossOrigin', 'integrity', 'hreflang', 'sizes', 'referrerPolicy']);
  reflect(HTMLLinkElement, ['disabled'], 'bool');
  class HTMLStyleElement extends HTMLElement {
    get sheet() {
      return null;
    }
  }
  reflect(HTMLStyleElement, ['media', 'type']);
  class HTMLMetaElement extends HTMLElement {}
  reflect(HTMLMetaElement, ['name', 'content', 'httpEquiv', 'charset']);
  def(HTMLMetaElement.prototype, 'httpEquiv', function () {
    return this.getAttribute('http-equiv') || '';
  }, function (v) {
    this.setAttribute('http-equiv', v);
  });
  class HTMLMediaElement extends HTMLElement {
    play() {
      return Promise.reject(new DOMException('media does not play', 'NotSupportedError'));
    }
    pause() {}
    load() {}
    canPlayType() {
      return '';
    }
    get paused() {
      return true;
    }
  }
  reflect(HTMLMediaElement, ['src'], 'url');
  reflect(HTMLMediaElement, ['autoplay', 'loop', 'muted', 'controls'], 'bool');
  class HTMLAudioElement extends HTMLMediaElement {}
  class HTMLVideoElement extends HTMLMediaElement {}
  class HTMLDetailsElement extends HTMLElement {}
  reflect(HTMLDetailsElement, ['open'], 'bool');
  class HTMLDialogElement extends HTMLElement {
    show() {
      this.setAttribute('open', '');
    }
    showModal() {
      this.setAttribute('open', '');
    }
    close(v) {
      this.removeAttribute('open');
      if (v !== undefined) this.returnValue = String(v);
      __dispatch(this, 'close');
    }
  }
  reflect(HTMLDialogElement, ['open'], 'bool');
  // Tables: the rows of a table are those of its thead, then those that
  // are its children or in its tbody, then those of its tfoot.
  const childrenNamed = (el, ...names) => N.children(el[H], true).filter((c) => names.some((n) => isHTML(c, n)));
  const firstNamed = (el, name) => N.children(el[H], true).find((c) => isHTML(c, name)) || null;
  const sectionRows = (sec) => childrenNamed(sec, 'tr');
  const tableRows = (t) => {
    const out = [];
    for (const c of childrenNamed(t, 'thead')) out.push(...sectionRows(c));
    for (const c of t.children) {
      if (isHTML(c, 'tr')) out.push(c);
      else if (isHTML(c, 'tbody')) out.push(...sectionRows(c));
    }
    for (const c of childrenNamed(t, 'tfoot')) out.push(...sectionRows(c));
    return out;
  };
  const indexError = () => new DOMException('the index is out of range', 'IndexSizeError');
  class HTMLTableElement extends HTMLElement {
    get rows() {
      return childList(this, 'rows', () => htmlCollection(() => tableRows(this)));
    }
    get tBodies() {
      return childList(this, 'tBodies', () => htmlCollection(() => childrenNamed(this, 'tbody')));
    }
    get caption() {
      return firstNamed(this, 'caption');
    }
    set caption(v) {
      if (v === this.caption) return;
      this.deleteCaption();
      if (v) this.insertBefore(v, this.firstChild);
    }
    get tHead() {
      return firstNamed(this, 'thead');
    }
    set tHead(v) {
      if (v === this.tHead) return;
      if (v && !isHTML(v, 'thead')) throw new DOMException('not a thead', 'HierarchyRequestError');
      this.deleteTHead();
      if (v) this.insertBefore(v, N.children(this[H], true).find((c) => !isHTML(c, 'caption') && !isHTML(c, 'colgroup')) || null);
    }
    get tFoot() {
      return firstNamed(this, 'tfoot');
    }
    set tFoot(v) {
      if (v === this.tFoot) return;
      if (v && !isHTML(v, 'tfoot')) throw new DOMException('not a tfoot', 'HierarchyRequestError');
      this.deleteTFoot();
      if (v) this.appendChild(v);
    }
    createCaption() {
      return this.caption || this.insertBefore(document.createElement('caption'), this.firstChild);
    }
    deleteCaption() {
      const c = this.caption;
      if (c) this.removeChild(c);
    }
    createTHead() {
      if (this.tHead) return this.tHead;
      const h = document.createElement('thead');
      this.tHead = h;
      return h;
    }
    deleteTHead() {
      const h = this.tHead;
      if (h) this.removeChild(h);
    }
    createTFoot() {
      if (this.tFoot) return this.tFoot;
      const f = document.createElement('tfoot');
      this.tFoot = f;
      return f;
    }
    deleteTFoot() {
      const f = this.tFoot;
      if (f) this.removeChild(f);
    }
    createTBody() {
      const b = document.createElement('tbody');
      const bodies = this.tBodies;
      const last = bodies[bodies.length - 1];
      return this.insertBefore(b, last ? last.nextSibling : null);
    }
    insertRow(i) {
      i = i === undefined ? -1 : Math.trunc(Number(i)) || 0;
      const rows = tableRows(this);
      if (i < -1 || i > rows.length) throw indexError();
      const r = document.createElement('tr');
      if (rows.length === 0) {
        const bodies = this.tBodies;
        const body = bodies[bodies.length - 1] || this.appendChild(document.createElement('tbody'));
        body.appendChild(r);
      } else if (i === -1 || i === rows.length) {
        rows[rows.length - 1].parentNode.appendChild(r);
      } else rows[i].parentNode.insertBefore(r, rows[i]);
      return r;
    }
    deleteRow(i) {
      i = Math.trunc(Number(i)) || 0;
      const rows = tableRows(this);
      if (i === -1) i = rows.length - 1;
      else if (i < 0 || i >= rows.length) throw indexError();
      if (rows[i]) rows[i].remove();
    }
  }
  reflect(HTMLTableElement, ['border', 'frame', 'rules', 'summary', 'width', 'align', 'bgColor', 'cellPadding', 'cellSpacing']);
  class HTMLTableSectionElement extends HTMLElement {
    get rows() {
      return childList(this, 'rows', () => htmlCollection(() => sectionRows(this)));
    }
    insertRow(i) {
      i = i === undefined ? -1 : Math.trunc(Number(i)) || 0;
      const rows = sectionRows(this);
      if (i < -1 || i > rows.length) throw indexError();
      const r = document.createElement('tr');
      return this.insertBefore(r, i === -1 || i === rows.length ? null : rows[i]);
    }
    deleteRow(i) {
      i = Math.trunc(Number(i)) || 0;
      const rows = sectionRows(this);
      if (i === -1) i = rows.length - 1;
      else if (i < 0 || i >= rows.length) throw indexError();
      if (rows[i]) rows[i].remove();
    }
  }
  reflect(HTMLTableSectionElement, ['align', 'vAlign']);
  class HTMLTableCaptionElement extends HTMLElement {}
  reflect(HTMLTableCaptionElement, ['align']);
  class HTMLTableRowElement extends HTMLElement {
    get cells() {
      return childList(this, 'cells', () => htmlCollection(() => childrenNamed(this, 'td', 'th')));
    }
    get rowIndex() {
      const p = this.parentNode;
      if (!p) return -1;
      let t = null;
      if (isHTML(p, 'table')) t = p;
      else if ((isHTML(p, 'thead') || isHTML(p, 'tbody') || isHTML(p, 'tfoot')) && p.parentNode && isHTML(p.parentNode, 'table')) t = p.parentNode;
      return t ? tableRows(t).indexOf(this) : -1;
    }
    get sectionRowIndex() {
      const p = this.parentNode;
      if (!p) return -1;
      if (isHTML(p, 'table')) return tableRows(p).indexOf(this);
      if (isHTML(p, 'thead') || isHTML(p, 'tbody') || isHTML(p, 'tfoot')) return sectionRows(p).indexOf(this);
      return -1;
    }
    insertCell(i) {
      i = i === undefined ? -1 : Math.trunc(Number(i)) || 0;
      const cells = this.cells;
      if (i < -1 || i > cells.length) throw indexError();
      const c = document.createElement('td');
      return this.insertBefore(c, i === -1 || i === cells.length ? null : cells[i]);
    }
    deleteCell(i) {
      i = Math.trunc(Number(i)) || 0;
      const cells = this.cells;
      if (i === -1) {
        if (cells.length) cells[cells.length - 1].remove();
        return;
      }
      if (i < 0 || i >= cells.length) throw indexError();
      cells[i].remove();
    }
  }
  reflect(HTMLTableRowElement, ['align', 'vAlign', 'bgColor']);
  class HTMLTableCellElement extends HTMLElement {
    get cellIndex() {
      const r = this.parentNode;
      return r && isHTML(r, 'tr') ? Array.prototype.indexOf.call(r.cells, this) : -1;
    }
  }
  reflect(HTMLTableCellElement, ['abbr', 'scope', 'headers', 'align', 'vAlign', 'bgColor', 'width', 'height', 'axis']);
  reflect(HTMLTableCellElement, ['noWrap'], 'bool');
  reflect(HTMLTableCellElement, ['colSpan', 'rowSpan'], 'int');
  class SVGElement extends Element {
    get style() {
      return cache(this, SK, styleOf);
    }
    get dataset() {
      return cache(this, DK, datasetOf);
    }
    get className() {
      const el = this;
      return { get baseVal() { return el.getAttribute('class') || ''; }, set baseVal(v) { el.setAttribute('class', v); }, get animVal() { return el.getAttribute('class') || ''; } };
    }
    focus() {}
    blur() {}
    getBBox() {
      const r = rectOf(this);
      return { x: 0, y: 0, width: r.width, height: r.height };
    }
  }

  defineHandlers(SVGElement.prototype, globalHandlers);
  class SVGScriptElement extends SVGElement {
    get href() {
      const el = this;
      const get = () => el.hasAttributeNS(null, 'href') ? el.getAttributeNS(null, 'href') : el.getAttributeNS('http://www.w3.org/1999/xlink', 'href') || '';
      return { get baseVal() { return get(); }, set baseVal(v) { el.setAttributeNS(null, 'href', v); }, get animVal() { return get(); } };
    }
  }
  reflect(SVGScriptElement, ['type', 'crossOrigin']);
  const classes = {
    html: HTMLElement, input: HTMLInputElement, textarea: HTMLTextAreaElement, select: HTMLSelectElement, option: HTMLOptionElement,
    form: HTMLFormElement, anchor: HTMLAnchorElement, image: HTMLImageElement, button: HTMLButtonElement, template: HTMLTemplateElement,
    script: HTMLScriptElement, iframe: HTMLIFrameElement, canvas: HTMLCanvasElement, svg: SVGElement, svgscript: SVGScriptElement, element: Element,
    text: Text, comment: Comment, doctype: DocumentType, node: Node, cdata: CDATASection, pi: ProcessingInstruction, shadow: ShadowRoot,
  };
  class HTMLAreaElement extends HTMLElement {}
  for (const [k, d] of Object.entries(Object.getOwnPropertyDescriptors(HTMLAnchorElement.prototype))) {
    if (k !== 'constructor' && k !== 'text') Object.defineProperty(HTMLAreaElement.prototype, k, d);
  }
  const byTag = {
    label: HTMLLabelElement, link: HTMLLinkElement, style: HTMLStyleElement, meta: HTMLMetaElement, video: HTMLVideoElement, audio: HTMLAudioElement,
    details: HTMLDetailsElement, dialog: HTMLDialogElement, table: HTMLTableElement, tr: HTMLTableRowElement, td: HTMLTableCellElement, th: HTMLTableCellElement,
    thead: HTMLTableSectionElement, tbody: HTMLTableSectionElement, tfoot: HTMLTableSectionElement, caption: HTMLTableCaptionElement,
  };
  // The interfaces of the other HTML elements, with the names of their
  // elements; HTMLUnknownElement is that of the names HTML does not have.
  const names = {
    HTMLDivElement: 'div', HTMLSpanElement: 'span', HTMLParagraphElement: 'p', HTMLBodyElement: 'body', HTMLHeadElement: 'head', HTMLHtmlElement: 'html',
    HTMLUListElement: 'ul', HTMLOListElement: 'ol', HTMLLIElement: 'li', HTMLHeadingElement: 'h1 h2 h3 h4 h5 h6', HTMLPreElement: 'pre listing xmp',
    HTMLBRElement: 'br', HTMLHRElement: 'hr', HTMLFieldSetElement: 'fieldset', HTMLLegendElement: 'legend', HTMLOutputElement: 'output',
    HTMLProgressElement: 'progress', HTMLSlotElement: 'slot', HTMLTitleElement: 'title', HTMLBaseElement: 'base', HTMLPictureElement: 'picture',
    HTMLSourceElement: 'source', HTMLObjectElement: 'object', HTMLEmbedElement: 'embed', HTMLMapElement: 'map', HTMLQuoteElement: 'blockquote q',
    HTMLTimeElement: 'time', HTMLDataElement: 'data', HTMLMenuElement: 'menu', HTMLDListElement: 'dl', HTMLTableColElement: 'col colgroup',
    HTMLDataListElement: 'datalist', HTMLModElement: 'del ins', HTMLDirectoryElement: 'dir', HTMLFontElement: 'font', HTMLFrameElement: 'frame',
    HTMLFrameSetElement: 'frameset', HTMLMeterElement: 'meter', HTMLOptGroupElement: 'optgroup', HTMLParamElement: 'param', HTMLTrackElement: 'track',
    HTMLMarqueeElement: 'marquee', HTMLSelectedContentElement: 'selectedcontent', HTMLUnknownElement: '',
  };
  for (const k in names) {
    const C = class extends HTMLElement {};
    Object.defineProperty(C, 'name', { value: k });
    g[k] = C;
    for (const t of names[k].split(' ')) if (t && !byTag[t]) byTag[t] = C;
  }
  defineHandlers(g.HTMLBodyElement.prototype, windowHandlers);
  defineHandlers(g.HTMLFrameSetElement.prototype, windowHandlers);
  // The elements whose interface is HTMLElement itself.
  const plainTags = new Set(('abbr acronym address article aside b basefont bdi bdo big center cite code dd dfn dt em figcaption figure footer header hgroup ' +
    'i kbd main mark nav nobr noembed noframes noscript plaintext rb rp rt rtc ruby s samp search section small strike strong sub summary sup tt u var wbr').split(' '));
  // htmlClass is the interface of an HTML element by its local name.
  const htmlClass = (local) => byTag[local] || (plainTags.has(local) || validCustomName(local) ? HTMLElement : g.HTMLUnknownElement);
  byTag.area = HTMLAreaElement;
  {
    // The nodes assigned to a slot, by their names, see assignedSlotOf.
    const assigned = (slot, opts) => {
      let root = slot;
      while (root.parentNode) root = root.parentNode;
      const out = [];
      if (isA(root, ShadowRoot)) {
        for (let k = root.host.firstChild; k; k = k.nextSibling) if (assignedSlotOf(k) === slot) out.push(k);
      }
      if (out.length === 0 && opts && opts.flatten) {
        for (let k = slot.firstChild; k; k = k.nextSibling) if (k.nodeType === 1 || k.nodeType === 3) out.push(k);
      }
      if (opts && opts.flatten) {
        const flat = [];
        for (const k of out) {
          if (k.nodeType === 1 && k.localName === 'slot' && k.namespaceURI === XHTML && isA(k.getRootNode(), ShadowRoot)) flat.push(...assigned(k, opts));
          else flat.push(k);
        }
        return flat;
      }
      return out;
    };
    const S = g.HTMLSlotElement.prototype;
    hidden(S, 'assignedNodes', function (opts) {
      return assigned(this, opts);
    });
    hidden(S, 'assignedElements', function (opts) {
      return assigned(this, opts).filter((k) => k.nodeType === 1);
    });
    hidden(S, 'assign', function () {});
    reflect(g.HTMLSlotElement, ['name']);
  }
  Object.assign(byTag, {
    h2: g.HTMLHeadingElement, h3: g.HTMLHeadingElement, h4: g.HTMLHeadingElement, h5: g.HTMLHeadingElement, h6: g.HTMLHeadingElement,
    q: g.HTMLQuoteElement, del: g.HTMLModElement, colgroup: g.HTMLTableColElement, listing: g.HTMLPreElement, xmp: g.HTMLPreElement,
    img: HTMLImageElement, a: HTMLAnchorElement, input: HTMLInputElement, textarea: HTMLTextAreaElement, select: HTMLSelectElement,
    option: HTMLOptionElement, form: HTMLFormElement, button: HTMLButtonElement, template: HTMLTemplateElement, script: HTMLScriptElement,
    iframe: HTMLIFrameElement, canvas: HTMLCanvasElement,
  });
  // interfaceOf returns the element interface of an HTML element name.
  const interfaceOf = (name) => htmlClass(name);
  const ceReserved = new Set(['annotation-xml', 'color-profile', 'font-face', 'font-face-src', 'font-face-uri', 'font-face-format', 'font-face-name', 'missing-glyph']);
  // validCEName tells that name is a valid custom element name, see
  // engine.ValidCustomElementName.
  function validCEName(name) {
    return /^[a-z][^\0\t\n\f\r />A-Z]*$/.test(name) && name.indexOf('-') >= 0 && !ceReserved.has(name);
  }
  // The href of a <base> resolves against the URL of the document.
  def(g.HTMLBaseElement.prototype, 'href', function () {
    const v = this.getAttribute('href');
    if (v === null) return N.url();
    const r = N.resolve(v, N.url());
    return r === null ? v : r;
  }, function (v) {
    this.setAttribute('href', v);
  });
  reflect(g.HTMLBaseElement, ['target']);
  reflect(g.HTMLObjectElement, ['data'], 'url');
  reflect(g.HTMLObjectElement, ['type', 'name', 'width', 'height', 'useMap']);
  // The attributes that some other elements reflect.
  reflect(g.HTMLBaseElement, ['target']);
  reflect(g.HTMLDataElement, ['value']);
  reflect(g.HTMLEmbedElement, ['src'], 'url');
  reflect(g.HTMLEmbedElement, ['type', 'width', 'height']);
  reflect(g.HTMLMapElement, ['name']);
  reflect(g.HTMLOListElement, ['type']);
  reflect(g.HTMLOListElement, ['reversed'], 'bool');
  reflect(g.HTMLOptGroupElement, ['label']);
  reflect(g.HTMLOptGroupElement, ['disabled'], 'bool');
  reflect(g.HTMLParamElement, ['name', 'value', 'type', 'valueType']);
  reflect(g.HTMLQuoteElement, ['cite'], 'url');
  reflect(g.HTMLModElement, ['cite'], 'url');
  reflect(g.HTMLModElement, ['dateTime']);
  reflect(HTMLMediaElement, ['crossOrigin', 'preload']);
  reflect(g.HTMLSlotElement, ['name']);
  reflect(g.HTMLTimeElement, ['dateTime']);
  reflect(g.HTMLSourceElement, ['src'], 'url');
  reflect(g.HTMLSourceElement, ['type', 'srcset', 'sizes', 'media']);
  reflect(g.HTMLTableColElement, ['span'], 'int');
  reflect(g.HTMLLIElement, ['value'], 'int');
  def(g.HTMLBaseElement.prototype, 'href', function () {
    const v = this.getAttribute('href');
    if (v === null) return N.url();
    const r = N.resolve(v);
    return r === null ? v : r;
  }, function (v) {
    this.setAttribute('href', v);
  });
  def(g.HTMLOListElement.prototype, 'start', function () {
    const v = parseInt(this.getAttribute('start'), 10);
    return isNaN(v) ? 1 : v;
  }, function (v) {
    this.setAttribute('start', String(v | 0));
  });
  def(HTMLMediaElement.prototype, 'defaultMuted', function () {
    return this.hasAttribute('muted');
  }, function (v) {
    this.toggleAttribute('muted', !!v);
  });
  // The text of output and title elements is their text content.
  def(g.HTMLTitleElement.prototype, 'text', function () {
    return this.textContent;
  }, function (v) {
    this.textContent = v;
  });
  formsLater();
  Object.assign(g, {
    HTMLAnchorElement, HTMLImageElement, HTMLInputElement, HTMLTextAreaElement, HTMLSelectElement, HTMLOptionElement, HTMLButtonElement, HTMLFormElement,
    HTMLLabelElement, HTMLTemplateElement, HTMLScriptElement, HTMLIFrameElement, HTMLCanvasElement, HTMLLinkElement, HTMLStyleElement, HTMLMetaElement,
    HTMLMediaElement, HTMLVideoElement, HTMLAudioElement, HTMLAreaElement, HTMLDetailsElement, HTMLDialogElement, HTMLTableElement,
    HTMLTableRowElement, HTMLTableCellElement, HTMLTableSectionElement, HTMLTableCaptionElement, SVGElement, SVGSVGElement: SVGElement, SVGGraphicsElement: SVGElement, SVGScriptElement,
  });

  // __make wraps a node of Go.
  hidden(g, '__make', (n, kind, name) => {
    let C = classes[kind] || Node;
    if (kind === 'html') {
      // A prefixed name from createElementNS: the interface is that of its
      // local name.
      const i = name.indexOf(':');
      C = htmlClass(i >= 0 && i < name.length - 1 && !validCEName(name) ? name.slice(i + 1) : name);
    }
    else if (kind === 'anchor' && name === 'area') C = HTMLAreaElement;
    // The realm of the node: that of its document; a frame's document
    // has its own, and another one is of the realm that makes it, see
    // inRealmOf.
    let R = null, frame = null;
    if (kind === 'document') {
      C = DocumentFragment;
      if (N.type(n) === 9) {
        const info = N.docInfo && N.docInfo(n);
        C = info && info.type !== 'text/html' && !info.plain ? XMLDocument : Document;
        if (info && info.frame) {
          frame = info.frame;
          R = newRealm();
        }
      }
    }
    if (R === null && realmsOn && !frame && (kind !== 'document' || N.type(n) !== 9)) {
      const d = N.bornIn(n);
      R = d ? objRealm(d) : null;
    }
    const o = Object.create(R ? realmProto(R, C.prototype) : C.prototype);
    hidden(o, H, n);
    if (frame) {
      N.realmDoc(n);
      R.doc = o;
      R.el = frame;
      realmWindow(R);
    }
    return kind === 'form' ? formWrapper(o) : kind === 'select' ? selectProxy(o) : o;
  });

  // ---- the document ----

  let readyState = 'loading';
  Object.defineProperty(g, '__readyState', {
    get: () => readyState,
    set: (v) => {
      readyState = v;
      dispatch(document, new Event('readystatechange'));
    },
    configurable: true,
    enumerable: false,
  });
  // isOption returns the is of the options of createElement, or null.
  const isOption = (opts) => (opts !== null && typeof opts === 'object' && opts.is !== undefined ? String(opts.is) : null);
  class Document extends Node {
    constructor() {
      // A new XML document without a browsing context, see documents.go.
      const d = N.newDocument('application/xml');
      Object.setPrototypeOf(d, Document.prototype);
      return d;
    }
    get documentElement() {
      for (let n = this.firstChild; n; n = n.nextSibling) if (n.nodeType === 1) return n;
      return null;
    }
    get head() {
      const r = this.documentElement;
      return r ? N.children(r[H], true).find((c) => htmlTag(c) === 'HEAD') || null : null;
    }
    get body() {
      const r = this.documentElement;
      return r ? N.children(r[H], true).find((c) => htmlTag(c) === 'BODY' || htmlTag(c) === 'FRAMESET') || null : null;
    }
    set body(b) {
      const old = this.body;
      if (old) old.replaceWith(b);
      else if (this.documentElement) this.documentElement.appendChild(b);
    }
    get title() {
      const t = this.querySelector('title');
      return t ? t.textContent.replace(/[ \t\n\f\r]+/g, ' ').trim() : '';
    }
    set title(v) {
      let t = this.querySelector('title');
      if (!t) {
        t = this.createElement('title');
        if (this.head) this.head.appendChild(t);
        else return;
      }
      t.textContent = v;
    }
    get doctype() {
      for (let n = this.firstChild; n; n = n.nextSibling) if (n.nodeType === 10) return n;
      return null;
    }
    get URL() {
      return N.url();
    }
    get documentURI() {
      return N.url();
    }
    get location() {
      return location;
    }
    set location(v) {
      location.href = v;
    }
    get domain() {
      return location.hostname;
    }
    get origin() {
      return location.origin;
    }
    get referrer() {
      return '';
    }
    get cookie() {
      return N.cookie();
    }
    set cookie(v) {
      N.setCookie(String(v));
    }
    get readyState() {
      return readyState;
    }
    get characterSet() {
      return N.charset(h(this));
    }
    get charset() {
      return N.charset(h(this));
    }
    get inputEncoding() {
      return N.charset(h(this));
    }
    get contentType() {
      return N.docType(this[H]);
    }
    get compatMode() {
      return N.docQuirks(this[H]) ? 'BackCompat' : 'CSS1Compat';
    }
    get rootElement() {
      const e = this.documentElement;
      return e && e.localName === 'svg' && e.namespaceURI === 'http://www.w3.org/2000/svg' ? e : null;
    }
    get defaultView() {
      return g;
    }
    get activeElement() {
      return active && active.isConnected ? active : this.body;
    }
    get hidden() {
      return false;
    }
    get visibilityState() {
      return 'visible';
    }
    get fullscreenElement() {
      return null;
    }
    get currentScript() {
      return N.currentScript();
    }
    get scrollingElement() {
      if (this.compatMode !== 'BackCompat') return this.documentElement;
      const b = this.body;
      return b && isHTML(b, 'body') && !potentiallyScrollable(b) ? b : null;
    }
    get forms() {
      return this.getElementsByTagName('form');
    }
    get images() {
      return this.getElementsByTagName('img');
    }
    get links() {
      const n = this[H];
      return htmlCollection(() => N.query(n, 'a[href],area[href]', false));
    }
    get scripts() {
      return this.getElementsByTagName('script');
    }
    get styleSheets() {
      return list([]);
    }
    get fonts() {
      return { ready: Promise.resolve(), check: () => true, load: () => Promise.resolve([]), add() {}, addEventListener() {}, status: 'loaded' };
    }
    get implementation() {
      return { hasFeature: () => true, createHTMLDocument: () => document };
    }
    getElementById(id) {
      return N.byId(this[H], String(id));
    }
    getElementsByName(name) {
      const n = this[H];
      name = String(name);
      return nodeList(() => N.query(n, '[name]', false).filter((e) => e.namespaceURI === XHTML && e.getAttribute('name') === name));
    }
    createElement(name, opts) {
      name = String(name);
      return ceCreate(this, () => N.create(name, N.docHTML(this[H]) ? '' : XHTML), isOption(opts));
    }
    createElementNS(ns, name, opts) {
      ns = ns === null || ns === undefined ? null : String(ns);
      name = String(name);
      return ceCreate(this, () => N.createNS(ns, name), isOption(opts));
    }
    createTextNode(s) {
      return N.createText(String(s));
    }
    createComment(s) {
      return N.createComment(String(s));
    }
    createDocumentFragment() {
      return N.createFragment();
    }
    createAttribute(name) {
      name = String(name);
      if (!validAttrName(name)) throw new DOMException("'" + name + "' is not a valid attribute name", 'InvalidCharacterError');
      if (N.docHTML(this[H])) name = asciiLower(name);
      return newAttr({ el: null, ns: null, prefix: null, local: name, value: '', doc: this });
    }
    createAttributeNS(ns, qname) {
      ns = nsArg(ns);
      const [prefix, local] = N.qname(ns, String(qname), true);
      return newAttr({ el: null, ns: ns || null, prefix, local, value: '', doc: this });
    }
    createEvent(kind) {
      const C = {
        event: Event, events: Event, htmlevents: Event, svgevents: Event, uievent: UIEvent, uievents: UIEvent, mouseevent: MouseEvent, mouseevents: MouseEvent,
        keyboardevent: KeyboardEvent, focusevent: FocusEvent, customevent: CustomEvent, messageevent: MessageEvent, storageevent: StorageEvent,
        hashchangeevent: HashChangeEvent, textevent: g.TextEvent, compositionevent: g.CompositionEvent, beforeunloadevent: g.BeforeUnloadEvent,
        dragevent: g.DragEvent, devicemotionevent: g.DeviceMotionEvent, deviceorientationevent: g.DeviceOrientationEvent,
      }[asciiLower(String(kind))];
      if (!C) throw new DOMException("'" + kind + "' is not a kind of event", 'NotSupportedError');
      // Some have no constructor: make them with the one of their parent.
      const base = C === g.TextEvent ? UIEvent : C === g.BeforeUnloadEvent ? Event : C;
      const ev = Reflect.construct(base, [''], C);
      if (C === g.TextEvent) ev[UIS].data = '';
      ev._init = false;
      ev.timeStamp = N.now();
      return ev;
    }
    createRange() {
      return makeRange(N.rangeNew(this[H]));
    }
    createTreeWalker(root, what, filter) {
      return traversal(TreeWalker, root, what, filter, { current: root });
    }
    createNodeIterator(root, what, filter) {
      return traversal(NodeIterator, root, what, filter, { it: N.iterNew(h(root)) });
    }
    importNode(n, deep) {
      return n.cloneNode(deep);
    }
    adoptNode(n) {
      if (n.parentNode) n.remove();
      return n;
    }
    write(...s) {
      N.docWrite(this[H], s.map(String).join(''));
    }
    writeln(...s) {
      N.docWrite(this[H], s.map(String).join('') + '\n');
    }
    open(...args) {
      // With a URL, a name and features it is window.open.
      if (args.length > 2) return g.open(...args);
      N.docOpen(this[H]);
      return this;
    }
    close() {
      N.docClose(this[H]);
    }
    hasFocus() {
      return true;
    }
    getSelection() {
      return g.getSelection();
    }
    elementFromPoint(x, y) {
      needArgs(arguments, 2);
      return elementsAt(this, x, y)[0] || null;
    }
    elementsFromPoint(x, y) {
      needArgs(arguments, 2);
      return elementsAt(this, x, y);
    }
    execCommand(command, showUI, value) {
      // insertText, at the caret of the focused text control or editing
      // host: the controls keep it at the end.
      if (asciiLower(String(command)) !== 'inserttext' || this !== document) return false;
      const el = active;
      if (!el) return false;
      const text = value === undefined ? '' : String(value);
      const control = isHTML(el, 'textarea') || (isHTML(el, 'input') && /^(text|search|url|tel|email|password)$/.test(el.type));
      const host = !control && el.closest && el.closest('[contenteditable]');
      if (!control && (!host || /^false$/i.test(host.getAttribute('contenteditable')))) return false;
      const init = { bubbles: true, composed: true, inputType: 'insertText', data: text };
      if (!el.dispatchEvent(new InputEvent('beforeinput', Object.assign({ cancelable: true }, init)))) return true;
      if (control) el.value += text;
      else {
        const sel = g.getSelection();
        const r = sel && sel.rangeCount ? sel.getRangeAt(0) : null;
        if (r && host.contains(r.startContainer)) {
          r.deleteContents();
          const n = r.startContainer;
          if (n.nodeType === 3) n.insertData(r.startOffset, text);
          else r.insertNode(document.createTextNode(text));
        } else host.append(text);
      }
      el.dispatchEvent(new InputEvent('input', init));
      return true;
    }
    queryCommandSupported() {
      return false;
    }
    exitFullscreen() {
      return Promise.resolve();
    }
  }
  mixin(Document, parentNode);
  // The [Unscopable] members, which event handler attributes do not see
  // in their scope.
  {
    const child = ['before', 'after', 'replaceWith', 'remove'], parent = ['prepend', 'append', 'replaceChildren'];
    for (const [cls, names] of [[Element, [...child, ...parent, 'slot']], [CharacterData, child], [DocumentType, child], [Document, parent], [DocumentFragment, parent]]) {
      const u = Object.create(null);
      for (const k of names) u[k] = true;
      Object.defineProperty(cls.prototype, Symbol.unscopables, { value: u, configurable: true });
    }
  }
  defineHandlers(Document.prototype, [...globalHandlers, 'readystatechange', 'visibilitychange']);
  class XMLDocument extends Document {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
  }
  g.Document = Document;
  g.HTMLDocument = Document;
  g.XMLDocument = XMLDocument;
  const document = N.doc();
  g.document = document;

  // ---- traversal: NodeIterator and TreeWalker ----

  const NodeFilter = {
    FILTER_ACCEPT: 1, FILTER_REJECT: 2, FILTER_SKIP: 3, SHOW_ALL: 0xffffffff, SHOW_ELEMENT: 0x1, SHOW_ATTRIBUTE: 0x2, SHOW_TEXT: 0x4,
    SHOW_CDATA_SECTION: 0x8, SHOW_ENTITY_REFERENCE: 0x10, SHOW_ENTITY: 0x20, SHOW_PROCESSING_INSTRUCTION: 0x40, SHOW_COMMENT: 0x80,
    SHOW_DOCUMENT: 0x100, SHOW_DOCUMENT_TYPE: 0x200, SHOW_DOCUMENT_FRAGMENT: 0x400, SHOW_NOTATION: 0x800,
  };
  g.NodeFilter = NodeFilter;
  const TS = Symbol('traversal'); // the state of an iterator or walker
  const traversal = (C, root, what, filter, more) => {
    h(root);
    const o = Object.create(C.prototype);
    hidden(o, TS, Object.assign({ root, what: what === undefined ? 0xffffffff : what >>> 0, filter: filter === undefined ? null : filter, active: false }, more));
    return o;
  };
  // filterNode runs the filter of an iterator or walker on a node: 1 to
  // accept it, 2 to reject it with what is below, 3 to skip it.
  const filterNode = (t, n) => {
    const s = t[TS];
    if (s.active) throw new DOMException('the filter is running', 'InvalidStateError');
    if (!(s.what & (1 << (n.nodeType - 1)))) return 3;
    if (s.filter === null) return 1;
    s.active = true;
    try {
      const f = s.filter;
      return +(typeof f === 'function' ? f(n) : f.acceptNode(n)) & 0xffff;
    } finally {
      s.active = false;
    }
  };
  const traversalProps = (C) => {
    def(C.prototype, 'root', function () {
      return this[TS].root;
    });
    def(C.prototype, 'whatToShow', function () {
      return this[TS].what;
    });
    def(C.prototype, 'filter', function () {
      return this[TS].filter;
    });
  };

  class NodeIterator {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get referenceNode() {
      return N.iterRef(this[TS].it)[0];
    }
    get pointerBeforeReferenceNode() {
      return N.iterRef(this[TS].it)[1];
    }
    nextNode() {
      return iterate(this, true);
    }
    previousNode() {
      return iterate(this, false);
    }
    detach() {}
  }
  traversalProps(NodeIterator);
  // iterate moves a node iterator; Go keeps where it is as the tree changes.
  const iterate = (t, forward) => {
    if (t[TS].active) throw new DOMException('the filter is running', 'InvalidStateError');
    const it = t[TS].it;
    for (let first = true; ; first = false) {
      const n = N.iterStep(it, forward, first);
      if (n === null) return null;
      let r;
      try {
        r = filterNode(t, n);
      } catch (e) {
        N.iterDone(it, false);
        throw e;
      }
      if (r === 1) {
        N.iterDone(it, true);
        return n;
      }
    }
  };

  class TreeWalker {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get currentNode() {
      return this[TS].current;
    }
    set currentNode(n) {
      h(n);
      this[TS].current = n;
    }
    parentNode() {
      const s = this[TS];
      let n = s.current;
      while (n && n !== s.root) {
        n = n.parentNode;
        if (n && filterNode(this, n) === 1) return (s.current = n);
      }
      return null;
    }
    firstChild() {
      return walkChildren(this, true);
    }
    lastChild() {
      return walkChildren(this, false);
    }
    nextSibling() {
      return walkSiblings(this, true);
    }
    previousSibling() {
      return walkSiblings(this, false);
    }
    previousNode() {
      const s = this[TS];
      let n = s.current;
      while (n !== s.root) {
        let sib = n.previousSibling;
        while (sib) {
          n = sib;
          let r = filterNode(this, n);
          while (r !== 2 && n.lastChild) {
            n = n.lastChild;
            r = filterNode(this, n);
          }
          if (r === 1) return (s.current = n);
          sib = n.previousSibling;
        }
        const p = n.parentNode;
        if (n === s.root || !p) return null;
        n = p;
        if (filterNode(this, n) === 1) return (s.current = n);
      }
      return null;
    }
    nextNode() {
      const s = this[TS];
      let n = s.current, r = 1;
      for (;;) {
        while (r !== 2 && n.firstChild) {
          n = n.firstChild;
          r = filterNode(this, n);
          if (r === 1) return (s.current = n);
        }
        let next = null;
        for (let t = n; t; t = t.parentNode) {
          if (t === s.root) return null;
          next = t.nextSibling;
          if (next) break;
        }
        if (!next) return null;
        n = next;
        r = filterNode(this, n);
        if (r === 1) return (s.current = n);
      }
    }
  }
  traversalProps(TreeWalker);
  const walkChildren = (t, first) => {
    const s = t[TS];
    let n = first ? s.current.firstChild : s.current.lastChild;
    while (n) {
      const r = filterNode(t, n);
      if (r === 1) return (s.current = n);
      if (r === 3) {
        const c = first ? n.firstChild : n.lastChild;
        if (c) {
          n = c;
          continue;
        }
      }
      for (;;) {
        const sib = first ? n.nextSibling : n.previousSibling;
        if (sib) {
          n = sib;
          break;
        }
        const p = n.parentNode;
        if (!p || p === s.root || p === s.current) return null;
        n = p;
      }
    }
    return null;
  };
  const walkSiblings = (t, next) => {
    const s = t[TS];
    let n = s.current;
    if (n === s.root) return null;
    for (;;) {
      let sib = next ? n.nextSibling : n.previousSibling;
      while (sib) {
        n = sib;
        const r = filterNode(t, n);
        if (r === 1) return (s.current = n);
        sib = next ? n.firstChild : n.lastChild;
        if (r === 2 || !sib) sib = next ? n.nextSibling : n.previousSibling;
      }
      n = n.parentNode;
      if (!n || n === s.root) return null;
      if (filterNode(t, n) === 1) return null;
    }
  };
  for (const C of [NodeIterator, TreeWalker]) Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
  Object.assign(g, { NodeIterator, TreeWalker });

  // ---- end of traversal ----

  // ---- Range ----

  // A range is a pair of boundary points that Go keeps, and moves as the
  // tree changes; see range.go.
  const RG = Symbol('range');
  const makeRange = (state) => {
    const r = Object.create(Range.prototype);
    hidden(r, RG, state);
    return r;
  };
  // parentOf is the parent of a node that a range goes before or after.
  const parentOf = (n) => {
    const p = N.parent(h(n));
    if (!p) throw new DOMException('the node has no parent', 'InvalidNodeTypeError');
    return p[H];
  };
  const rangeOf = (r) => {
    if (!r || !r[RG]) throw new TypeError('not a Range');
    return r[RG];
  };
  class Range {
    constructor() {
      hidden(this, RG, N.rangeNew(curDoc()[H]));
    }
    get startContainer() {
      return N.rangeBounds(this[RG])[0];
    }
    get startOffset() {
      return N.rangeBounds(this[RG])[1];
    }
    get endContainer() {
      return N.rangeBounds(this[RG])[2];
    }
    get endOffset() {
      return N.rangeBounds(this[RG])[3];
    }
    get commonAncestorContainer() {
      return N.rangeBounds(this[RG])[4];
    }
    get collapsed() {
      return N.rangeBounds(this[RG])[5];
    }
    setStart(n, o) {
      N.rangeSet(this[RG], false, h(n), o);
    }
    setEnd(n, o) {
      N.rangeSet(this[RG], true, h(n), o);
    }
    setStartBefore(n) {
      N.rangeSet(this[RG], false, parentOf(n), N.index(n[H]));
    }
    setStartAfter(n) {
      N.rangeSet(this[RG], false, parentOf(n), N.index(n[H]) + 1);
    }
    setEndBefore(n) {
      N.rangeSet(this[RG], true, parentOf(n), N.index(n[H]));
    }
    setEndAfter(n) {
      N.rangeSet(this[RG], true, parentOf(n), N.index(n[H]) + 1);
    }
    collapse(toStart) {
      N.rangeCollapse(this[RG], !!toStart);
    }
    selectNode(n) {
      const p = parentOf(n), i = N.index(n[H]);
      N.rangeSet(this[RG], false, p, i);
      N.rangeSet(this[RG], true, p, i + 1);
    }
    selectNodeContents(n) {
      if (h(n) && n.nodeType === 10) throw new DOMException('a range cannot be in a doctype', 'InvalidNodeTypeError');
      N.rangeSet(this[RG], false, n[H], 0);
      N.rangeSet(this[RG], true, n[H], N.length(n[H]));
    }
    compareBoundaryPoints(how, other) {
      return N.rangeCompare(this[RG], how, rangeOf(other));
    }
    comparePoint(n, o) {
      return N.rangePoint(this[RG], h(n), o, false);
    }
    isPointInRange(n, o) {
      return N.rangePoint(this[RG], h(n), o, true);
    }
    intersectsNode(n) {
      return N.rangeIntersects(this[RG], h(n));
    }
    deleteContents() {
      N.rangeContent(this[RG], 0);
    }
    extractContents() {
      // The nodes partly in the range are cloned.
      return ceCloned(N.rangeContent(this[RG], 1));
    }
    cloneContents() {
      return ceCloned(N.rangeContent(this[RG], 2));
    }
    insertNode(n) {
      N.rangeInsert(this[RG], h(n));
    }
    surroundContents(n) {
      N.rangeSurround(this[RG], h(n));
    }
    cloneRange() {
      return makeRange(N.rangeCopy(this[RG]));
    }
    detach() {}
    getBoundingClientRect() {
      const b = { f: rangeRects(this) };
      return b.f.length ? domRect(boundingRect(b)) : new DOMRect(0, 0, 0, 0);
    }
    getClientRects() {
      return rectList(rangeRects(this).map(domRect));
    }
    createContextualFragment(html) {
      if (arguments.length < 1) throw new TypeError('createContextualFragment takes a string');
      return ceCloned(N.contextualFragment(this.startContainer[H], String(html)));
    }
    toString() {
      return N.rangeText(this[RG]);
    }
  }
  const rangeConstants = { START_TO_START: 0, START_TO_END: 1, END_TO_END: 2, END_TO_START: 3 };
  for (const k in rangeConstants) {
    const c = { value: rangeConstants[k], enumerable: true };
    Object.defineProperty(Range, k, c);
    Object.defineProperty(Range.prototype, k, c);
  }
  Object.defineProperty(Range.prototype, Symbol.toStringTag, { value: 'Range', configurable: true });

  // AbstractRange is what Range and StaticRange share.
  function AbstractRange() {
    throw new TypeError('Illegal constructor');
  }
  Object.setPrototypeOf(Range, AbstractRange);
  Object.setPrototypeOf(Range.prototype, AbstractRange.prototype);
  Object.defineProperty(AbstractRange.prototype, Symbol.toStringTag, { value: 'AbstractRange', configurable: true });
  // A StaticRange keeps its boundary points as they were made, whatever
  // happens to the tree.
  const SR = Symbol('static range');
  class StaticRange extends AbstractRange {
    constructor(init) {
      if (init === null || typeof init !== 'object') throw new TypeError('StaticRange needs a StaticRangeInit');
      const b = {};
      for (const k of ['startContainer', 'startOffset', 'endContainer', 'endOffset']) {
        if (init[k] === undefined) throw new TypeError('StaticRangeInit needs ' + k);
        b[k] = init[k];
      }
      for (const k of ['startContainer', 'endContainer']) {
        h(b[k]);
        if (b[k].nodeType === 10 || b[k].nodeType === 2) throw new DOMException('a range cannot be in a doctype or attribute', 'InvalidNodeTypeError');
      }
      b.startOffset = Number(b.startOffset) >>> 0;
      b.endOffset = Number(b.endOffset) >>> 0;
      const r = Object.create(new.target.prototype);
      hidden(r, SR, b);
      return r;
    }
  }
  const staticOf = (r) => {
    if (!r || !r[SR]) throw new TypeError('not a StaticRange');
    return r[SR];
  };
  for (const k of ['startContainer', 'startOffset', 'endContainer', 'endOffset']) {
    Object.defineProperty(StaticRange.prototype, k, { get() { return staticOf(this)[k]; }, configurable: true, enumerable: true });
  }
  Object.defineProperty(StaticRange.prototype, 'collapsed', {
    get() {
      const b = staticOf(this);
      return b.startContainer === b.endContainer && b.startOffset === b.endOffset;
    },
    configurable: true,
    enumerable: true,
  });
  Object.defineProperty(StaticRange.prototype, Symbol.toStringTag, { value: 'StaticRange', configurable: true });
  Object.assign(g, { Range, AbstractRange, StaticRange });

  // ---- end of Range ----

  // ---- the window ----

  const viewport = () => N.viewport();
  const navigate = (u, replace) => {
    const r = N.resolve(String(u));
    if (r === null) throw new DOMException('Invalid URL: ' + u, 'SyntaxError');
    const cur = N.url();
    const strip = (x) => x.replace(/#.*$/, '');
    if (strip(r) === strip(cur) && /#/.test(r)) {
      // Only the fragment changes: the page stays.
      N.setURL(r);
      const id = decodeURIComponent(r.replace(/^[^#]*#/, ''));
      const el = id && (document.getElementById(id) || document.getElementsByName(id)[0]);
      if (el) el.scrollIntoView();
      else if (!id) g.scrollTo(0, 0);
      g.setTimeout(() => __dispatch(g, 'hashchange', { oldURL: cur, newURL: r }), 0);
      return;
    }
    N.navigate(r, !!replace);
  };
  const location = {};
  def(location, 'href', () => N.url(), (v) => navigate(v, false));
  urlParts(location, () => N.url(), (v) => navigate(v, false));
  Object.assign(location, {
    assign: (u) => navigate(u, false),
    replace: (u) => navigate(u, true),
    reload: () => N.reload(),
    toString: () => N.url(),
    ancestorOrigins: list([]),
  });
  def(g, 'location', () => location, (v) => navigate(v, false));

  let historyState = null;
  const history = {
    get length() {
      return 1;
    },
    get state() {
      return historyState;
    },
    scrollRestoration: 'auto',
    pushState(state, title, u) {
      historyState = state === undefined ? null : state;
      if (u !== undefined && u !== null) {
        const r = N.resolve(String(u));
        if (r === null || originOf(r) !== originOf(N.url())) throw new DOMException('the URL is not of the same origin', 'SecurityError');
        N.setURL(r);
      }
    },
    replaceState(state, title, u) {
      this.pushState(state, title, u);
    },
    back: () => N.go(-1),
    forward: () => N.go(1),
    go: (d) => (d ? N.go(d | 0) : N.reload()),
  };
  g.history = history;

  const ua = g.__userAgent || 'Mozilla/5.0';
  delete g.__userAgent;
  g.navigator = {
    userAgent: ua,
    appVersion: ua.replace(/^Mozilla\//, ''),
    appName: 'Netscape',
    appCodeName: 'Mozilla',
    product: 'Gecko',
    vendor: '',
    platform: g.__platform || 'Win32',
    language: 'en-US',
    languages: ['en-US', 'en'],
    onLine: true,
    cookieEnabled: true,
    doNotTrack: null,
    hardwareConcurrency: 4,
    maxTouchPoints: 0,
    webdriver: false,
    pdfViewerEnabled: false,
    plugins: list([]),
    mimeTypes: list([]),
    javaEnabled: () => false,
    sendBeacon(u, body) {
      const r = N.resolve(String(u));
      if (r === null) throw new TypeError('sendBeacon: invalid URL ' + u);
      N.request({ method: 'POST', url: r, body: body === undefined ? undefined : String(body), headers: [], credentials: 'include' }, null);
      return true;
    },
    userAgentData: undefined,
  };
  delete g.__platform;

  const scrollTo = (...args) => {
    const o = scrollOptions(args), v = viewport();
    return scrollViewportTo(o.left === undefined ? v[2] : o.left, o.top === undefined ? v[3] : o.top, o.behavior);
  };
  Object.assign(g, {
    window: g,
    self: g,
    top: g,
    parent: g,
    frames: g,
    opener: null,
    frameElement: null,
    closed: false,
    name: '',
    status: '',
    isSecureContext: /^https:/.test(N.url()),
    origin: originOf(N.url()),
    devicePixelRatio: 1,
    scrollTo,
    scroll: scrollTo,
    scrollBy(...args) {
      const o = scrollOptions(args), v = viewport();
      return scrollViewportTo(v[2] + finiteOr0(o.left === undefined ? 0 : o.left), v[3] + finiteOr0(o.top === undefined ? 0 : o.top), o.behavior);
    },
    alert(msg) {
      N.alert(msg === undefined ? '' : String(msg));
    },
    confirm(msg) {
      return N.confirm(msg === undefined ? '' : String(msg));
    },
    prompt(msg, value) {
      return N.prompt(msg === undefined ? '' : String(msg), value === undefined ? '' : String(value));
    },
    print() {},
    focus() {},
    blur() {},
    close() {},
    stop() {},
    moveTo() {},
    resizeTo() {},
    open(u) {
      if (u) {
        const r = N.resolve(String(u));
        if (r === null) throw new DOMException('Invalid URL: ' + u, 'SyntaxError');
        N.open(r);
      }
      return null;
    },
    postMessage(data) {
      g.setTimeout(() => __dispatch(g, 'message', { data, origin: g.origin, source: g }), 0);
    },
    getComputedStyle(el, pseudo) {
      if (!el || el[H] === undefined || N.type(el[H]) !== 1) throw new TypeError('getComputedStyle needs an Element');
      return computedOf(el, pseudo);
    },
    matchMedia(q) {
      needArgs(arguments, 1);
      return makeMQL(String(q), null);
    },
    getSelection() {
      return { rangeCount: 0, isCollapsed: true, type: 'None', anchorNode: null, focusNode: null, removeAllRanges() {}, addRange() {}, collapse() {}, getRangeAt() { return new Range(); }, toString: () => '' };
    },
    atob: (s) => N.atob(String(s)),
    btoa: (s) => N.btoa(String(s)),
  });
  // The windows of the frames of the document, window.length and window[i]:
  // getters for the first indexes, as the global object is no proxy.
  const childWindows = () => {
    const out = [];
    for (const f of document.querySelectorAll('iframe, frame, object')) {
      const w = f.contentWindow;
      if (w) out.push(w);
    }
    return out;
  };
  Object.defineProperty(g, 'length', { get: () => childWindows().length, set(v) {
    Object.defineProperty(g, 'length', { value: v, writable: true, configurable: true, enumerable: true });
  }, configurable: true, enumerable: true });
  for (let i = 0; i < 100; i++) Object.defineProperty(g, i, { get: () => childWindows()[i], configurable: true });
  for (const [k, i] of [['innerWidth', 0], ['innerHeight', 1], ['outerWidth', 0], ['outerHeight', 1], ['scrollX', 2], ['scrollY', 3], ['pageXOffset', 2], ['pageYOffset', 3]]) {
    def(g, k, () => viewport()[i], function (v) {
      Object.defineProperty(g, k, { value: v, writable: true, configurable: true });
    });
  }
  g.screen = {
    get width() {
      return Math.max(viewport()[0], 1280);
    },
    get height() {
      return Math.max(viewport()[1], 800);
    },
    get availWidth() {
      return this.width;
    },
    get availHeight() {
      return this.height;
    },
    colorDepth: 24,
    pixelDepth: 24,
    orientation: { type: 'landscape-primary', angle: 0, addEventListener() {}, removeEventListener() {} },
  };
  defineHandlers(g, [...globalHandlers, ...windowHandlers]);

  // ---- timers ----

  g.setTimeout = (f, ms, ...args) => N.setTimeout(realmCallback(f), ms, ...args);
  g.setInterval = (f, ms, ...args) => N.setInterval(realmCallback(f), ms, ...args);
  g.clearTimeout = (id) => N.clearTimer(id);
  g.clearInterval = (id) => N.clearTimer(id);
  g.setImmediate = (f, ...args) => N.setTimeout(f, 0, ...args);
  g.clearImmediate = (id) => N.clearTimer(id);
  // The rendering opportunities of the window, about 60 a second while
  // they are wanted: each runs the steps of frameSteps, as the scroll
  // events and the media query changes, then the animation frame
  // callbacks.
  let frameCbs = new Map(), frameId = 0, frameTimer = 0;
  const frameSteps = [];
  const runFrame = () => {
    frameTimer = 0;
    for (const step of frameSteps) step();
    const cbs = frameCbs;
    frameCbs = new Map();
    const now = N.now();
    for (const f of cbs.values()) {
      try {
        f(now);
      } catch (e) {
        report(e);
      }
    }
  };
  const wantFrame = () => {
    if (!frameTimer) frameTimer = N.setTimeout(runFrame, 16);
  };
  g.requestAnimationFrame = function requestAnimationFrame(f) {
    if (typeof f !== 'function') throw new TypeError('requestAnimationFrame takes a function');
    frameCbs.set(++frameId, f);
    wantFrame();
    return frameId;
  };
  g.cancelAnimationFrame = function cancelAnimationFrame(id) {
    frameCbs.delete(Number(id));
  };

  // ---- media query lists ----

  class MediaQueryListEvent extends Event {
    constructor(type, init) {
      if (arguments.length === 0) throw new TypeError('MediaQueryListEvent needs a type');
      super(type, init);
      init = init || {};
      this.media = init.media === undefined ? '' : String(init.media);
      this.matches = !!init.matches;
    }
  }
  Object.defineProperty(MediaQueryListEvent, 'name', { value: 'MediaQueryListEvent' });
  interfaceClass(MediaQueryListEvent, 'MediaQueryListEvent');
  g.MediaQueryListEvent = MediaQueryListEvent;
  const MQ = Symbol('mql');
  class MediaQueryList extends EventTarget {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get media() {
      return this[MQ].media;
    }
    get matches() {
      return mqlMatches(this);
    }
    addListener(f) {
      if (f !== null && f !== undefined) this.addEventListener('change', f);
    }
    removeListener(f) {
      if (f !== null && f !== undefined) this.removeEventListener('change', f);
    }
    addEventListener(...args) {
      liveMQLs.add(this);
      return EventTarget.prototype.addEventListener.apply(this, args);
    }
    get onchange() {
      return this[MQ].handler;
    }
    set onchange(v) {
      const s = this[MQ];
      s.handler = typeof v === 'function' || (typeof v === 'object' && v !== null) ? v : null;
      if (s.handler && !s.listener) {
        const self = this;
        s.listener = function (e) {
          const f = s.handler;
          return typeof f === 'function' ? f.call(self, e) : undefined;
        };
        this.addEventListener('change', s.listener);
      }
    }
  }
  Object.defineProperty(MediaQueryList.prototype, Symbol.toStringTag, { value: 'MediaQueryList', configurable: true });
  g.MediaQueryList = MediaQueryList;
  // The lists that listen for changes, which each rendering opportunity
  // evaluates again.
  const liveMQLs = new Set();
  // mqlMatches evaluates a list in the viewport of its window: size gives
  // that of a frame, null for the page's.
  const mqlMatches = (m) => {
    const s = m[MQ];
    if (!s.size) return N.matchMedia(s.media);
    const z = s.size();
    // A frame that is gone keeps its last answer.
    return z ? N.matchMedia(s.media, z[0], z[1]) : s.last;
  };
  // makeMQL makes a MediaQueryList of query q for a window whose viewport
  // size returns, null for the page's.
  let mqlCount = 0;
  const makeMQL = (q, size) => {
    const m = Object.create(MediaQueryList.prototype);
    const media = N.cssMediaList(q).join(', ');
    hidden(m, MQ, { media, size, seq: mqlCount++, handler: null, listener: null, last: false });
    m[MQ].last = mqlMatches(m);
    return m;
  };
  // evaluateMQLs fires change at the lists whose matches changed.
  const evaluateMQLs = () => {
    for (const m of [...liveMQLs].sort((a, b) => a[MQ].seq - b[MQ].seq)) {
      const now = mqlMatches(m), s = m[MQ];
      if (now === s.last) continue;
      s.last = now;
      // The event is of the realm of the list, a frame's for a frame's.
      m.dispatchEvent(inRealmOf(m, new MediaQueryListEvent('change', { media: s.media, matches: now })));
    }
  };
  frameSteps.push(stepSmooth, () => fireScrolls(), evaluateMQLs);
  g.addEventListener('resize', () => {
    if (liveMQLs.size) wantFrame();
  });
  g.requestIdleCallback = (f) => N.setTimeout(() => f({ didTimeout: false, timeRemaining: () => 50 }), 1);
  g.cancelIdleCallback = (id) => N.clearTimer(id);
  g.queueMicrotask = function queueMicrotask(f) {
    if (typeof f !== 'function') throw new TypeError("queueMicrotask takes a function");
    Promise.resolve().then(() => {
      try {
        N.microtask(f);
      } catch (e) {
        reportFor(f, e);
      }
    });
  };
  g.performance = {
    now: () => N.now(),
    timeOrigin: Date.now() - N.now(),
    mark() {},
    measure() {},
    clearMarks() {},
    clearMeasures() {},
    getEntries: () => [],
    getEntriesByType: () => [],
    getEntriesByName: () => [],
    timing: { navigationStart: Date.now() - N.now() },
    navigation: { type: 0 },
  };

  // ---- console ----

  const fmt = (args) =>
    args
      .map((a) => {
        if (typeof a === 'string') return a;
        if (a instanceof Error) return a.stack || String(a);
        if (a && a[H] !== undefined) return '<' + (a.nodeName || 'node').toLowerCase() + '>';
        try {
          return JSON.stringify(a);
        } catch (_) {
          return String(a);
        }
      })
      .join(' ');
  const counts = {}, times = {};
  g.console = {
    log: (...a) => N.log('log', fmt(a)),
    info: (...a) => N.log('info', fmt(a)),
    debug: (...a) => N.log('debug', fmt(a)),
    warn: (...a) => N.log('warn', fmt(a)),
    error: (...a) => N.log('error', fmt(a)),
    trace: (...a) => N.log('debug', fmt(a)),
    dir: (...a) => N.log('log', fmt(a)),
    dirxml: (...a) => N.log('log', fmt(a)),
    table: (...a) => N.log('log', fmt(a)),
    assert: (ok, ...a) => {
      if (!ok) N.log('error', 'Assertion failed: ' + fmt(a));
    },
    count: (l) => N.log('log', (l || 'default') + ': ' + (counts[l] = (counts[l] || 0) + 1)),
    countReset: (l) => delete counts[l],
    group() {},
    groupCollapsed() {},
    groupEnd() {},
    time: (l) => (times[l || 'default'] = N.now()),
    timeLog() {},
    timeEnd: (l) => delete times[l || 'default'],
    clear() {},
  };

  // ---- URLs ----

  // usv converts a value to a USVString of Web IDL: lone surrogates
  // become U+FFFD.
  const usv = (v) => String(v).toWellFormed();

  // The iterators of URLSearchParams and FormData go over the live list.
  const iterProto = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()));
  const makeIterator = (tag) => {
    const proto = Object.create(iterProto);
    Object.defineProperty(proto, 'next', {
      value: function next() {
        const s = this._state;
        if (!s || s.i >= s.list.length) return { value: undefined, done: true };
        const p = s.list[s.i++];
        return { value: s.kind === 'key' ? p[0] : s.kind === 'value' ? p[1] : [p[0], p[1]], done: false };
      },
      writable: true,
      configurable: true,
    });
    Object.defineProperty(proto, Symbol.toStringTag, { value: tag, configurable: true });
    return (list, kind) => {
      const it = Object.create(proto);
      hidden(it, '_state', { list, kind, i: 0 });
      return it;
    };
  };
  const paramsIterator = makeIterator('URLSearchParams Iterator');

  class URLSearchParams {
    constructor(init = '') {
      hidden(this, '_list', []);
      hidden(this, '_url', null);
      if ((typeof init === 'object' && init !== null) || typeof init === 'function') {
        const it = init[Symbol.iterator];
        if (it !== undefined && it !== null) {
          if (typeof it !== 'function') throw new TypeError('URLSearchParams: the init is not iterable');
          for (const pair of init) {
            if ((typeof pair !== 'object' || pair === null) && typeof pair !== 'function') throw new TypeError('URLSearchParams: a pair is not a sequence');
            const kv = Array.from(pair);
            if (kv.length !== 2) throw new TypeError('URLSearchParams: a pair has ' + kv.length + ' items, not 2');
            this._list.push([usv(kv[0]), usv(kv[1])]);
          }
        } else {
          for (const k of Reflect.ownKeys(init)) {
            if (typeof k !== 'string') continue;
            const d = Reflect.getOwnPropertyDescriptor(init, k);
            if (!d || !d.enumerable) continue;
            const v = init[k];
            const name = usv(k);
            const i = this._list.findIndex((p) => p[0] === name);
            if (i >= 0) this._list[i][1] = usv(v);
            else this._list.push([name, usv(v)]);
          }
        }
      } else {
        let s = usv(init);
        if (s[0] === '?') s = s.slice(1);
        this._parse(s);
      }
    }
    _parse(s) {
      this._list.length = 0;
      for (const p of N.parseForm(s)) this._list.push([p[0], p[1]]);
    }
    _update() {
      const u = this._url;
      if (!u) return;
      u._u = N.urlSet(u._u.href, 'query', this.toString());
    }
    get size() {
      return this._list.length;
    }
    append(k, v) {
      if (arguments.length < 2) throw new TypeError('append needs 2 arguments');
      this._list.push([usv(k), usv(v)]);
      this._update();
    }
    delete(k, v) {
      if (arguments.length < 1) throw new TypeError('delete needs an argument');
      k = usv(k);
      if (v !== undefined) v = usv(v);
      for (let i = this._list.length - 1; i >= 0; i--) if (this._list[i][0] === k && (v === undefined || this._list[i][1] === v)) this._list.splice(i, 1);
      this._update();
    }
    get(k) {
      if (arguments.length < 1) throw new TypeError('get needs an argument');
      k = usv(k);
      const p = this._list.find((p) => p[0] === k);
      return p ? p[1] : null;
    }
    getAll(k) {
      if (arguments.length < 1) throw new TypeError('getAll needs an argument');
      k = usv(k);
      return this._list.filter((p) => p[0] === k).map((p) => p[1]);
    }
    has(k, v) {
      if (arguments.length < 1) throw new TypeError('has needs an argument');
      k = usv(k);
      if (v !== undefined) v = usv(v);
      return this._list.some((p) => p[0] === k && (v === undefined || p[1] === v));
    }
    set(k, v) {
      if (arguments.length < 2) throw new TypeError('set needs 2 arguments');
      k = usv(k);
      v = usv(v);
      const i = this._list.findIndex((p) => p[0] === k);
      if (i < 0) this._list.push([k, v]);
      else {
        this._list[i][1] = v;
        for (let j = this._list.length - 1; j > i; j--) if (this._list[j][0] === k) this._list.splice(j, 1);
      }
      this._update();
    }
    sort() {
      // A stable sort by the code units of the names.
      const sorted = this._list.map((p, i) => [p, i]).sort((a, b) => (a[0][0] < b[0][0] ? -1 : a[0][0] > b[0][0] ? 1 : a[1] - b[1]));
      for (let i = 0; i < sorted.length; i++) this._list[i] = sorted[i][0];
      this._update();
    }
    forEach(f, self) {
      if (typeof f !== 'function') throw new TypeError('forEach needs a function');
      for (let i = 0; i < this._list.length; i++) f.call(self, this._list[i][1], this._list[i][0], this);
    }
    keys() {
      return paramsIterator(this._list, 'key');
    }
    values() {
      return paramsIterator(this._list, 'value');
    }
    entries() {
      return paramsIterator(this._list, 'key+value');
    }
    toString() {
      return N.serializeForm(this._list);
    }
  }
  Object.defineProperty(URLSearchParams.prototype, Symbol.iterator, { value: URLSearchParams.prototype.entries, writable: true, configurable: true });
  Object.defineProperty(URLSearchParams.prototype, Symbol.toStringTag, { value: 'URLSearchParams', configurable: true });
  g.URLSearchParams = URLSearchParams;

  class URL {
    constructor(u, base) {
      if (arguments.length < 1) throw new TypeError("URL constructor: at least one argument is needed");
      const r = base === undefined ? N.parseURL(usv(u)) : N.parseURL(usv(u), usv(base));
      if (r === null) throw new TypeError('Invalid URL: ' + u);
      hidden(this, '_u', r);
      const q = new URLSearchParams();
      q._parse(r.query);
      q._url = this;
      hidden(this, '_q', q);
    }
    get href() {
      return this._u.href;
    }
    set href(v) {
      const r = N.parseURL(usv(v));
      if (r === null) throw new TypeError('Invalid URL: ' + v);
      this._u = r;
      this._q._parse(r.query);
    }
    get origin() {
      return this._u.origin;
    }
    get searchParams() {
      return this._q;
    }
    toString() {
      return this._u.href;
    }
    toJSON() {
      return this._u.href;
    }
    static canParse(u, base) {
      if (arguments.length < 1) throw new TypeError('canParse needs an argument');
      return (base === undefined ? N.parseURL(usv(u)) : N.parseURL(usv(u), usv(base))) !== null;
    }
    static parse(u, base) {
      if (arguments.length < 1) throw new TypeError('parse needs an argument');
      try {
        return new URL(u, base);
      } catch (_) {
        return null;
      }
    }
    static createObjectURL() {
      return 'blob:' + originOf(N.url()) + '/' + Math.random().toString(36).slice(2);
    }
    static revokeObjectURL() {}
  }
  for (const k of ['protocol', 'username', 'password', 'host', 'hostname', 'port', 'pathname', 'search', 'hash']) {
    def(URL.prototype, k, function () {
      return this._u[k];
    }, function (v) {
      const r = N.urlSet(this._u.href, k, usv(v));
      if (r === null) return;
      this._u = r;
      if (k === 'search') this._q._parse(r.query);
    });
  }
  Object.defineProperty(URL.prototype, Symbol.toStringTag, { value: 'URL', configurable: true });
  g.URL = URL;
  g.webkitURL = URL;

  // ---- text ----

  // bytesOf copies the bytes of a BufferSource into an ArrayBuffer.
  const bytesOf = (b, what) => {
    if (b instanceof ArrayBuffer) return b.slice(0);
    if (ArrayBuffer.isView(b)) return b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength);
    if (typeof SharedArrayBuffer === 'function' && b instanceof SharedArrayBuffer) return new Uint8Array(b).slice().buffer;
    throw new TypeError(what + ': not an ArrayBuffer or a view of one');
  };
  // dict checks a dictionary argument of Web IDL.
  const dict = (o, what) => {
    if (o === undefined || o === null) return {};
    if (typeof o !== 'object' && typeof o !== 'function') throw new TypeError(what + ': the options are not an object');
    return o;
  };

  class TextEncoder {
    get encoding() {
      return 'utf-8';
    }
    encode(s = '') {
      return new Uint8Array(N.encode(usv(s)));
    }
    encodeInto(s, dest) {
      if (!(dest instanceof Uint8Array)) throw new TypeError('encodeInto: the destination is not a Uint8Array');
      const r = N.encodeInto(usv(s), dest);
      return { read: r[0], written: r[1] };
    }
  }
  Object.defineProperty(TextEncoder.prototype, Symbol.toStringTag, { value: 'TextEncoder', configurable: true });

  class TextDecoder {
    constructor(label = 'utf-8', options) {
      const o = dict(options, 'TextDecoder');
      const name = N.encodingName(String(label));
      if (name === null || name === 'replacement') throw new RangeError('TextDecoder: unknown encoding ' + label);
      hidden(this, '_name', name);
      hidden(this, '_fatal', !!o.fatal);
      hidden(this, '_ignoreBOM', !!o.ignoreBOM);
      hidden(this, '_dec', N.newDecoder(name, this._fatal, this._ignoreBOM));
    }
    get encoding() {
      return this._name.toLowerCase();
    }
    get fatal() {
      return this._fatal;
    }
    get ignoreBOM() {
      return this._ignoreBOM;
    }
    decode(b, options) {
      const o = dict(options, 'decode');
      const buf = b === undefined ? new ArrayBuffer(0) : bytesOf(b, 'decode');
      return N.decodeChunk(this._dec, buf, !!o.stream);
    }
  }
  Object.defineProperty(TextDecoder.prototype, Symbol.toStringTag, { value: 'TextDecoder', configurable: true });
  Object.assign(g, { TextEncoder, TextDecoder });

  // ---- requests ----

  // Headers, as the Fetch standard has them: a list of names and values
  // in order, with a guard that drops or refuses what a script may not
  // set, combined and sorted when iterated over.
  const byteString = (v) => {
    const s = String(v);
    if (/[^\x00-\xff]/.test(s)) throw new TypeError('not a ByteString: ' + s);
    return s;
  };
  const headerToken = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;
  const normalizeValue = (v) => v.replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, '');
  const validName = (n) => headerToken.test(n);
  const validValue = (v) => !/[\0\n\r]/.test(v);
  const forbiddenRequest = new Set(['accept-charset', 'accept-encoding', 'access-control-request-headers', 'access-control-request-method', 'connection', 'content-length', 'cookie', 'cookie2', 'date', 'dnt', 'expect', 'host', 'keep-alive', 'origin', 'referer', 'set-cookie', 'te', 'trailer', 'transfer-encoding', 'upgrade', 'via', 'available-dictionary', 'dictionary-id']);
  const forbiddenRequestHeader = (name, value) => {
    const n = name.toLowerCase();
    if (forbiddenRequest.has(n) || n.startsWith('proxy-') || n.startsWith('sec-')) return true;
    if (n === 'x-http-method' || n === 'x-http-method-override' || n === 'x-method-override') {
      return value.split(',').some((m) => /^(connect|trace|track)$/i.test(normalizeValue(m)));
    }
    return false;
  };
  const forbiddenResponse = (name) => /^set-cookie2?$/i.test(name);
  // corsSafelisted is the CORS-safelisted request-header check.
  const corsSafelisted = (name, value) => {
    if (value.length > 128) return false;
    switch (name.toLowerCase()) {
      case 'accept':
        return !/[\x00-\x08\x0a-\x1f"():<>?@[\\\]{}\x7f]/.test(value);
      case 'accept-language':
      case 'content-language':
        return /^[0-9A-Za-z *,\-.;=]*$/.test(value);
      case 'content-type': {
        if (/[\x00-\x08\x0a-\x1f"():<>?@[\\\]{}\x7f]/.test(value)) return false;
        const mt = value.split(';')[0].trim().toLowerCase();
        return mt === 'application/x-www-form-urlencoded' || mt === 'multipart/form-data' || mt === 'text/plain';
      }
      case 'range':
        return /^bytes=\d+-\d*$/.test(value) && (() => {
          const [a, b] = value.slice(6).split('-');
          return b === '' || +a <= +b;
        })();
    }
    return false;
  };
  const noCORSName = (n) => /^(accept|accept-language|content-language|content-type)$/i.test(n);
  const headersState = new WeakMap();
  const stateOfHeaders = (h) => {
    const st = h && typeof h === 'object' ? headersState.get(h) : undefined;
    if (!st) throw new TypeError('not a Headers object');
    return st;
  };
  // sortAndCombine gives the pairs to iterate over: lower-case names in
  // order, values combined, but each set-cookie on its own.
  const sortAndCombine = (list) => {
    const names = [...new Set(list.map((p) => p[0].toLowerCase()))].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
    const out = [];
    for (const n of names) {
      if (n === 'set-cookie') {
        for (const p of list) if (p[0].toLowerCase() === n) out.push([n, p[1]]);
      } else {
        out.push([n, list.filter((p) => p[0].toLowerCase() === n).map((p) => p[1]).join(', ')]);
      }
    }
    return out;
  };
  const headersFill = (h, init) => {
    if (init === undefined) return;
    if (init === null || (typeof init !== 'object' && typeof init !== 'function')) throw new TypeError('Headers takes a sequence or a record');
    const it = init[Symbol.iterator];
    if (it !== undefined && it !== null) {
      if (typeof it !== 'function') throw new TypeError('Headers: the iterator is not callable');
      const pairs = [];
      for (const pair of init) {
        if (pair === null || typeof pair !== 'object' || typeof pair[Symbol.iterator] !== 'function') throw new TypeError('Headers: a header is not a sequence');
        const a = Array.from(pair);
        if (a.length !== 2) throw new TypeError('Headers: a header is not a name and a value');
        pairs.push([byteString(a[0]), byteString(a[1])]);
      }
      for (const [k, v] of pairs) headersAppend(h, k, v);
      return;
    }
    const pairs = [];
    for (const k of Reflect.ownKeys(init)) {
      const d = Reflect.getOwnPropertyDescriptor(init, k);
      if (d === undefined || !d.enumerable) continue;
      if (typeof k === 'symbol') throw new TypeError('Headers: a symbol key');
      pairs.push([byteString(k), byteString(init[k])]);
    }
    for (const [k, v] of pairs) headersAppend(h, k, v);
  };
  const headersAppend = (h, name, value) => {
    const st = stateOfHeaders(h);
    value = normalizeValue(value);
    if (!validName(name) || !validValue(value)) throw new TypeError('invalid header: ' + name);
    if (st.guard === 'immutable') throw new TypeError('the headers are immutable');
    if (st.guard === 'request' && forbiddenRequestHeader(name, value)) return;
    if (st.guard === 'request-no-cors') {
      const old = headersGet(st.list, name);
      const tmp = old === null ? value : old + ', ' + value;
      if (!corsSafelisted(name, tmp)) return;
    }
    if (st.guard === 'response' && forbiddenResponse(name)) return;
    // The name keeps the case of the first one of its kind.
    const first = st.list.find((p) => p[0].toLowerCase() === name.toLowerCase());
    st.list.push([first ? first[0] : name, value]);
    if (st.guard === 'request-no-cors') removePrivileged(st);
  };
  const removePrivileged = (st) => {
    st.list = st.list.filter((p) => p[0].toLowerCase() !== 'range');
  };
  const headersGet = (list, name) => {
    const n = name.toLowerCase();
    const vs = list.filter((p) => p[0].toLowerCase() === n).map((p) => p[1]);
    return vs.length ? vs.join(', ') : null;
  };
  // newHeaders makes a Headers object with a guard and pairs, as the
  // objects of requests and responses are.
  const newHeaders = (guard, init) => {
    const h = new Headers();
    const st = stateOfHeaders(h);
    if (guard === 'immutable') {
      for (const [k, v] of init || []) st.list.push([k, v]);
    } else {
      st.guard = guard;
      headersFill(h, init);
    }
    st.guard = guard;
    return h;
  };
  const headersToken = {};
  class Headers {
    constructor(init) {
      headersState.set(this, { list: [], guard: 'none' });
      headersFill(this, init);
    }
    append(name, value) {
      headersAppend(this, byteString(name), byteString(value));
    }
    delete(name) {
      const st = stateOfHeaders(this);
      name = byteString(name);
      if (!validName(name)) throw new TypeError('invalid header name: ' + name);
      if (st.guard === 'immutable') throw new TypeError('the headers are immutable');
      if (st.guard === 'request' && forbiddenRequestHeader(name, '')) return;
      if (st.guard === 'request-no-cors' && !noCORSName(name) && !/^range$/i.test(name)) return;
      if (st.guard === 'response' && forbiddenResponse(name)) return;
      const n = name.toLowerCase();
      if (!st.list.some((p) => p[0].toLowerCase() === n)) return;
      st.list = st.list.filter((p) => p[0].toLowerCase() !== n);
      if (st.guard === 'request-no-cors') removePrivileged(st);
    }
    get(name) {
      name = byteString(name);
      if (!validName(name)) throw new TypeError('invalid header name: ' + name);
      return headersGet(stateOfHeaders(this).list, name);
    }
    getSetCookie() {
      return stateOfHeaders(this).list.filter((p) => p[0].toLowerCase() === 'set-cookie').map((p) => p[1]);
    }
    has(name) {
      name = byteString(name);
      if (!validName(name)) throw new TypeError('invalid header name: ' + name);
      const n = name.toLowerCase();
      return stateOfHeaders(this).list.some((p) => p[0].toLowerCase() === n);
    }
    set(name, value) {
      const st = stateOfHeaders(this);
      name = byteString(name);
      value = normalizeValue(byteString(value));
      if (!validName(name) || !validValue(value)) throw new TypeError('invalid header: ' + name);
      if (st.guard === 'immutable') throw new TypeError('the headers are immutable');
      if (st.guard === 'request' && forbiddenRequestHeader(name, value)) return;
      if (st.guard === 'request-no-cors' && !corsSafelisted(name, value)) return;
      if (st.guard === 'response' && forbiddenResponse(name)) return;
      const n = name.toLowerCase();
      const i = st.list.findIndex((p) => p[0].toLowerCase() === n);
      if (i < 0) st.list.push([name, value]);
      else {
        st.list[i] = [st.list[i][0], value];
        st.list = st.list.filter((p, j) => j <= i || p[0].toLowerCase() !== n);
      }
      if (st.guard === 'request-no-cors') removePrivileged(st);
    }
    forEach(f, self) {
      if (typeof f !== 'function') throw new TypeError('forEach takes a function');
      const st = stateOfHeaders(this);
      for (let i = 0; ; i++) {
        const pairs = sortAndCombine(st.list);
        if (i >= pairs.length) break;
        f.call(self, pairs[i][1], pairs[i][0], this);
      }
    }
    get _list() {
      return stateOfHeaders(this).list;
    }
  }
  // The iterators of Headers see changes made while they go, as the
  // iterators of Web IDL do.
  const HeadersIteratorPrototype = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())));
  const headersIter = new WeakMap();
  Object.defineProperty(HeadersIteratorPrototype, 'next', {
    value: function next() {
      const it = headersIter.get(this);
      if (!it) throw new TypeError('not a Headers iterator');
      const pairs = sortAndCombine(stateOfHeaders(it.target).list);
      if (it.index >= pairs.length) return { value: undefined, done: true };
      const p = pairs[it.index++];
      return { value: it.kind === 'key' ? p[0] : it.kind === 'value' ? p[1] : [p[0], p[1]], done: false };
    },
    writable: true, enumerable: true, configurable: true,
  });
  Object.defineProperty(HeadersIteratorPrototype, Symbol.toStringTag, { value: 'Headers Iterator', configurable: true });
  const headersIterator = (kind) =>
    function () {
      stateOfHeaders(this);
      const it = Object.create(HeadersIteratorPrototype);
      headersIter.set(it, { target: this, kind, index: 0 });
      return it;
    };
  for (const [name, kind] of [['keys', 'key'], ['values', 'value'], ['entries', 'key+value']]) {
    Object.defineProperty(Headers.prototype, name, { value: headersIterator(kind), writable: true, enumerable: true, configurable: true });
  }
  Object.defineProperty(Headers.prototype, Symbol.iterator, { value: Headers.prototype.entries, writable: true, enumerable: false, configurable: true });
  for (const k of ['append', 'delete', 'get', 'getSetCookie', 'has', 'set', 'forEach']) {
    Object.defineProperty(Headers.prototype, k, { enumerable: true });
  }
  Object.defineProperty(Headers.prototype, '_list', { enumerable: false });
  Object.defineProperty(Headers.prototype, Symbol.toStringTag, { value: 'Headers', configurable: true });
  void headersToken;

  class Blob {
    constructor(parts, opts) {
      const enc = new TextEncoder();
      const chunks = (parts || []).map((p) => (isA(p, Blob) ? p._bytes : p instanceof ArrayBuffer ? new Uint8Array(p) : ArrayBuffer.isView(p) ? new Uint8Array(p.buffer, p.byteOffset, p.byteLength) : enc.encode(String(p))));
      const size = chunks.reduce((n, c) => n + c.length, 0);
      const bytes = new Uint8Array(size);
      let at = 0;
      for (const c of chunks) {
        bytes.set(c, at);
        at += c.length;
      }
      hidden(this, '_bytes', bytes);
      this.type = (opts && opts.type ? String(opts.type) : '').toLowerCase();
    }
    get size() {
      return this._bytes.length;
    }
    text() {
      return Promise.resolve(new TextDecoder().decode(this._bytes));
    }
    arrayBuffer() {
      return Promise.resolve(this._bytes.slice().buffer);
    }
    slice(a, b, type) {
      return new Blob([this._bytes.slice(a, b)], { type });
    }
  }
  class File extends Blob {
    constructor(parts, name, opts) {
      super(parts, opts);
      this.name = String(name);
      this.lastModified = (opts && opts.lastModified) || Date.now();
    }
  }
  class FormData {
    constructor(form, submitter) {
      hidden(this, '_list', []);
      if (form === undefined) return;
      if (!isHTML(form, 'form')) throw new TypeError('not a form');
      if (submitter !== undefined && submitter !== null) checkSubmitter(form, submitter);
      if (entryList(form, submitter || null, this) === null) throw new DOMException('the entry list of the form is being made', 'InvalidStateError');
    }
  }
  for (const k of ['append', 'delete', 'get', 'getAll', 'has', 'set', 'forEach', 'keys', 'values', 'entries', Symbol.iterator]) {
    FormData.prototype[k] = URLSearchParams.prototype[k];
  }
  FormData.prototype._update = function () {};
  // The entries of FormData are strings and files.
  const formEntry = (args) => {
    const [name, value, filename] = args;
    if (args.length < 2) throw new TypeError('FormData needs a name and a value');
    if (isA(value, Blob)) {
      if (args.length < 3 && value instanceof File) return [usv(name), value];
      const fname = args.length >= 3 ? usv(filename) : value instanceof File ? value.name : 'blob';
      return [usv(name), new File([value], fname, { type: value.type, lastModified: value.lastModified })];
    }
    if (args.length > 2) throw new TypeError('a file name needs a Blob');
    return [usv(name), usv(value)];
  };
  FormData.prototype.append = function append(name, value, filename) {
    this._list.push(formEntry(arguments));
  };
  FormData.prototype.set = function set(name, value, filename) {
    const e = formEntry(arguments);
    const i = this._list.findIndex((p) => p[0] === e[0]);
    if (i < 0) {
      this._list.push(e);
      return;
    }
    this._list[i] = e;
    for (let k = this._list.length - 1; k > i; k--) if (this._list[k][0] === e[0]) this._list.splice(k, 1);
  };
  FormData.prototype.delete = function (name) {
    name = usv(name);
    for (let i = this._list.length - 1; i >= 0; i--) if (this._list[i][0] === name) this._list.splice(i, 1);
  };
  Object.assign(g, { Headers, Blob, File, FormData });

  // bodyOf turns what a script sends into a string or bytes and its type.
  const bodyOf = (b) => {
    if (b === undefined || b === null) return [undefined, null];
    if (typeof b === 'string') return [b, 'text/plain;charset=UTF-8'];
    if (isA(b, URLSearchParams)) return [b.toString(), 'application/x-www-form-urlencoded;charset=UTF-8'];
    if (isA(b, FormData)) {
      // multipart/form-data, as the HTML standard encodes it.
      const boundary = '----web4winFormBoundary' + Math.random().toString(36).slice(2) + Date.now().toString(36);
      const escName = (n) => n.replace(/\n/g, '%0A').replace(/\r/g, '%0D').replace(/"/g, '%22');
      let out = '';
      for (const [k, v] of b._list) out += '--' + boundary + '\r\nContent-Disposition: form-data; name="' + escName(k.replace(/\r\n|\r|\n/g, '\r\n')) + '"\r\n\r\n' + String(v).replace(/\r\n|\r|\n/g, '\r\n') + '\r\n';
      out += '--' + boundary + '--\r\n';
      return [out, 'multipart/form-data; boundary=' + boundary];
    }
    if (isA(b, Blob)) return [b._bytes.slice().buffer, b.type || null];
    if (b instanceof ArrayBuffer) return [b, null];
    if (ArrayBuffer.isView(b)) return [b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength), null];
    return [String(b), 'text/plain;charset=UTF-8'];
  };

  // AbortSignal, as the DOM has it: a signal made by AbortSignal.any
  // depends on the signals it was made of, or on those they depend on, and
  // aborts with them, after them.
  const signalToken = {};
  const signals = new WeakMap(); // the state of each signal
  const signalOf = (s) => {
    const st = s && typeof s === 'object' ? signals.get(s) : undefined;
    if (!st) throw new TypeError('not an AbortSignal');
    return st;
  };
  const newSignal = () => new AbortSignal(signalToken);
  // abortSignal aborts a signal and those that depend on it: the reasons
  // are set first, then each fires its event.
  const abortSignal = (s, reason) => {
    const st = signalOf(s);
    if (st.aborted) return;
    st.aborted = true;
    st.reason = reason === undefined ? new DOMException('signal is aborted without reason', 'AbortError') : reason;
    const deps = [];
    for (const d of st.deps) {
      const ds = signals.get(d);
      if (ds && !ds.aborted) {
        ds.aborted = true;
        ds.reason = st.reason;
        deps.push(d);
      }
    }
    for (const x of [s, ...deps]) {
      const xs = signals.get(x);
      const algs = xs.algorithms.splice(0);
      for (const f of algs) f();
      const ev = new Event('abort');
      ev._trusted = true;
      dispatch(x, ev);
    }
  };
  class AbortSignal extends EventTarget {
    constructor(token) {
      if (token !== signalToken) throw new TypeError('Illegal constructor');
      super();
      signals.set(this, { aborted: false, reason: undefined, algorithms: [], deps: new Set(), dependent: false, sources: new Set() });
      this.onabort = null;
    }
    get aborted() {
      return signalOf(this).aborted;
    }
    get reason() {
      return signalOf(this).reason;
    }
    throwIfAborted() {
      const st = signalOf(this);
      if (st.aborted) throw st.reason;
    }
    static abort(reason) {
      const s = newSignal();
      const st = signals.get(s);
      st.aborted = true;
      st.reason = reason === undefined ? new DOMException('signal is aborted without reason', 'AbortError') : reason;
      return s;
    }
    static timeout(ms) {
      ms = Number(ms);
      if (!isFinite(ms) || ms < 0 || ms > Number.MAX_SAFE_INTEGER) throw new TypeError('the timeout is not a valid number');
      const s = newSignal();
      // The timer of a frame that is gone does not run.
      const R = curRealm;
      g.setTimeout(() => {
        if (R !== null && !R.active()) return;
        const e = new DOMException('signal timed out', 'TimeoutError');
        abortSignal(s, R === null ? e : fixError(R, e));
      }, Math.floor(ms));
      return s;
    }
    static any(list) {
      if (list === null || typeof list !== 'object' || typeof list[Symbol.iterator] !== 'function') throw new TypeError('AbortSignal.any takes a sequence of signals');
      const all = Array.from(list);
      all.forEach(signalOf);
      const s = newSignal();
      const st = signals.get(s);
      for (const x of all) {
        const xs = signals.get(x);
        if (xs.aborted) {
          st.aborted = true;
          st.reason = xs.reason;
          return s;
        }
      }
      st.dependent = true;
      for (const x of all) {
        const xs = signals.get(x);
        const from = xs.dependent ? xs.sources : [x];
        for (const src of from) {
          st.sources.add(src);
          signals.get(src).deps.add(s);
        }
      }
      return s;
    }
  }
  Object.defineProperty(AbortSignal.prototype, Symbol.toStringTag, { value: 'AbortSignal', configurable: true });
  const controllerSignals = new WeakMap();
  class AbortController {
    constructor() {
      controllerSignals.set(this, newSignal());
    }
    get signal() {
      const s = controllerSignals.get(this);
      if (!s) throw new TypeError('not an AbortController');
      return s;
    }
    abort(reason) {
      abortSignal(this.signal, reason);
    }
  }
  Object.defineProperty(AbortController.prototype, Symbol.toStringTag, { value: 'AbortController', configurable: true });
  Object.assign(g, { AbortSignal, AbortController });

  class Response {
    constructor(body, init) {
      init = init || {};
      const [b, type] = bodyOf(body);
      const buf = b === undefined ? new ArrayBuffer(0) : typeof b === 'string' ? N.encode(b) : b;
      hidden(this, '_buf', buf);
      hidden(this, '_used', false);
      this.status = init.status === undefined ? 200 : init.status;
      this.statusText = init.statusText || '';
      this.headers = init._headers || newHeaders('response', init.headers);
      if (type && !this.headers.has('content-type')) this.headers.set('content-type', type);
      this.url = '';
      this.redirected = false;
      this.type = 'default';
    }
    get ok() {
      return this.status >= 200 && this.status < 300;
    }
    get bodyUsed() {
      return this._used;
    }
    get body() {
      return null;
    }
    _take() {
      if (this._used) return Promise.reject(new TypeError('the body was read'));
      this._used = true;
      return Promise.resolve(this._buf);
    }
    arrayBuffer() {
      return this._take();
    }
    text() {
      // Bodies are UTF-8, whatever their type says.
      return this._take().then((b) => N.utf8(b, true));
    }
    json() {
      return this.text().then((t) => JSON.parse(t));
    }
    blob() {
      return this._take().then((b) => new Blob([b], { type: this.headers.get('content-type') || '' }));
    }
    formData() {
      return this._take().then((b) => formBody(N.utf8(b, false)));
    }
    clone() {
      const r = new Response(null, { status: this.status, statusText: this.statusText, _headers: newHeaders(stateOfHeaders(this.headers).guard === 'immutable' ? 'immutable' : 'response', this.headers._list.map((p) => [p[0], p[1]])) });
      r._buf = this._buf;
      r.url = this.url;
      r.type = this.type;
      return r;
    }
    static json(data, init) {
      const r = new Response(JSON.stringify(data), init);
      r.headers.set('content-type', 'application/json');
      return r;
    }
    static error() {
      const r = new Response(null, { status: 0 });
      r.type = 'error';
      return r;
    }
    static redirect(u, status) {
      return new Response(null, { status: status || 302, headers: { location: String(u) } });
    }
  }
  class Request {
    constructor(input, init) {
      init = init || {};
      if (isA(input, Request)) {
        init = Object.assign({ method: input.method, headers: input.headers, body: input._body, credentials: input.credentials, mode: input.mode, redirect: input.redirect, signal: input.signal }, init);
        input = input.url;
      }
      // The URL parser of fetch encodes the query in UTF-8.
      const r = N.resolve(usv(input), N.baseURL());
      if (r === null) throw new TypeError('Invalid URL: ' + input);
      this.url = r;
      let method = init.method === undefined ? 'GET' : byteString(init.method);
      if (!headerToken.test(method)) throw new TypeError('invalid method: ' + method);
      if (/^(connect|trace|track)$/i.test(method)) throw new TypeError('forbidden method: ' + method);
      if (/^(delete|get|head|options|post|put)$/i.test(method)) method = method.toUpperCase();
      this.method = method;
      const mode = init.mode === undefined ? 'cors' : String(init.mode);
      if (!['same-origin', 'no-cors', 'cors', 'navigate'].includes(mode)) throw new TypeError('invalid mode: ' + mode);
      if (mode === 'navigate') throw new TypeError('the mode of a Request cannot be navigate');
      if (mode === 'no-cors' && !/^(GET|HEAD|POST)$/.test(method)) throw new TypeError('a no-cors request is GET, HEAD or POST');
      this.mode = mode;
      this.headers = newHeaders(mode === 'no-cors' ? 'request-no-cors' : 'request', isA(init.headers, Headers) ? init.headers._list.map((p) => [p[0], p[1]]) : init.headers);
      this.credentials = init.credentials || 'same-origin';
      this.cache = init.cache || 'default';
      this.redirect = init.redirect || 'follow';
      this.referrer = 'about:client';
      this.signal = init.signal || newSignal();
      hidden(this, '_body', init.body);
    }
    clone() {
      return new Request(this);
    }
    text() {
      return Promise.resolve(this._body === undefined ? '' : String(this._body));
    }
    json() {
      return this.text().then(JSON.parse);
    }
    formData() {
      return this.text().then(formBody);
    }
  }
  // formBody parses an application/x-www-form-urlencoded body.
  const formBody = (t) => {
    const f = new FormData();
    for (const p of N.parseForm(t)) f.append(p[0], p[1]);
    return f;
  };
  Object.assign(g, { Response, Request });

  g.fetch = (input, init) =>
    new Promise((resolve, reject) => {
      let req;
      try {
        req = new Request(input, init);
      } catch (e) {
        reject(e);
        return;
      }
      if (req.signal.aborted) {
        reject(req.signal.reason);
        return;
      }
      const [body, type] = bodyOf(req._body);
      if (type && !req.headers.has('content-type')) req.headers.set('content-type', type);
      const id = N.request({ method: req.method, url: req.url, headers: req.headers._list, body, credentials: req.credentials, mode: req.mode, redirect: req.redirect }, (a) => {
        if (req.signal.aborted) return;
        if (a.error !== undefined) {
          reject(new TypeError('Failed to fetch: ' + a.error));
          return;
        }
        const opaque = a.type === 'opaque' || a.type === 'opaqueredirect';
        const r = new Response(null, { status: 200, statusText: a.statusText, _headers: newHeaders('immutable', opaque ? [] : a.headers) });
        r.status = a.status;
        r._buf = opaque ? new ArrayBuffer(0) : a.body;
        r.url = a.type === 'opaque' ? '' : a.url.replace(/#.*$/, '');
        r.redirected = !!a.redirected;
        r.type = a.type || 'basic';
        resolve(r);
      });
      req.signal.addEventListener('abort', () => {
        N.abort(id);
        reject(req.signal.reason);
      });
    });

  // XMLHttpRequest, as the XMLHttpRequest standard has it: the states and
  // the order of the events, the upload events, timeouts, aborts and
  // network errors, and the response as text, JSON, bytes, a Blob or a
  // document. The body arrives whole, so there is one progress event.
  class XMLHttpRequestEventTarget extends EventTarget {}
  for (const t of ['loadstart', 'progress', 'abort', 'error', 'load', 'timeout', 'loadend']) {
    Object.defineProperty(XMLHttpRequestEventTarget.prototype, 'on' + t, {
      get() {
        return this['_on' + t] === undefined ? null : this['_on' + t];
      },
      set(f) {
        hidden(this, '_on' + t, typeof f === 'function' || (f !== null && typeof f === 'object') ? f : null);
      },
      enumerable: true, configurable: true,
    });
  }
  const xhrToken = {};
  class XMLHttpRequestUpload extends XMLHttpRequestEventTarget {
    constructor(token) {
      if (token !== xhrToken) throw new TypeError('Illegal constructor');
      super();
    }
  }
  Object.defineProperty(XMLHttpRequestUpload.prototype, Symbol.toStringTag, { value: 'XMLHttpRequestUpload', configurable: true });
  const xhrState = new WeakMap();
  const xhrOf = (x) => {
    const st = x && typeof x === 'object' ? xhrState.get(x) : undefined;
    if (!st) throw new TypeError('not an XMLHttpRequest');
    return st;
  };
  const hasListeners = (t) => Object.values(listenersOf(t)).some((a) => a.length > 0) || ['loadstart', 'progress', 'abort', 'error', 'load', 'timeout', 'loadend'].some((k) => t['_on' + k]);
  const fireProgress = (t, type, loaded, total) => {
    const ev = new ProgressEvent(type, { loaded, total, lengthComputable: total !== 0 });
    ev._trusted = true;
    dispatch(t, ev);
  };
  // mimeParams parses a MIME type into its essence and parameters, or
  // returns null for one that cannot be parsed.
  const parseMime = (input) => {
    let s = input.replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, '');
    let i = s.indexOf('/');
    if (i <= 0) return null;
    const type = s.slice(0, i);
    if (!headerToken.test(type)) return null;
    let j = s.indexOf(';', i + 1);
    if (j < 0) j = s.length;
    const sub = s.slice(i + 1, j).replace(/[\t\n\r ]+$/, '');
    if (!headerToken.test(sub)) return null;
    const mt = { essence: (type + '/' + sub).toLowerCase(), params: [] };
    let pos = j;
    while (pos < s.length) {
      pos++; // the ;
      while (pos < s.length && /[\t\n\r ]/.test(s[pos])) pos++;
      let k = pos;
      while (pos < s.length && s[pos] !== ';' && s[pos] !== '=') pos++;
      const name = s.slice(k, pos).toLowerCase();
      if (pos >= s.length) break;
      if (s[pos] === ';') continue;
      pos++; // the =
      let value;
      if (s[pos] === '"') {
        value = '';
        pos++;
        while (pos < s.length) {
          const c = s[pos];
          if (c === '\\') {
            pos++;
            if (pos >= s.length) {
              value += '\\';
              break;
            }
            value += s[pos++];
          } else if (c === '"') {
            pos++;
            break;
          } else value += s[pos++];
        }
        while (pos < s.length && s[pos] !== ';') pos++;
      } else {
        k = pos;
        while (pos < s.length && s[pos] !== ';') pos++;
        value = s.slice(k, pos).replace(/[\t\n\r ]+$/, '');
        if (value === '') continue;
      }
      if (name !== '' && headerToken.test(name) && /^[\t\x20-\x7e\x80-\xff]*$/.test(value) && !mt.params.some((p) => p[0] === name)) mt.params.push([name, value]);
    }
    return mt;
  };
  const serializeMime = (mt) =>
    mt.essence + mt.params.map((p) => ';' + p[0] + '=' + (p[1] !== '' && headerToken.test(p[1]) ? p[1] : '"' + p[1].replace(/(["\\])/g, '\\$1') + '"')).join('');
  const mimeCharset = (mt) => {
    const p = mt && mt.params.find((x) => x[0] === 'charset');
    return p ? p[1] : null;
  };
  const isXMLMime = (e) => e === 'text/xml' || e === 'application/xml' || /\+xml$/.test(e);
  class XMLHttpRequest extends XMLHttpRequestEventTarget {
    constructor() {
      super();
      xhrState.set(this, {
        state: 0, send: false, sync: false, method: 'GET', url: null, headers: [], timeout: 0, credentials: false,
        upload: new XMLHttpRequestUpload(xhrToken), uploadComplete: false, uploadListener: false, timedOut: false,
        type: '', res: null, override: null, gen: 0, id: 0, json: undefined, doc: undefined,
      });
      hidden(this, '_onreadystatechange', null);
    }
    get onreadystatechange() {
      return this._onreadystatechange;
    }
    set onreadystatechange(f) {
      this._onreadystatechange = typeof f === 'function' || (f !== null && typeof f === 'object') ? f : null;
    }
    get readyState() {
      return xhrOf(this).state;
    }
    get upload() {
      return xhrOf(this).upload;
    }
    get timeout() {
      return xhrOf(this).timeout;
    }
    set timeout(v) {
      const st = xhrOf(this);
      if (st.sync && st.state !== 0) throw new DOMException('a synchronous request has no timeout', 'InvalidAccessError');
      st.timeout = Number(v) >>> 0;
    }
    get withCredentials() {
      return xhrOf(this).credentials;
    }
    set withCredentials(v) {
      const st = xhrOf(this);
      if ((st.state !== 0 && st.state !== 1) || st.send) throw new DOMException('the request was sent', 'InvalidStateError');
      st.credentials = !!v;
    }
    get responseType() {
      return xhrOf(this).type;
    }
    set responseType(v) {
      const st = xhrOf(this);
      v = String(v);
      if (!['', 'arraybuffer', 'blob', 'document', 'json', 'text'].includes(v)) return;
      if (st.state === 3 || st.state === 4) throw new DOMException('the response is loading', 'InvalidStateError');
      if (st.sync && st.state !== 0) throw new DOMException('a synchronous request has no response type', 'InvalidAccessError');
      st.type = v;
    }
    get status() {
      const r = xhrOf(this).res;
      return r && !r.error ? r.status : 0;
    }
    get statusText() {
      const r = xhrOf(this).res;
      return r && !r.error ? r.statusText : '';
    }
    get responseURL() {
      const r = xhrOf(this).res;
      return r && !r.error && r.url ? r.url.replace(/#.*$/, '') : '';
    }
    open(method, u, async, username, password) {
      const st = xhrOf(this);
      method = byteString(method);
      u = usv(u);
      if (!headerToken.test(method)) throw new DOMException('invalid method: ' + method, 'SyntaxError');
      if (/^(connect|trace|track)$/i.test(method)) throw new DOMException('forbidden method: ' + method, 'SecurityError');
      if (/^(delete|get|head|options|post|put)$/i.test(method)) method = method.toUpperCase();
      let r = N.resolve(u, N.baseURL());
      if (r === null) throw new DOMException('Invalid URL: ' + u, 'SyntaxError');
      if (arguments.length < 3) async = true;
      else {
        async = !!async;
        const user = username === undefined || username === null ? null : usv(username);
        const pass = password === undefined || password === null ? null : usv(password);
        if ((user !== null || pass !== null) && /^https?:\/\//i.test(r)) {
          const url = new URL(r);
          if (user !== null) url.username = user;
          if (pass !== null) url.password = pass;
          r = url.href;
        }
      }
      if (!async && (st.timeout !== 0 || st.type !== '')) throw new DOMException('a synchronous request has no timeout or response type', 'InvalidAccessError');
      if (st.id) N.abort(st.id);
      st.gen++;
      Object.assign(st, { send: false, uploadListener: false, method, url: r, sync: !async, headers: [], res: null, override: null, json: undefined, doc: undefined, timedOut: false });
      if (st.state !== 1) {
        st.state = 1;
        this._fire('readystatechange');
      }
    }
    setRequestHeader(k, v) {
      if (arguments.length < 2) throw new TypeError('setRequestHeader takes a name and a value');
      const st = xhrOf(this);
      if (st.state !== 1 || st.send) throw new DOMException('the request is not open', 'InvalidStateError');
      k = byteString(k);
      v = normalizeValue(byteString(v));
      if (!validName(k)) throw new DOMException('invalid header name: ' + k, 'SyntaxError');
      if (!validValue(v)) throw new DOMException('invalid header value', 'SyntaxError');
      if (forbiddenRequestHeader(k, v)) return;
      // A header set again gets the values combined.
      const i = st.headers.findIndex((p) => p[0].toLowerCase() === k.toLowerCase());
      if (i >= 0) st.headers[i] = [st.headers[i][0], st.headers[i][1] + ', ' + v];
      else st.headers.push([k, v]);
    }
    _fire(type, loaded, total) {
      if (type === 'readystatechange') {
        const ev = new Event(type);
        ev._trusted = true;
        dispatch(this, ev);
        return;
      }
      fireProgress(this, type, loaded || 0, total || 0);
    }
    send(body) {
      const st = xhrOf(this);
      if (st.state !== 1 || st.send) throw new DOMException('the request is not open', 'InvalidStateError');
      if (st.method === 'GET' || st.method === 'HEAD') body = null;
      let b, type;
      if (body !== null && body !== undefined && isA(body, Node) && body.nodeType === Node.DOCUMENT_NODE) {
        let text;
        try {
          text = body.contentType === 'text/html' || body instanceof HTMLDocument ? body.documentElement ? body.documentElement.outerHTML : '' : new XMLSerializer().serializeToString(body);
        } catch (e) {
          text = '';
        }
        b = N.encode(String(text).toWellFormed());
        type = body.contentType === 'text/html' ? 'text/html;charset=UTF-8' : 'application/xml;charset=UTF-8';
      } else {
        [b, type] = bodyOf(body);
        if (typeof b === 'string') b = N.encode(b.toWellFormed());
      }
      const headers = st.headers.slice();
      const ct = headers.findIndex((h) => h[0].toLowerCase() === 'content-type');
      if (ct >= 0 && b !== undefined && (typeof body === 'string' || isA(body, URLSearchParams) || (isA(body, Node) && body.nodeType === Node.DOCUMENT_NODE))) {
        // A charset of the author's type becomes UTF-8.
        const mt = parseMime(headers[ct][1]);
        if (mt && mimeCharset(mt) !== null && mimeCharset(mt).toLowerCase() !== 'utf-8') {
          mt.params.find((p) => p[0] === 'charset')[1] = 'UTF-8';
          headers[ct] = [headers[ct][0], serializeMime(mt)];
        }
      } else if (ct < 0 && type) headers.push(['Content-Type', type]);
      st.uploadListener = !st.sync && hasListeners(st.upload);
      st.uploadComplete = b === undefined;
      st.timedOut = false;
      const size = b === undefined ? 0 : b.byteLength;
      const req = { method: st.method, url: st.url, headers, body: b, credentials: st.credentials ? 'include' : 'same-origin', mode: 'cors', preflight: st.uploadListener };
      const gen = ++st.gen;
      const done = (a) => {
        if (gen !== st.gen) return;
        st.id = 0;
        if (a.error !== undefined) {
          this._error(st, st.timedOut ? 'timeout' : 'error', st.timedOut ? 'TimeoutError' : 'NetworkError', a.error);
          return;
        }
        st.res = { status: a.status, statusText: a.statusText, url: a.url, headers: a.headers, body: a.body };
        if (st.sync) {
          st.state = 4;
          st.send = false;
          this._fire('readystatechange');
          this._fire('load', a.body.byteLength, a.body.byteLength);
          this._fire('loadend', a.body.byteLength, a.body.byteLength);
          return;
        }
        if (!st.uploadComplete) {
          st.uploadComplete = true;
          if (st.uploadListener) {
            fireProgress(st.upload, 'progress', size, size);
            fireProgress(st.upload, 'load', size, size);
            fireProgress(st.upload, 'loadend', size, size);
          }
        }
        if (gen !== st.gen) return;
        st.state = 2;
        this._fire('readystatechange');
        if (gen !== st.gen) return;
        const n = a.body.byteLength;
        const lenHeader = a.headers.find((h) => h[0] === 'content-length');
        const total = lenHeader && /^\d+$/.test(lenHeader[1]) ? +lenHeader[1] : 0;
        st.state = 3;
        this._fire('readystatechange');
        if (gen !== st.gen) return;
        if (n > 0) this._fire('progress', n, total);
        if (gen !== st.gen) return;
        st.state = 4;
        st.send = false;
        this._fire('readystatechange');
        if (gen !== st.gen) return;
        this._fire('load', n, total);
        this._fire('loadend', n, total);
      };
      if (st.sync) {
        st.send = true;
        done(N.requestSync(req));
        st.send = false;
        return;
      }
      st.send = true;
      this._fire('loadstart', 0, 0);
      if (!st.uploadComplete && st.uploadListener) fireProgress(st.upload, 'loadstart', 0, size);
      if (st.state !== 1 || !st.send || gen !== st.gen) return;
      if (st.timeout > 0) {
        const started = Date.now();
        const check = () => {
          if (gen !== st.gen || st.state === 4) return;
          const left = st.timeout - (Date.now() - started);
          if (st.timeout === 0) return;
          if (left > 0) {
            g.setTimeout(check, left);
            return;
          }
          st.timedOut = true;
          N.abort(st.id);
          this._error(st, 'timeout', 'TimeoutError', 'the request timed out');
        };
        g.setTimeout(check, st.timeout);
      }
      st.id = N.request(req, done);
    }
    // _error runs the request error steps: a network error, a timeout or
    // an abort.
    _error(st, event, exception, message) {
      st.gen++;
      st.state = 4;
      st.send = false;
      st.res = { error: true };
      if (st.sync) throw new DOMException(message || event, exception);
      this._fire('readystatechange');
      if (!st.uploadComplete) {
        st.uploadComplete = true;
        if (st.uploadListener) {
          fireProgress(st.upload, event, 0, 0);
          fireProgress(st.upload, 'loadend', 0, 0);
        }
      }
      this._fire(event, 0, 0);
      this._fire('loadend', 0, 0);
    }
    abort() {
      const st = xhrOf(this);
      if (st.id) N.abort(st.id);
      st.id = 0;
      if ((st.state === 1 && st.send) || st.state === 2 || st.state === 3) this._error(st, 'abort', 'AbortError');
      if (st.state === 4) {
        st.state = 0;
        st.res = { error: true };
      }
    }
    getResponseHeader(k) {
      const r = xhrOf(this).res;
      k = byteString(k).toLowerCase();
      if (!r || r.error) return null;
      const vs = r.headers.filter((p) => p[0] === k).map((p) => p[1]);
      return vs.length ? vs.join(', ') : null;
    }
    getAllResponseHeaders() {
      const r = xhrOf(this).res;
      if (!r || r.error) return '';
      const names = [...new Set(r.headers.map((p) => p[0]))].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
      return names.map((n) => n + ': ' + r.headers.filter((p) => p[0] === n).map((p) => p[1]).join(', ') + '\r\n').join('');
    }
    overrideMimeType(m) {
      const st = xhrOf(this);
      if (st.state === 3 || st.state === 4) throw new DOMException('the response is loading', 'InvalidStateError');
      st.override = parseMime(String(m)) || parseMime('application/octet-stream');
    }
    // _mime is the final MIME type of the response.
    _mime() {
      const st = xhrOf(this);
      if (st.override) return st.override;
      return parseMime(this.getResponseHeader('content-type') || '') || parseMime('text/xml');
    }
    _text() {
      const st = xhrOf(this);
      const r = st.res;
      if (!r || r.error) return '';
      const mt = this._mime();
      // The charset of the overriding type, else that of the response.
      let cs = st.override && mimeCharset(st.override) !== null ? mimeCharset(st.override) : mimeCharset(parseMime(this.getResponseHeader('content-type') || '') || parseMime('text/plain'));
      if (cs !== null && N.encodingName(cs) === null) cs = null;
      if (cs === null && st.type === '' && isXMLMime(mt.essence)) {
        const head = N.decode(r.body.slice(0, 1024), 'text/plain; charset=windows-1252');
        const m = /^<\?xml[^>]*encoding=["']([-_.a-zA-Z0-9]+)["']/.exec(head);
        if (m && N.encodingName(m[1]) !== null) cs = m[1];
      }
      return N.decode(r.body, 'text/plain; charset=' + (cs || 'utf-8'));
    }
    get responseText() {
      const st = xhrOf(this);
      if (st.type !== '' && st.type !== 'text') throw new DOMException('the response is not text', 'InvalidStateError');
      if (st.state !== 3 && st.state !== 4) return '';
      return this._text();
    }
    _document() {
      const st = xhrOf(this);
      if (st.doc !== undefined) return st.doc;
      const r = st.res;
      st.doc = null;
      if (!r || r.error) return null;
      const e = this._mime().essence;
      if (e === 'text/html' && st.type === 'document') {
        try {
          st.doc = new DOMParser().parseFromString(this._text(), 'text/html');
        } catch (_) {
          st.doc = null;
        }
      } else if (isXMLMime(e)) {
        try {
          const d = new DOMParser().parseFromString(this._text(), e === 'image/svg+xml' ? 'image/svg+xml' : e === 'application/xhtml+xml' ? 'application/xhtml+xml' : 'application/xml');
          st.doc = d.getElementsByTagNameNS('http://www.mozilla.org/newlayout/xml/parsererror.xml', 'parsererror').length ? null : d;
        } catch (_) {
          st.doc = null;
        }
      }
      return st.doc;
    }
    get responseXML() {
      const st = xhrOf(this);
      if (st.type !== '' && st.type !== 'document') throw new DOMException('the response is not a document', 'InvalidStateError');
      if (st.state !== 4) return null;
      return this._document();
    }
    get response() {
      const st = xhrOf(this);
      if (st.type === '' || st.type === 'text') {
        if (st.state !== 3 && st.state !== 4) return '';
        return this._text();
      }
      if (st.state !== 4 || !st.res || st.res.error) return null;
      switch (st.type) {
        case 'arraybuffer':
          return st.res.body;
        case 'blob': {
          const blob = new Blob([st.res.body]);
          blob.type = serializeMime(this._mime());
          return blob;
        }
        case 'document':
          return this._document();
        case 'json':
          if (st.json === undefined) {
            try {
              st.json = JSON.parse(N.utf8(st.res.body, true));
            } catch (_) {
              st.json = null;
            }
          }
          return st.json;
      }
      return null;
    }
  }
  Object.assign(XMLHttpRequest, { UNSENT: 0, OPENED: 1, HEADERS_RECEIVED: 2, LOADING: 3, DONE: 4 });
  for (const [k, v] of [['UNSENT', 0], ['OPENED', 1], ['HEADERS_RECEIVED', 2], ['LOADING', 3], ['DONE', 4]]) {
    Object.defineProperty(XMLHttpRequest, k, { value: v, enumerable: true });
    Object.defineProperty(XMLHttpRequest.prototype, k, { value: v, enumerable: true });
  }
  Object.defineProperty(XMLHttpRequest.prototype, Symbol.toStringTag, { value: 'XMLHttpRequest', configurable: true });
  g.XMLHttpRequest = XMLHttpRequest;
  g.XMLHttpRequestEventTarget = XMLHttpRequestEventTarget;
  g.XMLHttpRequestUpload = XMLHttpRequestUpload;

  // ---- canvas ----

  // The 2D context keeps its state and its path here, as points on the
  // canvas; Go rasterizes the paths and paints them with colours,
  // gradients, patterns and images, and gives the outlines of text.
  const invert = (m) => {
    const det = m[0] * m[3] - m[1] * m[2];
    if (!det || !Number.isFinite(det)) return null;
    return [m[3] / det, -m[1] / det, -m[2] / det, m[0] / det, (m[2] * m[5] - m[3] * m[4]) / det, (m[1] * m[4] - m[0] * m[5]) / det];
  };
  const multiply = (a, b) => [
    a[0] * b[0] + a[2] * b[1], a[1] * b[0] + a[3] * b[1], a[0] * b[2] + a[2] * b[3], a[1] * b[2] + a[3] * b[3],
    a[0] * b[4] + a[2] * b[5] + a[4], a[1] * b[4] + a[3] * b[5] + a[5],
  ];
  const finite = (...xs) => xs.every((x) => Number.isFinite(x));
  const needFinite = (...xs) => {
    if (!finite(...xs)) throw new TypeError('the arguments are not finite numbers');
  };
  class CanvasGradient {
    constructor(kind, p) {
      hidden(this, '_kind', kind);
      hidden(this, '_p', p);
      hidden(this, '_stops', []);
    }
    addColorStop(offset, color) {
      offset = Number(offset);
      if (!(offset >= 0 && offset <= 1)) throw new DOMException('the offset is not between 0 and 1', 'IndexSizeError');
      const c = N.canvasColor(String(color));
      if (!c) throw new DOMException('not a colour', 'SyntaxError');
      this._stops.push([offset, c[0], c[1], c[2], c[3]]);
    }
  }
  class CanvasPattern {
    constructor(node, rep) {
      hidden(this, '_node', node);
      hidden(this, '_rep', rep);
      hidden(this, '_m', [1, 0, 0, 1, 0, 0]);
    }
    setTransform(m) {
      if (m === undefined) m = {};
      const { a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = m;
      if (finite(a, b, c, d, e, f)) this._m = [a, b, c, d, e, f];
    }
  }
  class TextMetrics {}
  class ImageData {
    constructor(a, b, c) {
      let data, w, hh;
      if (a instanceof Uint8ClampedArray) {
        data = a;
        w = b >>> 0;
        hh = c === undefined ? (w ? a.length / 4 / w : 0) : c >>> 0;
        if (!w || a.length !== 4 * w * hh) throw new DOMException('the data does not fit the size', 'IndexSizeError');
      } else {
        w = a >>> 0;
        hh = b >>> 0;
        if (!w || !hh) throw new DOMException('the size is 0', 'IndexSizeError');
        data = new Uint8ClampedArray(4 * w * hh);
      }
      def(this, 'width', () => w);
      def(this, 'height', () => hh);
      def(this, 'data', () => data);
      this.colorSpace = 'srgb';
    }
  }
  class Path2D {
    constructor(p) {
      hidden(this, '_ops', p instanceof Path2D ? p._ops.slice() : []);
      if (typeof p === 'string') {
        // SVG path data, its absolute and relative commands.
        const ts = p.match(/[a-df-z]|[-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?/gi) || [];
        let i = 0, cmd = '', x = 0, y = 0, sx = 0, sy = 0;
        const n = () => Number(ts[i++]);
        while (i < ts.length) {
          if (/[a-z]/i.test(ts[i])) cmd = ts[i++];
          const rel = cmd === cmd.toLowerCase(), ox = rel ? x : 0, oy = rel ? y : 0;
          switch (cmd.toUpperCase()) {
            case 'M':
              x = ox + n();
              y = oy + n();
              sx = x;
              sy = y;
              this._ops.push(['moveTo', [x, y]]);
              cmd = rel ? 'l' : 'L';
              break;
            case 'L':
              x = ox + n();
              y = oy + n();
              this._ops.push(['lineTo', [x, y]]);
              break;
            case 'H':
              x = ox + n();
              this._ops.push(['lineTo', [x, y]]);
              break;
            case 'V':
              y = oy + n();
              this._ops.push(['lineTo', [x, y]]);
              break;
            case 'Q': {
              const a = [ox + n(), oy + n(), ox + n(), oy + n()];
              [x, y] = [a[2], a[3]];
              this._ops.push(['quadraticCurveTo', a]);
              break;
            }
            case 'C': {
              const a = [ox + n(), oy + n(), ox + n(), oy + n(), ox + n(), oy + n()];
              [x, y] = [a[4], a[5]];
              this._ops.push(['bezierCurveTo', a]);
              break;
            }
            case 'Z':
              this._ops.push(['closePath', []]);
              [x, y] = [sx, sy];
              if (i < ts.length && !/[a-z]/i.test(ts[i])) i = ts.length;
              break;
            default:
              i = ts.length;
          }
        }
      }
    }
    addPath(p, m) {
      if (!(p instanceof Path2D)) return;
      if (m) {
        const { a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = m;
        this._ops.push(['_with', [[a, b, c, d, e, f], p._ops.slice()]]);
      } else this._ops.push(...p._ops);
    }
  }
  const pathOps = ['moveTo', 'lineTo', 'closePath', 'rect', 'roundRect', 'arc', 'arcTo', 'ellipse', 'quadraticCurveTo', 'bezierCurveTo'];
  for (const k of pathOps) {
    hidden(Path2D.prototype, k, function (...args) {
      this._ops.push([k, args]);
    });
  }
  const canvasDefaults = () => ({
    fillStyle: '#000000', strokeStyle: '#000000', lineWidth: 1, globalAlpha: 1, lineCap: 'butt', lineJoin: 'miter', miterLimit: 10,
    font: '10px sans-serif', textAlign: 'start', textBaseline: 'alphabetic', direction: 'inherit', globalCompositeOperation: 'source-over',
    shadowBlur: 0, shadowColor: 'rgba(0, 0, 0, 0)', shadowOffsetX: 0, shadowOffsetY: 0, imageSmoothingEnabled: true,
    imageSmoothingQuality: 'low', lineDashOffset: 0, filter: 'none', letterSpacing: '0px', wordSpacing: '0px',
    m: [1, 0, 0, 1, 0, 0], dash: [], clip: null,
  });
  // The values the enumerated attributes take.
  const canvasEnums = {
    lineCap: ['butt', 'round', 'square'], lineJoin: ['round', 'bevel', 'miter'], textAlign: ['start', 'end', 'left', 'right', 'center'],
    textBaseline: ['top', 'hanging', 'middle', 'alphabetic', 'ideographic', 'bottom'], direction: ['ltr', 'rtl', 'inherit'],
    imageSmoothingQuality: ['low', 'medium', 'high'],
    globalCompositeOperation: ['source-over', 'source-in', 'source-out', 'source-atop', 'destination-over', 'destination-in', 'destination-out',
      'destination-atop', 'lighter', 'copy', 'xor', 'multiply', 'screen', 'overlay', 'darken', 'lighten', 'color-dodge', 'color-burn',
      'hard-light', 'soft-light', 'difference', 'exclusion', 'hue', 'saturation', 'color', 'luminosity'],
  };
  let clipIDs = 0;
  // The fill rule of the last argument of fill, clip and isPointInPath.
  const evenOdd = (r) => {
    if (r === undefined) return false;
    r = String(r);
    if (r !== 'nonzero' && r !== 'evenodd') throw new TypeError('not a fill rule');
    return r === 'evenodd';
  };
  // inside tells whether a point is in subpaths by a rule.
  const inside = (subs, x, y, eo) => {
    let wind = 0;
    for (const p of subs) {
      for (let i = 0; i < p.length; i += 2) {
        const j = (i + 2) % p.length;
        const [x0, y0, x1, y1] = [p[i], p[i + 1], p[j], p[j + 1]];
        const side = (x1 - x0) * (y - y0) - (x - x0) * (y1 - y0);
        if (y0 <= y) {
          if (y1 > y && side > 0) wind++;
        } else if (y1 <= y && side < 0) wind--;
      }
    }
    return eo ? wind % 2 !== 0 : wind !== 0;
  };
  class CanvasRenderingContext2D {
    constructor(canvas) {
      hidden(this, '_canvas', canvas);
      hidden(this, '_s', canvasDefaults());
      hidden(this, '_stack', []);
      hidden(this, '_subs', []); // the subpaths: { pts: [x, y, ...], closed }
      hidden(this, '_last', null); // the current point, untransformed
    }
    get canvas() {
      return this._canvas;
    }
    _pt(x, y) {
      const m = this._s.m;
      return [m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]];
    }
    _scale() {
      const m = this._s.m;
      return Math.sqrt(Math.abs(m[0] * m[3] - m[1] * m[2])) || 0;
    }
    // Paths.
    beginPath() {
      this._subs = [];
      this._last = null;
    }
    moveTo(x, y) {
      if (!finite(x, y)) return;
      this._subs.push({ pts: this._pt(x, y), closed: false });
      this._last = [x, y];
    }
    lineTo(x, y) {
      if (!finite(x, y)) return;
      if (!this._subs.length) return this.moveTo(x, y);
      this._subs[this._subs.length - 1].pts.push(...this._pt(x, y));
      this._last = [x, y];
    }
    closePath() {
      const s = this._subs[this._subs.length - 1];
      if (!s) return;
      s.closed = true;
      this._subs.push({ pts: s.pts.slice(0, 2), closed: false });
      const m = invert(this._s.m);
      if (m) this._last = [m[0] * s.pts[0] + m[2] * s.pts[1] + m[4], m[1] * s.pts[0] + m[3] * s.pts[1] + m[5]];
    }
    rect(x, y, w, hh) {
      if (!finite(x, y, w, hh)) return;
      this.moveTo(x, y);
      this.lineTo(x + w, y);
      this.lineTo(x + w, y + hh);
      this.lineTo(x, y + hh);
      this.closePath();
    }
    roundRect(x, y, w, hh, radii) {
      if (!finite(x, y, w, hh)) return;
      let r = radii === undefined ? 0 : Array.isArray(radii) ? radii[0] : radii;
      r = typeof r === 'object' && r ? r.x || 0 : Number(r) || 0;
      r = Math.max(0, Math.min(r, Math.abs(w) / 2, Math.abs(hh) / 2));
      if (!r) return this.rect(x, y, w, hh);
      const sx = Math.sign(w) || 1;
      this.moveTo(x + r * sx, y);
      this.arcTo(x + w, y, x + w, y + hh, r);
      this.arcTo(x + w, y + hh, x, y + hh, r);
      this.arcTo(x, y + hh, x, y, r);
      this.arcTo(x, y, x + w, y, r);
      this.closePath();
    }
    _steps(r, sweep) {
      return Math.max(2, Math.min(720, Math.ceil((Math.abs(sweep) / (2 * Math.PI)) * Math.max(16, r * this._scale()))));
    }
    ellipse(x, y, rx, ry, rot, a0, a1, ccw) {
      if (!finite(x, y, rx, ry, rot, a0, a1)) return;
      if (rx < 0 || ry < 0) throw new DOMException('the radius is negative', 'IndexSizeError');
      const tau = 2 * Math.PI;
      let sweep = a1 - a0;
      if (!ccw && sweep >= tau) sweep = tau;
      else if (ccw && -sweep >= tau) sweep = -tau;
      else {
        sweep = ((sweep % tau) + tau) % tau;
        if (ccw && sweep) sweep -= tau;
      }
      const n = this._steps(Math.max(rx, ry), sweep);
      const cr = Math.cos(rot), sr = Math.sin(rot);
      for (let i = 0; i <= n; i++) {
        const a = a0 + (sweep * i) / n;
        const px = rx * Math.cos(a), py = ry * Math.sin(a);
        const X = x + px * cr - py * sr, Y = y + px * sr + py * cr;
        if (i === 0 && !this._subs.length) this.moveTo(X, Y);
        else this.lineTo(X, Y);
      }
    }
    arc(x, y, r, a0, a1, ccw) {
      this.ellipse(x, y, r, r, 0, a0, a1, ccw);
    }
    arcTo(x1, y1, x2, y2, r) {
      if (!finite(x1, y1, x2, y2, r)) return;
      if (r < 0) throw new DOMException('the radius is negative', 'IndexSizeError');
      if (!this._last) this.moveTo(x1, y1);
      const [x0, y0] = this._last;
      const ax = x0 - x1, ay = y0 - y1, bx = x2 - x1, by = y2 - y1;
      const la = Math.hypot(ax, ay), lb = Math.hypot(bx, by);
      const cross = ax * by - ay * bx;
      if (!r || !la || !lb || Math.abs(cross) < 1e-9) return this.lineTo(x1, y1);
      const cos = (ax * bx + ay * by) / (la * lb);
      const half = Math.acos(Math.max(-1, Math.min(1, cos))) / 2;
      const d = r / Math.tan(half);
      const t0 = [x1 + (ax / la) * d, y1 + (ay / la) * d], t1 = [x1 + (bx / lb) * d, y1 + (by / lb) * d];
      // The centre is on the bisector, r / sin(half) from the corner.
      const mx = ax / la + bx / lb, my = ay / la + by / lb, ml = Math.hypot(mx, my);
      const k = r / Math.sin(half) / ml;
      const cx = x1 + mx * k, cy = y1 + my * k;
      const s = Math.atan2(t0[1] - cy, t0[0] - cx), e = Math.atan2(t1[1] - cy, t1[0] - cx);
      this.lineTo(t0[0], t0[1]);
      this.arc(cx, cy, r, s, e, cross > 0);
    }
    quadraticCurveTo(cx, cy, x, y) {
      if (!finite(cx, cy, x, y)) return;
      if (!this._last) this.moveTo(cx, cy);
      const [x0, y0] = this._last;
      const n = this._steps(Math.hypot(cx - x0, cy - y0) + Math.hypot(x - cx, y - cy), Math.PI);
      for (let i = 1; i <= n; i++) {
        const t = i / n, u = 1 - t;
        this.lineTo(u * u * x0 + 2 * u * t * cx + t * t * x, u * u * y0 + 2 * u * t * cy + t * t * y);
      }
    }
    bezierCurveTo(c1x, c1y, c2x, c2y, x, y) {
      if (!finite(c1x, c1y, c2x, c2y, x, y)) return;
      if (!this._last) this.moveTo(c1x, c1y);
      const [x0, y0] = this._last;
      const n = this._steps(Math.hypot(c1x - x0, c1y - y0) + Math.hypot(c2x - c1x, c2y - c1y) + Math.hypot(x - c2x, y - c2y), Math.PI);
      for (let i = 1; i <= n; i++) {
        const t = i / n, u = 1 - t;
        this.lineTo(
          u * u * u * x0 + 3 * u * u * t * c1x + 3 * u * t * t * c2x + t * t * t * x,
          u * u * u * y0 + 3 * u * u * t * c1y + 3 * u * t * t * c2y + t * t * t * y,
        );
      }
    }
    // _with adds the operations of a path with a matrix of its own.
    _with(m, ops) {
      const was = this._s.m;
      this._s.m = multiply(was, m);
      for (const [k, args] of ops) this[k](...args);
      this._s.m = was;
    }
    // The subpaths of a Path2D, or of the context.
    _pathOf(p) {
      if (!(p instanceof Path2D)) return this._subs;
      const subs = this._subs, last = this._last;
      this.beginPath();
      for (const [k, args] of p._ops) this[k](...args);
      const out = this._subs;
      this._subs = subs;
      this._last = last;
      return out;
    }
    // _paint is what Go paints with of a style, or null for nothing.
    _paint(style) {
      if (isA(style, CanvasGradient)) {
        const inv = invert(this._s.m);
        return inv && { kind: style._kind, p: style._p, stops: style._stops, inv };
      }
      if (isA(style, CanvasPattern)) {
        const inv = invert(multiply(this._s.m, style._m));
        return inv && { kind: 'pattern', node: style._node, rep: style._rep, inv, smooth: this._s.imageSmoothingEnabled };
      }
      return N.canvasColor(String(style));
    }
    _state() {
      const s = this._s;
      const st = { alpha: s.globalAlpha, op: s.globalCompositeOperation, clip: s.clip };
      const sc = N.canvasColor(s.shadowColor);
      if (sc && sc[3] && (s.shadowBlur || s.shadowOffsetX || s.shadowOffsetY)) st.shadow = [...sc, s.shadowBlur, s.shadowOffsetX, s.shadowOffsetY];
      return st;
    }
    _draw(subs, eo, paint) {
      if (paint) N.canvasPaint(this._canvas[H], subs, eo, paint, this._state());
    }
    _args(args) {
      const p = args[0] instanceof Path2D ? args.shift() : undefined;
      return [this._pathOf(p), args];
    }
    fill(...args) {
      const [subs, rest] = this._args(args);
      const eo = evenOdd(rest[0]);
      this._draw(subs.map((s) => s.pts), eo, this._paint(this._s.fillStyle));
    }
    // _dashed cuts subpaths into the dashes of the line dash.
    _dashed(subs) {
      const dash = this._s.dash;
      const k = this._scale();
      const total = dash.reduce((a, b) => a + b, 0) * k;
      if (!dash.length || !(total > 0)) return subs;
      const out = [];
      for (const s of subs) {
        const pts = s.pts.slice();
        if (s.closed) pts.push(pts[0], pts[1]);
        let pos = (((this._s.lineDashOffset * k) % total) + total) % total;
        let i = 0;
        while (pos >= dash[i] * k) {
          pos -= dash[i] * k;
          i = (i + 1) % dash.length;
        }
        let left = dash[i] * k - pos, on = i % 2 === 0;
        let cur = on ? { pts: [pts[0], pts[1]], closed: false } : null;
        for (let j = 0; j + 3 < pts.length; j += 2) {
          let x0 = pts[j], y0 = pts[j + 1];
          const x1 = pts[j + 2], y1 = pts[j + 3];
          let len = Math.hypot(x1 - x0, y1 - y0);
          while (len > left) {
            const t = left / len;
            const x = x0 + (x1 - x0) * t, y = y0 + (y1 - y0) * t;
            if (on) {
              cur.pts.push(x, y);
              out.push(cur);
              cur = null;
            } else cur = { pts: [x, y], closed: false };
            on = !on;
            len -= left;
            [x0, y0] = [x, y];
            i = (i + 1) % dash.length;
            left = dash[i] * k;
          }
          left -= len;
          if (on) cur.pts.push(x1, y1);
        }
        if (on && cur && cur.pts.length >= 4) out.push(cur);
      }
      return out;
    }
    // _strokeOf returns polygons that make the stroke of subpaths, which
    // fill by the nonzero rule.
    _strokeOf(subs) {
      const w = (this._s.lineWidth * this._scale()) / 2;
      const polys = [];
      // Every polygon goes around the same way, so that they add up.
      const add = (pts) => {
        let a = 0;
        for (let i = 0; i < pts.length; i += 2) {
          const j = (i + 2) % pts.length;
          a += pts[i] * pts[j + 1] - pts[j] * pts[i + 1];
        }
        if (a < 0) {
          const r = [];
          for (let i = pts.length - 2; i >= 0; i -= 2) r.push(pts[i], pts[i + 1]);
          pts = r;
        }
        polys.push(pts);
      };
      const disc = (x, y) => {
        const n = Math.max(8, Math.min(64, Math.ceil(w * 2)));
        const pts = [];
        for (let i = 0; i < n; i++) pts.push(x + w * Math.cos((2 * Math.PI * i) / n), y + w * Math.sin((2 * Math.PI * i) / n));
        add(pts);
      };
      const join = this._s.lineJoin, cap = this._s.lineCap, limit = this._s.miterLimit;
      for (const s of this._dashed(subs)) {
        const pts = [];
        // Points that repeat make no segment.
        for (let i = 0; i + 1 < s.pts.length; i += 2) {
          if (!pts.length || s.pts[i] !== pts[pts.length - 2] || s.pts[i + 1] !== pts[pts.length - 1]) pts.push(s.pts[i], s.pts[i + 1]);
        }
        if (s.closed && (pts[0] !== pts[pts.length - 2] || pts[1] !== pts[pts.length - 1])) pts.push(pts[0], pts[1]);
        if (pts.length < 4) continue;
        const n = pts.length / 2 - 1; // segments
        const seg = (i) => {
          const x0 = pts[2 * i], y0 = pts[2 * i + 1], x1 = pts[2 * i + 2], y1 = pts[2 * i + 3];
          const len = Math.hypot(x1 - x0, y1 - y0);
          return { x0, y0, x1, y1, dx: (x1 - x0) / len, dy: (y1 - y0) / len };
        };
        for (let i = 0; i < n; i++) {
          const g = seg(i);
          const nx = -g.dy * w, ny = g.dx * w;
          let bx = 0, by = 0, fx = 0, fy = 0;
          if (cap === 'square' && !s.closed) {
            if (i === 0) [bx, by] = [g.dx * w, g.dy * w];
            if (i === n - 1) [fx, fy] = [g.dx * w, g.dy * w];
          }
          add([g.x0 - bx + nx, g.y0 - by + ny, g.x1 + fx + nx, g.y1 + fy + ny, g.x1 + fx - nx, g.y1 + fy - ny, g.x0 - bx - nx, g.y0 - by - ny]);
          if (cap === 'round' && !s.closed) {
            if (i === 0) disc(g.x0, g.y0);
            if (i === n - 1) disc(g.x1, g.y1);
          }
          // The join at the end of the segment.
          if (i === n - 1 && !s.closed) continue;
          const h2 = seg((i + 1) % n);
          const cross = g.dx * h2.dy - g.dy * h2.dx;
          if (Math.abs(cross) < 1e-12 && g.dx * h2.dx + g.dy * h2.dy > 0) continue;
          if (join === 'round') {
            disc(g.x1, g.y1);
            continue;
          }
          // The outer side of the turn.
          const sgn = cross > 0 ? -1 : 1;
          const ax = g.x1 + sgn * -g.dy * w, ay = g.y1 + sgn * g.dx * w;
          const bx2 = g.x1 + sgn * -h2.dy * w, by2 = g.y1 + sgn * h2.dx * w;
          const cosT = g.dx * h2.dx + g.dy * h2.dy;
          const ml = 1 / Math.sqrt(Math.max(1e-12, (1 + cosT) / 2)); // the miter length over the line width
          if (join === 'miter' && ml <= limit) {
            const mx = -g.dy + -h2.dy, my = g.dx + h2.dx, l = Math.hypot(mx, my);
            if (l > 1e-12) {
              const tip = [g.x1 + (sgn * mx * w * ml) / l, g.y1 + (sgn * my * w * ml) / l];
              add([g.x1, g.y1, ax, ay, tip[0], tip[1], bx2, by2]);
              continue;
            }
          }
          add([g.x1, g.y1, ax, ay, bx2, by2]);
        }
      }
      return polys;
    }
    stroke(p) {
      if (!(this._s.lineWidth > 0)) return;
      this._draw(this._strokeOf(this._pathOf(p)), false, this._paint(this._s.strokeStyle));
    }
    clip(...args) {
      const [subs, rest] = this._args(args);
      const eo = evenOdd(rest[0]);
      const was = this._s.clip;
      this._s.clip = { id: ++clipIDs, paths: (was ? was.paths : []).concat([{ subs: subs.map((s) => s.pts), eo }]) };
    }
    isPointInPath(...args) {
      const [subs, rest] = this._args(args);
      const [x, y] = [Number(rest[0]), Number(rest[1])];
      if (!finite(x, y)) return false;
      return inside(subs.map((s) => s.pts), x, y, evenOdd(rest[2]));
    }
    isPointInStroke(...args) {
      const [subs, rest] = this._args(args);
      const [x, y] = [Number(rest[0]), Number(rest[1])];
      if (!finite(x, y)) return false;
      return inside(this._strokeOf(subs), ...this._pt(x, y), false);
    }
    fillRect(x, y, w, hh) {
      if (!finite(x, y, w, hh)) return;
      this._draw([this._rectPts(x, y, w, hh)], false, this._paint(this._s.fillStyle));
    }
    _rectPts(x, y, w, hh) {
      return [...this._pt(x, y), ...this._pt(x + w, y), ...this._pt(x + w, y + hh), ...this._pt(x, y + hh)];
    }
    strokeRect(x, y, w, hh) {
      if (!finite(x, y, w, hh)) return;
      const subs = this._subs, last = this._last;
      this.beginPath();
      this.rect(x, y, w, hh);
      this.stroke();
      this._subs = subs;
      this._last = last;
    }
    clearRect(x, y, w, hh) {
      if (!finite(x, y, w, hh)) return;
      N.canvasPaint(this._canvas[H], [this._rectPts(x, y, w, hh)], false, [0, 0, 0, 255], { alpha: 1, op: 'destination-out', clip: this._s.clip });
    }
    // The state.
    save() {
      const s = Object.assign({}, this._s);
      s.m = s.m.slice();
      s.dash = s.dash.slice();
      this._stack.push(s);
    }
    restore() {
      if (this._stack.length) this._s = this._stack.pop();
    }
    reset() {
      this._s = canvasDefaults();
      this._stack = [];
      this.beginPath();
      N.canvasReset(this._canvas[H]);
    }
    transform(a, b, c, d, e, f) {
      if (!finite(a, b, c, d, e, f)) return;
      this._s.m = multiply(this._s.m, [a, b, c, d, e, f]);
    }
    setTransform(a, b, c, d, e, f) {
      if (a !== null && typeof a === 'object') ({ a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = a);
      else if (a === undefined) [a, b, c, d, e, f] = [1, 0, 0, 1, 0, 0];
      if (!finite(a, b, c, d, e, f)) return;
      this._s.m = [a, b, c, d, e, f];
    }
    resetTransform() {
      this._s.m = [1, 0, 0, 1, 0, 0];
    }
    getTransform() {
      const [a, b, c, d, e, f] = this._s.m;
      return g.DOMMatrix ? new g.DOMMatrix([a, b, c, d, e, f]) : { a, b, c, d, e, f, m11: a, m12: b, m21: c, m22: d, m41: e, m42: f };
    }
    translate(x, y) {
      this.transform(1, 0, 0, 1, x, y);
    }
    scale(x, y) {
      this.transform(x, 0, 0, y, 0, 0);
    }
    rotate(a) {
      this.transform(Math.cos(a), Math.sin(a), -Math.sin(a), Math.cos(a), 0, 0);
    }
    setLineDash(d) {
      const ds = [...d].map(Number);
      if (ds.some((x) => !(x >= 0) || !Number.isFinite(x))) return;
      this._s.dash = ds.length % 2 ? ds.concat(ds) : ds;
    }
    getLineDash() {
      return this._s.dash.slice();
    }
    // Images and pixels.
    drawImage(img, ...a) {
      const n = h(img);
      const size = N.canvasImageSize(n);
      if (!size) return;
      let sx = 0, sy = 0, sw = size[0], sh = size[1], dx, dy, dw, dh;
      if (a.length >= 8) [sx, sy, sw, sh, dx, dy, dw, dh] = a;
      else if (a.length >= 4) [dx, dy, dw, dh] = a;
      else [dx, dy] = a;
      if (dw === undefined) [dw, dh] = [sw, sh];
      if (!finite(sx, sy, sw, sh, dx, dy, dw, dh) || !sw || !sh || !dw || !dh) return;
      if (sw < 0) [sx, sw] = [sx + sw, -sw];
      if (sh < 0) [sy, sh] = [sy + sh, -sh];
      if (dw < 0) [dx, dw] = [dx + dw, -dw];
      if (dh < 0) [dy, dh] = [dy + dh, -dh];
      // The part of the source outside the image is left out.
      const x0 = Math.max(sx, 0), y0 = Math.max(sy, 0), x1 = Math.min(sx + sw, size[0]), y1 = Math.min(sy + sh, size[1]);
      if (x1 <= x0 || y1 <= y0) return;
      const kx = dw / sw, ky = dh / sh;
      [dx, dy, dw, dh] = [dx + (x0 - sx) * kx, dy + (y0 - sy) * ky, (x1 - x0) * kx, (y1 - y0) * ky];
      [sx, sy, sw, sh] = [x0, y0, x1 - x0, y1 - y0];
      const mat = multiply(this._s.m, [kx, 0, 0, ky, dx - sx * kx, dy - sy * ky]);
      const inv = invert(mat);
      if (!inv) return;
      this._draw([this._rectPts(dx, dy, dw, dh)], false, { kind: 'image', node: n, r: [sx, sy, sw, sh], inv, smooth: this._s.imageSmoothingEnabled });
    }
    createImageData(w, hh) {
      if (isA(w, ImageData)) return new ImageData(w.width, w.height);
      return new ImageData(Math.abs(w), Math.abs(hh));
    }
    getImageData(x, y, w, hh) {
      if (!w || !hh) throw new DOMException('the rectangle is empty', 'IndexSizeError');
      if (w < 0) [x, w] = [x + w, -w];
      if (hh < 0) [y, hh] = [y + hh, -hh];
      return new ImageData(new Uint8ClampedArray(N.canvasGet(this._canvas[H], Math.floor(x), Math.floor(y), Math.ceil(w), Math.ceil(hh))), Math.ceil(w), Math.ceil(hh));
    }
    putImageData(d, x, y) {
      if (!(isA(d, ImageData))) throw new TypeError('putImageData takes an ImageData');
      const data = d.data;
      const buf = data.byteOffset === 0 && data.byteLength === data.buffer.byteLength ? data.buffer : data.slice().buffer;
      N.canvasPut(this._canvas[H], buf, d.width, d.height, Math.floor(x), Math.floor(y));
    }
    createLinearGradient(x0, y0, x1, y1) {
      needFinite(x0, y0, x1, y1);
      return new CanvasGradient('linear', [x0, y0, x1, y1]);
    }
    createRadialGradient(x0, y0, r0, x1, y1, r1) {
      needFinite(x0, y0, r0, x1, y1, r1);
      if (r0 < 0 || r1 < 0) throw new DOMException('the radius is negative', 'IndexSizeError');
      return new CanvasGradient('radial', [x0, y0, r0, x1, y1, r1]);
    }
    createConicGradient(a, x, y) {
      needFinite(a, x, y);
      return new CanvasGradient('conic', [a, x, y]);
    }
    createPattern(img, rep) {
      const n = h(img);
      if (!n) throw new TypeError('createPattern takes an image');
      rep = rep === null || rep === undefined ? '' : String(rep);
      if (rep === '') rep = 'repeat';
      if (!['repeat', 'repeat-x', 'repeat-y', 'no-repeat'].includes(rep)) throw new DOMException('not a repetition', 'SyntaxError');
      const size = N.canvasImageSize(n);
      if (!size) return null;
      if (!size[0] || !size[1]) throw new DOMException('the image is empty', 'InvalidStateError');
      return new CanvasPattern(n, rep);
    }
    // Text, from the outlines of its glyphs in the font.
    _textOf(text) {
      const t = N.canvasText(this._canvas[H], this._s.font, text);
      if (t) return { d: t[0], width: t[1], asc: t[2], desc: t[3], size: t[4] };
      // Without fonts, a rough guess.
      const m = /(\d+(?:\.\d+)?)px/.exec(this._s.font);
      const size = m ? Number(m[1]) : 10;
      return { d: '', width: text.length * size * 0.55, asc: size * 0.8, desc: size * 0.2, size };
    }
    _rtl() {
      const d = this._s.direction;
      if (d !== 'inherit') return d === 'rtl';
      const el = this._canvas.closest && this._canvas.closest('[dir]');
      return !!el && String(el.getAttribute('dir')).toLowerCase() === 'rtl';
    }
    // _place returns where text goes from the point it is drawn at.
    _place(t, w) {
      let align = this._s.textAlign;
      const rtl = this._rtl();
      if (align === 'start') align = rtl ? 'right' : 'left';
      else if (align === 'end') align = rtl ? 'left' : 'right';
      const ox = align === 'center' ? -w / 2 : align === 'right' ? -w : 0;
      const oy = { top: t.asc, hanging: t.asc * 0.8, middle: (t.asc - t.desc) / 2, alphabetic: 0, ideographic: -t.desc, bottom: -t.desc }[this._s.textBaseline] || 0;
      return [ox, oy];
    }
    _text(text, x, y, maxWidth, stroke) {
      x = Number(x);
      y = Number(y);
      if (!finite(x, y)) return;
      if (maxWidth !== undefined && !(Number(maxWidth) > 0)) return;
      text = String(text).replace(/[\t\n\f\r]/g, ' ');
      const t = this._textOf(text);
      const k = maxWidth !== undefined && t.width > maxWidth ? maxWidth / t.width : 1;
      const [ox, oy] = this._place(t, t.width * k);
      const subs = this._subs, last = this._last;
      this.beginPath();
      const ts = t.d.match(/[MLQCZ]|[-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?/gi) || [];
      const X = (v) => x + ox + Number(v) * k, Y = (v) => y + oy + Number(v);
      for (let i = 0; i < ts.length; ) {
        const c = ts[i++];
        if (c === 'M') this.moveTo(X(ts[i++]), Y(ts[i++]));
        else if (c === 'L') this.lineTo(X(ts[i++]), Y(ts[i++]));
        else if (c === 'Q') this.quadraticCurveTo(X(ts[i++]), Y(ts[i++]), X(ts[i++]), Y(ts[i++]));
        else if (c === 'C') this.bezierCurveTo(X(ts[i++]), Y(ts[i++]), X(ts[i++]), Y(ts[i++]), X(ts[i++]), Y(ts[i++]));
        else if (c === 'Z') this.closePath();
      }
      if (stroke) this.stroke();
      else this.fill();
      this._subs = subs;
      this._last = last;
    }
    fillText(text, x, y, maxWidth) {
      this._text(text, x, y, maxWidth, false);
    }
    strokeText(text, x, y, maxWidth) {
      this._text(text, x, y, maxWidth, true);
    }
    measureText(text) {
      text = String(text).replace(/[\t\n\f\r]/g, ' ');
      const t = this._textOf(text);
      const [ox, oy] = this._place(t, t.width);
      let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
      const ns = t.d.match(/[-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?/gi) || [];
      for (let i = 0; i + 1 < ns.length; i += 2) {
        const px = Number(ns[i]), py = Number(ns[i + 1]);
        x0 = Math.min(x0, px);
        x1 = Math.max(x1, px);
        y0 = Math.min(y0, py);
        y1 = Math.max(y1, py);
      }
      if (!ns.length) [x0, x1, y0, y1] = t.d ? [0, 0, 0, 0] : [0, t.width, -t.asc * 0.9, t.desc * 0.9];
      const m = Object.create(TextMetrics.prototype);
      for (const [k, v] of Object.entries({
        width: t.width, actualBoundingBoxLeft: -(x0 + ox), actualBoundingBoxRight: x1 + ox,
        actualBoundingBoxAscent: -(y0 + oy), actualBoundingBoxDescent: y1 + oy,
        fontBoundingBoxAscent: t.asc - oy, fontBoundingBoxDescent: t.desc + oy, emHeightAscent: t.asc - oy, emHeightDescent: t.desc + oy,
        hangingBaseline: t.asc * 0.8 - oy, alphabeticBaseline: -oy, ideographicBaseline: -t.desc - oy,
      })) {
        def(m, k, () => v);
      }
      return m;
    }
    getContextAttributes() {
      return { alpha: true, colorSpace: 'srgb', desynchronized: false, willReadFrequently: false };
    }
    isContextLost() {
      return false;
    }
  }
  for (const k of Object.keys(canvasDefaults())) {
    if (k === 'm' || k === 'dash' || k === 'clip') continue;
    def(CanvasRenderingContext2D.prototype, k, function () {
      return this._s[k];
    }, function (v) {
      const was = this._s[k];
      if (k === 'fillStyle' || k === 'strokeStyle') {
        if (isA(v, CanvasGradient) || isA(v, CanvasPattern)) this._s[k] = v;
        else if (N.canvasColor(String(v))) this._s[k] = String(v);
      } else if (k === 'shadowColor') {
        if (N.canvasColor(String(v))) this._s[k] = String(v);
      } else if (k === 'font') {
        if (N.canvasFontValid(String(v))) this._s[k] = String(v).trim();
      } else if (canvasEnums[k]) {
        if (canvasEnums[k].includes(String(v))) this._s[k] = String(v);
      } else if (typeof was === 'number') {
        const n = Number(v);
        if (Number.isFinite(n) && !((k === 'lineWidth' || k === 'miterLimit') && n <= 0) && !(k === 'globalAlpha' && (n < 0 || n > 1)) && !(k === 'shadowBlur' && n < 0)) this._s[k] = n;
      } else if (typeof was === 'boolean') this._s[k] = !!v;
      else this._s[k] = String(v);
    });
  }
  Object.assign(g, { CanvasRenderingContext2D, CanvasGradient, CanvasPattern, ImageData, Path2D, TextMetrics });
  for (const [k, f] of Object.entries({
    getContext(type) {
      if (String(type) !== '2d') return null;
      if (!this._ctx) hidden(this, '_ctx', new CanvasRenderingContext2D(this));
      return this._ctx;
    },
    toDataURL(type, q) {
      return N.canvasURL(this[H], String(type || 'image/png'), q);
    },
    toBlob(cb, type, q) {
      const u = this.toDataURL(type, q);
      g.setTimeout(() => {
        const i = u.indexOf(',');
        const bin = g.atob(u.slice(i + 1));
        const bytes = new Uint8Array(bin.length);
        for (let j = 0; j < bin.length; j++) bytes[j] = bin.charCodeAt(j);
        cb(new Blob([bytes], { type: u.slice(5, u.indexOf(';')) }));
      }, 0);
    },
  })) {
    hidden(HTMLCanvasElement.prototype, k, f);
  }
  // Setting the size clears the canvas and the state of its context, even
  // to the same size.
  for (const [i, k] of [[0, 'width'], [1, 'height']]) {
    def(HTMLCanvasElement.prototype, k, function () {
      return N.canvasSize(this[H])[i];
    }, function (v) {
      this.setAttribute(k, String(v >>> 0));
      if (this._ctx) {
        this._ctx._s = canvasDefaults();
        this._ctx._stack = [];
        this._ctx.beginPath();
      }
      N.canvasReset(this[H]);
    });
  }

  // ---- storage ----

  // Each window has a Storage object of its own for localStorage and
  // one for sessionStorage, a proxy with the named properties of the
  // items over an object for the other properties. storageSlots has what
  // each is of: { local, win }.
  const storageSlots = new WeakMap();
  // storageURL is the URL of the document of a window whose origin has
  // the localStorage: that of the parent for about:blank and srcdoc.
  const storageURL = (w) => {
    for (let i = 0; w && w !== g && i < 50; i++) {
      const u = w.location.href;
      if (!/^about:/.test(u)) return u;
      w = w.parent;
    }
    return document.URL;
  };
  const slotOf = (s) => {
    const o = storageSlots.get(s);
    if (!o) throw new TypeError('Illegal invocation');
    return o;
  };
  const storageOp = (o, op, k, v) => N.storage(o.local, o.local ? storageURL(o.win) : '', op, k, v);
  class Storage {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
    get length() {
      return storageOp(slotOf(this), 'length');
    }
    key(i) {
      const o = slotOf(this);
      if (arguments.length < 1) throw new TypeError("Failed to execute 'key' on 'Storage': 1 argument required");
      return storageOp(o, 'key', i >>> 0);
    }
    getItem(k) {
      const o = slotOf(this);
      if (arguments.length < 1) throw new TypeError("Failed to execute 'getItem' on 'Storage': 1 argument required");
      return storageOp(o, 'get', String(k));
    }
    setItem(k, v) {
      const o = slotOf(this);
      if (arguments.length < 2) throw new TypeError("Failed to execute 'setItem' on 'Storage': 2 arguments required");
      storageSet(this, o, String(k), String(v));
    }
    removeItem(k) {
      const o = slotOf(this);
      if (arguments.length < 1) throw new TypeError("Failed to execute 'removeItem' on 'Storage': 1 argument required");
      k = String(k);
      const old = storageOp(o, 'remove', k);
      if (old !== undefined) storageChanged(o, k, old, null);
    }
    clear() {
      const o = slotOf(this);
      if (storageOp(o, 'clear')) storageChanged(o, null, null, null);
    }
  }
  interfaceClass(Storage, 'Storage');
  class QuotaExceededError extends DOMException {
    constructor(message, options) {
      super(message, 'QuotaExceededError');
      const q = options && options.quota !== undefined ? Number(options.quota) : null;
      const r = options && options.requested !== undefined ? Number(options.requested) : null;
      if ((q !== null && (!isFinite(q) || q < 0)) || (r !== null && (!isFinite(r) || r < 0))) throw new RangeError('the quota and the requested size are not negative numbers');
      if (q !== null && r !== null && r <= q) throw new RangeError('the requested size is within the quota');
      hidden(this, '_quota', q);
      hidden(this, '_requested', r);
    }
    get quota() {
      return this._quota === undefined ? null : this._quota;
    }
    get requested() {
      return this._requested === undefined ? null : this._requested;
    }
  }
  interfaceClass(QuotaExceededError, 'QuotaExceededError');
  const storageSet = (s, o, k, v) => {
    const r = storageOp(o, 'set', k, v);
    if (r[0] === 2) throw new QuotaExceededError('the storage is full');
    if (r[0] === 1) storageChanged(o, k, r[1], v);
  };
  // storageWindows are the windows of the page that show a document.
  const storageWindows = () => {
    const out = [g];
    for (const w of frameWindows) {
      if (w.document && w.frameElement && w.frameElement.isConnected) out.push(w);
      else if (!w.document) frameWindows.delete(w);
    }
    return out;
  };
  const fireStorage = (w, local, key, oldValue, newValue, url) => {
    const ev = new StorageEvent('storage', { key, oldValue, newValue, url, storageArea: storageOf(w, local) });
    ev._trusted = true;
    w.dispatchEvent(ev);
  };
  // storageChanged fires the storage event at the other windows of the
  // storage: those of the origin for a localStorage, those of the page
  // for its sessionStorage, the windows of other pages included.
  const storageChanged = (o, key, oldValue, newValue) => {
    const url = o.win === g ? document.URL : o.win.location.href;
    const origin = o.local ? N.storageOrigin(storageURL(o.win)) : '';
    for (const w of storageWindows()) {
      if (w === o.win || (o.local && N.storageOrigin(storageURL(w)) !== origin)) continue;
      g.setTimeout(() => fireStorage(w, o.local, key, oldValue, newValue, url), 0);
    }
    if (o.local) N.storageBroadcast(storageURL(o.win), key, oldValue, newValue, url);
  };
  hidden(g, '__storageEvent', (origin, key, oldValue, newValue, url) => {
    for (const w of storageWindows()) {
      if (N.storageOrigin(storageURL(w)) === origin) fireStorage(w, true, key, oldValue, newValue, url);
    }
  });
  // storageOf returns the Storage object of window w: its localStorage
  // when local is set, else its sessionStorage.
  const storageObjects = new WeakMap();
  const storageOf = (w, local) => {
    let pair = storageObjects.get(w);
    if (!pair) storageObjects.set(w, (pair = {}));
    const name = local ? 'local' : 'session';
    if (!pair[name]) pair[name] = makeStorage(local, w);
    return pair[name];
  };
  const makeStorage = (local, win) => {
    const slot = { local, win };
    const get = (k) => storageOp(slot, 'get', k);
    // A name of an item is a property unless the object or its prototype
    // has a property of that name: Storage has no [LegacyOverrideBuiltIns].
    const visible = (t, k) => typeof k === 'string' && !Object.prototype.hasOwnProperty.call(t, k) && !(k in Object.getPrototypeOf(t)) && get(k) !== null;
    let s;
    s = new Proxy(Object.create(Storage.prototype), {
      get(t, k, r) {
        if (visible(t, k)) return get(k);
        return Reflect.get(t, k, r);
      },
      set(t, k, v, r) {
        if (typeof k === 'string' && r === s) {
          storageSet(s, slot, k, String(v));
          return true;
        }
        return Reflect.set(t, k, v, r);
      },
      defineProperty(t, k, d) {
        if (typeof k === 'string' && !Object.prototype.hasOwnProperty.call(t, k)) {
          if (!('value' in d) && !('writable' in d)) return false;
          storageSet(s, slot, k, String(d.value));
          return true;
        }
        return Reflect.defineProperty(t, k, d);
      },
      deleteProperty(t, k) {
        if (visible(t, k)) {
          s.removeItem(k);
          return true;
        }
        return Reflect.deleteProperty(t, k);
      },
      has(t, k) {
        return Reflect.has(t, k) || (typeof k === 'string' && get(k) !== null);
      },
      ownKeys(t) {
        const own = Reflect.ownKeys(t);
        const names = storageOp(slot, 'keys').filter((k) => visible(t, k));
        return names.concat(own);
      },
      getOwnPropertyDescriptor(t, k) {
        if (visible(t, k)) return { value: get(k), writable: true, enumerable: true, configurable: true };
        return Reflect.getOwnPropertyDescriptor(t, k);
      },
    });
    storageSlots.set(s, slot);
    return s;
  };
  def(g, 'localStorage', () => storageOf(g, true));
  def(g, 'sessionStorage', () => storageOf(g, false));

  // ---- observers and the rest ----

  // The registrations of MutationObservers on a node: { o, opts }, and
  // transient ones { o, opts, source } on nodes taken out of an observed
  // subtree, until the observers are notified; source is the registration
  // that observes the subtree.
  const MO = Symbol('observers');
  const pending = new Set(); // the observers to notify
  let observers = 0; // made, to number them
  let notifyQueued = false;
  const queueNotify = () => {
    if (notifyQueued) return;
    notifyQueued = true;
    Promise.resolve().then(notify);
  };
  // notify notifies the observers in the order they were made.
  const notify = () => {
    notifyQueued = false;
    const os = [...pending].sort((a, b) => a._id - b._id);
    pending.clear();
    for (const o of os) {
      const recs = o.takeRecords();
      o._dropTransient();
      if (!recs.length) continue;
      try {
        o._cb.call(o, recs, o);
      } catch (e) {
        reportFor(o._cb, e);
      }
    }
  };
  class MutationRecord {
    constructor() {
      throw new TypeError('Illegal constructor');
    }
  }
  const recordProps = ['type', 'target', 'addedNodes', 'removedNodes', 'previousSibling', 'nextSibling', 'attributeName', 'attributeNamespace', 'oldValue'];
  for (const k of recordProps) {
    def(MutationRecord.prototype, k, function () {
      return this._r[k];
    });
  }
  // __mutated queues a record of a change to the tree for those who
  // observe it.
  hidden(g, '__mutated', (type, target, added, removed, prev, next, name, old, ns = null) => {
    const hit = new Map(); // observer: the old value it gets
    for (let n = target; n; n = n.parentNode) {
      for (const r of n[MO] || []) {
        const op = r.opts;
        if (n !== target && !op.subtree) continue;
        if (type === 'attributes' && (!op.attributes || (op.attributeFilter && (ns !== null || !op.attributeFilter.includes(name))))) continue;
        if (type === 'characterData' && !op.characterData) continue;
        if (type === 'childList' && !op.childList) continue;
        if (!hit.has(r.o)) hit.set(r.o, null);
        if ((type === 'attributes' && op.attributeOldValue) || (type === 'characterData' && op.characterDataOldValue)) hit.set(r.o, old);
      }
    }
    for (const [o, oldValue] of hit) {
      const rec = Object.create(MutationRecord.prototype);
      hidden(rec, '_r', {
        type, target, addedNodes: list(added), removedNodes: list(removed), previousSibling: prev, nextSibling: next,
        attributeName: name, attributeNamespace: ns, oldValue,
      });
      o._records.push(rec);
      pending.add(o);
    }
    if (hit.size) queueNotify();
  });
  // __removing hears that node is taken out of parent: who observes a
  // subtree it was in sees it for a while.
  hidden(g, '__removing', (parent, node) => {
    for (let n = parent; n; n = n.parentNode) {
      for (const r of n[MO] || []) {
        if (!r.opts.subtree) continue;
        if (!node[MO]) hidden(node, MO, []);
        node[MO].push({ o: r.o, opts: r.opts, source: r.source || r });
        r.o._nodes.add(node);
        pending.add(r.o);
        queueNotify();
      }
    }
  });
  class MutationObserver {
    constructor(cb) {
      if (typeof cb !== 'function') throw new TypeError('MutationObserver needs a function');
      hidden(this, '_id', ++observers);
      hidden(this, '_cb', cb);
      hidden(this, '_records', []);
      hidden(this, '_nodes', new Set()); // the nodes it is registered on
    }
    observe(target, opts = {}) {
      h(target);
      if (opts === null || (typeof opts !== 'object' && typeof opts !== 'function')) opts = {};
      let { childList, attributes, characterData, subtree, attributeOldValue, characterDataOldValue, attributeFilter } = opts;
      if ((attributeOldValue !== undefined || attributeFilter !== undefined) && attributes === undefined) attributes = true;
      if (characterDataOldValue !== undefined && characterData === undefined) characterData = true;
      if (!childList && !attributes && !characterData) throw new TypeError("The options object must set at least one of 'attributes', 'characterData', or 'childList' to true.");
      if (attributeOldValue && !attributes) throw new TypeError("The options object may only set 'attributeOldValue' to true when 'attributes' is true or not present.");
      if (attributeFilter !== undefined && !attributes) throw new TypeError("The options object may only set 'attributeFilter' when 'attributes' is true or not present.");
      if (characterDataOldValue && !characterData) throw new TypeError("The options object may only set 'characterDataOldValue' to true when 'characterData' is true or not present.");
      const o = {
        childList: !!childList, attributes: !!attributes, characterData: !!characterData, subtree: !!subtree,
        attributeOldValue: !!attributeOldValue, characterDataOldValue: !!characterDataOldValue,
        attributeFilter: attributeFilter === undefined ? null : [...attributeFilter].map(String),
      };
      if (!target[MO]) hidden(target, MO, []);
      const r = target[MO].find((r) => r.o === this && !r.source);
      if (r) {
        // Observing again stops the transient registrations it made.
        for (const n of this._nodes) if (n[MO]) n[MO] = n[MO].filter((t) => t.source !== r);
        r.opts = o;
      } else {
        target[MO].push({ o: this, opts: o });
        this._nodes.add(target);
      }
      N.observeMutations();
    }
    disconnect() {
      for (const n of this._nodes) n[MO] = n[MO].filter((r) => r.o !== this);
      this._nodes.clear();
      this._records = [];
    }
    takeRecords() {
      const recs = this._records;
      this._records = [];
      return recs;
    }
    _dropTransient() {
      for (const n of [...this._nodes]) {
        n[MO] = n[MO].filter((r) => r.o !== this || !r.source);
        if (!n[MO].some((r) => r.o === this)) this._nodes.delete(n);
      }
    }
  }
  // IntersectionObservers look again when the page scrolls or the window
  // changes size, and a few times a second for what the page does
  // otherwise. Only the viewport is a root.
  const intersecting = new Set();
  let lookTimer = 0;
  const lookSoon = (ms) => {
    if (!lookTimer && intersecting.size) {
      lookTimer = N.setTimeout(() => {
        lookTimer = 0;
        for (const o of [...intersecting]) o._look();
        lookSoon(500);
      }, ms);
    }
  };
  const lookNow = () => {
    if (lookTimer) N.clearTimer(lookTimer);
    lookTimer = 0;
    lookSoon(16);
  };
  class IntersectionObserverEntry {
    constructor(init) {
      Object.assign(this, init);
    }
  }
  class IntersectionObserver {
    constructor(cb, opts) {
      if (typeof cb !== 'function') throw new TypeError('IntersectionObserver needs a function');
      hidden(this, '_cb', cb);
      hidden(this, '_els', new Map()); // target: what it saw last, or null
      this.root = (opts && opts.root) || null;
      this.rootMargin = (opts && opts.rootMargin) || '0px';
      let t = opts && opts.threshold !== undefined ? opts.threshold : [0];
      t = (Array.isArray(t) ? t : [t]).map(Number).sort((a, b) => a - b);
      if (t.some((x) => !(x >= 0 && x <= 1))) throw new RangeError('a threshold is between 0 and 1');
      this.thresholds = t.length ? t : [0];
      const m = String(this.rootMargin).trim().split(/\s+/).map((v) => {
        const n = parseFloat(v) || 0;
        return { n, pct: /%$/.test(v) };
      });
      while (m.length < 4) m.push(m[m.length < 2 ? 0 : m.length < 3 ? 0 : 1]);
      hidden(this, '_margin', m);
    }
    observe(el) {
      h(el);
      if (this._els.has(el)) return;
      this._els.set(el, null);
      intersecting.add(this);
      lookNow();
    }
    unobserve(el) {
      this._els.delete(el);
      if (!this._els.size) intersecting.delete(this);
    }
    disconnect() {
      this._els.clear();
      intersecting.delete(this);
    }
    takeRecords() {
      return [];
    }
    _look() {
      const vw = g.innerWidth, vh = g.innerHeight;
      const px = (i, of) => (this._margin[i].pct ? (this._margin[i].n * of) / 100 : this._margin[i].n);
      const root = new DOMRect(-px(3, vw), -px(0, vh), vw + px(1, vw) + px(3, vw), vh + px(0, vh) + px(2, vh));
      const entries = [];
      for (const [el, was] of this._els) {
        const raw = el.isConnected ? N.rect(el[H]) : null;
        const r = raw ? new DOMRect(raw[0], raw[1], raw[2], raw[3]) : new DOMRect(0, 0, 0, 0);
        const x0 = Math.max(r.left, root.left), y0 = Math.max(r.top, root.top);
        const x1 = Math.min(r.right, root.right), y1 = Math.min(r.bottom, root.bottom);
        const hit = !!raw && x1 >= x0 && y1 >= y0;
        const ix = hit ? new DOMRect(x0, y0, x1 - x0, y1 - y0) : new DOMRect(0, 0, 0, 0);
        const area = r.width * r.height;
        const ratio = !hit ? 0 : area > 0 ? (ix.width * ix.height) / area : 1;
        let step = hit ? 0 : -1;
        if (hit) for (const t of this.thresholds) if (ratio >= t) step++;
        if (was && was.step === step && was.hit === hit) continue;
        this._els.set(el, { step, hit }); // the first look reports too
        entries.push(new IntersectionObserverEntry({
          target: el, isIntersecting: hit, intersectionRatio: ratio, boundingClientRect: r, intersectionRect: ix,
          rootBounds: root, time: N.now(),
        }));
      }
      if (!entries.length) return;
      try {
        this._cb.call(this, entries, this);
      } catch (e) {
        report(e);
      }
    }
  }
  g.addEventListener('scroll', lookNow, true);
  g.addEventListener('resize', lookNow);
  class ResizeObserver {
    constructor(cb) {
      this._cb = cb;
      this._els = new Set();
    }
    observe(el) {
      this._els.add(el);
      g.setTimeout(() => {
        if (!this._els.has(el)) return;
        const r = el.getBoundingClientRect();
        const size = [{ inlineSize: r.width, blockSize: r.height }];
        try {
          this._cb([{ target: el, contentRect: r, borderBoxSize: size, contentBoxSize: size, devicePixelContentBoxSize: size }], this);
        } catch (e) {
          report(e);
        }
      }, 0);
    }
    unobserve(el) {
      this._els.delete(el);
    }
    disconnect() {
      this._els.clear();
    }
  }
  class PerformanceObserver {
    observe() {}
    disconnect() {}
    static get supportedEntryTypes() {
      return [];
    }
  }
  Object.assign(g, { MutationObserver, WebKitMutationObserver: MutationObserver, MutationRecord, IntersectionObserver, IntersectionObserverEntry, ResizeObserver, PerformanceObserver });

  // The elements by id, and some by name, as globals: they are on an
  // object between the window and Object.prototype, so that what scripts
  // declare comes first. Go sets them before scripts run.
  // Window is the interface of the window, whose prototype comes after
  // them.
  function Window() {
    throw new TypeError('Illegal constructor');
  }
  Window.prototype = Object.create(Object.getPrototypeOf(g));
  Object.defineProperty(Window.prototype, 'constructor', { value: Window, writable: true, configurable: true });
  Object.defineProperty(Window.prototype, Symbol.toStringTag, { value: 'Window', configurable: true });
  hidden(g, 'Window', Window);
  const namedProps = Object.create(Window.prototype);
  Object.setPrototypeOf(g, namedProps);
  // The windows of the frames of the document are the window's indexed
  // properties, n of them.
  let frameCount = 0;
  hidden(g, '__frames', (n) => {
    for (let i = n; i < frameCount; i++) delete g[i];
    for (let i = frameCount; i < n; i++) {
      Object.defineProperty(g, String(i), {
        get: () => {
          const f = document.querySelectorAll('iframe, frame')[i];
          return f ? f.contentWindow : undefined;
        },
        configurable: true,
        enumerable: true,
      });
    }
    frameCount = n;
  });
  Object.defineProperty(g, 'length', { get: () => frameCount, set: (v) => Object.defineProperty(g, 'length', { value: v, writable: true, configurable: true, enumerable: true }), configurable: true, enumerable: true });
  hidden(g, '__named', (keys, els) => {
    for (const k of Object.getOwnPropertyNames(namedProps)) delete namedProps[k];
    for (let i = 0; i < keys.length; i++) {
      Object.defineProperty(namedProps, keys[i], { value: els[i], writable: true, configurable: true, enumerable: false });
    }
  });

  // ---- custom elements ----
  // The registries of custom elements, their definitions, and the
  // reactions of custom elements, as the HTML standard has them. Once one
  // is defined, Go tells of the changes that cause reactions, see
  // custom.go, and the DOM methods that scripts call run the reactions
  // that they cause before they return, see ceReactions.
  {
    const regs = new WeakMap(); // the state of each registry
    const allRegs = []; // the states, the page's first
    const ALREADY = {}; // the already constructed marker
    class CustomElementRegistry {
      constructor() {
        throw new TypeError('Illegal constructor');
      }
    }
    const regState = (r) => {
      const s = r !== null && r !== undefined ? regs.get(r) : undefined;
      if (!s) throw new TypeError('Illegal invocation');
      return s;
    };
    // newRegistry makes the registry of the window of the document that
    // doc returns.
    const newRegistry = (doc) => {
      const r = Object.create(CustomElementRegistry.prototype);
      const s = { byName: new Map(), byCtor: new Map(), running: false, waiting: new Map(), doc, reg: r };
      regs.set(r, s);
      allRegs.push(s);
      return r;
    };
    // registryOf returns the state of the registry of the window of a
    // document, null for a document without one.
    const registryOf = (doc) => {
      if (doc === document) return allRegs[0];
      const r = ceFrameRegistry(doc);
      return r ? regs.get(r) : null;
    };
    // The custom element definition, if any, and the reactions of each
    // element that has them.
    const recs = new WeakMap();
    const recOf = (el) => {
      let r = recs.get(el);
      if (!r) recs.set(el, (r = { def: null, queue: [] }));
      return r;
    };
    const isConstructor = (f) => {
      try {
        new (new Proxy(f, { construct: () => ({}) }))();
        return true;
      } catch (_) {
        return false;
      }
    };
    // strings converts a value to sequence<DOMString>.
    const strings = (v) => {
      if (v === null || (typeof v !== 'object' && typeof v !== 'function')) throw new TypeError('not a sequence');
      const it = v[Symbol.iterator];
      if (typeof it !== 'function') throw new TypeError('not iterable');
      const out = [];
      for (const x of { [Symbol.iterator]: () => it.call(v) }) out.push(String(x));
      return out;
    };
    const lookup = (doc, ns, local, is) => {
      if (ns !== XHTML || !doc) return null;
      const s = registryOf(doc);
      if (!s) return null;
      let d = s.byName.get(local);
      if (d && d.localName === local) return d;
      if (is !== null) {
        d = s.byName.get(is);
        if (d && d.localName === local) return d;
      }
      return null;
    };
    const lookupFor = (el) => lookup(N.owner(el[H]), N.ns(el[H]), el.localName, N.ceIs(el[H]));
    const asUser = (f) => {
      const dom = inDOM;
      inDOM = 0;
      try {
        return f();
      } finally {
        inDOM = dom;
      }
    };

    // The custom element reactions stack, of element queues, each null
    // until an element is put in it, and the backup element queue.
    const stack = [];
    let backup = [];
    let backupQueued = false;
    const runQueue = (q) => {
      const dom = inDOM;
      inDOM = 0;
      try {
        while (q.length > 0) {
          const el = q.shift();
          const r = recs.get(el);
          if (!r) continue;
          while (r.queue.length > 0) {
            const x = r.queue.shift();
            try {
              if (x.upgrade) upgrade(x.upgrade, el);
              else if (x.clone) {
                const d = lookupFor(el);
                if (d) upgrade(d, el);
              } else x.cb.apply(el, x.args);
            } catch (e) {
              reportFor(x.upgrade ? x.upgrade.ctor : x.clone ? null : x.cb, e);
            }
          }
        }
      } finally {
        inDOM = dom;
      }
    };
    const enqueueElement = (el) => {
      if (stack.length > 0) {
        const i = stack.length - 1;
        (stack[i] || (stack[i] = [])).push(el);
        return;
      }
      backup.push(el);
      if (!backupQueued) {
        backupQueued = true;
        Promise.resolve().then(() => {
          runQueue(backup);
          backupQueued = false;
        });
      }
    };
    const enqueueCallback = (el, name, args) => {
      const r = recs.get(el);
      const d = r && r.def;
      if (!d) return;
      const cb = d.callbacks[name];
      if (!cb) return;
      if (name === 'attributeChangedCallback' && !d.observed.has(args[0])) return;
      r.queue.push({ cb, args });
      enqueueElement(el);
    };
    const enqueueUpgrade = (el, d) => {
      recOf(el).queue.push({ upgrade: d });
      enqueueElement(el);
    };
    const tryUpgrade = (el) => {
      const d = lookupFor(el);
      if (d) enqueueUpgrade(el, d);
    };
    // ceReactions makes a method or setter run the reactions that it
    // causes before it returns, as [CEReactions] does. The DOM methods
    // that it calls for itself do not.
    // With markup, f is document.open, write, writeln or close, named so,
    // which throw while the reactions of the elements that they parse run,
    // as they would while the parser makes them: the throw-on-dynamic-
    // markup-insertion counter of the document is up then.
    const markupCounters = new WeakMap();
    const ceReactions = (f, markup) => {
      const w = function () {
        if (markup && markupCounters.get(this) > 0 && !(markup === 'open' && arguments.length > 2)) {
          throw new DOMException('the document is being parsed into by a custom element', 'InvalidStateError');
        }
        if (inDOM > 0) return f.apply(this, arguments);
        stack.push(null);
        inDOM++;
        try {
          return f.apply(this, arguments);
        } finally {
          inDOM--;
          const q = stack.pop();
          if (q && markup) {
            markupCounters.set(this, (markupCounters.get(this) || 0) + 1);
            try {
              runQueue(q);
            } finally {
              markupCounters.set(this, markupCounters.get(this) - 1);
            }
          } else if (q) runQueue(q);
        }
      };
      Object.defineProperty(w, 'name', { value: f.name, configurable: true });
      Object.defineProperty(w, 'length', { value: f.length, configurable: true });
      return w;
    };
    // The DOM methods and setters get their reactions once an element is
    // defined, so that pages without custom elements do not pay for them.
    let wrapped = false;
    const wrapDOM = () => {
      if (wrapped) return;
      wrapped = true;
      const skip = new Set(['constructor', 'addEventListener', 'removeEventListener', 'dispatchEvent']);
      for (const k of Object.getOwnPropertyNames(g)) {
        if (!/^(HTML\w*Element|SVG\w*Element|Node|Element|CharacterData|Text|Comment|CDATASection|ProcessingInstruction|Document|XMLDocument|DocumentFragment|DocumentType|Attr|NamedNodeMap|DOMTokenList|Range|HTMLOptionsCollection|HTMLFormControlsCollection|CustomElementRegistry)$/.test(k)) continue;
        const C = g[k];
        const proto = typeof C === 'function' && C.prototype;
        if (!proto) continue;
        for (const m of Object.getOwnPropertyNames(proto)) {
          if (skip.has(m)) continue;
          const d = Object.getOwnPropertyDescriptor(proto, m);
          if (!d.configurable) continue;
          if (typeof d.value === 'function') {
            const f = d.value;
            replaced.set(f, (d.value = ceReactions(f, proto === Document.prototype && /^(open|write|writeln|close)$/.test(m) && m)));
          } else if (d.set) {
            const f = d.set;
            replaced.set(f, (d.set = ceReactions(f)));
          } else continue;
          Object.defineProperty(proto, m, d);
        }
      }
    };

    // upgrade upgrades an element with a definition.
    const upgrade = (d, el) => {
      const st = N.ceState(el[H]);
      if (st !== 'undefined' && st !== 'uncustomized') return;
      const r = recOf(el);
      r.def = d;
      N.ceSetState(el[H], 'failed');
      for (const a of N.attrs(el[H])) enqueueCallback(el, 'attributeChangedCallback', [a[4], null, a[1], a[2]]);
      if (N.inDoc(el[H])) enqueueCallback(el, 'connectedCallback', []);
      d.stack.push(el);
      N.ceSetState(el[H], 'precustomized');
      try {
        const res = asUser(() => Reflect.construct(d.ctor, []));
        if (res !== el) throw new TypeError('the constructor of the custom element did not return it');
      } catch (e) {
        d.stack.pop();
        r.def = null;
        r.queue.length = 0;
        N.ceSetState(el[H], 'failed');
        throw e;
      }
      d.stack.pop();
      if (d.formAssociated) {
        N.ceSetFormAssociated(el[H]);
        faces.add(el);
        faceCheck(el, true);
      }
      N.ceSetState(el[H], 'custom');
    };

    // The form-associated custom elements hear when their form owner
    // changes, when they become disabled or enabled, and when their form
    // is reset.
    const faces = new Set();
    const faceCheck = (el, upgrading) => {
      const r = recOf(el);
      const form = formOf(el);
      if (upgrading ? form !== null : form !== (r.formOwner || null)) enqueueCallback(el, 'formAssociatedCallback', [form]);
      r.formOwner = form;
      const off = N.matches(el[H], ':disabled');
      if (upgrading ? off : off !== !!r.formDisabled) enqueueCallback(el, 'formDisabledCallback', [off]);
      r.formDisabled = off;
    };
    hidden(g, '__ceForms', () => {
      for (const el of faces) if (N.ceState(el[H]) === 'custom') faceCheck(el, false);
    });
    faceEntries = (fd, el) => {
      if (!faces.has(el) || N.ceState(el[H]) !== 'custom') return false;
      const v = recOf(el).formValue;
      const name = el.getAttribute('name');
      if (v === null || v === undefined || N.matches(el[H], ':disabled')) return true;
      if (isA(v, FormData)) for (const [k, x] of v) fd.append(k, x);
      else if (name) fd.append(name, v);
      return true;
    };
    ceFormReset = (form) => {
      for (const el of faces) if (recOf(el).formOwner === form) enqueueCallback(el, 'formResetCallback', []);
    };

    // The HTML element constructors: one that a custom element's
    // constructor calls makes the element, or gives the one that is
    // upgraded. The constructor that runs is the first of the interfaces
    // that the class extends.
    const interfaces = new Set([HTMLElement, g.HTMLUnknownElement, g.HTMLMediaElement, ...Object.values(byTag)]);
    htmlConstruct = (nt) => {
      if (nt === undefined) throw new TypeError('Illegal constructor');
      let active = nt;
      while (active && !interfaces.has(mainOf(active))) active = Object.getPrototypeOf(active);
      if (!active) active = HTMLElement;
      if (nt === active) throw new TypeError('Illegal constructor');
      active = mainOf(active);
      let d;
      for (const s of allRegs) if ((d = s.byCtor.get(nt))) break;
      if (!d) throw new TypeError('Illegal constructor: the class is not that of a custom element');
      let is = null;
      if (d.localName === d.name) {
        if (active !== HTMLElement) throw new TypeError('Illegal constructor: an autonomous custom element extends HTMLElement');
      } else {
        if (interfaceOf(d.localName) !== active) throw new TypeError('Illegal constructor: the class does not extend the interface of ' + d.localName);
        is = d.name;
      }
      let proto = nt.prototype;
      if (proto === null || (typeof proto !== 'object' && typeof proto !== 'function')) proto = active.prototype;
      if (d.stack.length === 0) {
        let el = N.create(d.localName, '');
        const doc = d.reg.doc();
        if (doc && doc !== document) el = ceAdoptInto(el, doc);
        Object.setPrototypeOf(el, proto);
        N.ceSetIs(el[H], is);
        recOf(el).def = d;
        if (d.formAssociated) {
          N.ceSetFormAssociated(el[H]);
          faces.add(el);
        }
        N.ceSetState(el[H], 'custom');
        return el;
      }
      const el = d.stack[d.stack.length - 1];
      if (el === ALREADY) throw new TypeError('the custom element is constructed already');
      Object.setPrototypeOf(el, proto);
      d.stack[d.stack.length - 1] = ALREADY;
      return el;
    };

    // ceCreate does what create an element does with the synchronous
    // custom elements flag, for createElement and createElementNS of doc:
    // make makes the element as it is when no custom element is defined
    // for it, which checks the name.
    ceCreate = (doc, make, is) => {
      const el = make();
      if (el.nodeType !== 1) return el;
      const ns = N.ns(el[H]);
      const d = lookup(doc, ns, el.localName, is);
      if (d && d.name !== d.localName) {
        N.ceSetIs(el[H], is);
        N.ceSetState(el[H], 'undefined');
        try {
          upgrade(d, el);
        } catch (e) {
          reportFor(d.ctor, e);
        }
        return el;
      }
      if (d) {
        try {
          const r = asUser(() => Reflect.construct(d.ctor, []));
          if (r === null || typeof r !== 'object' || r[H] === undefined || N.type(r[H]) !== 1 || N.ns(r[H]) !== XHTML || !(isA(r, HTMLElement))) {
            throw new TypeError('the constructor of the custom element did not make an HTML element');
          }
          const fail = (what) => {
            throw new DOMException('the custom element made by its constructor ' + what, 'NotSupportedError');
          };
          if (N.attrs(r[H]).length > 0) fail('has attributes');
          if (N.first(r[H]) !== null) fail('has children');
          if (N.parent(r[H]) !== null) fail('has a parent');
          if (r.ownerDocument !== doc) fail('is of another document');
          if (r.localName !== el.localName) fail('has another name');
          if (el.prefix !== null) N.ceSetPrefix(r[H], el.prefix);
          return r;
        } catch (e) {
          reportFor(d.ctor, e);
          Object.setPrototypeOf(el, g.HTMLUnknownElement.prototype);
          N.ceSetState(el[H], 'failed');
          return el;
        }
      }
      if (is !== null && ns === XHTML) N.ceSetIs(el[H], is);
      return el;
    };
    // ceCloned enqueues the upgrades of the elements of a clone, as create
    // an element does without the synchronous custom elements flag. The
    // definition is found when the upgrade runs, so that importNode finds
    // that of the document that the clone is adopted into.
    ceCloned = (c) => {
      if (!wrapped || c[H] === undefined) return c;
      for (const el of N.ceElements(c[H])) {
        if (N.ceState(el[H]) !== 'undefined') continue;
        recOf(el).queue.push({ clone: true });
        enqueueElement(el);
      }
      return c;
    };

    hidden(g, '__ceConnect', (els) => {
      for (const el of els) {
        if (N.ceState(el[H]) !== 'custom') tryUpgrade(el);
        else {
          enqueueCallback(el, 'connectedCallback', []);
          if (faces.has(el)) faceCheck(el, false);
        }
      }
    });
    // The parser runs the reactions of the elements that it puts in the
    // tree at once, before it parses their children.
    hidden(g, '__ceParsed', (els) => {
      stack.push(null);
      try {
        g.__ceConnect(els);
      } finally {
        const q = stack.pop();
        if (q) runQueue(q);
      }
    });
    hidden(g, '__ceDisconnect', (els) => {
      for (const el of els) {
        enqueueCallback(el, 'disconnectedCallback', []);
        if (faces.has(el)) faceCheck(el, false);
      }
    });
    hidden(g, '__ceAdopt', (els, old, doc) => {
      for (const el of els) enqueueCallback(el, 'adoptedCallback', [old, doc]);
    });
    hidden(g, '__ceAttr', (el, name, old, now, ns) => {
      enqueueCallback(el, 'attributeChangedCallback', [name, old, now, ns]);
    });

    const notSupported = (msg) => new DOMException(msg, 'NotSupportedError');

    // ElementInternals, of the custom elements that attach them, with
    // their custom states, which :state() matches.
    const attached = new WeakSet();
    const internalsEl = new WeakMap(); // ElementInternals → its element
    const stateSets = new WeakMap(); // CustomStateSet → [element, Set]
    class CustomStateSet {
      constructor() {
        throw new TypeError('Illegal constructor');
      }
    }
    const statesOf = (o) => {
      const s = stateSets.get(o);
      if (!s) throw new TypeError('Illegal invocation');
      return s;
    };
    const syncStates = (s) => N.ceSetStates(s[0][H], [...s[1]].map((v) => v + '\0').join(''));
    Object.assign(CustomStateSet.prototype, {
      add(v) {
        const s = statesOf(this);
        s[1].add(String(v));
        syncStates(s);
        return this;
      },
      delete(v) {
        const s = statesOf(this);
        const r = s[1].delete(String(v));
        syncStates(s);
        return r;
      },
      has(v) {
        return statesOf(this)[1].has(String(v));
      },
      clear() {
        const s = statesOf(this);
        s[1].clear();
        syncStates(s);
      },
      forEach(f, self) {
        for (const v of statesOf(this)[1]) f.call(self, v, v, this);
      },
      values() {
        return statesOf(this)[1].values();
      },
      entries() {
        return statesOf(this)[1].entries();
      },
    });
    Object.defineProperty(CustomStateSet.prototype, 'size', {
      get() {
        return statesOf(this)[1].size;
      },
      configurable: true,
      enumerable: true,
    });
    CustomStateSet.prototype.keys = CustomStateSet.prototype.values;
    CustomStateSet.prototype[Symbol.iterator] = CustomStateSet.prototype.values;
    Object.defineProperty(CustomStateSet.prototype, Symbol.toStringTag, { value: 'CustomStateSet', configurable: true });

    class ElementInternals {
      constructor() {
        throw new TypeError('Illegal constructor');
      }
    }
    const elOf = (i) => {
      const el = internalsEl.get(i);
      if (!el) throw new TypeError('Illegal invocation');
      return el;
    };
    // faceOf returns the element of internals that is form-associated.
    const faceOf = (i) => {
      const el = elOf(i);
      const r = recs.get(el);
      if (!r || !r.def || !r.def.formAssociated) throw notSupported('the element is not a form-associated custom element');
      return el;
    };
    const validity = new WeakMap(); // the element's flags and message
    const validityFlags = ['valueMissing', 'typeMismatch', 'patternMismatch', 'tooLong', 'tooShort', 'rangeUnderflow', 'rangeOverflow', 'stepMismatch', 'badInput', 'customError'];
    const validityOf = (el) => {
      const v = validity.get(el) || { flags: {}, message: '' };
      const o = {};
      let valid = true;
      for (const f of validityFlags) {
        o[f] = !!v.flags[f];
        if (o[f]) valid = false;
      }
      o.valid = valid;
      return o;
    };
    const barred = (el) => el.hasAttribute('disabled') || !!el.closest('datalist') || !!el.closest('fieldset[disabled]');
    Object.defineProperties(ElementInternals.prototype, {
      shadowRoot: {
        get() {
          elOf(this);
          return null;
        },
        configurable: true,
        enumerable: true,
      },
      states: {
        get() {
          const el = elOf(this);
          const r = recOf(el);
          if (!r.states) {
            r.states = Object.create(CustomStateSet.prototype);
            stateSets.set(r.states, [el, new Set()]);
          }
          return r.states;
        },
        configurable: true,
        enumerable: true,
      },
      form: {
        get() {
          const el = faceOf(this);
          const id = el.getAttribute('form');
          if (id !== null) {
            const f = el.isConnected ? el.ownerDocument.getElementById(id) : null;
            return f && f.localName === 'form' && f.namespaceURI === XHTML ? f : null;
          }
          return el.closest('form');
        },
        configurable: true,
        enumerable: true,
      },
      willValidate: {
        get() {
          return !barred(faceOf(this));
        },
        configurable: true,
        enumerable: true,
      },
      validity: {
        get() {
          return validityOf(faceOf(this));
        },
        configurable: true,
        enumerable: true,
      },
      validationMessage: {
        get() {
          const el = faceOf(this);
          const v = validity.get(el);
          return v && !barred(el) ? v.message : '';
        },
        configurable: true,
        enumerable: true,
      },
      labels: {
        get() {
          const el = faceOf(this);
          return staticList(el.isConnected ? [...el.ownerDocument.querySelectorAll('label')].filter((l) => l.control === el) : []);
        },
        configurable: true,
        enumerable: true,
      },
    });
    Object.assign(ElementInternals.prototype, {
      setFormValue(value, state) {
        const el = faceOf(this);
        recOf(el).formValue = value === undefined ? null : value;
        recOf(el).formState = arguments.length > 1 ? state : value;
      },
      setValidity(flags, message, anchor) {
        const el = faceOf(this);
        flags = flags || {};
        const f = {};
        let invalid = false;
        for (const k of validityFlags) if ((f[k] = !!flags[k])) invalid = true;
        if (invalid && (message === undefined || String(message) === '')) throw new TypeError('a message is needed when a flag is set');
        validity.set(el, { flags: f, message: invalid ? String(message) : '' });
      },
      checkValidity() {
        const el = faceOf(this);
        if (barred(el) || validityOf(el).valid) return true;
        dispatch(el, new Event('invalid', { cancelable: true }));
        return false;
      },
      reportValidity() {
        return this.checkValidity();
      },
    });
    Object.defineProperty(ElementInternals.prototype, Symbol.toStringTag, { value: 'ElementInternals', configurable: true });
    // The ARIA properties of internals are not reflected: they are the
    // element's default ones.
    for (const k of ariaNames) {
      Object.defineProperty(ElementInternals.prototype, k, {
        get() {
          const v = recOf(elOf(this)).aria;
          return v && k in v ? v[k] : null;
        },
        set(v) {
          const r = recOf(elOf(this));
          (r.aria || (r.aria = {}))[k] = v;
        },
        configurable: true,
        enumerable: true,
      });
    }
    hidden(HTMLElement.prototype, 'attachInternals', function attachInternals() {
      if (N.ceIs(this[H]) !== null) throw notSupported('a customized built-in element has no internals');
      const d = lookup(N.owner(this[H]), N.ns(this[H]), this.localName, null);
      if (!d) throw notSupported('the element is not a custom element');
      if (d.disableInternals) throw notSupported('the custom element disables its internals');
      if (attached.has(this)) throw notSupported('the internals are attached already');
      const st = N.ceState(this[H]);
      if (st !== 'precustomized' && st !== 'custom') throw notSupported('the element is not custom yet');
      attached.add(this);
      const i = Object.create(ElementInternals.prototype);
      internalsEl.set(i, this);
      return i;
    });
    Object.assign(g, { ElementInternals, CustomStateSet });
    faceHooks.is = (el) => faces.has(el) && N.ceState(el[H]) === 'custom';
    faceHooks.flags = (el) => Object.assign({}, (validity.get(el) || { flags: {} }).flags);
    faceHooks.message = (el) => (validity.get(el) || { message: '' }).message;

    const callbackNames = ['connectedCallback', 'disconnectedCallback', 'connectedMoveCallback', 'adoptedCallback', 'attributeChangedCallback'];
    const formCallbackNames = ['formAssociatedCallback', 'formResetCallback', 'formDisabledCallback', 'formStateRestoreCallback'];
    Object.assign(CustomElementRegistry.prototype, {
      define(name, ctor, options) {
        const s = regState(this);
        needArgs(arguments, 2);
        name = String(name);
        if (typeof ctor !== 'function') throw new TypeError('the constructor is not a function');
        const ext = options !== undefined && options !== null && options.extends !== undefined ? String(options.extends) : null;
        if (!isConstructor(ctor)) throw new TypeError('the constructor is not a constructor');
        if (!validCEName(name)) throw new DOMException("'" + name + "' is not a valid custom element name", 'SyntaxError');
        if (s.byName.has(name)) throw notSupported("'" + name + "' is defined already");
        if (s.byCtor.has(ctor)) throw notSupported('the constructor is defined already');
        let localName = name;
        if (ext !== null) {
          if (validCEName(ext)) throw notSupported('a custom element cannot extend a custom element');
          if (interfaceOf(ext) === g.HTMLUnknownElement) throw notSupported("'" + ext + "' is not an HTML element");
          localName = ext;
        }
        if (s.running) throw notSupported('an element is being defined');
        s.running = true;
        const callbacks = {};
        let observed = [], formAssociated = false, disableInternals = false, disableShadow = false;
        try {
          const proto = ctor.prototype;
          if (proto === null || (typeof proto !== 'object' && typeof proto !== 'function')) throw new TypeError('the prototype of the constructor is not an object');
          const get = (k) => {
            const v = proto[k];
            if (v === undefined) return;
            if (typeof v !== 'function') throw new TypeError('the ' + k + ' is not a function');
            callbacks[k] = v;
          };
          callbackNames.forEach(get);
          if (callbacks.attributeChangedCallback) {
            const v = ctor.observedAttributes;
            if (v !== undefined) observed = strings(v);
          }
          const df = ctor.disabledFeatures;
          if (df !== undefined) {
            const l = strings(df);
            disableInternals = l.includes('internals');
            disableShadow = l.includes('shadow');
          }
          formAssociated = !!ctor.formAssociated;
          if (formAssociated) formCallbackNames.forEach(get);
        } finally {
          s.running = false;
        }
        const d = { name, localName, ctor, callbacks, observed: new Set(observed), formAssociated, disableInternals, disableShadow, stack: [], reg: s };
        s.byName.set(name, d);
        s.byCtor.set(ctor, d);
        N.ceOn();
        wrapDOM();
        const doc = s.doc();
        if (doc) {
          for (const el of N.ceElements(doc[H], localName)) {
            if (ext === null || N.ceIs(el[H]) === name) enqueueUpgrade(el, d);
          }
        }
        const w = s.waiting.get(name);
        if (w) {
          s.waiting.delete(name);
          w.resolve(ctor);
        }
      },
      get(name) {
        const d = regState(this).byName.get(String(name));
        return d ? d.ctor : undefined;
      },
      getName(ctor) {
        const s = regState(this);
        if (typeof ctor !== 'function') throw new TypeError('the constructor is not a function');
        const d = s.byCtor.get(ctor);
        return d ? d.name : null;
      },
      whenDefined(name) {
        try {
          const s = regState(this);
          name = String(name);
          if (!validCEName(name)) return Promise.reject(new DOMException("'" + name + "' is not a valid custom element name", 'SyntaxError'));
          const d = s.byName.get(name);
          if (d) return Promise.resolve(d.ctor);
          let w = s.waiting.get(name);
          if (!w) {
            w = {};
            w.promise = new Promise((resolve) => (w.resolve = resolve));
            s.waiting.set(name, w);
          }
          return w.promise;
        } catch (e) {
          return Promise.reject(e);
        }
      },
      upgrade(root) {
        regState(this);
        for (const el of N.ceElements(h(root))) tryUpgrade(el);
      },
    });
    for (const k of Object.keys(CustomElementRegistry.prototype)) {
      Object.defineProperty(CustomElementRegistry.prototype, k, { enumerable: true });
    }
    Object.defineProperty(CustomElementRegistry.prototype, Symbol.toStringTag, { value: 'CustomElementRegistry', configurable: true });
    // define and upgrade run the reactions they cause before they return.
    for (const k of ['define', 'upgrade']) CustomElementRegistry.prototype[k] = ceReactions(CustomElementRegistry.prototype[k]);
    g.CustomElementRegistry = CustomElementRegistry;
    const pageRegistry = newRegistry(() => document);
    def(g, 'customElements', () => pageRegistry);
    ceNewRegistry = newRegistry;
  }
  g.CSS = {
    supports(a, b) {
      if (arguments.length === 0) throw new TypeError('CSS.supports takes a condition');
      return arguments.length >= 2 ? N.cssSupports(String(a), String(b)) : N.cssSupports(String(a));
    },
    escape: (...a) => {
      if (a.length === 0) throw new TypeError('CSS.escape takes a string');
      return cssEscape(a[0]);
    },
  };
  const cssEscape = (s) =>
      String(s).replace(/[\0-\x1f\x7f]|^-?\d|^-$|[^\w\u0080-￿-]/g, (c, i) => {
        if (c === '\0') return '�';
        if (/[\x01-\x1f\x7f]/.test(c) || (/\d/.test(c[c.length - 1]) && (i === 0 || c[0] === '-'))) return (c.length > 1 ? c.slice(0, -1) : '') + '\\' + c.charCodeAt(c.length - 1).toString(16) + ' ';
        if (c === '-') return '\\-';
        return '\\' + c;
      });
  Object.defineProperty(g.CSS, Symbol.toStringTag, { value: 'CSS', configurable: true });
  Object.defineProperty(g, 'CSS', { value: g.CSS, writable: true, configurable: true, enumerable: false });
  g.crypto = {
    getRandomValues(a) {
      for (let i = 0; i < a.length; i++) a[i] = Math.floor(Math.random() * 4294967296);
      return a;
    },
    randomUUID() {
      const h = '0123456789abcdef';
      let s = '';
      for (let i = 0; i < 36; i++) s += i === 8 || i === 13 || i === 18 || i === 23 ? '-' : i === 14 ? '4' : i === 19 ? h[8 + Math.floor(Math.random() * 4)] : h[Math.floor(Math.random() * 16)];
      return s;
    },
  };
  g.Image = function (w, hgt) {
    const img = document.createElement('img');
    if (w !== undefined) img.width = w;
    if (hgt !== undefined) img.height = hgt;
    return img;
  };
  g.Image.prototype = HTMLImageElement.prototype;
  g.Option = function (text, value, defaultSelected, selected) {
    const o = document.createElement('option');
    if (text !== undefined) o.text = text;
    if (value !== undefined) o.value = value;
    if (defaultSelected) o.defaultSelected = true;
    N.setOptSelected(o[H], !!selected);
    return o;
  };
  g.Option.prototype = HTMLOptionElement.prototype;
  g.DOMParser = class {
    parseFromString() {
      throw new DOMException('DOMParser is not supported', 'NotSupportedError');
    }
  };
  // structuredClone copies through JSON; the platform objects that cannot
  // be serialized are refused.
  g.structuredClone = (v) => {
    if (v === undefined) return undefined;
    const refuse = (x) => {
      if (typeof x === 'function' || typeof x === 'symbol' || isA(x, URL) || isA(x, URLSearchParams) || isA(x, Node)) {
        throw new DOMException('the value cannot be cloned', 'DataCloneError');
      }
    };
    refuse(v);
    return JSON.parse(
      JSON.stringify(v, (k, x) => {
        refuse(x);
        return x;
      }),
    );
  };
  g.reportError = report;

  // ---- other documents ----
  // The documents other than the page's: those that scripts make and those
  // of frames, see documents.go. Their nodes have them as ownerDocument;
  // the Document getters that are of the page give theirs.
  {
    const XHTML = 'http://www.w3.org/1999/xhtml';
    const SVGNS = 'http://www.w3.org/2000/svg';
    const proto = Document.prototype;
    const getter = (k) => Object.getOwnPropertyDescriptor(proto, k).get;
    // ours makes a getter of Document that is the page's for the page and
    // get for other documents.
    const ours = (k, get) => {
      const page = getter(k);
      const d = Object.getOwnPropertyDescriptor(proto, k);
      Object.defineProperty(proto, k, { get() { return this === document ? page.call(this) : get.call(this); }, set: d.set, configurable: true, enumerable: true });
    };
    const method = (k, f) => {
      const page = proto[k];
      hidden(proto, k, function (...args) {
        return this === document ? page.apply(this, args) : f.apply(this, args);
      });
    };
    const info = (d) => N.docInfo(d[H]) || { url: 'about:blank', type: 'application/xml', frame: null };
    const adopt = (n, d) => (n && n[H] !== undefined ? N.adopt(n[H], d[H]) : n);
    // made adopts a node that is made for document d, which is of the
    // realm of d.
    const made = (n, d) => inRealmOf(d, adopt(n, d));

    def(Node.prototype, 'ownerDocument', function () {
      return N.owner(this[H]);
    });

    const IK = Symbol('implementation');
    class DOMImplementation {
      constructor() {
        throw new TypeError('Illegal constructor');
      }
      hasFeature() {
        return true;
      }
      createDocumentType(name, publicId, systemId) {
        name = String(name);
        if (/[\0\t\n\f\r >]/.test(name)) throw new DOMException('the name is not valid', 'InvalidCharacterError');
        return made(N.doctype(name, String(publicId), String(systemId)), this[IK]);
      }
      createDocument(ns, qname, doctype) {
        needArgs(arguments, 2);
        const type = ns === XHTML ? 'application/xhtml+xml' : ns === SVGNS ? 'image/svg+xml' : 'application/xml';
        const d = inRealmOf(this[IK], N.newDocument(type));
        qname = qname === null ? '' : String(qname);
        const el = qname !== '' ? d.createElementNS(ns, qname) : null;
        if (doctype !== undefined && doctype !== null) d.appendChild(doctype);
        if (el) d.appendChild(el);
        return d;
      }
      createHTMLDocument(title) {
        return inRealmOf(this[IK], N.newHTMLDocument(title));
      }
    }
    def(proto, 'implementation', function () {
      return cache(this, IK, (d) => {
        const o = inRealmOf(d, Object.create(DOMImplementation.prototype));
        hidden(o, IK, d);
        return o;
      });
    });
    g.DOMImplementation = DOMImplementation;

    ours('URL', function () {
      return info(this).url;
    });
    ours('documentURI', function () {
      return info(this).url;
    });
    ours('contentType', function () {
      return N.docType(this[H]);
    });
    ours('readyState', function () {
      return N.docReady(this[H]);
    });
    ours('defaultView', function () {
      return windowOf(this);
    });
    ours('location', function () {
      const w = windowOf(this);
      return w ? w.location : null;
    });
    ours('cookie', () => '');
    ours('domain', function () {
      // Documents of about: URLs have the origin of the document that
      // made them.
      const url = info(this).url;
      if (/^about:/.test(url)) return document.domain;
      const u = N.parseURL(url);
      return u ? u.hostname : '';
    });
    ours('activeElement', function () {
      return this.body || this.documentElement;
    });
    ours('currentScript', () => null);
    ours('compatMode', function () {
      return info(this).type === 'text/html' && N.docQuirks(this[H]) ? 'BackCompat' : 'CSS1Compat';
    });

    method('createElement', function (name, opts) {
      name = String(name);
      const t = info(this).type;
      return ceCreate(this, () => made(t === 'text/html' ? N.create(name, '') : N.create(name, t === 'application/xhtml+xml' ? XHTML : 'null'), this), isOption(opts));
    });
    method('createElementNS', function (ns, name, opts) {
      ns = ns === null || ns === undefined ? null : String(ns);
      name = String(name);
      return ceCreate(this, () => made(N.createNS(ns, name), this), isOption(opts));
    });
    for (const k of ['createTextNode', 'createComment', 'createDocumentFragment']) {
      const page = proto[k];
      method(k, function (...args) {
        return made(page.apply(this, args), this);
      });
    }
    newDocument = () => N.newDocument('application/xml');
    // XML documents have CDATA sections, all have processing instructions.
    hidden(proto, 'createCDATASection', function (data) {
      data = String(data);
      if (info(this).type === 'text/html') throw new DOMException('HTML documents have no CDATA sections', 'NotSupportedError');
      if (data.includes(']]>')) throw new DOMException('the data has ]]>', 'InvalidCharacterError');
      return made(N.createCDATA(data), this);
    });
    hidden(proto, 'createProcessingInstruction', function (target, data) {
      target = String(target);
      data = String(data);
      if (!xmlName.test(target)) throw new DOMException('the target is not a name', 'InvalidCharacterError');
      if (data.includes('?>')) throw new DOMException('the data has ?>', 'InvalidCharacterError');
      const n = N.createPI(target, data);
      return this === document ? n : made(n, this);
    });
    method('createRange', function () {
      const r = new Range();
      r.setStart(this, 0);
      r.setEnd(this, 0);
      return r;
    });
    method('open', function (...args) {
      if (args.length > 2) {
        const w = windowOf(this);
        if (!w) throw new DOMException('the document has no window', 'InvalidAccessError');
        return w.open(...args);
      }
      N.docOpen(this[H]);
      return this;
    });
    method('write', function (...s) {
      N.docWrite(this[H], s.map(String).join(''));
    });
    method('writeln', function (...s) {
      N.docWrite(this[H], s.map(String).join('') + '\n');
    });
    method('close', function () {
      N.docClose(this[H]);
    });
    hidden(proto, 'importNode', function (n, deep) {
      if (isA(n, Attr)) {
        const c = n.cloneNode();
        c[AS].doc = this;
        return c;
      }
      if (N.type(h(n)) === 9) throw new DOMException('a document cannot be imported', 'NotSupportedError');
      const c = N.clone(n[H], !!deep);
      formCloned(n, c, !!deep);
      return ceCloned(made(c, this));
    });
    hidden(proto, 'adoptNode', function (n) {
      if (isA(n, Attr)) {
        if (n.ownerElement) n.ownerElement.removeAttributeNode(n);
        n[AS].doc = this;
        return n;
      }
      if (N.type(h(n)) === 9) throw new DOMException('a document cannot be adopted', 'NotSupportedError');
      if (isA(n, ShadowRoot)) throw new DOMException('a shadow root cannot be adopted', 'HierarchyRequestError');
      if (n.parentNode) n.parentNode.removeChild(n); // also in the same document
      return adopt(n, this);
    });
    def(DocumentType.prototype, 'publicId', function () {
      return N.doctypeId(this[H], 'public');
    });
    def(DocumentType.prototype, 'systemId', function () {
      return N.doctypeId(this[H], 'system');
    });

    // The computed style of an element of another document.
    const computedStyle = (el) => {
      const vals = (el && el[H] !== undefined && N.frameComputed(el[H])) || {};
      const t = {
        getPropertyValue: (k) => vals[String(k).toLowerCase()] || '',
        getPropertyPriority: () => '',
        item: (i) => Object.keys(vals)[i] || '',
        get length() {
          return Object.keys(vals).length;
        },
        cssText: '',
      };
      return new Proxy(t, {
        get(o, k) {
          if (typeof k !== 'string' || k in o) return o[k];
          const v = vals[k === 'cssFloat' ? 'float' : kebab(k)];
          return v === undefined ? '' : v;
        },
      });
    };

    // The windows of frames, by their documents: each is the global object
    // of the realm of its document, see the realms. What it does not have
    // of its own is the page's, copied to its realm.
    const windows = new WeakMap();
    hidden(g, '__builtinsDone', () => {
      delete g.__builtinsDone;
      builtinNames = new Set(Reflect.ownKeys(g));
    });
    // The rest of the window is the page's, but only what the browser
    // defines: the names the page's scripts declare are not the frame's.
    const shared = (k) => builtinNames === null || typeof k === 'symbol' || builtinNames.has(k);
    // realmGlobal is global k of realm R that the window does not have of
    // its own.
    const realmGlobal = (R, k) => {
      let v = R.globals.get(k);
      if (v !== undefined || R.globals.has(k)) return v;
      if (!shared(k)) return undefined;
      const d = Object.getOwnPropertyDescriptor(g, k);
      if (!d || !('value' in d) || typeof d.value !== 'function' || nativeNames.has(k)) return g[k];
      v = realmValue(R, d.value);
      R.globals.set(k, v);
      return v;
    };
    // childWindow is the window of the i-th frame of a document.
    const childWindow = (doc, i) => {
      const els = doc ? N.frameEls(doc[H]) : [];
      return i < els.length ? els[i].contentWindow : undefined;
    };
    realmWindow = (R) => {
      const doc = R.doc, el = R.el;
      const t = Object.create(realmProto(R, EventTarget.prototype));
      const active = () => N.docActive(doc[H]) === true;
      R.active = active;
      const loc = () => {
        const u = info(doc).url;
        const o = N.parseURL(u) || {};
        o.href = u;
        o.origin = o.protocol && o.host ? o.protocol + '//' + o.host : 'null';
        o.toString = () => u;
        o.assign = o.replace = (v) => {
          el.src = String(v);
        };
        o.reload = () => {};
        return o;
      };
      let w;
      Object.defineProperties(t, {
        document: { get: () => (active() ? doc : null) },
        window: { get: () => w },
        self: { get: () => w },
        frames: { get: () => w },
        globalThis: { get: () => w },
        parent: { get: () => windowOf(el.ownerDocument) || g },
        top: { get: () => g },
        frameElement: { get: () => el },
        closed: { get: () => !active() },
        customElements: { value: inRealmOf(doc, ceNewRegistry(() => (active() ? doc : null))), enumerable: true },
        location: {
          get: loc,
          set: realmFn(R, (v) => {
            if (N.resolve(String(v)) === null) throw new DOMException('Invalid URL: ' + v, 'SyntaxError');
            el.src = String(v);
          }),
        },
        length: { get: () => (active() ? N.frameEls(doc[H]).length : 0) },
        name: { get: () => el.getAttribute('name') || '' },
        innerWidth: { get: () => el.clientWidth },
        innerHeight: { get: () => el.clientHeight },
      });
      def(t, 'localStorage', () => inRealmOf(doc, storageOf(w, true)));
      def(t, 'sessionStorage', () => inRealmOf(doc, storageOf(w, false)));
      defineHandlers(t, windowHandlers);
      t.matchMedia = realmFn(R, function matchMedia(q) {
        needArgs(arguments, 1);
        return makeMQL(String(q), () => (el.isConnected && N.frameDoc(el[H]) === doc ? [el.clientWidth, el.clientHeight] : null));
      });
      t.getComputedStyle = realmFn(R, (e) => (N.frameComputed(h(e)) ? computedStyle(e) : g.getComputedStyle(e)));
      // open in the frame itself navigates it.
      t.open = (u, name, features) => {
        if (String(name) !== '_self') return g.open(u, name, features);
        const base = info(doc).url;
        N.navigateFrame(el[H], new g.URL(String(u), /^about:/.test(base) ? el.baseURI : base).href);
        return w;
      };
      t.postMessage = (data) => {
        g.setTimeout(() => __dispatch(w, 'message', { data, origin: g.origin, source: g }), 0);
      };
      // The Function of the realm makes functions that see its window's
      // names and report their exceptions there, see reportFor.
      t.Function = function Function(...args) {
        const body = args.length > 0 ? String(args.pop()) : '';
        const f = new g.Function('window', 'with (window) { return function anonymous(' + args.map(String).join(',') + '\n) {\n' + body + '\n}; }')(w);
        fnRealms.set(f, R);
        return f;
      };
      t.Function.prototype = Function.prototype;
      // Timers and microtasks of a frame that is gone do not run.
      for (const k of ['setTimeout', 'setInterval']) {
        const f = g[k];
        t[k] = function (fn, ...rest) {
          if (!active()) return 0;
          const cb = realmCallback(fn);
          const run = typeof fn === 'function' ? function (...a) {
            if (active()) return cb.apply(this, a);
          } : fn;
          return f.call(g, run, ...rest);
        };
      }
      t.queueMicrotask = function (fn) {
        if (typeof fn !== 'function') return g.queueMicrotask(fn);
        const cb = realmCallback(fn);
        g.queueMicrotask(() => {
          if (active()) cb();
        });
      };
      w = new Proxy(t, {
        get: (o, k, r) => {
          if (k in o) return Reflect.get(o, k, r);
          if (typeof k === 'string' && isIndex(k)) return active() ? childWindow(doc, +k) : undefined;
          return realmGlobal(R, k);
        },
        has: (o, k) => k in o || (shared(k) && k in g),
      });
      R.w = w;
      windows.set(doc, w);
      frameWindows.add(w);
      return w;
    };
    ceFrameRegistry = (d) => {
      const w = info(d).frame ? windowOf(d) : null;
      return w && w !== g ? w.customElements : null;
    };
    ceAdoptInto = adopt;
    const windowOf = (d) => {
      if (d === document) return g;
      if (!d) return null;
      let w = windows.get(d);
      if (w) return w;
      const f = info(d).frame;
      if (!f) return null;
      // A document that was wrapped before it was a frame's.
      const R = newRealm();
      N.realmDoc(d[H]);
      R.doc = d;
      R.el = f;
      const p = Object.getPrototypeOf(d);
      if (mainProtos.has(p)) Object.setPrototypeOf(d, realmProto(R, p));
      return realmWindow(R);
    };
    // The window of a frame whose document is not the page's to see.
    const closedWindows = new WeakMap();
    const otherWindow = (el) => {
      let w = closedWindows.get(el);
      if (!w) {
        w = { postMessage() {}, closed: false, length: 0, parent: g, top: g, frameElement: null, focus() {}, blur() {} };
        w.window = w.self = w;
        closedWindows.set(el, w);
      }
      return w;
    };
    // A script of a frame runs with the window of the frame as its global
    // object: its names are found there first, and those it declares are
    // the window's, for its other scripts and its handlers.
    const declare = (w, name, get, set) => {
      Object.defineProperty(w, name, { get, set, configurable: true, enumerable: true });
    };
    hidden(g, '__frameRun', (doc, code, names) => {
      const w = windowOf(doc);
      let head = '';
      for (const n of names) head += '__declare(window, "' + n + '", function () { return ' + n + '; }, function (v) { ' + n + ' = v; });\n';
      new Function('window', '__declare', 'with (window) { return (function () {\n' + head + String(code) + '\n}).call(window); }')(w, declare);
    });
    hidden(g, '__frameWindow', (doc) => windowOf(doc));
    frameScope = (t) => {
      const d = N.owner(t[H]);
      if (!d || d === document) return null;
      const w = windowOf(d);
      return w && w !== g ? w : null;
    };

    reflect(g.HTMLObjectElement, ['data'], 'url');
    reflect(g.HTMLObjectElement, ['type', 'name', 'width', 'height']);
    for (const C of [HTMLIFrameElement, g.HTMLObjectElement, g.HTMLEmbedElement]) {
      def(C.prototype, 'contentDocument', function () {
        return N.frameDoc(this[H]);
      });
      def(C.prototype, 'contentWindow', function () {
        const d = N.frameDoc(this[H]);
        if (d) return windowOf(d);
        return this.isConnected && htmlTag(this) !== 'EMBED' ? otherWindow(this) : null;
      });
      hidden(C.prototype, 'getSVGDocument', function () {
        return this.contentDocument;
      });
    }

    // setHTMLUnsafe, parseHTMLUnsafe and the methods that put HTML before,
    // after or in place of a node: the markup is parsed in the context of
    // the element it goes in, and its scripts run with runScripts.
    {
      const isHTMLElement = (n, name) => isA(n, g.Element) && n.namespaceURI === 'http://www.w3.org/1999/xhtml' && n.localName === name;
      const runScripts = (o) => {
        if (o !== undefined && o !== null && typeof o !== 'object' && typeof o !== 'function') throw new TypeError('the options are not an object');
        return !!(o && o.runScripts);
      };
      const parse = (ctx, html, opts) => N.htmlFragment(ctx[H], String(html), runScripts(opts));
      const noHTMLElement = (ctx) => {
        if (isHTMLElement(ctx, 'html')) throw new DOMException('HTML cannot go in an html element', 'HierarchyRequestError');
      };
      // parentContext is the element in whose context markup goes next to
      // a node, or null when it has no parent.
      const parentContext = (node) => {
        const p = node.parentNode;
        if (!p) return null;
        if (p.nodeType === 9) throw new DOMException('HTML cannot go in a document', 'HierarchyRequestError');
        let ctx = p;
        if (isHTMLElement(p, 'template')) throw new DOMException('HTML cannot go next to a child of a template element', 'HierarchyRequestError');
        if (p.nodeType === 11) {
          ctx = N.templateHost(p[H]);
          if (!ctx) throw new DOMException('HTML cannot go in a document fragment', 'HierarchyRequestError');
        }
        noHTMLElement(ctx);
        return ctx;
      };
      for (const C of [g.Element, g.CharacterData]) {
        for (const pos of ['before', 'after', 'replaceWith']) {
          hidden(C.prototype, pos + 'HTMLUnsafe', function (html, opts) {
            const ctx = parentContext(this);
            if (ctx) this[pos](parse(ctx, html, opts));
          });
        }
      }
      for (const pos of ['append', 'prepend']) {
        hidden(g.Element.prototype, pos + 'HTMLUnsafe', function (html, opts) {
          noHTMLElement(this);
          const f = parse(this, html, opts);
          (isHTMLElement(this, 'template') ? this.content : this)[pos](f);
        });
      }
      hidden(g.Element.prototype, 'setHTMLUnsafe', function (html, opts) {
        const f = parse(this, html, opts);
        (isHTMLElement(this, 'template') ? this.content : this).replaceChildren(f);
      });
      hidden(g.Document, 'parseHTMLUnsafe', function (html) {
        return inRealmOf(this, N.parseString(String(html), 'text/html', 'about:blank'));
      });
    }

    g.DOMParser = class DOMParser {
      parseFromString(text, type) {
        if (arguments.length < 2) throw new TypeError('parseFromString takes a string and a type');
        type = String(type);
        if (['text/html', 'text/xml', 'application/xml', 'application/xhtml+xml', 'image/svg+xml'].indexOf(type) < 0) throw new TypeError('DOMParser cannot parse ' + type);
        // The document has the URL of the parser's window's.
        const R = objRealm(this);
        if (R === null || !R.doc) return N.parseString(String(text), type);
        return inRealmOf(this, N.parseString(String(text), type, R.doc.URL));
      }
    };
    g.XMLSerializer = class XMLSerializer {
      serializeToString(n) {
        if (arguments.length < 1) throw new TypeError('serializeToString takes a node');
        if (isA(n, Attr)) return '';
        if (!(isA(n, Node))) throw new TypeError('serializeToString takes a node');
        return N.serializeXML(n[H]);
      }
    };
  }

  // ---- style sheets ----
  // The CSS Object Model: the style sheets of <style> and <link> and those
  // that scripts construct, their rules and media lists. Go parses the
  // text of a sheet into rules (N.cssParseSheet), which become the rule
  // objects here; a change to them gives Go the text of the sheet's rules
  // serialized, which the engine renders instead of the text it came from.
  {
    const RS = Symbol('rule'), SS = Symbol('sheet'), LS = Symbol('list');
    const stateOf = (sym) => (o) => {
      const s = o !== null && typeof o === 'object' ? o[sym] : undefined;
      if (!s) throw new TypeError('Illegal invocation');
      return s;
    };
    const rs = stateOf(RS), ss = stateOf(SS), ls = stateOf(LS);
    const illegal = function () {
      throw new TypeError('Illegal constructor');
    };
    const needArgs = (args, n, what) => {
      if (args.length < n) throw new TypeError(what + ' takes ' + n + ' argument' + (n > 1 ? 's' : ''));
    };
    // indexed returns a proxy of target with the items of get() as
    // indexed properties.
    const indexed = (target, get) =>
      new Proxy(target, {
        get(o, k, r) {
          if (isIndex(k)) return get()[+k];
          return Reflect.get(o, k, r);
        },
        set(o, k, v, r) {
          if (isIndex(k)) return true;
          return Reflect.set(o, k, v, r);
        },
        has(o, k) {
          if (isIndex(k)) return +k < get().length;
          return Reflect.has(o, k);
        },
        ownKeys(o) {
          return get()
            .map((_, i) => String(i))
            .concat(Reflect.ownKeys(o));
        },
        getOwnPropertyDescriptor(o, k) {
          if (isIndex(k)) {
            const a = get();
            return +k < a.length ? { value: a[+k], writable: false, enumerable: true, configurable: true } : undefined;
          }
          return Reflect.getOwnPropertyDescriptor(o, k);
        },
        defineProperty(o, k, d) {
          if (isIndex(k)) return false;
          return Reflect.defineProperty(o, k, d);
        },
      });

    class CSSRuleList {
      constructor() {
        illegal();
      }
      get length() {
        return ls(this).get().length;
      }
      item(i) {
        const a = ls(this).get();
        i = Number(i) >>> 0;
        return i < a.length ? a[i] : null;
      }
      [Symbol.iterator]() {
        return ls(this).get().slice()[Symbol.iterator]();
      }
    }
    const ruleList = (get) => {
      const t = Object.create(CSSRuleList.prototype);
      Object.defineProperty(t, LS, { value: { get } });
      return indexed(t, get);
    };

    // A media list holds its queries serialized; changed tells its
    // owner.
    class MediaList {
      constructor() {
        illegal();
      }
      get mediaText() {
        return ls(this).list.join(', ');
      }
      set mediaText(v) {
        const s = ls(this);
        s.list = v === null ? [] : N.cssMediaList(String(v));
        s.changed();
      }
      get length() {
        return ls(this).list.length;
      }
      item(i) {
        const l = ls(this).list;
        i = Number(i) >>> 0;
        return i < l.length ? l[i] : null;
      }
      appendMedium(m) {
        needArgs(arguments, 1, 'appendMedium');
        const s = ls(this);
        if (N.cssMediaList(String(m)).length !== 1) return;
        const q = N.cssMediaQuery(String(m));
        const v = q === null ? 'not all' : q;
        if (s.list.indexOf(v) >= 0) return;
        s.list.push(v);
        s.changed();
      }
      deleteMedium(m) {
        needArgs(arguments, 1, 'deleteMedium');
        const s = ls(this);
        const q = N.cssMediaQuery(String(m));
        const v = q === null ? 'not all' : q;
        const n = s.list.length;
        s.list = s.list.filter((x) => x !== v);
        if (s.list.length === n) throw new DOMException('the medium is not in the list', 'NotFoundError');
        s.changed();
      }
      toString() {
        return this.mediaText;
      }
      [Symbol.iterator]() {
        return ls(this).list.slice()[Symbol.iterator]();
      }
    }
    Object.defineProperty(MediaList.prototype, 'toString', { enumerable: true });
    const mediaList = (list, changed) => {
      const t = Object.create(MediaList.prototype);
      const s = { list: list.slice(), changed };
      Object.defineProperty(t, LS, { value: s });
      return indexed(t, () => s.list);
    };

    // ---- rules ----
    class CSSRule {
      constructor() {
        illegal();
      }
      get cssText() {
        return cssTextOf(this);
      }
      set cssText(v) {}
      get parentRule() {
        return rs(this).parent || null;
      }
      get parentStyleSheet() {
        return sheetOfRule(this);
      }
      get type() {
        return ruleTypes[rs(this).type] || 0;
      }
    }
    const ruleTypes = { style: 1, import: 3, media: 4, 'font-face': 5, page: 6, keyframes: 7, keyframe: 8, margin: 9, namespace: 10, 'counter-style': 11, supports: 12, 'font-feature-values': 14 };
    const constants = { STYLE_RULE: 1, CHARSET_RULE: 2, IMPORT_RULE: 3, MEDIA_RULE: 4, FONT_FACE_RULE: 5, PAGE_RULE: 6, KEYFRAMES_RULE: 7, KEYFRAME_RULE: 8, MARGIN_RULE: 9, NAMESPACE_RULE: 10, COUNTER_STYLE_RULE: 11, SUPPORTS_RULE: 12, FONT_FEATURE_VALUES_RULE: 14 };
    for (const [k, v] of Object.entries(constants)) {
      Object.defineProperty(CSSRule, k, { value: v, enumerable: true });
      Object.defineProperty(CSSRule.prototype, k, { value: v, enumerable: true });
    }
    // The sheet of a rule, through its parents.
    const sheetOfRule = (r) => {
      for (let s = rs(r); s; s = s.parent ? rs(s.parent) : null) if (!s.parent) return s.sheet || null;
      return null;
    };
    // nestedIn tells whether a rule is a style rule or in one, where
    // rules nest as in style rules.
    const nestedIn = (r) => {
      for (let s = rs(r); s; s = s.parent ? rs(s.parent) : null) if (s.type === 'style' || s.type === 'scope') return true;
      return false;
    };
    const styleProp = (cls) =>
      Object.defineProperty(cls.prototype, 'style', {
        get() {
          const s = rs(this);
          if (!s.style) s.style = ruleStyleOf(this, s.block);
          return s.style;
        },
        set(v) {
          this.style.cssText = v;
        },
        configurable: true,
        enumerable: true,
      });

    class CSSGroupingRule extends CSSRule {
      get cssRules() {
        const s = rs(this);
        if (!s.list) s.list = ruleList(() => s.rules);
        return s.list;
      }
      insertRule(rule, index) {
        needArgs(arguments, 1, 'insertRule');
        const s = rs(this);
        index = index === undefined ? 0 : Number(index) >>> 0;
        return insertInto(s.rules, String(rule), index, nestedIn(this) ? 2 : 1, this, sheetOfRule(this));
      }
      deleteRule(index) {
        needArgs(arguments, 1, 'deleteRule');
        const s = rs(this);
        index = Number(index) >>> 0;
        if (index >= s.rules.length) throw new DOMException('no rule at ' + index, 'IndexSizeError');
        const [r] = s.rules.splice(index, 1);
        detach(r);
        ruleChanged(this);
      }
    }
    class CSSConditionRule extends CSSGroupingRule {
      get conditionText() {
        const s = rs(this);
        return s.type === 'media' ? s.media.mediaText : s.d.prelude;
      }
    }
    class CSSMediaRule extends CSSConditionRule {
      get media() {
        return rs(this).media;
      }
      set media(v) {
        rs(this).media.mediaText = v;
      }
      get matches() {
        return N.matchMedia(rs(this).media.mediaText || 'all');
      }
    }
    class CSSSupportsRule extends CSSConditionRule {
      get matches() {
        return N.cssSupports(rs(this).d.prelude);
      }
    }
    class CSSContainerRule extends CSSConditionRule {
      get containerName() {
        const m = /^(?!\(|not\b|style\(|scroll-state\()(\S+)/i.exec(rs(this).d.prelude);
        return m ? m[1] : '';
      }
      get containerQuery() {
        const c = rs(this).d.prelude;
        const n = this.containerName;
        return n ? c.slice(n.length).trim() : c;
      }
    }
    class CSSStyleRule extends CSSGroupingRule {
      get selectorText() {
        return rs(this).sel;
      }
      set selectorText(v) {
        const s = rs(this);
        const sheet = sheetOfRule(this);
        const sel = N.cssSelectors(String(v), sheet ? namespacesOf(sheet) : {}, !!s.parent && nestedIn(s.parent));
        if (sel === null) return;
        s.sel = sel;
        ruleChanged(this);
      }
    }
    styleProp(CSSStyleRule);
    class CSSImportRule extends CSSRule {
      get href() {
        return rs(this).d.href;
      }
      get media() {
        return rs(this).media;
      }
      set media(v) {
        rs(this).media.mediaText = v;
      }
      get styleSheet() {
        const s = rs(this);
        if (s.imported === undefined) {
          if (s.d.supports !== '' && !N.cssSupports(s.d.supports) && !N.cssSupports('(' + s.d.supports + ')')) return (s.imported = null);
          const sheet = sheetOfRule(this);
          const base = sheet ? sheetBase(sheet) : document.baseURI;
          let href = s.d.href;
          try {
            href = new g.URL(href, base).href;
          } catch (e) {}
          const owner = sheet && ss(sheet).owner;
          s.imported = newSheet({ href, ownerRule: this, media: s.media, text: owner ? N.cssImportText(owner[H], href) : '' });
        }
        return s.imported;
      }
      get layerName() {
        const d = rs(this).d;
        return d.hasLayer ? d.layer : null;
      }
      get supportsText() {
        const d = rs(this).d;
        return d.supports === '' ? null : d.supports;
      }
    }
    class CSSNamespaceRule extends CSSRule {
      get namespaceURI() {
        return rs(this).d.href;
      }
      get prefix() {
        return rs(this).d.prefix;
      }
    }
    class CSSFontFaceRule extends CSSRule {}
    styleProp(CSSFontFaceRule);
    class CSSPageRule extends CSSGroupingRule {
      get selectorText() {
        return rs(this).sel;
      }
      set selectorText(v) {
        const s = rs(this);
        const t = String(v).trim();
        if (t === '') {
          s.sel = '';
        } else {
          const r = N.cssParseRule('@page ' + t + ' {}', 0, {});
          if (!r) return;
          s.sel = r.prelude;
        }
        ruleChanged(this);
      }
    }
    styleProp(CSSPageRule);
    class CSSMarginRule extends CSSRule {
      get name() {
        return rs(this).d.prelude;
      }
    }
    styleProp(CSSMarginRule);
    class CSSKeyframesRule extends CSSRule {
      get name() {
        return rs(this).name;
      }
      set name(v) {
        rs(this).name = String(v);
        ruleChanged(this);
      }
      get cssRules() {
        const s = rs(this);
        if (!s.list) s.list = ruleList(() => s.rules);
        return s.list;
      }
      get length() {
        return rs(this).rules.length;
      }
      appendRule(text) {
        needArgs(arguments, 1, 'appendRule');
        const d = N.cssParseRule(String(text), 3, {});
        if (!d || d.type !== 'keyframe') return;
        const s = rs(this);
        s.rules.push(makeRule(d, null, this));
        ruleChanged(this);
      }
      deleteRule(key) {
        needArgs(arguments, 1, 'deleteRule');
        const s = rs(this);
        const k = N.cssKeyText(String(key));
        if (k === null) return;
        for (let i = s.rules.length - 1; i >= 0; i--) {
          if (rs(s.rules[i]).key === k) {
            detach(s.rules.splice(i, 1)[0]);
            ruleChanged(this);
            return;
          }
        }
      }
      findRule(key) {
        needArgs(arguments, 1, 'findRule');
        const s = rs(this);
        const k = N.cssKeyText(String(key));
        if (k === null) return null;
        for (let i = s.rules.length - 1; i >= 0; i--) if (rs(s.rules[i]).key === k) return s.rules[i];
        return null;
      }
    }
    class CSSKeyframeRule extends CSSRule {
      get keyText() {
        return rs(this).key;
      }
      set keyText(v) {
        const k = N.cssKeyText(String(v));
        if (k === null) throw new DOMException('not a keyframe selector: ' + v, 'SyntaxError');
        rs(this).key = k;
        ruleChanged(this);
      }
    }
    styleProp(CSSKeyframeRule);
    // The rules whose descriptors are attributes.
    const descriptors = (cls, names) => {
      for (const n of names) {
        const prop = n.replace(/[A-Z]/g, (c) => '-' + c.toLowerCase());
        Object.defineProperty(cls.prototype, n, {
          get() {
            return N.cssBlockGet(rs(this).block, prop);
          },
          set(v) {
            if (N.cssBlockSet(rs(this).block, prop, String(v), false)) ruleChanged(this);
          },
          configurable: true,
          enumerable: true,
        });
      }
    };
    class CSSCounterStyleRule extends CSSRule {
      get name() {
        return rs(this).name;
      }
      set name(v) {
        const r = N.cssParseRule('@counter-style ' + String(v) + ' {}', 0, {});
        if (!r) return;
        rs(this).name = r.prelude;
        ruleChanged(this);
      }
    }
    descriptors(CSSCounterStyleRule, ['system', 'symbols', 'additiveSymbols', 'negative', 'prefix', 'suffix', 'range', 'pad', 'speakAs', 'fallback']);
    class CSSPropertyRule extends CSSRule {
      get name() {
        return rs(this).d.prelude;
      }
      get syntax() {
        const v = N.cssBlockGet(rs(this).block, 'syntax');
        return v.replace(/^"(.*)"$/, '$1');
      }
      get inherits() {
        return N.cssBlockGet(rs(this).block, 'inherits') === 'true';
      }
      get initialValue() {
        const b = rs(this).block;
        return N.cssBlockLength(b) && N.cssBlockGet(b, 'initial-value') !== '' ? N.cssBlockGet(b, 'initial-value') : null;
      }
    }
    class CSSFontPaletteValuesRule extends CSSRule {
      get name() {
        return rs(this).d.prelude;
      }
    }
    descriptors(CSSFontPaletteValuesRule, ['fontFamily', 'basePalette', 'overrideColors']);
    class CSSFontFeatureValuesRule extends CSSRule {
      get fontFamily() {
        return rs(this).d.prelude;
      }
    }
    class CSSLayerBlockRule extends CSSGroupingRule {
      get name() {
        return rs(this).d.prelude;
      }
    }
    class CSSLayerStatementRule extends CSSRule {
      get nameList() {
        const s = rs(this);
        if (!s.names) s.names = Object.freeze(s.d.names.slice());
        return s.names;
      }
    }
    class CSSScopeRule extends CSSGroupingRule {
      get start() {
        const v = rs(this).d.start;
        return v === '' ? null : v;
      }
      get end() {
        const v = rs(this).d.end;
        return v === '' ? null : v;
      }
    }
    class CSSStartingStyleRule extends CSSGroupingRule {}
    class CSSNestedDeclarations extends CSSRule {}
    styleProp(CSSNestedDeclarations);
    const ruleClasses = {
      style: CSSStyleRule, import: CSSImportRule, namespace: CSSNamespaceRule, media: CSSMediaRule, supports: CSSSupportsRule,
      'font-face': CSSFontFaceRule, page: CSSPageRule, margin: CSSMarginRule, keyframes: CSSKeyframesRule, keyframe: CSSKeyframeRule,
      'counter-style': CSSCounterStyleRule, 'layer-block': CSSLayerBlockRule, 'layer-statement': CSSLayerStatementRule,
      container: CSSContainerRule, scope: CSSScopeRule, 'starting-style': CSSStartingStyleRule, property: CSSPropertyRule,
      'font-feature-values': CSSFontFeatureValuesRule, 'font-palette-values': CSSFontPaletteValuesRule, nested: CSSNestedDeclarations,
    };
    const classes = { CSSRule, CSSRuleList, MediaList, CSSGroupingRule, CSSConditionRule, CSSMediaRule, CSSSupportsRule, CSSContainerRule, CSSStyleRule, CSSImportRule, CSSNamespaceRule, CSSFontFaceRule, CSSPageRule, CSSMarginRule, CSSKeyframesRule, CSSKeyframeRule, CSSCounterStyleRule, CSSPropertyRule, CSSFontPaletteValuesRule, CSSFontFeatureValuesRule, CSSLayerBlockRule, CSSLayerStatementRule, CSSScopeRule, CSSStartingStyleRule, CSSNestedDeclarations };
    for (const [name, cls] of Object.entries(classes)) {
      Object.defineProperty(cls.prototype, Symbol.toStringTag, { value: name, configurable: true });
    }

    // makeRule makes the object of the rule that Go parsed as d, in the
    // sheet sheet or in the rule parent.
    const makeRule = (d, sheet, parent) => {
      const cls = d.type === 'feature-block' ? CSSRule : ruleClasses[d.type];
      const r = inRealmOf(sheet || parent, Object.create(cls.prototype));
      const s = { type: d.type, d, sheet, parent: parent || null, block: d.block, sel: d.prelude, name: d.prelude, key: d.prelude };
      Object.defineProperty(r, RS, { value: s });
      if (d.type === 'media' || d.type === 'import') s.media = mediaList(d.media, () => ruleChanged(r));
      if (d.type === 'keyframes' && d.prelude === '' ) s.name = '';
      s.rules = Array.from(d.rules, (k) => makeRule(k, null, r));
      // A keyframes indexed getter.
      if (d.type === 'keyframes') return keyframesProxy(r, s);
      return r;
    };
    const keyframesProxy = (r, s) => {
      const p = indexed(r, () => s.rules);
      // The rules find their parent as the object scripts have.
      for (const k of s.rules) rs(k).parent = p;
      s.self = p;
      return p;
    };
    const detach = (r) => {
      const s = rs(r);
      s.parent = null;
      s.sheet = null;
    };

    // ---- serialization ----
    const indent = (t) =>
      t
        .split('\n')
        .map((l) => '  ' + l)
        .join('\n');
    const groupText = (head, rules) => {
      if (!rules.length) return head + ' {\n}';
      return head + ' {\n' + rules.map((k) => indent(cssTextOf(k))).join('\n') + '\n}';
    };
    const blockText = (head, block) => {
      const t = N.cssBlockText(block);
      return head + (t ? ' { ' + t + ' }' : ' { }');
    };
    const quote = (s) => '"' + s.replace(/[\\"]/g, '\\$&').replace(/\n/g, '\\a ') + '"';
    const ident = (s) => (/^-?[_a-zA-Z\u0080-\uffff][-_a-zA-Z0-9\u0080-\uffff]*$/.test(s) && !/^-?\d/.test(s) ? s : CSS.escape(s));
    const cssTextOf = (r) => {
      const s = rs(r);
      const d = s.d;
      switch (s.type) {
        case 'style': {
          const t = N.cssBlockText(s.block);
          if (!s.rules.length) return s.sel + (t ? ' { ' + t + ' }' : ' { }');
          const parts = (t ? [t] : []).concat(s.rules.map((k) => cssTextOf(k)));
          return s.sel + ' {\n' + parts.map(indent).join('\n') + '\n}';
        }
        case 'nested':
          return N.cssBlockText(s.block);
        case 'import': {
          let t = '@import url(' + quote(d.href) + ')';
          if (d.hasLayer) t += d.layer === '' ? ' layer' : ' layer(' + d.layer + ')';
          if (d.supports !== '') t += ' supports(' + d.supports + ')';
          if (s.media.length) t += ' ' + s.media.mediaText;
          return t + ';';
        }
        case 'namespace':
          return '@namespace ' + (d.prefix ? ident(d.prefix) + ' ' : '') + 'url(' + quote(d.href) + ');';
        case 'media':
          return groupText('@media ' + s.media.mediaText, s.rules);
        case 'supports':
          return groupText('@supports ' + d.prelude, s.rules);
        case 'container':
          return groupText('@container ' + d.prelude, s.rules);
        case 'layer-block':
          return groupText('@layer' + (d.prelude ? ' ' + d.prelude : ''), s.rules);
        case 'layer-statement':
          return '@layer ' + d.names.join(', ') + ';';
        case 'starting-style':
          return groupText('@starting-style', s.rules);
        case 'scope':
          return groupText('@scope' + (d.prelude ? ' ' + d.prelude : ''), s.rules);
        case 'font-face':
          return blockText('@font-face', s.block);
        case 'page': {
          const head = '@page' + (s.sel ? ' ' + s.sel : '');
          if (!s.rules.length) return blockText(head, s.block);
          const t = N.cssBlockText(s.block);
          return head + ' {\n' + (t ? [t] : []).concat(s.rules.map((k) => cssTextOf(k))).map(indent).join('\n') + '\n}';
        }
        case 'margin':
          return blockText('@' + d.prelude, s.block);
        case 'keyframes':
          return groupText('@keyframes ' + (/^(initial|inherit|unset|revert|revert-layer|default|none)$/i.test(s.name) ? quote(s.name) : ident(s.name)), s.rules);
        case 'keyframe':
          return blockText(s.key, s.block);
        case 'counter-style':
          return blockText('@counter-style ' + s.name, s.block);
        case 'property':
          return blockText('@property ' + d.prelude, s.block);
        case 'font-palette-values':
          return blockText('@font-palette-values ' + d.prelude, s.block);
        case 'font-feature-values':
          return groupText('@font-feature-values ' + d.prelude, s.rules);
        case 'feature-block':
          return blockText('@' + d.prelude, s.block);
      }
      return '';
    };

    // ---- changes ----
    ruleChanged = (r) => {
      const sheet = sheetOfRule(r);
      if (sheet) sheetChanged(sheet);
    };
    const sheetText = (sheet) => rulesOf(sheet).map((r) => cssTextOf(r)).join('\n');
    const sheetChanged = (sheet) => {
      const s = ss(sheet);
      s.dirty = true;
      if (s.owner && s.owner.isConnected) N.cssSheetChanged(s.owner[H], sheetText(sheet));
      if (s.constructed) adoptedChanged();
    };
    // The rules that may come before others: @import after @charset and
    // @layer statements only, @namespace after those and @import.
    const orderValid = (rules) => {
      let stage = 0;
      for (const r of rules) {
        const t = rs(r).type;
        if (t === 'import') {
          if (stage > 0) return false;
        } else if (t === 'namespace') {
          if (stage > 1) return false;
          stage = 1;
        } else if (t === 'layer-statement' && stage === 0) {
        } else stage = 2;
      }
      return true;
    };
    // insertInto inserts the rule text at index into the rules of a sheet
    // or a rule, parsed in context ctx.
    const insertInto = (rules, text, index, ctx, parent, sheet) => {
      if (index > rules.length) throw new DOMException('the index is past the rules', 'IndexSizeError');
      const d = N.cssParseRule(text, ctx, sheet ? namespacesOf(sheet) : {});
      if (!d) {
        if (ctx !== 0 && N.cssParseRule(text, 0, {})) throw new DOMException('the rule cannot be inserted here', 'HierarchyRequestError');
        throw new DOMException('not a valid rule: ' + text, 'SyntaxError');
      }
      if (index > rules.length) throw new DOMException('the index is past the rules', 'IndexSizeError');
      if (ctx === 0 && d.type === 'import' && sheet && ss(sheet).constructed) throw new DOMException('constructed style sheets cannot have @import', 'SyntaxError');
      const r = makeRule(d, parent ? null : sheet, parent);
      const next = rules.slice();
      next.splice(index, 0, r);
      if (ctx === 0) {
        if (!orderValid(next)) throw new DOMException('the rule cannot be inserted here', 'HierarchyRequestError');
        if (d.type === 'namespace' && rules.some((x) => rs(x).type !== 'import' && rs(x).type !== 'namespace')) throw new DOMException('@namespace after other rules', 'InvalidStateError');
      }
      rules.splice(index, 0, r);
      if (parent) ruleChanged(parent);
      else if (sheet) sheetChanged(sheet);
      return index;
    };
    const namespacesOf = (sheet) => {
      const ns = {};
      for (const r of ss(sheet).rules) {
        const s = rs(r);
        if (s.type === 'namespace') ns[s.d.prefix] = s.d.href;
      }
      return ns;
    };

    // ---- sheets ----
    class StyleSheet {
      constructor() {
        illegal();
      }
      get type() {
        return 'text/css';
      }
      get href() {
        return ss(this).href;
      }
      get ownerNode() {
        return ownerOf(this);
      }
      get parentStyleSheet() {
        const r = ss(this).ownerRule;
        return r ? sheetOfRule(r) : null;
      }
      get title() {
        const s = ss(this);
        if (!ownerOf(this) || s.ownerRule) return null;
        const t = s.owner.getAttribute('title');
        return t === null || t === '' ? null : t;
      }
      get media() {
        return ss(this).media;
      }
      set media(v) {
        ss(this).media.mediaText = v;
      }
      get disabled() {
        return !!ss(this).disabled;
      }
      set disabled(v) {
        const s = ss(this);
        v = !!v;
        if (s.disabled === v) return;
        s.disabled = v;
        if (s.owner) N.cssSheetDisabled(s.owner[H], v);
        if (s.constructed) adoptedChanged();
      }
    }
    // ownerOf returns the element of a sheet while the sheet is its.
    const ownerOf = (sheet) => {
      const s = ss(sheet);
      if (!s.owner) return null;
      if (!s.owner.isConnected || sheets.get(s.owner) !== sheet || sheetOf(s.owner) !== sheet) {
        s.owner = null;
        return null;
      }
      return s.owner;
    };
    // rulesOf returns the rules of a sheet, parsed from its text when it
    // has none yet.
    const rulesOf = (sheet) => {
      const s = ss(sheet);
      if (!s.rules || (!s.dirty && s.link && s.text === null)) {
        if (s.link) s.text = N.cssLinkText(s.owner[H]);
        s.rules = Array.from(N.cssParseSheet(s.text || ''), (d) => makeRule(d, sheet, null));
      }
      return s.rules;
    };
    // checkClean throws for a sheet that is not origin-clean: that of a
    // <link> to another origin without crossorigin, or a sheet it imports,
    // whose rules scripts may not read or change.
    const checkClean = (sheet) => {
      let s = ss(sheet);
      while (s.ownerRule) s = ss(sheetOfRule(s.ownerRule));
      const o = s.owner;
      const href = ss(sheet).href;
      if (!href || /^data:/i.test(href) || originOf(href) === originOf(N.url())) return;
      if (o && o.localName === 'link' && o.hasAttribute('crossorigin')) return;
      if (s.link || ss(sheet).ownerRule) throw new DOMException('the style sheet is of another origin', 'SecurityError');
    };
    const sheetBase = (sheet) => {
      const s = ss(sheet);
      return s.baseURL || s.href || (s.owner ? s.owner.baseURI : document.baseURI);
    };
    class CSSStyleSheet extends StyleSheet {
      constructor(options) {
        // A constructed style sheet.
        const o = options === undefined || options === null ? {} : options;
        if (typeof o !== 'object' && typeof o !== 'function') throw new TypeError('the options are not an object');
        let base = curDoc().baseURI;
        if (o.baseURL !== undefined) {
          try {
            base = new g.URL(String(o.baseURL), curDoc().baseURI).href;
          } catch (e) {
            throw new DOMException('not a valid base URL', 'NotAllowedError');
          }
        }
        const sheet = Object.create(new.target.prototype);
        let media = [];
        if (o.media !== undefined) media = typeof o.media === 'string' ? N.cssMediaList(o.media) : isA(o.media, MediaList) ? ls(o.media).list : N.cssMediaList(String(o.media));
        initSheet(sheet, { href: null, constructed: true, baseURL: base, disabled: !!o.disabled, media, text: '', document: curDoc() });
        return sheet;
      }
      get ownerRule() {
        return ss(this).ownerRule || null;
      }
      get cssRules() {
        checkClean(this);
        const s = ss(this);
        if (!s.list) s.list = ruleList(() => rulesOf(this));
        return s.list;
      }
      get rules() {
        return this.cssRules;
      }
      insertRule(rule, index) {
        needArgs(arguments, 1, 'insertRule');
        checkClean(this);
        index = index === undefined ? 0 : Number(index) >>> 0;
        return insertInto(rulesOf(this), String(rule), index, 0, null, this);
      }
      deleteRule(index) {
        needArgs(arguments, 1, 'deleteRule');
        checkClean(this);
        const rules = rulesOf(this);
        index = Number(index) >>> 0;
        if (index >= rules.length) throw new DOMException('no rule at ' + index, 'IndexSizeError');
        const r = rules[index];
        if (rs(r).type === 'namespace' && rules.some((x) => rs(x).type !== 'import' && rs(x).type !== 'namespace')) throw new DOMException('@namespace with other rules', 'InvalidStateError');
        rules.splice(index, 1);
        detach(r);
        sheetChanged(this);
      }
      addRule(selector, style, index) {
        selector = selector === undefined ? 'undefined' : String(selector);
        style = style === undefined ? 'undefined' : String(style);
        let text = selector + ' { ' + style + ' }';
        if (style === '') text = selector + ' { }';
        const n = rulesOf(this).length;
        this.insertRule(text, index === undefined ? n : index);
        return -1;
      }
      removeRule(index) {
        this.deleteRule(index === undefined ? 0 : index);
      }
      replace(text) {
        const s = ss(this);
        if (!s.constructed) return Promise.reject(new DOMException('only constructed style sheets can be replaced', 'NotAllowedError'));
        if (s.replacing) return Promise.reject(new DOMException('a replace is in progress', 'NotAllowedError'));
        s.replacing = true;
        text = String(text);
        return new Promise((resolve) => {
          setTimeout(() => {
            s.replacing = false;
            replaceRules(this, text);
            resolve(this);
          }, 0);
        });
      }
      replaceSync(text) {
        needArgs(arguments, 1, 'replaceSync');
        const s = ss(this);
        if (!s.constructed) throw new DOMException('only constructed style sheets can be replaced', 'NotAllowedError');
        if (s.replacing) throw new DOMException('a replace is in progress', 'NotAllowedError');
        replaceRules(this, String(text));
      }
    }
    const replaceRules = (sheet, text) => {
      const s = ss(sheet);
      if (s.rules) for (const r of s.rules) detach(r);
      s.rules = Array.from(N.cssParseSheet(text), (d) => d)
        .filter((d) => d.type !== 'import')
        .map((d) => makeRule(d, sheet, null));
      s.text = text;
      sheetChanged(sheet);
    };
    const initSheet = (sheet, o) => {
      const s = Object.assign({ rules: null, dirty: false, disabled: false }, o);
      s.media =
        isA(o.media, MediaList)
          ? o.media
          : mediaList(o.media || [], () => {
              if (s.constructed) adoptedChanged();
            });
      Object.defineProperty(sheet, SS, { value: s });
      return sheet;
    };
    // A sheet is of the realm of its owner node, its rules of that of
    // their sheet.
    const newSheet = (o) => initSheet(inRealmOf(o.owner || o.ownerRule, Object.create(CSSStyleSheet.prototype)), o);
    for (const [name, cls] of Object.entries({ StyleSheet, CSSStyleSheet })) {
      Object.defineProperty(cls.prototype, Symbol.toStringTag, { value: name, configurable: true });
    }

    // The sheets of <style> and <link> elements: one for each text of a
    // <style>, and for each sheet a <link> loads.
    const sheets = new WeakMap();
    const sheetOf = (el) => {
      if (!el.isConnected) return null;
      const link = el.localName === 'link';
      if (link) {
        if (!/(^|\s)stylesheet(\s|$)/i.test(el.getAttribute('rel') || '') || !el.getAttribute('href')) return null;
      } else {
        const t = el.getAttribute('type');
        if (t !== null && t !== '' && t.toLowerCase() !== 'text/css') return null;
      }
      let s = sheets.get(el);
      let text = null;
      if (!link) {
        text = '';
        for (let c = el.firstChild; c; c = c.nextSibling) if (c.nodeType === 3) text += c.data;
      }
      if (s && (link ? ss(s).href !== el.href : ss(s).text !== text)) {
        ss(s).owner = null;
        s = null;
      }
      if (!s) {
        const media = el.getAttribute('media');
        s = newSheet({ owner: el, link, href: link ? el.href : null, text, media: media ? N.cssMediaList(media) : [] });
        sheets.set(el, s);
      }
      return s;
    };
    class StyleSheetList {
      constructor() {
        illegal();
      }
      get length() {
        return ls(this).get().length;
      }
      item(i) {
        const a = ls(this).get();
        i = Number(i) >>> 0;
        return i < a.length ? a[i] : null;
      }
      [Symbol.iterator]() {
        return ls(this).get().slice()[Symbol.iterator]();
      }
    }
    Object.defineProperty(StyleSheetList.prototype, Symbol.toStringTag, { value: 'StyleSheetList', configurable: true });
    const sheetsIn = (root) =>
      Array.from(root.querySelectorAll('style, link'))
        .filter((el) => el.namespaceURI === 'http://www.w3.org/1999/xhtml' || el.localName === 'style')
        .map(sheetOf)
        .filter((s) => s);
    const sheetLists = new WeakMap();
    const sheetListOf = (root) => {
      let l = sheetLists.get(root);
      if (!l) {
        const t = Object.create(StyleSheetList.prototype);
        const get = () => sheetsIn(root);
        Object.defineProperty(t, LS, { value: { get } });
        l = indexed(t, get);
        sheetLists.set(root, l);
      }
      return l;
    };
    def(Document.prototype, 'styleSheets', function () {
      return sheetListOf(this);
    });
    if (g.ShadowRoot)
      def(ShadowRoot.prototype, 'styleSheets', function () {
        return sheetListOf(this);
      });
    def(HTMLStyleElement.prototype, 'sheet', function () {
      return sheetOf(this);
    });
    def(HTMLLinkElement.prototype, 'sheet', function () {
      return sheetOf(this);
    });
    if (g.SVGStyleElement)
      def(SVGStyleElement.prototype, 'sheet', function () {
        return sheetOf(this);
      });

    // adoptedStyleSheets: the constructed sheets of a document or shadow
    // root, which come after its other sheets.
    const adopted = new WeakMap();
    // The documents and shadow roots whose adopted sheets changed are
    // given the text of their rules.
    const adoptingRoots = new Set();
    const adoptedSheets = (root) => {
      const out = [];
      for (const sh of adopted.get(adopted.get(root)) || []) {
        if (!sh) continue;
        const s = ss(sh);
        if (s.disabled) continue;
        let t = sheetText(sh);
        if (s.media.length) t = '@media ' + s.media.mediaText + ' {\n' + t + '\n}';
        out.push({ text: t, base: s.baseURL || '' });
      }
      return out;
    };
    const adoptedChanged = (root) => {
      for (const r of root ? [root] : adoptingRoots) N.cssAdopted(r[H], adoptedSheets(r));
    };
    const checkAdoptable = (v) => {
      if (!isA(v, CSSStyleSheet)) throw new TypeError('adoptedStyleSheets takes style sheets');
      if (!ss(v).constructed) throw new DOMException('only constructed style sheets can be adopted', 'NotAllowedError');
    };
    const adoptedOf = (root) => {
      let a = adopted.get(root);
      if (!a) {
        const arr = [];
        const check = checkAdoptable;
        a = new Proxy(arr, {
          set(o, k, v) {
            if (isIndex(k)) check(v);
            o[k] = v;
            adoptedChanged(root);
            return true;
          },
          deleteProperty(o, k) {
            delete o[k];
            adoptedChanged(root);
            return true;
          },
        });
        adopted.set(root, a);
        adopted.set(a, arr);
        adoptingRoots.add(root);
      }
      return a;
    };
    const setAdopted = (root, v) => {
      if (v === null || typeof v !== 'object' || typeof v[Symbol.iterator] !== 'function') throw new TypeError('adoptedStyleSheets takes an array');
      const items = Array.from(v);
      for (const x of items) checkAdoptable(x);
      const a = adoptedOf(root);
      const arr = adopted.get(a);
      arr.length = 0;
      arr.push(...items);
      adoptedChanged(root);
    };
    Object.defineProperty(Document.prototype, 'adoptedStyleSheets', {
      get() {
        return adoptedOf(this);
      },
      set(v) {
        setAdopted(this, v);
      },
      configurable: true,
      enumerable: true,
    });
    if (g.ShadowRoot)
      Object.defineProperty(ShadowRoot.prototype, 'adoptedStyleSheets', {
        get() {
          return adoptedOf(this);
        },
        set(v) {
          setAdopted(this, v);
        },
        configurable: true,
        enumerable: true,
      });
    Object.assign(g, classes, { StyleSheet, CSSStyleSheet, StyleSheetList });
  }

  // ---- SVG elements ----
  // What the SVG DOM gives of some SVG elements: their lengths as animated
  // lengths, and the characters of text.
  {
    const lengthOf = (el, name) => {
      const value = () => {
        const v = parseFloat(el.getAttribute(name));
        return isNaN(v) ? 0 : v;
      };
      const len = {
        get value() {
          return value();
        },
        set value(v) {
          el.setAttribute(name, String(v));
        },
        get valueInSpecifiedUnits() {
          return value();
        },
        get valueAsString() {
          return el.getAttribute(name) || '0';
        },
        unitType: 1,
      };
      return { baseVal: len, animVal: len };
    };
    const lengths = { rect: ['x', 'y', 'width', 'height', 'rx', 'ry'], svg: ['x', 'y', 'width', 'height'], image: ['x', 'y', 'width', 'height'], use: ['x', 'y', 'width', 'height'], foreignObject: ['x', 'y', 'width', 'height'], circle: ['cx', 'cy', 'r'], ellipse: ['cx', 'cy', 'rx', 'ry'], line: ['x1', 'y1', 'x2', 'y2'] };
    for (const k of ['x', 'y', 'width', 'height', 'rx', 'ry', 'cx', 'cy', 'r', 'x1', 'y1', 'x2', 'y2']) {
      Object.defineProperty(SVGElement.prototype, k, {
        get() {
          const ks = lengths[this.localName];
          return ks && ks.indexOf(k) >= 0 ? lengthOf(this, k) : undefined;
        },
        configurable: true,
      });
    }
    const texts = ['text', 'tspan', 'textPath'];
    hidden(SVGElement.prototype, 'getNumberOfChars', function () {
      if (texts.indexOf(this.localName) < 0) throw new TypeError('not a text content element');
      return this.textContent.length;
    });
    hidden(SVGElement.prototype, 'getComputedTextLength', function () {
      return this.getBBox().width;
    });
    def(SVGElement.prototype, 'ownerSVGElement', function () {
      for (let n = this.parentNode; n && n.nodeType === 1; n = n.parentNode) if (n.localName === 'svg' && n.namespaceURI === 'http://www.w3.org/2000/svg') return n;
      return null;
    });
  }
})(globalThis);
