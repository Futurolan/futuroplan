import { createRouter, createWebHistory } from 'vue-router'
import type { Role } from './api'
import { can, isMirror } from './session'
import About from './views/About.vue'
import Account from './views/Account.vue'
import Discovery from './views/Discovery.vue'
import Devices from './views/Devices.vue'
import Displays from './views/Displays.vue'
import Events from './views/Events.vue'
import History from './views/History.vue'
import ImportCsv from './views/ImportCsv.vue'
import Install from './views/Install.vue'
import Kinds from './views/Kinds.vue'
import Links from './views/Links.vue'
import MapView from './views/MapView.vue'
import Menu from './views/Menu.vue'
import Monitoring from './views/Monitoring.vue'
import Notifications from './views/Notifications.vue'
import Online from './views/Online.vue'
import Plans from './views/Plans.vue'
import System from './views/System.vue'
import Users from './views/Users.vue'

declare module 'vue-router' {
  interface RouteMeta {
    role: Role
    /** The page takes the whole screen. */
    full?: boolean
    /** The page only exists on the local instance. */
    local?: boolean
    /** The page only exists on the online instance. */
    mirror?: boolean
  }
}

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: MapView, meta: { role: 'viewer', full: true } },
    { path: '/suivi', component: Monitoring, meta: { role: 'viewer' } },
    { path: '/equipements', component: Devices, meta: { role: 'viewer' } },
    { path: '/import', component: ImportCsv, meta: { role: 'editor', local: true } },
    { path: '/liens', component: Links, meta: { role: 'viewer' } },
    { path: '/decouverte', component: Discovery, meta: { role: 'editor' } },
    { path: '/ecrans', component: Displays, meta: { role: 'editor' } },
    { path: '/plans', component: Plans, meta: { role: 'editor', local: true } },
    { path: '/historique', component: History, meta: { role: 'editor' } },
    { path: '/evenements', component: Events, meta: { role: 'viewer' } },
    { path: '/icones', component: Kinds, meta: { role: 'administrator', local: true } },
    { path: '/menu', component: Menu, meta: { role: 'viewer' } },
    { path: '/utilisateurs', component: Users, meta: { role: 'administrator', local: true } },
    { path: '/systeme', component: System, meta: { role: 'administrator', local: true } },
    { path: '/en-ligne', component: Online, meta: { role: 'administrator', local: true } },
    { path: '/notifications', component: Notifications, meta: { role: 'viewer' } },
    { path: '/installer', component: Install, meta: { role: 'viewer', mirror: true } },
    { path: '/compte', component: Account, meta: { role: 'viewer' } },
    { path: '/a-propos', component: About, meta: { role: 'viewer' } },
    { path: '/:rest(.*)*', redirect: '/' },
  ],
})

// Hides the pages the role cannot use. The rights are checked by the server.
router.beforeEach((to) => (can(to.meta.role) && !(isMirror.value ? to.meta.local : to.meta.mirror)) || to.path === '/' || '/')
