#!/usr/bin/env node
// A.1 regression test: logging in must not show an error next to a working session.
//
// The bug: beginOIDCLogin stores the session token first and only then computes the PKCE digest.
// Web Crypto is unavailable outside a secure context, so on a plain-HTTP origin the digest threw
// after the token was already saved — an error next to a session that worked, and a dashboard
// after a manual refresh.
//
// This drives the running panel rather than serving its own copy. The API only answers CORS for
// origins on its allowlist, so a throwaway port would fail the login fetch and test nothing. The
// origin must be plain HTTP for the bug to be reachable — 127.0.0.1 counts as a secure context,
// so point this at the container's address, not at loopback.
//
// Usage:  node scripts/login-flow.mjs [url]
//         default url: http://10.39.99.168:5182/
// Exit 1 on any failed assertion.

import { spawn } from 'node:child_process'
import { setTimeout as sleep } from 'node:timers/promises'

const base = (process.argv[2] ?? process.env.KH_ADMIN_URL ?? 'http://10.39.99.168:5182').replace(/\/$/, '')
const EMAIL = process.env.KH_ADMIN_EMAIL ?? 'admin@khabavar.ir'
const PASSWORD = process.env.KH_ADMIN_PASSWORD ?? 'Khabavar!2026'

const lightpanda = process.env.LIGHTPANDA ?? `${process.env.HOME}/.local/bin/lightpanda`
// A fixed CDP port collides with a Lightpanda left behind by an earlier gate (a11y-audit.mjs runs
// just before this one in ci-local.sh). Derive it from the pid so two runs cannot fight, and let
// KH_CDP_PORT override when a caller needs a known port.
const cdpPort = Number(process.env.KH_CDP_PORT ?? (9334 + (process.pid % 300)))
const browser = spawn(lightpanda, ['serve', '--host', '127.0.0.1', '--port', String(cdpPort)], { stdio: 'ignore' })

let wsUrl
for (let i = 0; i < 60; i++) {
  try {
    const r = await fetch(`http://127.0.0.1:${cdpPort}/json/version`)
    if (r.ok) { wsUrl = (await r.json()).webSocketDebuggerUrl; break }
  } catch {}
  await sleep(250)
}
if (!wsUrl) { console.error('CDP did not come up'); process.exit(2) }

const ws = new WebSocket(wsUrl)
await new Promise((r, j) => { ws.onopen = r; ws.onerror = j })

let nextId = 1
const pending = new Map()
ws.onmessage = (ev) => {
  const msg = JSON.parse(ev.data)
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id)
    pending.delete(msg.id)
    msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result)
  }
}
function send(method, params = {}, sessionId) {
  const id = nextId++
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject })
    ws.send(JSON.stringify({ id, method, params, ...(sessionId ? { sessionId } : {}) }))
  })
}

const { targetId } = await send('Target.createTarget', { url: 'about:blank' })
const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true })
await send('Page.enable', {}, sessionId)
await send('Runtime.enable', {}, sessionId)

const evaluate = async (expr) => {
  const r = await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true }, sessionId)
  return r.result?.value
}

// A login screen is not a panel. The identity unit's own page says "ورود کارکنان" and the panel's
// says "ورود به پنل" — both must be rejected, or a broken login reads as a success.
const panelScreen = (h) => h !== '' && !h.includes('ورود')

const failures = []
const check = (ok, label, detail = '') => {
  console.log(`${ok ? 'PASS' : 'FAIL'} ${label}${detail ? ' — ' + detail : ''}`)
  if (!ok) failures.push(label)
}

// ── 1. start from a clean session ──
await send('Page.navigate', { url: base + '/' }, sessionId)
await sleep(2500)
await evaluate('sessionStorage.clear(); 1')
await send('Page.navigate', { url: base + '/' }, sessionId)
await sleep(2500)

const secure = await evaluate('window.isSecureContext')
check(secure === false, 'origin is not a secure context', `isSecureContext=${secure}`)

// ── 2. log in ──
await evaluate(`(() => {
  const set = (el, v) => { const s = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype,'value').set; s.call(el, v); el.dispatchEvent(new Event('input',{bubbles:true})); };
  const inputs = document.querySelectorAll('input');
  set(inputs[0], ${JSON.stringify(EMAIL)}); set(inputs[1], ${JSON.stringify(PASSWORD)});
  const btn = document.querySelector('form button[type=submit]') || document.querySelector('form button');
  if (btn) btn.click(); else document.querySelector('form').requestSubmit();
  return true;
})()`)
await sleep(7000)

const token = await evaluate("sessionStorage.getItem('kh.admin.token') || ''")
check(token.length > 20, 'session token stored', `${token.length} chars`)

// The panel's default route is #/orders, not the dashboard. What matters is that a panel screen
// rendered instead of the login form.
const h1 = await evaluate("document.querySelector('h1')?.innerText ?? ''")
check(panelScreen(h1), 'panel rendered without a manual refresh', `h1="${h1}"`)

const body = await evaluate('document.body.innerText')
const errorish = ['ورود ناموفق', 'خطای', 'نامعتبر', 'ناموفق بود', 'fetch error'].filter((m) => body.includes(m))
check(errorish.length === 0, 'no error text on the page', errorish.join(', '))

const url = await evaluate('location.href')
check(!url.includes('code='), 'authorization code is not left in the URL', url)

// ── 3. reload: the session must survive and no exchange may re-run ──
await send('Page.reload', {}, sessionId)
await sleep(4500)
const h1b = await evaluate("document.querySelector('h1')?.innerText ?? ''")
check(panelScreen(h1b), 'panel still there after reload', `h1="${h1b}"`)
const bodyB = await evaluate('document.body.innerText')
const errorishB = ['ورود ناموفق', 'pkce', 'منقضی', 'fetch error'].filter((m) => bodyB.includes(m))
check(errorishB.length === 0, 'no error after reload', errorishB.join(', '))

ws.close()
browser.kill()

console.log()
if (failures.length) {
  console.log(`LOGIN FLOW: ${failures.length} check(s) failed`)
  process.exit(1)
}
console.log('LOGIN FLOW: clean')
