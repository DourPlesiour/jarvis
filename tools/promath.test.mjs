import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// The web files are served as modules without a package.json, so load the text.
const src = readFileSync(new URL('../internal/api/web/js/pages/finance/promath.js', import.meta.url), 'utf8');
const m = await import('data:text/javascript,' + encodeURIComponent(src));
const near = (a, b, d = 0.01) => assert.ok(a != null && Math.abs(a - b) <= d, `${a} is not ${b}`);

test('reducing loan', () => {
  const l = m.loan({ amount: 100000, rate: 12, count: 12 });
  near(l.pay, 8884.88); near(l.interest, 6618.55); near(l.apr, 12, 1e-4); near(l.ear, 12.6825, 1e-3);
  near(l.rows.reduce((a, r) => a + r.capital, 0), 100000); assert.equal(l.rows.at(-1).left, 0);
});
test('flat loan costs about twice what it says', () => {
  const l = m.loan({ amount: 100000, rate: 12, count: 12, type: 'flat' });
  near(l.pay, 9333.33); near(l.interest, 12000); near(l.apr, 21.46, 0.02);
});
test('fees and held savings raise the real rate', () => {
  const l = m.loan({ amount: 10000, rate: 24, count: 46, perYear: 52, type: 'flat', fee: 1, held: 5 });
  const plain = m.loan({ amount: 10000, rate: 24, count: 46, perYear: 52, type: 'flat' });
  near(l.received, 9400); assert.ok(l.apr > plain.apr);
  assert.equal(m.loan({ amount: 0, rate: 1, count: 1 }), null);
  near(m.loan({ amount: 1200, rate: 0, count: 12 }).pay, 100);
});
test('npv and irr', () => {
  near(m.npv(0.1, [-1000, 500, 500, 500]), 243.43); near(m.irr([-1000, 500, 500, 500]) * 100, 23.375, 0.001);
  assert.equal(m.irr([100, 100]), null); assert.equal(m.irr([-1, 3, -2]), null);
});
test('roi, ads, customers, break-even', () => {
  const r = m.roi({ cost: 1000, back: 1500, months: 6 }); near(r.roi, 50); near(r.yearly, 125); near(r.payback, 4);
  const a = m.ads({ spend: 100, revenue: 400, orders: 8, margin: 40 }); near(a.roas, 4); near(a.needed, 2.5); near(a.profit, 60); near(a.cac, 12.5);
  const c = m.customer({ order: 50, perYear: 4, years: 3, margin: 50, cac: 100 }); near(c.ltv, 300); near(c.ratio, 3); near(c.months, 12);
  assert.deepEqual(m.breakeven({ fixed: 1000, price: 50, unit: 30 }), { each: 20, units: 50, revenue: 2500 });
  assert.equal(m.breakeven({ fixed: 1, price: 1, unit: 1 }), null);
});
test('growth, inflation, elasticity, what-if', () => {
  near(m.grow({ start: 1000, monthly: 0, rate: 10, years: 2 }).end, 1210);
  near(m.grow({ start: 0, monthly: 100, rate: 0, years: 1 }).end, 1200);
  near(m.inflation({ amount: 100, rate: 10, years: 2 }).worth, 82.64);
  near(m.elasticity({ p1: 10, q1: 100, p2: 12, q2: 80 }).e, -1.2222, 1e-3);
  const w = m.whatIf({ income: 1000, costs: 600, foreignIncome: 500 }, { fx: 10, prices: 5 });
  near(w.income, 1050); near(w.costs, 630); near(w.change, 20);
});
