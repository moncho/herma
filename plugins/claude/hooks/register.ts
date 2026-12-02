import type { EngineInterface, Register, Timer, ToolCallResult } from 'claude-code'
import { firstLine, isUsable, parseStatus, statusText, transition, type HermaStatus } from './status'
import { GET_TOOL, RECALL_TOOL, getArgs, recallArgs } from './tools'

type Options = { herma: string; credentials: string; identity: string; url: string }

// herma reads these before its flags' defaults; cleared, it runs on the options alone.
const CLEARED_ENV = { HERMA_TOKEN: '', HERMA_IDENTITY: '', HERMA_CREDENTIALS: '', HERMA_SOCKET: '', HERMA_URL: '' }

// What the hooks share: the herma argv prefix, the last status shown and the
// refresh timer running in this module environment. `seen` names the
// principles the model has, as `herma hook refresh` states them; `changed` is
// what differs from them now, waiting for the next prompt to carry it.
type State = {
  base: string[]
  last: HermaStatus | undefined
  timer?: Timer
  seen?: string
  changed?: { seen: string; context: string }
  // The change feed position up to which this session knows what other
  // sessions did to the project's tasks; unset outside a bound checkout.
  cursor?: number
}

const PEERS_TIMEOUT_MS = 6_000

// isCommit says whether a Bash command runs `git commit` in any of its parts.
export function isCommit(command: unknown): boolean {
  if (typeof command !== 'string') return false
  return command.split(/&&|\|\||[;|\n]/).some(part => /(^|\s)git(\s+\S+)*?\s+commit(\s|$)/.test(part))
}

// peers asks herma what other sessions did to the project's open tasks after
// the cursor, or, without one, where the feed stands now. Best effort: on any
// failure it answers undefined and the caller goes on as if nothing changed.
async function peers($: EngineInterface, state: State, cursor?: number): Promise<{ cursor: number; context: string } | undefined> {
  try {
    const argv = [...state.base, 'hook', 'peers', '--session', await $.session.id()]
    if (cursor !== undefined) argv.push('--after', String(cursor))
    const ran = await $.process.run(argv, { env: CLEARED_ENV, timeoutMs: PEERS_TIMEOUT_MS })
    if (ran.exitCode !== 0) return undefined
    const doc = JSON.parse(ran.stdout) as { cursor?: unknown; context?: unknown }
    if (typeof doc?.cursor !== 'number') return undefined
    return { cursor: doc.cursor, context: typeof doc.context === 'string' ? doc.context : '' }
  } catch {
    return undefined
  }
}

// checkBeforeCommit holds a commit once when other sessions changed open
// tasks in the project since this session last looked: the model reads what
// changed and runs the commit again, which then goes through.
async function checkBeforeCommit($: EngineInterface, state: State): Promise<string | undefined> {
  if (state.cursor === undefined) return undefined
  const found = await peers($, state, state.cursor)
  if (!found) return undefined
  state.cursor = found.cursor
  return found.context === '' ? undefined : `${found.context}Run the commit again to go on.`
}

const REFRESH_MS = 60_000
const FIRST_TIMEOUT_MS = 5_000
const REFRESH_TIMEOUT_MS = 10_000

const REFUSED = 'herma options must come from user settings'
const DEFAULTS: Partial<Options> = { identity: 'local-agent' }
const KEYS = ['herma', 'credentials', 'identity', 'url'] as const

// fromUserSettings says whether the options the module received are the ones
// user settings hold, with absolute herma and credentials paths: project and local
// settings must not choose the binary herma runs or the credentials it reads.
async function fromUserSettings($: EngineInterface, o: Options): Promise<boolean> {
  if (!o.herma?.startsWith('/') || !o.credentials?.startsWith('/')) return false
  let user: Record<string, unknown>
  try {
    const settings = (await $.settings.read({ source: 'user' })) as Record<string, any>
    user = settings?.pluginConfigs?.herma?.options ?? {}
  } catch {
    return false
  }
  return KEYS.every(k => (user[k] ?? DEFAULTS[k]) === o[k])
}

// The status line and toasts are best effort: a failure there must not fail
// the hook that refreshed.
function show($: EngineInterface, text: string | undefined): void {
  try { $.ui.status(text) } catch { /* nothing to show it on */ }
}

function notify($: EngineInterface, text: string): void {
  try { $.ui.toast(text) } catch { /* nothing to show it on */ }
}

async function refresh($: EngineInterface, state: State, timeoutMs = REFRESH_TIMEOUT_MS): Promise<HermaStatus> {
  let next: HermaStatus
  try {
    next = parseStatus(await $.process.run([...state.base, 'status'], { env: CLEARED_ENV, timeoutMs }))
  } catch (err) {
    next = { kind: 'failed', reason: firstLine(String(err)) || 'herma could not run' }
  }
  const toast = transition(state.last, next)
  if (toast) notify($, toast)
  show($, statusText(next))
  state.last = next
  return next
}

