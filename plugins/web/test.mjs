// Runs trapcat.mjs against a real Trapcat. Called by web_test.go.
import assert from 'node:assert/strict';
import { Trapcat, visitorIp } from './trapcat.mjs';

const [, , address, token] = process.argv;
const check = (what, got, want) => { assert.deepEqual(got, want, what); console.log(`ok    ${what}`); };
const unknown = { allowed: true, action: 'unknown', code: '', wait: 0 };

const t = new Trapcat({ token, address });
check('an honest user', await t.check({ ip: '203.0.113.1', name: 'Ann', account: 5 }), { allowed: true, action: 'allow', code: '', wait: 0 });
check('a ban', await t.ban({ ip: '203.0.113.7', name: 'Tom & "Jerry" ë', account: 77, reason: 'spam\nand more', days: 7, admin: 'Admin' }), true);
const r = await t.check({ ip: '198.51.100.9', name: 'Somebody', account: 77 });
check('the same account from another IP', [r.allowed, r.action, r.code.length], [false, 'block', 7]);
check('only the IP', (await t.check({ ip: '203.0.113.7', name: 'Ann' })).action, 'flag');
check('a long name', (await t.check({ ip: '203.0.113.2', name: '\0\ud800' + 'x'.repeat(5000) })).action, 'allow');
check('a wrong IP', await t.check({ ip: 'nonsense' }), unknown);
check('a wrong token', await new Trapcat({ token: 'wrong', address }).check({ ip: '203.0.113.7', account: 77 }), unknown);
const down = new Trapcat({ token, address: '127.0.0.1:1' });
check('without Trapcat', [await down.check({ ip: '203.0.113.7' }), await down.ban({ ip: '203.0.113.7' })], [unknown, false]);
assert.throws(() => new Trapcat({}));

const ip = (from, header, proxies) => visitorIp({ socket: { remoteAddress: from }, headers: header ? { 'x-forwarded-for': header } : {} }, proxies);
check('no proxy', ip('203.0.113.7', '1.1.1.1'), '203.0.113.7');
check('a visitor who lies', ip('::ffff:10.0.0.2', '1.1.1.1, 203.0.113.7', ['10.0.0.0/8']), '203.0.113.7');
check('two proxies', ip('127.0.0.1', '1.1.1.1, 2001:db8::7, 172.16.5.1', ['127.0.0.1', '172.16.0.0/12']), '2001:db8::7');
check('not my proxy', ip('172.32.0.1', '1.1.1.1', ['172.16.0.0/12']), '172.32.0.1');
check('IPv6 proxy', ip('2001:db8:1::5', '203.0.113.7', ['2001:db8::/33']), '203.0.113.7');
check('an empty header', ip('10.0.0.2', '', ['10.0.0.0/8']), '10.0.0.2');
check('nonsense in the header', ip('10.0.0.2', '203.0.113.7, x', ['10.0.0.0/8']), '10.0.0.2');
console.log('everything works');
