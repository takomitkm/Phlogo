import { createRouter, createWebHistory } from 'vue-router';
import phlogoRoutes from './routes/modules/phlogo';
import { isLoggedIn } from '#/api/auth';

const routes = [
  { path: '/', redirect: '/phlogo/dashboard' },
  {
    path: '/login',
    name: 'Login',
    component: () => import('#/views/Login.vue'),
    meta: { public: true },
  },
  {
    // No component: children render in App.vue's single <router-view>.
    path: '/phlogo',
    children: phlogoRoutes,
    meta: { requiresAuth: true },
  },
  { path: '/:pathMatch(.*)*', redirect: '/phlogo/dashboard' },
];

export const router = createRouter({
  history: createWebHistory(),
  routes,
});

router.beforeEach((to) => {
  if (to.meta.requiresAuth && !isLoggedIn()) {
    return { path: '/login', query: { redirect: to.fullPath } };
  }
  if (to.path === '/login' && isLoggedIn()) {
    return { path: '/phlogo/dashboard' };
  }
  return true;
});