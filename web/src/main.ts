import { createPinia } from 'pinia'
import { createApp } from 'vue'
import App from './App.vue'
import { i18n } from './i18n'
import { vuetify } from './plugins/vuetify'
import { createAppRouter } from './router'
import './styles/main.css'
import { bindBackButton, startMiniApp } from './telegram/miniapp'
import { watchUpdates } from './update'

document.documentElement.lang = i18n.global.locale.value

// Before the router: a startapp link may replace the first URL.
startMiniApp()
const router = createAppRouter()
bindBackButton(router)
watchUpdates(router)
createApp(App).use(createPinia()).use(i18n).use(vuetify).use(router).mount('#app')