// followPrinciples asks herma what changed in the principles since the model
// last heard. The first answer is only the baseline: session start loaded
// those. It is best effort; older herma has no `hook refresh` and changes nothing.
async function followPrinciples($: EngineInterface, state: State): Promise<void> {
  try {
    const argv = [...state.base, 'hook', 'refresh', ...(state.seen ? ['--seen', state.seen] : [])]
    const ran = await $.process.run(argv, { env: CLEARED_ENV, timeoutMs: REFRESH_TIMEOUT_MS })
    if (ran.exitCode !== 0) return
    const doc = JSON.parse(ran.stdout) as { seen?: unknown; context?: unknown }
    if (typeof doc?.seen !== 'string' || doc.seen === '') return
    if (!state.seen) state.seen = doc.seen
    else if (typeof doc.context === 'string' && doc.context !== '') state.changed = { seen: doc.seen, context: doc.context }
    else state.changed = undefined
  } catch { /* the next refresh asks again */ }
}

// report tells herma, run by the model from Bash, which session and model it
// writes for: the variables reach every command the session starts from now
// on, and herma sends them with its requests. The model is read again at each
// prompt, since `/model` can change it. A subagent's writes carry the main
// loop's model. Best effort: a failure leaves the previous values.
async function report($: EngineInterface): Promise<void> {
  try {
    await $.env.set('HERMA_SESSION', await $.session.id())
    await $.env.set('HERMA_MODEL', await $.session.model())
  } catch { /* writes go out without them */ }
}

// keepFresh starts the refresh loop unless one already runs in this module
// environment; a reload cancels the old environment's timer.
function keepFresh($: EngineInterface, state: State): void {
  if (state.timer) return
  state.timer = $.clock.every(REFRESH_MS, () => {
    refresh($, state).catch(() => {})
    followPrinciples($, state)
  })
}

function stopRefreshing(state: State): void {
  state.timer?.cancel()
  state.timer = undefined
}

async function answer($: EngineInterface, state: State, args: { argv: string[] } | { error: string }): Promise<ToolCallResult> {
  if ('error' in args) return { result: args.error, isError: true }
  let ran
  try {
    ran = await $.process.run([...state.base, ...args.argv], { env: CLEARED_ENV, timeoutMs: 15_000 })
  } catch (err) {
    // herma could not start or overran the timeout.
    refresh($, state).catch(() => {})
    return { result: firstLine(String(err), 500) || 'herma could not run', isError: true }
  }
  refresh($, state).catch(() => {})
  return ran.exitCode === 0
    ? { result: ran.stdout }
    : { result: firstLine(ran.stderr, 500) || `herma exited ${ran.exitCode}`, isError: true }
}

// serve answers a tool call. A reloaded module gets no session.start, so its
// first tool call checks the options and restarts the refresh loop.
async function serve($: EngineInterface, state: State, o: Options, args: { argv: string[] } | { error: string }): Promise<ToolCallResult> {
  if (!state.timer) {
    if (!(await fromUserSettings($, o))) {
      show($, `herma ✗ ${REFUSED}`)
      return { result: REFUSED, isError: true }
    }
    keepFresh($, state)
  }
  return answer($, state, args)
}

export const register: Register = (on, options) => {
  const o = options as unknown as Options
  const state: State = { base: [o.herma, '--url', o.url, '--credentials', o.credentials, '--identity', o.identity], last: undefined }

  on('session.start', async ($, e, next) => {
    const started = await next(e)
    await report($)
    if (!(await fromUserSettings($, o))) {
      stopRefreshing(state)
      show($, `herma ✗ ${REFUSED}`)
      return started
    }
    const status = await refresh($, state, FIRST_TIMEOUT_MS)
    // Only older herma, which cannot report a server outside a checkout, leaves the plugin silent.
    if (status.kind !== 'unbound') {
      await followPrinciples($, state)
      keepFresh($, state)
    }
    if (isUsable(status)) {
      state.cursor = (await peers($, state))?.cursor
      await $.tool.register(RECALL_TOOL)
      await $.tool.register(GET_TOOL)
    }
    return started
  })

  // Principles accepted while the session runs reach the model with its next prompt.
  on('prompt.submit', async ($, e, next) => {
    await report($)
    const changed = state.changed
    if (!changed) return next(e)
    state.changed = undefined
    state.seen = changed.seen
    return next({ ...e, context: [...(e.context ?? []), changed.context] })
  })

  on('tool.call', { tool: 'Bash' }, async ($, e, next) => {
    if (!isCommit((e as unknown as Record<string, unknown>).command)) return next(e)
    const held = await checkBeforeCommit($, state)
    return held ? { deny: held } : next(e)
  })

  on('tool.call', { tool: 'mcp__herma__recall' }, ($, e) => serve($, state, o, recallArgs(e as unknown as Record<string, unknown>)))
  on('tool.call', { tool: 'mcp__herma__get' }, ($, e) => serve($, state, o, getArgs(e as unknown as Record<string, unknown>)))
}
