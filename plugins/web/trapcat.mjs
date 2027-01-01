// Trapcat for websites and apps in Node.js. Asks Trapcat about a user when
// they log in or register, and tells it about bans. One file, nothing else is
// needed. Node.js 18 or newer. See README.md.

import { BlockList, isIP } from 'node:net';

export class Trapcat {
  #base; #token; #service; #timeout;

  /**
   * @param {object} options
   * @param {string} options.token api: token: from the Trapcat config. Never send it to a browser
   * @param {string} [options.address]
   * @param {string} [options.service] a name from protect: in the Trapcat config. Not needed if there is only one
   * @param {number} [options.timeout] in ms
   */
  constructor({ token, address = '127.0.0.1:8787', service = '', timeout = 1000 }) {
    if (!token) throw new Error('Trapcat: token is missing');
    this.#base = (address.includes('://') ? address : `http://${address}`).replace(/\/+$/, '');
    this.#token = token;
    this.#service = service;
    this.#timeout = timeout;
  }

  /**
   * Asks about a user. Call it after the password was right, so that nobody
   * can use the account of somebody else. Never throws.
   * @param {{ip: string, name?: string, account?: string | number}} user account is its number in your database
   * @returns {Promise<{allowed: boolean, action: 'allow'|'flag'|'block'|'unknown', code: string, wait: number}>}
   *   action is unknown if Trapcat did not answer: the user is then allowed. code is for an appeal.
   *   wait is how many seconds a cooldown lasts
   */
  async check({ ip, name = '', account = '' }) {
    const { status, text } = await this.#post('/v1/simple/connection', { ip, name, client_id: account, service: this.#service });
    const m = status === 200 && /^(allow|flag|block) \d+(?: (wait )?(\S+))?/.exec(text);
    if (!m) return { allowed: true, action: 'unknown', code: '', wait: 0 };
    return { allowed: m[1] !== 'block', action: m[1], code: m[2] ? '' : m[3] ?? '', wait: m[2] ? Number(m[3]) : 0 };
  }

  /**
   * Bans a user. Resolves to false if Trapcat did not take it, so try again later.
   * @param {{ip: string, name?: string, account?: string | number, reason?: string, days?: number, admin?: string}} ban
   *   without days it is forever
   */
  async ban({ ip, name = '', account = '', reason = '', days = 0, admin = '' }) {
    const { status } = await this.#post('/v1/simple/ban', {
      ip, name, client_id: account, reason, duration_seconds: Math.ceil(days * 86400), banned_by: admin,
    });
    return status === 201;
  }

  async #post(path, fields) {
    const body = new URLSearchParams({ token: this.#token });
    for (const [k, v] of Object.entries(fields)) if (String(v ?? '') !== '') body.set(k, String(v));
    let status = 0, text = '';
    try {
      const answer = await fetch(this.#base + path, { method: 'POST', body, redirect: 'manual', signal: AbortSignal.timeout(this.#timeout) });
      text = (await answer.text()).trim();
      status = answer.status;
    } catch { /* no answer */ }
    if (status < 200 || status > 299) console.warn(`Trapcat: ${status ? `${status} ${text}` : `no answer from ${this.#base}`}`);
    return { status, text };
  }
}

/**
 * Returns the IP of the visitor. Behind a proxy, name its addresses, such as
 * ['127.0.0.1', '10.0.0.0/8']. Only those are believed: anybody can send the
 * header X-Forwarded-For.
 * @param {import('node:http').IncomingMessage} request
 * @param {string[]} [proxies]
 */
export function visitorIp(request, proxies = []) {
  const trusted = new BlockList();
  for (const p of proxies) {
    const [net, bits] = p.split('/');
    const type = isIP(net) === 6 ? 'ipv6' : 'ipv4';
    if (bits === undefined) trusted.addAddress(net, type);
    else trusted.addSubnet(net, Number(bits), type);
  }
  const plain = (ip) => (ip ?? '').trim().replace(/^::ffff:(?=\d+\.)/i, '');
  let ip = plain(request.socket.remoteAddress);
  const chain = String(request.headers['x-forwarded-for'] ?? '').split(',');
  while (chain.length && isIP(ip) && trusted.check(ip, isIP(ip) === 6 ? 'ipv6' : 'ipv4')) {
    const before = plain(chain.pop());
    if (!isIP(before)) break;
    ip = before;
  }
  return ip;
}
