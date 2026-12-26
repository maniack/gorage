import {
  backButton,
  init,
  isTMA,
  miniApp,
  openTelegramLink,
  retrieveLaunchParams,
  retrieveRawInitData,
  themeParams,
  viewport,
} from '@tma.js/sdk-vue'
import type { Router } from 'vue-router'
import { startAppPath } from './startapp'

export interface MiniAppLaunch {
  initData: string
  userId: number | null
  startPath: string | null
  startParam: string | null
}

const STARTED_KEY = 'gorage.startedWith'

let launch: MiniAppLaunch | null = null

// startMiniApp initialises the SDK when the page runs inside Telegram and
// returns the launch data; outside Telegram it returns null and does nothing.
// It must run before the router so a startapp link can set the first route.
export function startMiniApp(): MiniAppLaunch | null {
  if (!isTMA()) return null
  try {
    init()
    const params = retrieveLaunchParams()
    const initData = retrieveRawInitData() ?? ''
    launch = {
      initData,
      userId: params.tgWebAppData?.user?.id ?? null,
      startPath: startAppPath(params.tgWebAppStartParam),
      startParam: params.tgWebAppStartParam ?? null,
    }
    // Once per launch: the SDK remembers the parameters across page loads, and
    // a reload on the feed must not jump back to the invite.
    if (launch.startPath && window.location.pathname === '/' && sessionStorage.getItem(STARTED_KEY) !== initData) {
      window.history.replaceState(null, '', launch.startPath)
    }
    sessionStorage.setItem(STARTED_KEY, initData)
    themeParams.mount.ifAvailable()
    miniApp.mount.ifAvailable()
    backButton.mount.ifAvailable()
    const vp = viewport.mount.ifAvailable()
    if (vp.ok) void vp.data.then(() => viewport.expand.ifAvailable())
    miniApp.ready.ifAvailable()
  } catch (e) {
    // A broken bridge must not take the whole app down; it works as a site.
    console.warn('telegram mini app init failed', e)
    launch = null
  }
  return launch
}

export function miniAppLaunch(): MiniAppLaunch | null {
  return launch
}

// watchTelegramTheme reports Telegram's theme and calls back on changes;
// null outside a Mini App.
export function watchTelegramTheme(cb: (dark: boolean) => void): boolean | null {
  if (!launch) return null
  themeParams.isDark.sub(cb)
  return themeParams.isDark()
}

// bindBackButton shows Telegram's native back button on every screen but
// the feed; it goes back in history, or to the feed after a deep link.
export function bindBackButton(router: Router): void {
  if (!launch || !backButton.isMounted()) return
  backButton.onClick(() => {
    const state = window.history.state as { back?: string | null } | null
    if (state?.back) router.back()
    else void router.replace({ name: 'home' })
  })
  router.afterEach((to) => {
    if (to.name === 'home' || to.name === 'signin') backButton.hide()
    else backButton.show()
  })
}

// openTelegram opens a t.me link inside Telegram when running as a Mini App
// (a plain link would leave the app); returns false if the caller should
// follow the link itself.
export function openTelegram(url: string): boolean {
  if (!launch || !openTelegramLink.isAvailable()) return false
  openTelegramLink(url)
  return true
}
