import { createRouter, createWebHistory, type RouterHistory } from 'vue-router'
import { safeRedirect } from './router-utils'
import { useAuthStore } from './stores/auth'

declare module 'vue-router' {
  interface RouteMeta {
    public?: boolean // reachable without a session
    bare?: boolean // no tab bar
  }
}

export function createAppRouter(history: RouterHistory = createWebHistory()) {
  const router = createRouter({
    history,
    routes: [
      { path: '/', name: 'home', component: () => import('./listings/FeedView.vue') },
      { path: '/listings/new', name: 'listing-new', component: () => import('./listings/ListingEditor.vue') },
      { path: '/listings/:id(\\d+)', name: 'listing', component: () => import('./listings/ListingView.vue'), props: true },
      { path: '/listings/:id(\\d+)/edit', name: 'listing-edit', component: () => import('./listings/ListingEditor.vue'), props: true },
      { path: '/my', name: 'my-listings', component: () => import('./listings/MyListingsView.vue') },
      { path: '/conversations', name: 'conversations', component: () => import('./conversations/ConversationsView.vue') },
      { path: '/conversations/:id(\\d+)', name: 'conversation', component: () => import('./conversations/ChatView.vue'), props: true },
      { path: '/deals/:id(\\d+)', name: 'deal', component: () => import('./deals/DealView.vue'), props: true },
      { path: '/users/:id(\\d+)', name: 'profile', component: () => import('./deals/ProfileView.vue'), props: true },
      { path: '/favorites', name: 'favorites', component: () => import('./listings/FavoritesView.vue') },
      { path: '/settings', name: 'settings', component: () => import('./views/SettingsView.vue') },
      { path: '/communities', name: 'communities', component: () => import('./communities/CommunitiesView.vue') },
      { path: '/communities/:id(\\d+)', name: 'community', component: () => import('./communities/CommunityView.vue'), props: true },
      { path: '/servers', name: 'servers', component: () => import('./federation/KnownServersView.vue') },
      { path: '/kept', name: 'kept', component: () => import('./federation/KeptView.vue') },
      // Public: the invite preview is shown before sign-in.
      { path: '/join/:code', name: 'join', component: () => import('./communities/JoinView.vue'), props: true, meta: { public: true } },
      // Public: people read it before they sign in.
      { path: '/privacy', name: 'privacy', component: () => import('./views/PrivacyView.vue'), meta: { public: true } },
      { path: '/signin', name: 'signin', component: () => import('./views/SignInView.vue'), meta: { public: true, bare: true } },
      { path: '/welcome', name: 'welcome', component: () => import('./views/WelcomeView.vue'), meta: { bare: true } },
      { path: '/banned', name: 'banned', component: () => import('./views/BannedView.vue'), meta: { bare: true } },
      { path: '/closing', name: 'closing', component: () => import('./views/ClosingView.vue'), meta: { bare: true } },
      { path: '/dev/notifications', name: 'dev-notifications', component: () => import('./dev/DevNotificationsView.vue') },
      { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('./views/NotFoundView.vue') },
    ],
  })

  router.beforeEach(async (to) => {
    const auth = useAuthStore()
    await auth.ensureLoaded().catch(() => undefined) // offline: treat as signed out
    if (to.meta.public) {
      return to.name === 'signin' && auth.signedIn ? safeRedirect(to.query.redirect) : true
    }
    if (!auth.signedIn) {
      return { name: 'signin', query: to.fullPath === '/' ? {} : { redirect: to.fullPath } }
    }
    if (auth.confined) return to.name === auth.confined || { name: auth.confined }
    if (to.name === 'closing' || to.name === 'banned') return '/'
    if (auth.needsOnboarding && to.name !== 'welcome') {
      return { name: 'welcome', query: to.fullPath === '/' ? {} : { redirect: to.fullPath } }
    }
    if (to.name === 'welcome' && !auth.needsOnboarding) return '/'
    return true
  })
  return router
}
