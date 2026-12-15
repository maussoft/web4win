// Intl, which goja does not have: the formats of en-US for every locale,
// and the toLocaleString methods that use them. It runs after the prelude,
// with the functions of Go in __intl.
(function (g) {
  'use strict';
  const N = g.__intl;
  delete g.__intl;
  const hidden = (o, name, value) => Object.defineProperty(o, name, { value, configurable: true, writable: true, enumerable: false });

  // ---- locales ----

  const tagRe = /^[a-z]{2,3}(-[a-z]{4})?(-([a-z]{2}|[0-9]{3}))?(-([a-z0-9]{5,8}|[0-9][a-z0-9]{3}))*(-[a-wy-z0-9](-[a-z0-9]{2,8})+)*(-x(-[a-z0-9]{1,8})+)?$/i;
  const canonicalTag = (t) => {
    if (typeof t !== 'string' && (typeof t !== 'object' || t === null)) throw new TypeError('a locale is a string');
    t = String(t instanceof Locale ? t.toString() : t);
    if (!tagRe.test(t)) throw new RangeError('Incorrect locale information provided');
    return t
      .split('-')
      .map((p, i) => (i === 0 ? p.toLowerCase() : p.length === 4 && /^[a-z]/i.test(p) && i === 1 ? p[0].toUpperCase() + p.slice(1).toLowerCase() : p.length === 2 && i <= 2 ? p.toUpperCase() : p.toLowerCase()))
      .join('-');
  };
  const canonicalLocales = (locales) => {
    if (locales === undefined) return [];
    const list = typeof locales === 'string' || locales instanceof Locale ? [locales] : Array.from(Object(locales));
    const out = [];
    for (const l of list) {
      const c = canonicalTag(l);
      if (!out.includes(c)) out.push(c);
    }
    return out;
  };
  // Only English is formatted; the locale is en-US, or the English one
  // asked for.
  const resolveLocale = (locales) => {
    const first = canonicalLocales(locales).find((l) => /^en(-|$)/.test(l));
    return first ? first.replace(/-u-.*$/, '') : 'en-US';
  };
  const supportedLocalesOf = (locales) => canonicalLocales(locales).filter((l) => /^en(-|$)/.test(l));
  const options = (o) => (o === undefined ? Object.create(null) : Object(o));
  const pick = (o, name, values, fallback) => {
    let v = o[name];
    if (v === undefined) return fallback;
    v = typeof values === 'boolean' ? Boolean(v) : String(v);
    if (Array.isArray(values) && !values.includes(v)) throw new RangeError('Value ' + v + ' out of range for Intl options property ' + name);
    return v;
  };
  const pickNumber = (o, name, min, max, fallback) => {
    let v = o[name];
    if (v === undefined) return fallback;
    v = Number(v);
    if (isNaN(v) || v < min || v > max) throw new RangeError(name + ' value is out of range.');
    return Math.floor(v);
  };

  class Locale {
    constructor(tag, opts) {
      if (new.target === undefined) throw new TypeError("Constructor Intl.Locale requires 'new'");
      let t = canonicalTag(tag);
      opts = options(opts);
      const parts = t.split('-');
      let language = parts[0];
      let script = parts.find((p, i) => i > 0 && p.length === 4 && /^[A-Z][a-z]{3}$/.test(p));
      let region = parts.find((p, i) => i > 0 && i <= 2 && /^([A-Z]{2}|[0-9]{3})$/.test(p));
      if (opts.language !== undefined) language = String(opts.language).toLowerCase();
      if (opts.script !== undefined) script = String(opts.script);
      if (opts.region !== undefined) region = String(opts.region).toUpperCase();
      hidden(this, '_base', [language, script, region].filter(Boolean).join('-'));
      hidden(this, '_language', language);
      hidden(this, '_script', script);
      hidden(this, '_region', region);
      hidden(this, '_ext', { calendar: opts.calendar, collation: opts.collation, hourCycle: opts.hourCycle, caseFirst: opts.caseFirst, numeric: opts.numeric, numberingSystem: opts.numberingSystem });
    }
    get baseName() {
      return this._base;
    }
    get language() {
      return this._language;
    }
    get script() {
      return this._script;
    }
    get region() {
      return this._region;
    }
    get calendar() {
      return this._ext.calendar;
    }
    get collation() {
      return this._ext.collation;
    }
    get hourCycle() {
      return this._ext.hourCycle;
    }
    get caseFirst() {
      return this._ext.caseFirst;
    }
    get numeric() {
      return !!this._ext.numeric;
    }
    get numberingSystem() {
      return this._ext.numberingSystem;
    }
    maximize() {
      if (this._language === 'en' && !this._region) return new Locale('en-Latn-US');
      return new Locale(this._base);
    }
    minimize() {
      return new Locale(this._language);
    }
    getWeekInfo() {
      return { firstDay: 7, weekend: [6, 7], minimalDays: 1 };
    }
    toString() {
      return this._base;
    }
  }
  Object.defineProperty(Locale.prototype, Symbol.toStringTag, { value: 'Intl.Locale', configurable: true });

  // ---- numbers ----

  // decimal gives the digits of a number and where its point is: the
  // value is 0.digits * 10^exp, from the shortest form that reads back as
  // the number, as ICU rounds.
  const decimal = (x) => {
    if (typeof x === 'bigint') {
      const s = String(x < 0n ? -x : x).replace(/^0+/, '');
      return { digits: s.replace(/0+$/, ''), exp: s.length };
    }
    const s = Math.abs(x).toString();
    let [m, e] = s.split('e');
    let exp = e ? parseInt(e, 10) : 0;
    const dot = m.indexOf('.');
    let digits = m.replace('.', '');
    exp += dot < 0 ? m.length : dot;
    const lead = digits.match(/^0*/)[0].length;
    digits = digits.slice(lead).replace(/0+$/, '');
    exp -= lead;
    if (digits === '') exp = 0;
    return { digits, exp };
  };
  // round keeps count digits of d, rounding half away from zero.
  const roundDigits = (d, count) => {
    if (count >= d.digits.length) return d;
    if (count < 0) return { digits: '', exp: 0 };
    const up = d.digits.charCodeAt(count) >= 53;
    let kept = d.digits.slice(0, count);
    let exp = d.exp;
    if (up) {
      const a = kept.split('');
      let i = a.length - 1;
      while (i >= 0 && a[i] === '9') a[i--] = '0';
      if (i < 0) {
        a.unshift('1');
        exp++;
      } else a[i] = String(+a[i] + 1);
      kept = a.join('');
    }
    kept = kept.replace(/0+$/, '');
    return { digits: kept, exp: kept === '' ? 0 : exp };
  };
  // fixed turns digits into an integer and a fraction part, with at
  // least minFrac and minSig digits.
  const fixedParts = (d, minInt, minFrac, minSig) => {
    let int, frac;
    if (d.digits === '') {
      int = '0';
      frac = '';
    } else if (d.exp <= 0) {
      int = '0';
      frac = '0'.repeat(-d.exp) + d.digits;
    } else {
      int = d.digits.slice(0, d.exp).padEnd(d.exp, '0');
      frac = d.digits.slice(d.exp);
    }
    if (minSig) {
      const sig = d.digits === '' ? 1 : int === '0' ? frac.replace(/^0+/, '').length : int.length + frac.length;
      if (sig < minSig) frac = frac.padEnd(frac.length + minSig - sig, '0');
      if (d.digits === '' && minSig > 1) frac = '0'.repeat(minSig - 1);
    }
    frac = frac.padEnd(minFrac, '0');
    int = int.padStart(minInt, '0');
    return { int, frac };
  };
  const group = (int, mode) => {
    if (mode === false || int.length < 4 || (mode === 'min2' && int.length < 5)) return [int];
    const out = [];
    let i = int.length % 3 || 3;
    out.push(int.slice(0, i));
    for (; i < int.length; i += 3) out.push(int.slice(i, i + 3));
    return out;
  };

  const currencyDigits = { JPY: 0, KRW: 0, VND: 0, CLP: 0, ISK: 0, HUF: 2, TWD: 2, UGX: 0, PYG: 0, XAF: 0, XOF: 0, BHD: 3, KWD: 3, OMR: 3, JOD: 3, TND: 3, IQD: 0, LYD: 3 };
  const currencySymbols = { USD: '$', EUR: '€', GBP: '£', JPY: '¥', INR: '₹', CNY: 'CN¥', KRW: '₩', CAD: 'CA$', AUD: 'A$', NZD: 'NZ$', HKD: 'HK$', MXN: 'MX$', BRL: 'R$', ILS: '₪', TWD: 'NT$', VND: '₫', XAF: 'FCFA', XOF: 'F CFA', PHP: '₱' };
  const narrowSymbols = { CAD: '$', AUD: '$', NZD: '$', HKD: '$', MXN: '$', TWD: '$', CNY: '¥', BRL: 'R$', SEK: 'kr', NOK: 'kr', DKK: 'kr', CHF: 'CHF', PLN: 'zł', RUB: '₽', TRY: '₺', UAH: '₴', ZAR: 'R', THB: '฿', NGN: '₦', SGD: '$' };
  const currencyNames = { USD: ['US dollar', 'US dollars'], EUR: ['euro', 'euros'], GBP: ['British pound', 'British pounds'], JPY: ['Japanese yen', 'Japanese yen'], INR: ['Indian rupee', 'Indian rupees'], CNY: ['Chinese yuan', 'Chinese yuan'], CAD: ['Canadian dollar', 'Canadian dollars'], AUD: ['Australian dollar', 'Australian dollars'], CHF: ['Swiss franc', 'Swiss francs'], SEK: ['Swedish krona', 'Swedish kronor'], RUB: ['Russian ruble', 'Russian rubles'], BRL: ['Brazilian real', 'Brazilian reals'], MXN: ['Mexican peso', 'Mexican pesos'], KRW: ['South Korean won', 'South Korean won'] };
  // The units: short, long singular and plural, and narrow; a short one
  // that starts with % or ° has no space.
  const units = {
    acre: ['ac', 'acre', 'acres', 'ac'], bit: ['bit', 'bit', 'bits', 'bit'], byte: ['byte', 'byte', 'bytes', 'B'], celsius: ['°C', 'degree Celsius', 'degrees Celsius', '°C'],
    centimeter: ['cm', 'centimeter', 'centimeters', 'cm'], day: ['day', 'day', 'days', 'd'], degree: ['deg', 'degree', 'degrees', '°'], fahrenheit: ['°F', 'degree Fahrenheit', 'degrees Fahrenheit', '°'],
    'fluid-ounce': ['fl oz', 'fluid ounce', 'fluid ounces', 'fl oz'], foot: ['ft', 'foot', 'feet', '′'], gallon: ['gal', 'gallon', 'gallons', 'gal'], gigabit: ['Gb', 'gigabit', 'gigabits', 'Gb'],
    gigabyte: ['GB', 'gigabyte', 'gigabytes', 'GB'], gram: ['g', 'gram', 'grams', 'g'], hectare: ['ha', 'hectare', 'hectares', 'ha'], hour: ['hr', 'hour', 'hours', 'h'], inch: ['in', 'inch', 'inches', '″'],
    kilobit: ['kb', 'kilobit', 'kilobits', 'kb'], kilobyte: ['kB', 'kilobyte', 'kilobytes', 'kB'], kilogram: ['kg', 'kilogram', 'kilograms', 'kg'], kilometer: ['km', 'kilometer', 'kilometers', 'km'],
    liter: ['L', 'liter', 'liters', 'L'], megabit: ['Mb', 'megabit', 'megabits', 'Mb'], megabyte: ['MB', 'megabyte', 'megabytes', 'MB'], meter: ['m', 'meter', 'meters', 'm'],
    microsecond: ['μs', 'microsecond', 'microseconds', 'μs'], mile: ['mi', 'mile', 'miles', 'mi'], 'mile-scandinavian': ['smi', 'mile-scandinavian', 'miles-scandinavian', 'smi'], milliliter: ['mL', 'milliliter', 'milliliters', 'mL'],
    millimeter: ['mm', 'millimeter', 'millimeters', 'mm'], millisecond: ['ms', 'millisecond', 'milliseconds', 'ms'], minute: ['min', 'minute', 'minutes', 'm'], month: ['mth', 'month', 'months', 'm'],
    nanosecond: ['ns', 'nanosecond', 'nanoseconds', 'ns'], ounce: ['oz', 'ounce', 'ounces', 'oz'], percent: ['%', 'percent', 'percent', '%'], petabyte: ['PB', 'petabyte', 'petabytes', 'PB'],
    pound: ['lb', 'pound', 'pounds', 'lb'], second: ['sec', 'second', 'seconds', 's'], stone: ['st', 'stone', 'stones', 'st'], terabit: ['Tb', 'terabit', 'terabits', 'Tb'], terabyte: ['TB', 'terabyte', 'terabytes', 'TB'],
    week: ['wk', 'week', 'weeks', 'w'], yard: ['yd', 'yard', 'yards', 'yd'], year: ['yr', 'year', 'years', 'y'],
  };
  const unitOf = (u) => {
    if (units[u]) return units[u];
    const i = u.indexOf('-per-');
    if (i > 0 && units[u.slice(0, i)] && units[u.slice(i + 5)]) {
      const a = units[u.slice(0, i)], b = units[u.slice(i + 5)];
      if (u === 'kilometer-per-hour') return ['km/h', 'kilometer per hour', 'kilometers per hour', 'km/h'];
      if (u === 'mile-per-hour') return ['mph', 'mile per hour', 'miles per hour', 'mph'];
      return [a[0] + '/' + b[0], a[1] + ' per ' + b[1], a[2] + ' per ' + b[1], a[3] + '/' + b[3]];
    }
    return null;
  };
  const compactShort = ['', 'K', 'M', 'B', 'T'];
  const compactLong = ['', ' thousand', ' million', ' billion', ' trillion'];

  class NumberFormat {
    constructor(locales, opts) {
      const locale = resolveLocale(locales);
      opts = options(opts);
      const o = { locale, numberingSystem: 'latn' };
      o.style = pick(opts, 'style', ['decimal', 'percent', 'currency', 'unit'], 'decimal');
      let cur = opts.currency;
      if (cur !== undefined) {
        cur = String(cur);
        if (!/^[a-z]{3}$/i.test(cur)) throw new RangeError('Invalid currency code : ' + cur);
        cur = cur.toUpperCase();
      }
      if (o.style === 'currency') {
        if (cur === undefined) throw new TypeError('Currency code is required with currency style.');
        o.currency = cur;
        o.currencyDisplay = pick(opts, 'currencyDisplay', ['code', 'symbol', 'narrowSymbol', 'name'], 'symbol');
        o.currencySign = pick(opts, 'currencySign', ['standard', 'accounting'], 'standard');
      }
      let unit = opts.unit;
      if (o.style === 'unit') {
        if (unit === undefined) throw new TypeError('Unit is required with unit style.');
        unit = String(unit);
        if (!unitOf(unit)) throw new RangeError('Invalid unit argument for Intl.NumberFormat() \'' + unit + "'");
        o.unit = unit;
        o.unitDisplay = pick(opts, 'unitDisplay', ['short', 'narrow', 'long'], 'short');
      }
      o.notation = pick(opts, 'notation', ['standard', 'scientific', 'engineering', 'compact'], 'standard');
      const cd = o.style === 'currency' ? (currencyDigits[o.currency] !== undefined ? currencyDigits[o.currency] : 2) : 0;
      const defMin = o.notation === 'compact' ? 0 : cd;
      const defMax = o.notation === 'compact' ? 0 : o.style === 'currency' ? cd : o.style === 'percent' ? 0 : 3;
      o.minimumIntegerDigits = pickNumber(opts, 'minimumIntegerDigits', 1, 21, 1);
      const minSig = opts.minimumSignificantDigits, maxSig = opts.maximumSignificantDigits;
      const minFD = opts.minimumFractionDigits, maxFD = opts.maximumFractionDigits;
      hidden(this, '_auto', false);
      if (minSig !== undefined || maxSig !== undefined) {
        o.minimumSignificantDigits = pickNumber(opts, 'minimumSignificantDigits', 1, 21, 1);
        o.maximumSignificantDigits = pickNumber(opts, 'maximumSignificantDigits', o.minimumSignificantDigits, 21, 21);
      } else if (minFD !== undefined || maxFD !== undefined || o.notation !== 'compact') {
        let min = pickNumber(opts, 'minimumFractionDigits', 0, 100, undefined);
        let max = pickNumber(opts, 'maximumFractionDigits', 0, 100, undefined);
        if (min === undefined) min = Math.min(defMin, max === undefined ? defMin : max);
        if (max === undefined) max = Math.max(defMax, min);
        else if (min > max) throw new RangeError('maximumFractionDigits value is out of range.');
        o.minimumFractionDigits = min;
        o.maximumFractionDigits = max;
      } else {
        // compact rounds to two significant digits below 100
        o.minimumFractionDigits = 0;
        o.maximumFractionDigits = 0;
        this._auto = true;
      }
      if (o.notation === 'compact') o.compactDisplay = pick(opts, 'compactDisplay', ['short', 'long'], 'short');
      let grouping = opts.useGrouping;
      if (grouping === undefined) grouping = o.notation === 'compact' ? 'min2' : 'auto';
      else if (grouping === true || grouping === 'true') grouping = 'always';
      else if (grouping === false || grouping === 'false' || grouping === null || grouping === '') grouping = false;
      else if (!['always', 'auto', 'min2'].includes(String(grouping))) throw new RangeError('Value ' + grouping + ' out of range for Intl.NumberFormat options property useGrouping');
      o.useGrouping = grouping;
      o.signDisplay = pick(opts, 'signDisplay', ['auto', 'never', 'always', 'exceptZero', 'negative'], 'auto');
      o.roundingMode = 'halfExpand';
      o.roundingIncrement = 1;
      o.roundingPriority = 'auto';
      o.trailingZeroDisplay = pick(opts, 'trailingZeroDisplay', ['auto', 'stripIfInteger'], 'auto');
      hidden(this, '_o', o);
    }
    get format() {
      const f = (x) => this.formatToParts(x).map((p) => p.value).join('');
      Object.defineProperty(this, 'format', { value: f, configurable: true });
      return f;
    }
    formatToParts(x) {
      const o = this._o;
      if (typeof x === 'string') x = /^\s*-?\d+\s*$/.test(x) && Math.abs(+x) > Number.MAX_SAFE_INTEGER ? BigInt(x) : Number(x);
      else if (typeof x !== 'bigint') x = Number(x);
      const parts = [];
      const neg = typeof x === 'bigint' ? x < 0n : x < 0 || Object.is(x, -0);
      let body = [];
      let zero = false;
      if (typeof x === 'number' && isNaN(x)) body.push({ type: 'nan', value: 'NaN' });
      else if (typeof x === 'number' && !isFinite(x)) body.push({ type: 'infinity', value: '∞' });
      else {
        let d = decimal(x);
        if (o.style === 'percent') d = d.digits === '' ? d : { digits: d.digits, exp: d.exp + 2 };
        let exponent = null, compact = 0;
        if (o.notation === 'scientific' || o.notation === 'engineering') {
          let e = d.digits === '' ? 0 : d.exp - 1;
          if (o.notation === 'engineering') e = Math.floor(e / 3) * 3;
          d = { digits: d.digits, exp: d.exp - e };
          d = this._round(d);
          if (d.digits !== '' && o.notation === 'scientific' && d.exp > 1) {
            e += d.exp - 1;
            d = { digits: d.digits, exp: 1 };
          }
          exponent = e;
        } else if (o.notation === 'compact') {
          const scaled = (dd) => {
            const k = dd.digits === '' ? 0 : Math.min(4, Math.max(0, Math.floor((dd.exp - 1) / 3)));
            return [k, { digits: dd.digits, exp: dd.exp - 3 * k }];
          };
          let [k, s] = scaled(d);
          s = this._round(s);
          if (s.exp > 3 && k < 4) {
            [k, s] = scaled({ digits: s.digits, exp: s.exp + 3 * k });
            s = this._round(s);
          }
          compact = k;
          d = s;
        } else d = this._round(d);
        zero = d.digits === '';
        const sig = o.minimumSignificantDigits;
        let { int, frac } = fixedParts(d, o.minimumIntegerDigits, o.minimumFractionDigits || 0, sig && !this._auto ? sig : 0);
        if (o.trailingZeroDisplay === 'stripIfInteger' && /^0*$/.test(frac)) frac = '';
        const grouping = o.useGrouping === 'auto' ? 'auto' : o.useGrouping;
        const groups = group(int, grouping);
        groups.forEach((gr, i) => {
          if (i > 0) body.push({ type: 'group', value: ',' });
          body.push({ type: 'integer', value: gr });
        });
        if (frac) {
          body.push({ type: 'decimal', value: '.' });
          body.push({ type: 'fraction', value: frac });
        }
        if (exponent !== null) {
          body.push({ type: 'exponentSeparator', value: 'E' });
          if (exponent < 0) body.push({ type: 'exponentMinusSign', value: '-' });
          body.push({ type: 'exponentInteger', value: String(Math.abs(exponent)) });
        }
        if (compact) {
          if (o.compactDisplay === 'long') body.push({ type: 'literal', value: ' ' }, { type: 'compact', value: compactLong[compact].trim() });
          else body.push({ type: 'compact', value: compactShort[compact] });
        }
      }
      // The sign.
      let sign = '';
      switch (o.signDisplay) {
        case 'auto':
          sign = neg ? '-' : '';
          break;
        case 'always':
          sign = neg ? '-' : '+';
          break;
        case 'exceptZero':
          sign = zero ? '' : neg ? '-' : '+';
          break;
        case 'negative':
          sign = neg && !zero ? '-' : '';
          break;
      }
      if (typeof x === 'number' && isNaN(x) && o.signDisplay !== 'always') sign = '';
      const accounting = o.style === 'currency' && o.currencySign === 'accounting' && sign === '-';
      const signPart = sign === '' ? [] : [{ type: sign === '-' ? 'minusSign' : 'plusSign', value: sign }];
      if (o.style === 'currency') {
        const c = o.currency;
        if (o.currencyDisplay === 'name') {
          const names = currencyNames[c] || [c, c];
          const one = body.length === 1 && body[0].value === '1' && !neg;
          parts.push(...signPart, ...body, { type: 'literal', value: ' ' }, { type: 'currency', value: one ? names[0] : names[1] });
        } else {
          let sym = c;
          if (o.currencyDisplay === 'symbol') sym = currencySymbols[c] || c;
          else if (o.currencyDisplay === 'narrowSymbol') sym = narrowSymbols[c] || currencySymbols[c] || c;
          const cur = [{ type: 'currency', value: sym }];
          if (/^[A-Z]{3}$/.test(sym) || /[A-Za-z]$/.test(sym)) cur.push({ type: 'literal', value: ' ' });
          if (accounting) parts.push({ type: 'literal', value: '(' }, ...cur, ...body, { type: 'literal', value: ')' });
          else parts.push(...signPart, ...cur, ...body);
        }
      } else if (o.style === 'percent') {
        parts.push(...signPart, ...body, { type: 'percentSign', value: '%' });
      } else if (o.style === 'unit') {
        const u = unitOf(o.unit);
        const one = body.length === 1 && body[0].value === '1';
        if (o.unitDisplay === 'long') parts.push(...signPart, ...body, { type: 'literal', value: ' ' }, { type: 'unit', value: one ? u[1] : u[2] });
        else if (o.unitDisplay === 'narrow') parts.push(...signPart, ...body, { type: 'unit', value: u[3] });
        else if (/^[%°]/.test(u[0])) parts.push(...signPart, ...body, { type: 'unit', value: u[0] });
        else parts.push(...signPart, ...body, { type: 'literal', value: ' ' }, { type: 'unit', value: u[0] });
      } else parts.push(...signPart, ...body);
      return parts;
    }
    _round(d) {
      const o = this._o;
      if (this._auto) {
        // Two significant digits below 100, else none in the fraction.
        if (d.exp >= 2) return roundDigits(d, d.exp);
        return roundDigits(d, 2);
      }
      if (o.maximumSignificantDigits !== undefined) return roundDigits(d, o.maximumSignificantDigits);
      return roundDigits(d, d.exp + o.maximumFractionDigits);
    }
    formatRange(a, b) {
      if (a === undefined || b === undefined) throw new TypeError('start and end are needed');
      const x = this.format(a), y = this.format(b);
      return x === y ? '~' + x : x + '–' + y;
    }
    formatRangeToParts(a, b) {
      return [...this.formatToParts(a).map((p) => Object.assign(p, { source: 'startRange' })), { type: 'literal', value: '–', source: 'shared' }, ...this.formatToParts(b).map((p) => Object.assign(p, { source: 'endRange' }))];
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  NumberFormat.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(NumberFormat.prototype, Symbol.toStringTag, { value: 'Intl.NumberFormat', configurable: true });

  // ---- plurals ----

  class PluralRules {
    constructor(locales, opts) {
      if (new.target === undefined) throw new TypeError("Constructor Intl.PluralRules requires 'new'");
      opts = options(opts);
      const type = pick(opts, 'type', ['cardinal', 'ordinal'], 'cardinal');
      const nf = new NumberFormat(locales, opts);
      hidden(this, '_type', type);
      hidden(this, '_nf', nf);
    }
    select(n) {
      n = Number(n);
      if (!isFinite(n)) return 'other';
      const s = this._nf.format(Math.abs(n)).replace(/,/g, '');
      if (this._type === 'ordinal') {
        if (s.includes('.')) return 'other';
        const i = parseInt(s, 10), t = i % 100, u = i % 10;
        if (u === 1 && t !== 11) return 'one';
        if (u === 2 && t !== 12) return 'two';
        if (u === 3 && t !== 13) return 'few';
        return 'other';
      }
      return s === '1' ? 'one' : 'other';
    }
    selectRange(a, b) {
      return this.select(b);
    }
    resolvedOptions() {
      const o = this._nf.resolvedOptions();
      return {
        locale: o.locale,
        type: this._type,
        minimumIntegerDigits: o.minimumIntegerDigits,
        minimumFractionDigits: o.minimumFractionDigits,
        maximumFractionDigits: o.maximumFractionDigits,
        pluralCategories: this._type === 'ordinal' ? ['few', 'one', 'two', 'other'] : ['one', 'other'],
        roundingIncrement: 1,
        roundingMode: 'halfExpand',
        roundingPriority: 'auto',
        trailingZeroDisplay: 'auto',
      };
    }
  }
  PluralRules.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(PluralRules.prototype, Symbol.toStringTag, { value: 'Intl.PluralRules', configurable: true });

  // ---- dates ----

  const monthNames = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
  const dayNames = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
  const usZones = ['EST', 'EDT', 'CST', 'CDT', 'MST', 'MDT', 'PST', 'PDT', 'AKST', 'AKDT', 'HST'];
  const zoneNames = { EST: 'Eastern Standard Time', EDT: 'Eastern Daylight Time', CST: 'Central Standard Time', CDT: 'Central Daylight Time', MST: 'Mountain Standard Time', MDT: 'Mountain Daylight Time', PST: 'Pacific Standard Time', PDT: 'Pacific Daylight Time', AKST: 'Alaska Standard Time', AKDT: 'Alaska Daylight Time', HST: 'Hawaii-Aleutian Standard Time' };
  const pad2 = (n) => String(n).padStart(2, '0');
  const offsetName = (min, long) => {
    if (min === 0) return 'GMT';
    const s = min < 0 ? '-' : '+';
    min = Math.abs(min);
    const h = Math.floor(min / 60), m = min % 60;
    if (long) return 'GMT' + s + pad2(h) + ':' + pad2(m);
    return 'GMT' + s + h + (m ? ':' + pad2(m) : '');
  };
  let localZone;
  const canonicalZone = (z) => {
    const u = z.toUpperCase();
    if (u === 'UTC' || u === 'ETC/UTC' || u === 'GMT' || u === 'ETC/GMT' || u === 'Z' || u === 'ETC/UCT' || u === 'UCT') return 'UTC';
    const name = N.zoneName(z);
    if (!name) throw new RangeError('Invalid time zone specified: ' + z);
    return name;
  };
  const dateFields = ['weekday', 'era', 'year', 'month', 'day', 'dayPeriod', 'hour', 'minute', 'second', 'fractionalSecondDigits', 'timeZoneName'];

  class DateTimeFormat {
    constructor(locales, opts, defaults) {
      const locale = resolveLocale(locales);
      opts = options(opts);
      const o = { locale, calendar: 'gregory', numberingSystem: 'latn' };
      let tz = opts.timeZone;
      if (tz === undefined) {
        if (localZone === undefined) localZone = N.localZone();
        tz = localZone;
        hidden(this, '_local', true);
      } else {
        tz = canonicalZone(String(tz));
        hidden(this, '_local', false);
      }
      o.timeZone = tz;
      const hc = pick(opts, 'hourCycle', ['h11', 'h12', 'h23', 'h24'], undefined);
      const h12 = opts.hour12 === undefined ? undefined : !!opts.hour12;
      const f = {};
      f.weekday = pick(opts, 'weekday', ['narrow', 'short', 'long'], undefined);
      f.era = pick(opts, 'era', ['narrow', 'short', 'long'], undefined);
      f.year = pick(opts, 'year', ['2-digit', 'numeric'], undefined);
      f.month = pick(opts, 'month', ['2-digit', 'numeric', 'narrow', 'short', 'long'], undefined);
      f.day = pick(opts, 'day', ['2-digit', 'numeric'], undefined);
      f.dayPeriod = pick(opts, 'dayPeriod', ['narrow', 'short', 'long'], undefined);
      f.hour = pick(opts, 'hour', ['2-digit', 'numeric'], undefined);
      f.minute = pick(opts, 'minute', ['2-digit', 'numeric'], undefined);
      f.second = pick(opts, 'second', ['2-digit', 'numeric'], undefined);
      f.fractionalSecondDigits = pickNumber(opts, 'fractionalSecondDigits', 1, 3, undefined);
      f.timeZoneName = pick(opts, 'timeZoneName', ['short', 'long', 'shortOffset', 'longOffset', 'shortGeneric', 'longGeneric'], undefined);
      const dateStyle = pick(opts, 'dateStyle', ['full', 'long', 'medium', 'short'], undefined);
      const timeStyle = pick(opts, 'timeStyle', ['full', 'long', 'medium', 'short'], undefined);
      const any = dateFields.some((k) => f[k] !== undefined);
      if ((dateStyle || timeStyle) && any) throw new TypeError("Can't set option " + dateFields.find((k) => f[k] !== undefined) + ' when ' + (dateStyle ? 'dateStyle' : 'timeStyle') + ' is used');
      if (dateStyle) {
        o.dateStyle = dateStyle;
        Object.assign(f, { full: { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric' }, long: { year: 'numeric', month: 'long', day: 'numeric' }, medium: { year: 'numeric', month: 'short', day: 'numeric' }, short: { year: '2-digit', month: 'numeric', day: 'numeric' } }[dateStyle]);
      }
      if (timeStyle) {
        o.timeStyle = timeStyle;
        Object.assign(f, { hour: 'numeric', minute: '2-digit' }, timeStyle === 'short' ? {} : { second: '2-digit' }, timeStyle === 'full' ? { timeZoneName: 'long' } : timeStyle === 'long' ? { timeZoneName: 'short' } : {});
      }
      if (!dateStyle && !timeStyle) {
        // ToDateTimeOptions: what is required and what is added when it
        // is missing, by the method that formats.
        const required = defaults === undefined || defaults === 'all' ? 'any' : defaults;
        const add = defaults === undefined ? 'date' : defaults;
        const hasDate = ['weekday', 'year', 'month', 'day'].some((k) => f[k] !== undefined);
        const hasTime = ['dayPeriod', 'hour', 'minute', 'second', 'fractionalSecondDigits'].some((k) => f[k] !== undefined);
        const need = !((required !== 'time' && hasDate) || (required !== 'date' && hasTime));
        if (need && (add === 'date' || add === 'all')) Object.assign(f, { year: 'numeric', month: 'numeric', day: 'numeric' });
        if (need && (add === 'time' || add === 'all')) Object.assign(f, { hour: 'numeric', minute: '2-digit', second: '2-digit' });
      }
      // The minute and second are two digits next to an hour.
      if (f.hour && f.minute) f.minute = '2-digit';
      if ((f.minute || f.hour) && f.second) f.second = '2-digit';
      if (f.hour) {
        let cycle = hc || 'h12';
        if (h12 !== undefined) cycle = h12 ? 'h12' : 'h23';
        o.hourCycle = cycle;
        o.hour12 = cycle === 'h11' || cycle === 'h12';
        if (!o.hour12 && f.hour === 'numeric' && (f.minute || f.second)) f.hour = '2-digit';
      }
      for (const k of dateFields) if (f[k] !== undefined) o[k] = f[k];
      hidden(this, '_o', o);
      hidden(this, '_f', f);
    }
    get format() {
      const fn = (d) => this.formatToParts(d).map((p) => p.value).join('');
      Object.defineProperty(this, 'format', { value: fn, configurable: true });
      return fn;
    }
    // _fields gives the fields of a time in the time zone.
    _fields(t) {
      if (this._local) {
        const d = new Date(t);
        return { y: d.getFullYear(), mo: d.getMonth(), d: d.getDate(), wd: d.getDay(), h: d.getHours(), mi: d.getMinutes(), s: d.getSeconds(), ms: d.getMilliseconds(), off: -d.getTimezoneOffset(), abbr: '' };
      }
      let off = 0, abbr = 'UTC';
      if (this._o.timeZone !== 'UTC') {
        const z = N.zoneOffset(this._o.timeZone, t);
        off = z[0];
        abbr = z[1];
      }
      const d = new Date(t + off * 60000);
      return { y: d.getUTCFullYear(), mo: d.getUTCMonth(), d: d.getUTCDate(), wd: d.getUTCDay(), h: d.getUTCHours(), mi: d.getUTCMinutes(), s: d.getUTCSeconds(), ms: d.getUTCMilliseconds(), off, abbr };
    }
    formatToParts(date) {
      const t = date === undefined ? Date.now() : typeof date === 'number' ? date : +new Date(date instanceof Date ? date.getTime() : date);
      if (!isFinite(t)) throw new RangeError('Invalid time value');
      const f = this._f, o = this._o, v = this._fields(t);
      const P = (type, value) => ({ type, value: String(value) });
      const L = (value) => ({ type: 'literal', value });
      const date_ = [];
      const year = f.year === '2-digit' ? pad2(Math.abs(v.y) % 100) : v.y <= 0 && f.era === undefined ? String(1 - v.y) : String(v.y);
      const textMonth = f.month === 'long' || f.month === 'short' || f.month === 'narrow';
      const wd = f.weekday && P('weekday', f.weekday === 'long' ? dayNames[v.wd] : f.weekday === 'short' ? dayNames[v.wd].slice(0, 3) : dayNames[v.wd][0]);
      if (textMonth) {
        const m = P('month', f.month === 'long' ? monthNames[v.mo] : f.month === 'short' ? monthNames[v.mo].slice(0, 3) : monthNames[v.mo][0]);
        const md = [m];
        if (f.day) md.push(L(' '), P('day', f.day === '2-digit' ? pad2(v.d) : v.d));
        if (wd) date_.push(wd, L(', '));
        date_.push(...md);
        if (f.year) date_.push(L(f.day ? ', ' : ' '), P('year', year));
      } else {
        const nums = [];
        if (f.month) nums.push(P('month', f.month === '2-digit' ? pad2(v.mo + 1) : v.mo + 1));
        if (f.day) nums.push(P('day', f.day === '2-digit' ? pad2(v.d) : v.d));
        if (f.year) nums.push(P('year', year));
        if (wd) {
          date_.push(wd);
          if (nums.length) date_.push(L(', '));
        }
        nums.forEach((p, i) => {
          if (i) date_.push(L('/'));
          date_.push(p);
        });
      }
      if (f.era) date_.push(L(' '), P('era', v.y > 0 ? (f.era === 'long' ? 'Anno Domini' : f.era === 'narrow' ? 'A' : 'AD') : f.era === 'long' ? 'Before Christ' : f.era === 'narrow' ? 'B' : 'BC'));
      const time = [];
      if (f.hour || f.minute || f.second) {
        const cycle = o.hourCycle;
        let h = v.h;
        if (cycle === 'h12') h = h % 12 || 12;
        else if (cycle === 'h11') h = h % 12;
        else if (cycle === 'h24') h = h || 24;
        const bits = [];
        if (f.hour) bits.push(P('hour', f.hour === '2-digit' ? pad2(h) : h));
        if (f.minute) bits.push(P('minute', f.minute === '2-digit' ? pad2(v.mi) : v.mi));
        if (f.second) bits.push(P('second', f.second === '2-digit' ? pad2(v.s) : v.s));
        bits.forEach((p, i) => {
          if (i) time.push(L(':'));
          time.push(p);
        });
        if (f.fractionalSecondDigits) time.push(L('.'), P('fractionalSecond', String(v.ms).padStart(3, '0').slice(0, f.fractionalSecondDigits)));
        if (f.hour && o.hour12) time.push(L(' '), P('dayPeriod', v.h < 12 ? 'AM' : 'PM'));
      } else if (f.fractionalSecondDigits) time.push(P('fractionalSecond', String(v.ms).padStart(3, '0').slice(0, f.fractionalSecondDigits)));
      if (f.timeZoneName) {
        let name;
        const tz = o.timeZone;
        const abbr = this._local ? N.zoneOffset(tz, t)[1] : v.abbr;
        switch (f.timeZoneName) {
          case 'long':
            name = tz === 'UTC' ? 'Coordinated Universal Time' : zoneNames[abbr] || offsetName(v.off, true);
            break;
          case 'shortOffset':
            name = offsetName(v.off, false);
            break;
          case 'longOffset':
            name = offsetName(v.off, true);
            break;
          default:
            name = tz === 'UTC' ? 'UTC' : usZones.includes(abbr) ? abbr : offsetName(v.off, false);
        }
        (time.length ? time : date_).push(L(' '), P('timeZoneName', name));
      }
      if (!date_.length) return time;
      if (!time.length) return date_;
      const at = o.dateStyle === 'full' || o.dateStyle === 'long';
      return [...date_, L(at ? ' at ' : ', '), ...time];
    }
    formatRange(a, b) {
      const x = this.format(a), y = this.format(b);
      return x === y ? x : x + ' – ' + y;
    }
    formatRangeToParts(a, b) {
      return [...this.formatToParts(a).map((p) => Object.assign(p, { source: 'startRange' })), { type: 'literal', value: ' – ', source: 'shared' }, ...this.formatToParts(b).map((p) => Object.assign(p, { source: 'endRange' }))];
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  DateTimeFormat.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(DateTimeFormat.prototype, Symbol.toStringTag, { value: 'Intl.DateTimeFormat', configurable: true });

  // ---- relative times ----

  const relUnits = ['year', 'quarter', 'month', 'week', 'day', 'hour', 'minute', 'second'];
  const relShort = { year: 'yr.', quarter: 'qtr.', month: 'mo.', week: 'wk.', day: 'day', hour: 'hr.', minute: 'min.', second: 'sec.' };
  const relShortPlural = { year: 'yr.', quarter: 'qtrs.', month: 'mo.', week: 'wk.', day: 'days', hour: 'hr.', minute: 'min.', second: 'sec.' };
  const relAuto = {
    year: ['last year', 'this year', 'next year'], quarter: ['last quarter', 'this quarter', 'next quarter'], month: ['last month', 'this month', 'next month'],
    week: ['last week', 'this week', 'next week'], day: ['yesterday', 'today', 'tomorrow'], hour: [null, 'this hour', null], minute: [null, 'this minute', null], second: [null, 'now', null],
  };
  class RelativeTimeFormat {
    constructor(locales, opts) {
      if (new.target === undefined) throw new TypeError("Constructor Intl.RelativeTimeFormat requires 'new'");
      opts = options(opts);
      const o = { locale: resolveLocale(locales), style: pick(opts, 'style', ['long', 'short', 'narrow'], 'long'), numeric: pick(opts, 'numeric', ['always', 'auto'], 'always'), numberingSystem: 'latn' };
      hidden(this, '_o', o);
      hidden(this, '_nf', new NumberFormat(o.locale));
    }
    formatToParts(value, unit) {
      value = Number(value);
      if (!isFinite(value)) throw new RangeError('Invalid value');
      unit = String(unit).replace(/s$/, '');
      if (!relUnits.includes(unit)) throw new RangeError('Invalid unit argument for format() \'' + unit + "'");
      const o = this._o;
      if (o.numeric === 'auto' && (value === 0 || value === 1 || value === -1)) {
        const w = relAuto[unit][Object.is(value, -0) ? 0 : value + 1];
        if (w) return [{ type: 'literal', value: w }];
      }
      const neg = value < 0 || Object.is(value, -0);
      const num = this._nf.formatToParts(Math.abs(value)).map((p) => Object.assign(p, { unit }));
      const one = num.length === 1 && num[0].value === '1';
      const word = o.style === 'long' ? (one ? unit : unit + 's') : one ? relShort[unit] : relShortPlural[unit];
      if (neg) return [...num, { type: 'literal', value: ' ' + word + ' ago' }];
      return [{ type: 'literal', value: 'in ' }, ...num, { type: 'literal', value: ' ' + word }];
    }
    format(value, unit) {
      return this.formatToParts(value, unit).map((p) => p.value).join('');
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  RelativeTimeFormat.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(RelativeTimeFormat.prototype, Symbol.toStringTag, { value: 'Intl.RelativeTimeFormat', configurable: true });

  // ---- lists ----

  class ListFormat {
    constructor(locales, opts) {
      if (new.target === undefined) throw new TypeError("Constructor Intl.ListFormat requires 'new'");
      opts = options(opts);
      hidden(this, '_o', { locale: resolveLocale(locales), type: pick(opts, 'type', ['conjunction', 'disjunction', 'unit'], 'conjunction'), style: pick(opts, 'style', ['long', 'short', 'narrow'], 'long') });
    }
    formatToParts(items) {
      const list = [];
      for (const x of items === undefined ? [] : items) {
        if (typeof x !== 'string') throw new TypeError('Iterable yielded ' + x + ' which is not a string');
        list.push(x);
      }
      const { type, style } = this._o;
      let mid = ', ', two, last;
      if (type === 'conjunction') {
        two = style === 'long' ? ' and ' : style === 'short' ? ' & ' : ', ';
        last = style === 'long' ? ', and ' : style === 'short' ? ', & ' : ', ';
      } else if (type === 'disjunction') {
        two = ' or ';
        last = ', or ';
      } else {
        mid = two = last = style === 'narrow' ? ' ' : ', ';
      }
      const out = [];
      list.forEach((x, i) => {
        if (i > 0) out.push({ type: 'literal', value: list.length === 2 ? two : i === list.length - 1 ? last : mid });
        out.push({ type: 'element', value: x });
      });
      return out;
    }
    format(items) {
      return this.formatToParts(items).map((p) => p.value).join('');
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  ListFormat.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(ListFormat.prototype, Symbol.toStringTag, { value: 'Intl.ListFormat', configurable: true });

  // ---- collation ----

  const fold = (s) => s.normalize('NFD').replace(/[̀-ͯ]/g, '');
  // The primary order: spaces and punctuation, then digits, then letters.
  const weight = (c) => {
    if (/[0-9]/.test(c)) return 1;
    if (/\p{L}/u.test(c)) return 2;
    return 0;
  };
  const comparePrimary = (a, b, numeric) => {
    const x = Array.from(a), y = Array.from(b);
    let i = 0, j = 0;
    while (i < x.length && j < y.length) {
      if (numeric && /[0-9]/.test(x[i]) && /[0-9]/.test(y[j])) {
        let p = i, q = j;
        while (p < x.length && /[0-9]/.test(x[p])) p++;
        while (q < y.length && /[0-9]/.test(y[q])) q++;
        const m = x.slice(i, p).join('').replace(/^0+/, ''), n = y.slice(j, q).join('').replace(/^0+/, '');
        if (m.length !== n.length) return m.length < n.length ? -1 : 1;
        if (m !== n) return m < n ? -1 : 1;
        i = p;
        j = q;
        continue;
      }
      const wa = weight(x[i]), wb = weight(y[j]);
      if (wa !== wb) return wa < wb ? -1 : 1;
      if (x[i] !== y[j]) return x[i] < y[j] ? -1 : 1;
      i++;
      j++;
    }
    return x.length - i === y.length - j ? 0 : x.length - i < y.length - j ? -1 : 1;
  };
  class Collator {
    constructor(locales, opts) {
      opts = options(opts);
      const usage = pick(opts, 'usage', ['sort', 'search'], 'sort');
      const numeric = opts.numeric === undefined ? /-u-.*-kn(-true)?(-|$)/.test(canonicalLocales(locales)[0] || '') : !!opts.numeric;
      hidden(this, '_o', {
        locale: resolveLocale(locales), usage, sensitivity: pick(opts, 'sensitivity', ['base', 'accent', 'case', 'variant'], 'variant'),
        ignorePunctuation: pick(opts, 'ignorePunctuation', true, false), collation: 'default', numeric, caseFirst: pick(opts, 'caseFirst', ['upper', 'lower', 'false'], 'false'),
      });
    }
    get compare() {
      const o = this._o;
      const fn = (a, b) => {
        a = String(a);
        b = String(b);
        if (o.ignorePunctuation) {
          a = a.replace(/[\s\p{P}]/gu, '');
          b = b.replace(/[\s\p{P}]/gu, '');
        }
        let r = comparePrimary(fold(a).toLowerCase(), fold(b).toLowerCase(), o.numeric);
        if (r || o.sensitivity === 'base') return r;
        if (o.sensitivity !== 'case') {
          r = comparePrimary(a.normalize('NFD').toLowerCase(), b.normalize('NFD').toLowerCase(), o.numeric);
          if (r) return r;
          if (o.sensitivity === 'accent') return 0;
        }
        // Lower case first, unless upper is asked for.
        const x = fold(a), y = fold(b);
        for (let i = 0; i < Math.min(x.length, y.length); i++) {
          if (x[i] !== y[i]) {
            const lowerFirst = x[i] === x[i].toLowerCase() ? -1 : 1;
            return o.caseFirst === 'upper' ? -lowerFirst : lowerFirst;
          }
        }
        if (o.sensitivity === 'case') return 0;
        return a === b ? 0 : a < b ? -1 : 1;
      };
      Object.defineProperty(this, 'compare', { value: fn, configurable: true });
      return fn;
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  Collator.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(Collator.prototype, Symbol.toStringTag, { value: 'Intl.Collator', configurable: true });

  // ---- segments ----

  const graphemeRe = /\r\n|\p{RI}\p{RI}|(?:\P{M}|\p{M})(?:[\p{M}‍️\u{1f3fb}-\u{1f3ff}]|‍(?:\p{Extended_Pictographic}|\P{M}))*/gu;
  const wordRe = /[\p{L}\p{N}_'’]+|\s+|[^\p{L}\p{N}_\s]/gu;
  const sentenceRe = /[^.!?]*(?:[.!?]+|$)\s*/g;
  class Segmenter {
    constructor(locales, opts) {
      if (new.target === undefined) throw new TypeError("Constructor Intl.Segmenter requires 'new'");
      opts = options(opts);
      hidden(this, '_o', { locale: resolveLocale(locales), granularity: pick(opts, 'granularity', ['grapheme', 'word', 'sentence'], 'grapheme') });
    }
    segment(input) {
      input = String(input);
      const gran = this._o.granularity;
      const re = gran === 'grapheme' ? graphemeRe : gran === 'word' ? wordRe : sentenceRe;
      const all = () => {
        const out = [];
        re.lastIndex = 0;
        let m;
        while ((m = re.exec(input)) !== null) {
          if (m[0] === '') {
            if (re.lastIndex >= input.length) break;
            re.lastIndex++;
            continue;
          }
          const s = { segment: m[0], index: m.index, input };
          if (gran === 'word') s.isWordLike = /[\p{L}\p{N}]/u.test(m[0]);
          out.push(s);
        }
        return out;
      };
      const segments = {
        containing(i) {
          i = i === undefined ? 0 : Math.trunc(Number(i)) || 0;
          return all().find((s) => s.index <= i && i < s.index + s.segment.length);
        },
        [Symbol.iterator]() {
          return all()[Symbol.iterator]();
        },
      };
      return segments;
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  Segmenter.supportedLocalesOf = supportedLocalesOf;
  Object.defineProperty(Segmenter.prototype, Symbol.toStringTag, { value: 'Intl.Segmenter', configurable: true });

  // ---- display names ----

  const displayNames = {
    language: { en: 'English', 'en-US': 'American English', 'en-GB': 'British English', nl: 'Dutch', de: 'German', fr: 'French', es: 'Spanish', it: 'Italian', pt: 'Portuguese', ja: 'Japanese', zh: 'Chinese', ko: 'Korean', ru: 'Russian', ar: 'Arabic', hi: 'Hindi', pl: 'Polish', sv: 'Swedish', tr: 'Turkish', uk: 'Ukrainian' },
    region: { US: 'United States', GB: 'United Kingdom', NL: 'Netherlands', DE: 'Germany', FR: 'France', ES: 'Spain', IT: 'Italy', JP: 'Japan', CN: 'China', IN: 'India', CA: 'Canada', AU: 'Australia', BR: 'Brazil', MX: 'Mexico', BE: 'Belgium', RU: 'Russia' },
    script: { Latn: 'Latin', Cyrl: 'Cyrillic', Arab: 'Arabic', Hans: 'Simplified Han', Hant: 'Traditional Han', Grek: 'Greek' },
    currency: Object.fromEntries(Object.entries(currencyNames).map(([k, v]) => [k, v[0].replace(/^./, (c) => c.toUpperCase())])),
  };
  class DisplayNames {
    constructor(locales, opts) {
      if (new.target === undefined) throw new TypeError("Constructor Intl.DisplayNames requires 'new'");
      opts = options(opts);
      const type = pick(opts, 'type', ['language', 'region', 'script', 'currency', 'calendar', 'dateTimeField'], undefined);
      if (type === undefined) throw new TypeError('Required option "type" is missing');
      hidden(this, '_o', { locale: resolveLocale(locales), style: pick(opts, 'style', ['narrow', 'short', 'long'], 'long'), type, fallback: pick(opts, 'fallback', ['code', 'none'], 'code') });
    }
    of(code) {
      code = String(code);
      const names = displayNames[this._o.type] || {};
      const v = names[code] || names[code.toUpperCase()];
      if (v) return v;
      return this._o.fallback === 'code' ? code : undefined;
    }
    resolvedOptions() {
      return Object.assign({}, this._o);
    }
  }
  DisplayNames.supportedLocalesOf = supportedLocalesOf;

  const Intl = {
    Collator, DateTimeFormat, DisplayNames, ListFormat, Locale, NumberFormat, PluralRules, RelativeTimeFormat, Segmenter,
    getCanonicalLocales: (l) => canonicalLocales(l),
    supportedValuesOf(key) {
      switch (String(key)) {
        case 'calendar':
          return ['gregory'];
        case 'collation':
          return ['default'];
        case 'currency':
          return Object.keys(Object.assign({}, currencySymbols, currencyNames, narrowSymbols)).sort();
        case 'numberingSystem':
          return ['latn'];
        case 'timeZone':
          return N.zones();
        case 'unit':
          return Object.keys(units).sort();
      }
      throw new RangeError('Invalid key : ' + key);
    },
  };
  Object.defineProperty(Intl, Symbol.toStringTag, { value: 'Intl', configurable: true });
  // NumberFormat and DateTimeFormat may be called without new.
  const callable = (C) => {
    const F = function (locales, opts) {
      return new C(locales, opts);
    };
    F.prototype = C.prototype;
    Object.defineProperty(C.prototype, 'constructor', { value: F, configurable: true, writable: true });
    F.supportedLocalesOf = supportedLocalesOf;
    Object.defineProperty(F, 'name', { value: C.name });
    return F;
  };
  Intl.NumberFormat = callable(NumberFormat);
  Intl.DateTimeFormat = callable(DateTimeFormat);
  Intl.Collator = callable(Collator);
  hidden(g, 'Intl', Intl);

  // ---- toLocaleString ----

  const methods = (proto, list) => {
    for (const [name, f] of list) hidden(proto, name, f);
  };
  methods(Number.prototype, [
    ['toLocaleString', function (locales, opts) {
      return new NumberFormat(locales, opts).format(Number(this.valueOf()));
    }],
  ]);
  if (typeof BigInt === 'function') {
    methods(BigInt.prototype, [
      ['toLocaleString', function (locales, opts) {
        return new NumberFormat(locales, opts).format(this.valueOf());
      }],
    ]);
  }
  const dateMethod = (defaults) =>
    function (locales, opts) {
      const t = this.getTime();
      if (isNaN(t)) return 'Invalid Date';
      return new DateTimeFormat(locales, opts, defaults).format(t);
    };
  methods(Date.prototype, [
    ['toLocaleString', dateMethod('all')],
    ['toLocaleDateString', dateMethod('date')],
    ['toLocaleTimeString', dateMethod('time')],
  ]);
  methods(String.prototype, [
    ['localeCompare', function (that, locales, opts) {
      if (this === null || this === undefined) throw new TypeError('String.prototype.localeCompare called on null or undefined');
      return new Collator(locales, opts).compare(String(this), String(that));
    }],
  ]);
})(globalThis);
