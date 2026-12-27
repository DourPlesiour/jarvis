// Money formulas for the Pro calculators. No screen code, so they can be tested alone:
//   node --test tools/promath.test.mjs

const ok = (v) => (Number.isFinite(v) ? v : null);

/** Rate per period that makes the cash flows worth nothing today. Null when there is no single answer. */
export function irr(flows, from) {
  const signs = flows.filter((f) => f !== 0).map(Math.sign);
  const turns = signs.filter((s, i) => i && s !== signs[i - 1]).length;
  if (from == null && turns !== 1) return null;
  const at = (r) => npv(r, flows);
  let lo = from ?? -0.99, hi = 1;
  while (at(lo) * at(hi) > 0 && hi < 1e6) hi *= 4;
  if (!(at(lo) * at(hi) <= 0)) return null;
  for (let i = 0; i < 200; i++) { const mid = (lo + hi) / 2; if (at(lo) * at(mid) <= 0) hi = mid; else lo = mid; }
  return (lo + hi) / 2;
}
/** Value today; the first flow is now, the next one period later. */
export function npv(rate, flows) { return flows.reduce((a, f, i) => a + f / (1 + rate) ** i, 0); }

/** Loan with equal instalments. type: 'reducing' or 'flat'. rate: % a year. fee and held: % of the loan. */
export function loan({ amount, rate, count, perYear = 12, type = 'reducing', fee = 0, held = 0 }) {
  const n = Math.round(count);
  if (!(amount > 0) || !(n > 0) || n > 1200 || !(rate >= 0) || fee < 0 || held < 0 || fee + held >= 100) return null;
  const i = rate / 100 / perYear, rows = [];
  const flat = type === 'flat', interest = amount * i * n;
  const pay = flat ? (amount + interest) / n : i === 0 ? amount / n : (amount * i) / (1 - (1 + i) ** -n);
  let left = amount;
  for (let k = 1; k <= n; k++) {
    const int = flat ? interest / n : left * i, cap = pay - int;
    left = k === n ? 0 : left - cap;
    rows.push({ n: k, pay, interest: int, capital: cap, left });
  }
  const paid = pay * n, feeAmt = (amount * fee) / 100, heldAmt = (amount * held) / 100;
  // what really comes in and goes out: fee and savings are kept back, savings return at the end
  const flows = [amount - feeAmt - heldAmt, ...rows.map((r, k) => -r.pay + (k === n - 1 ? heldAmt : 0))];
  const per = irr(flows, 0); // savings paid back last turn the sign once more; a loan never costs less than 0%
  return { pay, interest: paid - amount, paid, fee: feeAmt, held: heldAmt, received: flows[0], cost: paid - amount + feeAmt,
    apr: per == null ? null : per * perYear * 100, ear: per == null ? null : ((1 + per) ** perYear - 1) * 100, rows };
}

export function roi({ cost, back, months }) {
  if (!(cost > 0)) return null;
  const r = (back - cost) / cost;
  return { profit: back - cost, roi: r * 100, yearly: months > 0 && back > 0 ? ok(((back / cost) ** (12 / months) - 1) * 100) : null,
    payback: back > 0 && months > 0 ? ok(cost / (back / months)) : null };
}
/** margin: what is left of 100 sold after goods and fees, before ads. */
export function ads({ spend, revenue, orders, margin }) {
  if (!(spend > 0)) return null;
  return { roas: revenue / spend, needed: margin > 0 ? 100 / margin : null, profit: (revenue * margin) / 100 - spend, cac: orders > 0 ? spend / orders : null };
}
export function customer({ order, perYear, years, margin, cac }) {
  const year = (order * perYear * margin) / 100, ltv = year * years;
  return { ltv, ratio: cac > 0 ? ltv / cac : null, months: year > 0 && cac > 0 ? cac / (year / 12) : null };
}
export function breakeven({ fixed, price, unit, target = 0 }) {
  const each = price - unit;
  if (!(each > 0)) return null;
  const units = Math.ceil((fixed + target) / each - 1e-9);
  return { each, units, revenue: units * price };
}
/** Money after n years with a yearly return, monthly deposits (end of month) and inflation. */
export function grow({ start, monthly, rate, years, inflation = 0 }) {
  if (!(years >= 0) || years > 100 || rate <= -100 || inflation <= -100) return null;
  const m = (1 + rate / 100) ** (1 / 12) - 1, n = Math.round(years * 12);
  const end = start * (1 + m) ** n + (m === 0 ? monthly * n : (monthly * ((1 + m) ** n - 1)) / m);
  const put = start + monthly * n;
  return { end, put, gain: end - put, today: end / (1 + inflation / 100) ** (n / 12), real: ((1 + rate / 100) / (1 + inflation / 100) - 1) * 100 };
}
export function inflation({ amount, rate, years }) {
  if (rate <= -100) return null;
  const f = (1 + rate / 100) ** years;
  return { need: amount * f, worth: amount / f, lost: (1 - 1 / f) * 100 };
}
/** Midpoint price elasticity of demand. */
export function elasticity({ p1, q1, p2, q2 }) {
  if (!(p1 > 0) || !(p2 > 0) || !(q1 >= 0) || !(q2 >= 0) || p1 === p2 || q1 + q2 === 0) return null;
  const e = ((q2 - q1) / ((q1 + q2) / 2)) / ((p2 - p1) / ((p1 + p2) / 2));
  return { e, before: p1 * q1, after: p2 * q2, change: p2 * q2 - p1 * q1 };
}
/** One average month after changes in %, all amounts in the same currency. fx: the foreign currency against yours. */
export function whatIf({ income, costs, foreignIncome = 0, foreignCosts = 0 }, { sales = 0, prices = 0, fx = 0 }) {
  const up = (home, foreign, x) => (home + foreign * (1 + fx / 100)) * (1 + x / 100);
  const i = up(income - foreignIncome, foreignIncome, sales), c = up(costs - foreignCosts, foreignCosts, prices);
  return { income: i, costs: c, profit: i - c, change: i - c - (income - costs) };
}
