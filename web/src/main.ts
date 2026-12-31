import { createApp, watch } from 'vue'
import App from './App.vue'
import { watchInstall } from './install'
import { router } from './router'
import { startPlacements } from './placement'
import { startPush } from './push'
import { loadSession, user } from './session'
import { startLive } from './state'
import './style.css'
import { applyTheme } from './theme'
import Tv from './views/Tv.vue'

// A screen has no account and none of the other pages.
const screen = /^\/tv\/?$/.test(location.pathname)
applyTheme(document.documentElement, !screen)
if (screen) createApp(Tv).mount('#app')
else {
  watchInstall()
  void loadSession().then(() => {
    startPlacements()
    startLive()
    startPush((url) => void router.push(url))
    createApp(App).use(router).mount('#app')
    // Another person may sign in on the same device: start from the home page.
    watch(
      () => user.value?.id,
      (id, before) => {
        if (before !== undefined && id === undefined) void router.replace('/')
      },
    )
  })
}
